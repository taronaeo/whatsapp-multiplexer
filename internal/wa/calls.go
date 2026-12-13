package wa

import (
	"context"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamSetCallHandler registers the callback for incoming calls, used for hooks.
func (c *WamClient) WamSetCallHandler(fn func(*core.WamCall)) {
	c.mu.Lock()
	c.onCall = fn
	c.mu.Unlock()
}

func (c *WamClient) wamHandleCall(ctx context.Context, meta types.BasicCallMeta, video, group bool) {
	chat := meta.GroupJID
	if chat.IsEmpty() {
		creator := meta.CallCreator
		if creator.IsEmpty() {
			creator = meta.From
		}
		chat = c.wamNormalizeUser(ctx, creator, meta.CallCreatorAlt)
	}
	call := &core.WamCall{ID: meta.CallID, ChatJID: chat.ToNonAD().String(), From: meta.From.String(), Video: video, Group: group || !meta.GroupJID.IsEmpty(), At: meta.Timestamp}
	if call.At.IsZero() {
		call.At = time.Now()
	}
	c.mu.RLock()
	fn := c.onCall
	c.mu.RUnlock()
	if fn != nil {
		fn(call)
	}
}

// WamRejectCall declines an incoming call and leaves a missed-call note in the chat.
func (c *WamClient) WamRejectCall(ctx context.Context, actor core.WamActor, call *core.WamCall) error {
	from, err := types.ParseJID(call.From)
	if err != nil {
		return err
	}
	if err := c.wamClient().RejectCall(ctx, from, call.ID); err != nil {
		_ = c.auditor.WamWrite(ctx, actor, "call.reject_failed", call.ChatJID, map[string]any{"call_id": call.ID, "error": err.Error()})
		return err
	}
	_ = c.auditor.WamWrite(ctx, actor, "call.rejected", call.ChatJID, map[string]any{"call_id": call.ID, "video": call.Video, "group": call.Group})
	text := "Missed voice call · declined automatically"
	if call.Video {
		text = "Missed video call · declined automatically"
	}
	m := &core.WamMessage{
		ChatJID: call.ChatJID, ID: "call-" + call.ID, SenderJID: call.ChatJID, IsGroup: call.Group,
		Timestamp: call.At, Kind: "call", Text: text,
	}
	if ok, err := c.store.WamUpsertMessage(ctx, m); err != nil {
		c.log.Error("store missed call", "err", err)
	} else if ok {
		c.WamNameMessages(ctx, []*core.WamMessage{m})
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageNew, Data: m})
		c.wamPublishChat(ctx, call.ChatJID)
	}
	return nil
}

func wamCallIsVideo(evt *events.CallOffer) bool {
	if evt.Data == nil {
		return false
	}
	_, ok := evt.Data.GetOptionalChildByTag("video")
	return ok
}
