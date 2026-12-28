// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

// mearem-bridge-x reads one's own direct messages on X (Twitter) as a
// signed-in browser does, for the program that started it. Usage:
//
//	mearem-bridge-x <state directory>
//
// X has no linked devices. The account is signed in to at x.com in a
// browser, and that browser's session cookies are handed over once, with
// login.cookies. X then asks for the passcode of the account's Chat, which
// is what its encrypted conversations are read with: the keys are kept by X
// under that passcode and are recovered with it, once. The session ends when
// X ends it.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.mau.fi/mautrix-twitter/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"

	"github.com/mearem/mearem-bridge/host"
)

// Set at build time with -X.
var Version = "dev"

// Laid over the connector's example config.
const config = `
# A person is called what they call themselves, with nothing after it.
displayname_template: "{{ .DisplayName }}"
# The network is called X.
x: true
# Every conversation of the inbox is read, not only the twenty latest of
# those X keeps the old way. Upstream reads no further, for a Matrix
# client's room list; an index wants the conversations themselves.
conversation_sync_limit: -1
`

// The steps that ask for a passcode to be made up, by the connector's names
// for what they say.
var makesPasscode = map[string]bool{
	"mautrix-twitter:login.step.pin.setup.instructions":       true,
	"mautrix-twitter:login.step.pin.setup.error.instructions": true,
}

var errNoPasscode = errors.New("this X account has no passcode for Chat yet. " +
	"Open Chat at x.com, choose a passcode there, then connect again")

// reader is the connector, with one thing taken out of its sign-in.
type reader struct {
	*connector.TwitterConnector
}

func (r *reader) CreateLogin(ctx context.Context, user *bridgev2.User, flowID string) (bridgev2.LoginProcess, error) {
	process, err := r.TwitterConnector.CreateLogin(ctx, user, flowID)
	if err != nil {
		return nil, err
	}
	login, ok := process.(*connector.TwitterLogin)
	if !ok {
		return nil, fmt.Errorf("the connector's sign-in is a %T", process)
	}
	return &signIn{login}, nil
}

// signIn is the connector's sign-in, less the step that makes a passcode.
//
// An account that never opened Chat at X has no passcode, and no keys. The
// connector would make both: it asks for a passcode to be chosen, makes the
// keys and registers them at X for the account. That is a change to the
// account, of a kind nothing else here makes, so it is refused, and the
// account's owner is told to choose a passcode at X first.
//
// The step is known by what the connector found when the cookies were taken.
// If X did not answer it then, the connector asks for the passcode as if
// there were one, and would make one when it is typed: that is not caught.
type signIn struct {
	*connector.TwitterLogin
}

func (s *signIn) unlessItMakesAPasscode(step *bridgev2.LoginStep, err error) (*bridgev2.LoginStep, error) {
	if err == nil && step != nil && makesPasscode[step.Instructions.Key] {
		s.TwitterLogin.Cancel()
		return nil, errNoPasscode
	}
	return step, err
}

func (s *signIn) Start(ctx context.Context) (*bridgev2.LoginStep, error) {
	return s.unlessItMakesAPasscode(s.TwitterLogin.Start(ctx))
}

func (s *signIn) SubmitCookies(ctx context.Context, cookies map[string]string) (*bridgev2.LoginStep, error) {
	return s.unlessItMakesAPasscode(s.TwitterLogin.SubmitCookies(ctx, cookies))
}

func (s *signIn) SubmitUserInput(ctx context.Context, input map[string]string) (*bridgev2.LoginStep, error) {
	return s.unlessItMakesAPasscode(s.TwitterLogin.SubmitUserInput(ctx, input))
}

func (s *signIn) Wait(ctx context.Context) (*bridgev2.LoginStep, error) {
	return s.unlessItMakesAPasscode(s.TwitterLogin.Wait(ctx))
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mearem-bridge-x <state directory>")
		os.Exit(2)
	}
	os.Exit(host.Run(host.Options{
		Network: &reader{&connector.TwitterConnector{}}, NetworkConfig: config, StateDir: os.Args[1],
		Version: Version, In: os.Stdin, Out: os.Stdout, Log: os.Stderr,
	}))
}
