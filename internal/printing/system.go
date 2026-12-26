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
}

// System's zero value uses the host's CUPS tools. Tests inject a runner.
type System struct {
	run func(context.Context, io.Reader, string, ...string) ([]byte, error)
}

func (s System) List(ctx context.Context) ([]Printer, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ids, err := s.queues(ctx)
	if err != nil {
		return nil, err
	}
	printers := make([]Printer, 0, len(ids))
	for _, id := range ids {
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
		// Ignore indented status messages, not just non-printer headings.
		rest, ok := strings.CutPrefix(line, "printer ")
		id, _, _ := strings.Cut(rest, " ")
		if ok && validQueue.MatchString(id) && !seen[id] {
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
	return parsePrinter(id, choices, defaults), nil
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
	// route to network printers, but the scheduler must be local.
	server := "localhost:631"
	const socket = "/var/run/cups/cups.sock"
	if info, err := os.Stat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
		server = socket
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C", "CUPS_SERVER="+server)
	cmd.Stdin = stdin
	cmd.WaitDelay = time.Second
	return cmd.Output()
}
