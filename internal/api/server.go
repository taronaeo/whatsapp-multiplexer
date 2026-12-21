// Package api serves the REST API, the WebSocket event stream and the embedded SPA.
package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	gomime "mime"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/taronaeo/whatsapp-multiplexer/internal/audit"
	"github.com/taronaeo/whatsapp-multiplexer/internal/auth"
	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/contacts"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
	"github.com/taronaeo/whatsapp-multiplexer/internal/wa"
)

// WamMessenger is the WhatsApp side the API needs (implemented by *wa.WamClient).
type WamMessenger interface {
	WamSendText(ctx context.Context, actor core.WamActor, chat, text, quotedID string) (*core.WamMessage, error)
	WamEditText(ctx context.Context, actor core.WamActor, chat, id, text string) error
	WamRevoke(ctx context.Context, actor core.WamActor, chat, id string) error
	WamReact(ctx context.Context, actor core.WamActor, chat, id, emoji string) error
	WamMarkRead(ctx context.Context, actor core.WamActor, chat string) error
	WamStatus() wa.WamStatus
	WamProfile(ctx context.Context) (wa.WamProfile, error)
	WamProfilePhoto(ctx context.Context) ([]byte, error)
	WamChatPhoto(ctx context.Context, chat string) ([]byte, error)
	WamChatPhotoFull(ctx context.Context, chat string) ([]byte, error)
	WamMedia(ctx context.Context, chat, id string) ([]byte, string, string, error)
	WamSendMedia(ctx context.Context, actor core.WamActor, chat, caption, quotedID string, att core.WamAttachment) (*core.WamMessage, error)
	WamSendPoll(ctx context.Context, actor core.WamActor, chat, question string, options []string, multiple bool) (*core.WamMessage, error)
	WamVotePoll(ctx context.Context, actor core.WamActor, chat, id string, options []string) error
	WamSendEvent(ctx context.Context, actor core.WamActor, chat string, in wa.WamEventInput) (*core.WamMessage, error)
	WamRespondEvent(ctx context.Context, actor core.WamActor, chat, id, response string) error
	WamSendContact(ctx context.Context, actor core.WamActor, chat, name, phone string) (*core.WamMessage, error)
	WamChatInfo(ctx context.Context, chat string) (*core.WamChatInfo, error)
	WamNameChats(ctx context.Context, chats []*core.WamChat)
	WamNameMessages(ctx context.Context, msgs []*core.WamMessage)
	WamPhoneContacts(ctx context.Context) []core.WamContact
	WamGroupParticipants(ctx context.Context, chat string) ([]core.WamParticipant, error)
	WamStartPairing(ctx context.Context, actor core.WamActor) error
	WamPairPhone(ctx context.Context, actor core.WamActor, phone string) (string, error)
	WamLogout(ctx context.Context, actor core.WamActor) error
}

// WamUserResolver resolves the signed-in user (implemented by *auth.WamAuth).
type WamUserResolver interface {
	WamUserFromRequest(r *http.Request) (*auth.WamUser, error)
	WamHandleLogin(w http.ResponseWriter, r *http.Request)
	WamHandleCallback(w http.ResponseWriter, r *http.Request)
	WamHandleLogout(w http.ResponseWriter, r *http.Request)
}

type WamServer struct {
	cfg     *config.WamConfig
	store   *store.WamStore
	auditor *audit.WamAuditor
	auth    WamUserResolver
	wa      WamMessenger
	hub     *WamHub
	static  fs.FS
	log     *slog.Logger
	hooks   WamHookManager
	pushKey string // VAPID public key
	hookEnv hooks.WamHookEnv
	icons   atomic.Pointer[wamIconSet] // the org's icons, once loaded
}

// WamHookManager switches hooks on and off (implemented by *hooks.WamDispatcher).
type WamHookManager interface {
	WamStatuses() []hooks.WamHookStatus
	WamEnable(ctx context.Context, env hooks.WamHookEnv, name string) error
	WamDisable(name string) error
	WamIsOn(name string) bool
}

// WamSetHooks enables Settings → Hooks.
func (s *WamServer) WamSetHooks(m WamHookManager, env hooks.WamHookEnv) {
	s.hooks, s.hookEnv = m, env
}

func WamNewServer(cfg *config.WamConfig, st *store.WamStore, auditor *audit.WamAuditor, a WamUserResolver, m WamMessenger, hub *WamHub, static fs.FS, log *slog.Logger) *WamServer {
	return &WamServer{cfg: cfg, store: st, auditor: auditor, auth: a, wa: m, hub: hub, static: static, log: log}
}

// WamHandler builds the full HTTP handler.
func (s *WamServer) WamHandler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /auth/login", s.auth.WamHandleLogin)
	mux.HandleFunc("GET /auth/callback", s.auth.WamHandleCallback)
	mux.Handle("POST /auth/logout", s.wamCSRF(http.HandlerFunc(s.auth.WamHandleLogout)))

	mux.HandleFunc("GET /api/config/public", s.wamPublicConfig)
	mux.Handle("GET /api/me", s.wamUser(s.wamMe))
	mux.Handle("GET /api/chats", s.wamUser(s.wamListChats))
	mux.Handle("GET /api/chats/{jid}/messages", s.wamUser(s.wamListMessages))
	mux.Handle("POST /api/chats/{jid}/messages", s.wamUser(s.wamSend))
	mux.Handle("POST /api/chats/{jid}/read", s.wamUser(s.wamRead))
	mux.Handle("PATCH /api/chats/{jid}/messages/{id}", s.wamUser(s.wamEdit))
	mux.Handle("GET /api/scheduled", s.wamUser(s.wamScheduledList))
	mux.Handle("POST /api/chats/{jid}/polls", s.wamUser(s.wamSendPoll))
	mux.Handle("POST /api/chats/{jid}/messages/{id}/vote", s.wamUser(s.wamVotePoll))
	mux.Handle("POST /api/chats/{jid}/events", s.wamUser(s.wamSendEvent))
	mux.Handle("GET /api/calls", s.wamUser(s.wamListCalls))
	mux.Handle("GET /api/chats/{jid}/info", s.wamUser(s.wamChatInfo))
	mux.Handle("GET /api/chats/{jid}/media", s.wamUser(s.wamChatMedia))
	mux.Handle("GET /api/chats/{jid}/search", s.wamUser(s.wamSearchChat))
	mux.Handle("POST /api/chats/{jid}/messages/{id}/rsvp", s.wamUser(s.wamRespondEvent))
	mux.Handle("POST /api/chats/{jid}/contact-cards", s.wamUser(s.wamSendContact))
	mux.Handle("POST /api/chats/{jid}/scheduled", s.wamUser(s.wamSchedule))
	mux.Handle("DELETE /api/scheduled/{id}", s.wamUser(s.wamScheduledCancel))
	mux.Handle("DELETE /api/chats/{jid}/messages/{id}", s.wamUser(s.wamRevoke))
	mux.Handle("POST /api/chats/{jid}/messages/{id}/react", s.wamUser(s.wamReact))
	mux.Handle("GET /api/chats/{jid}/messages/{id}/attribution", s.wamUser(s.wamAttribution))
	mux.Handle("GET /api/wa/status", s.wamUser(s.wamWAStatus))
	mux.Handle("GET /api/wa/profile", s.wamUser(s.wamWAProfile))
	mux.Handle("GET /api/wa/profile/photo", s.wamUser(s.wamWAProfilePhoto))
	mux.Handle("GET /api/chats/{jid}/photo", s.wamUser(s.wamChatPhoto))
	mux.Handle("GET /api/chats/{jid}/messages/{id}/media", s.wamUser(s.wamMessageMedia))

	mux.Handle("GET /api/push", s.wamUser(s.wamPushInfo))
	mux.Handle("POST /api/push", s.wamUser(s.wamPushSubscribe))
	mux.Handle("DELETE /api/push", s.wamUser(s.wamPushUnsubscribe))
	mux.Handle("GET /api/chats/{jid}/messages/{id}/pdf", s.wamUser(s.wamPDFInfo))
	mux.Handle("GET /api/chats/{jid}/messages/{id}/pdf/{page}", s.wamUser(s.wamPDFPageImage))
	mux.Handle("GET /api/contacts", s.wamUser(s.wamListContacts))
	mux.Handle("GET /api/lists", s.wamUser(s.wamListLists))
	mux.Handle("POST /api/lists", s.wamAdmin(s.wamSaveList))
	mux.Handle("PUT /api/lists/{id}", s.wamAdmin(s.wamSaveList))
	mux.Handle("DELETE /api/lists/{id}", s.wamAdmin(s.wamDeleteList))
	mux.Handle("POST /api/lists/{id}/send", s.wamUser(s.wamSendList))
	mux.Handle("GET /api/wa/contacts", s.wamUser(s.wamPhoneContacts))
	mux.Handle("GET /api/chats/{jid}/participants", s.wamUser(s.wamParticipants))
	mux.Handle("PUT /api/chats/{jid}/moderation", s.wamAdmin(s.wamSetModeration))
	mux.Handle("POST /api/contacts", s.wamAdmin(s.wamSaveContact))
	mux.Handle("POST /api/contacts/import", s.wamAdmin(s.wamImportContacts))
	mux.Handle("DELETE /api/contacts/{jid}", s.wamAdmin(s.wamDeleteContact))

	mux.Handle("POST /api/admin/wa/pair", s.wamAdmin(s.wamPair))
	mux.Handle("POST /api/admin/wa/pair-phone", s.wamAdmin(s.wamPairPhone))
	mux.Handle("POST /api/admin/wa/logout", s.wamAdmin(s.wamWALogout))
	mux.Handle("GET /api/admin/hooks", s.wamAdmin(s.wamHookList))
	mux.Handle("PUT /api/admin/hooks/{name}", s.wamAdmin(s.wamHookSwitch))
	mux.Handle("GET /api/admin/access", s.wamAdmin(s.wamAccessList))
	mux.Handle("POST /api/admin/access", s.wamAdmin(s.wamAccessAdd))
	mux.Handle("DELETE /api/admin/access/{email}", s.wamAdmin(s.wamAccessRevoke))
	mux.Handle("GET /api/admin/audit", s.wamAdmin(s.wamAuditList))
	mux.Handle("GET /api/admin/audit.csv", s.wamAdmin(s.wamAuditCSV))
	mux.Handle("GET /api/admin/audit/verify", s.wamAdmin(s.wamAuditVerify))

	mux.HandleFunc("GET /ws", s.wamWebSocket)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /manifest.webmanifest", s.wamManifest)
	mux.Handle("GET /", s.wamSPA())

	return s.wamSecurityHeaders(mux)
}

// ---- middleware ----

// wamCSP is the page's content security policy. With Google Drive on, Google's
// sign-in and Picker scripts, frames and API are allowed too.
func (s *WamServer) wamCSP() string {
	script, style, connect, frame := "'self'", "'self' 'unsafe-inline'", "'self'", "'none'"
	if s.cfg.WamDriveOn() {
		script += " https://apis.google.com https://accounts.google.com"
		style += " https://accounts.google.com"
		connect += " https://www.googleapis.com https://content.googleapis.com https://accounts.google.com"
		frame = "https://docs.google.com https://drive.google.com https://accounts.google.com https://content.googleapis.com"
	}
	return "default-src 'self'; script-src " + script + "; style-src " + style + "; img-src 'self' data: blob: https:; media-src 'self' blob:; connect-src " + connect +
		"; frame-src " + frame + "; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
}

func (s *WamServer) wamSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", s.wamCSP())
		if s.cfg.WamSecureCookies() {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// wamCSRF requires a custom header on state-changing requests. Browsers cannot
// send custom headers cross-site without a CORS preflight, which we never allow.
func (s *WamServer) wamCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Requested-With") != "wam" {
			wamError(w, http.StatusForbidden, "missing CSRF header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type wamHandlerFunc func(w http.ResponseWriter, r *http.Request, u *auth.WamUser)

func (s *WamServer) wamUser(fn wamHandlerFunc) http.Handler {
	return s.wamCSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.auth.WamUserFromRequest(r)
		if err != nil {
			wamError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		fn(w, r.WithContext(auth.WamWithUser(r.Context(), u)), u)
	}))
}

func (s *WamServer) wamAdmin(fn wamHandlerFunc) http.Handler {
	return s.wamUser(func(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
		if !u.IsAdmin {
			_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "auth.admin_denied", r.URL.Path, nil)
			wamError(w, http.StatusForbidden, "admin only")
			return
		}
		fn(w, r, u)
	})
}

// ---- helpers ----

func wamJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func wamError(w http.ResponseWriter, status int, msg string) {
	wamJSON(w, status, map[string]string{"error": msg})
}

func wamDecode(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

// wamActionError maps action errors to HTTP status codes.
func (s *WamServer) wamActionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.WamErrNotFound):
		wamError(w, http.StatusNotFound, "message not found")
	case errors.Is(err, wa.WamErrNotConnected):
		wamError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, wa.WamErrNotGroupAdmin), errors.Is(err, wa.WamErrCannotRevoke), errors.Is(err, wa.WamErrNotOwn):
		wamError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, wa.WamErrMediaTooBig):
		wamError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, wa.WamErrEditWindow), errors.Is(err, wa.WamErrAlreadyPaired), errors.Is(err, wa.WamErrNotPairing):
		wamError(w, http.StatusConflict, err.Error())
	default:
		s.log.Warn("action failed", "err", err)
		wamError(w, http.StatusBadRequest, err.Error())
	}
}

// wamPublicMessage hides the content of deleted messages from the UI.
func wamPublicMessage(m *core.WamMessage) *core.WamMessage {
	if m.RevokedAt != nil {
		c := *m
		c.Text, c.QuotedText, c.Translation, c.Summary = "", "", "", ""
		c.WamExtra, c.Poll, c.Document, c.Audio = core.WamExtra{}, nil, nil, nil
		return &c
	}
	return m
}

func wamChatParam(r *http.Request) string {
	jid, _ := url.PathUnescape(r.PathValue("jid"))
	return jid
}

// ---- handlers ----

func (s *WamServer) wamPublicConfig(w http.ResponseWriter, _ *http.Request) {
	wamJSON(w, http.StatusOK, map[string]any{
		"org_name": s.cfg.Org.Name, "logo_url": s.cfg.Org.LogoURL, "provider_name": s.cfg.OIDC.ProviderName,
		// The chat header's moderation switch: whether it does anything, and what unset chats default to.
		"moderation_active": s.hooks != nil && s.hooks.WamIsOn("moderation"), "moderation_scope": s.cfg.Moderation.Scope,
		"drive": s.wamDriveConfig(),
	})
}

// wamDriveConfig is what the browser needs for the Google Drive picker (all public values).
func (s *WamServer) wamDriveConfig() any {
	if !s.cfg.WamDriveOn() {
		return nil
	}
	return map[string]string{"client_id": s.cfg.OIDC.ClientID, "api_key": s.cfg.Drive.APIKey, "app_id": s.cfg.Drive.AppID}
}

func (s *WamServer) wamMe(w http.ResponseWriter, _ *http.Request, u *auth.WamUser) {
	wamJSON(w, http.StatusOK, u)
}

func (s *WamServer) wamListChats(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	chats, err := s.store.WamListChats(r.Context(), 500)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "list chats failed")
		return
	}
	if chats == nil {
		chats = []*core.WamChat{}
	}
	s.wa.WamNameChats(r.Context(), chats)
	wamJSON(w, http.StatusOK, chats)
}

func (s *WamServer) wamListMessages(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	var before time.Time
	if b := r.URL.Query().Get("before"); b != "" {
		ms, err := strconv.ParseInt(b, 10, 64)
		if err != nil {
			wamError(w, http.StatusBadRequest, "before must be a unix millisecond timestamp")
			return
		}
		before = time.UnixMilli(ms)
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	msgs, err := s.store.WamListMessages(r.Context(), wamChatParam(r), before, limit)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "list messages failed")
		return
	}
	s.wa.WamNameMessages(r.Context(), msgs)
	out := make([]*core.WamMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, wamPublicMessage(m))
	}
	wamJSON(w, http.StatusOK, out)
}

// wamMessageForm reads a message to send: JSON {text, quoted_id}, or a
// multipart form with text, quoted_id, an optional file and (when scheduling) send_at.
func (s *WamServer) wamMessageForm(w http.ResponseWriter, r *http.Request) (text, quotedID, sendAt string, att *core.WamAttachment, err error) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		var body struct {
			Text     string `json:"text"`
			QuotedID string `json:"quoted_id"`
			SendAt   string `json:"send_at"`
		}
		if err := wamDecode(r, &body); err != nil {
			return "", "", "", nil, errors.New("invalid JSON")
		}
		return body.Text, body.QuotedID, body.SendAt, nil, nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, wa.WamMaxAttachment+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return "", "", "", nil, wa.WamErrMediaTooBig
		}
		return "", "", "", nil, errors.New("invalid upload")
	}
	defer r.MultipartForm.RemoveAll()
	text, quotedID, sendAt = r.FormValue("text"), r.FormValue("quoted_id"), r.FormValue("send_at")
	f, hdr, ferr := r.FormFile("file")
	if ferr == nil {
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, wa.WamMaxAttachment+1))
		if err != nil {
			return "", "", "", nil, errors.New("reading the file failed")
		}
		if len(data) > wa.WamMaxAttachment {
			return "", "", "", nil, wa.WamErrMediaTooBig
		}
		att = &core.WamAttachment{Name: hdr.Filename, Mime: hdr.Header.Get("Content-Type"), Data: data}
	}
	return text, quotedID, sendAt, att, nil
}

func (s *WamServer) wamSend(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	text, quotedID, _, att, err := s.wamMessageForm(w, r)
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	var m *core.WamMessage
	if att != nil {
		m, err = s.wa.WamSendMedia(r.Context(), u.WamActor(), wamChatParam(r), text, quotedID, *att)
	} else {
		m, err = s.wa.WamSendText(r.Context(), u.WamActor(), wamChatParam(r), text, quotedID)
	}
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, m)
}

func (s *WamServer) wamEdit(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Text string `json:"text"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.wa.WamEditText(r.Context(), u.WamActor(), wamChatParam(r), r.PathValue("id"), body.Text); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamRevoke(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	if err := s.wa.WamRevoke(r.Context(), u.WamActor(), wamChatParam(r), r.PathValue("id")); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamReact(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Emoji string `json:"emoji"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.wa.WamReact(r.Context(), u.WamActor(), wamChatParam(r), r.PathValue("id"), body.Emoji); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamRead(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	if err := s.wa.WamMarkRead(r.Context(), u.WamActor(), wamChatParam(r)); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamAttribution(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	rows, err := s.store.WamListOutgoing(r.Context(), wamChatParam(r), r.PathValue("id"))
	if err != nil {
		wamError(w, http.StatusInternalServerError, "lookup failed")
		return
	}
	if rows == nil {
		rows = []store.WamOutgoingAction{}
	}
	wamJSON(w, http.StatusOK, rows)
}

func (s *WamServer) wamWAStatus(w http.ResponseWriter, _ *http.Request, u *auth.WamUser) {
	st := s.wa.WamStatus()
	if !u.IsAdmin {
		st.QR = ""
	}
	wamJSON(w, http.StatusOK, st)
}

// wamWAProfile returns the linked account's profile for the Settings page.
// If WhatsApp cannot be queried, the locally known fields are still returned.
func (s *WamServer) wamWAProfile(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	p, err := s.wa.WamProfile(r.Context())
	if err != nil {
		s.log.Warn("profile lookup failed", "err", err)
	}
	wamJSON(w, http.StatusOK, p)
}

func (s *WamServer) wamWAProfilePhoto(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	photo, err := s.wa.WamProfilePhoto(r.Context())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(photo))
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.Write(photo)
}

// wamChatPhoto serves a chat's profile photo thumbnail, or 404 when there is none.
func (s *WamServer) wamChatPhoto(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	jid, _ := url.PathUnescape(r.PathValue("jid"))
	var photo []byte
	var err error
	if r.URL.Query().Get("full") != "" {
		photo, err = s.wa.WamChatPhotoFull(r.Context(), jid)
	} else {
		photo, err = s.wa.WamChatPhoto(r.Context(), jid)
	}
	if err != nil {
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(photo))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(photo)
}

// wamInlineMime are the types browsers may display directly; anything else is
// served as a download so an uploaded HTML/SVG file can never run in our origin.
var wamInlineMime = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true,
	"video/mp4": true, "video/3gpp": true, "audio/ogg": true, "audio/mpeg": true, "audio/mp4": true, "audio/aac": true,
}

// wamMessageMedia serves a message's file. 404 means there is none, 410 that
// WhatsApp no longer has it, 413 that it's too large, 503 that it can't be
// fetched right now. ?download=1 forces a download.
func (s *WamServer) wamMessageMedia(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	jid, _ := url.PathUnescape(r.PathValue("jid"))
	data, mime, name, err := s.wa.WamMedia(r.Context(), jid, r.PathValue("id"))
	switch {
	case errors.Is(err, wa.WamErrNoMedia):
		http.NotFound(w, r)
		return
	case errors.Is(err, wa.WamErrMediaTooBig):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	case errors.Is(err, wa.WamErrMediaGone):
		http.Error(w, "media expired", http.StatusGone)
		return
	case err != nil:
		s.log.Warn("media download failed", "err", err)
		http.Error(w, "media unavailable", http.StatusServiceUnavailable)
		return
	}
	base, _, _ := strings.Cut(mime, ";")
	if !wamInlineMime[base] || r.URL.Query().Get("download") != "" {
		if name == "" {
			name = "file"
			if exts, _ := gomime.ExtensionsByType(base); len(exts) > 0 {
				name += exts[0]
			}
		}
		w.Header().Set("Content-Disposition", gomime.FormatMediaType("attachment", map[string]string{"filename": name}))
		if !wamInlineMime[base] {
			mime = "application/octet-stream"
		}
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	// Answers Range requests, which browsers need to seek in audio and video.
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// wamPhoneContacts lists the contacts saved on the linked phone (read-only).
func (s *WamServer) wamPhoneContacts(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	wamJSON(w, http.StatusOK, s.wa.WamPhoneContacts(r.Context()))
}

// wamParticipants lists a group's members for the @mention picker.
func (s *WamServer) wamParticipants(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	list, err := s.wa.WamGroupParticipants(r.Context(), wamChatParam(r))
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, list)
}

// ---- polls ----

func (s *WamServer) wamSendPoll(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
		Multiple bool     `json:"multiple"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	m, err := s.wa.WamSendPoll(r.Context(), u.WamActor(), wamChatParam(r), body.Question, body.Options, body.Multiple)
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, m)
}

func (s *WamServer) wamVotePoll(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Options []string `json:"options"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.wa.WamVotePoll(r.Context(), u.WamActor(), wamChatParam(r), r.PathValue("id"), body.Options); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamChatInfo(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	info, err := s.wa.WamChatInfo(r.Context(), wamChatParam(r))
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, info)
}

func (s *WamServer) wamChatMedia(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	msgs, err := s.store.WamListChatMedia(r.Context(), wamChatParam(r), r.URL.Query().Get("kind"), 60)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "list media failed")
		return
	}
	s.wa.WamNameMessages(r.Context(), msgs)
	if msgs == nil {
		msgs = []*core.WamMessage{}
	}
	wamJSON(w, http.StatusOK, msgs)
}

func (s *WamServer) wamSearchChat(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	msgs := []*core.WamMessage{}
	if q != "" {
		found, err := s.store.WamSearchMessages(r.Context(), wamChatParam(r), q, 50)
		if err != nil {
			wamError(w, http.StatusInternalServerError, "search failed")
			return
		}
		s.wa.WamNameMessages(r.Context(), found)
		msgs = append(msgs, found...)
	}
	wamJSON(w, http.StatusOK, msgs)
}

func (s *WamServer) wamListCalls(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	msgs, err := s.store.WamListCalls(r.Context(), 200)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "list calls failed")
		return
	}
	s.wa.WamNameMessages(r.Context(), msgs)
	out := make([]*core.WamMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, wamPublicMessage(m))
	}
	wamJSON(w, http.StatusOK, out)
}

// ---- events and contact cards ----

func (s *WamServer) wamSendEvent(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Name        string     `json:"name"`
		Description string     `json:"description"`
		Location    string     `json:"location"`
		JoinLink    string     `json:"join_link"`
		Start       time.Time  `json:"start"`
		End         *time.Time `json:"end"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	m, err := s.wa.WamSendEvent(r.Context(), u.WamActor(), wamChatParam(r), wa.WamEventInput{
		Name: body.Name, Description: body.Description, Location: body.Location, JoinLink: body.JoinLink, Start: body.Start, End: body.End,
	})
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, m)
}

func (s *WamServer) wamRespondEvent(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Response string `json:"response"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.wa.WamRespondEvent(r.Context(), u.WamActor(), wamChatParam(r), r.PathValue("id"), body.Response); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamSendContact(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Name  string `json:"name"`
		Phone string `json:"phone"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	m, err := s.wa.WamSendContact(r.Context(), u.WamActor(), wamChatParam(r), body.Name, body.Phone)
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, m)
}

// ---- scheduled messages ----

func (s *WamServer) wamScheduledList(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	list, err := s.store.WamListScheduled(r.Context(), r.URL.Query().Get("chat_jid"))
	if err != nil {
		wamError(w, http.StatusInternalServerError, "listing scheduled messages failed")
		return
	}
	wamJSON(w, http.StatusOK, list)
}

// wamSchedule stores a message (text and/or a file) to send at send_at.
func (s *WamServer) wamSchedule(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	text, quotedID, sendAtStr, att, err := s.wamMessageForm(w, r)
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	jid := wamChatParam(r)
	if !strings.HasSuffix(jid, "@g.us") && !strings.HasSuffix(jid, "@s.whatsapp.net") {
		wamError(w, http.StatusBadRequest, "invalid chat")
		return
	}
	sendAt, err := time.Parse(time.RFC3339, sendAtStr)
	now := time.Now()
	switch {
	case err != nil:
		wamError(w, http.StatusBadRequest, "send_at must be a date and time, like 2026-12-24T09:00:00+08:00")
		return
	case sendAt.Before(now.Add(-time.Minute)):
		wamError(w, http.StatusBadRequest, "that time has already passed")
		return
	case sendAt.After(now.AddDate(1, 0, 0)):
		wamError(w, http.StatusBadRequest, "messages can be scheduled up to a year ahead")
		return
	}
	text = strings.TrimRight(text, " \t\r\n")
	if att == nil && strings.TrimSpace(text) == "" {
		wamError(w, http.StatusBadRequest, "add a message or a file")
		return
	}
	if len(text) > wa.WamMaxTextLen {
		wamError(w, http.StatusBadRequest, "message is too long")
		return
	}
	sc, err := s.store.WamAddScheduled(r.Context(), &core.WamScheduled{
		ChatJID: jid, Text: text, QuotedID: quotedID, SendAt: sendAt, CreatedBy: u.Email, CreatedSub: u.Sub,
	}, att)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "saving the scheduled message failed")
		return
	}
	details := map[string]any{"send_at": sendAt, "length": len(text)}
	if att != nil {
		details["file_name"], details["size"] = att.Name, len(att.Data)
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "scheduled.created", fmt.Sprintf("%s/scheduled/%d", jid, sc.ID), details)
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtScheduled, Data: map[string]any{"chat_jid": jid}})
	wamJSON(w, http.StatusOK, sc)
}

func (s *WamServer) wamScheduledCancel(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		wamError(w, http.StatusBadRequest, "invalid id")
		return
	}
	sc, err := s.store.WamGetScheduled(r.Context(), id)
	if err != nil {
		wamError(w, http.StatusNotFound, "scheduled message not found")
		return
	}
	ok, err := s.store.WamCancelScheduled(r.Context(), id)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "cancelling failed")
		return
	}
	if !ok {
		wamError(w, http.StatusConflict, "this message is already being sent or was sent")
		return
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "scheduled.cancelled", fmt.Sprintf("%s/scheduled/%d", sc.ChatJID, id), map[string]any{"created_by": sc.CreatedBy})
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtScheduled, Data: map[string]any{"chat_jid": sc.ChatJID}})
	w.WriteHeader(http.StatusNoContent)
}

// ---- hooks (Settings → Hooks) ----

func (s *WamServer) wamHookStatuses() []hooks.WamHookStatus {
	if s.hooks == nil {
		return []hooks.WamHookStatus{}
	}
	return s.hooks.WamStatuses()
}

func (s *WamServer) wamHookList(w http.ResponseWriter, _ *http.Request, _ *auth.WamUser) {
	wamJSON(w, http.StatusOK, s.wamHookStatuses())
}

// wamPublishHooks tells every browser which hooks are on (errors stay admin-only).
func (s *WamServer) wamPublishHooks() {
	on := map[string]bool{}
	for _, h := range s.wamHookStatuses() {
		on[h.Name] = h.On
	}
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtHooksUpdated, Data: on})
}

// wamHookSwitch turns a hook on or off. Turning on builds and test-runs the hook
// first; if that fails the hook stays off and the error is returned at once.
func (s *WamServer) wamHookSwitch(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		On *bool `json:"on"`
	}
	if err := wamDecode(r, &body); err != nil || body.On == nil {
		wamError(w, http.StatusBadRequest, `body must be {"on": true|false}`)
		return
	}
	if s.hooks == nil {
		wamError(w, http.StatusNotFound, "unknown hook")
		return
	}
	name := r.PathValue("name")
	var err error
	if *body.On {
		err = s.hooks.WamEnable(r.Context(), s.hookEnv, name)
	} else {
		err = s.hooks.WamDisable(name)
	}
	if errors.Is(err, hooks.WamErrUnknownHook) {
		wamError(w, http.StatusNotFound, "unknown hook")
		return
	}
	if err != nil {
		_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "hook.enable_failed", name, map[string]any{"error": err.Error()})
		s.wamPublishHooks()
		wamError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := s.store.WamSetHookSwitch(r.Context(), name, *body.On, u.Email); err != nil {
		s.log.Error("saving hook switch", "hook", name, "err", err)
		wamError(w, http.StatusInternalServerError, "the hook switched, but saving the setting failed; it will revert on restart")
		return
	}
	action := "hook.disabled"
	if *body.On {
		action = "hook.enabled"
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), action, name, nil)
	s.wamPublishHooks()
	wamJSON(w, http.StatusOK, s.wamHookStatuses())
}

// ---- sign-in access (Settings → Access) ----

func wamLowerAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = auth.WamNormEmail(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// wamAccessList shows who may sign in: config.json entries (read-only) and the
// emails admins added in Settings (revocable).
func (s *WamServer) wamAccessList(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	list, err := s.store.WamListAllowedEmails(r.Context())
	if err != nil {
		wamError(w, http.StatusInternalServerError, "listing access failed")
		return
	}
	wamJSON(w, http.StatusOK, map[string]any{
		"admin_emails":    wamLowerAll(s.cfg.Authz.AdminEmails),
		"config_emails":   wamLowerAll(s.cfg.Authz.AllowedEmails),
		"allowed_domains": wamLowerAll(s.cfg.Authz.AllowedDomains),
		"emails":          list,
	})
}

func (s *WamServer) wamAccessAdd(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Email string `json:"email"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid body")
		return
	}
	email := auth.WamNormEmail(body.Email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || addr.Name != "" || len(email) > 254 {
		wamError(w, http.StatusBadRequest, "enter a valid email address, like name@gmail.com")
		return
	}
	if auth.WamIsListed(s.cfg.Authz, email) {
		wamError(w, http.StatusConflict, "this email is already allowed in config.json")
		return
	}
	created, err := s.store.WamAddAllowedEmail(r.Context(), email, u.Email)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "saving failed")
		return
	}
	if !created {
		wamError(w, http.StatusConflict, "this email is already allowed")
		return
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "access.granted", email, nil)
	s.wamAccessList(w, r, u)
}

func (s *WamServer) wamAccessRevoke(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	email := auth.WamNormEmail(r.PathValue("email"))
	if auth.WamIsListed(s.cfg.Authz, email) {
		wamError(w, http.StatusConflict, "this email is set in config.json; remove it there and restart")
		return
	}
	removed, err := s.store.WamRemoveAllowedEmail(r.Context(), email)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "revoking failed")
		return
	}
	if !removed {
		wamError(w, http.StatusNotFound, "this email is not on the list")
		return
	}
	// Signed out everywhere: sessions are deleted and open tabs are disconnected.
	s.hub.wamDisconnect(email)
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "access.revoked", email, nil)
	s.wamAccessList(w, r, u)
}

// wamSetModeration switches AI moderation on or off for one chat (admins only).
func (s *WamServer) wamSetModeration(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := wamDecode(r, &body); err != nil || body.Enabled == nil {
		wamError(w, http.StatusBadRequest, `body must be {"enabled": true|false}`)
		return
	}
	jid := wamChatParam(r)
	if !strings.HasSuffix(jid, "@g.us") && !strings.HasSuffix(jid, "@s.whatsapp.net") && !strings.HasSuffix(jid, "@lid") {
		wamError(w, http.StatusBadRequest, "invalid chat")
		return
	}
	if err := s.store.WamSetChatModeration(r.Context(), jid, *body.Enabled); err != nil {
		wamError(w, http.StatusInternalServerError, "saving the setting failed")
		return
	}
	action := "moderation.chat_disabled"
	if *body.Enabled {
		action = "moderation.chat_enabled"
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), action, jid, nil)
	chat, err := s.store.WamGetChat(r.Context(), jid)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "reading the chat failed")
		return
	}
	s.wa.WamNameChats(r.Context(), []*core.WamChat{chat})
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtChatUpdated, Data: chat})
	wamJSON(w, http.StatusOK, chat)
}

func (s *WamServer) wamPair(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	if err := s.wa.WamStartPairing(r.Context(), u.WamActor()); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *WamServer) wamPairPhone(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Phone string `json:"phone"`
	}
	if err := wamDecode(r, &body); err != nil || body.Phone == "" {
		wamError(w, http.StatusBadRequest, "phone is required (international format, digits only)")
		return
	}
	code, err := s.wa.WamPairPhone(r.Context(), u.WamActor(), strings.TrimPrefix(body.Phone, "+"))
	if err != nil {
		s.wamActionError(w, err)
		return
	}
	wamJSON(w, http.StatusOK, map[string]string{"code": code})
}

func (s *WamServer) wamWALogout(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	if err := s.wa.WamLogout(r.Context(), u.WamActor()); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- contacts ----

func (s *WamServer) wamListContacts(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	list, err := s.store.WamListContacts(r.Context())
	if err != nil {
		wamError(w, http.StatusInternalServerError, "list contacts failed")
		return
	}
	if list == nil {
		list = []*core.WamContact{}
	}
	wamJSON(w, http.StatusOK, list)
}

// wamSaveContact creates or updates one contact (keyed by phone).
func (s *WamServer) wamSaveContact(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Phone string `json:"phone"`
		Name  string `json:"name"`
		Notes string `json:"notes"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	c, err := contacts.WamNew(body.Phone, body.Name, body.Notes)
	if err != nil {
		wamError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.WamUpsertContacts(r.Context(), []core.WamContact{c}, u.WamActor().WamString(), false)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "save contact failed")
		return
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "contacts.saved", c.JID, map[string]any{"name": c.Name, "created": res.Created == 1})
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtContactsUpdated})
	wamJSON(w, http.StatusOK, c)
}

// wamImportContacts upserts contacts from a CSV request body. With
// ?dry_run=1 nothing is written and the response is a preview.
func (s *WamServer) wamImportContacts(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	dryRun := r.URL.Query().Get("dry_run") == "1"
	list, skipped, err := contacts.WamParseCSV(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			wamError(w, http.StatusRequestEntityTooLarge, "file is larger than 5 MB")
			return
		}
		wamError(w, http.StatusBadRequest, err.Error())
		return
	}
	if skipped == nil {
		skipped = []contacts.WamRowError{}
	}
	res, err := s.store.WamUpsertContacts(r.Context(), list, u.WamActor().WamString(), dryRun)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "import failed")
		return
	}
	lists, err := s.wamPlanLists(r.Context(), list)
	if err != nil {
		wamError(w, http.StatusInternalServerError, "import failed")
		return
	}
	out := map[string]any{"created": res.Created, "updated": res.Updated, "skipped": skipped, "dry_run": dryRun,
		"list_added": lists.Added, "list_missing": lists.Missing, "list_full": lists.Full}
	if dryRun {
		preview := list
		if len(preview) > 5 {
			preview = preview[:5]
		}
		out["preview"] = preview
	} else {
		_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "contacts.imported", "", map[string]any{
			"created": res.Created, "updated": res.Updated, "skipped": len(skipped),
		})
		s.hub.WamPublish(core.WamEvent{Type: core.WamEvtContactsUpdated})
		for _, l := range lists.changed {
			slices.Sort(l.Members)
			if err := s.store.WamSaveList(r.Context(), l, u.WamActor().WamString()); err != nil {
				wamError(w, http.StatusInternalServerError, "contacts were imported, but updating a broadcast list failed")
				return
			}
			_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "list.saved", strconv.FormatInt(l.ID, 10), map[string]any{"name": l.Name, "members": l.Members})
		}
		if len(lists.changed) > 0 {
			s.hub.WamPublish(core.WamEvent{Type: core.WamEvtListsUpdated})
		}
	}
	wamJSON(w, http.StatusOK, out)
}

func (s *WamServer) wamDeleteContact(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	jid := wamChatParam(r)
	if err := s.store.WamDeleteContact(r.Context(), jid); err != nil {
		if errors.Is(err, store.WamErrNotFound) {
			wamError(w, http.StatusNotFound, "contact not found")
			return
		}
		wamError(w, http.StatusInternalServerError, "delete contact failed")
		return
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "contacts.deleted", jid, nil)
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtContactsUpdated})
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamAuditFilter(r *http.Request) audit.WamFilter {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before_id"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	return audit.WamFilter{Actor: q.Get("actor"), Action: q.Get("action"), BeforeID: before, Limit: limit}
}

func (s *WamServer) wamAuditList(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	entries, err := s.auditor.WamList(r.Context(), s.wamAuditFilter(r))
	if err != nil {
		wamError(w, http.StatusInternalServerError, "audit query failed")
		return
	}
	if entries == nil {
		entries = []audit.WamEntry{}
	}
	wamJSON(w, http.StatusOK, entries)
}

func (s *WamServer) wamAuditCSV(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	f := s.wamAuditFilter(r)
	f.Limit = 1000
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="audit.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"id", "ts", "actor", "action", "target", "details", "hash"})
	for {
		entries, err := s.auditor.WamList(r.Context(), f)
		if err != nil || len(entries) == 0 {
			break
		}
		for _, e := range entries {
			_ = cw.Write([]string{strconv.FormatInt(e.ID, 10), e.TS.Format(time.RFC3339Nano), wamCSVSafe(e.Actor), e.Action, wamCSVSafe(e.Target), wamCSVSafe(string(e.Details)), e.Hash})
		}
		f.BeforeID = entries[len(entries)-1].ID
	}
	cw.Flush()
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "audit.exported", "", nil)
}

// wamCSVSafe prevents spreadsheet formula injection.
func wamCSVSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func (s *WamServer) wamAuditVerify(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	res, err := s.auditor.WamVerify(r.Context())
	if err != nil {
		wamError(w, http.StatusInternalServerError, "verify failed")
		return
	}
	wamJSON(w, http.StatusOK, res)
}

func (s *WamServer) wamWebSocket(w http.ResponseWriter, r *http.Request) {
	u, err := s.auth.WamUserFromRequest(r)
	if err != nil {
		wamError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	pub, _ := url.Parse(s.cfg.Server.PublicURL)
	origins := []string{pub.Host}
	if pub.Hostname() == "localhost" || pub.Hostname() == "127.0.0.1" {
		origins = append(origins, "localhost:*", "127.0.0.1:*") // Vite dev server
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: origins})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	st := s.wa.WamStatus()
	if !u.IsAdmin {
		st.QR = ""
	}
	hello, _ := json.Marshal(core.WamEvent{Type: core.WamEvtWAStatus, Data: st})
	s.hub.wamServe(r.Context(), conn, u.Email, u.IsAdmin, hello)
}

// wamSPA serves the embedded frontend, falling back to index.html for client routes.
// wamManifest makes the app installable ("Add to Home Screen"), named after the org.
func (s *WamServer) wamManifest(w http.ResponseWriter, _ *http.Request) {
	name := s.cfg.Org.Name
	if name == "" {
		name = "WhatsApp Multiplexer"
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "/", "name": name, "short_name": name, "start_url": "/", "scope": "/",
		"display": "standalone", "orientation": "portrait",
		"background_color": "#0a0a0a", "theme_color": "#0a0a0a",
		"icons": []map[string]string{
			{"src": "/icons/icon-192.png", "sizes": "192x192", "type": "image/png"},
			{"src": "/icons/icon-512.png", "sizes": "512x512", "type": "image/png"},
			{"src": "/icons/maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
		},
	})
}

func (s *WamServer) wamSPA() http.Handler {
	files := http.FileServerFS(s.static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if icon := s.wamIcon(p); icon != nil {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "no-cache")
			w.Write(icon)
			return
		}
		if _, err := fs.Stat(s.static, p); err != nil {
			if strings.HasPrefix(p, "api/") || strings.Contains(p, ".") {
				http.NotFound(w, r)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			p = "index.html"
			r = r2
		}
		if p == "index.html" || p == "sw.js" {
			w.Header().Set("Cache-Control", "no-cache")
		} else if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}
