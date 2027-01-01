package pdfops

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// DuplexOptions controls padding and the page order for manual duplex printing.
type DuplexOptions struct {
	Manual      bool
	SkipBlank   bool
	ReverseEven bool
}

// DuplexResult contains either the combined PDF or the separate print passes.
type DuplexResult struct {
	PDF, Odd, Even string
	Pages          int // before padding
	BlankAdded     bool
}

// PrepareDuplex joins PDFs in input order and optionally splits them into
// front and back passes. The caller owns dir and cleans it up after use.
func PrepareDuplex(inFiles []string, dir string, opts DuplexOptions) (DuplexResult, error) {
	if len(inFiles) == 0 {
		return DuplexResult{}, ErrNoInput
	}
	for _, in := range inFiles {
		if !IsPDFFile(in) {
			return DuplexResult{}, fmt.Errorf("%q: %w (expected pdf)", filepath.Base(in), ErrUnsupported)
		}
	}

	// Keep even identically named inputs separate from the output files.
	out, err := os.MkdirTemp(dir, "duplex-")
	if err != nil {
		return DuplexResult{}, opErr("duplex", err)
	}
	src := inFiles[0]
	originalPages := 0
	paddedPerFile := false
	if len(inFiles) > 1 && opts.Manual {
		// Pad each document before concatenating. This keeps a document's last
		// page from sharing a sheet with the first page of the next document.
		// It also makes A7+B8 occupy four sheets each in a duplex job.
		sources := make([]string, 0, len(inFiles))
		for i, in := range inFiles {
			count, err := PageCount(in)
			if err != nil {
				return DuplexResult{}, fmt.Errorf("%w: %v", ErrInvalidPDF, err)
			}
			originalPages += count
			part := in
			if count%2 != 0 && !opts.SkipBlank {
				part = filepath.Join(out, fmt.Sprintf("padded-%03d.pdf", i))
				if err := api.InsertPagesFile(in, part, []string{strconv.Itoa(count)}, false, nil, newConf()); err != nil {
					return DuplexResult{}, opErr("duplex padding", err)
				}
				paddedPerFile = true
			}
			sources = append(sources, part)
		}
		src = filepath.Join(out, "merged.pdf")
		if err := Merge(sources, src); err != nil {
			return DuplexResult{}, err
		}
	} else if len(inFiles) > 1 {
		src = filepath.Join(out, "merged.pdf")
		if err := Merge(inFiles, src); err != nil {
			return DuplexResult{}, err
		}
	}

	// PageCount also validates the PDF, so a single input needs no rewrite.
	n, err := PageCount(src)
	if err != nil {
		return DuplexResult{}, fmt.Errorf("%w: %v", ErrInvalidPDF, err)
	}
	if n < 1 {
		return DuplexResult{}, fmt.Errorf("%w: no pages", ErrInvalidPDF)
	}
	// A one-page manual job has no back pass, even with padding enabled.
	pad := n%2 != 0 && !opts.SkipBlank && !(opts.Manual && n == 1)
	pages := n
	blankAdded := pad
	if len(inFiles) > 1 && opts.Manual {
		pages = originalPages
		blankAdded = paddedPerFile
	}
	result := DuplexResult{Pages: pages, BlankAdded: blankAdded}
	if pad {
		padded := filepath.Join(out, "padded.pdf")
		// A nil page configuration copies the selected page's MediaBox.
		if err := api.InsertPagesFile(src, padded, []string{strconv.Itoa(n)}, false, nil, newConf()); err != nil {
			return DuplexResult{}, opErr("duplex padding", err)
		}
		src = padded
		n++
	}
	if !opts.Manual {
		result.PDF = src
		return result, nil
	}

	result.Odd = filepath.Join(out, "奇数页.pdf")
	if err := collectPages(src, result.Odd, []string{"odd"}); err != nil {
		return DuplexResult{}, opErr("duplex odd pages", err)
	}
	if n == 1 {
		return result, nil
	}
	even := []string{"even"}
	if opts.ReverseEven {
		even = make([]string, 0, n/2)
		for i := n / 2; i > 0; i-- {
			even = append(even, strconv.Itoa(i*2))
		}
	}
	result.Even = filepath.Join(out, "偶数页.pdf")
	if err := collectPages(src, result.Even, even); err != nil {
		return DuplexResult{}, opErr("duplex even pages", err)
	}
	return result, nil
}

// collectPages retries extraction after removing a malformed named-destination
// tree. Named destinations are navigation metadata and are irrelevant to
// printed pages, while some PDFs contain stale references that pdfcpu cannot
// migrate during page extraction.
func collectPages(src, dst string, pages []string) error {
	err := api.CollectFile(src, dst, pages, newConf())
	if err == nil || !strings.Contains(err.Error(), "named destination") {
		if err != nil {
			return opErr("duplex collect", err)
		}
		return nil
	}
	clean := dst + ".clean.pdf"
	defer os.Remove(clean)
	ctx, readErr := api.ReadContextFile(src)
	if readErr != nil {
		return opErr("duplex collect", err)
	}
	ctx.RootDict.Delete("Names")
	ctx.Names = nil
	if writeErr := api.WriteContextFile(ctx, clean); writeErr != nil {
		return opErr("duplex collect", err)
	}
	if retryErr := api.CollectFile(clean, dst, pages, newConf()); retryErr != nil {
		return opErr("duplex collect", retryErr)
	}
	return nil
}
