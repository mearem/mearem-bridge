// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

// mearem-bridge-signal reads one's own Signal account as a linked device,
// for the program that started it. Usage:
//
//	mearem-bridge-signal <state directory>
//
// The phone scans a code (Signal > Settings > Linked devices), and may then
// be asked by Signal whether to transfer its message history: what it
// transfers is the history this program has, and without it only what is
// said from then on. The keys of the linked device are kept in the state
// directory: Signal's messages are encrypted to them, so that directory is
// the account's conversations to whoever holds it.
//
// It links libsignal (github.com/signalapp/libsignal, AGPL-3.0-only), built
// from source by libsignal.sh at the version the connector names.
package main

import (
	"fmt"
	"os"

	"go.mau.fi/mautrix-signal/pkg/connector"

	"github.com/mearem/mearem-bridge/host"
)

// Set at build time with -X.
var Version = "dev"

// Laid over the connector's example config.
const config = `
# What the phone shows under Linked devices.
device_name: mearem
# A person is called what the owner's own contacts call them, when they do,
# then what the owner nicknamed them in Signal, then what they call
# themselves. (The example leaves the first two out for a bridge several
# people share; this one is its owner's alone.)
displayname_template: '{{or .ContactName .Nickname .ProfileName .PhoneNumber .Username "Unknown user"}}'
# The phone is asked for the owner's contacts: that is where those names
# and the numbers come from.
sync_contacts_on_startup: true
# Nobody's picture is taken from the contacts either.
use_contact_avatars: false
# The chat with oneself has no picture: the example's is a Matrix address.
note_to_self_avatar: ''
# Nothing is downloaded: the host tells the connector that an attachment, a
# sticker or a person's picture stays where Signal keeps it.
`

// Laid over the host's own bridge.yaml. Signal's servers keep no history: a
// newly linked device has what the phone transfers to it as it is linked,
// once, and the connector keeps that in the state directory. Reading a
// chat's history is then reading this Mac's own disk, so nothing is gained
// by asking slowly.
const bridgeConfig = `
backfill:
    queue:
        batch_delay: 1
`

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mearem-bridge-signal <state directory>")
		os.Exit(2)
	}
	os.Exit(host.Run(host.Options{
		Network: &connector.SignalConnector{}, NetworkConfig: config, BridgeConfig: bridgeConfig,
		StateDir: os.Args[1], Version: Version, In: os.Stdin, Out: os.Stdout, Log: os.Stderr,
	}))
}
