package hooks

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

type wamCheckedHook struct {
	wamFuncHook
	check error
}

func (h wamCheckedHook) WamCheck(context.Context) error { return h.check }

func TestWamRegistryAndSwitching(t *testing.T) {
	var runs atomic.Int32
	var checkErr error
	var buildErr error
	mk := func(name string) wamFuncHook {
		return wamFuncHook{name: name, fn: func(*WamCtx, *WamMessage) error { runs.Add(1); return nil }}
	}
	WamRegister(WamHookInfo{Name: "t-default-on", Title: "B", DefaultOn: func(*config.WamConfig) bool { return true },
		Build: func(WamHookEnv) (WamHook, error) { return mk("t-default-on"), nil }})
	WamRegister(WamHookInfo{Name: "t-checked", Title: "A",
		Build: func(WamHookEnv) (WamHook, error) {
			if buildErr != nil {
				return nil, buildErr
			}
			return wamCheckedHook{mk("t-checked"), checkErr}, nil
		}})
	defer func() {
		if recover() == nil {
			t.Error("registering a name twice must panic")
		}
	}()
	defer WamRegister(WamHookInfo{Name: "t-checked", Build: func(WamHookEnv) (WamHook, error) { return nil, nil }})

	aud := &wamFakeAuditor{}
	d := WamNewDispatcher(&wamFakeActions{}, aud, core.WamEventSinkFunc(func(core.WamEvent) {}), slog.New(slog.NewTextHandler(io.Discard, nil)), 1, 8, time.Second)
	defer d.WamClose()
	ctx, env := context.Background(), WamHookEnv{Config: &config.WamConfig{}}

	// Saved switch beats the default; the checked hook's start-up check fails.
	checkErr = errors.New("model server unreachable")
	if err := d.WamLoad(ctx, env, map[string]bool{"t-checked": true}); err != nil {
		t.Fatal(err)
	}
	st := d.WamStatuses()
	if len(st) != 2 || st[0].Title != "A" || st[0].On || st[0].Error != "model server unreachable" || !st[1].On {
		t.Fatalf("statuses after load = %+v", st)
	}
	if !aud.has("system hook.start_failed") {
		t.Fatal("a hook failing at start-up must be audited")
	}

	// Fix it and switch it on.
	checkErr = nil
	if err := d.WamEnable(ctx, env, "t-checked"); err != nil || !d.WamIsOn("t-checked") || d.WamStatuses()[0].Error != "" {
		t.Fatalf("enable: %v %+v", err, d.WamStatuses())
	}
	d.WamDispatch(&WamMessage{ChatJID: "c", ID: "1"})
	time.Sleep(50 * time.Millisecond)
	if runs.Load() != 2 {
		t.Fatalf("both hooks should run, got %d", runs.Load())
	}

	// Off means it no longer runs.
	if err := d.WamDisable("t-default-on"); err != nil {
		t.Fatal(err)
	}
	d.WamDispatch(&WamMessage{ChatJID: "c", ID: "2"})
	time.Sleep(50 * time.Millisecond)
	if runs.Load() != 3 {
		t.Fatalf("only the hook still on should run, got %d", runs.Load())
	}

	// A build error is returned and the hook stays off.
	_ = d.WamDisable("t-checked")
	buildErr = errors.New("set moderation.endpoint")
	if err := d.WamEnable(ctx, env, "t-checked"); err == nil || d.WamIsOn("t-checked") {
		t.Fatal("a failing build must leave the hook off")
	}
	if err := d.WamEnable(ctx, env, "nope"); !errors.Is(err, WamErrUnknownHook) {
		t.Fatalf("unknown hook: %v", err)
	}
}
