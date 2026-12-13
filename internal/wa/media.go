package wa

import (
	"context"
	"errors"
	"net/http"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	wamstore "github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

const wamMediaMaxSize = 16 << 20 // largest file we download or send
const wamMediaCacheMax = 5 << 20 // largest file we keep in the database

var (
	// WamErrNoMedia means the message has no media we can show.
	WamErrNoMedia = errors.New("no media")
	// WamErrMediaGone means WhatsApp no longer has the file (it expires after a while).
	WamErrMediaGone = errors.New("media no longer available on WhatsApp")
	// WamErrMediaTooBig means the file is larger than the server downloads or sends.
	WamErrMediaTooBig = errors.New("file is larger than 16 MB")
)

// WamMedia returns a message's file (sticker, photo, video, voice note or
// document), downloaded and decrypted server-side (so browsers never contact
// WhatsApp's CDN), with its type and, for documents, its file name. Small
// files are cached in the database.
func (c *WamClient) WamMedia(ctx context.Context, chat, id string) (data []byte, mime, name string, err error) {
	kind, raw, err := c.store.WamGetMediaInfo(ctx, chat, id)
	if errors.Is(err, wamstore.WamErrNotFound) {
		return nil, "", "", WamErrNoMedia
	} else if err != nil {
		return nil, "", "", err
	}
	var msg interface {
		proto.Message
		whatsmeow.DownloadableMessage
		GetMimetype() string
		GetFileLength() uint64
		GetMediaKey() []byte
	}
	switch kind {
	case "sticker":
		msg = &waE2E.StickerMessage{}
	case "image":
		msg = &waE2E.ImageMessage{}
	case "video":
		msg = &waE2E.VideoMessage{}
	case "audio":
		msg = &waE2E.AudioMessage{}
	case "document":
		msg = &waE2E.DocumentMessage{}
	default:
		return nil, "", "", WamErrNoMedia
	}
	if err := proto.Unmarshal(raw, msg); err != nil {
		return nil, "", "", err
	}
	if d, ok := msg.(*waE2E.DocumentMessage); ok {
		name = d.GetFileName()
	}
	if mime, data, err := c.store.WamGetCachedMedia(ctx, chat, id); err == nil {
		return data, mime, name, nil
	}
	if msg.GetFileLength() > wamMediaMaxSize {
		return nil, "", "", WamErrMediaTooBig
	}
	if s, ok := msg.(*waE2E.StickerMessage); ok && s.GetIsLottie() {
		return nil, "", "", WamErrNoMedia // animated vector stickers need a Lottie player
	}
	if c.WamStatus().State != WamStateConnected {
		return nil, "", "", WamErrNotConnected
	}
	data, err = c.wamClient().Download(ctx, msg)
	var httpErr whatsmeow.DownloadHTTPError
	switch {
	case errors.As(err, &httpErr) && (httpErr.StatusCode == http.StatusNotFound || httpErr.StatusCode == http.StatusGone || httpErr.StatusCode == http.StatusForbidden),
		errors.Is(err, whatsmeow.ErrNoURLPresent), errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404), errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410):
		// Expired on WhatsApp's servers: ask the phone to upload it again.
		data, err = c.wamRetryDownload(ctx, chat, id, msg)
		if err != nil {
			return nil, "", "", err
		}
	case err != nil:
		return nil, "", "", err
	}
	mime = msg.GetMimetype()
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	if len(data) <= wamMediaCacheMax {
		if err := c.store.WamPutCachedMedia(ctx, chat, id, mime, data); err != nil {
			c.log.Warn("cache media", "err", err)
		}
	}
	return data, mime, name, nil
}
