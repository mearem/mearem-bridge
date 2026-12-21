# mearem-bridge

The open-source part of [mearem](https://mearem.com), the Mac app that gives
your AI a memory of every LinkedIn, email and WhatsApp conversation, kept on
your own Mac.

[mearem.com](https://mearem.com) · [Connect WhatsApp to mearem](https://mearem.com/guides/whatsapp) · [Privacy](https://mearem.com/privacy#whatsapp)

Runs a bridge from the Matrix ecosystem ([mautrix](https://github.com/mautrix),
on `bridgev2`) with **no Matrix homeserver**: the bridge's Matrix side is
replaced by a stand-in that turns the rooms and events the bridge would have
sent to a server into plain chat events, and hands them to the program that
started it.

It is the part of [mearem](https://mearem.com) that reads a chat network
directly. mearem is a Mac app that keeps an index of your own mail and chats
on your own Mac; this program is how it can read your WhatsApp account as a
linked device, without Beeper or any server in between.

## What it does and does not do

- It opens **no listener**. It talks to the program that started it over its
  standard input and output, and to the chat network; nothing else.
- It stops when its input closes, so it never outlives what started it.
- It reads. It has no method that sends a message.
- Attachments are kept by name only: nothing is downloaded, and nobody's
  avatar is fetched.
- Sessions (the keys of the linked device) are kept in the state directory
  you name, in SQLite, unencrypted. Protect that directory as you would the
  account.

Using a chat network this way may be against its terms of service, and an
account can be restricted for it. That is yours to weigh.

## Networks

| Program | Network | Connector |
|---|---|---|
| `mearem-bridge-whatsapp` | WhatsApp | `go.mau.fi/mautrix-whatsapp` v0.2612.0 |

## Building

Go 1.26 or later (an older `go` fetches it) and a C compiler:

    ./build.sh          # writes bin/mearem-bridge-whatsapp
    ./notices.sh        # writes bin/THIRD-PARTY-NOTICES.txt, to hand on with the programs
    GOEXPERIMENT=jsonv2 go test ./...

## The protocol

One JSON object a line. `mearem-bridge-whatsapp <state directory>`, then:

    → {"id": 1, "method": "hello", "params": {"protocol": 1}}
    ← {"id": 1, "result": {"protocol": 1, "network": "whatsapp", "name": "WhatsApp", "version": "…"}}
    → {"id": 2, "method": "subscribe", "params": {"since": ""}}
    ← {"method": "events", "params": {"events": [ … ], "cursor": "ab12cd-200"}}
    → {"method": "ack", "params": {"cursor": "ab12cd-200"}}

| Method | |
|---|---|
| `hello {protocol}` | Refused if the protocol is not this one. |
| `accounts` | The accounts signed in: `account_id`, `user_name`, `status`. |
| `subscribe {since}` | Send every event after the cursor, a batch at a time. |
| `ack {cursor}` | The batch that came with this cursor is stored: send the next. |
| `login.flows`, `login.start {flow_id}`, `login.wait`, `login.submit {input}`, `login.cookies {cookies}`, `login.cancel` | bridgev2's login steps, passed through as they are (a QR code, a field, cookies). |
| `logout {account_id}` | Signs out, and removes the linked device at the network. |

An event is kept until it is acknowledged, so a reader that stops half way
loses nothing; it may be sent the same event twice and must store it once.
The events are described in `host/events.go`. Ids name the network and the
account: an account is `whatsapp:<number>`, a chat `whatsapp:<number>:<the
network's id of the chat>`, a person `whatsapp:<the network's id of them>`.

## Licence

GNU Affero General Public License, version 3 or later (`LICENSE`), as the
connectors it links are. Copyright © 2026 Turbo Labs, LLC.

mearem itself is a separate program and is not covered by this licence: it
starts this one and reads its output. Each version of mearem carries a tagged
version of this program, names it in its Acknowledgements, and links to the
source at that tag here.

## Questions and problems

Open an issue here for this program. For the Mac app, write to
support@mearem.com. Please report a security problem by email, not in an
issue.
