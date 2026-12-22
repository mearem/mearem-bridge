package main

import (
	"testing"

	"go.mau.fi/mautrix-telegram/pkg/connector"
	"go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

func portal(id networkid.PortalID, meta any) *bridgev2.Portal {
	return &bridgev2.Portal{Portal: &database.Portal{PortalKey: networkid.PortalKey{ID: id}, Metadata: meta}}
}

// A broadcast channel is left out; a supergroup, which has the same kind of
// id, an ordinary group and a chat of two are read.
func TestOnlyABroadcastChannelIsLeftOut(t *testing.T) {
	channel := ids.MakePortalID(ids.PeerTypeChannel, 100)
	for name, c := range map[string]struct {
		portal *bridgev2.Portal
		out    bool
	}{
		"a channel":          {portal(channel, &connector.PortalMetadata{}), true},
		"a supergroup":       {portal(channel, &connector.PortalMetadata{IsSuperGroup: true}), false},
		"a topic of a forum": {portal(ids.MakeTopicPortalID(100, 7), &connector.PortalMetadata{}), false},
		"an ordinary group":  {portal(ids.MakePortalID(ids.PeerTypeChat, 100), &connector.PortalMetadata{}), false},
		"a chat of two":      {portal(ids.MakePortalID(ids.PeerTypeUser, 100), &connector.PortalMetadata{}), false},
		// What kind it is is not known yet: it is not dropped on a guess.
		"a channel not described yet": {portal(channel, nil), false},
	} {
		if got := leaveOut(c.portal); got != c.out {
			t.Errorf("%s: left out %v, want %v", name, got, c.out)
		}
	}
}
