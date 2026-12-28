// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

// mearem-bridge-instagram reads one's own Instagram direct messages as a
// signed-in browser does, for the program that started it. Usage:
//
//	mearem-bridge-instagram <state directory>
//
// Instagram has no linked devices. The account is signed in to at
// instagram.com in a browser, and that browser's session cookies are handed
// over once, with login.cookies; or its username and password are typed and
// passed to Instagram's own sign-in by the connector. Either way the session
// ends when Instagram ends it.
package main

import (
	"fmt"
	"os"

	"go.mau.fi/mautrix-meta/pkg/igconnector"

	"github.com/mearem/mearem-bridge/host"
)

// Set at build time with -X.
var Version = "dev"

// Laid over the connector's example config.
const config = `
# Whether someone is typing is not kept, and asking costs two more
# connections an account.
disable_typing: true
# A reel, a story or a post that was shared is kept as what the message
# says of it: the thing itself is not fetched, now or from history.
disable_xma_backfill: true
disable_xma_always: true
thread_backfill:
    # Every conversation of the inbox is read, not only the latest page of
    # them that Instagram gives a browser as it opens. Upstream reads no
    # further, for a Matrix client's room list; an index wants the
    # conversations themselves. A page of them is asked for every ten
    # seconds, five times as slowly as the connector's own caution.
    batch_count: -1
    batch_delay: 10s
`

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mearem-bridge-instagram <state directory>")
		os.Exit(2)
	}
	os.Exit(host.Run(host.Options{
		Network: &igconnector.IGConnector{}, NetworkConfig: config, StateDir: os.Args[1],
		Version: Version, In: os.Stdin, Out: os.Stdout, Log: os.Stderr,
	}))
}
