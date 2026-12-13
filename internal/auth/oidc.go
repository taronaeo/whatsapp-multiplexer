// Package auth implements OIDC sign-in (Authorization Code + PKCE), server-side
// sessions and email-based authorization.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

const (
	WamSessionCookie = "wam_session"
	wamStateCookie   = "wam_oauth_state"
	wamStateTTL      = 10 * time.Minute
)

// WamUser is the authenticated user attached to a request.
type WamUser struct {
	Email   string `json:"email"`
	Sub     string `json:"-"`
	Name    string `json:"name"`
	IsAdmin bool   `json:"is_admin"`
}

// WamActor converts the user into an attribution actor.
func (u *WamUser) WamActor() core.WamActor { return core.WamActor{Email: u.Email, Sub: u.Sub} }

type wamPending struct {
	verifier string
	nonce    string
	expires  time.Time
}

type WamAuth struct {
	cfg     *config.WamConfig
	store   *store.WamStore
	auditor core.WamAuditor
	log     *slog.Logger

	initMu   sync.Mutex
	verifier *oidc.IDTokenVerifier
	oauth    *oauth2.Config

	pendingMu sync.Mutex
	pending   map[string]wamPending
}

func WamNewAuth(cfg *config.WamConfig, st *store.WamStore, auditor core.WamAuditor, log *slog.Logger) *WamAuth {
	return &WamAuth{cfg: cfg, store: st, auditor: auditor, log: log, pending: map[string]wamPending{}}
}

// wamInit performs OIDC discovery lazily, so a temporarily unreachable IdP
// does not prevent the server from starting.
func (a *WamAuth) wamInit(ctx context.Context) error {
	a.initMu.Lock()
	defer a.initMu.Unlock()
	if a.verifier != nil {
		return nil
	}
	provider, err := oidc.NewProvider(ctx, a.cfg.OIDC.Issuer)
	if err != nil {
		return fmt.Errorf("oidc discovery: %w", err)
	}
	a.verifier = provider.Verifier(&oidc.Config{ClientID: a.cfg.OIDC.ClientID})
	a.oauth = &oauth2.Config{
		ClientID:     a.cfg.OIDC.ClientID,
		ClientSecret: a.cfg.OIDC.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  strings.TrimRight(a.cfg.Server.PublicURL, "/") + "/auth/callback",
		Scopes:       a.cfg.OIDC.Scopes,
	}
	return nil
}

func wamRandom() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *WamAuth) wamCookie(name, value string, maxAge time.Duration) *http.Cookie {
	c := &http.Cookie{
		Name: name, Value: value, Path: "/", HttpOnly: true,
		Secure: a.cfg.WamSecureCookies(), SameSite: http.SameSiteLaxMode,
	}
	if maxAge < 0 {
		c.MaxAge = -1
	} else {
		c.MaxAge = int(maxAge.Seconds())
	}
	return c
}

// WamHandleLogin redirects the browser to the identity provider.
func (a *WamAuth) WamHandleLogin(w http.ResponseWriter, r *http.Request) {
	if err := a.wamInit(r.Context()); err != nil {
		a.log.Error("oidc init failed", "err", err)
		http.Error(w, "identity provider unavailable", http.StatusBadGateway)
		return
	}
	state, nonce, verifier := wamRandom(), wamRandom(), oauth2.GenerateVerifier()
	a.pendingMu.Lock()
	now := time.Now()
	for k, p := range a.pending { // opportunistic cleanup
		if now.After(p.expires) {
			delete(a.pending, k)
		}
	}
	a.pending[state] = wamPending{verifier: verifier, nonce: nonce, expires: now.Add(wamStateTTL)}
	a.pendingMu.Unlock()

	http.SetCookie(w, a.wamCookie(wamStateCookie, state, wamStateTTL))
	opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "select_account")}
	if a.cfg.OIDC.HostedDomain != "" {
		opts = append(opts, oauth2.SetAuthURLParam("hd", a.cfg.OIDC.HostedDomain))
	}
	http.Redirect(w, r, a.oauth.AuthCodeURL(state, opts...), http.StatusFound)
}

type wamClaims struct {
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"`
	Name          string `json:"name"`
	HD            string `json:"hd"`
}

func wamTruthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "true")
	}
	return false
}

// WamHandleCallback completes the code exchange, checks authorization and creates a session.
func (a *WamAuth) WamHandleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	fail := func(reason, email string, status int) {
		_ = a.auditor.WamWrite(ctx, core.WamActor{Email: email}, "auth.denied", email, map[string]any{"reason": reason, "ip": wamClientIP(r)})
		http.SetCookie(w, a.wamCookie(wamStateCookie, "", -1))
		code := "login_failed"
		if status == http.StatusForbidden {
			code = "forbidden"
		}
		http.Redirect(w, r, "/?error="+code, http.StatusFound)
	}
	if err := a.wamInit(ctx); err != nil {
		http.Error(w, "identity provider unavailable", http.StatusBadGateway)
		return
	}
	if e := r.URL.Query().Get("error"); e != "" {
		fail("idp_error:"+e, "", http.StatusUnauthorized)
		return
	}
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(wamStateCookie)
	if err != nil || state == "" || cookie.Value != state {
		fail("state_mismatch", "", http.StatusUnauthorized)
		return
	}
	a.pendingMu.Lock()
	p, ok := a.pending[state]
	delete(a.pending, state)
	a.pendingMu.Unlock()
	if !ok || time.Now().After(p.expires) {
		fail("state_expired", "", http.StatusUnauthorized)
		return
	}
	tok, err := a.oauth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(p.verifier))
	if err != nil {
		a.log.Warn("oauth exchange failed", "err", err)
		fail("exchange_failed", "", http.StatusUnauthorized)
		return
	}
	rawID, _ := tok.Extra("id_token").(string)
	if rawID == "" {
		fail("missing_id_token", "", http.StatusUnauthorized)
		return
	}
	idt, err := a.verifier.Verify(ctx, rawID)
	if err != nil {
		fail("id_token_invalid", "", http.StatusUnauthorized)
		return
	}
	if idt.Nonce != p.nonce {
		fail("nonce_mismatch", "", http.StatusUnauthorized)
		return
	}
	var c wamClaims
	if err := idt.Claims(&c); err != nil {
		fail("claims_invalid", "", http.StatusUnauthorized)
		return
	}
	email := wamNormEmail(c.Email)
	if reason := WamCheckClaims(a.cfg, email, wamTruthy(c.EmailVerified), c.HD, a.wamInSettings(ctx, email)); reason != "" {
		fail(reason, email, http.StatusForbidden)
		return
	}
	now := time.Now()
	token, err := a.store.WamCreateSession(ctx, store.WamSession{
		Email: email, Sub: idt.Subject, Name: c.Name, CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(a.cfg.Server.SessionTTLHours) * time.Hour),
	})
	if err != nil {
		a.log.Error("create session", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	_ = a.auditor.WamWrite(ctx, core.WamActor{Email: email, Sub: idt.Subject}, "auth.login", email,
		map[string]any{"ip": wamClientIP(r), "admin": WamIsAdmin(a.cfg.Authz, email)})
	http.SetCookie(w, a.wamCookie(wamStateCookie, "", -1))
	http.SetCookie(w, a.wamCookie(WamSessionCookie, token, time.Duration(a.cfg.Server.SessionTTLHours)*time.Hour))
	http.Redirect(w, r, "/", http.StatusFound)
}

// wamInSettings reports whether an admin allowed email from Settings.
func (a *WamAuth) wamInSettings(ctx context.Context, email string) bool {
	ok, err := a.store.WamIsEmailAllowed(ctx, wamNormEmail(email))
	if err != nil {
		a.log.Error("allowed emails lookup", "err", err)
	}
	return ok
}

// wamAllowed is WamIsAllowed plus the emails admins added in Settings.
func (a *WamAuth) wamAllowed(ctx context.Context, email string) bool {
	return WamIsAllowed(a.cfg.Authz, email) || a.wamInSettings(ctx, email)
}

// WamCheckClaims applies the verified-email, hosted-domain and allowlist rules.
// inSettings says whether an admin added the email in Settings. Emails named
// individually (config or Settings) may sign in from outside hosted_domain, so
// a personal gmail.com account can be allowed one address at a time.
// It returns an empty string when the user is allowed, otherwise a denial reason.
func WamCheckClaims(cfg *config.WamConfig, email string, emailVerified bool, hd string, inSettings bool) string {
	if email == "" {
		return "no_email_claim"
	}
	if !emailVerified {
		return "email_not_verified"
	}
	listed := inSettings || WamIsListed(cfg.Authz, email)
	if cfg.OIDC.HostedDomain != "" && !strings.EqualFold(hd, cfg.OIDC.HostedDomain) && !listed {
		return "hosted_domain_mismatch"
	}
	if !listed && !WamIsAllowed(cfg.Authz, email) {
		return "not_in_allowlist"
	}
	return ""
}

// WamHandleLogout deletes the session.
func (a *WamAuth) WamHandleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(WamSessionCookie); err == nil {
		if u, err := a.WamUserFromRequest(r); err == nil {
			_ = a.auditor.WamWrite(r.Context(), u.WamActor(), "auth.logout", u.Email, nil)
		}
		_ = a.store.WamDeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, a.wamCookie(WamSessionCookie, "", -1))
	w.WriteHeader(http.StatusNoContent)
}

var WamErrUnauthenticated = errors.New("unauthenticated")

// WamUserFromRequest resolves the session cookie. Authorization is re-checked
// against the current config and the Settings list, so removing someone locks them out.
func (a *WamAuth) WamUserFromRequest(r *http.Request) (*WamUser, error) {
	c, err := r.Cookie(WamSessionCookie)
	if err != nil || c.Value == "" {
		return nil, WamErrUnauthenticated
	}
	sess, err := a.store.WamGetSession(r.Context(), c.Value)
	if err != nil {
		return nil, WamErrUnauthenticated
	}
	if !a.wamAllowed(r.Context(), sess.Email) {
		return nil, WamErrUnauthenticated
	}
	return &WamUser{Email: sess.Email, Sub: sess.Sub, Name: sess.Name, IsAdmin: WamIsAdmin(a.cfg.Authz, sess.Email)}, nil
}

type wamUserKey struct{}

// WamWithUser stores the user on the context.
func WamWithUser(ctx context.Context, u *WamUser) context.Context {
	return context.WithValue(ctx, wamUserKey{}, u)
}

// WamUserFrom returns the user stored by WamWithUser.
func WamUserFrom(ctx context.Context) *WamUser {
	u, _ := ctx.Value(wamUserKey{}).(*WamUser)
	return u
}

func wamClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	return r.RemoteAddr
}
