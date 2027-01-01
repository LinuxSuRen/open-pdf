package pdfops

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Page numbers carry arbitrary text (e.g. "第 1 页"), so the stamp needs a
// font with CJK glyphs. The embedded Noto Sans SC is installed as a pdfcpu
// user font once per process; pdfcpu subsets it on embed, keeping output
// size proportional to the glyphs actually used.
//
// pdfcpu resolves user fonts through the global font.UserFontDir, so the
// install points that at a private scratch dir and reloads the registry.
// The usable font name is the TTF's internal PostScript name, discovered
// from the (exclusive) directory after install.
var (
	pnFontOnce sync.Once
	pnFont     string
	pnFontErr  error
)

func installPageNumberFont() (string, error) {
	pnFontOnce.Do(func() {
		dir, err := os.MkdirTemp("", "openpdf-fonts-")
		if err != nil {
			pnFontErr = fmt.Errorf("create font dir: %w", err)
			return
		}
		font.UserFontDir = dir
		if err := font.InstallFontFromBytes(dir, "NotoSansSC-Regular", mdFontRegular); err != nil {
			pnFontErr = fmt.Errorf("install user font: %w", err)
			return
		}
		if err := font.ReloadUserFonts(); err != nil {
			pnFontErr = fmt.Errorf("load user fonts: %w", err)
			return
		}
		names, err := font.UserFontNames()
		if err != nil || len(names) == 0 {
			pnFontErr = fmt.Errorf("user font not registered after install: %v", err)
			return
		}
		pnFont = names[0]
	})
	return pnFont, pnFontErr
}

// PageNumberOptions describes a footer/header page numbering pass.
type PageNumberOptions struct {
	// Format is the per-page text template; {p} is replaced with the page
	// number and {P} with the total page count. At least one placeholder
	// is required. Default: "第 {p} 页，共 {P} 页".
	Format string
	// Position anchor: bc (default), br, bl, tc, tr, tl.
	Position string
	// FontSize in points (default 10).
	FontSize float64
	// MarginMM is the distance from the page edge in millimeters
	// (default 8). Set MarginSet when an explicit zero is requested.
	MarginMM float64
	// MarginSet distinguishes an explicit MarginMM=0 from an omitted value.
	MarginSet bool
	// StartAt is the number shown on the first stamped page (default 1);
	// useful when the document is an excerpt of a larger work.
	StartAt int
	// SkipFirst leaves the first page unnumbered (cover pages).
	SkipFirst bool
}

// pnPositions maps the supported anchors to their vertical offset sign:
// bottom anchors move up from the edge, top anchors move down.
var pnPositions = map[string]float64{
	"bc": 1, "bl": 1, "br": 1,
	"tc": -1, "tl": -1, "tr": -1,
}

const (
	pnDefaultFormat   = "第 {p} 页，共 {P} 页"
	pnDefaultFontSize = 10.0
	pnDefaultMarginMM = 8.0
	pnMinFontSize     = 6.0
	pnMaxFontSize     = 36.0
	pnMaxMarginMM     = 40.0
	ptPerMM           = 72.0 / 25.4
)

// AddPageNumbers stamps page numbers onto the PDF at inFile and writes the
// result to outFile.
func AddPageNumbers(inFile, outFile string, o PageNumberOptions) error {
	format := strings.TrimSpace(o.Format)
	if format == "" {
		format = pnDefaultFormat
	}
	if !strings.Contains(format, "{p}") && !strings.Contains(format, "{P}") {
		return fmt.Errorf("%w: 格式需包含 {p} 或 {P} 占位符", ErrInvalidParam)
	}

	position := strings.ToLower(strings.TrimSpace(o.Position))
	if position == "" {
		position = "bc"
	}
	sign, ok := pnPositions[position]
	if !ok {
		return fmt.Errorf("%w: 位置仅支持 bc、br、bl、tc、tr、tl", ErrInvalidParam)
	}

	fontSize := o.FontSize
	if fontSize == 0 {
		fontSize = pnDefaultFontSize
	}
	if fontSize < pnMinFontSize || fontSize > pnMaxFontSize {
		return fmt.Errorf("%w: 字号需在 %g 到 %g 磅之间", ErrInvalidParam, pnMinFontSize, pnMaxFontSize)
	}

	margin := o.MarginMM
	if margin == 0 && !o.MarginSet {
		margin = pnDefaultMarginMM
	}
	if margin < 0 || margin > pnMaxMarginMM {
		return fmt.Errorf("%w: 页边距需在 0 到 %g 毫米之间", ErrInvalidParam, pnMaxMarginMM)
	}

	start := o.StartAt
	if start == 0 {
		start = 1
	}

	fontName, err := installPageNumberFont()
	if err != nil {
		return opErr("page numbers", err)
	}

	total, err := api.PageCountFile(inFile)
	if err != nil {
		return opErr("page numbers", err)
	}

	// rotation:0 disables pdfcpu's default diagonal layout so numbers sit
	// horizontally like a footer/header; scalefactor:1 abs keeps the font
	// at the requested point size instead of pdfcpu's default relative
	// scaling (which would blow text up to scale × page width). Leaving the
	// script unspecified makes pdfcpu embed a subset of the installed font.
	desc := fmt.Sprintf(
		"points:%g,fontname:%s,position:%s,rotation:0,scalefactor:1 abs,offset:0 %g",
		fontSize, fontName, position, sign*margin*ptPerMM)

	m := make(map[int]*model.Watermark, total)
	for page := 1; page <= total; page++ {
		if o.SkipFirst && page == 1 {
			continue
		}
		text := pnRender(format, start+page-1, total)
		wm, err := api.TextWatermark(text, desc, true, false, types.POINTS)
		if err != nil {
			return opErr("page numbers", err)
		}
		m[page] = wm
	}
	if len(m) == 0 {
		return fmt.Errorf("%w: 只有一页且勾选了跳过首页，没有可加页码的页面", ErrInvalidParam)
	}

	if err := api.AddWatermarksMapFile(inFile, outFile, m, newConf()); err != nil {
		return opErr("page numbers", err)
	}
	return nil
}

// pnRender substitutes the page placeholders in the format template.
func pnRender(format string, page, total int) string {
	s := strings.ReplaceAll(format, "{p}", strconv.Itoa(page))
	return strings.ReplaceAll(s, "{P}", strconv.Itoa(total))
}
