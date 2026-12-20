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
	o.lock.Lock()
	_, err = o.db.Exec(`INSERT INTO outbox (event) VALUES (?)`, string(data))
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

// After returns up to limit events later than the cursor, oldest first.
func (o *Outbox) After(cursor int64, limit int) ([]Queued, error) {
	o.lock.Lock()
	defer o.lock.Unlock()
	rows, err := o.db.Query(`SELECT seq, event FROM outbox WHERE seq > ? ORDER BY seq LIMIT ?`, cursor, limit)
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
func (o *Outbox) Forget(cursor int64) error {
	o.lock.Lock()
	defer o.lock.Unlock()
	_, err := o.db.Exec(`DELETE FROM outbox WHERE seq <= ?`, cursor)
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
