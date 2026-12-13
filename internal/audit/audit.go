// Package audit writes and verifies the append-only, hash-chained audit log.
//
// Each row stores hash = SHA-256(prev_hash | ts | actor | action | target | details).
// Changing or removing any row breaks the chain for every row after it, which
// WamVerify detects. UPDATE and DELETE are also blocked by SQLite triggers.
package audit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamGenesisHash is the prev_hash of the very first row.
const WamGenesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

type WamAuditor struct {
	db  *sql.DB
	log *slog.Logger
	mu  sync.Mutex
}

func WamNewAuditor(db *sql.DB, log *slog.Logger) *WamAuditor {
	return &WamAuditor{db: db, log: log}
}

// WamEntry is one audit row.
type WamEntry struct {
	ID       int64           `json:"id"`
	TS       time.Time       `json:"ts"`
	Actor    string          `json:"actor"`
	Action   string          `json:"action"`
	Target   string          `json:"target"`
	Details  json.RawMessage `json:"details"`
	PrevHash string          `json:"prev_hash"`
	Hash     string          `json:"hash"`
}

func wamComputeHash(prev string, tsMillis int64, actor, action, target, details string) string {
	h := sha256.New()
	for _, part := range []string{prev, strconv.FormatInt(tsMillis, 10), actor, action, target, details} {
		h.Write([]byte(part))
		h.Write([]byte{0x1f}) // unit separator, so field boundaries are unambiguous
	}
	return hex.EncodeToString(h.Sum(nil))
}

// WamWrite appends an audit entry. Failures are logged and returned; callers
// performing user-facing actions should treat a failure as fatal for that action.
func (a *WamAuditor) WamWrite(ctx context.Context, actor core.WamActor, action, target string, details any) error {
	if details == nil {
		details = map[string]any{}
	}
	detailsJSON, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("audit marshal: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	err = a.wamAppend(ctx, actor.WamString(), action, target, string(detailsJSON))
	if err != nil && a.log != nil {
		a.log.Error("audit write failed", "action", action, "actor", actor.WamString(), "err", err)
	}
	return err
}

func (a *WamAuditor) wamAppend(ctx context.Context, actor, action, target, details string) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	prev := WamGenesisHash
	err = tx.QueryRowContext(ctx, `SELECT hash FROM wam_audit_log ORDER BY id DESC LIMIT 1`).Scan(&prev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	ts := time.Now().UnixMilli()
	hash := wamComputeHash(prev, ts, actor, action, target, details)
	if _, err := tx.ExecContext(ctx, `INSERT INTO wam_audit_log (ts, actor, action, target, details, prev_hash, hash) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ts, actor, action, target, details, prev, hash); err != nil {
		return err
	}
	return tx.Commit()
}

// WamFilter narrows WamList results.
type WamFilter struct {
	Actor    string
	Action   string // prefix match, e.g. "moderation."
	BeforeID int64
	Limit    int
}

// WamList returns entries newest first.
func (a *WamAuditor) WamList(ctx context.Context, f WamFilter) ([]WamEntry, error) {
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 100
	}
	var where []string
	var args []any
	if f.Actor != "" {
		where = append(where, "actor = ?")
		args = append(args, f.Actor)
	}
	if f.Action != "" {
		where = append(where, "action LIKE ? ESCAPE '\\'")
		args = append(args, wamEscapeLike(f.Action)+"%")
	}
	if f.BeforeID > 0 {
		where = append(where, "id < ?")
		args = append(args, f.BeforeID)
	}
	q := `SELECT id, ts, actor, action, target, details, prev_hash, hash FROM wam_audit_log`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY id DESC LIMIT ?"
	args = append(args, f.Limit)
	rows, err := a.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WamEntry
	for rows.Next() {
		var e WamEntry
		var ts int64
		var details string
		if err := rows.Scan(&e.ID, &ts, &e.Actor, &e.Action, &e.Target, &details, &e.PrevHash, &e.Hash); err != nil {
			return nil, err
		}
		e.TS = time.UnixMilli(ts).UTC()
		e.Details = json.RawMessage(details)
		out = append(out, e)
	}
	return out, rows.Err()
}

func wamEscapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// WamVerifyResult reports the outcome of a chain verification.
type WamVerifyResult struct {
	OK       bool   `json:"ok"`
	Checked  int64  `json:"checked"`
	BrokenAt int64  `json:"broken_at,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// WamVerify walks the entire chain and checks every hash link.
func (a *WamAuditor) WamVerify(ctx context.Context) (WamVerifyResult, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT id, ts, actor, action, target, details, prev_hash, hash FROM wam_audit_log ORDER BY id`)
	if err != nil {
		return WamVerifyResult{}, err
	}
	defer rows.Close()
	prev := WamGenesisHash
	var res WamVerifyResult
	for rows.Next() {
		var id, ts int64
		var actor, action, target, details, prevHash, hash string
		if err := rows.Scan(&id, &ts, &actor, &action, &target, &details, &prevHash, &hash); err != nil {
			return res, err
		}
		res.Checked++
		if prevHash != prev {
			return WamVerifyResult{Checked: res.Checked, BrokenAt: id, Reason: "prev_hash does not match previous row"}, nil
		}
		if want := wamComputeHash(prevHash, ts, actor, action, target, details); want != hash {
			return WamVerifyResult{Checked: res.Checked, BrokenAt: id, Reason: "row hash mismatch (row modified)"}, nil
		}
		prev = hash
	}
	res.OK = true
	return res, rows.Err()
}
