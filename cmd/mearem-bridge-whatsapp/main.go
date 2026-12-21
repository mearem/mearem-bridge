// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

// mearem-bridge-whatsapp reads one's own WhatsApp account as a linked
// device, for the program that started it. Usage:
//
//	mearem-bridge-whatsapp <state directory>
package main

import (
	"fmt"
	"os"

	"go.mau.fi/mautrix-whatsapp/pkg/connector"

	"github.com/mearem/mearem-bridge/host"
)

// Set at build time with -X.
var Version = "dev"

// Laid over the connector's example config.
const config = `
# What the phone shows under Linked devices: "Google Chrome (mearem)".
# WhatsApp names a linked device by a kind from its own list and shows the
# name only beside one it knows; with the kind "unknown" the phone says
# "Other app" and no name at all. Beeper's own bridge is listed the same way.
os_name: mearem
browser_name: chrome
# A person is called what the owner's own contacts call them, when they do.
displayname_template: '{{or .FullName .BusinessName .PushName .Phone "Unknown"}}'
# Stories are not conversations.
enable_status_broadcast: false
# Nobody's avatar is fetched: with the example config the connector asks
# WhatsApp for one per member of every group, and is refused for it.
lazy_avatars: true
direct_media_auto_request: false
history_sync:
    max_initial_conversations: -1
    request_full_sync: true
    # What the phone did not send when the device was linked (it says so of
    # each chat) is asked of it afterwards, through the backfill queue: fifty
    # messages a request, one chat at a time, while the phone is reachable.
    backwards_on_demand: true
    media_requests:
        auto_request_media: false
`

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mearem-bridge-whatsapp <state directory>")
		os.Exit(2)
	}
	os.Exit(host.Run(host.Options{
		Network: &connector.WhatsAppConnector{}, NetworkConfig: config, StateDir: os.Args[1],
		Version: Version, In: os.Stdin, Out: os.Stdout, Log: os.Stderr,
	}))
}
