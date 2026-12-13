package store

import (
	"context"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamUpsertResult counts what WamUpsertContacts did (or would do, on a dry run).
type WamUpsertResult struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
}

// WamUpsertContacts inserts or updates contacts keyed by JID in one transaction.
// With dryRun the transaction is rolled back, so the counts are a preview.
func (s *WamStore) WamUpsertContacts(ctx context.Context, contacts []core.WamContact, actor string, dryRun bool) (WamUpsertResult, error) {
	var res WamUpsertResult
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	now := wamMillis(time.Now())
	for _, c := range contacts {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM wam_contacts WHERE jid = ?`, c.JID).Scan(&exists); err != nil {
			return res, err
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO wam_contacts (jid, phone, name, notes, created_at, updated_at, updated_by)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (jid) DO UPDATE SET
	name = excluded.name, notes = excluded.notes,
	updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			c.JID, c.Phone, c.Name, c.Notes, now, now, actor); err != nil {
			return res, err
		}
		if exists > 0 {
			res.Updated++
		} else {
			res.Created++
		}
	}
	if dryRun {
		return res, nil
	}
	return res, tx.Commit()
}

// WamListContacts returns the whole address book, sorted by name.
func (s *WamStore) WamListContacts(ctx context.Context) ([]*core.WamContact, error) {
	rows, err := s.DB.QueryContext(ctx, `
SELECT jid, phone, name, notes, updated_at, updated_by
FROM wam_contacts ORDER BY name COLLATE NOCASE, phone`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.WamContact
	for rows.Next() {
		var c core.WamContact
		var updated int64
		if err := rows.Scan(&c.JID, &c.Phone, &c.Name, &c.Notes, &updated, &c.UpdatedBy); err != nil {
			return nil, err
		}
		c.UpdatedAt = wamFromMillis(updated)
		out = append(out, &c)
	}
	return out, rows.Err()
}

// WamDeleteContact removes one contact. It returns WamErrNotFound if absent.
func (s *WamStore) WamDeleteContact(ctx context.Context, jid string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM wam_contacts WHERE jid = ?`, jid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return WamErrNotFound
	}
	return nil
}
