package pdfops

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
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

	for page := 1; page <= ctx.PageCount; page++ {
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
		// A single filled seven-point path, no label or extra marker.
		ops := strings.Join(strings.Fields(string(content)), " ")
		if strings.Contains(ops, "BT") || strings.Contains(ops, " re ") ||
			strings.Count(ops, " m ") != 1 || strings.Count(ops, " l ") != 6 || strings.Count(ops, " f ") != 1 {
			t.Fatalf("page %d: expected just one arrow, got %q", page, ops)
		}
		// PDF coordinates increase upwards. The tip must be above the wing.
		_, path, _ := strings.Cut(ops, "q ")
		var x, y, wingX, wingY float64
		if _, err := fmt.Sscanf(path, "%f %f m %f %f l", &x, &y, &wingX, &wingY); err != nil {
			t.Fatalf("page %d: invalid path %q: %v", page, path, err)
		}
		inset := x
		if page > 2 {
			inset = box.Width() - x
		}
		top := box.Height() - y
		if y <= wingY || wingX <= x || top < 30 || top > 72 || inset < 30 || inset > 72 {
			t.Errorf("page %d: wrong arrow direction or corner: %s", page, path)
		}
	}
}

func TestRenderPrintTestWriteError(t *testing.T) {
	if err := RenderPrintTest(t.TempDir()); !errors.Is(err, ErrRenderFailed) {
		t.Fatalf("writing to a directory: got %v, want ErrRenderFailed", err)
	}
}
