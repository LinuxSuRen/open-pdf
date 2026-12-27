package httpapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/linuxsuren/open-pdf/internal/pdfops"
	"github.com/linuxsuren/open-pdf/internal/printing"
)

type printService interface {
	List(context.Context) ([]printing.Printer, error)
	Submit(context.Context, printing.Job) error
}

// A printer belongs to the computer running open-pdf, not necessarily the
// computer running the browser. Require a local peer AND a loopback Host
// (including the port in the origin check). A plain HTML form cannot add the
// custom header. Never infer locality from a proxy's forwarded address.
func localPrintRequest(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || r.Header.Get("X-Open-PDF-Print") != "1" {
		return false
	}
	host := (&url.URL{Host: r.Host}).Hostname()
	if !strings.EqualFold(host, "localhost") && !net.ParseIP(host).IsLoopback() {
		return false
	}
	for key := range r.Header {
		if key == "Forwarded" || key == "Via" || key == "X-Real-Ip" || strings.HasPrefix(key, "X-Forwarded-") {
			return false
		}
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	// Browsers omit Origin for same-origin GET, but send it on POST.
	if r.Method == http.MethodGet && len(r.Header.Values("Origin")) == 0 {
		return true
	}
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	return len(r.Header.Values("Origin")) == 1 && strings.EqualFold(r.Header.Get("Origin"), scheme+r.Host)
}

func (s *Server) handlePrinters(w http.ResponseWriter, r *http.Request) {
	var printers []printing.Printer
	if localPrintRequest(r) {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		list, err := s.printers.List(ctx)
		if err == nil {
			printers = list
		} else if !errors.Is(err, printing.ErrUnavailable) {
			s.log.Warn("list printers", "err", err)
		}
	}
	// Remote clients and missing print services use the browser dialog. Do
	// not disclose even the names or number of the server's queues to them.
	if printers == nil {
		printers = []printing.Printer{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": len(printers) > 0, "printers": printers})
}

// Only explicit submission reaches the spooler. Send the very PDF shown in
// the preview; the scratch file is deleted once the spooler has consumed it.
func (s *Server) handlePrintSubmit(w http.ResponseWriter, r *http.Request) {
	if !localPrintRequest(r) {
		writeError(w, r, http.StatusForbidden, "print_forbidden", "请在本机打开页面，或使用浏览器打印窗口")
		return
	}
	s.withRequestScope(w, r, func(_ string, files []uploadedFile, values url.Values) {
		if len(files) != 1 || files[0].Field != "file" {
			writeError(w, r, http.StatusBadRequest, "invalid_parameter", "请提交本次要打印的一份 PDF")
			return
		}
		job := printing.Job{PrinterID: values.Get("printer_id"), Pass: values.Get("pass"), Binding: values.Get("binding"), Path: files[0].Path}
		if len(values["printer_id"]) != 1 || len(values["pass"]) != 1 || len(values["binding"]) != 1 || job.PrinterID == "" ||
			(job.Pass != "duplex" && job.Pass != "front" && job.Pass != "back" && job.Pass != "single") ||
			(job.Binding != "long" && job.Binding != "short") {
			writeError(w, r, http.StatusBadRequest, "invalid_parameter", "请重新选择打印机和装订边")
			return
		}
		if !pdfops.IsPDFFile(job.Path) {
			writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_file_type", "仅支持打印 PDF 文件")
			return
		}
		if err := pdfops.Validate(job.Path); err != nil {
			s.log.Warn("validate print PDF", "err", err)
			writeError(w, r, http.StatusUnprocessableEntity, "invalid_pdf", "无法读取打印文件，请重新生成预览")
			return
		}
		if orient, err := pdfops.PageOrientation(job.Path); err == nil {
			job.Landscape = orient == "landscape"
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		if err := s.printers.Submit(ctx, job); err != nil {
			s.log.Warn("submit print job", "pass", job.Pass, "err", err)
			switch {
			case errors.Is(err, printing.ErrUnavailable):
				writeError(w, r, http.StatusServiceUnavailable, "printer_unavailable", "本机打印服务不可用，请刷新打印机列表")
			case errors.Is(err, printing.ErrPrinter):
				writeError(w, r, http.StatusNotFound, "printer_not_found", "找不到所选打印机，请刷新列表后重新选择")
			case errors.Is(err, printing.ErrUnsupported):
				writeError(w, r, http.StatusUnprocessableEntity, "print_unsupported", "打印机不支持当前设置，请重新选择打印机")
			case errors.Is(err, context.DeadlineExceeded):
				writeError(w, r, http.StatusGatewayTimeout, "timeout", "提交超时，请先查看系统打印队列，避免重复打印")
			default:
				writeError(w, r, http.StatusBadGateway, "print_failed", "无法确认提交结果，请先检查系统打印队列")
			}
			return
		}
		s.log.Info("print job queued", "pass", job.Pass)
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
	})
}
