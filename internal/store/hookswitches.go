package store

import (
	"context"
	"time"
)

// WamHookSwitches returns the on/off switches admins set in Settings → Hooks, by hook name.
func (s *WamStore) WamHookSwitches(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name, enabled FROM wam_hook_switches`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		var on bool
		if err := rows.Scan(&name, &on); err != nil {
			return nil, err
		}
		out[name] = on
	}
	return out, rows.Err()
}

// WamSetHookSwitch remembers a hook's switch so it survives restarts.
func (s *WamStore) WamSetHookSwitch(ctx context.Context, name string, on bool, by string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wam_hook_switches (name, enabled, updated_by, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		name, on, by, wamMillis(time.Now()))
	return err
}
