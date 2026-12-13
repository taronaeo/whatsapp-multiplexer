package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// WamAvatar is a cached chat profile photo. An empty Photo means the chat has
// no photo (or hides it from us).
type WamAvatar struct {
	PictureID string
	Photo     []byte
	FetchedAt time.Time
}

// WamGetAvatar returns the cached photo for a chat, or WamErrNotFound.
func (s *WamStore) WamGetAvatar(ctx context.Context, jid string) (*WamAvatar, error) {
	var a WamAvatar
	var at int64
	err := s.DB.QueryRowContext(ctx, `SELECT picture_id, photo, fetched_at FROM wam_avatars WHERE jid = ?`, jid).
		Scan(&a.PictureID, &a.Photo, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, WamErrNotFound
	} else if err != nil {
		return nil, err
	}
	a.FetchedAt = wamFromMillis(at)
	return &a, nil
}

// WamPutAvatar stores (or replaces) a chat's cached photo.
func (s *WamStore) WamPutAvatar(ctx context.Context, jid string, a WamAvatar) error {
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO wam_avatars (jid, picture_id, photo, fetched_at) VALUES (?, ?, ?, ?)
ON CONFLICT (jid) DO UPDATE SET picture_id = excluded.picture_id, photo = excluded.photo, fetched_at = excluded.fetched_at`,
		jid, a.PictureID, a.Photo, wamMillis(a.FetchedAt))
	return err
}

// WamTouchAvatar marks a cached photo as still current.
func (s *WamStore) WamTouchAvatar(ctx context.Context, jid string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wam_avatars SET fetched_at = ? WHERE jid = ?`, wamMillis(at), jid)
	return err
}
