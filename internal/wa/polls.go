package wa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	wamstore "github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

// wamPollOf returns a poll creation message in any of its versions.
func wamPollOf(m *waE2E.Message) *waE2E.PollCreationMessage {
	for _, p := range []*waE2E.PollCreationMessage{m.GetPollCreationMessage(), m.GetPollCreationMessageV2(), m.GetPollCreationMessageV3(), m.GetPollCreationMessageV5()} {
		if p != nil {
			return p
		}
	}
	return nil
}

// wamSavePollDef stores a poll's options when a poll message is stored.
func (c *WamClient) wamSavePollDef(ctx context.Context, chat string, info types.MessageInfo, p *waE2E.PollCreationMessage) {
	opts := make([]string, 0, len(p.GetOptions()))
	for _, o := range p.GetOptions() {
		opts = append(opts, o.GetOptionName())
	}
	// Keep the addressing exactly as WhatsApp used it (phone number or private ID):
	// it's what the poll's encryption key is stored under, which voting needs.
	sender := info.Sender
	err := c.store.WamPutPoll(ctx, chat, info.ID, wamstore.WamPollDef{
		Options: opts, Selectable: int(p.GetSelectableOptionsCount()), WAChat: info.Chat.String(), WASender: sender.ToNonAD().String(),
	})
	if err != nil {
		c.log.Error("store poll", "err", err)
	}
}

// wamVoteNames maps the SHA-256 option hashes in a vote back to option names.
func wamVoteNames(options []string, hashes [][]byte) []string {
	out := []string{}
	for _, o := range options {
		sum := sha256.Sum256([]byte(o))
		for _, h := range hashes {
			if bytes.Equal(h, sum[:]) {
				out = append(out, o)
				break
			}
		}
	}
	return out
}

// wamHandlePollVote decrypts and stores a live vote.
func (c *WamClient) wamHandlePollVote(ctx context.Context, chat string, evt *events.Message, live bool) {
	target := evt.Message.GetPollUpdateMessage().GetPollCreationMessageKey().GetID()
	def, err := c.store.WamGetPoll(ctx, chat, target)
	if err != nil {
		return // a poll from before we were linked
	}
	vote, err := c.wamClient().DecryptPollVote(ctx, evt)
	if err != nil {
		c.log.Warn("decrypt poll vote", "err", err)
		return
	}
	voter := c.wamOwnJID()
	if !evt.Info.IsFromMe {
		voter = c.wamNormalizeUser(ctx, evt.Info.Sender, evt.Info.SenderAlt)
	}
	c.wamSaveVote(ctx, chat, target, voter.String(), wamVoteNames(def.Options, vote.GetSelectedOptions()), evt.Info.Timestamp, live)
}

// wamHistoryPollVotes stores the votes a history-sync poll carries.
func (c *WamClient) wamHistoryPollVotes(ctx context.Context, chat types.JID, normChat string, hm *waWeb.WebMessageInfo) {
	target := hm.GetKey().GetID()
	def, err := c.store.WamGetPoll(ctx, normChat, target)
	if err != nil {
		return
	}
	for _, u := range hm.GetPollUpdates() {
		k := u.GetPollUpdateMessageKey()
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
		c.wamSaveVote(ctx, normChat, target, voter.String(), wamVoteNames(def.Options, u.GetVote().GetSelectedOptions()),
			time.UnixMilli(u.GetSenderTimestampMS()), false)
	}
}

func (c *WamClient) wamSaveVote(ctx context.Context, chat, target, voter string, options []string, at time.Time, publish bool) {
	if err := c.store.WamSetPollVote(ctx, chat, target, voter, options, at); err != nil {
		c.log.Error("store poll vote", "err", err)
		return
	}
	if publish {
		c.wamPublishPoll(ctx, chat, target)
	}
}

func (c *WamClient) wamPublishPoll(ctx context.Context, chat, id string) {
	m := &core.WamMessage{ChatJID: chat, ID: id, Kind: "poll"}
	c.wamNamePolls(ctx, []*core.WamMessage{m})
	if m.Poll != nil {
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtPoll, Data: map[string]any{"chat_jid": chat, "id": id, "poll": m.Poll}})
	}
}

// wamNamePolls fills Poll on poll messages with options, counts and voter names.
func (c *WamClient) wamNamePolls(ctx context.Context, msgs []*core.WamMessage) {
	own := c.wamOwnJID().String()
	for _, m := range msgs {
		if m.Kind != "poll" {
			continue
		}
		def, err := c.store.WamGetPoll(ctx, m.ChatJID, m.ID)
		if err != nil {
			continue
		}
		votes, _ := c.store.WamPollVotes(ctx, m.ChatJID, m.ID)
		p := &core.WamPoll{Selectable: def.Selectable, Options: make([]core.WamPollOption, len(def.Options))}
		idx := map[string]int{}
		for i, o := range def.Options {
			p.Options[i] = core.WamPollOption{Name: o, Voters: []core.WamPollVoter{}}
			idx[o] = i
		}
		for _, v := range votes {
			if len(v.Options) == 0 {
				continue
			}
			p.Voters++
			name := "You"
			if v.VoterJID != own {
				name = c.wamReactorName(ctx, v.VoterJID)
			}
			for _, o := range v.Options {
				if i, ok := idx[o]; ok {
					p.Options[i].Count++
					p.Options[i].Voters = append(p.Options[i].Voters, core.WamPollVoter{JID: v.VoterJID, Name: name, At: v.At})
					if v.VoterJID == own {
						p.Options[i].Mine = true
					}
				}
			}
		}
		m.Poll = p
	}
}

// WamSendPoll creates a poll. multiple lets people pick any number of options.
func (c *WamClient) WamSendPoll(ctx context.Context, actor core.WamActor, chat, question string, options []string, multiple bool) (*core.WamMessage, error) {
	question = strings.TrimSpace(question)
	if question == "" || len(question) > 255 {
		return nil, errors.New("the question must be 1 to 255 characters")
	}
	seen := map[string]bool{}
	var opts []string
	for _, o := range options {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		if len(o) > 100 {
			return nil, errors.New("each option can be at most 100 characters")
		}
		if seen[strings.ToLower(o)] {
			return nil, fmt.Errorf("option %q is listed twice", o)
		}
		seen[strings.ToLower(o)] = true
		opts = append(opts, o)
	}
	if len(opts) < 2 || len(opts) > 12 {
		return nil, errors.New("a poll needs 2 to 12 options")
	}
	jid, err := wamParseChat(chat)
	if err != nil {
		return nil, err
	}
	if err := c.wamReady(); err != nil {
		return nil, err
	}
	selectable := 1
	if multiple {
		selectable = 0
	}
	cli := c.wamClient()
	resp, err := cli.SendMessage(ctx, jid, cli.BuildPollCreation(question, opts, selectable))
	if err != nil {
		c.wamAuditFailure(ctx, actor, "send", chat, "", err)
		return nil, err
	}
	own := c.wamOwnJID()
	_ = c.store.WamPutPoll(ctx, chat, resp.ID, wamstore.WamPollDef{Options: opts, Selectable: selectable, WAChat: jid.String(), WASender: own.String()})
	m := &core.WamMessage{
		ChatJID: chat, ID: resp.ID, SenderJID: own.String(), SenderName: "You",
		FromMe: true, IsGroup: jid.Server == types.GroupServer, Timestamp: resp.Timestamp,
		Kind: "poll", Text: question, Status: "sent", Read: true, SentBy: actor.WamString(),
	}
	if _, err := c.store.WamUpsertMessage(ctx, m); err != nil {
		c.log.Error("store sent poll", "err", err)
	}
	c.wamRecord(ctx, actor, "send", chat, resp.ID, question, map[string]any{"kind": "poll", "options": opts, "multiple": multiple})
	c.wamNamePolls(ctx, []*core.WamMessage{m})
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageNew, Data: m})
	c.wamPublishChat(ctx, chat)
	return m, nil
}

// WamVotePoll votes on a poll as the shared number (an empty list withdraws the vote).
func (c *WamClient) WamVotePoll(ctx context.Context, actor core.WamActor, chat, id string, options []string) error {
	def, err := c.store.WamGetPoll(ctx, chat, id)
	if err != nil {
		return err
	}
	valid := map[string]bool{}
	for _, o := range def.Options {
		valid[o] = true
	}
	for _, o := range options {
		if !valid[o] {
			return fmt.Errorf("%q is not an option in this poll", o)
		}
	}
	if def.Selectable == 1 && len(options) > 1 {
		return errors.New("this poll allows only one choice")
	}
	if err := c.wamReady(); err != nil {
		return err
	}
	waChat, err := types.ParseJID(def.WAChat)
	if err != nil {
		return err
	}
	sender, err := types.ParseJID(def.WASender)
	if err != nil {
		return err
	}
	own := c.wamOwnJID()
	cli := c.wamClient()
	// The vote's encryption key is derived from the poll's secret, looked up by the
	// exact chat and sender addressing WhatsApp used (phone number or private ID).
	// Prefer what whatsmeow stored with the secret; otherwise convert to private IDs
	// where the chat uses them.
	if ch, snd, err := c.store.WamMsgSecretAddr(ctx, id); err == nil {
		if j, err := types.ParseJID(ch); err == nil {
			waChat = j
		}
		if j, err := types.ParseJID(snd); err == nil {
			sender = j
		}
	} else if sender.Server == types.DefaultUserServer && c.wamChatUsesLID(ctx, waChat) {
		if sender.User == own.User {
			if lid := cli.Store.GetLID(); !lid.IsEmpty() {
				sender = lid.ToNonAD()
			}
		} else if lid, err := cli.Store.LIDs.GetLIDForPN(ctx, sender); err == nil && !lid.IsEmpty() {
			sender = lid
		}
	}
	ownLID := cli.Store.GetLID()
	fromMe := sender.User == own.User || (!ownLID.IsEmpty() && sender.User == ownLID.User)
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{Chat: waChat, Sender: sender, IsFromMe: fromMe, IsGroup: waChat.Server == types.GroupServer},
		ID:            id,
	}
	msg, err := cli.BuildPollVote(ctx, info, options)
	if err != nil {
		return fmt.Errorf("can't vote on this poll (its key isn't known to this server): %w", err)
	}
	if _, err := cli.SendMessage(ctx, waChat, msg); err != nil {
		c.wamAuditFailure(ctx, actor, "vote", chat, id, err)
		return err
	}
	c.wamRecord(ctx, actor, "vote", chat, id, strings.Join(options, "\n"), map[string]any{"options": options})
	c.wamSaveVote(ctx, chat, id, own.String(), options, time.Now(), true)
	return nil
}

// wamChatUsesLID reports whether a chat addresses people by private ID (LID).
func (c *WamClient) wamChatUsesLID(ctx context.Context, chat types.JID) bool {
	switch chat.Server {
	case types.HiddenUserServer:
		return true
	case types.GroupServer:
		g, err := c.wamClient().GetGroupInfo(ctx, chat)
		return err == nil && g.AddressingMode == types.AddressingModeLID
	}
	return false
}
