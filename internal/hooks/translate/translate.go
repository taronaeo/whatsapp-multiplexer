// Package translate is the hook that shows an English translation under
// incoming messages written in another language. The translation is only shown
// inside the app: nothing is sent to WhatsApp.
package translate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
	"github.com/taronaeo/whatsapp-multiplexer/internal/translation"
)

// WamHookName is the hook's name.
const WamHookName = "translate"

const wamMaxChars = 4000

func init() {
	hooks.WamRegister(hooks.WamHookInfo{
		Name:        WamHookName,
		Title:       "Translate to English",
		Description: "Shows an English translation under incoming messages in other languages. Sends recent chat messages to your AI server; nothing is sent to WhatsApp.",
		DefaultOn:   func(*config.WamConfig) bool { return false },
		Build: func(env hooks.WamHookEnv) (hooks.WamHook, error) {
			return wamNewHook(env.Config.Translation, env.Store)
		},
	})
}

type wamHook struct {
	tr      *translation.WamTranslator
	store   *store.WamStore
	context int
	timeout time.Duration
}

func wamNewHook(cfg config.WamTranslation, st *store.WamStore) (*wamHook, error) {
	if cfg.Endpoint == "" {
		return nil, errors.New("set translation.endpoint (or moderation.endpoint) in config.json to your AI server")
	}
	if cfg.Model == "" || strings.Contains(strings.ToLower(cfg.Model), "guardian") {
		return nil, errors.New(`set translation.model in config.json to a chat model on your AI server, e.g. "granite3.3:2b" (Guardian models only answer yes/no and can't translate)`)
	}
	apiKey := ""
	if cfg.APIKeyEnv != "" {
		apiKey = os.Getenv(cfg.APIKeyEnv)
	}
	tr, err := translation.WamNew(translation.WamConfig{Provider: cfg.Provider, Endpoint: cfg.Endpoint, Model: cfg.Model, APIKey: apiKey})
	if err != nil {
		return nil, err
	}
	return &wamHook{tr: tr, store: st, context: cfg.ContextMessages, timeout: time.Duration(cfg.TimeoutMS) * time.Millisecond}, nil
}

func (h *wamHook) WamName() string { return WamHookName }

// WamCheck runs when the hook is switched on, so a wrong address or model shows at once.
func (h *wamHook) WamCheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	if _, err := h.tr.WamTranslate(ctx, nil, "Terima kasih banyak"); err != nil {
		return fmt.Errorf("the translation model didn't answer: %w", err)
	}
	return nil
}

// WamMatch picks incoming messages with words in them: text, and photo or video captions.
func (h *wamHook) WamMatch(m *hooks.WamMessage) bool {
	if m.FromMe || m.RevokedAt != nil || len(m.Text) > wamMaxChars {
		return false
	}
	switch m.Kind {
	case "text", "image", "video":
		return strings.IndexFunc(m.Text, unicode.IsLetter) >= 0
	}
	return false
}

func (h *wamHook) WamHookMessage(ctx *hooks.WamCtx, m *hooks.WamMessage) error {
	recent, err := h.store.WamListMessages(ctx, m.ChatJID, m.Timestamp.Add(time.Millisecond), h.context+1)
	if err != nil {
		return err
	}
	tctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	english, err := h.tr.WamTranslate(tctx, wamLines(recent, m.ID), m.Text)
	if err != nil || english == "" {
		return err
	}
	// Saved only if the text hasn't been edited or deleted meanwhile.
	ok, err := h.store.WamSetTranslation(ctx, m.ChatJID, m.ID, m.Text, english)
	if err != nil || !ok {
		return err
	}
	ctx.WamPublish(core.WamEvtTranslation, map[string]any{"chat_jid": m.ChatJID, "id": m.ID, "translation": english})
	return nil
}

// wamLines turns messages into model context without names or numbers:
// "Us" is the shared account, others are "Person 1", "Person 2", ...
func wamLines(msgs []*core.WamMessage, skipID string) []translation.WamLine {
	people := map[string]string{}
	var out []translation.WamLine
	for _, m := range msgs {
		if m.ID == skipID || m.RevokedAt != nil || strings.TrimSpace(m.Text) == "" {
			continue
		}
		who := "Us"
		if !m.FromMe {
			if people[m.SenderJID] == "" {
				people[m.SenderJID] = fmt.Sprintf("Person %d", len(people)+1)
			}
			who = people[m.SenderJID]
		}
		text := []rune(m.Text)
		out = append(out, translation.WamLine{Speaker: who, Text: string(text[:min(len(text), 500)])})
	}
	return out
}
