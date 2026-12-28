// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or (at your
// option) any later version. See the LICENSE file.

package host

// ChatEvent is what the host hands to whoever started it: one account, chat,
// message, edit or delete, under ids that name the network and the account.
// The fields are those of mearem's own event model, which stores them.
type ChatEvent struct {
	Kind      string `json:"kind"`
	Source    string `json:"source,omitempty"` // named by the reader, which knows what it calls this host
	AccountID string `json:"account_id"`
	Network   string `json:"network"`

	// account
	UserName string `json:"user_name,omitempty"`
	// What the network knows the account by, where it has such a thing: its
	// username with an "@" before it, or else its phone number.
	Handle string `json:"handle,omitempty"`
	Status string `json:"status,omitempty"`

	// chat, and every kind below it
	ChatID       string     `json:"chat_id,omitempty"`
	NativeID     string     `json:"native_id,omitempty"`
	Title        string     `json:"title,omitempty"`
	Type         string     `json:"type,omitempty"`
	Participants []Identity `json:"participants,omitempty"`

	// message, edit, delete
	MessageID   string    `json:"message_id,omitempty"`
	Sender      *Identity `json:"sender,omitempty"`
	IsSender    bool      `json:"is_sender,omitempty"`
	Date        int64     `json:"date,omitempty"`
	MessageType string    `json:"message_type,omitempty"`
	Text        string    `json:"text,omitempty"`
	Attachments []string  `json:"attachments,omitempty"`
}

// Identity is someone in a chat, as the network knows them.
type Identity struct {
	UserID   string `json:"user_id"`
	Name     string `json:"name,omitempty"`
	Username string `json:"username,omitempty"`
	Phone    string `json:"phone,omitempty"`
	Email    string `json:"email,omitempty"`
	IsSelf   bool   `json:"is_self,omitempty"`
	IsBot    bool   `json:"is_bot,omitempty"`
}

const (
	KindAccount = "account"
	KindChat    = "chat"
	KindMessage = "message"
	KindEdit    = "edit"
	KindDelete  = "delete"
)
