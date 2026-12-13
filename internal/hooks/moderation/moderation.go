// Package moderation is the hook that scans messages for malicious links and
// abusive text, and deletes them for everyone when the shared number is a group admin.
package moderation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
	mod "github.com/taronaeo/whatsapp-multiplexer/internal/moderation"
)

// WamHookName is the hook's name; its actions are attributed to "hook:moderation".
const WamHookName = "moderation"

type WamModerationHook struct {
	cfg         config.WamModeration
	moderator   mod.WamModerator
	chatSetting func(ctx context.Context, chatJID string) (*bool, error)
}

// WamWithChatSettings lets admins switch moderation on or off per chat (from
// the chat header). A chat that was never switched follows moderation.scope.
func (h *WamModerationHook) WamWithChatSettings(fn func(ctx context.Context, chatJID string) (*bool, error)) *WamModerationHook {
	h.chatSetting = fn
	return h
}

// wamOnFor reports whether a chat is moderated.
func (h *WamModerationHook) wamOnFor(chatJID string, isGroup bool) bool {
	if h.chatSetting != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if on, err := h.chatSetting(ctx, chatJID); err == nil && on != nil {
			return *on
		}
	}
	return h.cfg.WamDefaultFor(isGroup)
}

// The hook makes itself known; admins switch it on and off in Settings → Hooks.
// moderation.enabled in config.json is only the default until then.
func init() {
	hooks.WamRegister(hooks.WamHookInfo{
		Name:        WamHookName,
		Title:       "Moderation",
		Description: "Checks messages in the chats you pick (shield button in the chat header) for harmful text and bad links, and deletes them.",
		DefaultOn:   func(cfg *config.WamConfig) bool { return cfg.Moderation.Enabled },
		Build: func(env hooks.WamHookEnv) (hooks.WamHook, error) {
			h, err := WamNewFromConfig(env.Config.Moderation)
			if err != nil {
				return nil, err
			}
			if env.Store != nil {
				h.WamWithChatSettings(env.Store.WamChatModeration)
			}
			return h, nil
		},
	})
}

// WamNewFromConfig builds the hook from config. It fails when no checker is
// configured, saying what to set.
func WamNewFromConfig(cfg config.WamModeration) (*WamModerationHook, error) {
	var chain mod.WamChain
	if len(cfg.URLBlocklist) > 0 {
		chain = append(chain, mod.WamURLList{Block: cfg.URLBlocklist, Allow: cfg.URLAllowlist})
	}
	if cfg.SafeBrowsingKeyEnv != "" {
		if key := os.Getenv(cfg.SafeBrowsingKeyEnv); key != "" {
			chain = append(chain, mod.WamSafeBrowsing{APIKey: key, Allow: cfg.URLAllowlist, Timeout: time.Duration(cfg.TimeoutMS) * time.Millisecond})
		}
	}
	if cfg.Endpoint != "" {
		apiKey := ""
		if cfg.APIKeyEnv != "" {
			apiKey = os.Getenv(cfg.APIKeyEnv)
		}
		g, err := mod.WamNewGuardian(mod.WamGuardianConfig{
			Provider: cfg.Provider, Endpoint: cfg.Endpoint, Model: cfg.Model, APIKey: apiKey,
			Risks: cfg.Risks, Threshold: cfg.Threshold, Timeout: time.Duration(cfg.TimeoutMS) * time.Millisecond,
			Client: &http.Client{},
		})
		if err != nil {
			return nil, err
		}
		chain = append(chain, g)
	}
	if len(chain) == 0 {
		if cfg.SafeBrowsingKeyEnv != "" {
			return nil, fmt.Errorf("nothing to check with: %s is not set in the server's environment, and moderation.endpoint and moderation.url_blocklist are empty in config.json", cfg.SafeBrowsingKeyEnv)
		}
		return nil, errors.New("nothing to check with: set moderation.endpoint (the Granite Guardian server) or moderation.url_blocklist in config.json, then restart")
	}
	return WamNew(cfg, chain), nil
}

// WamCheck runs one harmless test message through every checker when the hook
// is switched on, so an unreachable model server or a wrong model name shows
// up in Settings straight away instead of on the first real message.
func (h *WamModerationHook) WamCheck(ctx context.Context) error {
	if _, err := h.moderator.WamAssess(ctx, "Good morning everyone", nil); err != nil {
		where := h.cfg.Endpoint
		if where == "" {
			where = "the configured checker"
		}
		var opErr *net.OpError
		if errors.As(err, &opErr) {
			return fmt.Errorf("can't reach the model server at %s (%v). Check that it's running and moderation.endpoint is right", where, opErr.Err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("the model server at %s didn't answer in time. Check that it's running, or raise moderation.timeout_ms", where)
		}
		return fmt.Errorf("test check against %s failed: %w", where, err)
	}
	return nil
}

// WamNew builds the hook with an explicit moderator (used by tests and custom wiring).
func WamNew(cfg config.WamModeration, m mod.WamModerator) *WamModerationHook {
	return &WamModerationHook{cfg: cfg, moderator: m}
}

func (h *WamModerationHook) WamName() string { return WamHookName }

func (h *WamModerationHook) WamMatch(msg *hooks.WamMessage) bool {
	if msg.FromMe || msg.RevokedAt != nil || msg.Text == "" {
		return false
	}
	return h.wamOnFor(msg.ChatJID, msg.IsGroup)
}

func wamSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (h *WamModerationHook) WamHookMessage(ctx *hooks.WamCtx, msg *hooks.WamMessage) error {
	urls := mod.WamExtractURLs(msg.Text)
	v, err := h.moderator.WamAssess(ctx, msg.Text, urls)
	if err != nil && !v.Risky {
		ctx.WamAudit("moderation.error", map[string]any{"error": err.Error(), "fail_mode": h.cfg.FailMode})
		if h.cfg.FailMode == "closed" {
			ctx.WamAudit("moderation.review", map[string]any{"reason": "moderator unavailable"})
			ctx.WamNotifyStaff("Moderation is unavailable. This message was not checked and needs manual review.")
		}
		return hooks.WamErrSkip
	}
	if !v.Risky {
		return nil
	}
	hosts := make([]string, 0, len(urls))
	for _, u := range urls {
		hosts = append(hosts, mod.WamHost(u))
	}
	details := map[string]any{
		"category": v.Category, "score": v.Score, "reason": v.Reason, "source": v.Source,
		"sender": msg.SenderJID, "text_sha256": wamSHA(msg.Text), "url_hosts": hosts, "action": h.cfg.Action,
	}
	ctx.WamAudit("moderation.flagged", details)

	if h.cfg.Action == "flag" {
		ctx.WamNotifyStaff("Flagged by moderation (" + v.Category + "): " + v.Reason)
		return nil
	}
	can, err := ctx.WamCanDelete()
	if err != nil {
		ctx.WamAudit("moderation.revoke_failed", map[string]any{"error": err.Error()})
		ctx.WamNotifyStaff("Moderation flagged a message (" + v.Category + ") but could not check admin rights: " + err.Error())
		return hooks.WamErrSkip
	}
	if !can {
		ctx.WamAudit("moderation.flagged_no_admin", details)
		ctx.WamNotifyStaff("Moderation flagged a message (" + v.Category + ") but the shared number is not a group admin, so it cannot be deleted.")
		return nil
	}
	if err := ctx.WamDelete(); err != nil {
		ctx.WamAudit("moderation.revoke_failed", map[string]any{"error": err.Error()})
		return hooks.WamErrSkip
	}
	ctx.WamAudit("moderation.revoked", details)
	if h.cfg.NoticeText != "" {
		if _, err := ctx.WamSend(h.cfg.NoticeText); err != nil {
			ctx.WamLogger().Warn("moderation notice failed", "err", err)
		}
	}
	return nil
}
