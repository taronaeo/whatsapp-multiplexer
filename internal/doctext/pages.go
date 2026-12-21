package doctext

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// WamMaxPages caps how much of a long PDF can be previewed.
const WamMaxPages = 50

// WamErrNoPDFTool means poppler is not installed on the server.
var WamErrNoPDFTool = errors.New("PDF preview needs poppler-utils on the server")

var (
	wamPagesRe = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)
	// Rendering is heavy for a small server, so only two run at once.
	wamRenderSlots = make(chan struct{}, 2)
)

// wamWithPDF runs fn on a temporary copy of the document.
func wamWithPDF(ctx context.Context, tool string, data []byte, fn func(ctx context.Context, dir, src string) error) error {
	if _, err := exec.LookPath(tool); err != nil {
		return WamErrNoPDFTool
	}
	select {
	case wamRenderSlots <- struct{}{}:
		defer func() { <-wamRenderSlots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "wam-pdf-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		return err
	}
	return fn(ctx, dir, src)
}

// WamPDFPageCount returns how many pages can be previewed.
func WamPDFPageCount(ctx context.Context, data []byte) (pages int, err error) {
	err = wamWithPDF(ctx, "pdfinfo", data, func(ctx context.Context, _, src string) error {
		info, err := exec.CommandContext(ctx, "pdfinfo", src).Output()
		if err != nil {
			return err
		}
		m := wamPagesRe.FindSubmatch(info)
		if m == nil {
			return errors.New("no page count")
		}
		pages, err = strconv.Atoi(string(m[1]))
		return err
	})
	return min(pages, WamMaxPages), err
}

// WamPDFPage renders one page (from 1) as a JPEG.
func WamPDFPage(ctx context.Context, data []byte, page int) (jpg []byte, err error) {
	err = wamWithPDF(ctx, "pdftoppm", data, func(ctx context.Context, dir, src string) error {
		out := filepath.Join(dir, "page")
		n := strconv.Itoa(page)
		if err := exec.CommandContext(ctx, "pdftoppm", "-f", n, "-l", n, "-singlefile", "-jpeg",
			"-scale-to-x", "1240", "-scale-to-y", "-1", src, out).Run(); err != nil {
			return err
		}
		jpg, err = os.ReadFile(out + ".jpg")
		return err
	})
	return jpg, err
}
