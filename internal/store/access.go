package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// WamAllowedEmail is an address an admin allowed to sign in from Settings.
type WamAllowedEmail struct {
	Email   string    `json:"email"`
	AddedBy string    `json:"added_by"`
	AddedAt time.Time `json:"added_at"`
}

// WamListAllowedEmails returns the emails added in Settings, newest first.
func (s *WamStore) WamListAllowedEmails(ctx context.Context) ([]WamAllowedEmail, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT email, added_by, added_at FROM wam_allowed_emails ORDER BY added_at DESC, email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WamAllowedEmail{}
	for rows.Next() {
		var e WamAllowedEmail
		var at int64
		if err := rows.Scan(&e.Email, &e.AddedBy, &at); err != nil {
			return nil, err
		}
		e.AddedAt = wamFromMillis(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// WamAddAllowedEmail allows email to sign in. It reports false when it was already listed.
// email must already be normalised (lower case, trimmed).
func (s *WamStore) WamAddAllowedEmail(ctx context.Context, email, addedBy string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO wam_allowed_emails (email, added_by, added_at) VALUES (?, ?, ?)`,
		email, addedBy, wamMillis(time.Now()))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// WamRemoveAllowedEmail revokes email and signs it out everywhere. It reports
// false when the email was not listed.
func (s *WamStore) WamRemoveAllowedEmail(ctx context.Context, email string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM wam_allowed_emails WHERE email = ?`, email)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if _, err := tx.ExecContext(ctx, `DELETE FROM wam_sessions WHERE email = ?`, email); err != nil {
		return false, err
	}
	return n == 1, tx.Commit()
}

// WamIsEmailAllowed reports whether email was added in Settings.
func (s *WamStore) WamIsEmailAllowed(ctx context.Context, email string) (bool, error) {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM wam_allowed_emails WHERE email = ?`, email).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
