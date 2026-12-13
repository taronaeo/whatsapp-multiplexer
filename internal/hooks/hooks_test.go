package hooks

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

type wamFakeActions struct {
	mu    sync.Mutex
	calls []string
}

func (f *wamFakeActions) rec(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *wamFakeActions) WamSendText(_ context.Context, a core.WamActor, chat, text, q string) (*core.WamMessage, error) {
	f.rec("send:" + a.WamString() + ":" + text + ":" + q)
	return &core.WamMessage{ID: "R"}, nil
}
func (f *wamFakeActions) WamEditText(context.Context, core.WamActor, string, string, string) error {
	return nil
}
func (f *wamFakeActions) WamRevoke(_ context.Context, a core.WamActor, chat, id string) error {
	f.rec("revoke:" + a.WamString() + ":" + id)
	return nil
}
func (f *wamFakeActions) WamReact(context.Context, core.WamActor, string, string, string) error {
	return nil
}
func (f *wamFakeActions) WamMarkRead(context.Context, core.WamActor, string) error { return nil }
func (f *wamFakeActions) WamIsGroupAdmin(context.Context, string) (bool, error)    { return true, nil }

type wamFakeAuditor struct {
	mu      sync.Mutex
	actions []string
}

func (a *wamFakeAuditor) WamWrite(_ context.Context, actor core.WamActor, action, _ string, _ any) error {
	a.mu.Lock()
	a.actions = append(a.actions, actor.WamString()+" "+action)
	a.mu.Unlock()
	return nil
}
func (a *wamFakeAuditor) has(s string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.actions {
		if x == s {
			return true
		}
	}
	return false
}

type wamFuncHook struct {
	name  string
	match func(*WamMessage) bool
	fn    func(*WamCtx, *WamMessage) error
}

func (h wamFuncHook) WamName() string                               { return h.name }
func (h wamFuncHook) WamMatch(m *WamMessage) bool                   { return h.match == nil || h.match(m) }
func (h wamFuncHook) WamHookMessage(c *WamCtx, m *WamMessage) error { return h.fn(c, m) }

func TestWamDispatcher(t *testing.T) {
	acts, aud := &wamFakeActions{}, &wamFakeAuditor{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := WamNewDispatcher(acts, aud, core.WamEventSinkFunc(func(core.WamEvent) {}), log, 2, 16, 100*time.Millisecond)

	d.WamRegisterHook(wamFuncHook{name: "echo", fn: func(c *WamCtx, m *WamMessage) error {
		_, err := c.WamReply("echo " + m.Text)
		return err
	}})
	d.WamRegisterHook(wamFuncHook{name: "skip", match: func(*WamMessage) bool { return false }, fn: func(*WamCtx, *WamMessage) error {
		t.Error("non-matching hook ran")
		return nil
	}})
	d.WamRegisterHook(wamFuncHook{name: "slow", fn: func(c *WamCtx, _ *WamMessage) error {
		<-c.Done()
		time.Sleep(10 * time.Millisecond)
		return nil
	}})
	d.WamRegisterHook(wamFuncHook{name: "boom", fn: func(*WamCtx, *WamMessage) error { panic("kaboom") }})
	if err := d.WamRegisterHook(wamFuncHook{name: "echo"}); err == nil {
		t.Fatal("duplicate name accepted")
	}

	d.WamDispatch(&WamMessage{ChatJID: "c", ID: "m1", Text: "hi"})
	d.WamClose()
	d.WamDispatch(&WamMessage{ChatJID: "c", ID: "m2"}) // after close: must not panic

	if len(acts.calls) != 1 || acts.calls[0] != "send:hook:echo:echo hi:m1" {
		t.Fatalf("calls = %v", acts.calls)
	}
	if !aud.has("hook:slow hook.timeout") {
		t.Errorf("timeout not audited: %v", aud.actions)
	}
	if !aud.has("hook:boom hook.error") {
		t.Errorf("panic not audited: %v", aud.actions)
	}
}

func (f *wamFakeActions) WamRejectCall(_ context.Context, a core.WamActor, c *core.WamCall) error {
	f.rec("reject:" + a.WamString() + ":" + c.ID)
	return nil
}

type wamCallHook struct{ wamFuncHook }

func (wamCallHook) WamHookCall(ctx context.Context, c *WamCall, act WamCallActions) error {
	return act.WamRejectCall(ctx, core.WamActor{Hook: "calls"}, c)
}

func TestWamDispatchCall(t *testing.T) {
	acts, aud := &wamFakeActions{}, &wamFakeAuditor{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := WamNewDispatcher(acts, aud, core.WamEventSinkFunc(func(core.WamEvent) {}), log, 1, 4, time.Second)
	defer d.WamClose()
	d.WamRegisterHook(wamCallHook{wamFuncHook{name: "calls"}})
	d.WamRegisterHook(wamFuncHook{name: "msgs"}) // not a call hook: ignored
	d.WamDispatchCall(&WamCall{ID: "C1"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		acts.mu.Lock()
		n := len(acts.calls)
		acts.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(acts.calls) != 1 || acts.calls[0] != "reject:hook:calls:C1" {
		t.Fatalf("calls = %v", acts.calls)
	}
}
