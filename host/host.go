// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

// Package host runs one bridgev2 network connector for the program that
// started it, which it talks to over its standard input and output and
// nothing else. It opens no listener. When its input closes (the program
// that started it is gone) it stops.
//
// The protocol is one JSON object a line.
//
//	to the host:    {"id": 1, "method": "hello", "params": {"protocol": 1}}
//	from the host:  {"id": 1, "result": {...}}   or   {"id": 1, "error": "..."}
//	from the host:  {"method": "events", "params": {"events": [...], "cursor": "..."}}
//
// Methods: hello, accounts, subscribe {since, hold}, ack {cursor}, login.flows,
// login.start {flow_id}, login.wait, login.submit {input}, login.cookies
// {cookies}, login.cancel, logout {account_id}, and where the network keeps
// drafts (hello says so) draft {account_id, chat_id, text, replaces}. After
// subscribe the host
// sends "events", one batch at a time: the next comes when the last was
// acknowledged with its cursor, and an event is kept until then.
package host

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/util/dbutil"
	_ "go.mau.fi/util/dbutil/litestream"
	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/bridgev2/commands"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

const Protocol = 1

// How many events go in one batch.
const batch = 200

//go:embed bridge.yaml
var bridgeYAML []byte

type Options struct {
	Network bridgev2.NetworkConnector
	// YAML laid over the connector's own example config.
	NetworkConfig string
	// YAML laid over the host's own bridge.yaml: what a network needs
	// different of the bridge itself (how much history is read). Optional.
	BridgeConfig string
	// Says of a chat that it is left out: nothing of it is passed on, and a
	// chat event of type "left_out" tells the reader to drop what it holds
	// of it. Optional: a network with nothing to leave out gives none.
	LeaveOut func(portal *bridgev2.Portal) bool
	// Puts text in the message box of a chat at the network, unsent, for a
	// network that keeps drafts there (Telegram does, for every device of
	// the account). It leaves a draft that is someone's own: one that is
	// neither empty, nor the text, nor one of `replaces`, which are what the
	// reader put there before; then it answers false. Optional: without it
	// the host has no "draft" method, and hello says so.
	Draft func(ctx context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal, text string, replaces []string) (bool, error)
	// Where the sessions and the outbox are kept. Created private to the user.
	StateDir string
	Version  string
	In       io.Reader
	Out      io.Writer
	Log      io.Writer
}

type Host struct {
	opts    Options
	br      *bridgev2.Bridge
	matrix  *Matrix
	out     *Outbox
	log     zerolog.Logger
	write   sync.Mutex
	encoder *json.Encoder

	loginLock sync.Mutex
	login     bridgev2.LoginProcess

	pumpLock sync.Mutex
	stopPump context.CancelFunc
	acks     chan int64
}

type request struct {
	ID     *int64          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// Run is the whole program: it returns the exit code.
func Run(opts Options) int {
	// What goes wrong, and no more: the bridge's ordinary log names chats
	// and people, and it ends up in the log of whoever started the host.
	log := zerolog.New(opts.Log).With().Timestamp().Logger().Level(zerolog.WarnLevel)
	if level, err := zerolog.ParseLevel(os.Getenv("MEAREM_BRIDGE_LOG")); err == nil && os.Getenv("MEAREM_BRIDGE_LOG") != "" {
		log = log.Level(level)
	}
	h := &Host{opts: opts, log: log, encoder: json.NewEncoder(opts.Out), acks: make(chan int64, 1)}
	ctx := log.WithContext(context.Background())
	if err := h.start(ctx); err != nil {
		log.Err(err).Msg("The bridge did not start")
		return 1
	}
	h.serve(ctx)
	h.br.StopWithTimeout(5 * time.Second)
	_ = h.out.Close()
	return 0
}

func (h *Host) start(ctx context.Context) error {
	if err := os.MkdirAll(h.opts.StateDir, 0o700); err != nil {
		return err
	}
	var cfg bridgeconfig.Config
	if err := yaml.Unmarshal(bridgeYAML, &cfg); err != nil {
		return fmt.Errorf("bridge config: %w", err)
	}
	if err := yaml.Unmarshal([]byte(h.opts.BridgeConfig), &cfg); err != nil {
		return fmt.Errorf("bridge config: %w", err)
	}
	cfg.Bridge.Backfill = cfg.Backfill

	network := h.opts.Network
	example, data, _ := network.GetConfig()
	if data != nil {
		if err := yaml.Unmarshal([]byte(example), data); err != nil {
			return fmt.Errorf("network config: %w", err)
		}
		if err := yaml.Unmarshal([]byte(h.opts.NetworkConfig), data); err != nil {
			return fmt.Errorf("network config: %w", err)
		}
	}
	name := network.GetName()

	var err error
	if h.out, err = OpenOutbox(filepath.Join(h.opts.StateDir, "outbox.db")); err != nil {
		return err
	}
	db, err := dbutil.NewFromConfig("mearem-bridge", dbutil.Config{PoolConfig: dbutil.PoolConfig{
		Type: "sqlite3-fk-wal", URI: "file:" + filepath.Join(h.opts.StateDir, name.NetworkID+".db") + "?_txlock=immediate",
		MaxOpenConns: 1, MaxIdleConns: 1,
	}}, dbutil.ZeroLogger(h.log.With().Str("db", "main").Logger()))
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}

	h.matrix = &Matrix{network: name.NetworkID, display: name.DisplayName, out: h.out, log: h.log,
		leaveOut: h.opts.LeaveOut}
	// The connectors add their commands to bridgev2's own processor and
	// accept no other. Nothing can reach it: there is no room to write in.
	h.br = bridgev2.NewBridge("", db, h.log, &cfg.Bridge, h.matrix, network, commands.NewProcessor)
	// Media stays where it is: nothing is downloaded to be "uploaded to
	// Matrix", and a person's avatar is never asked for.
	if direct, ok := network.(bridgev2.DirectMediableNetwork); ok {
		direct.SetUseDirectMedia()
	}
	if err = h.br.StartConnectors(ctx); err != nil {
		return err
	}
	// Before any new login, and never after one: a login leaves its client
	// connected, and connecting it again stops it reading history.
	if err = h.br.StartLogins(ctx); err != nil {
		return err
	}
	// A chat that was read before it was left out is said to be left out
	// now, so that the reader drops it. Said again at each start: it costs
	// a line a chat, and the reader may have missed the first.
	h.matrix.sayLeftOut(ctx)
	return nil
}

func (h *Host) send(message any) {
	h.write.Lock()
	defer h.write.Unlock()
	if err := h.encoder.Encode(message); err != nil {
		h.log.Err(err).Msg("Could not write to the output")
	}
}

func (h *Host) serve(ctx context.Context) {
	reader := bufio.NewReaderSize(h.opts.In, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var req request
			if json.Unmarshal(line, &req) != nil || req.Method == "" {
				h.log.Warn().Msg("A line of input was not a request")
			} else {
				go h.answer(ctx, &req)
			}
		}
		if err != nil {
			return
		}
	}
}

func (h *Host) answer(ctx context.Context, req *request) {
	result, err := h.handle(ctx, req)
	if req.ID == nil {
		return
	}
	if err != nil {
		h.send(map[string]any{"id": *req.ID, "error": said(err)})
	} else {
		h.send(map[string]any{"id": *req.ID, "result": result})
	}
}

// said is what went wrong, as its reader shows it to a person: what a
// connector says of a refusal ("Invalid phone code"), without the code it
// files it under ("FI.MAU.TELEGRAM.PHONE_CODE_INVALID: ").
func said(err error) string {
	var refusal bridgev2.RespError
	if errors.As(err, &refusal) {
		if refusal.Err != "" {
			return refusal.Err
		}
		if refusal.ErrCode != "" {
			return refusal.ErrCode
		}
	}
	return err.Error()
}

func (h *Host) handle(ctx context.Context, req *request) (any, error) {
	params := func(into any) error {
		if len(req.Params) == 0 {
			return nil
		}
		return json.Unmarshal(req.Params, into)
	}
	switch req.Method {
	case "hello":
		var p struct {
			Protocol int `json:"protocol"`
		}
		if err := params(&p); err != nil {
			return nil, err
		}
		if p.Protocol != Protocol {
			return nil, fmt.Errorf("this host speaks protocol %d, not %d", Protocol, p.Protocol)
		}
		name := h.opts.Network.GetName()
		return map[string]any{"protocol": Protocol, "network": name.NetworkID, "name": name.DisplayName,
			"version": h.opts.Version, "drafts": h.opts.Draft != nil}, nil
	case "accounts":
		return h.accounts(), nil
	case "subscribe":
		var p struct {
			Since string `json:"since"`
			// The accounts whose chats and messages are not to be sent for
			// now: they are kept, and sent once a later subscribe leaves
			// the account out of this.
			Hold []string `json:"hold"`
		}
		if err := params(&p); err != nil {
			return nil, err
		}
		h.subscribe(h.out.Seq(p.Since), p.Hold)
		return map[string]any{}, nil
	case "ack":
		var p struct {
			Cursor string `json:"cursor"`
		}
		if err := params(&p); err != nil {
			return nil, err
		}
		select {
		case h.acks <- h.out.Seq(p.Cursor):
		default:
		}
		return map[string]any{}, nil
	case "login.flows":
		return h.opts.Network.GetLoginFlows(), nil
	case "login.start", "login.wait", "login.submit", "login.cookies", "login.cancel":
		return h.loginStep(ctx, req.Method, req.Params)
	case "logout":
		var p struct {
			AccountID string `json:"account_id"`
		}
		if err := params(&p); err != nil {
			return nil, err
		}
		for _, login := range h.br.GetAllCachedUserLogins() {
			if h.matrix.accountID(login.ID) == p.AccountID {
				// Tells the network too: the linked device is removed there.
				login.Logout(ctx)
				// What was kept of it for a reader that held it back is nobody's now.
				if err := h.out.Drop(p.AccountID); err != nil {
					h.log.Err(err).Msg("Could not drop what was kept of the account")
				}
				return map[string]any{}, nil
			}
		}
		return nil, fmt.Errorf("no account %q", p.AccountID)
	case "draft":
		var p struct {
			AccountID string   `json:"account_id"`
			ChatID    string   `json:"chat_id"`
			Text      string   `json:"text"`
			Replaces  []string `json:"replaces"`
		}
		if err := params(&p); err != nil {
			return nil, err
		}
		saved, err := h.draft(ctx, p.AccountID, p.ChatID, p.Text, p.Replaces)
		if err != nil {
			return nil, err
		}
		return map[string]any{"saved": saved}, nil
	}
	return nil, fmt.Errorf("no method %q", req.Method)
}

// draft puts text in a chat's message box at the network, unsent: false if
// a draft that is its owner's own was there, and was left. Nothing here
// sends: what is done with a draft is done in the network's own app.
func (h *Host) draft(ctx context.Context, accountID, chatID, text string, replaces []string) (bool, error) {
	if h.opts.Draft == nil {
		return false, fmt.Errorf("%s keeps no drafts to put one in", h.opts.Network.GetName().DisplayName)
	}
	if strings.TrimSpace(text) == "" {
		return false, errors.New("a draft has text")
	}
	native, ok := strings.CutPrefix(chatID, accountID+":")
	if !ok || native == "" {
		return false, fmt.Errorf("chat %q is not one of account %q", chatID, accountID)
	}
	for _, login := range h.br.GetAllCachedUserLogins() {
		if h.matrix.accountID(login.ID) != accountID {
			continue
		}
		// A chat is the account's own where the bridge keeps each account's
		// apart, and anybody's where it does not.
		for _, receiver := range []networkid.UserLoginID{login.ID, ""} {
			portal, err := h.br.GetExistingPortalByKey(ctx, networkid.PortalKey{ID: networkid.PortalID(native), Receiver: receiver})
			if err != nil {
				return false, err
			}
			if portal == nil {
				continue
			}
			if h.matrix.leftOut(portal) {
				break
			}
			return h.opts.Draft(ctx, login, portal, text, replaces)
		}
		return false, fmt.Errorf("no chat %q", chatID)
	}
	return false, fmt.Errorf("no account %q", accountID)
}

func (h *Host) accounts() []map[string]any {
	out := []map[string]any{}
	for _, login := range h.br.GetAllCachedUserLogins() {
		name := login.RemoteProfile.Name
		if name == "" {
			name = login.RemoteName
		}
		state := ""
		if login.BridgeState != nil {
			state = strings.ToLower(string(login.BridgeState.GetPrev().StateEvent))
		}
		out = append(out, map[string]any{"account_id": h.matrix.accountID(login.ID), "user_name": name, "status": state})
	}
	return out
}

// -- logging in --------------------------------------------------------------------

func (h *Host) loginStep(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	h.loginLock.Lock()
	defer h.loginLock.Unlock()
	var step *bridgev2.LoginStep
	var err error
	if method == "login.start" {
		var p struct {
			FlowID string `json:"flow_id"`
		}
		if len(raw) > 0 {
			if err = json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
		}
		if h.login != nil {
			h.login.Cancel()
			h.login = nil
		}
		user, err := h.br.GetUserByMXID(ctx, Owner)
		if err != nil {
			return nil, err
		}
		if h.login, err = h.opts.Network.CreateLogin(ctx, user, p.FlowID); err != nil {
			h.login = nil
			return nil, err
		}
		step, err = h.login.Start(ctx)
		return h.afterStep(step, err)
	}
	if h.login == nil {
		return nil, errors.New("no login is under way")
	}
	switch method {
	case "login.cancel":
		h.login.Cancel()
		h.login = nil
		return map[string]any{}, nil
	case "login.wait":
		process, ok := h.login.(bridgev2.LoginProcessDisplayAndWait)
		if !ok {
			return nil, errors.New("this login has nothing to wait for")
		}
		step, err = process.Wait(ctx)
	case "login.submit":
		var p struct {
			Input map[string]string `json:"input"`
		}
		if err = json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		process, ok := h.login.(bridgev2.LoginProcessUserInput)
		if !ok {
			return nil, errors.New("this login takes no input")
		}
		step, err = process.SubmitUserInput(ctx, p.Input)
	case "login.cookies":
		var p struct {
			Cookies map[string]string `json:"cookies"`
		}
		if err = json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		process, ok := h.login.(bridgev2.LoginProcessCookies)
		if !ok {
			return nil, errors.New("this login takes no cookies")
		}
		step, err = process.SubmitCookies(ctx, p.Cookies)
	}
	return h.afterStep(step, err)
}

func (h *Host) afterStep(step *bridgev2.LoginStep, err error) (any, error) {
	if err != nil {
		if h.login != nil {
			h.login.Cancel()
			h.login = nil
		}
		return nil, err
	}
	if step.Type == bridgev2.LoginStepTypeComplete {
		h.login = nil
	}
	return step, nil
}

// -- handing the events over ---------------------------------------------------------

func (h *Host) subscribe(since int64, hold []string) {
	h.pumpLock.Lock()
	defer h.pumpLock.Unlock()
	if h.stopPump != nil {
		h.stopPump()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.stopPump = cancel
	select { // an acknowledgement meant for the last subscription
	case <-h.acks:
	default:
	}
	go h.pump(ctx, since, hold)
}

func (h *Host) pump(ctx context.Context, cursor int64, hold []string) {
	if err := h.out.Forget(cursor, hold); err != nil {
		h.log.Err(err).Msg("Could not drop the events already stored")
	}
	for {
		queued, err := h.out.Next(batch, hold)
		if err != nil {
			h.log.Err(err).Msg("Could not read the outbox")
			queued = nil
		}
		if len(queued) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-h.out.Added:
			case <-time.After(30 * time.Second):
			}
			continue
		}
		events := make([]json.RawMessage, len(queued))
		for i, q := range queued {
			events[i] = q.Event
		}
		last := queued[len(queued)-1].Seq
		h.send(map[string]any{"method": "events", "params": map[string]any{
			// The cursor never goes back: a batch of what was held back is
			// from before it, and is said to be as far as the reader is.
			"events": events, "cursor": h.out.Cursor(max(cursor, last))}})
		for acked := int64(-1); acked < last; {
			select {
			case <-ctx.Done():
				return
			case acked = <-h.acks:
			}
		}
		// What was held back while its account was comes from before the
		// cursor: the cursor never goes back for it.
		cursor = max(cursor, last)
		if err = h.out.Forget(last, hold); err != nil {
			h.log.Err(err).Msg("Could not drop the events already stored")
		}
	}
}
