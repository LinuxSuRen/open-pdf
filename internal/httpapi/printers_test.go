package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/linuxsuren/open-pdf/internal/config"
	"github.com/linuxsuren/open-pdf/internal/printing"
)

const (
	printerURL = "http://127.0.0.1:18080/api/v1/printers"
	submitURL  = "http://127.0.0.1:18080/api/v1/print/submit"
)

// No request in this suite may ever reach a real printer.
type recordingPrinters struct {
	lists, submissions int
	job                printing.Job
	pdf                []byte
	err                error
}

func (p *recordingPrinters) List(context.Context) ([]printing.Printer, error) {
	p.lists++
	return []printing.Printer{{ID: "demo", Name: "Office", Duplex: "auto", Bindings: []string{"long", "short"}}}, p.err
}

func (p *recordingPrinters) Submit(_ context.Context, job printing.Job) error {
	p.submissions++
	p.job = job
	data, err := os.ReadFile(job.Path)
	if err != nil {
		return err
	}
	p.pdf = data
	return p.err
}

func printServer(t *testing.T) (*Server, *recordingPrinters) {
	t.Helper()
	s, err := New(&config.Config{TempDir: t.TempDir(), MaxUploadBytes: 1 << 20, MaxFiles: 5, CORSOrigins: []string{"*"}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	p := &recordingPrinters{}
	s.printers = p
	return s, p
}

func printRequest(method, endpoint, body, ct string) *http.Request {
	r := httptest.NewRequest(method, endpoint, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:54321"
	r.Header.Set("X-Open-PDF-Print", "1")
	if method == http.MethodPost {
		r.Header.Set("Origin", "http://"+r.Host)
		r.Header.Set("Content-Type", ct)
	}
	return r
}

func TestPrinterAccess(t *testing.T) {
	s, p := printServer(t)
	for _, tc := range []struct {
		name string
		edit func(*http.Request)
	}{
		{"remote", func(r *http.Request) { r.RemoteAddr = "192.0.2.1:54321" }},
		{"non-local host", func(r *http.Request) { r.Host = "example.org"; r.Header.Set("Origin", "http://example.org") }},
		{"cross-port", func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:8181") }},
		{"cross-site", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }},
		{"null origin", func(r *http.Request) { r.Header.Set("Origin", "null") }},
		{"proxy", func(r *http.Request) { r.Header.Set("X-Forwarded-For", "127.0.0.1") }},
		{"plain form", func(r *http.Request) { r.Header.Del("X-Open-PDF-Print") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := printRequest("GET", printerURL, "", "")
			tc.edit(r)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"available":false,"printers":[]}` || w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("must hide local queues: %d %s", w.Code, w.Body.String())
			}
			r = printRequest("POST", submitURL, "", "")
			tc.edit(r)
			w = httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != 403 || errBody(t, w.Result())["code"] != "print_forbidden" || w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("should reject before parsing body: %d %s", w.Code, w.Body.String())
			}
		})
	}
	r := printRequest("POST", submitURL, "", "")
	r.Header.Del("Origin")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 403 || p.lists != 0 || p.submissions != 0 {
		t.Fatalf("local-only gate not enforced: %d %+v", w.Code, p)
	}
	s.cfg.APIToken = "required"
	for _, r := range []*http.Request{printRequest("GET", printerURL, "", ""), printRequest("POST", submitURL, "", "")} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("missing auth on %s: %d", r.URL, w.Code)
		}
	}
}

func TestPrinterDiscovery(t *testing.T) {
	s, p := printServer(t)
	for _, err := range []error{nil, printing.ErrUnavailable, errors.New("private discovery failure")} {
		p.err = err
		r := printRequest("GET", "http://localhost:8080/api/v1/printers", "", "")
		r.RemoteAddr = "[::1]:32768"
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		var got struct {
			Available bool
			Printers  []printing.Printer
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Printers == nil || got.Available != (err == nil) {
			t.Fatalf("bad printer result: %d %s", w.Code, w.Body.String())
		}
		if got.Available && (len(got.Printers) != 1 || got.Printers[0].Duplex != "auto" || got.Printers[0].ID != "demo") ||
			!got.Available && len(got.Printers) != 0 {
			t.Fatalf("incorrect printer list: %s", w.Body.String())
		}
	}
	if p.lists != 3 || p.submissions != 0 {
		t.Fatalf("discovery should never submit a job: %+v", p)
	}
}

func TestPrintSubmit(t *testing.T) {
	s, p := printServer(t)
	pdf := pdfFixture(t, 2)
	file := filePart{"file", "private.pdf", pdf}
	send := func(pass string, files ...filePart) *httptest.ResponseRecorder {
		t.Helper()
		body, ct := upload(t, files, map[string]string{"pass": pass, "printer_id": "demo", "binding": "short"})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, printRequest("POST", submitURL, body, ct))
		if left, err := os.ReadDir(s.cfg.TempDir); err != nil || len(left) != 0 {
			t.Fatalf("scratch directory not cleaned: %v, %v", left, err)
		}
		return w
	}
	for _, w := range []*httptest.ResponseRecorder{
		send("front"), send("front", file, file), send("extra", file),
		send("front", filePart{"file", "private.pdf", []byte("%PDF-1.7\ninvalid")}),
		send("front", filePart{"file", "private.png", pngFixture(t)}),
	} {
		if w.Code/100 != 4 || strings.Contains(w.Body.String(), "private") || p.submissions != 0 {
			t.Fatalf("bad request reached spooler or leaked details: %d %s", w.Code, w.Body.String())
		}
	}
	for i, pass := range []string{"front", "back", "duplex", "single"} {
		w := send(pass, file)
		if w.Code != 202 || !strings.Contains(w.Body.String(), `"status":"queued"`) || p.submissions != i+1 ||
			p.job.PrinterID != "demo" || p.job.Pass != pass || p.job.Binding != "short" || !bytes.Equal(p.pdf, pdf) {
			t.Fatalf("wrong submission: %d %s %+v", w.Code, w.Body.String(), p.job)
		}
	}
	for _, tc := range []struct {
		err  error
		code string
	}{
		{printing.ErrUnavailable, "printer_unavailable"}, {printing.ErrPrinter, "printer_not_found"},
		{printing.ErrUnsupported, "print_unsupported"}, {context.DeadlineExceeded, "timeout"},
		{errors.New("private tool error"), "print_failed"},
	} {
		p.err = tc.err
		before := p.submissions
		w := send("front", file)
		if w.Code < 400 || errBody(t, w.Result())["code"] != tc.code || strings.Contains(w.Body.String(), "private") || p.submissions != before+1 {
			t.Fatalf("bad failure handling: %d %s", w.Code, w.Body.String())
		}
	}
}
