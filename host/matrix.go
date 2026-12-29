// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package host

// The Matrix side of bridgev2, with no Matrix behind it. The bridge believes
// it is filling rooms on a homeserver; every call is answered here, and the
// ones that carry a chat or a message become ChatEvents in the outbox.
// Nothing is ever read back "from Matrix", and nothing listens.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/status"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// The name of a server that does not exist. It only ever appears inside ids
// the bridge makes up and keeps to itself.
const serverName = "mearem.invalid"

// Owner is the one Matrix user the bridge thinks it serves.
const Owner = id.UserID("@owner:" + serverName)

var errNoMatrix = errors.New("there is no Matrix server behind this bridge")

type Matrix struct {
	br      *bridgev2.Bridge
	bot     *intent
	network string // "whatsapp"
	display string // "WhatsApp"
	out     *Outbox
	log     zerolog.Logger
	rooms   sync.Map // id.RoomID -> networkid.PortalKey
	counter atomic.Int64
	// Options.LeaveOut.
	leaveOut func(portal *bridgev2.Portal) bool
}

// TypeLeftOut is the type of a chat nothing is passed on of.
const TypeLeftOut = "left_out"

func (m *Matrix) leftOut(portal *bridgev2.Portal) bool {
	return m.leaveOut != nil && portal != nil && m.leaveOut(portal)
}

// sayLeftOut emits, for every chat the bridge knows that is left out, the
// chat event that says so.
func (m *Matrix) sayLeftOut(ctx context.Context) {
	if m.leaveOut == nil {
		return
	}
	portals, err := m.br.DB.Portal.GetAll(ctx)
	if err != nil {
		m.log.Err(err).Msg("The chats could not be listed to say which are left out")
		return
	}
	for _, stored := range portals {
		portal, err := m.br.GetExistingPortalByKey(ctx, stored.PortalKey)
		if err != nil || !m.leftOut(portal) {
			continue
		}
		if evt := m.chat(ctx, portal, nil); evt != nil {
			if err = m.emit(evt); err != nil {
				m.log.Err(err).Msg("A chat could not be said to be left out")
				return
			}
		}
	}
}

var _ bridgev2.MatrixConnector = (*Matrix)(nil)

func hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:12])
}

func (m *Matrix) Init(br *bridgev2.Bridge) {
	m.br = br
	m.bot = &intent{m: m, mxid: id.NewUserID("bot", serverName)}
}
func (m *Matrix) BotIntent() bridgev2.MatrixAPI   { return m.bot }
func (m *Matrix) Start(ctx context.Context) error { return nil }
func (m *Matrix) PreStop()                        {}
func (m *Matrix) Stop()                           {}
func (m *Matrix) ServerName() string              { return serverName }
func (m *Matrix) GetCapabilities() *bridgev2.MatrixCapabilities {
	return &bridgev2.MatrixCapabilities{
		AutoJoinInvites: true, BatchSending: true, ArbitraryMemberChange: true,
		// So that the bridge keeps a person's phone number or address.
		ExtraProfileMeta: true,
	}
}

func (m *Matrix) ParseGhostMXID(userID id.UserID) (networkid.UserID, bool) {
	local, server, _ := userID.Parse()
	if server != serverName || !strings.HasPrefix(local, "g_") {
		return "", false
	}
	decoded, err := id.DecodeUserLocalpart(strings.TrimPrefix(local, "g_"))
	if err != nil {
		return "", false
	}
	return networkid.UserID(decoded), true
}
func (m *Matrix) FormatGhostMXID(userID networkid.UserID) id.UserID {
	return id.NewUserID("g_"+id.EncodeUserLocalpart(string(userID)), serverName)
}
func (m *Matrix) GhostIntent(userID networkid.UserID) bridgev2.MatrixAPI {
	return &intent{m: m, mxid: m.FormatGhostMXID(userID)}
}
func (m *Matrix) NewUserIntent(ctx context.Context, userID id.UserID, accessToken string) (bridgev2.MatrixAPI, string, error) {
	return nil, accessToken, nil // nobody to act as
}

func (m *Matrix) SendBridgeStatus(ctx context.Context, state *status.BridgeState) error {
	if state.RemoteID == "" {
		return nil
	}
	name := state.RemoteProfile.Name
	if name == "" {
		name = state.RemoteName
	}
	m.emit(&ChatEvent{Kind: KindAccount, AccountID: m.accountID(state.RemoteID), Network: m.display,
		UserName: name, Handle: handle(state.RemoteProfile, state.RemoteName), Status: accountStatus(state)})
	return nil
}

// handle is what the network knows an account by, as a person would write
// it: "@annlee" where it has usernames, the number where it goes by those,
// or what the connector calls the account where that is not its name
// already. Nothing where there is none of them.
func handle(profile status.RemoteProfile, called string) string {
	if username := strings.TrimLeft(strings.TrimSpace(profile.Username), "@"); username != "" {
		return "@" + username
	}
	if phone := strings.TrimSpace(profile.Phone); phone != "" {
		return phone
	}
	if called = strings.TrimSpace(called); called != profile.Name {
		return called
	}
	return ""
}
func (m *Matrix) SendMessageStatus(ctx context.Context, st *bridgev2.MessageStatus, evt *bridgev2.MessageStatusEventInfo) {
}

func (m *Matrix) GenerateContentURI(ctx context.Context, mediaID networkid.MediaID) (id.ContentURIString, error) {
	return id.ContentURIString("mxc://" + serverName + "/" + hex.EncodeToString(mediaID)), nil
}
func (m *Matrix) ParseContentURI(ctx context.Context, uri id.ContentURIString) (networkid.MediaID, error) {
	parsed, err := uri.Parse()
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(parsed.FileID)
}

func (m *Matrix) GetPowerLevels(ctx context.Context, roomID id.RoomID) (*event.PowerLevelsEventContent, error) {
	return &event.PowerLevelsEventContent{}, nil
}
func (m *Matrix) GetMembers(ctx context.Context, roomID id.RoomID) (map[id.UserID]*event.MemberEventContent, error) {
	return map[id.UserID]*event.MemberEventContent{}, nil
}
func (m *Matrix) GetMemberInfo(ctx context.Context, roomID id.RoomID, userID id.UserID) (*event.MemberEventContent, error) {
	return nil, nil
}

func (m *Matrix) BatchSend(ctx context.Context, roomID id.RoomID, req *mautrix.ReqBeeperBatchSend, extras []*bridgev2.MatrixSendExtra) (*mautrix.RespBeeperBatchSend, error) {
	resp := &mautrix.RespBeeperBatchSend{}
	for i, evt := range req.Events {
		var extra *bridgev2.MatrixSendExtra
		if i < len(extras) {
			extra = extras[i]
		}
		if evt.ID == "" {
			evt.ID = m.eventID()
		}
		if err := m.message(ctx, evt.Type, &evt.Content, extra); err != nil {
			return nil, err
		}
		resp.EventIDs = append(resp.EventIDs, evt.ID)
	}
	return resp, nil
}
func (m *Matrix) GenerateDeterministicRoomID(key networkid.PortalKey) id.RoomID {
	roomID := id.RoomID(fmt.Sprintf("!%s:%s", hash(string(key.ID), string(key.Receiver)), serverName))
	m.rooms.Store(roomID, key)
	return roomID
}
func (m *Matrix) GenerateDeterministicEventID(roomID id.RoomID, key networkid.PortalKey, messageID networkid.MessageID, partID networkid.PartID) id.EventID {
	return id.EventID(fmt.Sprintf("$%s:%s", hash(string(roomID), string(messageID), string(partID)), serverName))
}
func (m *Matrix) GenerateReactionEventID(roomID id.RoomID, target *database.Message, sender networkid.UserID, emojiID networkid.EmojiID) id.EventID {
	return id.EventID(fmt.Sprintf("$r%s:%s", hash(string(roomID), string(target.ID), string(sender), string(emojiID)), serverName))
}

func (m *Matrix) eventID() id.EventID {
	return id.EventID(fmt.Sprintf("$e%d-%d:%s", time.Now().UnixNano(), m.counter.Add(1), serverName))
}

// -- from the bridge's rooms and events to chats and messages -------------------

func (m *Matrix) emit(evt *ChatEvent) error {
	err := m.out.Add(evt)
	if err != nil {
		m.log.Err(err).Str("kind", evt.Kind).Msg("An event could not be kept")
	}
	return err
}

func (m *Matrix) accountID(login networkid.UserLoginID) string {
	return m.network + ":" + string(login)
}

// loginOf is the account a chat belongs to: with split portals every chat
// names its own.
func (m *Matrix) loginOf(key networkid.PortalKey) *bridgev2.UserLogin {
	if key.Receiver != "" {
		return m.br.GetCachedUserLoginByID(key.Receiver)
	}
	if logins := m.br.GetAllCachedUserLogins(); len(logins) == 1 {
		return logins[0]
	}
	return nil
}

func (m *Matrix) identity(ctx context.Context, login *bridgev2.UserLogin, userID networkid.UserID) Identity {
	who := Identity{UserID: m.network + ":" + string(userID), IsSelf: login.Client.IsThisUser(ctx, userID)}
	ghost, err := m.br.GetGhostByID(ctx, userID)
	if err != nil || ghost == nil {
		return who
	}
	who.Name, who.IsBot = ghost.Name, ghost.IsBot
	for _, identifier := range ghost.Identifiers {
		scheme, value, _ := strings.Cut(identifier, ":")
		switch scheme {
		case "tel":
			who.Phone = value
		case "mailto":
			who.Email = value
		case "username", m.network:
			who.Username = value
		}
	}
	return who
}

func (m *Matrix) chat(ctx context.Context, portal *bridgev2.Portal, members []id.UserID) *ChatEvent {
	if portal == nil || portal.RoomType == database.RoomTypeSpace {
		return nil
	}
	login := m.loginOf(portal.PortalKey)
	if login == nil {
		return nil
	}
	account := m.accountID(login.ID)
	evt := &ChatEvent{Kind: KindChat, AccountID: account, Network: m.display,
		ChatID: account + ":" + string(portal.ID), NativeID: string(portal.ID), Title: portal.Name, Type: "group"}
	if m.leftOut(portal) {
		// Only that it is: not its name, and not who is in it.
		evt.Type, evt.Title = TypeLeftOut, ""
		return evt
	}
	if portal.RoomType == database.RoomTypeDM {
		evt.Type = "single"
	}
	seen := map[networkid.UserID]bool{}
	for _, member := range members {
		userID, ok := m.ParseGhostMXID(member)
		if !ok || seen[userID] {
			continue
		}
		seen[userID] = true
		who := m.identity(ctx, login, userID)
		if evt.Title == "" && evt.Type == "single" && !who.IsSelf {
			evt.Title = who.Name
		}
		evt.Participants = append(evt.Participants, who)
	}
	// The bridge names them in no order: the same chat is said the same way each time.
	sort.Slice(evt.Participants, func(i, j int) bool { return evt.Participants[i].UserID < evt.Participants[j].UserID })
	if evt.Title == "" && evt.Type == "group" {
		// A group nobody named (LinkedIn's and Instagram's mostly are) is
		// called by who is in it, as the network's own app calls it.
		var others []string
		for _, who := range evt.Participants {
			if !who.IsSelf {
				others = append(others, who.Name)
			}
		}
		evt.Title = titleOf(others)
	}
	return evt
}

// titleOf is what a group with no name is called: the others in it, the
// first three by name and the rest by how many. Nobody with a name, nothing.
func titleOf(others []string) string {
	var names []string
	for _, name := range others {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	switch {
	case len(names) == 0:
		return ""
	case len(names) == 1:
		return names[0]
	case len(names) <= 3:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	default:
		return strings.Join(names[:2], ", ") + fmt.Sprintf(" and %d others", len(names)-2)
	}
}

var messageTypes = map[event.MessageType]string{
	event.MsgText: "TEXT", event.MsgEmote: "TEXT", event.MsgNotice: "NOTICE", event.MsgImage: "IMAGE",
	event.MsgVideo: "VIDEO", event.MsgAudio: "AUDIO", event.MsgFile: "FILE", event.MsgLocation: "LOCATION",
}

// words is what a message says and what it carries: for a picture or a
// file, the text is its caption and the attachment its name.
func words(content *event.MessageEventContent) (kind, text string, attachments []string) {
	kind = messageTypes[content.MsgType]
	switch kind {
	case "":
		return "TEXT", content.Body, nil
	case "IMAGE", "VIDEO", "AUDIO", "FILE":
		name := content.FileName
		if name == "" {
			name = content.Body
		} else if content.Body != name {
			text = content.Body
		}
		if name == "" {
			name = strings.ToLower(kind)
		}
		return kind, text, []string{name}
	}
	return kind, content.Body, nil
}

// message turns one event the bridge "sent to a room" into a message, an
// edit or a delete. What it is about comes from the bridge's own record of
// the message (MessageMeta), never from a Matrix id.
// disappeared is the message the bridge removes of its own accord, when its
// sender set it to disappear and the time has come: nil if it is no message
// the bridge knows.
func (m *Matrix) disappeared(ctx context.Context, content *event.Content) *database.Message {
	redaction, ok := content.Parsed.(*event.RedactionEventContent)
	if !ok || redaction.Redacts == "" {
		return nil
	}
	part, err := m.br.DB.Message.GetPartByMXID(ctx, redaction.Redacts)
	if err != nil {
		m.log.Err(err).Msg("A message that disappeared was not found")
		return nil
	}
	return part
}

func (m *Matrix) message(ctx context.Context, evtType event.Type, content *event.Content, extra *bridgev2.MatrixSendExtra) error {
	if content != nil && evtType.Type == event.EventRedaction.Type && (extra == nil || extra.MessageMeta == nil) {
		// A message whose time ran out (a disappearing message, or one to be
		// seen once): the bridge removes it by the name it was given here,
		// and says no more of it. Which message that was, the bridge knows.
		if gone := m.disappeared(ctx, content); gone != nil {
			extra = &bridgev2.MatrixSendExtra{MessageMeta: gone}
		}
	}
	if extra == nil || extra.MessageMeta == nil || content == nil {
		return nil // a reaction, a receipt, a notice of the bridge's own
	}
	meta := extra.MessageMeta
	login := m.loginOf(meta.Room)
	if login == nil {
		return nil
	}
	if m.leaveOut != nil {
		if portal, err := m.br.GetExistingPortalByKey(ctx, meta.Room); err == nil && m.leftOut(portal) {
			return nil // a message, an edit or a delete in a chat that is left out
		}
	}
	account := m.accountID(login.ID)
	messageID := string(meta.ID)
	if meta.PartID != "" {
		messageID += "#" + string(meta.PartID)
	}
	evt := &ChatEvent{AccountID: account, Network: m.display, ChatID: account + ":" + string(meta.Room.ID),
		NativeID: string(meta.Room.ID), MessageID: messageID}
	if content.Parsed == nil && content.VeryRaw != nil {
		_ = content.ParseRaw(evtType)
	}
	switch evtType.Type {
	case event.EventRedaction.Type:
		evt.Kind = KindDelete
		return m.emit(evt)
	case event.EventSticker.Type:
		evt.Kind, evt.MessageType, evt.Attachments = KindMessage, "STICKER", []string{"sticker"}
	case event.EventMessage.Type:
		parsed, ok := content.Parsed.(*event.MessageEventContent)
		if !ok {
			return nil
		}
		if parsed.NewContent != nil && parsed.RelatesTo != nil && parsed.RelatesTo.Type == event.RelReplace {
			evt.Kind = KindEdit
			_, evt.Text, _ = words(parsed.NewContent)
			return m.emit(evt)
		}
		evt.Kind = KindMessage
		evt.MessageType, evt.Text, evt.Attachments = words(parsed)
	default:
		return nil // a reaction, a poll, a call: not kept
	}
	sender := m.identity(ctx, login, meta.SenderID)
	evt.Sender, evt.IsSender, evt.Date = &sender, sender.IsSelf, meta.Timestamp.Unix()
	return m.emit(evt)
}

// -- acting as one Matrix user ---------------------------------------------------

type intent struct {
	m    *Matrix
	mxid id.UserID
}

var _ bridgev2.MatrixAPI = (*intent)(nil)

func (i *intent) GetMXID() id.UserID   { return i.mxid }
func (i *intent) IsDoublePuppet() bool { return false }

func (i *intent) SendMessage(ctx context.Context, roomID id.RoomID, evtType event.Type, content *event.Content, extra *bridgev2.MatrixSendExtra) (*mautrix.RespSendEvent, error) {
	if err := i.m.message(ctx, evtType, content, extra); err != nil {
		return nil, err
	}
	return &mautrix.RespSendEvent{EventID: i.m.eventID()}, nil
}
func (i *intent) SendState(ctx context.Context, roomID id.RoomID, evtType event.Type, stateKey string, content *event.Content, ts time.Time) (*mautrix.RespSendEvent, error) {
	if evtType.Type == event.StateRoomName.Type {
		// A chat renamed. Who is in it is left as it was.
		if portal, err := i.m.br.GetPortalByMXID(ctx, roomID); err == nil && portal != nil {
			if evt := i.m.chat(ctx, portal, nil); evt != nil && evt.Type != TypeLeftOut {
				if name, ok := content.Parsed.(*event.RoomNameEventContent); ok && name.Name != "" {
					evt.Title = name.Name
				}
				// Named nothing, there is nothing to say: who is in it is
				// not known here, and a name made of them is left as it was.
				if evt.Title == "" {
					return &mautrix.RespSendEvent{EventID: i.m.eventID()}, nil
				}
				if err = i.m.emit(evt); err != nil {
					return nil, err
				}
			}
		}
	}
	return &mautrix.RespSendEvent{EventID: i.m.eventID()}, nil
}
func (i *intent) MarkRead(ctx context.Context, roomID id.RoomID, eventID id.EventID, ts time.Time) error {
	return nil
}
func (i *intent) MarkUnread(ctx context.Context, roomID id.RoomID, unread bool) error { return nil }
func (i *intent) MarkTyping(ctx context.Context, roomID id.RoomID, typingType bridgev2.TypingType, timeout time.Duration) error {
	return nil
}
func (i *intent) DownloadMedia(ctx context.Context, uri id.ContentURIString, file *event.EncryptedFileInfo) ([]byte, error) {
	return nil, errNoMatrix
}
func (i *intent) DownloadMediaToFile(ctx context.Context, uri id.ContentURIString, file *event.EncryptedFileInfo, writable bool, callback func(*os.File) error) error {
	return errNoMatrix
}

// Attachments are kept by name only: what the bridge uploads is dropped.
func (i *intent) UploadMedia(ctx context.Context, roomID id.RoomID, data []byte, fileName, mimeType string) (id.ContentURIString, *event.EncryptedFileInfo, error) {
	sum := sha256.Sum256(data)
	return id.ContentURIString("mxc://" + serverName + "/u" + hex.EncodeToString(sum[:16])), nil, nil
}
func (i *intent) UploadMediaStream(ctx context.Context, roomID id.RoomID, size int64, requireFile bool, cb bridgev2.FileStreamCallback) (id.ContentURIString, *event.EncryptedFileInfo, error) {
	file, err := os.CreateTemp("", "mearem-bridge-*")
	if err != nil {
		return "", nil, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	result, err := cb(file)
	if err != nil {
		return "", nil, err
	}
	if result != nil && result.ReplacementFile != "" {
		defer os.Remove(result.ReplacementFile)
	}
	return id.ContentURIString(fmt.Sprintf("mxc://%s/s%d", serverName, i.m.counter.Add(1))), nil, nil
}
func (i *intent) SetDisplayName(ctx context.Context, name string) error           { return nil }
func (i *intent) SetAvatarURL(ctx context.Context, url id.ContentURIString) error { return nil }
func (i *intent) SetExtraProfileMeta(ctx context.Context, data any) error         { return nil }
func (i *intent) SetProfile(ctx context.Context, data any) error                  { return nil }

func (i *intent) CreateRoom(ctx context.Context, req *mautrix.ReqCreateRoom) (id.RoomID, error) {
	roomID := req.BeeperLocalRoomID
	if roomID == "" {
		roomID = req.MeowRoomID
	}
	if roomID == "" {
		return id.RoomID(fmt.Sprintf("!c%d-%d:%s", time.Now().UnixNano(), i.m.counter.Add(1), serverName)), nil
	}
	key, ok := i.m.rooms.Load(roomID)
	if !ok {
		return roomID, nil
	}
	portal, err := i.m.br.GetExistingPortalByKey(ctx, key.(networkid.PortalKey))
	if err != nil || portal == nil {
		return roomID, nil
	}
	members := append(append([]id.UserID{}, req.BeeperInitialMembers...), req.Invite...)
	if evt := i.m.chat(ctx, portal, members); evt != nil {
		if evt.Type != TypeLeftOut {
			if evt.Title == "" {
				evt.Title = req.Name
			}
			if evt.Participants == nil {
				evt.Participants = []Identity{}
			}
		}
		if err = i.m.emit(evt); err != nil {
			return "", err
		}
	}
	return roomID, nil
}
func (i *intent) DeleteRoom(ctx context.Context, roomID id.RoomID, puppetsOnly bool) error {
	return nil
}
func (i *intent) EnsureJoined(ctx context.Context, roomID id.RoomID, params ...bridgev2.EnsureJoinedParams) error {
	return nil
}
func (i *intent) EnsureInvited(ctx context.Context, roomID id.RoomID, userID id.UserID) error {
	return nil
}
func (i *intent) TagRoom(ctx context.Context, roomID id.RoomID, tag event.RoomTag, isTagged bool) error {
	return nil
}
func (i *intent) MuteRoom(ctx context.Context, roomID id.RoomID, until time.Time) error { return nil }
func (i *intent) GetEvent(ctx context.Context, roomID id.RoomID, eventID id.EventID) (*event.Event, error) {
	return nil, errNoMatrix
}

func networkidUser(s string) networkid.UserID { return networkid.UserID(s) }

// accountStatus is how an account stands, in a word: the bridge's state
// ("connected", "bad_credentials" once the network has signed it out), or
// "client_outdated" when the network refuses this version of the bridge as
// too old, which only a newer host mends.
func accountStatus(state *status.BridgeState) string {
	if strings.Contains(string(state.Error), "client-outdated") {
		return "client_outdated"
	}
	return strings.ToLower(string(state.StateEvent))
}
