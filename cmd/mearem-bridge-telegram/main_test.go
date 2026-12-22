// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package main

import (
	"testing"

	"go.mau.fi/mautrix-telegram/pkg/connector"
	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
)

// What Telegram knows this program by is given to it, and without it there
// is nothing to start: a connector with the example's api_id signs nobody in.
func TestTheClientIsTheEnvironmentsOrThereIsNone(t *testing.T) {
	for _, c := range [][2]string{{"", "abc"}, {"none", "abc"}, {"0", "abc"}, {"-4", "abc"}, {"12345", ""}, {"12345", "  "}} {
		if _, err := networkConfig(c[0], c[1], "v1"); err == nil {
			t.Errorf("api_id %q and api_hash %q were taken", c[0], c[1])
		}
	}
	if _, err := networkConfig(" 12345 ", " abc ", "v1"); err != nil {
		t.Fatal(err)
	}
}

// The config is laid over the connector's own example as the host lays it,
// and what comes of it is one the connector accepts.
func TestTheConfigIsOneTheConnectorAccepts(t *testing.T) {
	network := &connector.TelegramConnector{}
	example, data, _ := network.GetConfig()
	if err := yaml.Unmarshal([]byte(example), data); err != nil {
		t.Fatal(err)
	}
	// A hash that YAML would read as something other than text, were it not quoted.
	laid, err := networkConfig("12345", "0123456789e1", "v0.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if err = yaml.Unmarshal([]byte(laid), data); err != nil {
		t.Fatal(err)
	}
	if err = network.ValidateConfig(); err != nil {
		t.Fatal(err)
	}
	cfg := network.Config
	if cfg.APIID != 12345 || cfg.APIHash != "0123456789e1" {
		t.Errorf("the client is %d %q", cfg.APIID, cfg.APIHash)
	}
	if cfg.DeviceInfo.DeviceModel != "mearem" || cfg.DeviceInfo.AppVersion != "v0.2.0" {
		t.Errorf("the device is %+v", cfg.DeviceInfo)
	}
	if cfg.Sync.CreateLimit != -1 || cfg.Sync.UpdateLimit != -1 || !cfg.Sync.DirectChats {
		t.Errorf("the chats read are %+v", cfg.Sync)
	}
	if cfg.Takeout.DialogSync || cfg.Takeout.ForwardBackfill || cfg.Takeout.BackwardBackfill {
		t.Errorf("a data export is asked for: %+v", cfg.Takeout)
	}
	if cfg.BridgeCommunities || cfg.AnimatedSticker.Target != "disable" {
		t.Errorf("communities %v, stickers %q", cfg.BridgeCommunities, cfg.AnimatedSticker.Target)
	}
	// What the example has and this does not say is left as it was.
	if cfg.MaxTelegramDelete != 95 || cfg.Ping.IntervalSeconds != 30 {
		t.Errorf("the example's own settings were lost: %d, %d", cfg.MaxTelegramDelete, cfg.Ping.IntervalSeconds)
	}
}

// How much history is read at once, and of what, is the bridge's to be told.
func TestTheHistoryReadAtOnceIsSmallAndBigGroupsAreBounded(t *testing.T) {
	var cfg bridgeconfig.Config
	if err := yaml.Unmarshal([]byte(bridgeConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Backfill.MaxInitialMessages != 200 || cfg.Backfill.MaxCatchupMessages != 5000 {
		t.Errorf("history: %+v", cfg.Backfill)
	}
	// A chat of two is read to its beginning; a supergroup is not, and a channel, which is left out, is asked for least.
	queue := cfg.Backfill.Queue
	if queue.BatchDelay != 5 || queue.GetOverride("supergroup") != 50 || queue.GetOverride("channel") != 1 {
		t.Errorf("the queue: %+v", queue)
	}
}
