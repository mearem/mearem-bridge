// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package main

import (
	"testing"

	"go.mau.fi/mautrix-linkedin/pkg/connector"
	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
)

// The config is laid over the connector's own example as the host lays it,
// and what comes of it is one the connector accepts.
func TestTheConfigIsOneTheConnectorAccepts(t *testing.T) {
	network := &connector.LinkedInConnector{}
	example, data, _ := network.GetConfig()
	if err := yaml.Unmarshal([]byte(example), data); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(config), data); err != nil {
		t.Fatal(err)
	}
	cfg := network.Config
	if cfg.Sync.CreateLimit != 0 || cfg.Sync.UpdateLimit != 0 {
		t.Errorf("the conversations read are %+v", cfg.Sync)
	}
	// A conversation that is archived is still followed.
	if cfg.ArchiveTag == "" {
		t.Error("an archived conversation is no longer followed")
	}
	// A name is the person's or the company's, with no network after it.
	for params, want := range map[connector.DisplaynameParams]string{
		{FirstName: "Ann", LastName: "Lee"}:                       "Ann Lee",
		{Organization: "Acme"}:                                    "Acme",
		{FirstName: "Ann", LastName: "Lee", Organization: "Acme"}: "Acme",
	} {
		if got := cfg.FormatDisplayname(params); got != want {
			t.Errorf("%+v is called %q, not %q", params, got, want)
		}
	}
	// What the example has and this does not say is left as it was.
	if cfg.LogRedactedLoginResponses {
		t.Error("what LinkedIn answers a sign-in with is logged")
	}
}

// Nothing is asked of LinkedIn in a burst: a conversation's messages come
// through the queue, a request at a time, and never when it is first seen.
func TestHistoryIsAskedForSlowly(t *testing.T) {
	var cfg bridgeconfig.Config
	if err := yaml.Unmarshal([]byte(bridgeConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Backfill.MaxInitialMessages != 0 {
		t.Errorf("%d messages are fetched of every conversation as it is first seen", cfg.Backfill.MaxInitialMessages)
	}
	queue := cfg.Backfill.Queue
	if queue.BatchSize > 20 || queue.BatchDelay < 20 {
		t.Errorf("the queue: %+v", queue)
	}
}

// Signing in is by what a signed-in browser sends: the step says which
// headers of a request to www.linkedin.com it wants, and the session is
// nothing without the three that are required.
func TestSigningInAsksForABrowsersHeaders(t *testing.T) {
	network := &connector.LinkedInConnector{}
	login, err := network.CreateLogin(t.Context(), nil, connector.FlowIDCookies)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := login.(bridgev2.LoginProcessCookies); !ok {
		t.Fatal("the sign-in takes no cookies")
	}
	step, err := login.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if step.Type != bridgev2.LoginStepTypeCookies || step.CookiesParams == nil {
		t.Fatalf("the first step is %q", step.Type)
	}
	required := map[string]string{}
	for _, field := range step.CookiesParams.Fields {
		if field.Required && len(field.Sources) > 0 && field.Sources[0].Type == bridgev2.LoginCookieTypeRequestHeader {
			required[field.ID] = field.Sources[0].Name
		}
	}
	want := map[string]string{
		connector.CookieLoginCookieHeaderField:    "Cookie",
		connector.CookieLoginXLITrackField:        "X-LI-Track",
		connector.CookieLoginXLIPageInstanceField: "X-LI-Page-Instance",
	}
	if len(required) != len(want) {
		t.Errorf("required: %v", required)
	}
	for id, header := range want {
		if required[id] != header {
			t.Errorf("%s is read from %q", id, required[id])
		}
	}
}

// The ways in: a signed-in browser's headers, or the account's email and
// password, which is passed on as the connector has it.
func TestTheWaysIn(t *testing.T) {
	network := &connector.LinkedInConnector{}
	flows := map[string]bool{}
	for _, flow := range network.GetLoginFlows() {
		flows[flow.ID] = true
	}
	if !flows[connector.FlowIDCookies] || !flows[connector.FlowIDPassword] || len(flows) != 2 {
		t.Fatalf("the ways in are %v", flows)
	}
}
