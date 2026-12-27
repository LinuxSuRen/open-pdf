package pdfops

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"golang.org/x/image/font/sfnt"
)

func TestRenderPrintTest(t *testing.T) {
	for _, tc := range []struct {
		orientation string
		w, h        float64
	}{
		{"", 595.28, 841.89},
		{"portrait", 595.28, 841.89},
		{"landscape", 841.89, 595.28},
	} {
		name := tc.orientation
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "test.pdf")
			if err := RenderPrintTest(out, tc.orientation); err != nil {
				t.Fatal(err)
			}
			ctx, err := api.ReadContextFile(out)
			if err != nil {
				t.Fatal(err)
			}
			if ctx.PageCount != 4 {
				t.Fatalf("got %d pages, want 4", ctx.PageCount)
			}
			font, err := sfnt.Parse(mdFontRegular)
			if err != nil {
				t.Fatal(err)
			}

			for page := 1; page <= ctx.PageCount; page++ {
				d, _, attrs, err := ctx.PageDict(page, false)
				if err != nil {
					t.Fatal(err)
				}
				box := attrs.MediaBox
				if math.Abs(box.Width()-tc.w) > 0.5 || math.Abs(box.Height()-tc.h) > 0.5 {
					t.Errorf("page %d: want %gx%g, got %v", page, tc.w, tc.h, box)
				}
				content, err := ctx.PageContent(d, page)
				if err != nil {
					t.Fatal(err)
				}
				// gopdf writes the original font's glyph indices as hex strings.
				glyph, err := font.GlyphIndex(nil, '0'+rune(page))
				if err != nil || glyph == 0 {
					t.Fatalf("page %d: missing digit glyph: %v", page, err)
				}
				ops := strings.Join(strings.Fields(string(content)), " ")
				if !strings.HasSuffix(ops, fmt.Sprintf("[<%04X>] TJ ET", glyph)) || strings.Count(ops, "TJ") != 1 ||
					strings.Contains(ops, " m ") || strings.Contains(ops, " re ") {
					t.Fatalf("page %d: expected only its number, got %q", page, ops)
				}
				var x, y float64
				if _, err := fmt.Sscanf(ops, "BT %f %f TD", &x, &y); err != nil {
					t.Fatalf("page %d: invalid text position %q: %v", page, ops, err)
				}
				// Centered footer: the glyph sits near the bottom of the page.
				if y < 30 || y > 72 {
					t.Errorf("page %d: number not in the bottom footer band: %s", page, ops)
				}
				// Centered horizontally: the left edge of a single narrow digit
				// sits just left of the page midpoint.
				if math.Abs(x-box.Width()/2) > 30 {
					t.Errorf("page %d: number not centered: %s", page, ops)
				}
			}
		})
	}
}

func TestRenderPrintTestWriteError(t *testing.T) {
	if err := RenderPrintTest(t.TempDir(), ""); !errors.Is(err, ErrRenderFailed) {
		t.Fatalf("writing to a directory: got %v, want ErrRenderFailed", err)
	}
}
