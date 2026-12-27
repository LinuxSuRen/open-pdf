// Package printing submits prepared PDFs to installed, local CUPS queues.
package printing

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

var (
	ErrUnavailable = errors.New("system printing unavailable")
	ErrPrinter     = errors.New("invalid or unknown printer")
	ErrUnsupported = errors.New("unsupported print options")
	errCommand     = errors.New("print command failed")
)

// Printer reports queue capabilities. Face and Order are omitted when the
// settings do not describe how the first pass will leave the printer.
type Printer struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Duplex   string   `json:"duplex"`
	Bindings []string `json:"bindings,omitempty"`
	Face     string   `json:"face,omitempty"`
	Order    string   `json:"order,omitempty"`
}

// Job.Path is the validated PDF staged by the server, not a client path.
type Job struct {
	PrinterID, Pass, Binding, Path string
	// Landscape requests an explicit landscape orientation. The spooler
	// otherwise assumes the printer's default (usually portrait) and rotates
	// a landscape PDF to fit, clipping or shrinking it.
	Landscape bool
}

// System's zero value uses the host's CUPS tools. Tests inject a runner.
type System struct {
	run    func(context.Context, io.Reader, string, ...string) ([]byte, error)
	online func(context.Context, string) bool
}

func (s System) List(ctx context.Context) ([]Printer, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ids, err := s.queues(ctx)
	if err != nil {
		return nil, err
	}
	online := s.online
	if online == nil {
		online = func(ctx context.Context, id string) bool { return s.cupsOnline(ctx, id) }
	}
	printers := make([]Printer, 0, len(ids))
	for _, id := range ids {
		if !online(ctx, id) {
			continue
		}
		p, err := s.printer(ctx, id)
		if err != nil {
			return nil, err
		}
		printers = append(printers, p)
	}
	return printers, nil
}

// Submit sends exactly one job. A timeout or error doesn't mean the queue
// failed to accept it, so never retry or switch destinations here.
func (s System) Submit(ctx context.Context, job Job) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if !validQueue.MatchString(job.PrinterID) {
		return ErrPrinter
	}
	if job.Binding != "long" && job.Binding != "short" {
		return ErrUnsupported
	}
	switch job.Pass {
	case "front", "back", "single", "duplex":
	default:
		return ErrUnsupported
	}
	ids, err := s.queues(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(ids, job.PrinterID) {
		return ErrPrinter
	}
	sides := "one-sided"
	if job.Pass == "duplex" {
		p, err := s.printer(ctx, job.PrinterID)
		if err != nil {
			return err
		}
		if !slices.Contains(p.Bindings, job.Binding) {
			return ErrUnsupported
		}
		sides = "two-sided-" + job.Binding + "-edge"
	}
	// The PDF already contains exactly the pages for this pass. In particular,
	// don't apply a saved odd/even filter to the split document a second time.
	args := []string{"-d", job.PrinterID, "-n", "1", "-o", "document-format=application/pdf",
		"-o", "number-up=1", "-o", "page-set=all", "-o", "sides=" + sides}
	if job.Landscape {
		// Match the PDF's media box so the driver rotates the page instead of
		// defaulting to portrait and clipping or shrinking landscape content.
		args = append(args, "-o", "orientation-requested=4")
	}
	if job.Pass == "back" {
		// The prepared back PDF already accounts for first-pass defaults.
		args = append(args, "-o", "outputorder=normal")
	}
	pdf, err := os.Open(job.Path)
	if err != nil {
		return errors.New("cannot open staged PDF")
	}
	defer pdf.Close()
	if info, err := pdf.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("invalid staged PDF")
	}
	_, err = s.command(ctx, pdf, "lp", args...)
	return err
}

// Limit IDs to plain queue names: no options, instances, hosts or URIs.
var validQueue = regexp.MustCompile(`^[\pL\pN_][\pL\pN_.-]{0,126}$`)

// queueToken matches an ASCII queue-name run. Queue names are ASCII even on
// non-English locales; only the surrounding status text is localized.
var queueToken = regexp.MustCompile(`[A-Za-z0-9_][A-Za-z0-9_.-]*`)

// queueNameFromLine extracts the queue name from a locale-dependent lpstat
// status line: "printer NAME is idle" or "打印机NAME闲置，启用时间始于…".
// Queue names may themselves be non-ASCII (a Chinese queue name under an
// English locale); the surrounding status words are localized.
func queueNameFromLine(line string) (string, bool) {
	line = strings.TrimSpace(line)
	var name string
	if rest, ok := strings.CutPrefix(line, "printer "); ok {
		// English prefix: the name is the next whitespace-delimited field.
		name, _, _ = strings.Cut(rest, " ")
	} else if i := strings.IndexFunc(line, func(r rune) bool { return r < 128 }); i >= 0 {
		// Localized prefix (e.g. "打印机"): the ASCII queue name follows it
		// directly, before any localized status word.
		name = queueToken.FindString(line[i:])
	}
	return name, name != "" && validQueue.MatchString(name)
}

// offlineRe matches the localized "disabled" state word in an lpstat status
// line. Idle and processing queues are online; a missing match also counts
// as online so an unknown locale never hides a printer.
var offlineRe = regexp.MustCompile(`(?i)\bdisabled\b|禁用`)

func queueOnline(line string) bool {
	return !offlineRe.MatchString(line)
}

// offlineReasons match the state-reasons CUPS reports for an unreachable
// device. lpstat still says "idle" for a disconnected queue, so we ask
// ipptool for printer-state-reasons: "none" means healthy, these mean offline.
var offlineReasons = regexp.MustCompile(`printer-state-reasons[^=]*=\s*(offline-report|connecting-to-device)`)

func (s System) cupsOnline(ctx context.Context, id string) bool {
	out, err := s.command(ctx, nil, "ipptool", "-t", "-v", "ipp://localhost/printers/"+id, "get-printer-attributes.test")
	if err != nil {
		// Can't determine the state; keep the printer rather than hide it.
		return true
	}
	return !offlineReasons.MatchString(out)
}

func (s System) queues(ctx context.Context) ([]string, error) {
	if s.run == nil {
		if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
			return nil, ErrUnavailable
		}
		// Don't offer direct printing when discovery alone is installed.
		if _, err := exec.LookPath("lp"); err != nil {
			return nil, ErrUnavailable
		}
	}
	status, err := s.command(ctx, nil, "lpstat", "-p")
	if err != nil {
		return nil, err
	}
	var ids []string
	seen := make(map[string]bool)
	for line := range strings.Lines(status) {
		// Indented lines continue the previous queue's status, not a new one.
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		// Only list online queues (idle/processing), not disabled ones.
		if !queueOnline(line) {
			continue
		}
		id, ok := queueNameFromLine(line)
		if ok && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s System) printer(ctx context.Context, id string) (Printer, error) {
	// Driverless queues may have no PPD. A failed capability query is not
	// proof of simplex hardware; keep the queue usable for manual passes.
	choices, err := s.command(ctx, nil, "lpoptions", "-p", id, "-l")
	if err != nil && err != errCommand {
		return Printer{}, err
	}
	defaults, err := s.command(ctx, nil, "lpoptions", "-p", id)
	if err != nil && err != errCommand {
		return Printer{}, err
	}
	p := parsePrinter(id, choices, defaults)
	// Driverless (IPP Everywhere / AirPrint) queues expose output order only
	// in the PPD, not through lpoptions. Read it so the even-page order can
	// be chosen automatically instead of falling back to manual calibration.
	if p.Order == "" {
		if b, err := os.ReadFile(ppdDir + "/" + id + ".ppd"); err == nil {
			p.Order = ppdOrder(b)
		}
	}
	// Infer output face from order when it is not reported. Printers built
	// for natural output deliver face-down in forward order (laser) and
	// face-up in reverse order (inkjet). The calibration UI can still
	// override this for unusual paper paths.
	if p.Face == "" && p.Order != "" {
		if p.Order == "reverse" {
			p.Face = "up"
		} else {
			p.Face = "down"
		}
	}
	return p, nil
}

// ppdDir is the standard CUPS PPD location on macOS and Linux.
const ppdDir = "/etc/cups/ppd"

// ppdOutputOrder matches "*DefaultOutputOrder: Normal|Reverse".
var ppdOutputOrder = regexp.MustCompile(`(?m)^\*DefaultOutputOrder:\s*(\S+)`)

func ppdOrder(ppd []byte) string {
	m := ppdOutputOrder.FindSubmatch(ppd)
	if m == nil {
		return ""
	}
	switch strings.ToLower(string(m[1])) {
	case "normal", "forward":
		return "forward"
	case "reverse":
		return "reverse"
	}
	return ""
}

func (s System) command(ctx context.Context, stdin io.Reader, name string, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	run := s.run
	if run == nil {
		run = runCUPS
	}
	out, err := run(ctx, stdin, name, args...)
	if err == nil {
		return string(out), nil
	}
	// Never forward tool output, command errors or device URIs: they may
	// contain credentials. Some CUPS versions report empty lists on stderr.
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(err, context.DeadlineExceeded):
		return "", context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return "", context.Canceled
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, exec.ErrDot), errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission):
		return "", ErrUnavailable
	case name == "lpstat" && errors.As(err, &exit) && strings.TrimSpace(string(exit.Stderr)) == "lpstat: No destinations added.":
		return "", nil
	default:
		return "", errCommand
	}
}

func runCUPS(ctx context.Context, stdin io.Reader, name string, args ...string) ([]byte, error) {
	// Ignore remote CUPS server settings; installed queues may themselves
	// route to network printers, but the scheduler must be local. Prefer the
	// local domain socket: macOS keeps it at /var/run/cupsd, Linux at
	// /var/run/cups/cups.sock. CUPS_SERVER=localhost:631 breaks on macOS
	// (lpstat reports "Bad file descriptor").
	server := "localhost:631"
	for _, socket := range []string{"/var/run/cups/cups.sock", "/var/run/cupsd", "/private/var/run/cupsd"} {
		if info, err := os.Stat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			server = socket
			break
		}
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C", "CUPS_SERVER="+server)
	cmd.Stdin = stdin
	cmd.WaitDelay = time.Second
	return cmd.Output()
}
