package wa

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

var wamPagesRe = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)

// wamPDFPreview makes the first-page thumbnail and page count of a PDF staff
// are sending, using poppler (pdftoppm, pdfinfo) when the server has it.
// Without it the PDF is sent with no preview. Only used on our own uploads:
// received documents carry the preview their sender made.
func wamPDFPreview(ctx context.Context, data []byte) (thumb []byte, pages uint32) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "wam-pdf-*")
	if err != nil {
		return nil, 0
	}
	defer os.RemoveAll(dir)
	src, out := filepath.Join(dir, "in.pdf"), filepath.Join(dir, "page")
	if os.WriteFile(src, data, 0o600) != nil {
		return nil, 0
	}
	if info, err := exec.CommandContext(ctx, "pdfinfo", src).Output(); err == nil {
		if m := wamPagesRe.FindSubmatch(info); m != nil {
			n, _ := strconv.ParseUint(string(m[1]), 10, 32)
			pages = uint32(n)
		}
	}
	if exec.CommandContext(ctx, "pdftoppm", "-f", "1", "-l", "1", "-singlefile", "-jpeg", "-scale-to", "480", src, out).Run() != nil {
		return nil, pages
	}
	jpg, err := os.ReadFile(out + ".jpg")
	if err != nil || !bytes.HasPrefix(jpg, []byte{0xff, 0xd8}) {
		return nil, pages
	}
	return jpg, pages
}
