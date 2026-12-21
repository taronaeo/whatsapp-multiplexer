package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/push"
)

func TestPushStopsWithSession(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	token, err := st.WamCreateSession(ctx, WamSession{Email: "a@b.co", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WamSavePush(ctx, token, "a@b.co", push.WamSubscription{Endpoint: "https://web.push.apple.com/x"}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.WamPushTargets(ctx); err != nil || len(got["a@b.co"]) != 1 {
		t.Fatal(got, err)
	}
	if err := st.WamDeleteSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.WamPushTargets(ctx); len(got) != 0 {
		t.Fatal("signed-out session still receives", got)
	}
}

func TestQuotedSender(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	for _, m := range []*core.WamMessage{
		{ChatJID: "1@g.us", ID: "a", SenderJID: "2@s.whatsapp.net", SenderName: "Jo", Kind: "text", Text: "q", Timestamp: time.Now()},
		{ChatJID: "1@g.us", ID: "b", Kind: "text", Text: "r", QuotedID: "a", QuotedText: "q", Timestamp: time.Now()},
	} {
		if _, err := st.WamUpsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.WamGetMessage(ctx, "1@g.us", "b")
	if err != nil || got.QuotedSenderJID != "2@s.whatsapp.net" || got.QuotedSenderName != "Jo" || got.QuotedFromMe {
		t.Fatal(got, err)
	}
}

func TestPinnedChatsComeFirst(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO wam_chats (jid, name, is_group, last_msg_at, last_msg_text, last_msg_from_me)
		VALUES ('1@s.whatsapp.net', 'Old', 0, 1000, '', 0), ('2@s.whatsapp.net', 'New', 0, 2000, '', 0)`); err != nil {
		t.Fatal(err)
	}
	if did, err := st.WamSetPinned(ctx, "1@s.whatsapp.net", true); err != nil || !did {
		t.Fatal(did, err)
	}
	if did, _ := st.WamSetPinned(ctx, "1@s.whatsapp.net", true); did {
		t.Fatal("unchanged pin reported as a change")
	}
	chats, err := st.WamListChats(ctx, 10)
	if err != nil || len(chats) != 2 || chats[0].Name != "Old" || !chats[0].Pinned || chats[1].Pinned {
		t.Fatalf("%+v %v", chats, err)
	}
}
