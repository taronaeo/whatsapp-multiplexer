package wa

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestWamMentionRe(t *testing.T) {
	got := wamMentionRe.FindAllStringSubmatch("hi @6591234567 and ＠4110300520682, not @bob or @123", -1)
	if len(got) != 2 || got[0][1] != "6591234567" || got[1][1] != "4110300520682" {
		t.Fatalf("tokens: %v", got)
	}
}

func TestWamWithMentions(t *testing.T) {
	plain := &waE2E.Message{Conversation: proto.String("hi @1")}
	if wamWithMentions(plain, nil) != plain {
		t.Fatal("no mentions should leave the message alone")
	}
	m := wamWithMentions(plain, []string{"1@lid"})
	if m.GetExtendedTextMessage().GetText() != "hi @1" || m.GetExtendedTextMessage().GetContextInfo().GetMentionedJID()[0] != "1@lid" {
		t.Fatalf("mentions not set: %v", m)
	}
}
