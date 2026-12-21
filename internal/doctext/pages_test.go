package doctext

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestPDFPages(t *testing.T) {
	pdf := []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF")
	n, err := WamPDFPageCount(context.Background(), pdf)
	if errors.Is(err, WamErrNoPDFTool) {
		t.Skip("poppler not installed")
	}
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	jpg, err := WamPDFPage(context.Background(), pdf, 1)
	if err != nil || !bytes.HasPrefix(jpg, []byte{0xff, 0xd8}) {
		t.Fatal(err)
	}
}
