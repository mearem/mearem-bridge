// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package main

import (
	"context"
	"strings"
	"testing"

	"go.mau.fi/mautrix-telegram/pkg/connector"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
)

// Telegram, as far as a draft goes: what is in the chat's message box, and
// what was saved to it.
type box struct {
	there tg.DraftMessageClass
	saved []string
}

func (b *box) MessagesGetPeerDialogs(_ context.Context, peers []tg.InputDialogPeerClass) (*tg.MessagesPeerDialogs, error) {
	dialog := &tg.Dialog{}
	if b.there != nil {
		dialog.SetDraft(b.there)
	}
	return &tg.MessagesPeerDialogs{Dialogs: []tg.DialogClass{dialog}}, nil
}

func (b *box) MessagesSaveDraft(_ context.Context, request *tg.MessagesSaveDraftRequest) (bool, error) {
	b.saved = append(b.saved, request.Message)
	return true, nil
}

// A draft goes into a message box that is empty, or that holds what was put
// there from here before; a draft its owner wrote is left as it is.
func TestADraftIsSavedUnlessItsOwnersOwnIsThere(t *testing.T) {
	peer := &tg.InputPeerUser{UserID: 7}
	for _, c := range []struct {
		name     string
		there    tg.DraftMessageClass
		replaces []string
		saved    bool
		requests int
	}{
		{"an empty box", nil, nil, true, 1},
		{"one that was cleared", &tg.DraftMessageEmpty{}, nil, true, 1},
		{"one with only spaces", &tg.DraftMessage{Message: "  "}, nil, true, 1},
		{"its owner's words", &tg.DraftMessage{Message: "I was going to say"}, nil, false, 0},
		{"its owner's words, though others were put there once", &tg.DraftMessage{Message: "I was going to say"},
			[]string{"See you at six."}, false, 0},
		{"what was put there before", &tg.DraftMessage{Message: "See you at six."}, []string{" See you at six.\n"}, true, 1},
		{"the same text already", &tg.DraftMessage{Message: "See you at seven."}, nil, true, 0},
		{"a file waiting to be sent", &tg.DraftMessage{Media: &tg.InputMediaEmpty{}}, nil, false, 0},
	} {
		telegram := &box{there: c.there}
		saved, err := saveDraft(context.Background(), telegram, peer, " See you at seven. ", c.replaces)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if saved != c.saved || len(telegram.saved) != c.requests {
			t.Errorf("%s: saved %v with %d requests, not %v with %d", c.name, saved, len(telegram.saved), c.saved, c.requests)
		}
		if c.requests == 1 && telegram.saved[0] != "See you at seven." {
			t.Errorf("%s: saved %q", c.name, telegram.saved[0])
		}
	}
	if _, err := saveDraft(context.Background(), &box{}, peer, " \n", nil); err == nil {
		t.Error("a draft of nothing was taken")
	}
}

// The connector keeps its connection to itself, and the draft is saved
// through it: this fails the day an update of the connector moves it, in
// place of every draft failing in someone's hands. An account that is not
// connected is said to be that.
func TestTheConnectionIsWhereTheConnectorKeepsIt(t *testing.T) {
	_, err := apiOf(&connector.TelegramClient{})
	if err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("an account with no connection: %v", err)
	}
}
