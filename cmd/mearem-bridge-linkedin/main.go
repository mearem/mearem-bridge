// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

// mearem-bridge-linkedin reads one's own LinkedIn messages as a signed-in
// browser does, for the program that started it. Usage:
//
//	mearem-bridge-linkedin <state directory>
//
// LinkedIn has no linked devices: the account is signed in to in a browser,
// and what that browser sends with a request to www.linkedin.com (its
// cookies and a few headers) is handed over once, with login.cookies. The
// session is the browser's from then on, and ends when LinkedIn ends it.
// The connector's other way in, the account's email and password, is passed
// on as it is; it is not the one mearem uses.
package main

import (
	"fmt"
	"os"

	"go.mau.fi/mautrix-linkedin/pkg/connector"

	"github.com/mearem/mearem-bridge/host"
)

// Set at build time with -X.
var Version = "dev"

// Laid over the connector's example config.
const config = `
# A person is called their name, and a company page its own. The example
# adds " (LinkedIn)" to each, for a Matrix client's list of every network.
displayname_template: '{{ with .Organization }}{{ . }}{{ else }}{{ .FirstName }} {{ .LastName }}{{ end }}'
# A conversation its owner archives goes on being read. Without a tag the
# connector stops following one that leaves the inbox; the tag itself means
# nothing here. (It lists the inbox only: a conversation already archived
# when the account is connected is not found until something is said in it.)
archive_tag: m.lowpriority
sync:
    # Every conversation of the inbox is read when the account is connected.
    # Upstream creates 10, for a Matrix client's room list; an index wants
    # the conversations themselves. LinkedIn gives the list a page at a time.
    update_limit: 0
    create_limit: 0
`

// Laid over the host's own bridge.yaml. LinkedIn is the network likeliest to
// take a program for a scraper, so nothing here asks it for anything in a
// burst. A conversation's messages are not fetched when it is first seen
// (that would be a request a conversation, all at once, the day an account
// is connected): every conversation is there at once with nothing in it, and
// its messages follow through the backfill queue, newest conversation first,
// one request every batch_delay seconds, twenty messages a request as
// LinkedIn's own page asks for them. New messages arrive as they are sent.
// What a conversation gained while the host was not running is asked for
// when the list says it has something new: one request, for that one.
const bridgeConfig = `
backfill:
    max_initial_messages: 0
    max_catchup_messages: 100
    queue:
        batch_size: 20
        batch_delay: 20
`

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mearem-bridge-linkedin <state directory>")
		os.Exit(2)
	}
	os.Exit(host.Run(host.Options{
		Network: &connector.LinkedInConnector{}, NetworkConfig: config, BridgeConfig: bridgeConfig,
		StateDir: os.Args[1], Version: Version, In: os.Stdin, Out: os.Stdout, Log: os.Stderr,
	}))
}
