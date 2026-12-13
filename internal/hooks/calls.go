package hooks

import (
	"context"
	"errors"
	"fmt"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamCall is the incoming call type call hooks receive.
type WamCall = core.WamCall

// WamCallHook is implemented by hooks that also handle incoming calls.
// Call hooks run right away (not queued): the phone is ringing.
type WamCallHook interface {
	WamHookCall(ctx context.Context, call *WamCall, act WamCallActions) error
}

// WamCallActions is what call hooks can do. *wa.WamClient implements it.
type WamCallActions interface {
	WamRejectCall(ctx context.Context, actor core.WamActor, call *core.WamCall) error
}

// WamDispatchCall runs every switched-on call hook for an incoming call.
func (d *WamDispatcher) WamDispatchCall(call *WamCall) {
	act, ok := d.actions.(WamCallActions)
	if !ok {
		return
	}
	d.mu.RLock()
	var hs []WamHook
	for _, e := range d.entries {
		if _, ok := e.hook.(WamCallHook); ok {
			hs = append(hs, e.hook)
		}
	}
	d.mu.RUnlock()
	for _, h := range hs {
		go d.wamRunCall(h, call, act)
	}
}

func (d *WamDispatcher) wamRunCall(h WamHook, call *WamCall, act WamCallActions) {
	name := h.WamName()
	ctx, cancel := context.WithTimeout(context.Background(), d.timeout)
	defer cancel()
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		return h.(WamCallHook).WamHookCall(ctx, call, act)
	}()
	if err != nil && !errors.Is(err, WamErrSkip) {
		d.log.Error("call hook failed", "hook", name, "err", err)
		_ = d.auditor.WamWrite(context.Background(), core.WamActor{Hook: name}, "hook.error", call.ChatJID+"/call/"+call.ID, map[string]any{"error": wamTrim(err.Error(), 2000)})
	}
}
