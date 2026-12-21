package wa

import (
	"context"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

func (c *WamClient) wamHandleEvent(raw any) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	switch evt := raw.(type) {
	case *events.Message:
		c.wamHandleMessage(ctx, evt, true)
	case *events.HistorySync:
		go c.wamHandleHistorySync(evt) // can be large; don't block the event loop
	case *events.Contact, *events.PushName, *events.BusinessName, *events.AppStateSyncComplete:
		c.wamNamesChanged() // the phone's address book or someone's WhatsApp name changed
		if _, ok := evt.(*events.AppStateSyncComplete); ok {
			go c.wamSyncPins()
		}
	case *events.Pin:
		// The setting is already stored, under whichever address WhatsApp used.
		chat := c.wamNormalizeChat(ctx, types.MessageSource{Chat: evt.JID, IsGroup: evt.JID.Server == types.GroupServer}).String()
		if did, err := c.store.WamSetPinned(ctx, chat, evt.Action.GetPinned()); err != nil {
			c.log.Warn("save pinned chat", "chat", chat, "err", err)
		} else if did {
			c.wamPublishChat(ctx, chat)
		}
	case *events.Receipt:
		c.wamHandleReceipt(ctx, evt)
	case *events.MediaRetry:
		c.wamHandleMediaRetry(evt)
	case *events.CallOffer:
		c.wamHandleCall(ctx, evt.BasicCallMeta, wamCallIsVideo(evt), false)
	case *events.CallOfferNotice:
		c.wamHandleCall(ctx, evt.BasicCallMeta, evt.Media == "video", evt.Type == "group")
	case *events.Connected:
		cli := c.wamClient()
		st := WamStatus{State: WamStateConnected}
		if cli.Store.ID != nil {
			st.JID = cli.Store.ID.ToNonAD().String()
		}
		st.PushName = cli.Store.PushName
		c.wamSetStatus(st)
		go func() {
			c.wamSyncGroups()
			c.wamMergeLIDs()
			c.wamSyncPins()
		}()
	case *events.Disconnected:
		if c.WamStatus().State == WamStateConnected {
			c.wamSetStatus(WamStatus{State: WamStateDisconnected, JID: c.WamStatus().JID})
		}
	case *events.PairSuccess:
		c.wamResetProfile()
		_ = c.auditor.WamWrite(ctx, core.WamSystemActor, "wa.paired", evt.ID.ToNonAD().String(), map[string]any{"platform": evt.Platform, "business_name": evt.BusinessName})
		c.wamSetStatus(WamStatus{State: WamStateConnecting, JID: evt.ID.ToNonAD().String()})
	case *events.LoggedOut:
		_ = c.auditor.WamWrite(ctx, core.WamSystemActor, "wa.logged_out", "", map[string]any{"on_connect": evt.OnConnect, "reason": evt.Reason.String()})
		go c.wamResetDevice() // whatsmeow already deleted the device store
	case *events.GroupInfo:
		if evt.Name != nil {
			_ = c.store.WamSetChatName(ctx, evt.JID.String(), evt.Name.Name, true, false)
			c.wamPublishChat(ctx, evt.JID.String())
		}
		c.wamInvalidateAdmin(evt.JID.String())
	case *events.JoinedGroup:
		_ = c.store.WamSetChatName(ctx, evt.JID.String(), evt.GroupName.Name, true, false)
	}
}

// wamNormalizeChat maps DM chats addressed by LID to the phone-number JID, so a
// contact doesn't show up as two different chats.
func (c *WamClient) wamNormalizeChat(ctx context.Context, src types.MessageSource) types.JID {
	chat := src.Chat.ToNonAD()
	if src.IsGroup || chat.Server != types.HiddenUserServer {
		return chat
	}
	alt := src.SenderAlt
	if src.IsFromMe {
		alt = src.RecipientAlt
	}
	if alt.Server == types.DefaultUserServer {
		return alt.ToNonAD()
	}
	if pn, err := c.wamClient().Store.LIDs.GetPNForLID(ctx, chat); err == nil && !pn.IsEmpty() {
		return pn.ToNonAD()
	}
	return chat
}

// wamNormalizeUser maps a person's LID to their phone-number JID when it is known.
func (c *WamClient) wamNormalizeUser(ctx context.Context, jid, alt types.JID) types.JID {
	jid = jid.ToNonAD()
	if jid.Server != types.HiddenUserServer {
		return jid
	}
	if alt.Server == types.DefaultUserServer {
		return alt.ToNonAD()
	}
	if pn, err := c.wamClient().Store.LIDs.GetPNForLID(ctx, jid); err == nil && !pn.IsEmpty() {
		return pn.ToNonAD()
	}
	return jid
}

// wamMergeLIDs folds chats and senders stored under a LID into the phone-number
// chat once WhatsApp has told us the mapping. Reports whether anything changed.
func (c *WamClient) wamMergeLIDs() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	merged, err := c.store.WamMergeLIDs(ctx)
	if err != nil {
		c.log.Warn("merge lid chats", "err", err)
		return false
	}
	if len(merged) == 0 {
		return false
	}
	c.log.Info("merged lid chats into phone-number chats", "chats", len(merged))
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtChatsResync})
	return true
}

// wamDisplayName finds the best display name for a user JID.
func (c *WamClient) wamDisplayName(ctx context.Context, jid, alt types.JID, pushName string) string {
	pn := c.wamNormalizeUser(ctx, jid, alt)
	if name := c.WamContactName(ctx, pn.String()); name != "" && !strings.HasPrefix(name, "~ ") {
		return name // saved in the phone's address book
	}
	if pushName != "" {
		return "~ " + pushName
	}
	if name := c.WamContactName(ctx, pn.String()); name != "" {
		return name
	}
	jid = pn
	if jid.Server == types.DefaultUserServer {
		return "+" + jid.User
	}
	return jid.User
}

func (c *WamClient) wamHandleMessage(ctx context.Context, evt *events.Message, live bool) {
	chat := c.wamNormalizeChat(ctx, evt.Info.MessageSource)
	chatStr := chat.String()
	if chat.Server == types.BroadcastServer || chat.Server == types.NewsletterServer {
		return // status updates and channels are out of scope
	}

	if pm := evt.Message.GetProtocolMessage(); pm != nil {
		targetID := pm.GetKey().GetID()
		switch pm.GetType() {
		case waE2E.ProtocolMessage_REVOKE:
			if err := c.store.WamMarkRevoked(ctx, chatStr, targetID, evt.Info.Timestamp); err != nil {
				c.log.Error("mark revoked", "err", err)
				return
			}
			c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageRevoked, Data: map[string]any{"chat_jid": chatStr, "id": targetID}})
			c.wamPublishChat(ctx, chatStr)
		case waE2E.ProtocolMessage_MESSAGE_EDIT:
			newText := wamTextOf(pm.GetEditedMessage())
			if err := c.store.WamMarkEdited(ctx, chatStr, targetID, newText, evt.Info.Timestamp); err != nil {
				c.log.Error("mark edited", "err", err)
				return
			}
			if m, err := c.store.WamGetMessage(ctx, chatStr, targetID); err == nil {
				c.WamNameMessages(ctx, []*core.WamMessage{m})
				c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageEdited, Data: m})
				c.wamPublishChat(ctx, chatStr)
				if live {
					c.wamDispatch(m) // edited text is re-checked by hooks (e.g. moderation)
				}
			}
		}
		return
	}

	if r := evt.Message.GetReactionMessage(); r != nil {
		c.wamHandleReaction(ctx, chatStr, evt, r, live)
		return
	}
	if se := evt.Message.GetSecretEncryptedMessage(); se != nil {
		if se.GetSecretEncType() == waE2E.SecretEncryptedMessage_EVENT_EDIT {
			c.wamHandleEventEdit(ctx, chatStr, evt)
		}
		return
	}
	if evt.Message.GetEncEventResponseMessage() != nil {
		c.wamHandleEventResponse(ctx, chatStr, evt, live)
		return
	}
	if evt.Message.GetPollUpdateMessage() != nil {
		c.wamHandlePollVote(ctx, chatStr, evt, live)
		return
	}
	if p := wamPollOf(evt.Message); p != nil {
		c.wamSavePollDef(ctx, chatStr, evt.Info, p)
	}

	kind, text, ci := wamExtract(evt.Message)
	if kind == "" {
		return
	}
	m := &core.WamMessage{
		ChatJID:   chatStr,
		ID:        evt.Info.ID,
		SenderJID: c.wamNormalizeUser(ctx, evt.Info.Sender, evt.Info.SenderAlt).String(),
		FromMe:    evt.Info.IsFromMe,
		IsGroup:   evt.Info.IsGroup,
		Timestamp: evt.Info.Timestamp,
		Kind:      kind,
		Text:      text,
		Read:      !live,
		Media:     wamMediaOf(evt.Message),
		WamExtra:  wamExtraOf(evt.Message),
	}
	if m.FromMe {
		m.SenderName = "You"
		m.Status = "sent"
	} else {
		m.SenderName = c.wamDisplayName(ctx, evt.Info.Sender, evt.Info.SenderAlt, evt.Info.PushName)
	}
	if ci.GetIsForwarded() {
		m.Forwarded = max(1, int(ci.GetForwardingScore()))
	}
	if ci != nil && ci.GetStanzaID() != "" {
		m.QuotedID = ci.GetStanzaID()
		m.QuotedText = wamTextOf(ci.GetQuotedMessage())
	}
	inserted, err := c.store.WamUpsertMessage(ctx, m)
	if err != nil {
		c.log.Error("store message", "err", err)
		return
	}
	if !inserted {
		_ = c.store.WamFillExtra(ctx, m.ChatJID, m.ID, m.WamExtra) // seen before this content was kept
		return
	}
	c.wamEnsureChatName(ctx, chat, evt.Info)
	if live && chat.Server == types.HiddenUserServer {
		// The phone number may be known by now (whatsmeow learns mappings as it goes).
		defer c.wamMergeLIDs()
	}
	if live {
		if strings.ContainsAny(m.Text+m.QuotedText, "@＠") {
			m.Mentions = c.wamMentionsIn(ctx, m.Text, m.QuotedText)
		}
		c.wamNamePolls(ctx, []*core.WamMessage{m}) // a new poll needs its options to show
		c.wamNameEvents(ctx, []*core.WamMessage{m})
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageNew, Data: m})
		c.wamPublishChat(ctx, chatStr)
		c.wamDispatch(m)
	}
}

func (c *WamClient) wamDispatch(m *core.WamMessage) {
	c.mu.RLock()
	fn := c.onIncoming
	c.mu.RUnlock()
	if fn != nil {
		fn(m)
	}
}

func (c *WamClient) wamEnsureChatName(ctx context.Context, chat types.JID, info types.MessageInfo) {
	existing, err := c.store.WamGetChat(ctx, chat.String())
	if err != nil || existing.Name != "" {
		return
	}
	if chat.Server == types.GroupServer {
		go func() {
			gctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if gi, err := c.wamClient().GetGroupInfo(gctx, chat); err == nil {
				_ = c.store.WamSetChatName(gctx, chat.String(), gi.Name, true, false)
				c.wamPublishChat(gctx, chat.String())
			}
		}()
		return
	}
	push := ""
	if !info.IsFromMe {
		push = info.PushName
	}
	_ = c.store.WamSetChatName(ctx, chat.String(), c.wamDisplayName(ctx, chat, types.EmptyJID, push), false, true)
}

func (c *WamClient) wamPublishChat(ctx context.Context, jid string) {
	if ch, err := c.store.WamGetChat(ctx, jid); err == nil {
		c.WamNameChats(ctx, []*core.WamChat{ch})
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtChatUpdated, Data: ch})
	}
}

func (c *WamClient) wamHandleReceipt(ctx context.Context, evt *events.Receipt) {
	chat := c.wamNormalizeChat(ctx, evt.MessageSource).String()
	switch evt.Type {
	case types.ReceiptTypeReadSelf:
		// Read on the phone or another linked device.
		_ = c.store.WamMarkReadIDs(ctx, chat, evt.MessageIDs)
		c.wamPublishChat(ctx, chat)
	case types.ReceiptTypeDelivered, types.ReceiptTypeInactive, types.ReceiptTypeRead, types.ReceiptTypePlayed:
		if evt.IsFromMe {
			return
		}
		status := "read"
		if evt.Type == types.ReceiptTypeDelivered || evt.Type == types.ReceiptTypeInactive {
			status = "delivered"
		}
		if err := c.store.WamSetStatus(ctx, chat, evt.MessageIDs, status); err != nil {
			c.log.Error("set status", "err", err)
			return
		}
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtReceipt, Data: map[string]any{"chat_jid": chat, "ids": evt.MessageIDs, "status": status}})
	}
}

func (c *WamClient) wamHandleHistorySync(evt *events.HistorySync) {
	ctx := context.Background()
	cli := c.wamClient()
	count := 0
	for _, conv := range evt.Data.GetConversations() {
		chatJID, err := types.ParseJID(conv.GetID())
		if err != nil {
			continue
		}
		for _, hm := range conv.GetMessages() {
			msgEvt, err := cli.ParseWebMessage(chatJID, hm.GetMessage())
			if err != nil {
				continue
			}
			c.wamHandleMessage(ctx, msgEvt, false)
			count++
			if len(hm.GetMessage().GetEventResponses()) > 0 {
				c.wamHistoryEventResponses(ctx, chatJID, c.wamNormalizeChat(ctx, msgEvt.Info.MessageSource).String(), hm.GetMessage())
			}
			if len(hm.GetMessage().GetPollUpdates()) > 0 {
				c.wamHistoryPollVotes(ctx, chatJID, c.wamNormalizeChat(ctx, msgEvt.Info.MessageSource).String(), hm.GetMessage())
			}
			if len(hm.GetMessage().GetReactions()) > 0 {
				c.wamHistoryReactions(ctx, chatJID, c.wamNormalizeChat(ctx, msgEvt.Info.MessageSource).String(), hm.GetMessage())
			}
			if msgEvt.Info.IsFromMe {
				if st := wamHistoryStatus(hm.GetMessage().GetStatus()); st != "" {
					norm := c.wamNormalizeChat(ctx, msgEvt.Info.MessageSource).String()
					_ = c.store.WamSetStatus(ctx, norm, []string{msgEvt.Info.ID}, st)
				}
			}
		}
		norm := c.wamNormalizeChat(ctx, types.MessageSource{Chat: chatJID, IsGroup: chatJID.Server == types.GroupServer}).String()
		if name := conv.GetName(); name != "" {
			_ = c.store.WamSetChatName(ctx, norm, name, chatJID.Server == types.GroupServer, false)
		}
		if n := conv.GetUnreadCount(); n > 0 {
			_ = c.store.WamSetUnreadLatest(ctx, norm, int(n))
		}
	}
	if c.wamMergeLIDs() {
		count++ // make sure clients reload
	}
	c.wamSyncPins() // chats from the history may already be pinned
	if count > 0 {
		c.log.Info("history sync stored", "messages", count, "type", evt.Data.GetSyncType().String())
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtChatsResync})
	}
}

// wamSyncGroups refreshes group names after connecting.
func (c *WamClient) wamSyncGroups() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	groups, err := c.wamClient().GetJoinedGroups(ctx)
	if err != nil {
		c.log.Warn("get joined groups", "err", err)
		return
	}
	for _, g := range groups {
		_ = c.store.WamSetChatName(ctx, g.JID.String(), g.Name, true, false)
		c.wamCacheAdmin(g)
	}
}
