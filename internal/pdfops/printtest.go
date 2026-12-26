package pdfops

import (
	"fmt"
	"os"

	"github.com/signintech/gopdf"
)

// RenderPrintTest writes two pairs of A4 pages for checking duplex feed and orientation.
func RenderPrintTest(outFile string) error {
	fail := func(op string, err error) error {
		return opErr("print test "+op, fmt.Errorf("%w: %w", ErrRenderFailed, err))
	}
	var pdf gopdf.GoPdf
	pdf.Start(gopdf.Config{Unit: gopdf.UnitPT, PageSize: mdPageSizes["a4"]})
	if err := pdf.AddTTFFontData(mdFontFamily, mdFontRegular); err != nil {
		return fail("font", err)
	}
	if err := pdf.SetFontWithStyle(mdFontFamily, gopdf.Regular, 14); err != nil {
		return fail("font", err)
	}

	// Keep all ink in one line near the top left so the paper can be reused.
	const pages, margin, square = 4, 42, 12
	for page := 1; page <= pages; page++ {
		pdf.AddPage()
		if err := pdf.RectFromUpperLeftWithOpts(gopdf.DrawableRectOptions{
			X: margin, Y: margin,
			Rect:       gopdf.Rect{W: square, H: square},
			PaintStyle: gopdf.FillPaintStyle,
		}); err != nil {
			return fail("marker", err)
		}
		side := "正面"
		if page%2 == 0 {
			side = "背面"
		}
		pdf.SetXY(margin+square+8, margin+square)
		if err := pdf.Text(fmt.Sprintf("↑ 上    第 %d 页 / 共 %d 页    %s", page, pages, side)); err != nil {
			return fail("label", err)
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
