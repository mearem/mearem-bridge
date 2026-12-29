// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package main

import (
	"testing"

	"go.mau.fi/mautrix-signal/pkg/connector"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
)

// The config is laid over the connector's own example as the host lays it,
// and what comes of it is one the connector accepts.
func TestTheConfigIsOneTheConnectorAccepts(t *testing.T) {
	network := &connector.SignalConnector{}
	example, data, _ := network.GetConfig()
	if err := yaml.Unmarshal([]byte(example), data); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(config), data); err != nil {
		t.Fatal(err)
	}
	cfg := network.Config
	// What the phone lists this Mac as.
	if cfg.DeviceName != "mearem" {
		t.Errorf("the phone lists the device as %q", cfg.DeviceName)
	}
	// The phone is asked for the contacts, and nobody's picture is taken from them.
	if !cfg.SyncContactsOnStartup || cfg.UseContactAvatars || cfg.NoteToSelfAvatar != "" {
		t.Errorf("contacts: asked for %v, pictures %v, own chat's %q", cfg.SyncContactsOnStartup, cfg.UseContactAvatars, cfg.NoteToSelfAvatar)
	}
	// A person is called what the owner calls them before what they call
	// themselves, and by their number when nobody calls them anything.
	profile := types.Profile{Name: "annie"}
	for person, want := range map[*types.Recipient]string{
		{ContactName: "Ann Lee", Nickname: "Annie L", Profile: profile, E164: "+14155550111"}: "Ann Lee",
		{Nickname: "Annie L", Profile: profile, E164: "+14155550111"}:                         "Annie L",
		{Profile: profile, E164: "+14155550111"}:                                              "annie",
		{E164: "+14155550111"}:                                                                "+14155550111",
		{}:                                                                                    "Unknown user",
	} {
		if got := cfg.FormatDisplayname(person, ""); got != want {
			t.Errorf("%+v is called %q, not %q", person, got, want)
		}
	}
	// Someone known by a username alone is called by it.
	if got := cfg.FormatDisplayname(&types.Recipient{}, "ann.01"); got != "@ann.01" {
		t.Errorf("someone with a username alone is called %q", got)
	}
}

// What the phone transferred is on this Mac's disk: its history is read
// through the queue as every network's is, with no wait worth the name.
// (That the phone is asked for it at all is the host's doing: the connector
// asks for a transfer only of a bridge whose backfill is on.)
func TestHistoryIsReadFromWhatThePhoneTransferred(t *testing.T) {
	var cfg bridgeconfig.Config
	if err := yaml.Unmarshal([]byte(bridgeConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Backfill.Queue.BatchDelay != 1 {
		t.Errorf("the queue waits %d seconds between batches", cfg.Backfill.Queue.BatchDelay)
	}
}

// The one way in is a code the phone scans.
func TestTheWayInIsACodeToScan(t *testing.T) {
	network := &connector.SignalConnector{}
	flows := network.GetLoginFlows()
	if len(flows) != 1 || flows[0].ID != "qr" {
		t.Fatalf("the ways in are %+v", flows)
	}
	login, err := network.CreateLogin(t.Context(), nil, "qr")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := login.(bridgev2.LoginProcessDisplayAndWait); !ok {
		t.Fatal("the sign-in shows nothing to scan")
	}
}

// Nothing is downloaded to be kept by name: the connector is one the host
// can tell to leave media where the network keeps it.
func TestTheConnectorCanLeaveMediaWhereItIs(t *testing.T) {
	var network bridgev2.NetworkConnector = &connector.SignalConnector{}
	if _, ok := network.(bridgev2.DirectMediableNetwork); !ok {
		t.Fatal("the connector downloads every attachment")
	}
}
