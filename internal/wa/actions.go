package wa

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamMaxTextLen bounds outgoing text size.
const WamMaxTextLen = 65536

func wamHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (c *WamClient) wamReady() error {
	cli := c.wamClient()
	if cli.Store.ID == nil || !cli.IsConnected() || !cli.IsLoggedIn() {
		return WamErrNotConnected
	}
	return nil
}

func wamParseChat(chat string) (types.JID, error) {
	jid, err := types.ParseJID(chat)
	if err != nil || jid.User == "" {
		return types.EmptyJID, fmt.Errorf("invalid chat JID %q", chat)
	}
	return jid, nil
}

// wamRecord writes attribution + audit for a successful outgoing action.
// Errors here are logged but do not undo the WhatsApp action, which already happened.
func (c *WamClient) wamRecord(ctx context.Context, actor core.WamActor, action, chat, msgID, payload string, details map[string]any) {
	if err := c.store.WamRecordOutgoing(ctx, chat, msgID, action, actor, wamHash(payload)); err != nil {
		c.log.Error("record attribution", "err", err, "action", action, "actor", actor.WamString())
	}
	if details == nil {
		details = map[string]any{}
	}
	details["chat"] = chat
	details["msg_id"] = msgID
	if payload != "" {
		details["payload_sha256"] = wamHash(payload)
	}
	_ = c.auditor.WamWrite(ctx, actor, "message."+action, chat+"/"+msgID, details)
}

func (c *WamClient) wamAuditFailure(ctx context.Context, actor core.WamActor, action, chat, msgID string, err error) {
	_ = c.auditor.WamWrite(ctx, actor, "message."+action+"_failed", chat+"/"+msgID, map[string]any{"error": err.Error()})
}

// WamSendText sends a text message, optionally quoting quotedID.
func (c *WamClient) WamSendText(ctx context.Context, actor core.WamActor, chat, text, quotedID string) (*core.WamMessage, error) {
	text = strings.TrimRight(text, " \t\r\n")
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("message is empty")
	}
	if len(text) > WamMaxTextLen {
		return nil, errors.New("message is too long")
	}
	jid, err := wamParseChat(chat)
	if err != nil {
		return nil, err
	}
	if err := c.wamReady(); err != nil {
		return nil, err
	}
	text, mentioned := c.wamMentionContext(ctx, jid, text)
	msg := &waE2E.Message{Conversation: proto.String(text)}
	var quotedText string
	if quotedID != "" {
		q, err := c.store.WamGetMessage(ctx, chat, quotedID)
		if err != nil {
			return nil, fmt.Errorf("quoted message: %w", err)
		}
		quotedText = q.Text
		ci := &waE2E.ContextInfo{
			StanzaID:      proto.String(q.ID),
			QuotedMessage: &waE2E.Message{Conversation: proto.String(q.Text)},
		}
		if q.FromMe {
			ci.Participant = proto.String(c.wamOwnJID().String())
		} else {
			ci.Participant = proto.String(q.SenderJID)
		}
		msg = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String(text), ContextInfo: ci}}
	}
	msg = wamWithMentions(msg, mentioned)
	cli := c.wamClient()
	resp, err := cli.SendMessage(ctx, jid, msg)
	if err != nil {
		c.wamAuditFailure(ctx, actor, "send", chat, "", err)
		return nil, err
	}
	m := &core.WamMessage{
		ChatJID: chat, ID: resp.ID, SenderJID: c.wamOwnJID().String(), SenderName: "You",
		FromMe: true, IsGroup: jid.Server == types.GroupServer, Timestamp: resp.Timestamp,
		Kind: "text", Text: text, QuotedID: quotedID, QuotedText: quotedText, Status: "sent", Read: true,
		SentBy: actor.WamString(),
	}
	if _, err := c.store.WamUpsertMessage(ctx, m); err != nil {
		c.log.Error("store sent message", "err", err)
	}
	c.wamRecord(ctx, actor, "send", chat, resp.ID, text, map[string]any{"length": len(text), "quoted_id": quotedID, "mentions": len(mentioned)})
	m.Mentions = c.wamMentionsIn(ctx, m.Text, m.QuotedText)
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageNew, Data: m})
	c.wamPublishChat(ctx, chat)
	return m, nil
}

// WamEditText edits one of our own text messages.
func (c *WamClient) WamEditText(ctx context.Context, actor core.WamActor, chat, id, text string) error {
	text = strings.TrimRight(text, " \t\r\n")
	if strings.TrimSpace(text) == "" {
		return errors.New("message is empty")
	}
	if len(text) > WamMaxTextLen {
		return errors.New("message is too long")
	}
	jid, err := wamParseChat(chat)
	if err != nil {
		return err
	}
	orig, err := c.store.WamGetMessage(ctx, chat, id)
	if err != nil {
		return err
	}
	if !orig.FromMe {
		return WamErrNotOwn
	}
	if orig.RevokedAt != nil {
		return errors.New("message was deleted")
	}
	if time.Since(orig.Timestamp) > WamEditWindow {
		return WamErrEditWindow
	}
	if err := c.wamReady(); err != nil {
		return err
	}
	cli := c.wamClient()
	if _, err := cli.SendMessage(ctx, jid, cli.BuildEdit(jid, id, &waE2E.Message{Conversation: proto.String(text)})); err != nil {
		c.wamAuditFailure(ctx, actor, "edit", chat, id, err)
		return err
	}
	now := time.Now()
	if err := c.store.WamMarkEdited(ctx, chat, id, text, now); err != nil {
		c.log.Error("store edit", "err", err)
	}
	c.wamRecord(ctx, actor, "edit", chat, id, text, map[string]any{"previous_sha256": wamHash(orig.Text)})
	if m, err := c.store.WamGetMessage(ctx, chat, id); err == nil {
		c.WamNameMessages(ctx, []*core.WamMessage{m})
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageEdited, Data: m})
	}
	c.wamPublishChat(ctx, chat)
	return nil
}

// WamRevoke deletes a message for everyone. Our own messages can always be
// revoked; other people's messages only in groups where we are admin.
func (c *WamClient) WamRevoke(ctx context.Context, actor core.WamActor, chat, id string) error {
	jid, err := wamParseChat(chat)
	if err != nil {
		return err
	}
	orig, err := c.store.WamGetMessage(ctx, chat, id)
	if err != nil {
		return err
	}
	if orig.RevokedAt != nil {
		return nil
	}
	sender := types.EmptyJID
	if !orig.FromMe {
		if jid.Server != types.GroupServer {
			return WamErrCannotRevoke
		}
		isAdmin, err := c.WamIsGroupAdmin(ctx, chat)
		if err != nil {
			return err
		}
		if !isAdmin {
			return WamErrNotGroupAdmin
		}
		sender, err = types.ParseJID(orig.SenderJID)
		if err != nil {
			return fmt.Errorf("bad sender JID: %w", err)
		}
	}
	if err := c.wamReady(); err != nil {
		return err
	}
	cli := c.wamClient()
	if _, err := cli.SendMessage(ctx, jid, cli.BuildRevoke(jid, sender, id)); err != nil {
		c.wamAuditFailure(ctx, actor, "revoke", chat, id, err)
		return err
	}
	if err := c.store.WamMarkRevoked(ctx, chat, id, time.Now()); err != nil {
		c.log.Error("store revoke", "err", err)
	}
	c.wamRecord(ctx, actor, "revoke", chat, id, "", map[string]any{
		"original_sender": orig.SenderJID, "original_from_me": orig.FromMe, "original_sha256": wamHash(orig.Text),
	})
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageRevoked, Data: map[string]any{"chat_jid": chat, "id": id, "revoked_by": actor.WamString()}})
	c.wamPublishChat(ctx, chat)
	return nil
}

// WamReact sends (or with emoji "" removes) a reaction.
func (c *WamClient) WamReact(ctx context.Context, actor core.WamActor, chat, id, emoji string) error {
	jid, err := wamParseChat(chat)
	if err != nil {
		return err
	}
	orig, err := c.store.WamGetMessage(ctx, chat, id)
	if err != nil {
		return err
	}
	if err := c.wamReady(); err != nil {
		return err
	}
	sender := c.wamOwnJID()
	if !orig.FromMe {
		if sender, err = types.ParseJID(orig.SenderJID); err != nil {
			return err
		}
	}
	cli := c.wamClient()
	if _, err := cli.SendMessage(ctx, jid, cli.BuildReaction(jid, sender, id, emoji)); err != nil {
		c.wamAuditFailure(ctx, actor, "react", chat, id, err)
		return err
	}
	c.wamRecord(ctx, actor, "react", chat, id, emoji, map[string]any{"emoji": emoji})
	return nil
}

// WamMarkRead sends read receipts for all unread incoming messages in a chat.
func (c *WamClient) WamMarkRead(ctx context.Context, actor core.WamActor, chat string) error {
	jid, err := wamParseChat(chat)
	if err != nil {
		return err
	}
	unread, err := c.store.WamUnreadIncoming(ctx, chat)
	if err != nil || len(unread) == 0 {
		return err
	}
	if c.wamReady() == nil {
		bySender := map[string][]types.MessageID{}
		for _, m := range unread {
			bySender[m.SenderJID] = append(bySender[m.SenderJID], m.ID)
		}
		cli := c.wamClient()
		for senderStr, ids := range bySender {
			sender := types.EmptyJID
			if jid.Server == types.GroupServer {
				sender, _ = types.ParseJID(senderStr)
			}
			if err := cli.MarkRead(ctx, ids, time.Now(), jid, sender); err != nil {
				c.log.Warn("mark read", "err", err)
			}
		}
	}
	if err := c.store.WamMarkReadIDs(ctx, chat, nil); err != nil {
		return err
	}
	_ = c.auditor.WamWrite(ctx, actor, "chat.read", chat, map[string]any{"count": len(unread)})
	c.wamPublishChat(ctx, chat)
	return nil
}

// WamIsGroupAdmin reports whether our number is an admin of the group (cached for 5 minutes).
func (c *WamClient) WamIsGroupAdmin(ctx context.Context, chat string) (bool, error) {
	c.adminMu.Lock()
	e, ok := c.adminCache[chat]
	c.adminMu.Unlock()
	if ok && time.Since(e.at) < 5*time.Minute {
		return e.isAdmin, nil
	}
	jid, err := wamParseChat(chat)
	if err != nil {
		return false, err
	}
	if jid.Server != types.GroupServer {
		return false, nil
	}
	if err := c.wamReady(); err != nil {
		return false, err
	}
	gi, err := c.wamClient().GetGroupInfo(ctx, jid)
	if err != nil {
		return false, err
	}
	return c.wamCacheAdmin(gi), nil
}

func (c *WamClient) wamCacheAdmin(gi *types.GroupInfo) bool {
	cli := c.wamClient()
	own, ownLID := c.wamOwnJID(), cli.Store.GetLID()
	isAdmin := false
	for _, p := range gi.Participants {
		if (p.JID.User == own.User || (!ownLID.IsEmpty() && p.JID.User == ownLID.User) ||
			p.PhoneNumber.User == own.User || (!ownLID.IsEmpty() && p.LID.User == ownLID.User)) && (p.IsAdmin || p.IsSuperAdmin) {
			isAdmin = true
			break
		}
	}
	c.adminMu.Lock()
	c.adminCache[gi.JID.String()] = wamAdminEntry{isAdmin: isAdmin, name: gi.Name, at: time.Now()}
	c.adminMu.Unlock()
	return isAdmin
}

func (c *WamClient) wamInvalidateAdmin(chat string) {
	c.adminMu.Lock()
	delete(c.adminCache, chat)
	c.adminMu.Unlock()
}
