// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package host

// What the host makes of a bridge's chats and messages, end to end: a
// network that is not there hands bridgev2 the events a real one would, and
// what comes out of the outbox is compared, whole, with what its reader is
// promised. bridgev2 itself is the real one, at the version in go.mod, so a
// newer one that calls the Matrix side differently fails here and not in
// somebody's index.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/util/configupgrade"
	"go.mau.fi/util/ptr"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/simplevent"
	"maunium.net/go/mautrix/bridgev2/status"
	"maunium.net/go/mautrix/event"
)

const (
	me      = networkid.UserID("14155550100")
	ann     = networkid.UserID("lid-201")
	bo      = networkid.UserID("lid-202")
	account = "whatsapp:14155550100"
)

// A network that is not there: it knows two people and two chats.
type fakeNetwork struct{}

var people = map[networkid.UserID]*bridgev2.UserInfo{
	me:  {Name: ptr.Ptr("Me"), Identifiers: []string{"tel:+14155550100"}},
	ann: {Name: ptr.Ptr("Ann Lee"), Identifiers: []string{"tel:+14155550111"}},
	// Someone in a group who is nobody's contact: the network gives no number.
	bo: {Name: ptr.Ptr("Bo")},
}

var chats = map[networkid.PortalID]*bridgev2.ChatInfo{
	"201@lid": {
		Type: ptr.Ptr(database.RoomTypeDM),
		Members: &bridgev2.ChatMemberList{IsFull: true, OtherUserID: ann, Members: []bridgev2.ChatMember{
			{EventSender: bridgev2.EventSender{Sender: ann}},
			{EventSender: bridgev2.EventSender{IsFromMe: true, Sender: me}},
		}},
	},
	"120363@g.us": {
		Name: ptr.Ptr("Hiking club"),
		Type: ptr.Ptr(database.RoomTypeDefault),
		Members: &bridgev2.ChatMemberList{IsFull: true, Members: []bridgev2.ChatMember{
			{EventSender: bridgev2.EventSender{Sender: ann}},
			{EventSender: bridgev2.EventSender{Sender: bo}},
			{EventSender: bridgev2.EventSender{IsFromMe: true, Sender: me}},
		}},
	},
	// A group nobody named, as LinkedIn's and Instagram's mostly are.
	"120364@g.us": {
		Type: ptr.Ptr(database.RoomTypeDefault),
		Members: &bridgev2.ChatMemberList{IsFull: true, Members: []bridgev2.ChatMember{
			{EventSender: bridgev2.EventSender{Sender: ann}},
			{EventSender: bridgev2.EventSender{Sender: bo}},
			{EventSender: bridgev2.EventSender{IsFromMe: true, Sender: me}},
		}},
	},
}

func (fakeNetwork) Init(*bridgev2.Bridge)       {}
func (fakeNetwork) Start(context.Context) error { return nil }
func (fakeNetwork) GetName() bridgev2.BridgeName {
	return bridgev2.BridgeName{DisplayName: "WhatsApp", NetworkID: "whatsapp", DefaultCommandPrefix: "!wa"}
}
func (fakeNetwork) GetDBMetaTypes() database.MetaTypes { return database.MetaTypes{} }
func (fakeNetwork) GetCapabilities() *bridgev2.NetworkGeneralCapabilities {
	return &bridgev2.NetworkGeneralCapabilities{DisappearingMessages: true}
}
func (fakeNetwork) GetConfig() (string, any, configupgrade.Upgrader) { return "", nil, nil }
func (fakeNetwork) LoadUserLogin(ctx context.Context, login *bridgev2.UserLogin) error {
	login.Client = &fakeClient{login: login}
	return nil
}
func (fakeNetwork) GetLoginFlows() []bridgev2.LoginFlow { return nil }
func (fakeNetwork) CreateLogin(context.Context, *bridgev2.User, string) (bridgev2.LoginProcess, error) {
	return nil, errors.New("nobody logs in to a network that is not there")
}
func (fakeNetwork) GetBridgeInfoVersion() (int, int) { return 1, 1 }

type fakeClient struct{ login *bridgev2.UserLogin }

func (c *fakeClient) Connect(ctx context.Context) {
	c.login.BridgeState.Send(status.BridgeState{StateEvent: status.StateConnected})
}
func (c *fakeClient) Disconnect()                                                {}
func (c *fakeClient) IsLoggedIn() bool                                           { return true }
func (c *fakeClient) LogoutRemote(context.Context)                               {}
func (c *fakeClient) IsThisUser(_ context.Context, userID networkid.UserID) bool { return userID == me }
func (c *fakeClient) GetChatInfo(_ context.Context, portal *bridgev2.Portal) (*bridgev2.ChatInfo, error) {
	return chats[portal.ID], nil
}
func (c *fakeClient) GetUserInfo(_ context.Context, ghost *bridgev2.Ghost) (*bridgev2.UserInfo, error) {
	return people[ghost.ID], nil
}
func (c *fakeClient) GetCapabilities(context.Context, *bridgev2.Portal) *event.RoomFeatures {
	return &event.RoomFeatures{}
}
func (c *fakeClient) HandleMatrixMessage(context.Context, *bridgev2.MatrixMessage) (*bridgev2.MatrixMessageResponse, error) {
	return nil, errors.New("this host sends nothing")
}

// A bridge over the network that is not there, and what it hands over.
type bridged struct {
	t     *testing.T
	host  *Host
	login *bridgev2.UserLogin
	read  int64
}

func newBridged(t *testing.T) *bridged {
	t.Helper()
	h := &Host{opts: Options{Network: fakeNetwork{}, StateDir: t.TempDir(), Log: io.Discard}, log: zerolog.Nop()}
	ctx := context.Background()
	if err := h.start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.br.StopWithTimeout(time.Second)
		h.out.Close()
	})
	user, err := h.br.GetUserByMXID(ctx, Owner)
	if err != nil {
		t.Fatal(err)
	}
	login, err := user.NewLogin(ctx, &database.UserLogin{
		ID: "14155550100", RemoteName: "+14155550100", RemoteProfile: status.RemoteProfile{Name: "Me"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	login.Client.Connect(ctx)
	return &bridged{t: t, host: h, login: login}
}

// next waits for what the host hands over after the last look, and gives it
// once nothing more has come for a moment.
func (b *bridged) next(atLeast int) []ChatEvent {
	b.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var queued []Queued
	for stable := 0; time.Now().Before(deadline); {
		all, err := b.host.out.Next(100000, nil)
		if err != nil {
			b.t.Fatal(err)
		}
		// Nothing is forgotten here: what was read before is passed over.
		now := all[:0:0]
		for _, q := range all {
			if q.Seq > b.read {
				now = append(now, q)
			}
		}
		if len(now) >= atLeast && len(now) == len(queued) {
			if stable++; stable >= 6 {
				break
			}
		} else {
			stable = 0
		}
		queued = now
		time.Sleep(25 * time.Millisecond)
	}
	events := make([]ChatEvent, len(queued))
	for i, q := range queued {
		if err := json.Unmarshal(q.Event, &events[i]); err != nil {
			b.t.Fatal(err)
		}
		b.read = q.Seq
	}
	return events
}

func (b *bridged) key(chat networkid.PortalID) networkid.PortalKey {
	return networkid.PortalKey{ID: chat, Receiver: b.login.ID}
}

func (b *bridged) meta(kind bridgev2.RemoteEventType, chat networkid.PortalID, from networkid.UserID, at int64) simplevent.EventMeta {
	return simplevent.EventMeta{Type: kind, PortalKey: b.key(chat), CreatePortal: true,
		Sender: bridgev2.EventSender{Sender: from, IsFromMe: from == me}, Timestamp: time.Unix(at, 0)}
}

func (b *bridged) say(chat networkid.PortalID, id networkid.MessageID, from networkid.UserID, at int64, content *event.MessageEventContent) {
	b.login.QueueRemoteEvent(&simplevent.Message[*event.MessageEventContent]{
		EventMeta: b.meta(bridgev2.RemoteEventMessage, chat, from, at), ID: id, Data: content,
		ConvertMessageFunc: func(_ context.Context, _ *bridgev2.Portal, _ bridgev2.MatrixAPI, data *event.MessageEventContent) (*bridgev2.ConvertedMessage, error) {
			return &bridgev2.ConvertedMessage{Parts: []*bridgev2.ConvertedMessagePart{{Type: event.EventMessage, Content: data}}}, nil
		},
	})
}

// nameThenMessage is the three events of a first message in a chat of two,
// with the chat's name before the message. The bridge names such a chat
// after the other person once it has made it, while the message is on its
// way: which of the two is handed over first is not the same every time,
// and their reader stores each whichever comes first.
func nameThenMessage(events []ChatEvent) []ChatEvent {
	if len(events) == 3 && events[1].Kind == KindMessage && events[2].Kind == KindChat {
		events[1], events[2] = events[2], events[1]
	}
	return events
}

// expect compares what was handed over with what its reader is promised,
// each event as the line of JSON it crosses the pipe as.
func expect(t *testing.T, what string, got []ChatEvent, want ...string) {
	t.Helper()
	lines := make([]string, len(got))
	for i, e := range got {
		data, _ := json.Marshal(e)
		lines[i] = string(data)
	}
	if len(lines) != len(want) {
		t.Errorf("%s: %d events, want %d:\n%s", what, len(lines), len(want), strings.Join(lines, "\n"))
		return
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("%s, event %d:\n got %s\nwant %s", what, i+1, lines[i], want[i])
		}
	}
}

const (
	dm       = `"account_id":"whatsapp:14155550100","network":"WhatsApp","chat_id":"whatsapp:14155550100:201@lid","native_id":"201@lid"`
	group    = `"account_id":"whatsapp:14155550100","network":"WhatsApp","chat_id":"whatsapp:14155550100:120363@g.us","native_id":"120363@g.us"`
	fromAnn  = `"sender":{"user_id":"whatsapp:lid-201","name":"Ann Lee","phone":"+14155550111"}`
	fromBo   = `"sender":{"user_id":"whatsapp:lid-202","name":"Bo"}`
	fromMe   = `"sender":{"user_id":"whatsapp:14155550100","name":"Me","phone":"+14155550100","is_self":true},"is_sender":true`
	annIn    = `{"user_id":"whatsapp:lid-201","name":"Ann Lee","phone":"+14155550111"}`
	boIn     = `{"user_id":"whatsapp:lid-202","name":"Bo"}`
	meIn     = `{"user_id":"whatsapp:14155550100","name":"Me","phone":"+14155550100","is_self":true}`
	text     = event.MsgText
	firstDay = int64(1_800_000_000)
)

func TestWhatABridgesChatsAndMessagesBecome(t *testing.T) {
	b := newBridged(t)
	expect(t, "signing in", b.next(1),
		`{"kind":"account","account_id":"whatsapp:14155550100","network":"WhatsApp","user_name":"Me","handle":"+14155550100","status":"connected"}`)

	// A first message makes the chat: who is in it, each with the number the
	// network gave, and a chat of two named after the other person.
	b.say("201@lid", "m1", ann, firstDay+1, &event.MessageEventContent{MsgType: text, Body: "Lunch Friday?"})
	expect(t, "a first message", nameThenMessage(b.next(3)),
		`{"kind":"chat",`+dm+`,"title":"Ann Lee","type":"single","participants":[`+meIn+`,`+annIn+`]}`,
		`{"kind":"chat",`+dm+`,"title":"Ann Lee","type":"single"}`,
		`{"kind":"message",`+dm+`,"message_id":"m1",`+fromAnn+`,"date":1800000001,"message_type":"TEXT","text":"Lunch Friday?"}`)

	// The owner's own; a picture, whose text is its caption; a sticker; a notice.
	b.say("201@lid", "m2", me, firstDay+2, &event.MessageEventContent{MsgType: text, Body: "Yes"})
	b.say("201@lid", "m3", ann, firstDay+3, &event.MessageEventContent{
		MsgType: event.MsgImage, Body: "the view", FileName: "beach.jpg", URL: "mxc://mearem.invalid/abc"})
	b.say("201@lid", "m4", ann, firstDay+4, &event.MessageEventContent{MsgType: event.MsgFile, Body: "c.pdf", URL: "mxc://mearem.invalid/def"})
	b.say("201@lid", "m5", ann, firstDay+5, &event.MessageEventContent{MsgType: event.MsgNotice, Body: "Missed voice call"})
	expect(t, "messages of each kind", b.next(4),
		`{"kind":"message",`+dm+`,"message_id":"m2",`+fromMe+`,"date":1800000002,"message_type":"TEXT","text":"Yes"}`,
		`{"kind":"message",`+dm+`,"message_id":"m3",`+fromAnn+`,"date":1800000003,"message_type":"IMAGE","text":"the view","attachments":["beach.jpg"]}`,
		`{"kind":"message",`+dm+`,"message_id":"m4",`+fromAnn+`,"date":1800000004,"message_type":"FILE","attachments":["c.pdf"]}`,
		`{"kind":"message",`+dm+`,"message_id":"m5",`+fromAnn+`,"date":1800000005,"message_type":"NOTICE","text":"Missed voice call"}`)

	// An edit says the message and its new words; a delete, the message.
	b.login.QueueRemoteEvent(&simplevent.Message[string]{
		EventMeta: b.meta(bridgev2.RemoteEventEdit, "201@lid", ann, firstDay+6), TargetMessage: "m1", Data: "Lunch Saturday?",
		ConvertEditFunc: func(_ context.Context, _ *bridgev2.Portal, _ bridgev2.MatrixAPI, existing []*database.Message, words string) (*bridgev2.ConvertedEdit, error) {
			return &bridgev2.ConvertedEdit{ModifiedParts: []*bridgev2.ConvertedEditPart{{
				Part: existing[0], Type: event.EventMessage, Content: &event.MessageEventContent{MsgType: text, Body: words}}}}, nil
		},
	})
	b.login.QueueRemoteEvent(&simplevent.MessageRemove{
		EventMeta: b.meta(bridgev2.RemoteEventMessageRemove, "201@lid", me, firstDay+7), TargetMessage: "m2"})
	expect(t, "an edit and a delete", b.next(2),
		`{"kind":"edit",`+dm+`,"message_id":"m1","text":"Lunch Saturday?"}`,
		`{"kind":"delete",`+dm+`,"message_id":"m2"}`)

	// A reaction is not kept: nothing is handed over for it, and the message after it still is.
	b.login.QueueRemoteEvent(&simplevent.Reaction{
		EventMeta: b.meta(bridgev2.RemoteEventReaction, "201@lid", me, firstDay+8), TargetMessage: "m1", Emoji: "\U0001F44D"})
	b.say("201@lid", "m6", ann, firstDay+9, &event.MessageEventContent{MsgType: text, Body: "See you"})
	expect(t, "a reaction, then a message", b.next(1),
		`{"kind":"message",`+dm+`,"message_id":"m6",`+fromAnn+`,"date":1800000009,"message_type":"TEXT","text":"See you"}`)

	// A group has its own name, and a member the network gives no number for.
	b.say("120363@g.us", "g1", bo, firstDay+10, &event.MessageEventContent{MsgType: text, Body: "Saturday at 9"})
	expect(t, "a group", b.next(2),
		`{"kind":"chat",`+group+`,"title":"Hiking club","type":"group","participants":[`+meIn+`,`+annIn+`,`+boIn+`]}`,
		`{"kind":"message",`+group+`,"message_id":"g1",`+fromBo+`,"date":1800000010,"message_type":"TEXT","text":"Saturday at 9"}`)

	// Renamed: the chat again under its new name, and who is in it left as it was.
	b.login.QueueRemoteEvent(&simplevent.ChatInfoChange{
		EventMeta:      b.meta(bridgev2.RemoteEventChatInfoChange, "120363@g.us", ann, firstDay+11),
		ChatInfoChange: &bridgev2.ChatInfoChange{ChatInfo: &bridgev2.ChatInfo{Name: ptr.Ptr("Hiking and biking")}}})
	expect(t, "a group renamed", b.next(1),
		`{"kind":"chat",`+group+`,"title":"Hiking and biking","type":"group"}`)
}

// A group with no name is called by the others in it, in the order they are
// listed in, and never by nothing.
func TestAGroupNobodyNamedIsCalledByTheOthersInIt(t *testing.T) {
	b := newBridged(t)
	b.next(1)
	const unnamed = `"account_id":"whatsapp:14155550100","network":"WhatsApp","chat_id":"whatsapp:14155550100:120364@g.us","native_id":"120364@g.us"`
	b.say("120364@g.us", "u1", bo, firstDay+1, &event.MessageEventContent{MsgType: text, Body: "Hello both"})
	expect(t, "a group with no name", b.next(2),
		`{"kind":"chat",`+unnamed+`,"title":"Ann Lee and Bo","type":"group","participants":[`+meIn+`,`+annIn+`,`+boIn+`]}`,
		`{"kind":"message",`+unnamed+`,"message_id":"u1",`+fromBo+`,"date":1800000001,"message_type":"TEXT","text":"Hello both"}`)
}

// A message its sender set to disappear is gone from here too once its time
// is up: the bridge removes it without saying which message of the network's
// it was, and its reader is still told to delete that one.
func TestAMessageSetToDisappearIsDeletedWhenItsTimeIsUp(t *testing.T) {
	b := newBridged(t)
	b.next(1)
	b.say("201@lid", "m1", ann, firstDay+1, &event.MessageEventContent{MsgType: text, Body: "Lunch Friday?"})
	b.next(3)
	b.login.QueueRemoteEvent(&simplevent.Message[string]{
		EventMeta: b.meta(bridgev2.RemoteEventMessage, "201@lid", ann, firstDay+2), ID: "m2", Data: "The code is 4711",
		ConvertMessageFunc: func(_ context.Context, _ *bridgev2.Portal, _ bridgev2.MatrixAPI, words string) (*bridgev2.ConvertedMessage, error) {
			return &bridgev2.ConvertedMessage{
				Parts: []*bridgev2.ConvertedMessagePart{{Type: event.EventMessage, Content: &event.MessageEventContent{MsgType: text, Body: words}}},
				Disappear: database.DisappearingSetting{
					Type: event.DisappearingTypeAfterSend, Timer: time.Second, DisappearAt: time.Now().Add(time.Second)},
			}, nil
		},
	})
	expect(t, "a message set to disappear, and its time being up", b.next(2),
		`{"kind":"message",`+dm+`,"message_id":"m2",`+fromAnn+`,"date":1800000002,"message_type":"TEXT","text":"The code is 4711"}`,
		`{"kind":"delete",`+dm+`,"message_id":"m2"}`)
}

func TestWhatWasHandedOverIsNotHandedOverAgainAfterARestart(t *testing.T) {
	b := newBridged(t)
	b.say("201@lid", "m1", ann, firstDay+1, &event.MessageEventContent{MsgType: text, Body: "Lunch Friday?"})
	if got := b.next(4); len(got) != 4 {
		t.Fatalf("%d events before the message came again", len(got))
	}
	// The same message from the network a second time, as after a reconnect.
	b.say("201@lid", "m1", ann, firstDay+1, &event.MessageEventContent{MsgType: text, Body: "Lunch Friday?"})
	b.say("201@lid", "m2", ann, firstDay+2, &event.MessageEventContent{MsgType: text, Body: "Or Saturday"})
	expect(t, "a message the bridge already has", b.next(1),
		`{"kind":"message",`+dm+`,"message_id":"m2",`+fromAnn+`,"date":1800000002,"message_type":"TEXT","text":"Or Saturday"}`)
}

// A chat the network says is left out is said to be, with no name and
// nobody in it, and nothing written in it is passed on; at a start, what
// was read of it before is said to be left out again.
func TestNothingOfAChatThatIsLeftOutIsPassedOn(t *testing.T) {
	b := newBridged(t)
	b.next(1)
	b.host.matrix.leaveOut = func(portal *bridgev2.Portal) bool { return portal.ID == "120363@g.us" }

	// The other chat first, and all of it before the one left out: with both
	// under way at once, whether it is named as it is made or just after
	// depends on which the bridge came to first, and so does the count.
	b.say("201@lid", "m1", ann, firstDay+2, &event.MessageEventContent{MsgType: text, Body: "Lunch Friday?"})
	if kept := nameThenMessage(b.next(3)); len(kept) != 3 || kept[2].Kind != KindMessage || kept[2].MessageID != "m1" {
		t.Fatalf("of the chat that is read: %+v", kept)
	}
	b.say("120363@g.us", "n1", ann, firstDay+1, &event.MessageEventContent{MsgType: text, Body: "Today's headlines"})
	left := b.next(1)
	if len(left) == 0 {
		t.Fatal("the chat left out was not said to be")
	}
	for _, e := range left {
		if e.NativeID != "120363@g.us" || e.Kind != KindChat || e.Type != TypeLeftOut || e.Title != "" || e.Participants != nil || e.Text != "" {
			t.Errorf("passed on of a chat that is left out: %+v", e)
		}
	}

	b.host.matrix.sayLeftOut(context.Background())
	again := b.next(1)
	if len(again) != 1 || again[0].NativeID != "120363@g.us" || again[0].Type != TypeLeftOut {
		t.Errorf("said at a start: %+v", again)
	}
}

// An account is known by its username where the network has those, by its
// number where it goes by those, and by neither where the connector gives
// only its name.
func TestWhatAnAccountIsKnownBy(t *testing.T) {
	for _, c := range []struct {
		profile status.RemoteProfile
		called  string
		want    string
	}{
		{status.RemoteProfile{Name: "Ann Lee", Username: "annlee"}, "annlee", "@annlee"},
		{status.RemoteProfile{Name: "Ann Lee", Username: "@annlee", Phone: "+14155550100"}, "", "@annlee"},
		{status.RemoteProfile{Name: "Ann Lee", Phone: "+14155550100"}, "Ann Lee", "+14155550100"},
		{status.RemoteProfile{Name: "Ann Lee"}, "+14155550100", "+14155550100"},
		{status.RemoteProfile{Name: "Ann Lee"}, "Ann Lee", ""},
		{status.RemoteProfile{}, "", ""},
	} {
		if got := handle(c.profile, c.called); got != c.want {
			t.Errorf("%+v, called %q: known by %q, not %q", c.profile, c.called, got, c.want)
		}
	}
}

// A draft is put in a chat of an account the host knows, by whatever the
// network gave for it, and in no other: a network that keeps no drafts has
// no such method, and a chat that is left out takes none.
func TestADraftGoesToAChatTheHostKnows(t *testing.T) {
	b := newBridged(t)
	b.next(1)
	b.say("201@lid", "m1", ann, firstDay+1, &event.MessageEventContent{MsgType: text, Body: "Lunch Friday?"})
	b.say("120363@g.us", "g1", bo, firstDay+2, &event.MessageEventContent{MsgType: text, Body: "Saturday, 8am"})
	b.next(6)
	ctx := context.Background()
	const account = "whatsapp:14155550100"

	if _, err := b.host.draft(ctx, account, account+":201@lid", "Yes, noon?", nil); err == nil || !strings.Contains(err.Error(), "keeps no drafts") {
		t.Fatalf("a network that keeps no drafts: %v", err)
	}
	if hello, err := b.host.handle(ctx, &request{Method: "hello", Params: json.RawMessage(`{"protocol":1}`)}); err != nil ||
		hello.(map[string]any)["drafts"] != false {
		t.Fatalf("hello of a network that keeps no drafts: %v %v", hello, err)
	}

	type put struct {
		chat     networkid.PortalID
		text     string
		replaces []string
	}
	var puts []put
	b.host.opts.Draft = func(_ context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal, text string, replaces []string) (bool, error) {
		if login != b.login {
			t.Errorf("the draft was another account's: %v", login.ID)
		}
		puts = append(puts, put{portal.ID, text, replaces})
		return text != "mine is there", nil
	}
	if hello, _ := b.host.handle(ctx, &request{Method: "hello", Params: json.RawMessage(`{"protocol":1}`)}); hello.(map[string]any)["drafts"] != true {
		t.Fatalf("hello of a network that keeps drafts: %v", hello)
	}
	answer, err := b.host.handle(ctx, &request{Method: "draft", Params: json.RawMessage(
		`{"account_id":"whatsapp:14155550100","chat_id":"whatsapp:14155550100:201@lid","text":"Yes, noon?","replaces":["Yes."]}`)})
	if err != nil || answer.(map[string]any)["saved"] != true {
		t.Fatalf("a draft: %v %v", answer, err)
	}
	if len(puts) != 1 || puts[0].chat != "201@lid" || puts[0].text != "Yes, noon?" || len(puts[0].replaces) != 1 {
		t.Fatalf("what was put: %+v", puts)
	}
	// Its owner's own draft was there: left, and said to have been.
	if saved, err := b.host.draft(ctx, account, account+":201@lid", "mine is there", nil); err != nil || saved {
		t.Fatalf("over its owner's own: %v %v", saved, err)
	}
	for what, c := range map[string][2]string{
		"no text":                  {account + ":201@lid", "  "},
		"a chat nobody has seen":   {account + ":999@lid", "Hello"},
		"a chat of another's":      {"whatsapp:1999:201@lid", "Hello"},
		"an account with no chat":  {account, "Hello"},
		"another network's chat":   {"telegram:14155550100:201@lid", "Hello"},
		"a chat with nothing more": {account + ":", "Hello"},
	} {
		if _, err := b.host.draft(ctx, account, c[0], c[1], nil); err == nil {
			t.Errorf("%s took a draft", what)
		}
	}
	if _, err := b.host.draft(ctx, "whatsapp:1999", "whatsapp:1999:201@lid", "Hello", nil); err == nil {
		t.Error("an account nobody signed in to took a draft")
	}
	b.host.matrix.leaveOut = func(portal *bridgev2.Portal) bool { return portal.ID == "120363@g.us" }
	if _, err := b.host.draft(ctx, account, account+":120363@g.us", "Hello", nil); err == nil {
		t.Error("a chat that is left out took a draft")
	}
	if len(puts) != 2 {
		t.Errorf("drafts put: %+v", puts)
	}
}
