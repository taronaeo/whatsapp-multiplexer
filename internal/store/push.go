package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/push"
)

// WamPushKey returns the stored VAPID key, saving fresh() the first time.
func (s *WamStore) WamPushKey(ctx context.Context, fresh func() (string, error)) (string, error) {
	var key string
	err := s.DB.QueryRowContext(ctx, `SELECT private_key FROM wam_push_key WHERE id = 1`).Scan(&key)
	if !errors.Is(err, sql.ErrNoRows) {
		return key, err
	}
	if key, err = fresh(); err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO wam_push_key (id, private_key) VALUES (1, ?)`, key)
	return key, err
}

// WamSavePush ties a browser's subscription to the session that made it, so it
// stops receiving once that session is signed out or expires.
func (s *WamStore) WamSavePush(ctx context.Context, sessionToken, email string, sub push.WamSubscription) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wam_push_subs (endpoint, p256dh, auth, email, session_hash) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth, email = excluded.email, session_hash = excluded.session_hash`,
		sub.Endpoint, sub.P256dh, sub.Auth, email, wamHashToken(sessionToken))
	return err
}

// WamDeletePush forgets a subscription.
func (s *WamStore) WamDeletePush(ctx context.Context, endpoint string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM wam_push_subs WHERE endpoint = ?`, endpoint)
	return err
}

// WamPushTargets lists subscriptions with a live session, by email.
func (s *WamStore) WamPushTargets(ctx context.Context) (map[string][]push.WamSubscription, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.email, p.endpoint, p.p256dh, p.auth FROM wam_push_subs p
		JOIN wam_sessions s ON s.token_hash = p.session_hash WHERE s.expires_at > ?`, wamMillis(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]push.WamSubscription{}
	for rows.Next() {
		var email string
		var sub push.WamSubscription
		if err := rows.Scan(&email, &sub.Endpoint, &sub.P256dh, &sub.Auth); err != nil {
			return nil, err
		}
		out[email] = append(out[email], sub)
	}
	return out, rows.Err()
}
