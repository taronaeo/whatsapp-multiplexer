package wa

import (
	"context"
	"os/exec"
	"testing"
)

func TestWamPDFPreview(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("poppler not installed")
	}
	pdf := []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF")
	thumb, pages := wamPDFPreview(context.Background(), pdf)
	if len(thumb) == 0 || pages != 1 {
		t.Fatalf("thumb %d bytes, pages %d", len(thumb), pages)
	}
}
