package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// WamPollDef is a poll as created: its options, how many can be picked, and the
// chat/sender addressing WhatsApp used for it (needed to encrypt our votes).
type WamPollDef struct {
	Options    []string
	Selectable int
	WAChat     string
	WASender   string
}

// WamPollVote is one person's current choice.
type WamPollVote struct {
	VoterJID string
	Options  []string
	At       time.Time
}

// WamPutPoll stores a poll's definition (first one wins).
func (s *WamStore) WamPutPoll(ctx context.Context, chat, msgID string, def WamPollDef) error {
	opts, _ := json.Marshal(def.Options)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wam_polls (chat_jid, msg_id, options, selectable, wa_chat, wa_sender) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (chat_jid, msg_id) DO NOTHING`, chat, msgID, string(opts), def.Selectable, def.WAChat, def.WASender)
	return err
}

// WamGetPoll returns a poll's definition.
func (s *WamStore) WamGetPoll(ctx context.Context, chat, msgID string) (*WamPollDef, error) {
	var def WamPollDef
	var opts string
	err := s.DB.QueryRowContext(ctx, `SELECT options, selectable, wa_chat, wa_sender FROM wam_polls WHERE chat_jid = ? AND msg_id = ?`, chat, msgID).
		Scan(&opts, &def.Selectable, &def.WAChat, &def.WASender)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, WamErrNotFound
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(opts), &def.Options); err != nil {
		return nil, err
	}
	return &def, nil
}

// WamSetPollVote records voter's current choice (empty = vote withdrawn).
// Older updates never overwrite newer ones.
func (s *WamStore) WamSetPollVote(ctx context.Context, chat, msgID, voter string, options []string, at time.Time) error {
	if options == nil {
		options = []string{}
	}
	opts, _ := json.Marshal(options)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wam_poll_votes (chat_jid, msg_id, voter_jid, options, ts) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (chat_jid, msg_id, voter_jid) DO UPDATE SET options = excluded.options, ts = excluded.ts WHERE excluded.ts >= wam_poll_votes.ts`,
		chat, msgID, voter, string(opts), wamMillis(at))
	return err
}

// WamPollVotes returns everyone's current choice on a poll, latest first.
func (s *WamStore) WamPollVotes(ctx context.Context, chat, msgID string) ([]WamPollVote, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT voter_jid, options, ts FROM wam_poll_votes WHERE chat_jid = ? AND msg_id = ? ORDER BY ts DESC`, chat, msgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WamPollVote
	for rows.Next() {
		var v WamPollVote
		var opts string
		var ts int64
		if err := rows.Scan(&v.VoterJID, &opts, &ts); err != nil {
			return nil, err
		}
		v.At = time.UnixMilli(ts)
		_ = json.Unmarshal([]byte(opts), &v.Options)
		out = append(out, v)
	}
	return out, rows.Err()
}

// WamMsgSecretAddr returns the chat and sender a message's encryption secret is
// stored under by whatsmeow (the exact addressing WhatsApp used), if known.
func (s *WamStore) WamMsgSecretAddr(ctx context.Context, msgID string) (chat, sender string, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT chat_jid, sender_jid FROM whatsmeow_message_secrets WHERE message_id = ? LIMIT 1`, msgID).Scan(&chat, &sender)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", WamErrNotFound
	}
	return chat, sender, err
}
