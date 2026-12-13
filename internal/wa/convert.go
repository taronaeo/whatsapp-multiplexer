package wa

import (
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"google.golang.org/protobuf/proto"
)

// wamHistoryStatus maps the delivery state of one of our own messages in a
// history sync to our status names ("" = leave as is).
func wamHistoryStatus(st waWeb.WebMessageInfo_Status) string {
	switch {
	case st >= waWeb.WebMessageInfo_READ:
		return "read"
	case st == waWeb.WebMessageInfo_DELIVERY_ACK:
		return "delivered"
	}
	return ""
}

// wamMediaOf serializes the media part of a message we can show inline
// (stickers and photos), keeping the keys needed to download it later.
func wamMediaOf(m *waE2E.Message) []byte {
	var part proto.Message
	switch {
	case m.GetStickerMessage() != nil:
		part = m.GetStickerMessage()
	case m.GetImageMessage() != nil:
		part = m.GetImageMessage()
	default:
		return nil
	}
	b, err := proto.Marshal(part)
	if err != nil {
		return nil
	}
	return b
}

// wamExtract returns (kind, text, contextInfo) for a message's content.
// kind is "" for content we do not show as a chat message (reactions, protocol
// messages, poll votes, etc.).
func wamExtract(m *waE2E.Message) (string, string, *waE2E.ContextInfo) {
	if m == nil {
		return "", "", nil
	}
	switch {
	case m.GetConversation() != "":
		return "text", m.GetConversation(), nil
	case m.GetExtendedTextMessage() != nil:
		x := m.GetExtendedTextMessage()
		return "text", x.GetText(), x.GetContextInfo()
	case m.GetImageMessage() != nil:
		x := m.GetImageMessage()
		return "image", x.GetCaption(), x.GetContextInfo()
	case m.GetVideoMessage() != nil:
		x := m.GetVideoMessage()
		return "video", x.GetCaption(), x.GetContextInfo()
	case m.GetAudioMessage() != nil:
		x := m.GetAudioMessage()
		return "audio", "", x.GetContextInfo()
	case m.GetDocumentMessage() != nil:
		x := m.GetDocumentMessage()
		text := x.GetCaption()
		if text == "" {
			text = x.GetFileName()
		}
		return "document", text, x.GetContextInfo()
	case m.GetStickerMessage() != nil:
		return "sticker", "", m.GetStickerMessage().GetContextInfo()
	case m.GetLocationMessage() != nil:
		x := m.GetLocationMessage()
		text := strings.TrimSpace(x.GetName() + " " + x.GetAddress())
		if text == "" {
			text = fmt.Sprintf("%.5f, %.5f", x.GetDegreesLatitude(), x.GetDegreesLongitude())
		}
		return "location", text, x.GetContextInfo()
	case m.GetContactMessage() != nil:
		x := m.GetContactMessage()
		return "contact", x.GetDisplayName(), x.GetContextInfo()
	case m.GetContactsArrayMessage() != nil:
		return "contact", m.GetContactsArrayMessage().GetDisplayName(), nil
	}
	return "", "", nil
}

// wamTextOf returns just the human text of a message (used for quoted previews).
func wamTextOf(m *waE2E.Message) string {
	kind, text, _ := wamExtract(m)
	if text == "" && kind != "" && kind != "text" {
		return "[" + kind + "]"
	}
	return text
}
