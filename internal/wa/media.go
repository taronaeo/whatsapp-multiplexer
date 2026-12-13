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

const wamMediaMaxSize = 16 << 20 // largest file we download
const wamMediaCacheMax = 5 << 20 // largest file we keep in the database

var (
	// WamErrNoMedia means the message has no media we can show.
	WamErrNoMedia = errors.New("no media")
	// WamErrMediaGone means WhatsApp no longer has the file (it expires after a while).
	WamErrMediaGone = errors.New("media no longer available on WhatsApp")
)

// WamMedia returns a sticker or photo from a message, downloaded and decrypted
// server-side (so browsers never contact WhatsApp's CDN) and cached in the
// database.
func (c *WamClient) WamMedia(ctx context.Context, chat, id string) (data []byte, mime string, err error) {
	if mime, data, err := c.store.WamGetCachedMedia(ctx, chat, id); err == nil {
		return data, mime, nil
	}
	kind, raw, err := c.store.WamGetMediaInfo(ctx, chat, id)
	if errors.Is(err, wamstore.WamErrNotFound) {
		return nil, "", WamErrNoMedia
	} else if err != nil {
		return nil, "", err
	}
	var msg interface {
		proto.Message
		whatsmeow.DownloadableMessage
		GetMimetype() string
		GetFileLength() uint64
	}
	switch kind {
	case "sticker":
		msg = &waE2E.StickerMessage{}
	case "image":
		msg = &waE2E.ImageMessage{}
	default:
		return nil, "", WamErrNoMedia
	}
	if err := proto.Unmarshal(raw, msg); err != nil {
		return nil, "", err
	}
	if msg.GetFileLength() > wamMediaMaxSize {
		return nil, "", WamErrNoMedia
	}
	if s, ok := msg.(*waE2E.StickerMessage); ok && s.GetIsLottie() {
		return nil, "", WamErrNoMedia // animated vector stickers need a Lottie player
	}
	if c.WamStatus().State != WamStateConnected {
		return nil, "", WamErrNotConnected
	}
	data, err = c.wamClient().Download(ctx, msg)
	var httpErr whatsmeow.DownloadHTTPError
	switch {
	case errors.As(err, &httpErr) && (httpErr.StatusCode == http.StatusNotFound || httpErr.StatusCode == http.StatusGone || httpErr.StatusCode == http.StatusForbidden),
		errors.Is(err, whatsmeow.ErrNoURLPresent):
		return nil, "", WamErrMediaGone
	case err != nil:
		return nil, "", err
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
	return data, mime, nil
}
