package wa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif" // decoders for thumbnails
	"image/jpeg"
	_ "image/png"
	"net/http"
	"path/filepath"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamMaxAttachment is the largest file staff can send (WhatsApp's own limit
// for photos and videos; kept the same for documents to bound server memory).
const WamMaxAttachment = wamMediaMaxSize

// wamQuoteContext builds the reply context for quotedID ("" = not a reply).
func (c *WamClient) wamQuoteContext(ctx context.Context, chat, quotedID string) (*waE2E.ContextInfo, string, error) {
	if quotedID == "" {
		return nil, "", nil
	}
	q, err := c.store.WamGetMessage(ctx, chat, quotedID)
	if err != nil {
		return nil, "", errors.New("the message you replied to was not found")
	}
	ci := &waE2E.ContextInfo{
		StanzaID:      proto.String(q.ID),
		QuotedMessage: &waE2E.Message{Conversation: proto.String(q.Text)},
	}
	if q.FromMe {
		ci.Participant = proto.String(c.wamOwnJID().String())
	} else {
		ci.Participant = proto.String(q.SenderJID)
	}
	return ci, q.Text, nil
}

// wamAttachmentKind decides how WhatsApp shows a file: photo, video, voice
// note or document. Anything unusual goes as a document, which always works.
func wamAttachmentKind(mime string, hasCaption bool) string {
	switch {
	case mime == "image/jpeg" || mime == "image/png":
		return "image"
	case mime == "video/mp4" || mime == "video/3gpp":
		return "video"
	case !hasCaption && (mime == "audio/ogg" || mime == "audio/mpeg" || mime == "audio/mp4" || mime == "audio/aac" || mime == "audio/amr"):
		return "audio" // voice notes and audio files can't carry a caption
	}
	return "document"
}

// wamSniffMime trusts the file's bytes over the browser's claim: a file is
// only sent as a photo, video or voice note if its content really is one.
func wamSniffMime(a core.WamAttachment) string {
	sniffed, _, _ := strings.Cut(http.DetectContentType(a.Data), ";")
	claimed, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(a.Mime)), ";")
	media := func(m string) bool {
		return strings.HasPrefix(m, "image/") || strings.HasPrefix(m, "video/") || strings.HasPrefix(m, "audio/")
	}
	switch {
	case media(sniffed):
		return sniffed
	case media(claimed) || claimed == "":
		return sniffed // claimed to be media but isn't
	}
	return claimed // e.g. .docx or .csv, which the sniffer can't tell apart
}

// wamThumbnail makes the small JPEG preview WhatsApp shows before a photo downloads.
func wamThumbnail(data []byte, side int) (thumb []byte, w, h uint32) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0
	}
	b := img.Bounds()
	w, h = uint32(b.Dx()), uint32(b.Dy())
	tw, th := b.Dx(), b.Dy()
	if tw > th {
		th, tw = max(1, th*side/tw), side
	} else {
		tw, th = max(1, tw*side/th), side
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < th; y++ {
		for x := 0; x < tw; x++ {
			dst.Set(x, y, img.At(b.Min.X+x*b.Dx()/tw, b.Min.Y+y*b.Dy()/th))
		}
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 60}) != nil {
		return nil, w, h
	}
	return buf.Bytes(), w, h
}

// WamSendMedia sends a file with an optional caption, optionally as a reply.
func (c *WamClient) WamSendMedia(ctx context.Context, actor core.WamActor, chat, caption, quotedID string, att core.WamAttachment) (*core.WamMessage, error) {
	caption = strings.TrimRight(caption, " \t\r\n")
	if len(att.Data) == 0 {
		return nil, errors.New("the file is empty")
	}
	if len(att.Data) > WamMaxAttachment {
		return nil, WamErrMediaTooBig
	}
	if len(caption) > WamMaxTextLen {
		return nil, errors.New("caption is too long")
	}
	jid, err := wamParseChat(chat)
	if err != nil {
		return nil, err
	}
	if err := c.wamReady(); err != nil {
		return nil, err
	}
	name := filepath.Base(strings.ReplaceAll(att.Name, "\\", "/"))
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	mime := wamSniffMime(att)
	kind := wamAttachmentKind(mime, caption != "")

	ci, quotedText, err := c.wamQuoteContext(ctx, chat, quotedID)
	if err != nil {
		return nil, err
	}
	var mentioned []string
	if caption != "" {
		caption, mentioned = c.wamMentionContext(ctx, jid, caption)
		if len(mentioned) > 0 {
			if ci == nil {
				ci = &waE2E.ContextInfo{}
			}
			ci.MentionedJID = mentioned
		}
	}

	mediaType := map[string]whatsmeow.MediaType{"image": whatsmeow.MediaImage, "video": whatsmeow.MediaVideo, "audio": whatsmeow.MediaAudio, "document": whatsmeow.MediaDocument}[kind]
	cli := c.wamClient()
	up, err := cli.Upload(ctx, att.Data, mediaType)
	if err != nil {
		c.wamAuditFailure(ctx, actor, "send", chat, "", err)
		return nil, err
	}
	var msg *waE2E.Message
	var part proto.Message
	text := caption
	switch kind {
	case "image":
		thumb, w, h := wamThumbnail(att.Data, 72)
		x := &waE2E.ImageMessage{URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
			FileSHA256: up.FileSHA256, FileLength: &up.FileLength, Mimetype: proto.String(mime), Caption: proto.String(caption),
			JPEGThumbnail: thumb, Width: proto.Uint32(w), Height: proto.Uint32(h), ContextInfo: ci}
		msg, part = &waE2E.Message{ImageMessage: x}, x
	case "video":
		x := &waE2E.VideoMessage{URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
			FileSHA256: up.FileSHA256, FileLength: &up.FileLength, Mimetype: proto.String(mime), Caption: proto.String(caption), ContextInfo: ci}
		msg, part = &waE2E.Message{VideoMessage: x}, x
	case "audio":
		x := &waE2E.AudioMessage{URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
			FileSHA256: up.FileSHA256, FileLength: &up.FileLength, Mimetype: proto.String(mime), ContextInfo: ci}
		msg, part = &waE2E.Message{AudioMessage: x}, x
	default:
		x := &waE2E.DocumentMessage{URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256,
			FileSHA256: up.FileSHA256, FileLength: &up.FileLength, Mimetype: proto.String(mime), FileName: proto.String(name),
			Title: proto.String(name), ContextInfo: ci}
		if strings.HasPrefix(mime, "image/") { // a picture sent as a file still gets a preview
			x.JPEGThumbnail, _, _ = wamThumbnail(att.Data, 320)
		} else if mime == "application/pdf" {
			thumb, pages := wamPDFPreview(ctx, att.Data)
			x.JPEGThumbnail = thumb
			if pages > 0 {
				x.PageCount = proto.Uint32(pages)
			}
		}
		if caption != "" {
			x.Caption = proto.String(caption)
		} else {
			text = name
		}
		msg, part = &waE2E.Message{DocumentMessage: x}, x
	}
	resp, err := cli.SendMessage(ctx, jid, msg)
	if err != nil {
		c.wamAuditFailure(ctx, actor, "send", chat, "", err)
		return nil, err
	}
	raw, _ := proto.Marshal(part)
	m := &core.WamMessage{
		ChatJID: chat, ID: resp.ID, SenderJID: c.wamOwnJID().String(), SenderName: "You",
		FromMe: true, IsGroup: jid.Server == types.GroupServer, Timestamp: resp.Timestamp,
		Kind: kind, Text: text, QuotedID: quotedID, QuotedText: quotedText, Status: "sent", Read: true,
		SentBy: actor.WamString(), Media: raw, HasMedia: true,
	}
	if _, err := c.store.WamUpsertMessage(ctx, m); err != nil {
		c.log.Error("store sent message", "err", err)
	}
	if len(att.Data) <= wamMediaCacheMax { // show it at once, without downloading it back
		_ = c.store.WamPutCachedMedia(ctx, chat, resp.ID, mime, att.Data)
	}
	sum := sha256.Sum256(att.Data)
	c.wamRecord(ctx, actor, "send", chat, resp.ID, caption, map[string]any{
		"kind": kind, "file_name": name, "mime": mime, "size": len(att.Data), "file_sha256": hex.EncodeToString(sum[:]),
		"quoted_id": quotedID, "mentions": len(mentioned),
	})
	m.Mentions = c.wamMentionsIn(ctx, m.Text, m.QuotedText)
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtMessageNew, Data: m})
	c.wamPublishChat(ctx, chat)
	return m, nil
}
