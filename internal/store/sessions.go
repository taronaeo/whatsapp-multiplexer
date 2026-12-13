package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

// WamSession is a signed-in browser session. Only a hash of the token is stored.
type WamSession struct {
	Email     string
	Sub       string
	Name      string
	CreatedAt time.Time
	ExpiresAt time.Time
}

func wamHashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// WamCreateSession stores a new session and returns the opaque token for the cookie.
func (s *WamStore) WamCreateSession(ctx context.Context, sess WamSession) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wam_sessions (token_hash, email, sub, name, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		wamHashToken(token), sess.Email, sess.Sub, sess.Name, wamMillis(sess.CreatedAt), wamMillis(sess.ExpiresAt))
	if err != nil {
		return "", err
	}
	return token, nil
}

// WamGetSession looks up a live session by token.
func (s *WamStore) WamGetSession(ctx context.Context, token string) (*WamSession, error) {
	var sess WamSession
	var created, expires int64
	err := s.DB.QueryRowContext(ctx, `SELECT email, sub, name, created_at, expires_at FROM wam_sessions WHERE token_hash = ?`, wamHashToken(token)).
		Scan(&sess.Email, &sess.Sub, &sess.Name, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, WamErrNotFound
	} else if err != nil {
		return nil, err
	}
	sess.CreatedAt, sess.ExpiresAt = wamFromMillis(created), wamFromMillis(expires)
	if time.Now().After(sess.ExpiresAt) {
		_ = s.WamDeleteSession(ctx, token)
		return nil, WamErrNotFound
	}
	return &sess, nil
}

// WamDeleteSession removes a session (logout).
func (s *WamStore) WamDeleteSession(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM wam_sessions WHERE token_hash = ?`, wamHashToken(token))
	return err
}

// WamPurgeExpiredSessions removes expired sessions.
func (s *WamStore) WamPurgeExpiredSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM wam_sessions WHERE expires_at < ?`, wamMillis(time.Now()))
	return err
}
