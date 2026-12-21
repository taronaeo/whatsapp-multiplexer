package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

var WamErrNotFound = errors.New("not found")

func wamMillis(t time.Time) int64 { return t.UnixMilli() }

func wamFromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

func wamNullTime(n sql.NullInt64) *time.Time {
	if !n.Valid {
		return nil
	}
	t := wamFromMillis(n.Int64)
	return &t
}

// WamPreview builds a one-line chat-list preview for a message.
func WamPreview(m *core.WamMessage) string {
	if m.RevokedAt != nil {
		return "This message was deleted"
	}
	text := strings.TrimSpace(strings.ReplaceAll(m.Text, "\n", " "))
	if m.Kind != "text" {
		label := map[string]string{
			"image": "📷 Photo", "video": "🎥 Video", "audio": "🎤 Audio", "document": "📄 Document",
			"sticker": "Sticker", "location": "📍 Location", "contact": "👤 Contact",
		}[m.Kind]
		if label == "" {
			label = "Message"
		}
		if text != "" {
			text = label + ": " + text
		} else {
			text = label
		}
	}
	if r := []rune(text); len(r) > 120 {
		text = string(r[:120]) + "…"
	}
	return text
}

// WamUpsertMessage inserts a message (ignoring duplicates) and bumps the chat preview.
// It returns true if the message was newly inserted.
func (s *WamStore) WamUpsertMessage(ctx context.Context, m *core.WamMessage) (bool, error) {
	// Filled here so live updates carry the card details too.
	wamFillMedia(m, m.Media)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
INSERT INTO wam_messages (chat_jid, id, sender_jid, sender_name, from_me, ts, kind, text, quoted_id, quoted_text, status, is_read, edited_at, revoked_at, extra)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (chat_jid, id) DO NOTHING`,
		m.ChatJID, m.ID, m.SenderJID, m.SenderName, m.FromMe, wamMillis(m.Timestamp), m.Kind, m.Text,
		m.QuotedID, m.QuotedText, m.Status, m.Read || m.FromMe, wamNullMillis(m.EditedAt), wamNullMillis(m.RevokedAt), wamExtraJSON(m.WamExtra))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		if m.Media != nil { // backfill download info for messages stored before it was kept
			if _, err := tx.ExecContext(ctx, `UPDATE wam_messages SET media = ? WHERE chat_jid = ? AND id = ? AND media IS NULL`,
				m.Media, m.ChatJID, m.ID); err != nil {
				return false, err
			}
		}
		return false, tx.Commit()
	}
	if m.Media != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE wam_messages SET media = ? WHERE chat_jid = ? AND id = ?`, m.Media, m.ChatJID, m.ID); err != nil {
			return false, err
		}
	}
	if err := wamEnsureChat(ctx, tx, m.ChatJID, m.IsGroup); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE wam_chats SET last_msg_at = ?, last_msg_text = ?, last_msg_from_me = ?
WHERE jid = ? AND last_msg_at <= ?`,
		wamMillis(m.Timestamp), WamPreview(m), m.FromMe, m.ChatJID, wamMillis(m.Timestamp)); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func wamNullMillis(t *time.Time) any {
	if t == nil {
		return nil
	}
	return wamMillis(*t)
}

type wamExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func wamEnsureChat(ctx context.Context, ex wamExecer, jid string, isGroup bool) error {
	_, err := ex.ExecContext(ctx, `INSERT INTO wam_chats (jid, is_group) VALUES (?, ?) ON CONFLICT (jid) DO NOTHING`, jid, isGroup)
	return err
}

// WamChatJIDs returns every chat's address.
func (s *WamStore) WamChatJIDs(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT jid FROM wam_chats`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			return nil, err
		}
		out = append(out, jid)
	}
	return out, rows.Err()
}

// WamSetPinned records whether a chat is pinned and reports whether that changed.
func (s *WamStore) WamSetPinned(ctx context.Context, jid string, pinned bool) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE wam_chats SET pinned = ? WHERE jid = ? AND pinned != ?`, pinned, jid, pinned)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// WamSetChatName sets a chat's display name. If onlyIfEmpty is set, an existing name is kept.
func (s *WamStore) WamSetChatName(ctx context.Context, jid, name string, isGroup, onlyIfEmpty bool) error {
	if name == "" {
		return nil
	}
	if err := wamEnsureChat(ctx, s.DB, jid, isGroup); err != nil {
		return err
	}
	q := `UPDATE wam_chats SET name = ? WHERE jid = ?`
	if onlyIfEmpty {
		q += ` AND name = ''`
	}
	_, err := s.DB.ExecContext(ctx, q, name, jid)
	return err
}

// WamGetChat returns one chat.
func (s *WamStore) WamGetChat(ctx context.Context, jid string) (*core.WamChat, error) {
	chats, err := s.wamQueryChats(ctx, `WHERE c.jid = ?`, jid)
	if err != nil {
		return nil, err
	}
	if len(chats) == 0 {
		return nil, WamErrNotFound
	}
	return chats[0], nil
}

// WamListChats returns chats ordered by most recent activity.
func (s *WamStore) WamListChats(ctx context.Context, limit int) ([]*core.WamChat, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	return s.wamQueryChats(ctx, `WHERE c.last_msg_at > 0 ORDER BY c.pinned DESC, c.last_msg_at DESC LIMIT ?`, limit)
}

func (s *WamStore) wamQueryChats(ctx context.Context, tail string, args ...any) ([]*core.WamChat, error) {
	rows, err := s.DB.QueryContext(ctx, `
SELECT c.jid, c.name, c.is_group, c.last_msg_at, c.last_msg_text, c.last_msg_from_me, c.moderation, c.pinned,
	(SELECT COUNT(*) FROM wam_messages m WHERE m.chat_jid = c.jid AND m.from_me = 0 AND m.is_read = 0 AND m.revoked_at IS NULL),
	CASE WHEN c.is_group AND NOT c.last_msg_from_me THEN COALESCE((SELECT m.sender_jid || char(31) || m.sender_name FROM wam_messages m
		WHERE m.chat_jid = c.jid ORDER BY m.ts DESC LIMIT 1), '') ELSE '' END,
	CASE WHEN NOT c.is_group AND c.last_msg_from_me THEN COALESCE((SELECT m.id || char(31) || m.status FROM wam_messages m
		WHERE m.chat_jid = c.jid AND m.revoked_at IS NULL AND m.ts = c.last_msg_at AND m.from_me = 1 LIMIT 1), '') ELSE '' END
FROM wam_chats c `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.WamChat
	for rows.Next() {
		var c core.WamChat
		var last int64
		var mod sql.NullBool
		var sender, sent string
		if err := rows.Scan(&c.JID, &c.Name, &c.IsGroup, &last, &c.LastMsgText, &c.LastMsgFromMe, &mod, &c.Pinned, &c.Unread, &sender, &sent); err != nil {
			return nil, err
		}
		c.LastMsgSender, c.LastMsgSenderName, _ = strings.Cut(sender, "\x1f")
		c.LastMsgID, c.LastMsgStatus, _ = strings.Cut(sent, "\x1f")
		if mod.Valid {
			c.Moderation = &mod.Bool
		}
		c.LastMsgAt = wamFromMillis(last)
		out = append(out, &c)
	}
	return out, rows.Err()
}

const wamMessageCols = `m.chat_jid, m.id, m.sender_jid, m.sender_name, m.from_me, m.ts, m.kind, m.text, m.quoted_id, m.quoted_text,
	m.status, m.is_read, m.edited_at, m.revoked_at, c.is_group, m.media IS NOT NULL, COALESCE(m.extra, ''), COALESCE(m.translation, ''), COALESCE(m.summary, ''), CASE WHEN m.kind IN ('document', 'audio') THEN m.media END,
	COALESCE((SELECT actor FROM wam_outgoing_actions o WHERE o.chat_jid = m.chat_jid AND o.wa_msg_id = m.id AND o.action = 'send' ORDER BY o.id LIMIT 1), ''),
	COALESCE((SELECT actor FROM wam_outgoing_actions o WHERE o.chat_jid = m.chat_jid AND o.wa_msg_id = m.id AND o.action = 'revoke' ORDER BY o.id DESC LIMIT 1), ''),
	COALESCE((SELECT q.sender_jid || char(31) || q.sender_name || char(31) || q.from_me FROM wam_messages q WHERE m.quoted_id != '' AND q.chat_jid = m.chat_jid AND q.id = m.quoted_id), '')`

func wamScanMessage(sc interface{ Scan(...any) error }) (*core.WamMessage, error) {
	var quoted string
	var m core.WamMessage
	var ts int64
	var edited, revoked sql.NullInt64
	var extra string
	var doc []byte
	if err := sc.Scan(&m.ChatJID, &m.ID, &m.SenderJID, &m.SenderName, &m.FromMe, &ts, &m.Kind, &m.Text, &m.QuotedID,
		&m.QuotedText, &m.Status, &m.Read, &edited, &revoked, &m.IsGroup, &m.HasMedia, &extra, &m.Translation, &m.Summary, &doc, &m.SentBy, &m.RevokedBy, &quoted); err != nil {
		return nil, err
	}
	if extra != "" {
		_ = json.Unmarshal([]byte(extra), &m.WamExtra)
	}
	m.Timestamp = wamFromMillis(ts)
	m.EditedAt = wamNullTime(edited)
	m.RevokedAt = wamNullTime(revoked)
	wamFillMedia(&m, doc)
	if f := strings.Split(quoted, "\x1f"); len(f) == 3 {
		m.QuotedSenderJID, m.QuotedSenderName, m.QuotedFromMe = f[0], f[1], f[2] == "1"
	}
	return &m, nil
}

// WamGetMessage returns one message.
func (s *WamStore) WamGetMessage(ctx context.Context, chatJID, id string) (*core.WamMessage, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+wamMessageCols+`
FROM wam_messages m JOIN wam_chats c ON c.jid = m.chat_jid WHERE m.chat_jid = ? AND m.id = ?`, chatJID, id)
	m, err := wamScanMessage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, WamErrNotFound
	}
	return m, err
}

// WamSetTranslation saves a message's translation, unless its text is no
// longer source (edited meanwhile) or it was deleted.
func (s *WamStore) WamSetTranslation(ctx context.Context, chatJID, id, source, translation string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET translation = ? WHERE chat_jid = ? AND id = ? AND text = ? AND revoked_at IS NULL`,
		translation, chatJID, id, source)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// WamSetSummary saves a document's summary, unless the message was deleted.
func (s *WamStore) WamSetSummary(ctx context.Context, chatJID, id, summary string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET summary = ? WHERE chat_jid = ? AND id = ? AND revoked_at IS NULL`,
		summary, chatJID, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// WamListMessages returns up to limit messages older than before (zero = newest), oldest first.
func (s *WamStore) WamListMessages(ctx context.Context, chatJID string, before time.Time, limit int) ([]*core.WamMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	beforeMs := int64(1 << 62)
	if !before.IsZero() {
		beforeMs = wamMillis(before)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+wamMessageCols+`
FROM wam_messages m JOIN wam_chats c ON c.jid = m.chat_jid
WHERE m.chat_jid = ? AND m.ts < ? ORDER BY m.ts DESC LIMIT ?`, chatJID, beforeMs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.WamMessage
	for rows.Next() {
		m, err := wamScanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	// reverse to oldest-first for display
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// WamMarkEdited replaces a message's text.
func (s *WamStore) WamMarkEdited(ctx context.Context, chatJID, id, text string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET text = ?, edited_at = ?, translation = NULL WHERE chat_jid = ? AND id = ?`,
		text, wamMillis(at), chatJID, id)
	if err != nil {
		return err
	}
	return s.wamRefreshPreview(ctx, chatJID)
}

// WamMarkRevoked marks a message deleted-for-everyone. The original text is
// kept internally for audit purposes but the API hides it.
func (s *WamStore) WamMarkRevoked(ctx context.Context, chatJID, id string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET revoked_at = ? WHERE chat_jid = ? AND id = ? AND revoked_at IS NULL`,
		wamMillis(at), chatJID, id)
	if err != nil {
		return err
	}
	return s.wamRefreshPreview(ctx, chatJID)
}

func (s *WamStore) wamRefreshPreview(ctx context.Context, chatJID string) error {
	row := s.DB.QueryRowContext(ctx, `SELECT `+wamMessageCols+`
FROM wam_messages m JOIN wam_chats c ON c.jid = m.chat_jid WHERE m.chat_jid = ? ORDER BY m.ts DESC LIMIT 1`, chatJID)
	m, err := wamScanMessage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE wam_chats SET last_msg_text = ?, last_msg_from_me = ? WHERE jid = ?`, WamPreview(m), m.FromMe, chatJID)
	return err
}

// WamSetStatus updates the delivery status of our own messages. Status only moves forward.
func (s *WamStore) WamSetStatus(ctx context.Context, chatJID string, ids []string, status string) error {
	rank := map[string]int{"": 0, "sent": 1, "delivered": 2, "read": 3}
	for _, id := range ids {
		var cur string
		err := s.DB.QueryRowContext(ctx, `SELECT status FROM wam_messages WHERE chat_jid = ? AND id = ? AND from_me = 1`, chatJID, id).Scan(&cur)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		if rank[status] > rank[cur] {
			if _, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET status = ? WHERE chat_jid = ? AND id = ?`, status, chatJID, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// WamUnreadIncoming lists unread incoming messages (id and sender) for sending read receipts.
func (s *WamStore) WamUnreadIncoming(ctx context.Context, chatJID string) ([]*core.WamMessage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, sender_jid, ts FROM wam_messages
WHERE chat_jid = ? AND from_me = 0 AND is_read = 0 ORDER BY ts LIMIT 500`, chatJID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.WamMessage
	for rows.Next() {
		var m core.WamMessage
		var ts int64
		if err := rows.Scan(&m.ID, &m.SenderJID, &ts); err != nil {
			return nil, err
		}
		m.ChatJID = chatJID
		m.Timestamp = wamFromMillis(ts)
		out = append(out, &m)
	}
	return out, rows.Err()
}

// WamMarkReadIDs marks incoming messages as read. Empty ids marks the whole chat read.
func (s *WamStore) WamMarkReadIDs(ctx context.Context, chatJID string, ids []string) error {
	if len(ids) == 0 {
		_, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET is_read = 1 WHERE chat_jid = ? AND is_read = 0`, chatJID)
		return err
	}
	for _, id := range ids {
		if _, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET is_read = 1 WHERE chat_jid = ? AND id = ?`, chatJID, id); err != nil {
			return err
		}
	}
	return nil
}

// WamRecordOutgoing writes the internal attribution row for an outgoing action.
func (s *WamStore) WamRecordOutgoing(ctx context.Context, chatJID, msgID, action string, actor core.WamActor, payloadHash string) error {
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO wam_outgoing_actions (wa_msg_id, chat_jid, action, actor, actor_sub, payload_hash, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`, msgID, chatJID, action, actor.WamString(), actor.Sub, payloadHash, wamMillis(time.Now()))
	return err
}

// WamOutgoingAction is one attribution row.
type WamOutgoingAction struct {
	ID          int64     `json:"id"`
	MsgID       string    `json:"wa_msg_id"`
	ChatJID     string    `json:"chat_jid"`
	Action      string    `json:"action"`
	Actor       string    `json:"actor"`
	ActorSub    string    `json:"actor_sub"`
	PayloadHash string    `json:"payload_hash"`
	CreatedAt   time.Time `json:"created_at"`
}

// WamListOutgoing lists attribution rows for a message (or all, when msgID is empty) in a chat.
func (s *WamStore) WamListOutgoing(ctx context.Context, chatJID, msgID string) ([]WamOutgoingAction, error) {
	q := `SELECT id, wa_msg_id, chat_jid, action, actor, actor_sub, payload_hash, created_at FROM wam_outgoing_actions WHERE chat_jid = ?`
	args := []any{chatJID}
	if msgID != "" {
		q += ` AND wa_msg_id = ?`
		args = append(args, msgID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WamOutgoingAction
	for rows.Next() {
		var a WamOutgoingAction
		var ts int64
		if err := rows.Scan(&a.ID, &a.MsgID, &a.ChatJID, &a.Action, &a.Actor, &a.ActorSub, &a.PayloadHash, &ts); err != nil {
			return nil, err
		}
		a.CreatedAt = wamFromMillis(ts)
		out = append(out, a)
	}
	return out, rows.Err()
}

// WamSetUnreadLatest marks the newest n incoming messages of a chat as unread (from history sync).
func (s *WamStore) WamSetUnreadLatest(ctx context.Context, chatJID string, n int) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET is_read = 0 WHERE chat_jid = ? AND id IN (
	SELECT id FROM wam_messages WHERE chat_jid = ? AND from_me = 0 ORDER BY ts DESC LIMIT ?)`, chatJID, chatJID, n)
	return err
}

// WamSetChatModeration turns AI moderation on or off for one chat.
func (s *WamStore) WamSetChatModeration(ctx context.Context, jid string, on bool) error {
	if err := wamEnsureChat(ctx, s.DB, jid, strings.HasSuffix(jid, "@g.us")); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_chats SET moderation = ? WHERE jid = ?`, on, jid)
	return err
}

// WamChatModeration returns a chat's moderation switch, or nil when it was never set.
func (s *WamStore) WamChatModeration(ctx context.Context, jid string) (*bool, error) {
	var mod sql.NullBool
	err := s.DB.QueryRowContext(ctx, `SELECT moderation FROM wam_chats WHERE jid = ?`, jid).Scan(&mod)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !mod.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &mod.Bool, nil
}

func wamExtraJSON(e core.WamExtra) any {
	if e.WamIsZero() {
		return nil
	}
	if e.Event != nil { // responses are stored separately
		ev := *e.Event
		ev.Going, ev.Maybe, ev.NotGoing, ev.Mine = nil, nil, nil, ""
		e.Event = &ev
	}
	b, err := json.Marshal(e)
	if err != nil {
		return nil
	}
	return string(b)
}

// WamFillExtra stores structured content for a message that doesn't have it yet
// (e.g. one received before this was kept, seen again in a history sync).
func (s *WamStore) WamFillExtra(ctx context.Context, chatJID, id string, e core.WamExtra) error {
	v := wamExtraJSON(e)
	if v == nil {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET extra = ? WHERE chat_jid = ? AND id = ? AND extra IS NULL`, v, chatJID, id)
	return err
}

// WamSetExtra replaces a message's structured content (e.g. an edited or cancelled event).
func (s *WamStore) WamSetExtra(ctx context.Context, chatJID, id string, e core.WamExtra) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_messages SET extra = ? WHERE chat_jid = ? AND id = ?`, wamExtraJSON(e), chatJID, id)
	return err
}

// WamListCalls returns the call log (newest first): calls noted in chats.
func (s *WamStore) WamListCalls(ctx context.Context, limit int) ([]*core.WamMessage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+wamMessageCols+`
FROM wam_messages m JOIN wam_chats c ON c.jid = m.chat_jid
WHERE m.kind = 'call' ORDER BY m.ts DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.WamMessage
	for rows.Next() {
		m, err := wamScanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// WamListChatMedia returns a chat's photos and videos ("media"), documents
// ("docs") or messages with links ("links"), newest first.
func (s *WamStore) WamListChatMedia(ctx context.Context, chatJID, what string, limit int) ([]*core.WamMessage, error) {
	var cond string
	switch what {
	case "docs":
		cond = `m.kind = 'document'`
	case "links":
		cond = `m.kind = 'text' AND (m.text LIKE '%http://%' OR m.text LIKE '%https://%')`
	default:
		cond = `m.kind IN ('image', 'video')`
	}
	return s.wamChatMessagesWhere(ctx, chatJID, cond, limit)
}

// WamSearchMessages finds a chat's messages containing query (ignoring case),
// newest first. Deleted messages are never matched.
func (s *WamStore) WamSearchMessages(ctx context.Context, chatJID, query string, limit int) ([]*core.WamMessage, error) {
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
	return s.wamChatMessagesWhere(ctx, chatJID, `m.text LIKE ? ESCAPE '\'`, limit, like)
}

func (s *WamStore) wamChatMessagesWhere(ctx context.Context, chatJID, cond string, limit int, args ...any) ([]*core.WamMessage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+wamMessageCols+`
FROM wam_messages m JOIN wam_chats c ON c.jid = m.chat_jid
WHERE m.chat_jid = ? AND m.revoked_at IS NULL AND `+cond+` ORDER BY m.ts DESC LIMIT ?`,
		append(append([]any{chatJID}, args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.WamMessage
	for rows.Next() {
		m, err := wamScanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
