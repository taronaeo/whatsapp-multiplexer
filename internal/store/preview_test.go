package store

import (
	"context"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

func TestWamChatPreviewStatus(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	for _, chat := range []string{"1@s.whatsapp.net", "2@g.us"} {
		m := &core.WamMessage{ChatJID: chat, ID: "A", Kind: "text", Text: "hi", FromMe: true, Status: "delivered", IsGroup: chat == "2@g.us", Timestamp: time.Now()}
		if _, err := st.WamUpsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	one, err := st.WamGetChat(ctx, "1@s.whatsapp.net")
	if err != nil || one.LastMsgID != "A" || one.LastMsgStatus != "delivered" {
		t.Fatalf("1:1 = %+v, %v", one, err)
	}
	group, err := st.WamGetChat(ctx, "2@g.us")
	if err != nil || group.LastMsgID != "" {
		t.Fatalf("group = %+v, %v", group, err)
	}
}

func TestWamDocumentInfo(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	raw, _ := proto.Marshal(&waE2E.DocumentMessage{FileName: proto.String("QT.pdf"), FileLength: proto.Uint64(143360), PageCount: proto.Uint32(2), JPEGThumbnail: []byte("jpg")})
	m := &core.WamMessage{ChatJID: "1@s.whatsapp.net", ID: "D", Kind: "document", Text: "QT.pdf", Media: raw, Timestamp: time.Now()}
	if _, err := st.WamUpsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	got, err := st.WamGetMessage(ctx, m.ChatJID, "D")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []*core.WamDocument{m.Document, got.Document} {
		if d == nil || d.Name != "QT.pdf" || d.Size != 143360 || d.Pages != 2 || d.Thumb != "data:image/jpeg;base64,anBn" {
			t.Fatalf("document = %+v", d)
		}
	}
}

func TestWamAudioInfo(t *testing.T) {
	raw, _ := proto.Marshal(&waE2E.AudioMessage{Seconds: proto.Uint32(25), PTT: proto.Bool(true), Waveform: []byte{0, 50, 100}})
	m := &core.WamMessage{Kind: "audio"}
	wamFillMedia(m, raw)
	if a := m.Audio; a == nil || a.Seconds != 25 || !a.Voice || len(a.Waveform) != 3 || a.Waveform[2] != 100 {
		t.Fatalf("audio = %+v", a)
	}
}
