package pdfops

import (
	"fmt"
	"os"
	"strconv"

	"github.com/signintech/gopdf"
)

// RenderPrintTest renders the four-page duplex test sheet. orientation is
// "landscape" for a landscape sheet; any other value is portrait.
func RenderPrintTest(outFile, orientation string) error {
	fail := func(op string, err error) error {
		return opErr("print test "+op, fmt.Errorf("%w: %w", ErrRenderFailed, err))
	}
	var pdf gopdf.GoPdf
	paper := mdPageSizes["a4"]
	if orientation == "landscape" {
		paper = gopdf.Rect{W: paper.H, H: paper.W}
	}
	pdf.Start(gopdf.Config{Unit: gopdf.UnitPT, PageSize: paper})
	if err := pdf.AddTTFFontData(mdFontFamily, mdFontRegular); err != nil {
		return fail("font", err)
	}
	if err := pdf.SetFont(mdFontFamily, "", defaultFontSize); err != nil {
		return fail("font", err)
	}

	// Word-style footer: each side shows its page number centered near the
	// bottom, at the default body size.
	const baseline = 68.0
	for page := 1; page <= 4; page++ {
		pdf.AddPage()
		digit := strconv.Itoa(page)
		width, err := pdf.MeasureTextWidth(digit)
		if err != nil {
			return fail("measure", err)
		}
		pdf.SetXY((paper.W-width)/2, paper.H-baseline)
		if err := pdf.Text(digit); err != nil {
			return fail("number", err)
		}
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
