package pdfops

import (
	"fmt"
	"os"
	"strconv"

	"github.com/signintech/gopdf"
)

// RenderPrintTest prints just the page number on each side of two A4 sheets.
func RenderPrintTest(outFile string) error {
	fail := func(op string, err error) error {
		return opErr("print test "+op, fmt.Errorf("%w: %w", ErrRenderFailed, err))
	}
	var pdf gopdf.GoPdf
	paper := mdPageSizes["a4"]
	pdf.Start(gopdf.Config{Unit: gopdf.UnitPT, PageSize: paper})
	if err := pdf.AddTTFFontData(mdFontFamily, mdFontRegular); err != nil {
		return fail("font", err)
	}
	if err := pdf.SetFont(mdFontFamily, "", 36); err != nil {
		return fail("font", err)
	}

	// Keep 1/2 in the upper left and 3/4 in the upper right when read upright.
	const inset, baseline = 42.0, 68.0
	for page := 1; page <= 4; page++ {
		pdf.AddPage()
		digit := strconv.Itoa(page)
		x := inset
		if page > 2 {
			width, err := pdf.MeasureTextWidth(digit)
			if err != nil {
				return fail("measure", err)
			}
			x = paper.W - inset - width
		}
		pdf.SetXY(x, baseline)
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
