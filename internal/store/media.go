package store

import (
	"context"
	"database/sql"
	"errors"
)

// WamGetMediaInfo returns a message's kind and stored WhatsApp media message.
func (s *WamStore) WamGetMediaInfo(ctx context.Context, chatJID, id string) (kind string, media []byte, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT kind, media FROM wam_messages WHERE chat_jid = ? AND id = ? AND media IS NOT NULL AND revoked_at IS NULL`,
		chatJID, id).Scan(&kind, &media)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, WamErrNotFound
	}
	return kind, media, err
}

// WamGetCachedMedia returns a previously downloaded media file.
func (s *WamStore) WamGetCachedMedia(ctx context.Context, chatJID, id string) (mime string, data []byte, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT mime, data FROM wam_media WHERE chat_jid = ? AND id = ?`, chatJID, id).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, WamErrNotFound
	}
	return mime, data, err
}

// WamPutCachedMedia stores a downloaded media file.
func (s *WamStore) WamPutCachedMedia(ctx context.Context, chatJID, id, mime string, data []byte) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wam_media (chat_jid, id, mime, data) VALUES (?, ?, ?, ?)
ON CONFLICT (chat_jid, id) DO UPDATE SET mime = excluded.mime, data = excluded.data`, chatJID, id, mime, data)
	return err
}
