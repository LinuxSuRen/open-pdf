package pdfops

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
)

// A zero in want denotes an empty content stream, not a numbered page.
func assertDuplexPages(t *testing.T, path string, want ...int) {
	t.Helper()
	ctx, err := api.ReadContextFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.PageCount != len(want) {
		t.Fatalf("%s: got %d pages, want %d", path, ctx.PageCount, len(want))
	}
	for i, page := range want {
		r, err := pdfcpu.ExtractPageContent(ctx, i+1)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if page == 0 {
			if len(bytes.TrimSpace(data)) != 0 {
				t.Fatalf("%s page %d: expected blank, got %q", path, i+1, data)
			}
		} else if !bytes.Contains(data, fmt.Appendf(nil, "(Page %d)", page)) {
			t.Fatalf("%s page %d: expected Page %d, got %q", path, i+1, page, data)
		}
	}
}

func TestDuplexMergeAndPad(t *testing.T) {
	dir := t.TempDir()
	a := stagePDF(t, dir, "merged.pdf", 3)
	b := stagePDF(t, dir, "padded.pdf", 2)
	// Change only the final MediaBox without shifting the fixture's xref offsets.
	data, err := os.ReadFile(b)
	if err != nil {
		t.Fatal(err)
	}
	idx := bytes.LastIndex(data, []byte("595 842"))
	if idx < 0 {
		t.Fatal("fixture missing A4 MediaBox")
	}
	copy(data[idx:], "792 612")
	if err := os.WriteFile(b, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := PrepareDuplex([]string{a, b}, dir, DuplexOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Pages != 5 || !got.BlankAdded || got.Odd != "" || got.Even != "" {
		t.Fatalf("unexpected auto result: %+v", got)
	}
	assertDuplexPages(t, got.PDF, 1, 2, 3, 1, 2, 0)
	dims := pageDimsOf(t, got.PDF)
	if dims[5] != dims[4] || dims[5].Width != 792 || dims[5].Height != 612 {
		t.Fatalf("blank does not match last page: %v", dims)
	}
	assertDuplexPages(t, a, 1, 2, 3)
	assertDuplexPages(t, b, 1, 2)
}

func TestDuplexAutoSinglePage(t *testing.T) {
	dir := t.TempDir()
	in := stagePDF(t, dir, "single.pdf", 1)
	got, err := PrepareDuplex([]string{in}, dir, DuplexOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Pages != 1 || !got.BlankAdded || got.Odd != "" || got.Even != "" {
		t.Fatalf("unexpected auto result: %+v", got)
	}
	assertDuplexPages(t, got.PDF, 1, 0)
	assertDuplexPages(t, in, 1)
}

func TestDuplexAutoReuse(t *testing.T) {
	for _, pages := range []int{1, 3, 4} {
		dir := t.TempDir()
		in := stagePDF(t, dir, "in.PDF", pages)
		got, err := PrepareDuplex([]string{in}, dir, DuplexOptions{SkipBlank: pages%2 == 1})
		if err != nil || got != (DuplexResult{PDF: in, Pages: pages}) {
			t.Fatalf("%d pages: got %+v, %v", pages, got, err)
		}
	}
}

func TestDuplexManual(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		pages                int
		skip, reverse, blank bool
		odd, even            []int
	}{
		{"forward", 5, false, false, true, []int{1, 3, 5}, []int{2, 4, 0}},
		{"reverse", 5, false, true, true, []int{1, 3, 5}, []int{0, 4, 2}},
		{"no padding", 5, true, true, false, []int{1, 3, 5}, []int{4, 2}},
		{"even total", 6, false, true, false, []int{1, 3, 5}, []int{6, 4, 2}},
		{"one sheet", 1, false, false, false, []int{1}, nil},
		{"odd only", 1, true, false, false, []int{1}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			in := stagePDF(t, dir, "奇数页.pdf", tc.pages)
			opts := DuplexOptions{Manual: true, SkipBlank: tc.skip, ReverseEven: tc.reverse}
			got, err := PrepareDuplex([]string{in}, dir, opts)
			if err != nil {
				t.Fatal(err)
			}
			if got.Pages != tc.pages || got.BlankAdded != tc.blank || got.PDF != "" ||
				got.Odd == in || filepath.Base(got.Odd) != "奇数页.pdf" {
				t.Fatalf("unexpected manual result: %+v", got)
			}
			assertDuplexPages(t, got.Odd, tc.odd...)
			if len(tc.even) == 0 {
				if got.Even != "" {
					t.Fatalf("unexpected even pass: %s", got.Even)
				}
				return
			}
			if filepath.Base(got.Even) != "偶数页.pdf" {
				t.Fatalf("unexpected even path: %s", got.Even)
			}
			assertDuplexPages(t, got.Even, tc.even...)
		})
	}
}

func TestDuplexInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	pdf := stagePDF(t, dir, "good.pdf", 1)
	image := stagePNG(t, dir, "image.png")
	bad := stagePNG(t, dir, "bad.pdf")
	for _, tc := range []struct {
		files []string
		want  error
	}{
		{nil, ErrNoInput},
		{[]string{image}, ErrUnsupported},
		{[]string{pdf, image}, ErrUnsupported},
		{[]string{bad}, ErrInvalidPDF},
		{[]string{pdf, bad}, ErrInvalidPDF},
	} {
		if _, err := PrepareDuplex(tc.files, dir, DuplexOptions{}); !errors.Is(err, tc.want) {
			t.Fatalf("%v: got %v, want %v", tc.files, err, tc.want)
		}
	}
}

func TestDuplexManualKeepsFileBoundaries(t *testing.T) {
	dir := t.TempDir()
	a := stagePDF(t, dir, "a.pdf", 7)
	b := stagePDF(t, dir, "b.pdf", 8)
	got, err := PrepareDuplex([]string{a, b}, dir, DuplexOptions{Manual: true, ReverseEven: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Pages != 15 || !got.BlankAdded {
		t.Fatalf("unexpected result: %+v", got)
	}
	// The blank page belongs to A, so B starts on a fresh sheet.
	assertDuplexPages(t, got.Odd, 1, 3, 5, 7, 1, 3, 5, 7)
	assertDuplexPages(t, got.Even, 8, 6, 4, 2, 0, 6, 4, 2)
}
