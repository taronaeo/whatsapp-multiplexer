package wa

import (
	"context"
	"strings"

	"go.mau.fi/whatsmeow/types"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamChatInfo returns a chat's details from WhatsApp: a person's number, About
// and business name, or a group's description, creation date and members.
func (c *WamClient) WamChatInfo(ctx context.Context, chat string) (*core.WamChatInfo, error) {
	jid, err := wamParseChat(chat)
	if err != nil {
		return nil, err
	}
	info := &core.WamChatInfo{JID: chat, IsGroup: jid.Server == types.GroupServer}
	if !info.IsGroup && jid.Server == types.DefaultUserServer {
		info.Phone = jid.User
	}
	if c.wamReady() != nil {
		return info, nil
	}
	info.Live = true
	cli := c.wamClient()
	if info.IsGroup {
		gi, err := cli.GetGroupInfo(ctx, jid)
		if err != nil {
			return info, nil
		}
		info.Description = strings.TrimSpace(gi.Topic)
		if !gi.GroupCreated.IsZero() {
			t := gi.GroupCreated
			info.CreatedAt = &t
		}
		info.Size = len(gi.Participants)
		info.WeAreAdmin, _ = c.WamIsGroupAdmin(ctx, chat)
		info.Participants, _ = c.WamGroupParticipants(ctx, chat)
		return info, nil
	}
	if users, err := cli.GetUserInfo(ctx, []types.JID{jid}); err == nil {
		for _, u := range users {
			info.About = strings.TrimSpace(u.Status)
			if u.VerifiedName != nil && u.VerifiedName.Details != nil {
				info.Business = u.VerifiedName.Details.GetVerifiedName()
			}
		}
	}
	return info, nil
}
