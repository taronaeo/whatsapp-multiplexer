package wa

import (
	"context"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// wamHandleReaction stores a live (or history) reaction message.
func (c *WamClient) wamHandleReaction(ctx context.Context, chat string, evt *events.Message, r *waE2E.ReactionMessage, live bool) {
	target := r.GetKey().GetID()
	if target == "" {
		return
	}
	sender := c.wamOwnJID()
	if !evt.Info.IsFromMe {
		sender = c.wamNormalizeUser(ctx, evt.Info.Sender, evt.Info.SenderAlt)
	}
	at := evt.Info.Timestamp
	if ms := r.GetSenderTimestampMS(); ms > 0 {
		at = time.UnixMilli(ms)
	}
	c.wamSaveReaction(ctx, chat, target, sender.String(), r.GetText(), at, live)
}

// wamHistoryReactions stores the reactions a history-sync message carries.
func (c *WamClient) wamHistoryReactions(ctx context.Context, chat types.JID, normChat string, hm *waWeb.WebMessageInfo) {
	target := hm.GetKey().GetID()
	for _, r := range hm.GetReactions() {
		k := r.GetKey()
		var sender types.JID
		switch {
		case k.GetFromMe():
			sender = c.wamOwnJID()
		case k.GetParticipant() != "":
			p, err := types.ParseJID(k.GetParticipant())
			if err != nil {
				continue
			}
			sender = c.wamNormalizeUser(ctx, p, types.EmptyJID)
		default:
			sender = c.wamNormalizeUser(ctx, chat, types.EmptyJID) // a direct chat: the other person
		}
		c.wamSaveReaction(ctx, normChat, target, sender.String(), r.GetText(), time.UnixMilli(r.GetSenderTimestampMS()), false)
	}
}

func (c *WamClient) wamSaveReaction(ctx context.Context, chat, target, sender, emoji string, at time.Time, publish bool) {
	if sender == "" {
		return
	}
	if err := c.store.WamSetReaction(ctx, chat, target, sender, emoji, at); err != nil {
		c.log.Error("store reaction", "err", err)
		return
	}
	if publish {
		c.wamPublishReactions(ctx, chat, target)
	}
}

// wamPublishReactions sends a message's current reactions to every browser.
func (c *WamClient) wamPublishReactions(ctx context.Context, chat, id string) {
	m := &core.WamMessage{ChatJID: chat, ID: id}
	c.wamNameReactions(ctx, []*core.WamMessage{m})
	reactions := m.Reactions
	if reactions == nil {
		reactions = []core.WamReaction{}
	}
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtReactions, Data: map[string]any{"chat_jid": chat, "id": id, "reactions": reactions}})
}

// wamNameReactions fills Reactions on messages of one chat, grouped by emoji
// in the order first used, with display names.
func (c *WamClient) wamNameReactions(ctx context.Context, msgs []*core.WamMessage) {
	if len(msgs) == 0 {
		return
	}
	chat := msgs[0].ChatJID
	ids := make([]string, 0, len(msgs))
	byID := map[string]*core.WamMessage{}
	for _, m := range msgs {
		if m.ChatJID == chat {
			ids = append(ids, m.ID)
			byID[m.ID] = m
		}
	}
	raw, err := c.store.WamReactionsFor(ctx, chat, ids)
	if err != nil {
		c.log.Error("load reactions", "err", err)
		return
	}
	own := c.wamOwnJID().String()
	for _, r := range raw {
		m := byID[r.MsgID]
		if m == nil {
			continue
		}
		name := "You"
		if r.SenderJID != own {
			name = c.wamReactorName(ctx, r.SenderJID)
		}
		i := -1
		for j := range m.Reactions {
			if m.Reactions[j].Emoji == r.Emoji {
				i = j
				break
			}
		}
		if i < 0 {
			m.Reactions = append(m.Reactions, core.WamReaction{Emoji: r.Emoji, Senders: []string{}})
			i = len(m.Reactions) - 1
		}
		m.Reactions[i].Count++
		m.Reactions[i].Senders = append(m.Reactions[i].Senders, name)
		if r.SenderJID == own {
			m.Reactions[i].Mine = true
		}
	}
}

func (c *WamClient) wamReactorName(ctx context.Context, jid string) string {
	if name := c.WamContactName(ctx, jid); name != "" {
		return name
	}
	if u, err := types.ParseJID(jid); err == nil && u.Server == types.DefaultUserServer {
		return "+" + u.User
	}
	return jid
}
