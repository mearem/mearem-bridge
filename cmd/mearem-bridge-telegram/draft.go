// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unsafe"

	"go.mau.fi/mautrix-telegram/pkg/connector"
	"go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"go.mau.fi/mautrix-telegram/pkg/gotd/telegram"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
	"maunium.net/go/mautrix/bridgev2"
)

// Telegram keeps a draft for each chat with the account, not with a device:
// what is saved here waits in the chat's message box on the phone and
// everywhere else the account is signed in, unsent, until its owner sends
// it, changes it or clears it there. Nothing in this program sends.

// drafts is the two requests a draft takes, of all that Telegram's API has.
type drafts interface {
	MessagesGetPeerDialogs(ctx context.Context, peers []tg.InputDialogPeerClass) (*tg.MessagesPeerDialogs, error)
	MessagesSaveDraft(ctx context.Context, request *tg.MessagesSaveDraftRequest) (bool, error)
}

// draft is host.Options.Draft for Telegram.
func draft(ctx context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal, text string, replaces []string) (bool, error) {
	client, ok := login.Client.(*connector.TelegramClient)
	if !ok || client == nil {
		return false, errors.New("the account is not signed in to Telegram")
	}
	kind, id, topic, err := ids.ParsePortalID(portal.ID)
	if err != nil {
		return false, err
	}
	if topic != 0 {
		// A topic's draft is kept with the topic, and is read and saved
		// another way, which has not been tried against a forum.
		return false, errors.New("a topic of a forum takes no draft from here yet")
	}
	var peer tg.InputPeerClass
	switch kind {
	case ids.PeerTypeUser:
		hash, err := client.ScopedStore.GetAccessHash(ctx, ids.PeerTypeUser, id)
		if err != nil {
			return false, err
		}
		peer = &tg.InputPeerUser{UserID: id, AccessHash: hash}
	case ids.PeerTypeChat:
		peer = &tg.InputPeerChat{ChatID: id}
	case ids.PeerTypeChannel:
		hash, err := client.ScopedStore.GetAccessHash(ctx, ids.PeerTypeChannel, id)
		if err != nil {
			return false, err
		}
		peer = &tg.InputPeerChannel{ChannelID: id, AccessHash: hash}
	default:
		return false, fmt.Errorf("a %s takes no draft", kind)
	}
	api, err := apiOf(client)
	if err != nil {
		return false, err
	}
	return saveDraft(ctx, api, peer, text, replaces)
}

// saveDraft saves the text as the chat's draft unless a draft of its
// owner's own is there: one that is neither empty, nor this text, nor what
// was put there from here before.
func saveDraft(ctx context.Context, api drafts, peer tg.InputPeerClass, text string, replaces []string) (bool, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return false, errors.New("a draft has text")
	}
	there, err := draftOf(ctx, api, peer)
	if err != nil {
		return false, err
	}
	if there == text {
		return true, nil
	}
	if there != "" && !slices.ContainsFunc(replaces, func(old string) bool { return strings.TrimSpace(old) == there }) {
		return false, nil
	}
	return api.MessagesSaveDraft(ctx, &tg.MessagesSaveDraftRequest{Peer: peer, Message: text})
}

// draftOf is the text in the chat's message box now; "" for none. A draft
// that is something other than text (a file waiting to be sent) is its
// owner's own too, and is said to be there.
func draftOf(ctx context.Context, api drafts, peer tg.InputPeerClass) (string, error) {
	answer, err := api.MessagesGetPeerDialogs(ctx, []tg.InputDialogPeerClass{&tg.InputDialogPeer{Peer: peer}})
	if err != nil {
		return "", err
	}
	for _, each := range answer.GetDialogs() {
		dialog, ok := each.(*tg.Dialog)
		if !ok {
			continue
		}
		kept, ok := dialog.GetDraft()
		if !ok {
			continue
		}
		message, ok := kept.(*tg.DraftMessage)
		if !ok {
			continue // tg.DraftMessageEmpty: one that was cleared
		}
		if words := strings.TrimSpace(message.Message); words != "" {
			return words, nil
		}
		if message.Media != nil {
			return "\x00", nil
		}
	}
	return "", nil
}

// apiOf is the connection the connector holds for an account. The connector
// keeps it to itself and offers nothing that saves a draft, so it is read
// from where the connector keeps it; a test says so the day that moves.
func apiOf(client *connector.TelegramClient) (drafts, error) {
	field := reflect.ValueOf(client).Elem().FieldByName("client")
	if !field.IsValid() || field.Type() != reflect.TypeFor[*telegram.Client]() {
		return nil, errors.New("this build cannot reach Telegram's drafts")
	}
	held := *(**telegram.Client)(unsafe.Pointer(field.UnsafeAddr()))
	if held == nil {
		return nil, errors.New("the account is not connected to Telegram")
	}
	return held.API(), nil
}
