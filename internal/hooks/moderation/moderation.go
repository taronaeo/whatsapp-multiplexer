// Package moderation is the hook that scans messages for malicious links and
// abusive text, and deletes them for everyone when the shared number is a group admin.
package moderation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// WamNewFromConfig builds the hook from config. It returns nil when moderation
// is disabled or no checker is configured.
func WamNewFromConfig(cfg config.WamModeration) (*WamModerationHook, error) {
	if !cfg.Enabled {
		return nil, nil
	}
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
		return nil, nil
	}
	return WamNew(cfg, chain), nil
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
