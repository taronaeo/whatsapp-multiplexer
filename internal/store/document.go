package store

import (
	"encoding/base64"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// wamAudioInfo reads a player's details from a stored audio message.
func wamAudioInfo(raw []byte) *core.WamAudio {
	var a waE2E.AudioMessage
	if len(raw) == 0 || proto.Unmarshal(raw, &a) != nil {
		return nil
	}
	info := &core.WamAudio{Seconds: a.GetSeconds(), Voice: a.GetPTT()}
	for _, v := range a.GetWaveform() {
		info.Waveform = append(info.Waveform, int(v))
	}
	return info
}

// wamFillMedia sets the details read from a message's stored media.
func wamFillMedia(m *core.WamMessage, raw []byte) {
	switch m.Kind {
	case "document":
		m.Document = wamDocumentInfo(raw)
	case "audio":
		m.Audio = wamAudioInfo(raw)
	}
}

// wamDocumentInfo reads a document's card details from its stored WhatsApp
// message: file name, size, page count and the sender's preview image.
func wamDocumentInfo(raw []byte) *core.WamDocument {
	var d waE2E.DocumentMessage
	if len(raw) == 0 || proto.Unmarshal(raw, &d) != nil {
		return nil
	}
	info := &core.WamDocument{Name: d.GetFileName(), Size: d.GetFileLength(), Pages: d.GetPageCount(), Mime: d.GetMimetype()}
	if info.Name == "" {
		info.Name = d.GetTitle()
	}
	if t := d.GetJPEGThumbnail(); len(t) > 0 {
		info.Thumb = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(t)
	}
	return info
}
