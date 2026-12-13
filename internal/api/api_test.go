package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/audit"
	"github.com/taronaeo/whatsapp-multiplexer/internal/auth"
	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
	"github.com/taronaeo/whatsapp-multiplexer/internal/wa"
)

type wamFakeWA struct {
	st        *store.WamStore
	lastActor core.WamActor
}

func (f *wamFakeWA) WamSendText(ctx context.Context, a core.WamActor, chat, text, q string) (*core.WamMessage, error) {
	f.lastActor = a
	m := &core.WamMessage{ChatJID: chat, ID: "OUT1", FromMe: true, Timestamp: time.Now(), Kind: "text", Text: text}
	f.st.WamUpsertMessage(ctx, m)
	f.st.WamRecordOutgoing(ctx, chat, m.ID, "send", a, "")
	return m, nil
}
func (f *wamFakeWA) WamEditText(context.Context, core.WamActor, string, string, string) error {
	return wa.WamErrEditWindow
}
func (f *wamFakeWA) WamRevoke(context.Context, core.WamActor, string, string) error {
	return wa.WamErrNotGroupAdmin
}
func (f *wamFakeWA) WamReact(context.Context, core.WamActor, string, string, string) error {
	return nil
}
func (f *wamFakeWA) WamMarkRead(context.Context, core.WamActor, string) error { return nil }
func (f *wamFakeWA) WamStatus() wa.WamStatus {
	return wa.WamStatus{State: "pairing", QR: "data:image/png;base64,SECRET"}
}
func (f *wamFakeWA) WamProfile(context.Context) (wa.WamProfile, error) {
	return wa.WamProfile{State: "connected", JID: "6511112222@s.whatsapp.net", Phone: "6511112222", Name: "Acme Support", About: "Hi"}, nil
}
func (f *wamFakeWA) WamProfilePhoto(context.Context) ([]byte, error) { return nil, wa.WamErrNoPhoto }
func (f *wamFakeWA) WamMedia(_ context.Context, chat, id string) ([]byte, string, error) {
	switch id {
	case "STK":
		return []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp", nil
	case "OLD":
		return nil, "", wa.WamErrMediaGone
	}
	return nil, "", wa.WamErrNoMedia
}
func (f *wamFakeWA) WamNameChats(context.Context, []*core.WamChat) {}
func (f *wamFakeWA) WamNameMessages(_ context.Context, msgs []*core.WamMessage) {
	for _, m := range msgs {
		if m.SenderJID == "77@s.whatsapp.net" {
			m.SenderName = "Phone Book Name"
		}
	}
}
func (f *wamFakeWA) WamPhoneContacts(context.Context) []core.WamContact {
	return []core.WamContact{{JID: "77@s.whatsapp.net", Phone: "+77", Name: "Phone Book Name"}}
}
func (f *wamFakeWA) WamGroupParticipants(_ context.Context, chat string) ([]core.WamParticipant, error) {
	return []core.WamParticipant{{Token: "77", JID: "77@s.whatsapp.net", Phone: "77", Name: "Phone Book Name"}}, nil
}
func (f *wamFakeWA) WamChatPhoto(_ context.Context, jid string) ([]byte, error) {
	if jid == "1@s.whatsapp.net" {
		return []byte("\xff\xd8\xff\xe0jpeg"), nil
	}
	return nil, wa.WamErrNoPhoto
}
func (f *wamFakeWA) WamStartPairing(context.Context, core.WamActor) error { return nil }
func (f *wamFakeWA) WamPairPhone(context.Context, core.WamActor, string) (string, error) {
	return "ABCD-1234", nil
}
func (f *wamFakeWA) WamLogout(context.Context, core.WamActor) error { return nil }

// wamFakeAuth maps a cookie value directly to a user.
type wamFakeAuth struct{ users map[string]*auth.WamUser }

func (f wamFakeAuth) WamUserFromRequest(r *http.Request) (*auth.WamUser, error) {
	c, err := r.Cookie(auth.WamSessionCookie)
	if err != nil || f.users[c.Value] == nil {
		return nil, auth.WamErrUnauthenticated
	}
	return f.users[c.Value], nil
}
func (wamFakeAuth) WamHandleLogin(w http.ResponseWriter, r *http.Request)    {}
func (wamFakeAuth) WamHandleCallback(w http.ResponseWriter, r *http.Request) {}
func (wamFakeAuth) WamHandleLogout(w http.ResponseWriter, r *http.Request)   {}

func wamSetup(t *testing.T) (http.Handler, *wamFakeWA, *store.WamStore) {
	t.Helper()
	ctx := context.Background()
	st, err := store.WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.WamClose() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.WamConfig{Org: config.WamOrg{Name: "Acme"}, Server: config.WamServer{PublicURL: "https://wa.example.com"},
		Authz: config.WamAuthz{AdminEmails: []string{"boss@example.com"}}}
	fwa := &wamFakeWA{st: st}
	fa := wamFakeAuth{users: map[string]*auth.WamUser{
		"user":  {Email: "alice@example.com", Sub: "s-alice"},
		"admin": {Email: "boss@example.com", IsAdmin: true},
	}}
	static := fstest.MapFS{"index.html": {Data: []byte("<html>spa</html>")}, "assets/app.js": {Data: []byte("js")}}
	srv := WamNewServer(cfg, st, audit.WamNewAuditor(st.DB, log), fa, fwa, WamNewHub(log), static, log)
	return srv.WamHandler(), fwa, st
}

func wamDo(h http.Handler, method, path, cookie, body string, csrf bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.WamSessionCookie, Value: cookie})
	}
	if csrf {
		req.Header.Set("X-Requested-With", "wam")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWamAPIAuthAndCSRF(t *testing.T) {
	h, _, _ := wamSetup(t)
	if r := wamDo(h, "GET", "/api/chats", "", "", false); r.Code != 401 {
		t.Fatalf("unauthenticated = %d", r.Code)
	}
	if r := wamDo(h, "POST", "/api/chats/1%40s.whatsapp.net/messages", "user", `{"text":"x"}`, false); r.Code != 403 {
		t.Fatalf("missing CSRF header = %d", r.Code)
	}
	if r := wamDo(h, "GET", "/api/admin/audit", "user", "", false); r.Code != 403 {
		t.Fatalf("non-admin audit = %d", r.Code)
	}
	if r := wamDo(h, "GET", "/api/admin/audit", "admin", "", false); r.Code != 200 {
		t.Fatalf("admin audit = %d", r.Code)
	}
	r := wamDo(h, "GET", "/api/wa/status", "user", "", false)
	if strings.Contains(r.Body.String(), "SECRET") {
		t.Fatal("QR leaked to non-admin")
	}
	if r := wamDo(h, "GET", "/api/wa/status", "admin", "", false); !strings.Contains(r.Body.String(), "SECRET") {
		t.Fatal("admin should see QR")
	}
	if r := wamDo(h, "GET", "/api/config/public", "", "", false); !strings.Contains(r.Body.String(), "Acme") {
		t.Fatalf("public config: %s", r.Body.String())
	}
	if r := wamDo(h, "GET", "/", "", "", false); r.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing CSP")
	}
}

func TestWamAPISendAttribution(t *testing.T) {
	h, fwa, st := wamSetup(t)
	r := wamDo(h, "POST", "/api/chats/123%40g.us/messages", "user", `{"text":"hello"}`, true)
	if r.Code != 200 {
		t.Fatalf("send = %d %s", r.Code, r.Body.String())
	}
	if fwa.lastActor.Email != "alice@example.com" || fwa.lastActor.Sub != "s-alice" {
		t.Fatalf("actor = %+v", fwa.lastActor)
	}
	r = wamDo(h, "GET", "/api/chats/123%40g.us/messages", "user", "", false)
	var msgs []core.WamMessage
	json.Unmarshal(r.Body.Bytes(), &msgs)
	if len(msgs) != 1 || msgs[0].SentBy != "alice@example.com" {
		t.Fatalf("messages = %+v", msgs)
	}
	// Revoked text is hidden from the UI but kept internally.
	st.WamMarkRevoked(context.Background(), "123@g.us", "OUT1", time.Now())
	r = wamDo(h, "GET", "/api/chats/123%40g.us/messages", "user", "", false)
	if strings.Contains(r.Body.String(), "hello") {
		t.Fatal("revoked text exposed")
	}
	if m, _ := st.WamGetMessage(context.Background(), "123@g.us", "OUT1"); m.Text != "hello" {
		t.Fatal("revoked text should be retained internally")
	}
}

func TestWamAPIErrorMapping(t *testing.T) {
	h, _, _ := wamSetup(t)
	if r := wamDo(h, "PATCH", "/api/chats/1%40s.whatsapp.net/messages/X", "user", `{"text":"a"}`, true); r.Code != 409 {
		t.Fatalf("edit window = %d", r.Code)
	}
	if r := wamDo(h, "DELETE", "/api/chats/1%40g.us/messages/X", "user", "", true); r.Code != 403 {
		t.Fatalf("not admin = %d", r.Code)
	}
	if r := wamDo(h, "POST", "/api/admin/wa/pair-phone", "admin", `{"phone":"+6591234567"}`, true); !strings.Contains(r.Body.String(), "ABCD-1234") {
		t.Fatalf("pair phone: %s", r.Body.String())
	}
}

func TestWamSPAFallback(t *testing.T) {
	h, _, _ := wamSetup(t)
	if r := wamDo(h, "GET", "/some/client/route", "", "", false); r.Code != 200 || !strings.Contains(r.Body.String(), "spa") {
		t.Fatalf("fallback = %d %q", r.Code, r.Body.String())
	}
	if r := wamDo(h, "GET", "/assets/app.js", "", "", false); !strings.Contains(r.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("assets should be cached immutably")
	}
	if r := wamDo(h, "GET", "/missing.png", "", "", false); r.Code != 404 {
		t.Fatalf("missing asset = %d", r.Code)
	}
}

func TestWamAPIContacts(t *testing.T) {
	h, _, _ := wamSetup(t)
	csvBody := "name,phone\nJane,+65 9123 4567\nNo Code,81234567\n"
	if r := wamDo(h, "POST", "/api/contacts/import", "user", csvBody, true); r.Code != 403 {
		t.Fatalf("non-admin import = %d", r.Code)
	}
	r := wamDo(h, "POST", "/api/contacts/import?dry_run=1", "admin", csvBody, true)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"created":1`) || !strings.Contains(r.Body.String(), `"line":3`) {
		t.Fatalf("dry run = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "GET", "/api/contacts", "user", "", false); r.Body.String() != "[]\n" {
		t.Fatalf("dry run wrote: %s", r.Body.String())
	}
	if r := wamDo(h, "POST", "/api/contacts/import", "admin", csvBody, true); r.Code != 200 {
		t.Fatalf("import = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "POST", "/api/contacts/import", "admin", "foo,bar\n1,2\n", true); r.Code != 400 {
		t.Fatalf("bad header = %d", r.Code)
	}
	if r := wamDo(h, "POST", "/api/contacts", "admin", `{"phone":"+44 7700 900123","name":"Ada"}`, true); r.Code != 200 {
		t.Fatalf("save = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "POST", "/api/contacts", "admin", `{"phone":"0912","name":"Ada"}`, true); r.Code != 400 {
		t.Fatalf("invalid save = %d", r.Code)
	}
	var list []core.WamContact
	json.Unmarshal(wamDo(h, "GET", "/api/contacts", "user", "", false).Body.Bytes(), &list)
	if len(list) != 2 || list[0].Name != "Ada" || list[1].JID != "6591234567@s.whatsapp.net" {
		t.Fatalf("list = %+v", list)
	}
	if r := wamDo(h, "DELETE", "/api/contacts/6591234567%40s.whatsapp.net", "user", "", true); r.Code != 403 {
		t.Fatalf("non-admin delete = %d", r.Code)
	}
	if r := wamDo(h, "DELETE", "/api/contacts/6591234567%40s.whatsapp.net", "admin", "", true); r.Code != 204 {
		t.Fatalf("delete = %d", r.Code)
	}
	r = wamDo(h, "GET", "/api/admin/audit?action=contacts.", "admin", "", false)
	for _, a := range []string{"contacts.imported", "contacts.saved", "contacts.deleted"} {
		if !strings.Contains(r.Body.String(), a) {
			t.Errorf("audit missing %s: %s", a, r.Body.String())
		}
	}
}

func TestWamAPIProfile(t *testing.T) {
	h, _, _ := wamSetup(t)
	if r := wamDo(h, "GET", "/api/wa/profile", "", "", false); r.Code != 401 {
		t.Fatalf("unauthenticated profile = %d", r.Code)
	}
	r := wamDo(h, "GET", "/api/wa/profile", "user", "", false)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"name":"Acme Support"`) {
		t.Fatalf("profile = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "GET", "/api/wa/profile/photo", "user", "", false); r.Code != 404 {
		t.Fatalf("missing photo = %d", r.Code)
	}
	if r := wamDo(h, "GET", "/api/chats/1@s.whatsapp.net/photo", "", "", false); r.Code != 401 {
		t.Fatalf("unauthenticated chat photo = %d", r.Code)
	}
	if r := wamDo(h, "GET", "/api/chats/1@s.whatsapp.net/photo", "user", "", false); r.Code != 200 || r.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("chat photo = %d %s", r.Code, r.Header().Get("Content-Type"))
	}
	if r := wamDo(h, "GET", "/api/chats/2@s.whatsapp.net/photo", "user", "", false); r.Code != 404 {
		t.Fatalf("chat without photo = %d", r.Code)
	}
	for id, want := range map[string]int{"STK": 200, "OLD": 410, "TXT": 404} {
		if r := wamDo(h, "GET", "/api/chats/1@s.whatsapp.net/messages/"+id+"/media", "user", "", false); r.Code != want {
			t.Fatalf("media %s = %d, want %d", id, r.Code, want)
		}
	}
	if r := wamDo(h, "GET", "/api/chats/1@s.whatsapp.net/messages/STK/media", "", "", false); r.Code != 401 {
		t.Fatalf("unauthenticated media = %d", r.Code)
	}
	if r := wamDo(h, "GET", "/api/wa/contacts", "user", "", false); r.Code != 200 || !strings.Contains(r.Body.String(), "Phone Book Name") {
		t.Fatalf("phone contacts = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "GET", "/api/chats/123@g.us/participants", "user", "", false); r.Code != 200 || !strings.Contains(r.Body.String(), `"token":"77"`) {
		t.Fatalf("participants = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "PUT", "/api/chats/123@g.us/moderation", "user", `{"enabled":true}`, true); r.Code != 403 {
		t.Fatalf("non-admin moderation switch = %d", r.Code)
	}
	if r := wamDo(h, "PUT", "/api/chats/123@g.us/moderation", "admin", `{"enabled":true}`, true); r.Code != 200 || !strings.Contains(r.Body.String(), `"moderation":true`) {
		t.Fatalf("moderation on = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "PUT", "/api/chats/123@g.us/moderation", "admin", `{}`, true); r.Code != 400 {
		t.Fatalf("missing enabled = %d", r.Code)
	}
	// Linking stays admin-only.
	for _, p := range []string{"/api/admin/wa/pair", "/api/admin/wa/logout"} {
		if r := wamDo(h, "POST", p, "user", "", true); r.Code != 403 {
			t.Fatalf("non-admin %s = %d", p, r.Code)
		}
	}
}

func TestWamAccessList(t *testing.T) {
	h, _, st := wamSetup(t)
	if r := wamDo(h, "POST", "/api/admin/access", "user", `{"email":"pal@gmail.com"}`, true); r.Code != 403 {
		t.Fatalf("non-admin grant = %d", r.Code)
	}
	for _, bad := range []string{`{"email":"nope"}`, `{"email":"A B <a@b.com>"}`, `{"email":""}`} {
		if r := wamDo(h, "POST", "/api/admin/access", "admin", bad, true); r.Code != 400 {
			t.Fatalf("bad email %s = %d", bad, r.Code)
		}
	}
	r := wamDo(h, "POST", "/api/admin/access", "admin", `{"email":" Pal@Gmail.com "}`, true)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"email":"pal@gmail.com"`) || !strings.Contains(r.Body.String(), `"added_by":"boss@example.com"`) {
		t.Fatalf("grant = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "POST", "/api/admin/access", "admin", `{"email":"pal@gmail.com"}`, true); r.Code != 409 {
		t.Fatalf("duplicate grant = %d", r.Code)
	}
	if r := wamDo(h, "POST", "/api/admin/access", "admin", `{"email":"boss@example.com"}`, true); r.Code != 409 {
		t.Fatalf("config email grant = %d", r.Code)
	}
	if r := wamDo(h, "DELETE", "/api/admin/access/boss@example.com", "admin", "", true); r.Code != 409 {
		t.Fatalf("revoking a config admin = %d", r.Code)
	}
	if r := wamDo(h, "DELETE", "/api/admin/access/pal%40gmail.com", "admin", "", true); r.Code != 200 || strings.Contains(r.Body.String(), "pal@gmail.com") {
		t.Fatalf("revoke = %d %s", r.Code, r.Body.String())
	}
	if r := wamDo(h, "DELETE", "/api/admin/access/pal@gmail.com", "admin", "", true); r.Code != 404 {
		t.Fatalf("second revoke = %d", r.Code)
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM wam_audit_log WHERE action IN ('access.granted','access.revoked') AND target = 'pal@gmail.com'`).Scan(&n)
	if n != 2 {
		t.Fatalf("audit entries = %d", n)
	}
}
