// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package host

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

// Outbox keeps every event until its reader says it has stored it. The
// bridge counts a message as delivered the moment the stand-in returns, so
// an event that existed only in a pipe would be lost with the reader.
//
// A reader may say which accounts it will not take for now (`hold`): what
// is read of them is kept here, however far the cursor has gone past it,
// and handed over the day they are held no longer.
type Outbox struct {
	db   *sql.DB
	lock sync.Mutex
	// Signalled, without blocking, whenever an event is added.
	Added chan struct{}
	// Epoch names this outbox: a cursor from another one (the state was
	// removed since) says nothing about this one's events.
	Epoch string
}

type Queued struct {
	Seq   int64
	Event json.RawMessage
}

func OpenOutbox(path string) (*Outbox, error) {
	db, err := sql.Open("sqlite3", "file:"+path+"?_journal_mode=WAL&_busy_timeout=10000&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS outbox (seq INTEGER PRIMARY KEY AUTOINCREMENT, event TEXT NOT NULL)`)
	if err != nil {
		return nil, fmt.Errorf("outbox: %w", err)
	}
	// The account an event is of, for one that can be held back: a chat or a
	// message. What an account says of itself is nobody's to hold.
	if _, err = db.Exec(`ALTER TABLE outbox ADD COLUMN account TEXT NOT NULL DEFAULT ''`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		return nil, fmt.Errorf("outbox: %w", err)
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	if err != nil {
		return nil, fmt.Errorf("outbox: %w", err)
	}
	fresh := make([]byte, 6)
	if _, err = rand.Read(fresh); err != nil {
		return nil, err
	}
	if _, err = db.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES ('epoch', ?)`, hex.EncodeToString(fresh)); err != nil {
		return nil, fmt.Errorf("outbox: %w", err)
	}
	o := &Outbox{db: db, Added: make(chan struct{}, 1)}
	if err = db.QueryRow(`SELECT value FROM meta WHERE key = 'epoch'`).Scan(&o.Epoch); err != nil {
		return nil, fmt.Errorf("outbox: %w", err)
	}
	return o, nil
}

func (o *Outbox) Add(event *ChatEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	account := event.AccountID
	if event.Kind == KindAccount {
		account = ""
	}
	o.lock.Lock()
	_, err = o.db.Exec(`INSERT INTO outbox (event, account) VALUES (?, ?)`, string(data), account)
	o.lock.Unlock()
	if err != nil {
		return fmt.Errorf("outbox: %w", err)
	}
	select {
	case o.Added <- struct{}{}:
	default:
	}
	return nil
}

// notOf is the condition that leaves the held accounts' events out, and
// what it is asked with.
func notOf(hold []string) (string, []any) {
	if len(hold) == 0 {
		return "", nil
	}
	args := make([]any, len(hold))
	for i, account := range hold {
		args[i] = account
	}
	return " AND account NOT IN (?" + strings.Repeat(", ?", len(hold)-1) + ")", args
}

// Next returns up to limit of the events kept that are not of an account
// in hold, oldest first. Every one that is kept is still to be handed
// over: what was stored is forgotten, so what is left from before the
// reader's cursor is what was held back while its account was.
func (o *Outbox) Next(limit int, hold []string) ([]Queued, error) {
	o.lock.Lock()
	defer o.lock.Unlock()
	where, args := notOf(hold)
	rows, err := o.db.Query(`SELECT seq, event FROM outbox WHERE 1 = 1`+where+` ORDER BY seq LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Queued
	for rows.Next() {
		var q Queued
		var event string
		if err = rows.Scan(&q.Seq, &event); err != nil {
			return nil, err
		}
		q.Event = json.RawMessage(event)
		out = append(out, q)
	}
	return out, rows.Err()
}

// Forget drops the events up to the cursor: their reader has stored them.
// Those of an account in hold were not handed over, and are kept.
func (o *Outbox) Forget(cursor int64, hold []string) error {
	o.lock.Lock()
	defer o.lock.Unlock()
	where, args := notOf(hold)
	_, err := o.db.Exec(`DELETE FROM outbox WHERE seq <= ?`+where, append([]any{cursor}, args...)...)
	return err
}

// Drop forgets what is kept of an account that is gone: nobody will ask for it.
func (o *Outbox) Drop(account string) error {
	o.lock.Lock()
	defer o.lock.Unlock()
	_, err := o.db.Exec(`DELETE FROM outbox WHERE account = ?`, account)
	return err
}

func (o *Outbox) Close() error { return o.db.Close() }

// Cursor is a place in this outbox as its reader keeps it.
func (o *Outbox) Cursor(seq int64) string {
	return o.Epoch + "-" + strconv.FormatInt(seq, 10)
}

// Seq reads a cursor back. One that is empty, unreadable or from another
// outbox is the beginning: everything still kept is sent again, and the
// reader, which stores an event once however often it comes, loses nothing.
func (o *Outbox) Seq(cursor string) int64 {
	epoch, seq, ok := strings.Cut(cursor, "-")
	if !ok || epoch != o.Epoch {
		return 0
	}
	n, err := strconv.ParseInt(seq, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
