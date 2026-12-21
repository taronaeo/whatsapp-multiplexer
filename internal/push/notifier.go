package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamStore is what the notifier needs from the database.
type WamStore interface {
	WamPushTargets(ctx context.Context) (map[string][]WamSubscription, error) // by signed-in email
	WamDeletePush(ctx context.Context, endpoint string) error
	WamGetChat(ctx context.Context, jid string) (*core.WamChat, error)
}

// WamNotifier is an event sink: it passes every event on and also pushes a
// notification for each new incoming message.
type WamNotifier struct {
	Next    core.WamEventSink
	Store   WamStore
	Key     *WamKey
	Subject string
	Log     *slog.Logger
	// Allowed says whether an email may still use the app.
	Allowed func(ctx context.Context, email string) bool
	// NameChats applies phone contact names (optional).
	NameChats func(ctx context.Context, chats []*core.WamChat)

	client *http.Client
	queue  chan core.WamMessage
}

// WamStart begins delivering in the background until ctx ends.
func (n *WamNotifier) WamStart(ctx context.Context) {
	n.queue = make(chan core.WamMessage, 256)
	n.client = &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-n.queue:
				n.wamDeliver(ctx, &m)
			}
		}
	}()
}

// WamPublish implements core.WamEventSink. It never blocks.
func (n *WamNotifier) WamPublish(evt core.WamEvent) {
	n.Next.WamPublish(evt)
	m, ok := evt.Data.(*core.WamMessage)
	// Messages that arrive late (after a reconnect) are not news any more.
	if !ok || n.queue == nil || evt.Type != core.WamEvtMessageNew || m.FromMe || time.Since(m.Timestamp) > 5*time.Minute {
		return
	}
	select {
	case n.queue <- *m:
	default:
		n.Log.Warn("push queue full; notification dropped")
	}
}

// WamBody is the notification's text for a message.
func WamBody(m *core.WamMessage) string {
	label := map[string]string{
		"image": "📷 Photo", "video": "🎥 Video", "audio": "🎤 Voice message", "document": "📄 Document",
		"sticker": "Sticker", "location": "📍 Location", "contact": "👤 Contact", "poll": "📊 Poll", "event": "📅 Event",
	}[m.Kind]
	text := m.Text
	switch {
	case label != "" && text != "":
		text = label + ": " + text
	case label != "":
		text = label
	}
	if r := []rune(text); len(r) > 150 {
		text = string(r[:150]) + "…"
	}
	if m.IsGroup && m.SenderName != "" {
		text = m.SenderName + ": " + text
	}
	return text
}

func (n *WamNotifier) wamDeliver(ctx context.Context, m *core.WamMessage) {
	targets, err := n.Store.WamPushTargets(ctx)
	if err != nil || len(targets) == 0 {
		if err != nil {
			n.Log.Error("push targets", "err", err)
		}
		return
	}
	title := m.SenderName
	if chat, err := n.Store.WamGetChat(ctx, m.ChatJID); err == nil {
		if n.NameChats != nil {
			n.NameChats(ctx, []*core.WamChat{chat})
		}
		if chat.Name != "" {
			title = chat.Name
		}
	}
	payload, err := json.Marshal(map[string]string{"title": title, "body": WamBody(m), "chat": m.ChatJID})
	if err != nil {
		return
	}
	for email, subs := range targets {
		if !n.Allowed(ctx, email) {
			continue
		}
		for _, sub := range subs {
			err := WamSend(ctx, n.client, n.Key, n.Subject, sub, payload)
			switch {
			case errors.Is(err, ErrGone):
				_ = n.Store.WamDeletePush(ctx, sub.Endpoint)
			case err != nil:
				// The endpoint is a secret, so it is not logged.
				var uerr *url.Error
				if errors.As(err, &uerr) {
					err = uerr.Err
				}
				n.Log.Warn("push failed", "email", email, "err", err)
			}
		}
	}
}
