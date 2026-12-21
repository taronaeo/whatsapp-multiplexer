package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

func wamScanList(row interface{ Scan(...any) error }) (*core.WamList, error) {
	var l core.WamList
	var members string
	if err := row.Scan(&l.ID, &l.Name, &members); err != nil {
		return nil, err
	}
	return &l, json.Unmarshal([]byte(members), &l.Members)
}

// WamLists returns every broadcast list, by name.
func (s *WamStore) WamLists(ctx context.Context) ([]*core.WamList, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, members FROM wam_lists ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*core.WamList{}
	for rows.Next() {
		l, err := wamScanList(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// WamGetList returns one broadcast list.
func (s *WamStore) WamGetList(ctx context.Context, id int64) (*core.WamList, error) {
	l, err := wamScanList(s.DB.QueryRowContext(ctx, `SELECT id, name, members FROM wam_lists WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, WamErrNotFound
	}
	return l, err
}

// WamSaveList creates a list (ID 0) or replaces an existing one.
func (s *WamStore) WamSaveList(ctx context.Context, l *core.WamList, actor string) error {
	members, err := json.Marshal(l.Members)
	if err != nil {
		return err
	}
	now := wamMillis(time.Now())
	if l.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO wam_lists (name, members, updated_at, updated_by) VALUES (?, ?, ?, ?)`, l.Name, string(members), now, actor)
		if err != nil {
			return err
		}
		l.ID, err = res.LastInsertId()
		return err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE wam_lists SET name = ?, members = ?, updated_at = ?, updated_by = ? WHERE id = ?`, l.Name, string(members), now, actor, l.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return WamErrNotFound
	}
	return nil
}

// WamDeleteList removes a broadcast list; messages already queued still send.
func (s *WamStore) WamDeleteList(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM wam_lists WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return WamErrNotFound
	}
	return nil
}
