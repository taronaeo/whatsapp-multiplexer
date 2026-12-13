package wa

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WhatsApp writes a mention as "@" followed by the person's number or private
// ID (some clients use the full-width "＠").
var wamMentionRe = regexp.MustCompile(`[@＠](\d{5,20})`)

// wamTokenToPN maps a mention token (phone digits or private-ID digits) to a
// phone-number JID.
func (c *WamClient) wamTokenToPN(ctx context.Context, token string) string {
	c.wamNamesLoad(ctx)
	c.names.mu.Lock()
	pn, ok := c.names.lids[token]
	c.names.mu.Unlock()
	if ok {
		return pn + "@" + types.DefaultUserServer
	}
	if lid, err := c.wamClient().Store.LIDs.GetPNForLID(ctx, types.NewJID(token, types.HiddenUserServer)); err == nil && !lid.IsEmpty() {
		return lid.User + "@" + types.DefaultUserServer
	}
	return token + "@" + types.DefaultUserServer
}

// wamMentionName is how a mentioned person is shown: their saved or own name, without the "~".
// Organisation contacts (the Contacts page) come first.
func (c *WamClient) wamMentionName(ctx context.Context, pnJID string) string {
	var org string
	if c.store.DB.QueryRowContext(ctx, `SELECT name FROM wam_contacts WHERE jid = ?`, pnJID).Scan(&org) == nil && org != "" {
		return org
	}
	return strings.TrimPrefix(c.WamContactName(ctx, pnJID), "~ ")
}

// wamMentionsIn resolves the @mentions found in the given texts.
func (c *WamClient) wamMentionsIn(ctx context.Context, texts ...string) []core.WamMention {
	var out []core.WamMention
	seen := map[string]bool{}
	for _, t := range texts {
		for _, m := range wamMentionRe.FindAllStringSubmatch(t, -1) {
			token := m[1]
			if seen[token] {
				continue
			}
			seen[token] = true
			pn := c.wamTokenToPN(ctx, token)
			out = append(out, core.WamMention{Token: token, JID: pn, Name: c.wamMentionName(ctx, pn)})
		}
	}
	return out
}

// wamReplaceMentions rewrites "@<token>" as "@Name" (or "@+phone") for one-line previews.
func (c *WamClient) wamReplaceMentions(ctx context.Context, text string) string {
	if !strings.ContainsAny(text, "@＠") {
		return text
	}
	return wamMentionRe.ReplaceAllStringFunc(text, func(s string) string {
		token := wamMentionRe.FindStringSubmatch(s)[1]
		pn := c.wamTokenToPN(ctx, token)
		if name := c.wamMentionName(ctx, pn); name != "" {
			return "@" + name
		}
		return "@+" + strings.TrimSuffix(pn, "@"+types.DefaultUserServer)
	})
}

// WamGroupParticipants lists a group's members (except us) for the @mention picker.
func (c *WamClient) WamGroupParticipants(ctx context.Context, chat string) ([]core.WamParticipant, error) {
	jid, err := wamParseChat(chat)
	if err != nil || jid.Server != types.GroupServer {
		return nil, fmt.Errorf("not a group")
	}
	if err := c.wamReady(); err != nil {
		return nil, err
	}
	gi, err := c.wamClient().GetGroupInfo(ctx, jid)
	if err != nil {
		return nil, err
	}
	c.wamCacheAdmin(gi)
	own := c.wamOwnJID().User
	ownLID := c.wamClient().Store.GetLID().User
	out := make([]core.WamParticipant, 0, len(gi.Participants))
	for _, p := range gi.Participants {
		pn := p.PhoneNumber
		if pn.IsEmpty() && p.JID.Server == types.DefaultUserServer {
			pn = p.JID
		}
		if pn.User == own || (ownLID != "" && (p.JID.User == ownLID || p.LID.User == ownLID)) {
			continue
		}
		part := core.WamParticipant{Token: p.JID.User, JID: p.JID.ToNonAD().String(), IsAdmin: p.IsAdmin || p.IsSuperAdmin}
		if pn.IsEmpty() {
			pnJID := c.wamTokenToPN(ctx, p.JID.User)
			if p.JID.Server == types.HiddenUserServer && pnJID != p.JID.User+"@"+types.DefaultUserServer {
				pn = types.NewJID(strings.TrimSuffix(pnJID, "@"+types.DefaultUserServer), types.DefaultUserServer)
			}
		}
		if !pn.IsEmpty() {
			part.JID = pn.ToNonAD().String()
			part.Phone = pn.User
			part.Name = c.wamMentionName(ctx, part.JID)
		}
		if part.Name == "" {
			part.Name = p.DisplayName
		}
		out = append(out, part)
	}
	return out, nil
}

// wamMentionContext finds "@<number>" tokens in text that refer to members of
// a group, rewrites each to the ID the group uses for that member, and returns
// the JIDs WhatsApp needs to notify them. Unknown tokens are left as plain text.
func (c *WamClient) wamMentionContext(ctx context.Context, group types.JID, text string) (string, []string) {
	if group.Server != types.GroupServer || !wamMentionRe.MatchString(text) {
		return text, nil
	}
	gi, err := c.wamClient().GetGroupInfo(ctx, group)
	if err != nil {
		c.log.Warn("group info for mentions", "err", err)
		return text, nil
	}
	byToken := map[string]types.JID{}
	for _, p := range gi.Participants {
		for _, j := range []types.JID{p.JID, p.PhoneNumber, p.LID} {
			if j.User != "" {
				byToken[j.User] = p.JID.ToNonAD()
			}
		}
	}
	var mentioned []string
	seen := map[string]bool{}
	text = wamMentionRe.ReplaceAllStringFunc(text, func(s string) string {
		j, ok := byToken[wamMentionRe.FindStringSubmatch(s)[1]]
		if !ok {
			return s
		}
		if !seen[j.String()] {
			seen[j.String()] = true
			mentioned = append(mentioned, j.String())
		}
		return "@" + j.User
	})
	return text, mentioned
}

// wamWithMentions sets MentionedJID on a text message, upgrading it to an extended text message.
func wamWithMentions(msg *waE2E.Message, mentioned []string) *waE2E.Message {
	if len(mentioned) == 0 {
		return msg
	}
	if msg.ExtendedTextMessage == nil {
		msg = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String(msg.GetConversation())}}
	}
	x := msg.ExtendedTextMessage
	if x.ContextInfo == nil {
		x.ContextInfo = &waE2E.ContextInfo{}
	}
	x.ContextInfo.MentionedJID = mentioned
	return msg
}
