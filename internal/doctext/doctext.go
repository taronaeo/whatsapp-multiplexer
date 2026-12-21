// Package doctext pulls the plain text out of a document, so it can be
// summarised. Files come from anyone who messages the number, so every step is
// bounded in size and time.
package doctext

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// WamMaxChars is how much text is kept from the start of a document.
const WamMaxChars = 8000

const wamMaxRead = 2 << 20 // most bytes unpacked from any one part

// WamErrUnsupported means the file type has no text we can read.
var WamErrUnsupported = errors.New("can't read text from this file type")

// WamExtract returns the start of the document's text ("" for example for a
// scanned PDF). PDFs need poppler's pdftotext on the server.
func WamExtract(ctx context.Context, name, mime string, data []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	var text string
	var err error
	switch {
	case ext == ".pdf" || mime == "application/pdf":
		text, err = wamPDF(ctx, data)
	case ext == ".docx":
		text, err = wamZip(data, "word/document.xml")
	case ext == ".xlsx":
		text, err = wamZip(data, "xl/sharedStrings.xml", "xl/worksheets/")
	case ext == ".pptx":
		text, err = wamZip(data, "ppt/slides/")
	case ext == ".odt" || ext == ".ods" || ext == ".odp":
		text, err = wamZip(data, "content.xml")
	case strings.HasPrefix(mime, "text/") || ext == ".txt" || ext == ".csv" || ext == ".md":
		head := data[:min(len(data), WamMaxChars*4)]
		text = strings.ToValidUTF8(string(head), "")
	default:
		return "", WamErrUnsupported
	}
	if err != nil {
		return "", err
	}
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > WamMaxChars {
		text = string([]rune(text)[:WamMaxChars])
	}
	return text, nil
}

func wamPDF(ctx context.Context, data []byte) (string, error) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", errors.New("install poppler-utils on the server to summarise PDFs")
	}
	dir, err := os.MkdirTemp("", "wam-doc-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	src, out := filepath.Join(dir, "in.pdf"), filepath.Join(dir, "out.txt")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		return "", err
	}
	if err := exec.CommandContext(ctx, bin, "-l", "5", "-enc", "UTF-8", src, out).Run(); err != nil {
		return "", errors.New("this PDF can't be read (it may be damaged or password protected)")
	}
	f, err := os.Open(out)
	if err != nil {
		return "", err
	}
	defer f.Close()
	text, err := io.ReadAll(io.LimitReader(f, WamMaxChars*4))
	return strings.ToValidUTF8(string(text), ""), err
}

// wamZip reads the XML parts of an Office file whose names start with one of prefixes.
func wamZip(data []byte, prefixes ...string) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("this file is damaged or password protected")
	}
	var b strings.Builder
	for _, prefix := range prefixes {
		var parts []*zip.File
		for _, f := range z.File {
			if strings.HasPrefix(f.Name, prefix) && strings.HasSuffix(f.Name, ".xml") {
				parts = append(parts, f)
			}
		}
		sort.Slice(parts, func(i, j int) bool {
			a, b := parts[i].Name, parts[j].Name
			return len(a) < len(b) || len(a) == len(b) && a < b // slide2 before slide10
		})
		for _, f := range parts {
			if b.Len() >= WamMaxChars*4 {
				return b.String(), nil
			}
			r, err := f.Open()
			if err != nil {
				return "", err
			}
			d := xml.NewDecoder(io.LimitReader(r, wamMaxRead))
			for b.Len() < WamMaxChars*4 {
				tok, err := d.Token()
				if err != nil {
					break
				}
				switch t := tok.(type) {
				case xml.CharData:
					b.Write(t)
				case xml.EndElement: // words in separate cells or paragraphs stay separate
					if n := t.Name.Local; n == "p" || n == "c" || n == "si" {
						b.WriteByte(' ')
					}
				}
			}
			r.Close()
		}
	}
	return b.String(), nil
}
