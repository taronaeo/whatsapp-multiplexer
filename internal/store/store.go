// Package store owns the application tables (chats, messages, attribution,
// sessions, audit). The whatsmeow device store lives in the same SQLite file.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"

	_ "modernc.org/sqlite"
)

var wamMemSeq atomic.Int64

type WamStore struct {
	DB *sql.DB
}

// WamOpen opens (and creates) the SQLite database and applies migrations.
// Pass ":memory:" for tests.
func WamOpen(ctx context.Context, path string) (*WamStore, error) {
	var dsn string
	if path == ":memory:" {
		// A shared in-memory DB so multiple pooled connections see the same data.
		dsn = fmt.Sprintf("file:wam-mem-%d?mode=memory&cache=shared&_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)", wamMemSeq.Add(1))
	} else {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
		dsn = "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	s := &WamStore{DB: db}
	if err := s.wamMigrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *WamStore) WamClose() error { return s.DB.Close() }

var wamMigrations = []string{
	// v1
	`
CREATE TABLE wam_chats (
	jid              TEXT PRIMARY KEY,
	name             TEXT NOT NULL DEFAULT '',
	is_group         INTEGER NOT NULL DEFAULT 0,
	last_msg_at      INTEGER NOT NULL DEFAULT 0,
	last_msg_text    TEXT NOT NULL DEFAULT '',
	last_msg_from_me INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE wam_messages (
	chat_jid    TEXT NOT NULL,
	id          TEXT NOT NULL,
	sender_jid  TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	from_me     INTEGER NOT NULL DEFAULT 0,
	ts          INTEGER NOT NULL,
	kind        TEXT NOT NULL DEFAULT 'text',
	text        TEXT NOT NULL DEFAULT '',
	quoted_id   TEXT NOT NULL DEFAULT '',
	quoted_text TEXT NOT NULL DEFAULT '',
	status      TEXT NOT NULL DEFAULT '',
	is_read     INTEGER NOT NULL DEFAULT 0,
	edited_at   INTEGER,
	revoked_at  INTEGER,
	PRIMARY KEY (chat_jid, id)
);
CREATE INDEX wam_messages_chat_ts ON wam_messages (chat_jid, ts DESC);
CREATE INDEX wam_messages_unread ON wam_messages (chat_jid) WHERE from_me = 0 AND is_read = 0 AND revoked_at IS NULL;

-- Internal attribution of every outgoing action. Never sent to WhatsApp.
CREATE TABLE wam_outgoing_actions (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	wa_msg_id    TEXT NOT NULL,
	chat_jid     TEXT NOT NULL,
	action       TEXT NOT NULL,
	actor        TEXT NOT NULL,
	actor_sub    TEXT NOT NULL DEFAULT '',
	payload_hash TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL
);
CREATE INDEX wam_outgoing_msg ON wam_outgoing_actions (chat_jid, wa_msg_id);
CREATE INDEX wam_outgoing_actor ON wam_outgoing_actions (actor, created_at);

CREATE TABLE wam_sessions (
	token_hash TEXT PRIMARY KEY,
	email      TEXT NOT NULL,
	sub        TEXT NOT NULL,
	name       TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);

-- Append-only, hash-chained audit log.
CREATE TABLE wam_audit_log (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	ts        INTEGER NOT NULL,
	actor     TEXT NOT NULL,
	action    TEXT NOT NULL,
	target    TEXT NOT NULL DEFAULT '',
	details   TEXT NOT NULL DEFAULT '{}',
	prev_hash TEXT NOT NULL,
	hash      TEXT NOT NULL
);
CREATE INDEX wam_audit_actor ON wam_audit_log (actor, id);
CREATE INDEX wam_audit_action ON wam_audit_log (action, id);
CREATE TRIGGER wam_audit_no_update BEFORE UPDATE ON wam_audit_log
BEGIN SELECT RAISE(ABORT, 'audit log is append-only'); END;
CREATE TRIGGER wam_audit_no_delete BEFORE DELETE ON wam_audit_log
BEGIN SELECT RAISE(ABORT, 'audit log is append-only'); END;
`,
	// v2: organisation address book
	`
CREATE TABLE wam_contacts (
	jid        TEXT PRIMARY KEY,
	phone      TEXT NOT NULL,
	name       TEXT NOT NULL,
	notes      TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	updated_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX wam_contacts_name ON wam_contacts (name COLLATE NOCASE);
`,
	// v3: chat profile photo thumbnails, cached so WhatsApp isn't queried on every page load.
	`
CREATE TABLE wam_avatars (
	jid        TEXT PRIMARY KEY,
	picture_id TEXT NOT NULL DEFAULT '',
	photo      BLOB,
	fetched_at INTEGER NOT NULL
);
`,
	// v4: media messages keep their download info; fetched files are cached.
	`
ALTER TABLE wam_messages ADD COLUMN media BLOB;
CREATE TABLE wam_media (
	chat_jid TEXT NOT NULL,
	id       TEXT NOT NULL,
	mime     TEXT NOT NULL,
	data     BLOB NOT NULL,
	PRIMARY KEY (chat_jid, id)
);
`,
	// v5: per-chat AI moderation switch (NULL = config default).
	`ALTER TABLE wam_chats ADD COLUMN moderation INTEGER;`,
	// v6: emails admins allowed to sign in from Settings (on top of config.json).
	`
CREATE TABLE wam_allowed_emails (
	email    TEXT PRIMARY KEY,
	added_by TEXT NOT NULL,
	added_at INTEGER NOT NULL
);
`,
	// v7: hook on/off switches from Settings → Hooks.
	`
CREATE TABLE wam_hook_switches (
	name       TEXT PRIMARY KEY,
	enabled    INTEGER NOT NULL,
	updated_by TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
`,
	// v8: emoji reactions, one per person per message.
	`
CREATE TABLE wam_reactions (
	chat_jid   TEXT NOT NULL,
	msg_id     TEXT NOT NULL,
	sender_jid TEXT NOT NULL,
	emoji      TEXT NOT NULL,
	ts         INTEGER NOT NULL,
	PRIMARY KEY (chat_jid, msg_id, sender_jid)
);
`,
	// v9: messages scheduled to send later, with an optional attachment.
	`
CREATE TABLE wam_scheduled (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	chat_jid    TEXT NOT NULL,
	text        TEXT NOT NULL DEFAULT '',
	quoted_id   TEXT NOT NULL DEFAULT '',
	send_at     INTEGER NOT NULL,
	created_by  TEXT NOT NULL,
	created_sub TEXT NOT NULL DEFAULT '',
	created_at  INTEGER NOT NULL,
	status      TEXT NOT NULL DEFAULT 'pending',
	error       TEXT NOT NULL DEFAULT '',
	sent_msg_id TEXT NOT NULL DEFAULT '',
	file_name   TEXT NOT NULL DEFAULT '',
	file_mime   TEXT NOT NULL DEFAULT '',
	file_size   INTEGER NOT NULL DEFAULT 0,
	file_data   BLOB
);
CREATE INDEX wam_scheduled_due ON wam_scheduled (status, send_at);
`,
	// v10: polls (options, and the addressing WhatsApp used, needed to vote) and votes.
	`
CREATE TABLE wam_polls (
	chat_jid   TEXT NOT NULL,
	msg_id     TEXT NOT NULL,
	options    TEXT NOT NULL,
	selectable INTEGER NOT NULL DEFAULT 0,
	wa_chat    TEXT NOT NULL DEFAULT '',
	wa_sender  TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (chat_jid, msg_id)
);
CREATE TABLE wam_poll_votes (
	chat_jid  TEXT NOT NULL,
	msg_id    TEXT NOT NULL,
	voter_jid TEXT NOT NULL,
	options   TEXT NOT NULL,
	ts        INTEGER NOT NULL,
	PRIMARY KEY (chat_jid, msg_id, voter_jid)
);
`,
	// v11: structured content of location, contact and event messages (JSON).
	`ALTER TABLE wam_messages ADD COLUMN extra TEXT;`,
	// v12: English translation of a message, shown only in the app.
	`ALTER TABLE wam_messages ADD COLUMN translation TEXT;`,
	// v13: AI summary of a document, shown only in the app.
	`ALTER TABLE wam_messages ADD COLUMN summary TEXT;`,
	// v14: broadcast lists (members is a JSON array of JIDs).
	`CREATE TABLE wam_lists (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, members TEXT NOT NULL,
		updated_at INTEGER NOT NULL, updated_by TEXT NOT NULL);`,
	// v15: Web Push. A subscription lives only as long as the session that made it.
	`CREATE TABLE wam_push_key (id INTEGER PRIMARY KEY CHECK (id = 1), private_key TEXT NOT NULL);
	CREATE TABLE wam_push_subs (endpoint TEXT PRIMARY KEY, p256dh TEXT NOT NULL, auth TEXT NOT NULL, email TEXT NOT NULL, session_hash TEXT NOT NULL);`,
	// v16: chats pinned on the phone.
	`ALTER TABLE wam_chats ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;`,
}

func (s *WamStore) wamMigrate(ctx context.Context) error {
	var version int
	if err := s.DB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for i := version; i < len(wamMigrations); i++ {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, wamMigrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration v%d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
