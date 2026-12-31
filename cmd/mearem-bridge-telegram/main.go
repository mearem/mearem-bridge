// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

// mearem-bridge-telegram reads one's own Telegram account as one more of its
// devices, for the program that started it, and can leave a draft in a chat
// of it (draft.go); it sends nothing. Usage:
//
//	mearem-bridge-telegram <state directory>
//
// Telegram asks every program that speaks its API to name itself with an
// api_id and api_hash of its own (my.telegram.org/apps). They are whoever
// distributes the program's to get, and are given in the environment:
// MEAREM_TELEGRAM_API_ID and MEAREM_TELEGRAM_API_HASH.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"go.mau.fi/mautrix-telegram/pkg/connector"
	"go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"maunium.net/go/mautrix/bridgev2"

	"github.com/mearem/mearem-bridge/host"
)

// Set at build time with -X.
var Version = "dev"

// Laid over the connector's example config; the api_id, the api_hash and
// the version are put in by networkConfig.
const config = `
api_id: %d
api_hash: %q
# What Telegram shows under Devices.
device_info:
    device_model: mearem
    system_version: macOS
    app_version: %q
# A sticker is kept by name, as every attachment is: nothing is converted.
animated_sticker:
    target: disable
sync:
    # Every chat of the account is read when it is connected. Upstream
    # creates 15, for a Matrix client's room list; an index wants the
    # conversations themselves, and Telegram is asked for them a hundred at
    # a time.
    update_limit: -1
    create_limit: -1
# Telegram's data export is not asked for: it needs its owner's consent in
# another app and can make them wait a day. History is read the ordinary
# way, within the limits bridgeConfig sets.
takeout:
    dialog_sync: false
    forward_backfill: false
    backward_backfill: false
# A community is a list of chats, not a conversation; its chats are read as
# the chats they are.
bridge_communities: false
`

// Laid over the host's own bridge.yaml. Telegram keeps every message there
// ever was, and gives history a hundred messages a request. The latest of
// each chat are read at once, so that every chat is there soon; the rest
// follows through the backfill queue, a request every few seconds. A chat of
// two and an ordinary group are read to their beginning. A supergroup can
// hold millions of messages that are nobody's conversation with the
// account's owner: of those the latest few thousand are read. A channel is
// left out (leaveOut): the bridge has no setting that keeps it from being
// synced, so the least history it can be given is asked for, one request,
// and none of it is passed on.
const bridgeConfig = `
backfill:
    max_initial_messages: 200
    max_catchup_messages: 5000
    queue:
        batch_delay: 5
        max_batches_override:
            supergroup: 50
            channel: 1
`

// networkConfig is the connector's config for the client Telegram knows
// this program by, or why there is none.
func networkConfig(apiID, apiHash, version string) (string, error) {
	id, err := strconv.Atoi(strings.TrimSpace(apiID))
	if err != nil || id <= 0 {
		return "", fmt.Errorf("MEAREM_TELEGRAM_API_ID is not set to a Telegram api_id")
	}
	apiHash = strings.TrimSpace(apiHash)
	if apiHash == "" {
		return "", fmt.Errorf("MEAREM_TELEGRAM_API_HASH is not set")
	}
	return fmt.Sprintf(config, id, apiHash, version), nil
}

// leaveOut says a chat is a broadcast channel: one party posts and the rest
// read, which is not a conversation of the account's owner. Telegram's API
// terms (3.3) also ask more of an app that gives access to channels. A
// supergroup has a channel's kind of id and is a group: it is read.
func leaveOut(portal *bridgev2.Portal) bool {
	peer, _, topic, err := ids.ParsePortalID(portal.ID)
	if err != nil || peer != ids.PeerTypeChannel || topic != 0 {
		return false
	}
	meta, ok := portal.Metadata.(*connector.PortalMetadata)
	return ok && meta != nil && !meta.IsSuperGroup
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mearem-bridge-telegram <state directory>")
		os.Exit(2)
	}
	network, err := networkConfig(os.Getenv("MEAREM_TELEGRAM_API_ID"), os.Getenv("MEAREM_TELEGRAM_API_HASH"), Version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mearem-bridge-telegram:", err)
		os.Exit(2)
	}
	os.Exit(host.Run(host.Options{
		Network: &connector.TelegramConnector{}, NetworkConfig: network, BridgeConfig: bridgeConfig, LeaveOut: leaveOut,
		Draft:    draft,
		StateDir: os.Args[1], Version: Version, In: os.Stdin, Out: os.Stdout, Log: os.Stderr,
	}))
}
