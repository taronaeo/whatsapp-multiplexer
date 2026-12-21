package store

import (
	"encoding/base64"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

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
