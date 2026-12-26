package pdfops

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func TestRenderPrintTest(t *testing.T) {
	out := filepath.Join(t.TempDir(), "test.pdf")
	if err := RenderPrintTest(out); err != nil {
		t.Fatal(err)
	}
	ctx, err := api.ReadContextFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.PageCount != 4 {
		t.Fatalf("got %d pages, want 4", ctx.PageCount)
	}

	// gopdf writes a single uncompressed ToUnicode range per glyph. Decode
	// the actual page labels without requiring pdftotext on the test host.
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	chars := map[string]rune{}
	for line := range strings.Lines(string(raw)) {
		var first, last, ch rune
		if n, _ := fmt.Sscanf(line, "<%X><%X><%X>", &first, &last, &ch); n == 3 && first == last && first != 0 {
			chars[fmt.Sprintf("%04X", first)] = ch
		}
	}
	label := regexp.MustCompile(`\[<((?:[0-9A-F]{4})+)>\] TJ`)
	marker := regexp.MustCompile(`(?m)^[\d.]+ [\d.]+ [\d.]+ [\d.]+ re f$`)
	for i, side := range []string{"正面", "背面", "正面", "背面"} {
		page := i + 1
		d, _, attrs, err := ctx.PageDict(page, false)
		if err != nil {
			t.Fatal(err)
		}
		box := attrs.MediaBox
		if math.Abs(box.Width()-595.28) > 0.5 || math.Abs(box.Height()-841.89) > 0.5 {
			t.Errorf("page %d: want portrait A4, got %v", page, box)
		}
		content, err := ctx.PageContent(d, page)
		if err != nil {
			t.Fatal(err)
		}
		var x, y, w, h float64
		if _, err := fmt.Sscan(string(marker.Find(content)), &x, &y, &w, &h); err != nil {
			t.Fatalf("page %d: missing filled square", page)
		}
		top := box.Height() - y - h
		if x < 30 || x > 72 || top < 30 || top > 72 || w != h || w < 6 || w > 18 {
			t.Errorf("page %d: invalid top-left marker at (%g, %g), size %gx%g", page, x, top, w, h)
		}
		_, text, _ := strings.Cut(string(content), "BT\n")
		var tx, ty, size float64
		var font int
		if _, err := fmt.Sscanf(text, "%f %f TD\n/F%d %f Tf", &tx, &ty, &font, &size); err != nil {
			t.Fatalf("page %d: missing text position or size: %v", page, err)
		}
		if tx <= x+w || tx > x+w+20 || math.Abs(ty-y) > 4 || size < 12 || size > 14 {
			t.Errorf("page %d: expected a small label beside the square, got (%g, %g) at %g pt", page, tx, ty, size)
		}
		labels := label.FindAllStringSubmatch(text, -1)
		if len(labels) != 1 {
			t.Fatalf("page %d: expected one label, got %d", page, len(labels))
		}
		var decoded strings.Builder
		glyphs := labels[0][1]
		for j := 0; j < len(glyphs); j += 4 {
			decoded.WriteRune(chars[glyphs[j:j+4]])
		}
		got := strings.Join(strings.Fields(decoded.String()), " ")
		if want := fmt.Sprintf("↑ 上 第 %d 页 / 共 4 页 %s", page, side); got != want {
			t.Errorf("page %d: got %q, want %q", page, got, want)
		}
	}
}

func TestRenderPrintTestWriteError(t *testing.T) {
	if err := RenderPrintTest(t.TempDir()); !errors.Is(err, ErrRenderFailed) {
		t.Fatalf("writing to a directory: got %v, want ErrRenderFailed", err)
	}
}
