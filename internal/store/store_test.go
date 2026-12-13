package store

import (
	"context"
	"testing"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

func TestWamMessagesAndAttribution(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()

	chat := "123@g.us"
	t0 := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	in := &core.WamMessage{ChatJID: chat, ID: "A", SenderJID: "1@s.whatsapp.net", SenderName: "Bob", IsGroup: true, Timestamp: t0, Kind: "text", Text: "hi"}
	if ok, err := st.WamUpsertMessage(ctx, in); err != nil || !ok {
		t.Fatalf("insert: %v %v", ok, err)
	}
	if ok, _ := st.WamUpsertMessage(ctx, in); ok {
		t.Fatal("duplicate insert should be ignored")
	}
	out := &core.WamMessage{ChatJID: chat, ID: "B", FromMe: true, IsGroup: true, Timestamp: t0.Add(time.Minute), Kind: "text", Text: "hello", Status: "sent"}
	st.WamUpsertMessage(ctx, out)
	if err := st.WamRecordOutgoing(ctx, chat, "B", "send", core.WamActor{Email: "alice@example.com", Sub: "s1"}, "h"); err != nil {
		t.Fatal(err)
	}

	chats, _ := st.WamListChats(ctx, 10)
	if len(chats) != 1 || chats[0].Unread != 1 || chats[0].LastMsgText != "hello" || !chats[0].LastMsgFromMe {
		t.Fatalf("chat list: %+v", chats[0])
	}

	msgs, _ := st.WamListMessages(ctx, chat, time.Time{}, 50)
	if len(msgs) != 2 || msgs[0].ID != "A" || msgs[1].SentBy != "alice@example.com" {
		t.Fatalf("messages: %+v", msgs)
	}

	st.WamSetStatus(ctx, chat, []string{"B"}, "read")
	st.WamSetStatus(ctx, chat, []string{"B"}, "delivered") // must not go backwards
	m, _ := st.WamGetMessage(ctx, chat, "B")
	if m.Status != "read" {
		t.Fatalf("status = %q", m.Status)
	}

	st.WamMarkEdited(ctx, chat, "B", "hello!", time.Now())
	st.WamMarkRevoked(ctx, chat, "A", time.Now())
	m, _ = st.WamGetMessage(ctx, chat, "B")
	if m.Text != "hello!" || m.EditedAt == nil {
		t.Fatalf("edit not stored: %+v", m)
	}
	chats, _ = st.WamListChats(ctx, 10)
	if chats[0].Unread != 0 {
		t.Fatalf("revoked message should not count as unread")
	}

	st.WamMarkReadIDs(ctx, chat, nil)
	if u, _ := st.WamUnreadIncoming(ctx, chat); len(u) != 0 {
		t.Fatalf("unread after mark read: %d", len(u))
	}
}

func TestWamSessions(t *testing.T) {
	ctx := context.Background()
	st, _ := WamOpen(ctx, ":memory:")
	defer st.WamClose()
	tok, err := st.WamCreateSession(ctx, WamSession{Email: "a@b.c", Sub: "x", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if s, err := st.WamGetSession(ctx, tok); err != nil || s.Email != "a@b.c" {
		t.Fatalf("get: %v %v", s, err)
	}
	var stored string
	st.DB.QueryRow(`SELECT token_hash FROM wam_sessions`).Scan(&stored)
	if stored == tok {
		t.Fatal("raw token must not be stored")
	}
	expired, _ := st.WamCreateSession(ctx, WamSession{Email: "a@b.c", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(-time.Minute)})
	if _, err := st.WamGetSession(ctx, expired); err == nil {
		t.Fatal("expired session accepted")
	}
	st.WamDeleteSession(ctx, tok)
	if _, err := st.WamGetSession(ctx, tok); err == nil {
		t.Fatal("deleted session accepted")
	}
}

func TestWamContacts(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	jane := core.WamContact{JID: "6591234567@s.whatsapp.net", Phone: "6591234567", Name: "Jane"}
	bob := core.WamContact{JID: "6588887777@s.whatsapp.net", Phone: "6588887777", Name: "bob"}

	res, err := st.WamUpsertContacts(ctx, []core.WamContact{jane, bob}, "a@x.com", true)
	if err != nil || res.Created != 2 {
		t.Fatalf("dry run = %+v %v", res, err)
	}
	if list, _ := st.WamListContacts(ctx); len(list) != 0 {
		t.Fatal("dry run wrote rows")
	}
	st.WamUpsertContacts(ctx, []core.WamContact{jane}, "a@x.com", false)
	jane.Name = "Jane Tan"
	res, _ = st.WamUpsertContacts(ctx, []core.WamContact{jane, bob}, "b@x.com", false)
	if res.Created != 1 || res.Updated != 1 {
		t.Fatalf("upsert = %+v", res)
	}
	list, _ := st.WamListContacts(ctx)
	if len(list) != 2 || list[0].Name != "bob" || list[1].Name != "Jane Tan" || list[1].UpdatedBy != "b@x.com" {
		t.Fatalf("list = %+v %+v", list[0], list[1])
	}
	if err := st.WamDeleteContact(ctx, bob.JID); err != nil {
		t.Fatal(err)
	}
	if err := st.WamDeleteContact(ctx, bob.JID); err != WamErrNotFound {
		t.Fatalf("second delete = %v", err)
	}
}
