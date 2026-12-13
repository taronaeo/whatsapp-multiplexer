package moderation

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
	mod "github.com/taronaeo/whatsapp-multiplexer/internal/moderation"
)

type wamActs struct {
	mu      sync.Mutex
	admin   bool
	revoked []string
	sent    []string
}

func (a *wamActs) WamSendText(_ context.Context, _ core.WamActor, _, text, _ string) (*core.WamMessage, error) {
	a.mu.Lock()
	a.sent = append(a.sent, text)
	a.mu.Unlock()
	return &core.WamMessage{}, nil
}
func (a *wamActs) WamEditText(context.Context, core.WamActor, string, string, string) error {
	return nil
}
func (a *wamActs) WamRevoke(_ context.Context, actor core.WamActor, _, id string) error {
	a.mu.Lock()
	a.revoked = append(a.revoked, actor.WamString()+":"+id)
	a.mu.Unlock()
	return nil
}
func (a *wamActs) WamReact(context.Context, core.WamActor, string, string, string) error { return nil }
func (a *wamActs) WamMarkRead(context.Context, core.WamActor, string) error              { return nil }
func (a *wamActs) WamIsGroupAdmin(context.Context, string) (bool, error)                 { return a.admin, nil }

type wamAud struct {
	mu sync.Mutex
	a  []string
}

func (x *wamAud) WamWrite(_ context.Context, _ core.WamActor, action, _ string, _ any) error {
	x.mu.Lock()
	x.a = append(x.a, action)
	x.mu.Unlock()
	return nil
}

type wamStub struct {
	v   mod.WamVerdict
	err error
}

func (s wamStub) WamAssess(context.Context, string, []string) (mod.WamVerdict, error) {
	return s.v, s.err
}

func wamRun(t *testing.T, cfg config.WamModeration, m mod.WamModerator, admin bool, msg *core.WamMessage) (*wamActs, *wamAud, []core.WamEvent) {
	t.Helper()
	acts, aud := &wamActs{admin: admin}, &wamAud{}
	var mu sync.Mutex
	var events []core.WamEvent
	sink := core.WamEventSinkFunc(func(e core.WamEvent) { mu.Lock(); events = append(events, e); mu.Unlock() })
	d := hooks.WamNewDispatcher(acts, aud, sink, slog.New(slog.NewTextHandler(io.Discard, nil)), 1, 4, time.Second)
	d.WamRegisterHook(WamNew(cfg, m))
	d.WamDispatch(msg)
	d.WamClose()
	return acts, aud, events
}

func wamGroupMsg() *core.WamMessage {
	return &core.WamMessage{ChatJID: "g@g.us", ID: "M1", SenderJID: "1@s.whatsapp.net", IsGroup: true, Text: "bad words"}
}

var wamBase = config.WamModeration{Enabled: true, Scope: "groups", FailMode: "open", Action: "revoke", NoticeText: "Removed by moderation"}

func TestWamModerationRevokes(t *testing.T) {
	acts, aud, _ := wamRun(t, wamBase, wamStub{v: mod.WamVerdict{Risky: true, Category: "profanity", Score: 1}}, true, wamGroupMsg())
	if len(acts.revoked) != 1 || acts.revoked[0] != "hook:moderation:M1" {
		t.Fatalf("revoked = %v", acts.revoked)
	}
	if len(acts.sent) != 1 || acts.sent[0] != "Removed by moderation" {
		t.Fatalf("notice = %v", acts.sent)
	}
	if !wamHas(aud.a, "moderation.flagged") || !wamHas(aud.a, "moderation.revoked") {
		t.Fatalf("audit = %v", aud.a)
	}
}

func TestWamModerationNotAdmin(t *testing.T) {
	acts, aud, events := wamRun(t, wamBase, wamStub{v: mod.WamVerdict{Risky: true}}, false, wamGroupMsg())
	if len(acts.revoked) != 0 {
		t.Fatal("must not revoke without admin")
	}
	if !wamHas(aud.a, "moderation.flagged_no_admin") || len(events) != 1 || events[0].Type != core.WamEvtAlert {
		t.Fatalf("audit=%v events=%v", aud.a, events)
	}
}

func TestWamModerationScopeAndClean(t *testing.T) {
	dm := wamGroupMsg()
	dm.IsGroup = false
	acts, aud, _ := wamRun(t, wamBase, wamStub{v: mod.WamVerdict{Risky: true}}, true, dm)
	if len(acts.revoked) != 0 || len(aud.a) != 0 {
		t.Fatal("DMs are out of scope for scope=groups")
	}
	own := wamGroupMsg()
	own.FromMe = true
	acts, _, _ = wamRun(t, wamBase, wamStub{v: mod.WamVerdict{Risky: true}}, true, own)
	if len(acts.revoked) != 0 {
		t.Fatal("own messages must be skipped")
	}
	acts, aud, _ = wamRun(t, wamBase, wamStub{}, true, wamGroupMsg())
	if len(acts.revoked) != 0 || len(aud.a) != 0 {
		t.Fatal("clean message should cause no action")
	}
}

func TestWamModerationFailModes(t *testing.T) {
	down := wamStub{err: errors.New("connection refused")}
	_, aud, events := wamRun(t, wamBase, down, true, wamGroupMsg())
	if !wamHas(aud.a, "moderation.error") || wamHas(aud.a, "moderation.review") || len(events) != 0 {
		t.Fatalf("open: audit=%v events=%v", aud.a, events)
	}
	closed := wamBase
	closed.FailMode = "closed"
	_, aud, events = wamRun(t, closed, down, true, wamGroupMsg())
	if !wamHas(aud.a, "moderation.review") || len(events) != 1 {
		t.Fatalf("closed: audit=%v events=%v", aud.a, events)
	}
	if wamHas(aud.a, "hook.error") {
		t.Fatal("handled failures must not also be audited as hook.error")
	}
}

func TestWamModerationFlagOnly(t *testing.T) {
	cfg := wamBase
	cfg.Action = "flag"
	acts, aud, events := wamRun(t, cfg, wamStub{v: mod.WamVerdict{Risky: true}}, true, wamGroupMsg())
	if len(acts.revoked) != 0 || !wamHas(aud.a, "moderation.flagged") || len(events) != 1 {
		t.Fatalf("revoked=%v audit=%v", acts.revoked, aud.a)
	}
}

func wamHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestWamModerationPerChat(t *testing.T) {
	on, off := true, false
	settings := map[string]*bool{"on@g.us": &on, "off@g.us": &off}
	lookup := func(_ context.Context, jid string) (*bool, error) { return settings[jid], nil }
	msg := func(chat string, group bool) *core.WamMessage {
		return &core.WamMessage{ChatJID: chat, IsGroup: group, Text: "hi"}
	}
	cases := []struct {
		scope, chat string
		group, want bool
	}{
		{"selected", "on@g.us", true, true},
		{"selected", "unset@g.us", true, false},
		{"groups", "unset@g.us", true, true},
		{"groups", "off@g.us", true, false},
		{"groups", "dm@s.whatsapp.net", false, false},
		{"all", "dm@s.whatsapp.net", false, true},
	}
	for _, c := range cases {
		cfg := wamBase
		cfg.Scope = c.scope
		h := WamNew(cfg, wamStub{}).WamWithChatSettings(lookup)
		if got := h.WamMatch(msg(c.chat, c.group)); got != c.want {
			t.Errorf("scope=%s chat=%s: got %v, want %v", c.scope, c.chat, got, c.want)
		}
	}
}

func TestWamModerationBuildAndCheck(t *testing.T) {
	if _, err := WamNewFromConfig(config.WamModeration{}); err == nil || !strings.Contains(err.Error(), "moderation.endpoint") {
		t.Fatalf("no checker should say what to set, got %v", err)
	}
	if _, err := WamNewFromConfig(config.WamModeration{SafeBrowsingKeyEnv: "WAM_TEST_UNSET_KEY"}); err == nil || !strings.Contains(err.Error(), "WAM_TEST_UNSET_KEY") {
		t.Fatalf("missing env key should be named, got %v", err)
	}
	h := WamNew(wamBase, wamStub{err: errors.New("connection refused")})
	if err := h.WamCheck(context.Background()); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("check should surface the error, got %v", err)
	}
	if err := WamNew(wamBase, wamStub{}).WamCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, info := range hooks.WamRegistered() {
		found = found || (info.Name == WamHookName && info.Title == "Moderation")
	}
	if !found {
		t.Fatal("moderation must register itself")
	}
}
