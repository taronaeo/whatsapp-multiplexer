package store

import (
	"context"
	"fmt"
)

// WhatsApp addresses some people by a private "LID" (…@lid) instead of their
// phone number. Until the LID→phone mapping is known, their messages land in a
// separate chat. WamMergeLIDs folds those chats, and LID sender IDs in groups,
// into the phone-number JIDs using whatsmeow's mapping table, which lives in
// the same database. It is safe to run repeatedly and returns the phone-number
// chats that changed.
func (s *WamStore) WamMergeLIDs(ctx context.Context) ([]string, error) {
	var exists int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'whatsmeow_lid_map'`).Scan(&exists); err != nil || exists == 0 {
		return nil, err
	}
	const m = `WITH m AS (SELECT lid || '@lid' AS l, pn || '@s.whatsapp.net' AS p FROM whatsmeow_lid_map) `

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, m+`SELECT m.p FROM wam_chats c JOIN m ON c.jid = m.l`)
	if err != nil {
		return nil, err
	}
	var merged []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		merged = append(merged, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	steps := []string{
		// Group senders (and DM senders) stored by LID.
		m + `UPDATE wam_messages SET sender_jid = m.p FROM m WHERE wam_messages.sender_jid = m.l`,
		// Chats: create the phone-number chat if it doesn't exist yet, then move everything across.
		m + `INSERT INTO wam_chats (jid, name, is_group)
SELECT m.p, '+' || substr(m.p, 1, instr(m.p, '@') - 1), 0 FROM wam_chats c JOIN m ON c.jid = m.l WHERE true
ON CONFLICT (jid) DO NOTHING`,
		m + `UPDATE OR IGNORE wam_messages SET chat_jid = m.p FROM m WHERE wam_messages.chat_jid = m.l`,
		m + `DELETE FROM wam_messages WHERE chat_jid IN (SELECT l FROM m)`, // copies already present under the phone number
		m + `UPDATE OR IGNORE wam_media SET chat_jid = m.p FROM m WHERE wam_media.chat_jid = m.l`,
		m + `DELETE FROM wam_media WHERE chat_jid IN (SELECT l FROM m)`,
		m + `UPDATE OR REPLACE wam_poll_votes SET voter_jid = m.p FROM m WHERE wam_poll_votes.voter_jid = m.l`,
		m + `UPDATE OR REPLACE wam_poll_votes SET chat_jid = m.p FROM m WHERE wam_poll_votes.chat_jid = m.l`,
		m + `UPDATE OR IGNORE wam_polls SET chat_jid = m.p FROM m WHERE wam_polls.chat_jid = m.l`,
		m + `DELETE FROM wam_polls WHERE chat_jid IN (SELECT l FROM m)`,
		m + `UPDATE OR REPLACE wam_reactions SET sender_jid = m.p FROM m WHERE wam_reactions.sender_jid = m.l`,
		m + `UPDATE OR REPLACE wam_reactions SET chat_jid = m.p FROM m WHERE wam_reactions.chat_jid = m.l`,
		m + `UPDATE wam_outgoing_actions SET chat_jid = m.p FROM m WHERE wam_outgoing_actions.chat_jid = m.l`,
		m + `UPDATE wam_chats SET last_msg_at = c.last_msg_at, last_msg_text = c.last_msg_text, last_msg_from_me = c.last_msg_from_me
FROM (SELECT m.p, c.* FROM wam_chats c JOIN m ON c.jid = m.l) c
WHERE wam_chats.jid = c.p AND c.last_msg_at > wam_chats.last_msg_at`,
		m + `DELETE FROM wam_chats WHERE jid IN (SELECT l FROM m)`,
		// Names that were only the private ID: show the phone number instead.
		m + `UPDATE wam_messages SET sender_name = '+' || substr(m.p, 1, instr(m.p, '@') - 1)
FROM m WHERE wam_messages.sender_jid = m.p AND wam_messages.sender_name = substr(m.l, 1, instr(m.l, '@') - 1)`,
	}
	for i, q := range steps {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return nil, fmt.Errorf("merge lids step %d: %w", i, err)
		}
	}
	return merged, tx.Commit()
}
