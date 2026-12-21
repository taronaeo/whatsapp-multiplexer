package api

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/taronaeo/whatsapp-multiplexer/internal/auth"
	"github.com/taronaeo/whatsapp-multiplexer/internal/doctext"
)

// wamPDF loads a shared PDF, writing the error response when it cannot.
func (s *WamServer) wamPDF(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	jid, _ := url.PathUnescape(r.PathValue("jid"))
	data, mime, name, err := s.wa.WamMedia(r.Context(), jid, r.PathValue("id"))
	switch {
	case err != nil:
		wamError(w, http.StatusNotFound, "this file is not available")
	case !strings.HasPrefix(mime, "application/pdf") && !strings.HasSuffix(strings.ToLower(name), ".pdf"):
		wamError(w, http.StatusBadRequest, "not a PDF")
	default:
		return data, true
	}
	return nil, false
}

func (s *WamServer) wamPDFError(w http.ResponseWriter, err error) {
	if errors.Is(err, doctext.WamErrNoPDFTool) {
		wamError(w, http.StatusNotImplemented, err.Error())
		return
	}
	s.log.Warn("pdf preview failed", "err", err)
	wamError(w, http.StatusUnprocessableEntity, "this PDF cannot be previewed")
}

// wamPDFInfo says how many pages the preview has.
func (s *WamServer) wamPDFInfo(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	data, ok := s.wamPDF(w, r)
	if !ok {
		return
	}
	pages, err := doctext.WamPDFPageCount(r.Context(), data)
	if err != nil {
		s.wamPDFError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, map[string]int{"pages": pages})
}

// wamPDFPageImage renders one page. Rendering here works on every phone:
// several mobile browsers cannot show a PDF inside a page.
func (s *WamServer) wamPDFPageImage(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	n, err := strconv.Atoi(r.PathValue("page"))
	if err != nil || n < 1 || n > doctext.WamMaxPages {
		wamError(w, http.StatusNotFound, "no such page")
		return
	}
	data, ok := s.wamPDF(w, r)
	if !ok {
		return
	}
	jpg, err := doctext.WamPDFPage(r.Context(), data, n)
	if err != nil {
		s.wamPDFError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	_, _ = w.Write(jpg)
}
