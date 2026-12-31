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
or your Signal account as a linked device, your Telegram account as one more
of its devices, or your messages on Instagram, on X or on LinkedIn as a
browser you signed in with, without Beeper or any server in between.

## What it does and does not do

- It opens **no listener**. It talks to the program that started it over its
  standard input and output, and to the chat network; nothing else.
- It stops when its input closes, so it never outlives what started it.
- It reads. It has no method that sends a message.
- For Telegram, which keeps a draft for each chat with the account, it can
  put text in a chat's message box, unsent (`draft`). The draft waits there
  on every device of the account until its owner sends it, changes it or
  clears it in Telegram. A draft its owner wrote is left as it is.
- Attachments are kept by name only: nothing is downloaded, and nobody's
  avatar is fetched.
- A message its sender set to disappear is deleted here when its time is
  up: the reader is told to delete it, as it is told of any other delete.
- Sessions (the keys of the linked device, or a browser's cookies, and for X
  the keys of the account's encrypted conversations) are kept in the state
  directory you name, in SQLite, unencrypted. Protect that directory as you
  would the account. For Signal it also holds what the phone transferred of
  the account's history, until it has been read.

Using a chat network this way may be against its terms of service, and an
account can be restricted for it. That is yours to weigh.

## Networks

| Program | Network | Connector |
|---|---|---|
| `mearem-bridge-whatsapp` | WhatsApp | `go.mau.fi/mautrix-whatsapp` v0.2612.0 |
| `mearem-bridge-telegram` | Telegram | `go.mau.fi/mautrix-telegram` v0.2612.0 |
| `mearem-bridge-instagram` | Instagram | `go.mau.fi/mautrix-meta` v0.2612.0 (its `igconnector`) |
| `mearem-bridge-x` | X (Twitter) | `go.mau.fi/mautrix-twitter` v0.2612.0 |
| `mearem-bridge-signal` | Signal | `go.mau.fi/mautrix-signal` v0.2612.0, with [libsignal](https://github.com/signalapp/libsignal) v0.109.3 |
| `mearem-bridge-linkedin` | LinkedIn | `go.mau.fi/mautrix-linkedin` at `095f5815` (2026-12-22), the first on this `bridgev2`; no release has it yet |

Telegram asks every program that speaks its API to name itself with an
`api_id` and `api_hash` of its own, which whoever distributes the program
gets at [my.telegram.org/apps](https://my.telegram.org/apps). None is in this
repository: `mearem-bridge-telegram` takes them from its environment,
`MEAREM_TELEGRAM_API_ID` and `MEAREM_TELEGRAM_API_HASH`, and does not start
without them. Secret chats, which Telegram keeps on the device they were
started on, it cannot read.

Signal is read as a linked device: the phone scans a code (Signal, then
Settings, then Linked devices), and this program is listed there as
`mearem`. Signal's servers keep no history, so a linked device has only what
the phone transfers to it as it is linked, if its owner agrees to that on the
phone, and what is said from then on. `mearem-bridge-signal` asks for the
transfer, waits up to an hour for it, and keeps it in the state directory.
It is the one program here with something native built in besides SQLite:
libsignal, Signal's own library, in Rust and under the AGPL (version 3
only), built from Signal's source by `libsignal.sh` at the version the
connector names. The connector's authors note that an exception to
libsignal's licence would have to be had from Signal; none is needed or
claimed here, since this program is under the AGPL as a whole.

Instagram has no linked devices. `mearem-bridge-instagram` is signed in one
of three ways, as its connector offers them: with the session cookies of a
browser signed in to instagram.com, handed over once with `login.cookies`
(`sessionid`, `csrftoken` and `ds_user_id`, and five more if the browser has
them); or with the account's username and password, typed into whatever
started the program and passed to Instagram's own sign-in, the web one
(`instagram-password`) or the Android app's (`android`). The program keeps
no password, only the session Instagram answers with. The session is ended
by Instagram when it chooses, and the account then says `bad_credentials`
until it is signed in again. The browser's way is the one mearem uses, and
the one that has been tried on an account.

X has no linked devices either. `mearem-bridge-x` is signed in with the
session cookies of a browser signed in to x.com, handed over once with
`login.cookies` (`ct0` and `auth_token`). X then asks for the passcode of the
account's Chat, with `login.submit` (`pin`): X keeps the keys of the
account's encrypted conversations under it, and they are recovered with it,
once. The program keeps the keys and not the passcode. An account that never
opened Chat at X has no passcode and no keys, and the connector would make
both and register them at X: this program does not, and says where a
passcode is chosen. (The step is known by what the connector found when the
cookies were taken; had X not answered it then, the connector would ask for
a passcode as if there were one and make one when it is typed, which is not
caught.) The connector's other ways in, by username and password or by a
Google or Apple account, want a browser it drives unseen and are passed on as
they are; they have not been tried. The program calls the network `twitter`
in its ids, as the connector does, and `X` by name.

LinkedIn has no linked devices. `mearem-bridge-linkedin` is signed in with
what a browser signed in to linkedin.com sends with its requests to
`www.linkedin.com`, handed over once with `login.cookies`: the `Cookie`
header, the `X-LI-Track` and `X-LI-Page-Instance` headers, and the browser's
own `User-Agent` (and `Sec-Ch-Ua` headers, if it sends them) so that the
program goes on naming itself as that browser did. The `cookies` step says
which, as bridgev2 describes it. The session is that browser's: signing out
there, or LinkedIn ending it, ends it here, and the account then says
`bad_credentials` until it is signed in again. The connector's other way in,
the account's email and password (`password`), is passed on as it is; it is
not the one mearem uses.

## How much history is read

All of it that the network gives, slowly. A chat's latest messages are read
when the chat is first seen; the rest is read backwards through bridgev2's
backfill queue, a hundred messages a request and one chat at a time, and goes
on from where it was after a restart.

- **WhatsApp** gives a newly linked device about a year. What the phone says
  it kept back is then asked of it, fifty messages a request, while the phone
  is reachable (`backwards_on_demand`).
- **Telegram** keeps everything. Every chat of the account is read; a chat of
  two and an ordinary group to their beginning, and a supergroup to its
  latest 5,000 messages. A broadcast channel is left out: nothing of it is
  passed on, and the reader is told to drop what it held of one
  (`left_out`). The bridge still syncs it, having no setting not to, and is
  asked for one batch of its history at most.
- **Signal** keeps none on its servers. What the phone transferred when the
  device was linked is all there is, and reading it asks Signal for nothing:
  it is on this Mac's disk by then. A phone that does not offer a transfer,
  or an owner who declines it, leaves only what is said afterwards. An
  attachment, a sticker or a person's picture is never fetched.
- **Instagram** gives a browser the latest page of its conversations as it
  opens, each with its latest messages; the rest of the inbox is then asked
  for, a page every ten seconds. A reel, a story or a post that was shared
  is kept as what the message says of it and is not fetched. A person's
  picture is fetched once, from Instagram's media servers, and dropped: the
  connector has no setting not to.
- **X** gives the conversations of Chat a page at a time, and the ones it
  still keeps the old way from an inbox of their own, every page of it
  (`conversation_sync_limit: -1`; upstream stops at twenty conversations),
  asked one after another with no pause the connector offers. A person's
  picture is fetched once, from X's media servers, and dropped, as for
  Instagram.

- **LinkedIn** is asked for nothing in a burst. Every conversation of the
  inbox is there when the account is connected, with nothing in it: no
  messages are fetched as a conversation is first seen. They follow through
  the queue, the newest conversation first, twenty messages a request and a
  request every 20 seconds. A person's picture is fetched once, from
  LinkedIn's media servers, and dropped, as for Instagram. The connector
  lists the primary inbox: a conversation archived later goes on being
  read (`archive_tag`), but one that was already archived, or is under
  "Other", when the account is connected is not found until something is
  said in it.

## Building

Go 1.26 or later (an older `go` fetches it) and a C compiler; and for
Signal's libsignal, Rust (`rustup`, which fetches the compiler libsignal
names), CMake, `protoc` and a C++ compiler:

    ./build.sh          # writes bin/mearem-bridge-whatsapp, -telegram, -signal, -instagram, -x and -linkedin
    ./notices.sh        # writes bin/THIRD-PARTY-NOTICES.txt, to hand on with the programs
    LIBRARY_PATH=$(./libsignal.sh) GOEXPERIMENT=jsonv2 go test ./...

`libsignal.sh` builds libsignal once, from Signal's repository at the tag and
commit written in it, into `~/Library/Caches/mearem-bridge` (or
`LIBSIGNAL_CACHE`), and prints where the library is. The first build takes
some minutes.

## The protocol

One JSON object a line. `mearem-bridge-whatsapp <state directory>` (or
`-telegram`, `-signal`, `-instagram`, `-x`, `-linkedin`), then:

    → {"id": 1, "method": "hello", "params": {"protocol": 1}}
    ← {"id": 1, "result": {"protocol": 1, "network": "whatsapp", "name": "WhatsApp", "version": "…", "drafts": false}}
    → {"id": 2, "method": "subscribe", "params": {"since": ""}}
    ← {"method": "events", "params": {"events": [ … ], "cursor": "ab12cd-200"}}
    → {"method": "ack", "params": {"cursor": "ab12cd-200"}}

| Method | |
|---|---|
| `hello {protocol}` | Refused if the protocol is not this one. |
| `accounts` | The accounts signed in: `account_id`, `user_name`, `status`. |
| `subscribe {since, hold}` | Send every event after the cursor, a batch at a time. `hold` names accounts whose chats and messages are not to be sent for now: they are kept, however far the cursor goes, and sent once a later `subscribe` no longer names the account. What an account says of itself (its name, its state) is sent all the same. |
| `ack {cursor}` | The batch that came with this cursor is stored: send the next. |
| `login.flows`, `login.start {flow_id}`, `login.wait`, `login.submit {input}`, `login.cookies {cookies}`, `login.cancel` | bridgev2's login steps, passed through as they are (a QR code, a field, cookies). WhatsApp's is a QR code (`qr`), and so is Signal's; Telegram's is a QR code (`qr`) or the account's number and the code Telegram sends (`phone`), either followed by the account's password if it has one. Instagram's is a signed-in browser's cookies (`instagram`), or the account's username and password (`instagram-password`, `android`) and what Instagram asks after them. X's is a signed-in browser's cookies (`cookies`), then the passcode of the account's Chat. LinkedIn's is a signed-in browser's headers (`cookies`). |
| `logout {account_id}` | Signs out, and removes the linked device at the network. |
| `draft {account_id, chat_id, text, replaces}` | Only where `hello` answered `"drafts": true` (Telegram). Puts the text in the chat's message box at the network, unsent, and answers `{"saved": true}`. If a draft is there that is neither this text nor one of `replaces` (what the reader put there before), it is its owner's own: it is left, and the answer is `{"saved": false}`. A forum's topic takes none yet. |

An `error` is what went wrong in words for a person: a connector's refusal
is given without the code it files it under.

An event is kept until it is acknowledged, so a reader that stops half way
loses nothing; it may be sent the same event twice and must store it once.
The events are described in `host/events.go`. A chat of two is titled by
the other person, and a group nobody named by the others in it ("Ann Lee,
Bob Wu and 3 others"). Ids name the network and the
account: an account is `whatsapp:<number>`, a chat `whatsapp:<number>:<the
network's id of the chat>`, a person `whatsapp:<the network's id of them>`.

## Licence

GNU Affero General Public License, version 3 or later (`LICENSE`), as the
connectors it links are. Copyright © 2026 Turbo Labs, LLC. `mearem-bridge-signal`
also has libsignal built in, which Signal licenses under version 3 of the
AGPL only: that program as built is under version 3.

mearem itself is a separate program and is not covered by this licence: it
starts this one and reads its output. Each version of mearem carries a tagged
version of this program, names it in its Acknowledgements, and links to the
source at that tag here.

## Questions and problems

Open an issue here for this program. For the Mac app, write to
support@mearem.com. Please report a security problem by email, not in an
issue.
