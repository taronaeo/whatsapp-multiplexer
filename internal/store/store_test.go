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

func TestWamMergeLIDs(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	if got, err := st.WamMergeLIDs(ctx); err != nil || len(got) != 0 {
		t.Fatalf("no map table: %v %v", got, err)
	}
	st.DB.ExecContext(ctx, `CREATE TABLE whatsmeow_lid_map (lid TEXT PRIMARY KEY, pn TEXT UNIQUE NOT NULL)`)
	st.DB.ExecContext(ctx, `INSERT INTO whatsmeow_lid_map VALUES ('111', '6580000001'), ('222', '6580000002')`)

	t0 := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	put := func(chat, id, sender, text string, at time.Time, group bool) {
		st.WamUpsertMessage(ctx, &core.WamMessage{ChatJID: chat, ID: id, SenderJID: sender, IsGroup: group, Timestamp: at, Kind: "text", Text: text})
	}
	pn, lid := "6580000001@s.whatsapp.net", "111@lid"
	put(pn, "A", pn, "old", t0, false)
	st.WamSetChatName(ctx, pn, "+6580000001", false, false)
	put(lid, "B", lid, "newer", t0.Add(time.Minute), false)
	put(lid, "A", lid, "dup", t0, false)                  // same message seen under both IDs
	put("222@lid", "C", "222@lid", "only lid", t0, false) // no phone-number chat yet
	put("9@g.us", "D", "111@lid", "in group", t0, true)
	st.DB.ExecContext(ctx, `UPDATE wam_messages SET sender_name = '111' WHERE id = 'D'`) // name was just the LID   // group sender by LID

	merged, err := st.WamMergeLIDs(ctx)
	if err != nil || len(merged) != 2 {
		t.Fatalf("merge: %v %v", merged, err)
	}
	chats, _ := st.WamListChats(ctx, 10)
	if len(chats) != 3 {
		t.Fatalf("want 3 chats, got %d", len(chats))
	}
	c, _ := st.WamGetChat(ctx, pn)
	if c.LastMsgText != "newer" || c.Name != "+6580000001" {
		t.Fatalf("merged chat: %+v", c)
	}
	if msgs, _ := st.WamListMessages(ctx, pn, time.Time{}, 10); len(msgs) != 2 {
		t.Fatalf("want 2 messages, got %d", len(msgs))
	}
	if c2, err := st.WamGetChat(ctx, "6580000002@s.whatsapp.net"); err != nil || c2.Name != "+6580000002" {
		t.Fatalf("moved chat: %+v %v", c2, err)
	}
	if m, _ := st.WamGetMessage(ctx, "9@g.us", "D"); m.SenderJID != pn || m.SenderName != "+6580000001" {
		t.Fatalf("group sender not mapped: %s %q", m.SenderJID, m.SenderName)
	}
	if again, _ := st.WamMergeLIDs(ctx); len(again) != 0 {
		t.Fatalf("second run should be a no-op: %v", again)
	}
}

func TestWamMediaStorage(t *testing.T) {
	ctx := context.Background()
	st, err := WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	chat := "1@s.whatsapp.net"
	at := time.Now().Truncate(time.Millisecond)
	// Stored without media first (e.g. before this column existed), then seen again with it.
	st.WamUpsertMessage(ctx, &core.WamMessage{ChatJID: chat, ID: "S", Timestamp: at, Kind: "sticker"})
	if m, _ := st.WamGetMessage(ctx, chat, "S"); m.HasMedia {
		t.Fatal("no media yet")
	}
	if ok, _ := st.WamUpsertMessage(ctx, &core.WamMessage{ChatJID: chat, ID: "S", Timestamp: at, Kind: "sticker", Media: []byte{1, 2}}); ok {
		t.Fatal("re-seen message should not count as new")
	}
	if m, _ := st.WamGetMessage(ctx, chat, "S"); !m.HasMedia {
		t.Fatal("media should be backfilled")
	}
	if kind, raw, err := st.WamGetMediaInfo(ctx, chat, "S"); err != nil || kind != "sticker" || len(raw) != 2 {
		t.Fatalf("media info: %s %v %v", kind, raw, err)
	}
	if _, _, err := st.WamGetCachedMedia(ctx, chat, "S"); err != WamErrNotFound {
		t.Fatalf("cache should be empty: %v", err)
	}
	st.WamPutCachedMedia(ctx, chat, "S", "image/webp", []byte("x"))
	if mime, data, err := st.WamGetCachedMedia(ctx, chat, "S"); err != nil || mime != "image/webp" || string(data) != "x" {
		t.Fatalf("cached: %s %s %v", mime, data, err)
	}
}

func TestWamAllowedEmails(t *testing.T) {
	ctx := context.Background()
	st, _ := WamOpen(ctx, ":memory:")
	defer st.WamClose()
	if ok, err := st.WamAddAllowedEmail(ctx, "a@gmail.com", "admin@x.com"); !ok || err != nil {
		t.Fatalf("add: %v %v", ok, err)
	}
	if ok, _ := st.WamAddAllowedEmail(ctx, "a@gmail.com", "admin@x.com"); ok {
		t.Fatal("duplicate add should report false")
	}
	if ok, _ := st.WamIsEmailAllowed(ctx, "a@gmail.com"); !ok {
		t.Fatal("should be allowed")
	}
	tok, _ := st.WamCreateSession(ctx, WamSession{Email: "a@gmail.com", Sub: "1", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)})
	list, _ := st.WamListAllowedEmails(ctx)
	if len(list) != 1 || list[0].AddedBy != "admin@x.com" {
		t.Fatalf("list = %+v", list)
	}
	if ok, err := st.WamRemoveAllowedEmail(ctx, "a@gmail.com"); !ok || err != nil {
		t.Fatalf("remove: %v %v", ok, err)
	}
	if ok, _ := st.WamIsEmailAllowed(ctx, "a@gmail.com"); ok {
		t.Fatal("should be revoked")
	}
	if _, err := st.WamGetSession(ctx, tok); err == nil {
		t.Fatal("revoking must sign the person out")
	}
}
