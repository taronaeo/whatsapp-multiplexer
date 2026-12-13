package wa

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// WhatsApp deletes media from its servers after a while. Like WhatsApp Web, we
// then ask the phone to upload it again (a "media retry"), wait for the new
// download path, and download from there.

var wamRetryWaiters sync.Map // message ID → chan *events.MediaRetry

func (c *WamClient) wamHandleMediaRetry(evt *events.MediaRetry) {
	if ch, ok := wamRetryWaiters.Load(evt.MessageID); ok {
		select {
		case ch.(chan *events.MediaRetry) <- evt:
		default:
		}
	}
}

type wamDownloadable interface {
	proto.Message
	whatsmeow.DownloadableMessage
	GetMediaKey() []byte
}

func wamSetDirectPath(msg proto.Message, path string) {
	switch m := msg.(type) {
	case *waE2E.ImageMessage:
		m.DirectPath = &path
	case *waE2E.VideoMessage:
		m.DirectPath = &path
	case *waE2E.AudioMessage:
		m.DirectPath = &path
	case *waE2E.DocumentMessage:
		m.DirectPath = &path
	case *waE2E.StickerMessage:
		m.DirectPath = &path
	}
}

// wamRetryDownload asks the phone to re-upload a message's media, then downloads it.
func (c *WamClient) wamRetryDownload(ctx context.Context, chat, id string, msg wamDownloadable) ([]byte, error) {
	if len(msg.GetMediaKey()) == 0 {
		return nil, WamErrMediaGone
	}
	chatJID, err := types.ParseJID(chat)
	if err != nil {
		return nil, err
	}
	senderStr, fromMe, err := c.store.WamGetMessageOrigin(ctx, chat, id)
	if err != nil {
		return nil, err
	}
	info := &types.MessageInfo{ID: id, MessageSource: types.MessageSource{Chat: chatJID, IsFromMe: fromMe, IsGroup: chatJID.Server == types.GroupServer}}
	if s, err := types.ParseJID(senderStr); err == nil {
		info.Sender = s
	}
	if fromMe {
		info.Sender = c.wamOwnJID()
	}

	ch := make(chan *events.MediaRetry, 1)
	if _, busy := wamRetryWaiters.LoadOrStore(id, ch); busy {
		return nil, WamErrMediaGone // a retry for this message is already running
	}
	defer wamRetryWaiters.Delete(id)

	cli := c.wamClient()
	if err := cli.SendMediaRetryReceipt(ctx, info, msg.GetMediaKey()); err != nil {
		return nil, fmt.Errorf("ask phone to re-upload: %w", err)
	}
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var evt *events.MediaRetry
	select {
	case evt = <-ch:
	case <-wait.Done():
		return nil, WamErrMediaGone // the phone didn't answer (offline, or it no longer has the file)
	}
	if evt.Error != nil {
		return nil, WamErrMediaGone
	}
	n, err := whatsmeow.DecryptMediaRetryNotification(evt, msg.GetMediaKey())
	if err != nil || n.GetDirectPath() == "" {
		return nil, WamErrMediaGone
	}
	wamSetDirectPath(msg, n.GetDirectPath())
	if raw, err := proto.Marshal(msg); err == nil {
		_ = c.store.WamSetMessageMedia(ctx, chat, id, raw)
	}
	data, err := cli.Download(ctx, msg)
	if err != nil {
		var httpErr whatsmeow.DownloadHTTPError
		if errors.As(err, &httpErr) {
			return nil, WamErrMediaGone
		}
		return nil, err
	}
	return data, nil
}
