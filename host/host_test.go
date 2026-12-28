// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package host

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"maunium.net/go/mautrix/bridgev2"

	"maunium.net/go/mautrix/bridgev2/status"
	"maunium.net/go/mautrix/event"
)

func TestWords(t *testing.T) {
	for _, c := range []struct {
		content     event.MessageEventContent
		kind, text  string
		attachments []string
	}{
		{event.MessageEventContent{MsgType: event.MsgText, Body: "hello"}, "TEXT", "hello", nil},
		{event.MessageEventContent{MsgType: event.MsgNotice, Body: "Missed call"}, "NOTICE", "Missed call", nil},
		// A picture with no caption says nothing; its name is what it carries.
		{event.MessageEventContent{MsgType: event.MsgImage, Body: "beach.jpg"}, "IMAGE", "", []string{"beach.jpg"}},
		{event.MessageEventContent{MsgType: event.MsgImage, Body: "beach.jpg", FileName: "beach.jpg"}, "IMAGE", "", []string{"beach.jpg"}},
		{event.MessageEventContent{MsgType: event.MsgFile, Body: "the contract", FileName: "c.pdf"}, "FILE", "the contract", []string{"c.pdf"}},
		{event.MessageEventContent{MsgType: event.MsgAudio}, "AUDIO", "", []string{"audio"}},
		{event.MessageEventContent{MsgType: event.MsgLocation, Body: "Pier 39"}, "LOCATION", "Pier 39", nil},
		{event.MessageEventContent{MsgType: "m.something.new", Body: "words"}, "TEXT", "words", nil},
	} {
		kind, text, attachments := words(&c.content)
		if kind != c.kind || text != c.text || len(attachments) != len(c.attachments) ||
			(len(attachments) == 1 && attachments[0] != c.attachments[0]) {
			t.Errorf("%+v: got %q %q %v", c.content, kind, text, attachments)
		}
	}
}

func TestOutboxKeepsAnEventUntilItIsStored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outbox.db")
	out, err := OpenOutbox(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		if err = out.Add(&ChatEvent{Kind: KindMessage, MessageID: id}); err != nil {
			t.Fatal(err)
		}
	}
	queued, _ := out.Next(2, nil)
	if len(queued) != 2 || queued[0].Seq >= queued[1].Seq {
		t.Fatalf("first batch: %+v", queued)
	}
	cursor := out.Cursor(queued[1].Seq)
	if out.Seq(cursor) != queued[1].Seq {
		t.Fatalf("cursor %q does not read back", cursor)
	}
	// Stored up to the cursor: those go, the third stays, across a restart.
	if err = out.Forget(out.Seq(cursor), nil); err != nil {
		t.Fatal(err)
	}
	epoch := out.Epoch
	out.Close()
	if out, err = OpenOutbox(path); err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if out.Epoch != epoch {
		t.Fatal("the outbox changed its name across a restart")
	}
	if rest, _ := out.Next(10, nil); len(rest) != 1 {
		t.Fatalf("after the cursor: %+v", rest)
	}
	// A cursor that is empty, broken or another outbox's is the beginning.
	for _, strange := range []string{"", "12", "other-2", epoch + "-x", epoch + "--4"} {
		if out.Seq(strange) != 0 {
			t.Errorf("cursor %q read as %d", strange, out.Seq(strange))
		}
	}
	if all, _ := out.Next(10, nil); len(all) != 1 {
		t.Fatalf("from the beginning: %+v", all)
	}
}

func TestGhostIDsSurviveTheirDisguise(t *testing.T) {
	m := &Matrix{}
	for _, userID := range []string{"14155550111", "lid-201670206197871", "Ann.Lee_1", "urn:li:member:42"} {
		back, ok := m.ParseGhostMXID(m.FormatGhostMXID(networkidUser(userID)))
		if !ok || string(back) != userID {
			t.Errorf("%q came back as %q (%v)", userID, back, ok)
		}
	}
	if _, ok := m.ParseGhostMXID(Owner); ok {
		t.Error("the owner is nobody's ghost")
	}
}

func TestAnAccountsStatusSaysWhatMendsIt(t *testing.T) {
	for want, state := range map[string]status.BridgeState{
		"connected":       {StateEvent: status.StateConnected},
		"bad_credentials": {StateEvent: status.StateBadCredentials, Error: "wa-logged-out"},
		"client_outdated": {StateEvent: status.StateBadCredentials, Error: "wa-client-outdated"},
	} {
		if got := accountStatus(&state); got != want {
			t.Errorf("%+v: got %q, want %q", state, got, want)
		}
	}
}

func TestWhatWentWrongIsSaidWithoutTheCodeItIsFiledUnder(t *testing.T) {
	refusal := bridgev2.RespError{ErrCode: "FI.MAU.TELEGRAM.PHONE_CODE_INVALID", Err: "Invalid phone code"}
	for _, c := range []struct {
		err  error
		said string
	}{
		{refusal, "Invalid phone code"},
		{fmt.Errorf("failed to submit code: %w", refusal), "Invalid phone code"},
		// A refusal with nothing to say for itself is still named.
		{bridgev2.RespError{ErrCode: "M_UNKNOWN"}, "M_UNKNOWN"},
		{errors.New("no login is under way"), "no login is under way"},
	} {
		if got := said(c.err); got != c.said {
			t.Errorf("%v: said %q, not %q", c.err, got, c.said)
		}
	}
}

// What is read of an account its reader holds back is kept, however far the
// reader goes on with the others, and is handed over once it is held no
// longer. What an account says of itself is never held.
func TestAnAccountHeldBackIsKeptUntilItIsTaken(t *testing.T) {
	out, err := OpenOutbox(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	add := func(kind, account, id string) {
		t.Helper()
		if err := out.Add(&ChatEvent{Kind: kind, AccountID: account, MessageID: id}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(queued []Queued) (ids []string) {
		for _, q := range queued {
			var evt ChatEvent
			if err := json.Unmarshal(q.Event, &evt); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, evt.Kind+":"+evt.AccountID+":"+evt.MessageID)
		}
		return ids
	}
	add(KindAccount, "x:1", "")
	add(KindAccount, "x:2", "")
	add(KindMessage, "x:1", "a")
	add(KindMessage, "x:2", "b")
	add(KindMessage, "x:1", "c")
	add(KindMessage, "x:2", "d")

	hold := []string{"x:2"}
	first, _ := out.Next(10, hold)
	if got := ids(first); !slices.Equal(got, []string{"account:x:1:", "account:x:2:", "message:x:1:a", "message:x:1:c"}) {
		t.Fatalf("with x:2 held: %v", got)
	}
	// Stored: those go, and what is held stays though the cursor is past it.
	last := first[len(first)-1].Seq
	if err = out.Forget(last, hold); err != nil {
		t.Fatal(err)
	}
	if rest, _ := out.Next(10, hold); len(rest) != 0 {
		t.Fatalf("after storing, still to send: %v", ids(rest))
	}
	add(KindMessage, "x:1", "e")
	// Held no longer: what was kept comes first, from before the cursor, then what is new.
	if got, _ := out.Next(10, nil); !slices.Equal(ids(got), []string{"message:x:2:b", "message:x:2:d", "message:x:1:e"}) {
		t.Fatalf("once x:2 is taken: %v", ids(got))
	}
	// An account that is gone leaves nothing behind for anyone.
	if err = out.Drop("x:2"); err != nil {
		t.Fatal(err)
	}
	if got, _ := out.Next(10, nil); !slices.Equal(ids(got), []string{"message:x:1:e"}) {
		t.Fatalf("after x:2 was dropped: %v", ids(got))
	}
	// Several held at once, and none of them.
	add(KindMessage, "x:3", "f")
	if got, _ := out.Next(10, []string{"x:1", "x:3"}); len(got) != 0 {
		t.Fatalf("with both held: %v", ids(got))
	}
}

// An outbox from before events named their account is opened as it is: what
// it kept belongs to no account, and is handed over.
func TestAnOutboxFromBeforeAccountsWereNamedIsStillRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outbox.db")
	db, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TABLE outbox (seq INTEGER PRIMARY KEY AUTOINCREMENT, event TEXT NOT NULL);
		INSERT INTO outbox (event) VALUES ('{"kind":"message","account_id":"x:1","message_id":"old"}')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 { // and opened again, the column is there already
		out, err := OpenOutbox(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := out.Next(10, []string{"x:1"}); len(got) != 1 {
			t.Fatalf("what an older outbox kept: %v", got)
		}
		out.Close()
	}
}

// A group nobody named is called by who is in it.
func TestAGroupWithNoNameIsCalledByWhoIsInIt(t *testing.T) {
	for want, others := range map[string][]string{
		"":                             {},
		"Ann Lee":                      {"Ann Lee"},
		"Ann Lee and Bob Wu":           {"Ann Lee", "Bob Wu"},
		"Ann Lee, Bob Wu and Cy Diaz":  {"Ann Lee", " Bob Wu ", "", "Cy Diaz"},
		"Ann Lee, Bob Wu and 2 others": {"Ann Lee", "Bob Wu", "Cy Diaz", "Di Ek"},
		"Ann Lee, Bob Wu and 9 others": {"Ann Lee", "Bob Wu", "c", "d", "e", "f", "g", "h", "i", "j", "k"},
	} {
		if got := titleOf(others); got != want {
			t.Errorf("%v is called %q, not %q", others, got, want)
		}
	}
}
