// Package rejectcalls declines every incoming WhatsApp call on the shared
// number, which can make calls but has nobody to answer them.
package rejectcalls

import (
	"context"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
)

func init() {
	hooks.WamRegister(hooks.WamHookInfo{
		Name:        "reject-calls",
		Title:       "Reject incoming calls",
		Description: "Declines every incoming voice and video call right away. A missed-call note appears in the chat so staff can call back.",
		DefaultOn:   func(*config.WamConfig) bool { return true },
		Build:       func(hooks.WamHookEnv) (hooks.WamHook, error) { return wamHook{}, nil },
	})
}

type wamHook struct{}

func (wamHook) WamName() string                                       { return "reject-calls" }
func (wamHook) WamMatch(*hooks.WamMessage) bool                       { return false }
func (wamHook) WamHookMessage(*hooks.WamCtx, *hooks.WamMessage) error { return nil }

func (wamHook) WamHookCall(ctx context.Context, call *hooks.WamCall, act hooks.WamCallActions) error {
	return act.WamRejectCall(ctx, core.WamActor{Hook: "reject-calls"}, call)
}
