package pdfops

import (
	"fmt"
	"os"

	"github.com/signintech/gopdf"
)

// RenderPrintTest marks each side with one arrow, without embedding a font.
func RenderPrintTest(outFile string) error {
	fail := func(op string, err error) error {
		return opErr("print test "+op, fmt.Errorf("%w: %w", ErrRenderFailed, err))
	}
	var pdf gopdf.GoPdf
	paper := mdPageSizes["a4"]
	pdf.Start(gopdf.Config{Unit: gopdf.UnitPT, PageSize: paper})

	// Matching corners identify the two sides of a sheet without page labels.
	const top, inset = 42.0, 52.0
	left, right := inset, paper.W-inset
	for _, x := range []float64{left, left, right, right} {
		pdf.AddPage()
		pdf.Polygon([]gopdf.Point{
			{X: x, Y: top},
			{X: x + 9, Y: top + 11}, {X: x + 1.5, Y: top + 11},
			{X: x + 1.5, Y: top + 26}, {X: x - 1.5, Y: top + 26},
			{X: x - 1.5, Y: top + 11}, {X: x - 9, Y: top + 11},
		}, "F")
	}

	// WritePdf calls log.Fatal on compilation errors; keep them request-local.
	data, err := pdf.GetBytesPdfReturnErr()
	if err != nil {
		return fail("render", err)
	}
	if err := os.WriteFile(outFile, data, 0o600); err != nil {
		return fail("write", err)
	}
	return nil
}
