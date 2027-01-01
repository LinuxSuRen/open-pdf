package pdfops

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// unicodeCMap returns the first embedded ToUnicode CMap in the stamped PDF.
func unicodeCMap(t *testing.T, path string) string {
	t.Helper()
	ctx, err := api.ReadContextFile(path)
	if err != nil {
		t.Fatalf("read context: %v", err)
	}
	for objNr := 1; objNr <= ctx.MaxObjNr; objNr++ {
		entry, _ := ctx.FindTableEntry(objNr, 0)
		if entry == nil || entry.Free || entry.Object == nil {
			continue
		}
		sd, _, err := ctx.DereferenceStreamDict(entry.Object)
		if err != nil || sd == nil {
			continue
		}
		if err := sd.Decode(); err != nil {
			t.Fatalf("decode stream %d: %v", objNr, err)
		}
		if strings.Contains(string(sd.Content), "/Adobe-Identity-UCS") {
			return string(sd.Content)
		}
	}
	t.Fatal("stamped PDF has no ToUnicode CMap")
	return ""
}

func assertCMapHasRunes(t *testing.T, path, text string) {
	t.Helper()
	cmap := unicodeCMap(t, path)
	for _, r := range text {
		if r == ' ' {
			continue
		}
		want := fmt.Sprintf("> <%04X>", r)
		if !strings.Contains(cmap, want) {
			t.Fatalf("ToUnicode CMap missing %q (%s)", r, want)
		}
	}
}

func hasEmbeddedFont(t *testing.T, path string) bool {
	t.Helper()
	ctx, err := api.ReadContextFile(path)
	if err != nil {
		t.Fatalf("read context: %v", err)
	}
	for objNr := 1; objNr <= ctx.MaxObjNr; objNr++ {
		entry, _ := ctx.FindTableEntry(objNr, 0)
		if entry == nil || entry.Free || entry.Object == nil {
			continue
		}
		o, err := ctx.Dereference(entry.Object)
		if err != nil {
			continue
		}
		if d, ok := o.(types.Dict); ok {
			if _, found := d.Find("FontFile2"); found {
				return true
			}
		}
	}
	return false
}

// pageContentsOf extracts the decoded content stream of every page.
func pageContentsOf(t *testing.T, path string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := api.ExtractContentFile(path, dir, nil, newConf()); err != nil {
		t.Fatalf("extract content of %s: %v", path, err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	out := make([]string, 0, len(files))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	return out
}

// formContentsOf returns the decoded content stream of every form XObject
// in the document.
func formContentsOf(t *testing.T, path string) []string {
	t.Helper()
	ctx, err := api.ReadContextFile(path)
	if err != nil {
		t.Fatalf("read context: %v", err)
	}
	var out []string
	for objNr := 1; objNr <= ctx.MaxObjNr; objNr++ {
		entry, _ := ctx.FindTableEntry(objNr, 0)
		if entry == nil || entry.Free || entry.Object == nil {
			continue
		}
		o, err := ctx.Dereference(entry.Object)
		if err != nil || o == nil {
			continue
		}
		sd, ok := o.(types.StreamDict)
		if !ok {
			continue
		}
		if st := sd.Subtype(); st == nil || *st != "Form" {
			continue
		}
		if err := sd.Decode(); err != nil {
			t.Fatalf("decode form %d: %v", objNr, err)
		}
		out = append(out, string(sd.Content))
	}
	return out
}

func TestAddPageNumbers(t *testing.T) {
	dir := t.TempDir()
	in := stagePDF(t, dir, "doc.pdf", 3)
	out := filepath.Join(dir, "numbered.pdf")

	if err := AddPageNumbers(in, out, PageNumberOptions{}); err != nil {
		t.Fatalf("page numbers: %v", err)
	}
	assertValidPages(t, out, 3)
	if ok, err := hasWatermarks(out); err != nil || !ok {
		t.Fatalf("stamp not detected: ok=%v err=%v", ok, err)
	}

	// Footer layout: horizontal placement matrix and the default 8mm
	// bottom margin (8mm = 22.677pt).
	pages := pageContentsOf(t, out)
	if len(pages) != 3 {
		t.Fatalf("pages = %d, want 3", len(pages))
	}
	for i, p := range pages {
		if !bytes.Contains([]byte(p), []byte("1.00000 0.00000 0.00000 1.00000")) {
			t.Fatalf("page %d: stamp not placed horizontally: %q", i+1, p)
		}
		if !bytes.Contains([]byte(p), []byte("22.67717")) {
			t.Fatalf("page %d: stamp y position is not the 8mm margin: %q", i+1, p)
		}
	}

	// Text round-trip: each page carries its own number rendered with the
	// CJK font, written as UTF-16BE in the form stream. The map-based
	// stamp API writes form objects in map order, so assert order-free.
	forms := formContentsOf(t, out)
	if len(forms) != 3 {
		t.Fatalf("form count = %d, want 3", len(forms))
	}
	assertCMapHasRunes(t, out, "第 1 页，共 3 页")
	if !hasEmbeddedFont(t, out) {
		t.Fatal("page number font is not embedded")
	}

	// The digits really differ per page.
	if forms[0] == forms[1] || forms[1] == forms[2] {
		t.Fatal("per-page forms are identical; numbers did not vary")
	}
}

func TestAddPageNumbersOptions(t *testing.T) {
	dir := t.TempDir()
	in := stagePDF(t, dir, "doc.pdf", 2)
	out := filepath.Join(dir, "numbered.pdf")

	opts := PageNumberOptions{
		Format:   "{p} / {P}",
		Position: "br",
		FontSize: 14,
		MarginMM: 12,
	}
	if err := AddPageNumbers(in, out, opts); err != nil {
		t.Fatalf("page numbers: %v", err)
	}
	assertValidPages(t, out, 2)

	forms := formContentsOf(t, out)
	if len(forms) != 2 {
		t.Fatalf("form count = %d, want 2", len(forms))
	}
	assertCMapHasRunes(t, out, "1 / 2")
	all := []byte(strings.Join(forms, "\n"))
	if !bytes.Contains(all, []byte("/F1 14 Tf")) {
		t.Fatalf("font size 14 not applied: %q", all)
	}

	// 12mm = 34.016pt above the bottom edge.
	for i, p := range pageContentsOf(t, out) {
		if !bytes.Contains([]byte(p), []byte("34.01575")) {
			t.Fatalf("page %d: 12mm margin not applied: %q", i+1, p)
		}
	}
}

func TestAddPageNumbersZeroMargin(t *testing.T) {
	dir := t.TempDir()
	in := stagePDF(t, dir, "doc.pdf", 1)
	out := filepath.Join(dir, "numbered.pdf")

	if err := AddPageNumbers(in, out, PageNumberOptions{MarginSet: true}); err != nil {
		t.Fatal(err)
	}
	for _, page := range pageContentsOf(t, out) {
		if bytes.Contains([]byte(page), []byte("22.67717")) {
			t.Fatalf("explicit zero margin used the default 8mm offset: %q", page)
		}
	}
}

func TestAddPageNumbersSkipFirst(t *testing.T) {
	dir := t.TempDir()
	in := stagePDF(t, dir, "doc.pdf", 3)
	out := filepath.Join(dir, "numbered.pdf")

	if err := AddPageNumbers(in, out, PageNumberOptions{SkipFirst: true}); err != nil {
		t.Fatalf("page numbers: %v", err)
	}
	assertValidPages(t, out, 3)

	// The first page keeps its original content; only pages 2 and 3 are
	// stamped (page 1 still shows "Page 1" and no Fm0 invocation).
	orig := pageContentsOf(t, in)
	got := pageContentsOf(t, out)
	if got[0] != orig[0] {
		t.Fatalf("page 1 changed although SkipFirst is set:\n orig: %q\n got:  %q", orig[0], got[0])
	}
	for i := 1; i < 3; i++ {
		if got[i] == orig[i] {
			t.Fatalf("page %d unchanged although it should be stamped", i+1)
		}
	}
	forms := formContentsOf(t, out)
	if len(forms) != 2 {
		t.Fatalf("form count = %d, want 2", len(forms))
	}
	assertCMapHasRunes(t, out, "第 2 页，共 3 页")
}

func TestAddPageNumbersStartAt(t *testing.T) {
	dir := t.TempDir()
	in := stagePDF(t, dir, "doc.pdf", 2)
	out := filepath.Join(dir, "numbered.pdf")

	if err := AddPageNumbers(in, out, PageNumberOptions{StartAt: 10}); err != nil {
		t.Fatalf("page numbers: %v", err)
	}
	assertCMapHasRunes(t, out, "第 10 页，共 2 页")
}

func TestAddPageNumbersInvalid(t *testing.T) {
	dir := t.TempDir()
	in := stagePDF(t, dir, "doc.pdf", 3)

	cases := []struct {
		name string
		opts PageNumberOptions
	}{
		{"format without placeholders", PageNumberOptions{Format: "第 x 页"}},
		{"bad position", PageNumberOptions{Position: "middle"}},
		{"font too small", PageNumberOptions{FontSize: 3}},
		{"font too big", PageNumberOptions{FontSize: 48}},
		{"margin negative", PageNumberOptions{MarginMM: -1}},
		{"margin too big", PageNumberOptions{MarginMM: 60}},
	}
	for _, tc := range cases {
		out := filepath.Join(dir, "out.pdf")
		err := AddPageNumbers(in, out, tc.opts)
		if !errors.Is(err, ErrInvalidParam) {
			t.Fatalf("%s: err = %v, want ErrInvalidParam", tc.name, err)
		}
	}

	// Single page + skip first: nothing left to stamp.
	one := stagePDF(t, dir, "single.pdf", 1)
	err := AddPageNumbers(one, filepath.Join(dir, "one.pdf"), PageNumberOptions{SkipFirst: true})
	if !errors.Is(err, ErrInvalidParam) {
		t.Fatalf("single page skip first: err = %v, want ErrInvalidParam", err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
