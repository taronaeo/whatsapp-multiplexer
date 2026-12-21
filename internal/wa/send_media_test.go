package wa

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

func TestWamAttachmentTypes(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 300, 150)))
	pngData := buf.Bytes()
	cases := []struct {
		att      core.WamAttachment
		caption  bool
		wantMime string
		wantKind string
	}{
		{core.WamAttachment{Name: "a.png", Mime: "application/octet-stream", Data: pngData}, false, "image/png", "image"},
		{core.WamAttachment{Name: "r.docx", Mime: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Data: []byte("PK\x03\x04")}, false, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document"},
		{core.WamAttachment{Name: "x.html", Mime: "image/png", Data: []byte("<html><body>hi")}, false, "text/html", "document"},
		{core.WamAttachment{Name: "y.bin", Mime: "", Data: []byte{0, 1, 2}}, false, "application/octet-stream", "document"},
		{core.WamAttachment{Name: "n.csv", Mime: "text/csv", Data: []byte("a,b\n1,2")}, false, "text/csv", "document"},
	}
	for _, c := range cases {
		mime := wamSniffMime(c.att)
		if kind := wamAttachmentKind(mime, c.caption); mime != c.wantMime || kind != c.wantKind {
			t.Errorf("%s: mime=%s kind=%s, want %s %s", c.att.Name, mime, kind, c.wantMime, c.wantKind)
		}
	}
	if wamAttachmentKind("audio/ogg", true) != "document" || wamAttachmentKind("audio/ogg", false) != "audio" {
		t.Error("audio with a caption must go as a document")
	}
	thumb, w, h := wamThumbnail(pngData, 72)
	if len(thumb) == 0 || w != 300 || h != 150 {
		t.Fatalf("thumbnail %d bytes, %dx%d", len(thumb), w, h)
	}
}

func TestWamVoteNames(t *testing.T) {
	opts := []string{"Pizza", "Sushi", "Salad"}
	hashes := whatsmeowHash([]string{"Salad", "Pizza", "Nope"})
	got := wamVoteNames(opts, hashes)
	if len(got) != 2 || got[0] != "Pizza" || got[1] != "Salad" {
		t.Fatalf("got %v", got)
	}
}

func whatsmeowHash(names []string) [][]byte { return whatsmeow.HashPollOptions(names) }

func TestWamParseVCard(t *testing.T) {
	v := "BEGIN:VCARD\nVERSION:3.0\nFN:Ann Lee\nitem1.TEL;waid=6590000001:+65 9000 0001\nitem1.X-ABLabel:Mobile\nTEL;type=WORK:+65 6000 0000\nEND:VCARD"
	c := wamParseVCard("", v)
	if c.Name != "Ann Lee" || len(c.Phones) != 2 || c.Phones[0].JID != "6590000001@s.whatsapp.net" || c.Phones[1].Label != "work" || c.Phones[1].JID != "" {
		t.Fatalf("card = %+v", c)
	}
	back := wamParseVCard("Bob", wamBuildVCard("Bob", "6591234567"))
	if back.Name != "Bob" || back.Phones[0].JID != "6591234567@s.whatsapp.net" {
		t.Fatalf("built = %+v", back)
	}
}

func TestWamEventResponseKeyRoundTrip(t *testing.T) {
	secret := make([]byte, 32)
	a, _ := types.ParseJID("111@lid")
	b, _ := types.ParseJID("222@lid")
	k1, ad1 := wamMsgSecretKey(wamSecretEventResponse, a, "MSG", b, secret)
	k2, ad2 := wamMsgSecretKey(wamSecretEventResponse, a, "MSG", b, secret)
	if string(k1) != string(k2) || string(ad1) != "MSG\x00111@lid" || string(ad2) != string(ad1) {
		t.Fatal("key derivation not stable")
	}
}
