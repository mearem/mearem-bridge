// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package host

import (
	"errors"
	"fmt"
	"path/filepath"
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
	queued, _ := out.After(0, 2)
	if len(queued) != 2 || queued[0].Seq >= queued[1].Seq {
		t.Fatalf("first batch: %+v", queued)
	}
	cursor := out.Cursor(queued[1].Seq)
	if out.Seq(cursor) != queued[1].Seq {
		t.Fatalf("cursor %q does not read back", cursor)
	}
	// Stored up to the cursor: those go, the third stays, across a restart.
	if err = out.Forget(out.Seq(cursor)); err != nil {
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
	if rest, _ := out.After(out.Seq(cursor), 10); len(rest) != 1 {
		t.Fatalf("after the cursor: %+v", rest)
	}
	// A cursor that is empty, broken or another outbox's is the beginning.
	for _, strange := range []string{"", "12", "other-2", epoch + "-x", epoch + "--4"} {
		if out.Seq(strange) != 0 {
			t.Errorf("cursor %q read as %d", strange, out.Seq(strange))
		}
	}
	if all, _ := out.After(out.Seq("other-2"), 10); len(all) != 1 {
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
