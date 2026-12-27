package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"testing"

	"github.com/linuxsuren/open-pdf/internal/config"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
)

const duplexPath = "/api/v1/print/duplex"

func TestPrintPDFs(t *testing.T) {
	ts := newTestServer(t, nil)
	if n := countPages(t, doPost(ts, "/api/v1/print/test", "", "")); n != 4 {
		t.Fatalf("calibration pages = %d", n)
	}
	for _, tc := range []struct {
		inputs []int
		fill   string
		want   int
	}{
		{[]int{1, 3}, "", 4}, // no separator between odd documents
		{[]int{3, 2}, "auto", 6},
		{[]int{3, 2}, "never", 5},
	} {
		var files []filePart
		for _, pages := range tc.inputs {
			files = append(files, filePart{"files", "doc.pdf", pdfFixture(t, pages)})
		}
		body, ct := upload(t, files, map[string]string{"fill_blank": tc.fill})
		resp := doPost(ts, duplexPath, body, ct)
		if n := countPages(t, resp); n != tc.want {
			t.Fatalf("inputs %v fill %q: got %d pages, want %d", tc.inputs, tc.fill, n, tc.want)
		}
	}
}

// Read actual page labels from the archive. A zero denotes a blank sheet.
func checkPass(t *testing.T, kit *zip.Reader, name, labels string) {
	t.Helper()
	b, err := fs.ReadFile(kit, name)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := api.ReadAndValidate(bytes.NewReader(b), nil)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.PageCount != len(labels) {
		t.Fatalf("%s: got %d pages, want %s", name, ctx.PageCount, labels)
	}
	for i, label := range labels {
		r, err := pdfcpu.ExtractPageContent(ctx, i+1)
		if err != nil {
			t.Fatal(err)
		}
		page, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		matches := strings.Contains(string(page), "(Page "+string(label)+")")
		if label == '0' {
			matches = len(bytes.TrimSpace(page)) == 0
		}
		if !matches {
			t.Fatalf("%s page %d: expected %c, got %q", name, i+1, label, page)
		}
	}
}

func TestManualDuplexKit(t *testing.T) {
	ts := newTestServer(t, nil)
	for _, tc := range []struct {
		pages                               int
		face, order, fill, odd, even, first string
	}{
		{5, "down", "forward", "auto", "135", "042", "第 5 页"},
		{5, "up", "reverse", "auto", "135", "042", "第 5 页"},
		{5, "down", "reverse", "auto", "135", "240", "第 1 页"},
		{5, "up", "forward", "auto", "135", "240", "第 1 页"},
		{5, "down", "forward", "never", "135", "42", "第 3 页"},
		{5, "up", "forward", "never", "135", "24", "第 1 页"},
		{4, "down", "forward", "never", "13", "42", "第 3 页"},
		{4, "up", "forward", "auto", "13", "24", "第 1 页"},
		{1, "down", "forward", "never", "1", "", "单页无需翻纸"},
		{1, "down", "forward", "auto", "1", "", "单页无需翻纸"},
	} {
		t.Run(tc.face+"-"+tc.order+"-"+tc.fill+"-"+tc.odd, func(t *testing.T) {
			body, ct := upload(t, []filePart{{"files", "sample.pdf", pdfFixture(t, tc.pages)}}, map[string]string{
				"mode": "manual", "face": tc.face, "order": tc.order, "fill_blank": tc.fill, "binding": "short",
			})
			resp := doPost(ts, duplexPath, body, ct)
			defer resp.Body.Close()
			if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" {
				t.Fatalf("kit: %s %v", resp.Status, resp.Header)
			}
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			kit, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			checkPass(t, kit, "奇数页.pdf", tc.odd)
			if tc.even != "" {
				checkPass(t, kit, "偶数页.pdf", tc.even)
			} else if len(kit.File) != 2 {
				t.Fatal("single page must not produce a back pass")
			}
			b, err := fs.ReadFile(kit, "instructions.json")
			if err != nil {
				t.Fatal(err)
			}
			var guide printInstructions
			if err := json.Unmarshal(b, &guide); err != nil {
				t.Fatal(err)
			}
			steps := strings.Join(guide.Steps, " ")
			padded := strings.Contains(tc.even, "0")
			if guide.Pages != tc.pages || guide.Face != tc.face || guide.Order != tc.order || guide.BlankAdded != padded {
				t.Errorf("incorrect profile or page counts: %s", b)
			}
			if len(guide.Steps) == 0 || !strings.Contains(guide.Steps[0], tc.first) {
				t.Errorf("missing first sheet check %q: %s", tc.first, steps)
			}
			removeLast := tc.pages%2 != 0 && tc.pages > 1 && !padded
			if strings.Contains(steps, "跳过空白页") != padded || strings.Contains(steps, "取出") != removeLast {
				t.Errorf("incorrect last sheet handling: %s", steps)
			}
			if tc.pages > 1 {
				if !strings.Contains(steps, "1 的背面应是 2，3 的背面应是 4") {
					t.Errorf("missing calibration number pairs: %s", steps)
				}
				refeed := strings.Join(guide.Refeed, " ")
				if strings.Contains(refeed, ".pdf") || !strings.Contains(refeed, tc.first) || !strings.Contains(refeed, "短边") ||
					strings.Contains(refeed, "跳过空白页") != padded || strings.Contains(refeed, "取出") != removeLast {
					t.Errorf("incorrect in-app refeed guide: %s", refeed)
				}
				if guide.ReverseEven != (tc.first != "第 1 页") || !strings.Contains(steps, "短边") || strings.Contains(steps, "翻面一次") != (tc.face == "up") {
					t.Errorf("incorrect order or flip direction: %s", b)
				}
			} else if len(guide.Refeed) != 0 {
				t.Errorf("single page must not ask to reload paper: %v", guide.Refeed)
			}
		})
	}
}

func TestPrintErrors(t *testing.T) {
	ts := newTestServer(t, nil)
	secured := newTestServer(t, func(c *config.Config) { c.APIToken = "required" })
	for _, path := range []string{duplexPath, "/api/v1/print/test"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 405 || resp.Header.Get("Allow") != "POST" {
			t.Fatalf("GET %s: %s %v", path, resp.Status, resp.Header)
		}
		if e := errBody(t, doPost(secured, path, "", "")); e["code"] != "unauthorized" {
			t.Fatalf("unprotected %s: %v", path, e)
		}
	}
	check := func(files []filePart, fields map[string]string, status int, code string) {
		t.Helper()
		body, ct := upload(t, files, fields)
		resp := doPost(ts, duplexPath, body, ct)
		e := errBody(t, resp)
		if resp.StatusCode != status || e["code"] != code || strings.Contains(e["message"].(string), "private") {
			t.Fatalf("%v: got %s %v, want %d %s", fields, resp.Status, e, status, code)
		}
	}
	check(nil, nil, 400, "no_files")
	check([]filePart{{"files", "private.gif", []byte("GIF89a")}}, nil, 415, "unsupported_file_type")
	check([]filePart{{"files", "private.png", pngFixture(t)}}, nil, 415, "unsupported_file_type")
	check([]filePart{{"files", "private.pdf", []byte("not a PDF")}}, nil, 422, "invalid_pdf")
	check([]filePart{{"file", "private.pdf", pdfFixture(t, 2)}}, nil, 400, "invalid_parameter")
	for _, key := range []string{"mode", "fill_blank", "order", "face", "binding"} {
		check([]filePart{{"files", "doc.pdf", pdfFixture(t, 2)}}, map[string]string{key: "invalid"}, 400, "invalid_parameter")
	}
}
