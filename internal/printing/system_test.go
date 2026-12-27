package printing

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	fakePDF     = "%PDF-1.7\n\x00\xff\n%%EOF\n"
	queues      = "printer Other is idle.\nprinter Office is idle.\n"
	duplex      = "Duplex/Double-Sided: *None DuplexNoTumble DuplexTumble\n"
	printOffice = "lp -d Office -n 1 -o document-format=application/pdf -o number-up=1 -o page-set=all -o "
)

type call struct {
	command, stdout string
	err             error
}

// Require the exact argv and sequence, including the number of submissions.
// No system command runs, regardless of the machine's installed queues.
func fake(t *testing.T, calls ...call) System {
	t.Helper()
	t.Cleanup(func() {
		if len(calls) > 0 {
			t.Errorf("missing command %q", calls[0].command)
		}
	})
	return System{run: func(ctx context.Context, in io.Reader, name string, args ...string) ([]byte, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded command")
		}
		got := append([]string{name}, args...)
		if len(calls) == 0 {
			t.Fatalf("unexpected command %q", got)
		}
		want := calls[0]
		calls = calls[1:]
		if !slices.Equal(got, strings.Fields(want.command)) {
			t.Fatalf("command %q, want %q", got, want.command)
		}
		if name == "lp" {
			if in == nil {
				t.Fatal("PDF missing from stdin")
			}
			if data, err := io.ReadAll(in); err != nil || string(data) != fakePDF {
				t.Fatalf("PDF altered on stdin, err=%v", err)
			}
		} else if in != nil {
			t.Fatal("document passed to discovery command")
		}
		return []byte(want.stdout), want.err
	}, online: func(context.Context, string) bool { return true }}
}

func stagePDF(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "-o private file.pdf")
	if err := os.WriteFile(path, []byte(fakePDF), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestList(t *testing.T) {
	const status = `printer Office-1.2_A is idle. enabled since yesterday
printer Office-1.2_A is idle.
printer -hremote is idle.
printer ipp://example.com is idle.
printer Queue/instance is idle.
printer bad@host is idle.
printer bad;other is idle.
printer 标签 is idle. enabled since yesterday
printer Offline-1 is disabled since yesterday -
打印机Offline-2禁用，禁用时间始于昨天 -
    printer Forged is idle.
printer Desk now printing Desk-1.
`
	private := errors.New("smb://account:password@host")
	s := fake(t,
		call{"lpstat -p", status, nil},
		call{"lpoptions -p Office-1.2_A -l", duplex, nil},
		call{"lpoptions -p Office-1.2_A", "sides=one-sided device-uri=smb://account:password@host", nil},
		call{"lpoptions -p 标签 -l", duplex, private},
		call{"lpoptions -p 标签", "sides-supported=one-sided,two-sided-short-edge", nil},
		call{"lpoptions -p Desk -l", "", private},
		call{"lpoptions -p Desk", "", private},
	)
	got, err := s.List(t.Context())
	want := []Printer{
		{ID: "Office-1.2_A", Name: "Office-1.2_A", Duplex: "auto", Bindings: []string{"long", "short"}},
		{ID: "标签", Name: "标签", Duplex: "auto", Bindings: []string{"short"}},
		{ID: "Desk", Name: "Desk", Duplex: "unknown"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("List() = %+v, %v; want %+v", got, err, want)
	}
}

func TestListSkipsOffline(t *testing.T) {
	const status = `printer Online is idle. enabled since yesterday
printer Offline is idle. enabled since yesterday
`
	s := fake(t,
		call{"lpstat -p", status, nil},
		call{"lpoptions -p Online -l", duplex, nil},
		call{"lpoptions -p Online", "sides=one-sided", nil},
	)
	s.online = func(_ context.Context, id string) bool { return id == "Online" }
	got, err := s.List(t.Context())
	want := []Printer{{ID: "Online", Name: "Online", Duplex: "auto", Bindings: []string{"long", "short"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("List() = %+v, %v; want %+v", got, err, want)
	}
}

func TestDiscoveryErrors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err, want error
	}{
		{"empty", nil, nil},
		{"empty nonzero", &exec.ExitError{Stderr: []byte("lpstat: No destinations added.\n")}, nil},
		{"missing", exec.ErrNotFound, ErrUnavailable},
		{"timeout", context.DeadlineExceeded, context.DeadlineExceeded},
		{"failure", errors.New("smb://account:password@host"), errCommand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ps, err := fake(t, call{"lpstat -p", "", tc.err}).List(t.Context())
			if len(ps) != 0 || err != tc.want {
				t.Fatalf("List() = %v, %v; want empty, %v", ps, err, tc.want)
			}
		})
	}
	s := fake(t, call{"lpstat -p", queues, nil}, call{"lpoptions -p Other -l", "", context.DeadlineExceeded})
	if _, err := s.List(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lost timeout probing PPD: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fake(t).List(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request: %v", err)
	}
}

func TestMissingTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := (System{}).List(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("List without tools: %v", err)
	}
}

func TestSubmit(t *testing.T) {
	path := stagePDF(t)
	for _, tc := range []struct {
		pass, binding, options string
		landscape              bool
	}{
		{"front", "short", "sides=one-sided", false},
		{"back", "long", "sides=one-sided -o outputorder=normal", false},
		{"single", "long", "sides=one-sided", false},
		{"duplex", "long", "sides=two-sided-long-edge", false},
		{"duplex", "short", "sides=two-sided-short-edge", false},
		{"front", "long", "sides=one-sided -o orientation-requested=4", true},
	} {
		t.Run(tc.pass+"/"+tc.binding, func(t *testing.T) {
			calls := []call{{"lpstat -p", queues, nil}}
			if tc.pass == "duplex" {
				calls = append(calls, call{"lpoptions -p Office -l", duplex, nil}, call{"lpoptions -p Office", "", nil})
			}
			calls = append(calls, call{printOffice + tc.options, "", nil})
			if err := fake(t, calls...).Submit(t.Context(), Job{"Office", tc.pass, tc.binding, path, tc.landscape}); err != nil {
				t.Fatalf("Submit: %v", err)
			}
		})
	}
}

func TestRejectUntrustedJob(t *testing.T) {
	path := stagePDF(t)
	for _, id := range []string{"", "-hhost", "-o", "Office -n 2", "Office;cmd", "Office\n", "Office/a", "a@host", "ipp://host/q", "../Office"} {
		if err := fake(t).Submit(t.Context(), Job{id, "front", "long", path, false}); err != ErrPrinter {
			t.Errorf("id %q: %v", id, err)
		}
	}
	for _, job := range []Job{
		{"Office", "front -o raw", "long", path, false},
		{"Office", "duplex", "long-edge -n 99", path, false},
		{"Office", "back", "", path, false},
	} {
		if err := fake(t).Submit(t.Context(), job); err != ErrUnsupported {
			t.Errorf("invalid options: %v", err)
		}
	}
	s := fake(t, call{"lpstat -p", queues, nil})
	if err := s.Submit(t.Context(), Job{"Forged", "front", "long", path, false}); err != ErrPrinter {
		t.Errorf("unlisted printer: %v", err)
	}
}

func TestRevalidateQueueAndBinding(t *testing.T) {
	s := fake(t,
		call{"lpstat -p", "printer Office is idle.", nil},
		call{"lpoptions -p Office -l", duplex, nil},
		call{"lpoptions -p Office", "", nil},
		call{"lpstat -p", queues, nil},
		call{"lpoptions -p Office -l", "Duplex/2-sided: *None DuplexNoTumble", nil},
		call{"lpoptions -p Office", "", nil},
		call{"lpstat -p", "", nil},
	)
	ps, err := s.List(t.Context())
	if err != nil || len(ps) != 1 || !slices.Contains(ps[0].Bindings, "short") {
		t.Fatalf("original queue not discovered: %v, %v", ps, err)
	}
	job := Job{"Office", "duplex", "short", stagePDF(t), false}
	if err := s.Submit(t.Context(), job); err != ErrUnsupported {
		t.Errorf("stale binding: %v", err)
	}
	if err := s.Submit(t.Context(), job); err != ErrPrinter {
		t.Errorf("removed queue: %v", err)
	}
}

func TestSubmissionFailureNeverRetriesOrLeaksData(t *testing.T) {
	job := Job{"Office", "front", "long", stagePDF(t), false}
	for _, tc := range []struct{ cause, want error }{
		{errors.New("smb://account:password@host"), errCommand},
		{context.DeadlineExceeded, context.DeadlineExceeded},
		{exec.ErrNotFound, ErrUnavailable},
	} {
		s := fake(t, call{"lpstat -p", queues, nil}, call{printOffice + "sides=one-sided", "private", tc.cause})
		if err := s.Submit(t.Context(), job); err != tc.want {
			t.Fatalf("Submit: %v, want %v", err, tc.want)
		}
	}
	if err := os.Truncate(job.Path, 0); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{job.Path, job.Path + ".missing", filepath.Dir(job.Path)} {
		job.Path = path
		if err := fake(t, call{"lpstat -p", queues, nil}).Submit(t.Context(), job); err == nil || strings.Contains(err.Error(), path) {
			t.Errorf("staging error not sanitized: %v", err)
		}
	}
}

func TestQueueNameFromLine(t *testing.T) {
	cases := []struct{ line, want string }{
		{"printer HP_LaserJet_MFP_M132nw is idle.", "HP_LaserJet_MFP_M132nw"},
		{"打印机HP_LaserJet_MFP_M132nw闲置，启用时间始于Tue Sep 29 16:36:43 2026", "HP_LaserJet_MFP_M132nw"},
		{"printer 标签 disabled since yesterday", "标签"},
		{"打印机Deli_M2020DWs闲置", "Deli_M2020DWs"},
		{"printer Desk now printing Desk-1.", "Desk"},
		{"printer -hremote is idle.", ""},
		{"", ""},
	}
	for _, tc := range cases {
		got, ok := queueNameFromLine(tc.line)
		if tc.want == "" {
			if ok {
				t.Errorf("queueNameFromLine(%q) = %q, want none", tc.line, got)
			}
			continue
		}
		if !ok || got != tc.want {
			t.Errorf("queueNameFromLine(%q) = %q (ok=%v), want %q", tc.line, got, ok, tc.want)
		}
	}
}

func TestPpdOrder(t *testing.T) {
	cases := []struct{ ppd, want string }{
		{"*DefaultOutputOrder: Reverse\n", "reverse"},
		{"*DefaultOutputOrder: Normal\n", "forward"},
		{"*DefaultOutputOrder: forward\n", "forward"},
		{"*DefaultDuplex: DuplexNoTumble\n*DefaultOutputOrder: Reverse\n", "reverse"},
		{"*PageSize: A4\n", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := ppdOrder([]byte(tc.ppd)); got != tc.want {
			t.Errorf("ppdOrder(%q) = %q, want %q", tc.ppd, got, tc.want)
		}
	}
}

func TestQueueOnline(t *testing.T) {
	cases := []struct {
		line string
		want bool
	}{
		{"printer Office is idle.", true},
		{"打印机HP_X闲置，启用时间始于Tue Sep 29 2026", true},
		{"printer Desk now printing Desk-1.", true},
		{"printer Offline is disabled since yesterday -", false},
		{"打印机Offline禁用，禁用时间始于昨天 -", false},
		{"", true},
	}
	for _, tc := range cases {
		if got := queueOnline(tc.line); got != tc.want {
			t.Errorf("queueOnline(%q) = %v, want %v", tc.line, got, tc.want)
		}
	}
}
