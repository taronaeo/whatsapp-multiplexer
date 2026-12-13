package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

const wamScheduledCols = `id, chat_jid, text, quoted_id, send_at, created_by, created_sub, created_at, status, error, sent_msg_id, file_name, file_mime, file_size`

func wamScanScheduled(row interface{ Scan(...any) error }) (*core.WamScheduled, error) {
	var s core.WamScheduled
	var sendAt, createdAt int64
	if err := row.Scan(&s.ID, &s.ChatJID, &s.Text, &s.QuotedID, &sendAt, &s.CreatedBy, &s.CreatedSub, &createdAt,
		&s.Status, &s.Error, &s.SentMsgID, &s.FileName, &s.FileMime, &s.FileSize); err != nil {
		return nil, err
	}
	s.SendAt, s.CreatedAt = wamFromMillis(sendAt), wamFromMillis(createdAt)
	return &s, nil
}

// WamAddScheduled stores a message to send later. att may be nil.
func (s *WamStore) WamAddScheduled(ctx context.Context, sc *core.WamScheduled, att *core.WamAttachment) (*core.WamScheduled, error) {
	var name, mime string
	var data []byte
	if att != nil {
		name, mime, data = att.Name, att.Mime, att.Data
	}
	now := time.Now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO wam_scheduled (chat_jid, text, quoted_id, send_at, created_by, created_sub, created_at, file_name, file_mime, file_size, file_data)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sc.ChatJID, sc.Text, sc.QuotedID, wamMillis(sc.SendAt), sc.CreatedBy, sc.CreatedSub, wamMillis(now), name, mime, len(data), data)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.WamGetScheduled(ctx, id)
}

// WamGetScheduled returns one scheduled message (without its file).
func (s *WamStore) WamGetScheduled(ctx context.Context, id int64) (*core.WamScheduled, error) {
	sc, err := wamScanScheduled(s.DB.QueryRowContext(ctx, `SELECT `+wamScheduledCols+` FROM wam_scheduled WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, WamErrNotFound
	}
	return sc, err
}

// WamListScheduled lists messages still to send, and ones that failed, for a
// chat ("" = every chat), soonest first.
func (s *WamStore) WamListScheduled(ctx context.Context, chat string) ([]*core.WamScheduled, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+wamScheduledCols+` FROM wam_scheduled
		WHERE status IN ('pending', 'sending', 'failed') AND (? = '' OR chat_jid = ?) ORDER BY send_at, id`, chat, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*core.WamScheduled{}
	for rows.Next() {
		sc, err := wamScanScheduled(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// WamCancelScheduled cancels a message that hasn't been sent (or dismisses a
// failed one). It reports false when there was nothing to cancel.
func (s *WamStore) WamCancelScheduled(ctx context.Context, id int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE wam_scheduled SET status = 'cancelled', file_data = NULL WHERE id = ? AND status IN ('pending', 'failed')`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// WamClaimDueScheduled marks up to limit due messages as "sending" and returns
// them with their files, so each is sent once.
func (s *WamStore) WamClaimDueScheduled(ctx context.Context, now time.Time, limit int) ([]*core.WamScheduled, []*core.WamAttachment, error) {
	rows, err := s.DB.QueryContext(ctx, `UPDATE wam_scheduled SET status = 'sending'
		WHERE id IN (SELECT id FROM wam_scheduled WHERE status = 'pending' AND send_at <= ? ORDER BY send_at LIMIT ?)
		RETURNING `+wamScheduledCols+`, file_data`, wamMillis(now), limit)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var list []*core.WamScheduled
	var atts []*core.WamAttachment
	for rows.Next() {
		var sc core.WamScheduled
		var sendAt, createdAt int64
		var data []byte
		if err := rows.Scan(&sc.ID, &sc.ChatJID, &sc.Text, &sc.QuotedID, &sendAt, &sc.CreatedBy, &sc.CreatedSub, &createdAt,
			&sc.Status, &sc.Error, &sc.SentMsgID, &sc.FileName, &sc.FileMime, &sc.FileSize, &data); err != nil {
			return nil, nil, err
		}
		sc.SendAt, sc.CreatedAt = wamFromMillis(sendAt), wamFromMillis(createdAt)
		var att *core.WamAttachment
		if sc.FileSize > 0 {
			att = &core.WamAttachment{Name: sc.FileName, Mime: sc.FileMime, Data: data}
		}
		list = append(list, &sc)
		atts = append(atts, att)
	}
	return list, atts, rows.Err()
}

// WamFinishScheduled records the outcome of sending; the file is dropped once sent.
func (s *WamStore) WamFinishScheduled(ctx context.Context, id int64, msgID string, sendErr error) error {
	if sendErr != nil {
		_, err := s.DB.ExecContext(ctx, `UPDATE wam_scheduled SET status = 'failed', error = ? WHERE id = ?`, sendErr.Error(), id)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_scheduled SET status = 'sent', sent_msg_id = ?, error = '', file_data = NULL WHERE id = ?`, msgID, id)
	return err
}

// WamRequeueScheduled puts a claimed message back (e.g. WhatsApp disconnected before sending).
func (s *WamStore) WamRequeueScheduled(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_scheduled SET status = 'pending' WHERE id = ? AND status = 'sending'`, id)
	return err
}

// WamRecoverScheduled handles messages left "sending" by a crash or restart.
// They may or may not have gone out, so they are marked failed rather than
// re-sent; staff can check the chat and schedule again.
func (s *WamStore) WamRecoverScheduled(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE wam_scheduled SET status = 'failed',
		error = 'the server restarted while sending this; check the chat before scheduling it again' WHERE status = 'sending'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
