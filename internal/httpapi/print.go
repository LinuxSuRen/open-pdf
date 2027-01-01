package httpapi

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/linuxsuren/open-pdf/internal/pdfops"
)

type duplexProfile struct {
	Mode      string `json:"mode"`
	FillBlank string `json:"fill_blank"`
	Order     string `json:"order"`
	Face      string `json:"face"`
	Binding   string `json:"binding"`
}

func parseDuplexProfile(v url.Values) (duplexProfile, bool) {
	p := duplexProfile{
		Mode:      cmp.Or(v.Get("mode"), "auto"),
		FillBlank: cmp.Or(v.Get("fill_blank"), "auto"),
		Order:     cmp.Or(v.Get("order"), "forward"),
		Face:      cmp.Or(v.Get("face"), "down"),
		Binding:   cmp.Or(v.Get("binding"), "long"),
	}
	return p, (p.Mode == "auto" || p.Mode == "manual") &&
		(p.FillBlank == "auto" || p.FillBlank == "never") &&
		(p.Order == "forward" || p.Order == "reverse") &&
		(p.Face == "down" || p.Face == "up") &&
		(p.Binding == "long" || p.Binding == "short")
}

// reverseEven reports whether the back pass must be emitted in reverse page
// order. After the front pass the reinserted stack feeds its last sheet
// first, so printers with natural output order (face-down + forward, or
// face-up + reverse) need the back pass reversed; the mirrored combinations
// keep it forward.
//
// Verified on real hardware: HP LaserJet MFP M132nw (down + forward) and
// HP Smart Tank 510 (up + reverse) both need reversed.
func (p duplexProfile) reverseEven() bool {
	return (p.Face == "down" && p.Order == "forward") || (p.Face == "up" && p.Order == "reverse")
}

type printInstructions struct {
	duplexProfile
	Pages       int      `json:"pages"`
	BlankAdded  bool     `json:"blank_added"`
	ReverseEven bool     `json:"reverse_even"`
	Refeed      []string `json:"refeed,omitempty"`
	Steps       []string `json:"steps"`
}

// The instructions travel with the PDFs so they can be used offline as well.
func (p duplexProfile) instructions(out pdfops.DuplexResult) printInstructions {
	guide := printInstructions{duplexProfile: p, Pages: out.Pages, BlankAdded: out.BlankAdded}
	if out.Even == "" {
		guide.Steps = []string{"单页无需翻纸，只需单面打印「奇数页.pdf」。"}
		return guide
	}
	guide.ReverseEven = p.reverseEven()
	first := 1
	if guide.ReverseEven {
		// Front of the last sheet with a back, including an explicit blank.
		first = 2*(out.Pages/2) - 1
		if out.BlankAdded {
			first = out.Pages
		}
	}
	firstSheet := fmt.Sprintf("第二遍应先送入正面为第 %d 页的纸。", first)
	if out.Pages%2 != 0 && !out.BlankAdded {
		guide.Refeed = append(guide.Refeed, fmt.Sprintf("先取出印有第 %d 页的纸，第二遍结束后放回文末。", out.Pages))
	}
	edge := "长边"
	if p.Binding == "short" {
		edge = "短边"
	}
	firstFile, secondFile := "奇数页.pdf", "偶数页.pdf"
	if p.Face == "up" {
		firstFile, secondFile = secondFile, firstFile
	}
	if p.Face == "up" {
		guide.Refeed = append(guide.Refeed, "印刷面朝上：将整叠纸沿"+edge+"翻面一次，空白面朝上放回，不要逐张倒序。")
	} else {
		guide.Refeed = append(guide.Refeed, "印刷面朝下：整叠保持原序，空白面朝上放回。将沿"+edge+"翻开后的页顶对准纸盒的页顶标记。")
	}
	// Offline API clients still get file-by-file instructions. The Web UI
	// needs just the physical steps between two system print jobs.
	guide.Steps = []string{
		"以下按从顶部取纸、打印朝上的一面说明。" + firstSheet + "不确定时先用测试页校准。",
		"按文件顺序打印「" + firstFile + "」。两遍都选单面、每张一页，已考虑驱动的出纸顺序，不要再勾选「逆序」。",
	}
	guide.Steps = append(guide.Steps, guide.Refeed...)
	guide.Refeed = append(guide.Refeed, firstSheet+"以上按从顶部取纸、打印朝上的一面说明。")
	if out.BlankAdded {
		position := "最后一页"
		if guide.ReverseEven {
			position = "第一页"
		}
		blank := "第二遍的" + position + "为空白，请关闭「跳过空白页」，让空白页也走纸。"
		guide.Refeed = append(guide.Refeed, blank)
		guide.Steps = append(guide.Steps, blank)
	}
	guide.Steps = append(guide.Steps, "按文件顺序单面打印「"+secondFile+"」。", "使用测试页时沿"+edge+"翻开，1 的背面应是 2，3 的背面应是 4，数字都应正立。")
	return guide
}

func (s *Server) handleDuplex(w http.ResponseWriter, r *http.Request) {
	s.withRequestScope(w, r, func(dir string, files []uploadedFile, values url.Values) {
		profile, ok := parseDuplexProfile(values)
		if !ok {
			writeError(w, r, http.StatusBadRequest, "invalid_parameter", "打印选项无效，请重新选择后再试")
			return
		}
		if len(files) == 0 {
			writeError(w, r, http.StatusBadRequest, "no_files", "请至少选择一个 PDF 文件")
			return
		}
		paths := make([]string, len(files))
		for i, f := range files {
			if f.Field != "files" {
				writeError(w, r, http.StatusBadRequest, "invalid_parameter", "请通过 files 字段上传 PDF 文件")
				return
			}
			paths[i] = f.Path
		}
		out, err := pdfops.PrepareDuplex(paths, dir, pdfops.DuplexOptions{
			Manual:      profile.Mode == "manual",
			SkipBlank:   profile.FillBlank == "never",
			ReverseEven: profile.reverseEven(),
		})
		if err != nil {
			s.log.Warn("prepare duplex", "err", err)
			switch {
			case errors.Is(err, pdfops.ErrUnsupported):
				writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_file_type", "双面打印只支持 PDF 文件")
			case errors.Is(err, pdfops.ErrInvalidPDF):
				writeError(w, r, http.StatusUnprocessableEntity, "invalid_pdf", "无法读取 PDF，请确认文件完整且未加密")
			default:
				writeError(w, r, http.StatusUnprocessableEntity, "pdf_operation_failed", "生成打印文件失败，请检查文档后重试")
			}
			return
		}
		if profile.Mode == "auto" {
			s.serveResult(w, r, out.PDF, "duplex.pdf")
			return
		}
		archive := filepath.Join(dir, "duplex.zip")
		if err := packDuplex(archive, out, profile.instructions(out)); err != nil {
			s.log.Error("pack duplex", "err", err)
			writeError(w, r, http.StatusInternalServerError, "internal", "无法打包打印文件，请稍后重试")
			return
		}
		s.serveResult(w, r, archive, "duplex.zip")
	})
}

func packDuplex(archive string, out pdfops.DuplexResult, guide printInstructions) error {
	b, err := json.MarshalIndent(guide, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(archive), "instructions.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	files := []string{out.Odd}
	if out.Even != "" {
		files = append(files, out.Even)
	}
	return zipFiles(archive, append(files, path))
}

func (s *Server) handlePrintTest(w http.ResponseWriter, r *http.Request) {
	s.withRequestDir(w, r, func(dir string) {
		orientation := r.URL.Query().Get("orientation")
		if orientation != "" && orientation != "portrait" && orientation != "landscape" {
			writeError(w, r, http.StatusBadRequest, "invalid_parameter", "方向仅支持 portrait 或 landscape")
			return
		}
		path := filepath.Join(dir, "duplex-test.pdf")
		if err := pdfops.RenderPrintTest(path, orientation); err != nil {
			s.log.Error("render duplex test", "err", err)
			writeError(w, r, http.StatusInternalServerError, "render_failed", "无法生成测试页，请稍后重试")
			return
		}
		s.serveResult(w, r, path, "duplex-test.pdf")
	})
}
