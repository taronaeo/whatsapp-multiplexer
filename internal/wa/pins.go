package wa

import (
	"context"
	"time"

	"go.mau.fi/whatsmeow/types"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// wamChatPinned reports whether the phone has this chat pinned. WhatsApp may
// file the setting under the person's hidden (LID) address.
func (c *WamClient) wamChatPinned(ctx context.Context, chat string) (bool, error) {
	cli := c.wamClient()
	jid, err := types.ParseJID(chat)
	if err != nil || cli.Store.ChatSettings == nil {
		return false, err
	}
	ids := []types.JID{jid}
	if jid.Server == types.DefaultUserServer && cli.Store.LIDs != nil {
		if lid, err := cli.Store.LIDs.GetLIDForPN(ctx, jid); err == nil && !lid.IsEmpty() {
			ids = append(ids, lid)
		}
	}
	for _, id := range ids {
		set, err := cli.Store.ChatSettings.GetChatSettings(ctx, id)
		if err != nil {
			return false, err
		}
		if set.Pinned {
			return true, nil
		}
	}
	return false, nil
}

// wamSyncPins copies the pins WhatsApp has synced to us onto the chat list.
func (c *WamClient) wamSyncPins() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	jids, err := c.store.WamChatJIDs(ctx)
	if err != nil {
		c.log.Warn("sync pinned chats", "err", err)
		return
	}
	changed := false
	for _, jid := range jids {
		pinned, err := c.wamChatPinned(ctx, jid)
		if err != nil {
			c.log.Warn("read chat settings", "chat", jid, "err", err)
			continue
		}
		did, err := c.store.WamSetPinned(ctx, jid, pinned)
		if err != nil {
			c.log.Warn("save pinned chat", "chat", jid, "err", err)
		}
		changed = changed || did
	}
	if changed {
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtChatsResync})
	}
}
