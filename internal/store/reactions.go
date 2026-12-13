package store

import (
	"context"
	"strings"
	"time"
)

// WamRawReaction is one person's reaction as stored.
type WamRawReaction struct {
	MsgID     string
	SenderJID string
	Emoji     string
	At        time.Time
}

// WamSetReaction records sender's reaction to a message; emoji "" removes it.
// Older updates (e.g. from a later history sync) never overwrite newer ones.
func (s *WamStore) WamSetReaction(ctx context.Context, chat, msgID, sender, emoji string, at time.Time) error {
	if emoji == "" {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM wam_reactions WHERE chat_jid = ? AND msg_id = ? AND sender_jid = ? AND ts <= ?`,
			chat, msgID, sender, wamMillis(at))
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wam_reactions (chat_jid, msg_id, sender_jid, emoji, ts) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (chat_jid, msg_id, sender_jid) DO UPDATE SET emoji = excluded.emoji, ts = excluded.ts WHERE excluded.ts >= wam_reactions.ts`,
		chat, msgID, sender, emoji, wamMillis(at))
	return err
}

// WamReactionsFor returns the reactions to the given messages of one chat, oldest first.
func (s *WamStore) WamReactionsFor(ctx context.Context, chat string, ids []string) ([]WamRawReaction, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, chat)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT msg_id, sender_jid, emoji, ts FROM wam_reactions
		WHERE chat_jid = ? AND msg_id IN (?`+strings.Repeat(",?", len(ids)-1)+`) ORDER BY ts`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WamRawReaction
	for rows.Next() {
		var r WamRawReaction
		var ts int64
		if err := rows.Scan(&r.MsgID, &r.SenderJID, &r.Emoji, &ts); err != nil {
			return nil, err
		}
		r.At = wamFromMillis(ts)
		out = append(out, r)
	}
	return out, rows.Err()
}
