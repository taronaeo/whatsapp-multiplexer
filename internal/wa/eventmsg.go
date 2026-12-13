package wa

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/gcmutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// Event RSVPs ("Going" / "Maybe" / "Not going") are encrypted with a key derived
// from the event's message secret, like poll votes. whatsmeow has no public
// helper for them, so this mirrors its key derivation (msgsecret.go).

const wamSecretEventResponse = "Event Response"

func wamMsgSecretKey(useCase string, modSender types.JID, origID string, origSender types.JID, secret []byte) ([]byte, []byte) {
	o, s := origSender.ToNonAD().String(), modSender.ToNonAD().String()
	info := []byte(origID + o + s + useCase)
	return hkdfutil.SHA256(secret, nil, info, 32), fmt.Appendf(nil, "%s\x00%s", origID, s)
}

var wamResponseNames = map[waE2E.EventResponseMessage_EventResponseType]string{
	waE2E.EventResponseMessage_GOING:     "going",
	waE2E.EventResponseMessage_MAYBE:     "maybe",
	waE2E.EventResponseMessage_NOT_GOING: "not_going",
}

// wamHandleEventResponse decrypts and stores someone's RSVP.
func (c *WamClient) wamHandleEventResponse(ctx context.Context, chat string, evt *events.Message, live bool) {
	enc := evt.Message.GetEncEventResponseMessage()
	key := enc.GetEventCreationMessageKey()
	target := key.GetID()
	var origSender types.JID
	switch {
	case key.GetFromMe():
		origSender = evt.Info.Sender
	case evt.Info.Chat.Server == types.GroupServer:
		origSender, _ = types.ParseJID(key.GetParticipant())
	default:
		origSender, _ = types.ParseJID(key.GetRemoteJID())
	}
	cli := c.wamClient()
	secret, stored, err := cli.Store.MsgSecrets.GetMessageSecret(ctx, evt.Info.Chat, origSender, target)
	if err != nil || secret == nil {
		return // an event from before we were linked
	}
	var plain []byte
	for _, o := range []types.JID{origSender, stored} {
		k, ad := wamMsgSecretKey(wamSecretEventResponse, evt.Info.Sender, target, o, secret)
		if plain, err = gcmutil.Decrypt(k, enc.GetEncIV(), enc.GetEncPayload(), ad); err == nil {
			break
		}
	}
	if err != nil {
		c.log.Warn("decrypt event response", "err", err)
		return
	}
	var resp waE2E.EventResponseMessage
	if err := proto.Unmarshal(plain, &resp); err != nil {
		return
	}
	voter := c.wamOwnJID()
	if !evt.Info.IsFromMe {
		voter = c.wamNormalizeUser(ctx, evt.Info.Sender, evt.Info.SenderAlt)
	}
	var choice []string
	if n, ok := wamResponseNames[resp.GetResponse()]; ok {
		choice = []string{n}
	}
	at := evt.Info.Timestamp
	if resp.GetTimestampMS() > 0 {
		at = time.UnixMilli(resp.GetTimestampMS())
	}
	if err := c.store.WamSetPollVote(ctx, chat, target, voter.String(), choice, at); err != nil {
		c.log.Error("store event response", "err", err)
		return
	}
	if live {
		c.wamPublishEvent(ctx, chat, target)
	}
}

// wamHandleEventEdit applies an edited or cancelled event.
func (c *WamClient) wamHandleEventEdit(ctx context.Context, chat string, evt *events.Message) {
	msg, err := c.wamClient().DecryptSecretEncryptedMessage(ctx, evt)
	if err != nil || msg.GetEventMessage() == nil {
		return
	}
	target := evt.Message.GetSecretEncryptedMessage().GetTargetMessageKey().GetID()
	ev := msg.GetEventMessage()
	if err := c.store.WamSetExtra(ctx, chat, target, core.WamExtra{Event: wamEventOf(ev)}); err != nil {
		return
	}
	_ = c.store.WamMarkEdited(ctx, chat, target, ev.GetName(), evt.Info.Timestamp)
	if m, err := c.store.WamGetMessage(ctx, chat, target); err == nil {
		c.WamNameMessages(ctx, []*core.WamMessage{m})
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageEdited, Data: m})
	}
}

func (c *WamClient) wamPublishEvent(ctx context.Context, chat, id string) {
	m, err := c.store.WamGetMessage(ctx, chat, id)
	if err != nil || m.Event == nil {
		return
	}
	c.wamNameEvents(ctx, []*core.WamMessage{m})
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtEvent, Data: map[string]any{"chat_jid": chat, "id": id, "event": m.Event}})
}

// wamNameEvents fills in who is going, maybe, or not going.
func (c *WamClient) wamNameEvents(ctx context.Context, msgs []*core.WamMessage) {
	own := c.wamOwnJID().String()
	for _, m := range msgs {
		if m.Kind != "event" || m.Event == nil {
			continue
		}
		ev := m.Event
		ev.Going, ev.Maybe, ev.NotGoing, ev.Mine = []core.WamPollVoter{}, []core.WamPollVoter{}, []core.WamPollVoter{}, ""
		votes, _ := c.store.WamPollVotes(ctx, m.ChatJID, m.ID)
		for _, v := range votes {
			if len(v.Options) == 0 {
				continue
			}
			name := "You"
			if v.VoterJID != own {
				name = c.wamReactorName(ctx, v.VoterJID)
			} else {
				ev.Mine = v.Options[0]
			}
			who := core.WamPollVoter{JID: v.VoterJID, Name: name, At: v.At}
			switch v.Options[0] {
			case "going":
				ev.Going = append(ev.Going, who)
			case "maybe":
				ev.Maybe = append(ev.Maybe, who)
			case "not_going":
				ev.NotGoing = append(ev.NotGoing, who)
			}
		}
	}
}

// WamEventInput is a new event from the app.
type WamEventInput struct {
	Name        string
	Description string
	Location    string
	JoinLink    string
	Start       time.Time
	End         *time.Time
}

// WamSendEvent creates a WhatsApp event in a chat.
func (c *WamClient) WamSendEvent(ctx context.Context, actor core.WamActor, chat string, in WamEventInput) (*core.WamMessage, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return nil, errors.New("the event name must be 1 to 100 characters")
	}
	if len(in.Description) > 2048 {
		return nil, errors.New("the description is too long")
	}
	if in.Start.IsZero() {
		return nil, errors.New("pick a start date and time")
	}
	if in.End != nil && !in.End.After(in.Start) {
		return nil, errors.New("the end must be after the start")
	}
	jid, err := wamParseChat(chat)
	if err != nil {
		return nil, err
	}
	if err := c.wamReady(); err != nil {
		return nil, err
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	ev := &waE2E.EventMessage{
		Name:               proto.String(in.Name),
		StartTime:          proto.Int64(in.Start.Unix()),
		ExtraGuestsAllowed: proto.Bool(false),
		IsCanceled:         proto.Bool(false),
	}
	if d := strings.TrimSpace(in.Description); d != "" {
		ev.Description = proto.String(d)
	}
	if l := strings.TrimSpace(in.Location); l != "" {
		ev.Location = &waE2E.LocationMessage{Name: proto.String(l)}
	}
	if l := strings.TrimSpace(in.JoinLink); l != "" {
		ev.JoinLink = proto.String(l)
	}
	if in.End != nil {
		ev.EndTime = proto.Int64(in.End.Unix())
	}
	msg := &waE2E.Message{EventMessage: ev, MessageContextInfo: &waE2E.MessageContextInfo{MessageSecret: secret}}
	cli := c.wamClient()
	resp, err := cli.SendMessage(ctx, jid, msg)
	if err != nil {
		c.wamAuditFailure(ctx, actor, "send", chat, "", err)
		return nil, err
	}
	m := &core.WamMessage{
		ChatJID: chat, ID: resp.ID, SenderJID: c.wamOwnJID().String(), SenderName: "You",
		FromMe: true, IsGroup: jid.Server == types.GroupServer, Timestamp: resp.Timestamp,
		Kind: "event", Text: in.Name, Status: "sent", Read: true, SentBy: actor.WamString(),
		WamExtra: core.WamExtra{Event: wamEventOf(ev)},
	}
	if _, err := c.store.WamUpsertMessage(ctx, m); err != nil {
		c.log.Error("store sent event", "err", err)
	}
	c.wamRecord(ctx, actor, "send", chat, resp.ID, in.Name, map[string]any{"kind": "event", "start": in.Start})
	c.wamNameEvents(ctx, []*core.WamMessage{m})
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageNew, Data: m})
	c.wamPublishChat(ctx, chat)
	return m, nil
}

// WamRespondEvent RSVPs to an event as the shared number ("" withdraws).
func (c *WamClient) WamRespondEvent(ctx context.Context, actor core.WamActor, chat, id, response string) error {
	var rt waE2E.EventResponseMessage_EventResponseType
	switch response {
	case "going":
		rt = waE2E.EventResponseMessage_GOING
	case "maybe":
		rt = waE2E.EventResponseMessage_MAYBE
	case "not_going":
		rt = waE2E.EventResponseMessage_NOT_GOING
	default:
		return errors.New("response must be going, maybe or not_going")
	}
	if _, err := c.store.WamGetMessage(ctx, chat, id); err != nil {
		return err
	}
	if err := c.wamReady(); err != nil {
		return err
	}
	ch, snd, err := c.store.WamMsgSecretAddr(ctx, id)
	if err != nil {
		return errors.New("can't respond to this event: its key isn't known to this server (it was created before linking)")
	}
	waChat, err := types.ParseJID(ch)
	if err != nil {
		return err
	}
	origSender, err := types.ParseJID(snd)
	if err != nil {
		return err
	}
	cli := c.wamClient()
	own, ownLID := c.wamOwnJID(), cli.Store.GetLID()
	modSender := ownLID
	if origSender.Server == types.DefaultUserServer || ownLID.IsEmpty() {
		modSender = own
	}
	secret, _, err := cli.Store.MsgSecrets.GetMessageSecret(ctx, waChat, origSender, id)
	if err != nil || secret == nil {
		return errors.New("can't respond to this event: its key isn't known to this server")
	}
	plain, _ := proto.Marshal(&waE2E.EventResponseMessage{Response: rt.Enum(), TimestampMS: proto.Int64(time.Now().UnixMilli())})
	k, ad := wamMsgSecretKey(wamSecretEventResponse, modSender, id, origSender, secret)
	iv := make([]byte, 12)
	_, _ = rand.Read(iv)
	ct, err := gcmutil.Encrypt(k, iv, plain, ad)
	if err != nil {
		return err
	}
	fromMe := origSender.User == own.User || (!ownLID.IsEmpty() && origSender.User == ownLID.User)
	mkey := &waCommon.MessageKey{RemoteJID: proto.String(waChat.String()), FromMe: proto.Bool(fromMe), ID: proto.String(id)}
	if waChat.Server == types.GroupServer {
		mkey.Participant = proto.String(origSender.ToNonAD().String())
	}
	msg := &waE2E.Message{EncEventResponseMessage: &waE2E.EncEventResponseMessage{EventCreationMessageKey: mkey, EncPayload: ct, EncIV: iv}}
	extra := whatsmeow.SendRequestExtra{AdditionalNodes: &[]waBinary.Node{{Tag: "meta", Attrs: waBinary.Attrs{"event_type": "response"}}}}
	if _, err := cli.SendMessage(ctx, waChat, msg, extra); err != nil {
		c.wamAuditFailure(ctx, actor, "rsvp", chat, id, err)
		return err
	}
	c.wamRecord(ctx, actor, "rsvp", chat, id, response, map[string]any{"response": response})
	if err := c.store.WamSetPollVote(ctx, chat, id, own.String(), []string{response}, time.Now()); err != nil {
		c.log.Error("store own event response", "err", err)
	}
	c.wamPublishEvent(ctx, chat, id)
	return nil
}

// WamSendContact shares a contact card.
func (c *WamClient) WamSendContact(ctx context.Context, actor core.WamActor, chat, name, phone string) (*core.WamMessage, error) {
	name = strings.TrimSpace(name)
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)
	if name == "" || len(digits) < 6 {
		return nil, errors.New("a contact needs a name and a phone number")
	}
	jid, err := wamParseChat(chat)
	if err != nil {
		return nil, err
	}
	if err := c.wamReady(); err != nil {
		return nil, err
	}
	vcard := wamBuildVCard(name, digits)
	msg := &waE2E.Message{ContactMessage: &waE2E.ContactMessage{DisplayName: proto.String(name), Vcard: proto.String(vcard)}}
	resp, err := c.wamClient().SendMessage(ctx, jid, msg)
	if err != nil {
		c.wamAuditFailure(ctx, actor, "send", chat, "", err)
		return nil, err
	}
	m := &core.WamMessage{
		ChatJID: chat, ID: resp.ID, SenderJID: c.wamOwnJID().String(), SenderName: "You",
		FromMe: true, IsGroup: jid.Server == types.GroupServer, Timestamp: resp.Timestamp,
		Kind: "contact", Text: name, Status: "sent", Read: true, SentBy: actor.WamString(),
		WamExtra: wamExtraOf(msg),
	}
	if _, err := c.store.WamUpsertMessage(ctx, m); err != nil {
		c.log.Error("store sent contact", "err", err)
	}
	c.wamRecord(ctx, actor, "send", chat, resp.ID, vcard, map[string]any{"kind": "contact"})
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageNew, Data: m})
	c.wamPublishChat(ctx, chat)
	return m, nil
}

// wamHistoryEventResponses stores the RSVPs a history-sync event carries.
func (c *WamClient) wamHistoryEventResponses(ctx context.Context, chat types.JID, normChat string, hm *waWeb.WebMessageInfo) {
	target := hm.GetKey().GetID()
	for _, r := range hm.GetEventResponses() {
		k := r.GetEventResponseMessageKey()
		var voter types.JID
		switch {
		case k.GetFromMe():
			voter = c.wamOwnJID()
		case k.GetParticipant() != "":
			p, err := types.ParseJID(k.GetParticipant())
			if err != nil {
				continue
			}
			voter = c.wamNormalizeUser(ctx, p, types.EmptyJID)
		default:
			voter = c.wamNormalizeUser(ctx, chat, types.EmptyJID)
		}
		var choice []string
		if n, ok := wamResponseNames[r.GetEventResponseMessage().GetResponse()]; ok {
			choice = []string{n}
		}
		_ = c.store.WamSetPollVote(ctx, normChat, target, voter.String(), choice, time.UnixMilli(r.GetTimestampMS()))
	}
}
