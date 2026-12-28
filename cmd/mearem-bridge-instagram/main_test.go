// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package main

import (
	"testing"
	"time"

	"go.mau.fi/mautrix-meta/pkg/igconnector"
	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2"
)

// The config is laid over the connector's own example as the host lays it,
// and what comes of it is one the connector accepts.
func TestTheConfigIsOneTheConnectorAccepts(t *testing.T) {
	network := &igconnector.IGConnector{}
	example, data, _ := network.GetConfig()
	if err := yaml.Unmarshal([]byte(example), data); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(config), data); err != nil {
		t.Fatal(err)
	}
	cfg := network.Config
	// Every conversation, a page at a time and no faster than this.
	if cfg.ThreadBackfill.BatchCount != -1 || !cfg.ThreadBackfill.Enabled() || cfg.ThreadBackfill.BatchDelay < 10*time.Second {
		t.Errorf("the conversations read are %+v", cfg.ThreadBackfill)
	}
	// Nothing is fetched that is not a message, and no connection is kept for typing.
	if !cfg.DisableTyping || !cfg.DisableXMABackfill || !cfg.DisableXMAAlways {
		t.Errorf("typing %v, shared posts %v and %v", cfg.DisableTyping, cfg.DisableXMABackfill, cfg.DisableXMAAlways)
	}
	// What the example has and this does not say is left as it was.
	if cfg.LogRedactedLoginResponses || cfg.ForceRefreshIntervalSeconds != 72000 {
		t.Errorf("the example's own settings were lost: %+v", cfg)
	}
	if got := cfg.FormatDisplayname(igconnector.DisplaynameParams{DisplayName: "Ann Lee", Username: "annlee"}); got != "Ann Lee" {
		t.Errorf("a person is called %q", got)
	}
}

// The ways in: a signed-in browser's cookies, or the account's username and
// password, by Instagram's web sign-in or its Android one.
func TestTheWaysIn(t *testing.T) {
	network := &igconnector.IGConnector{}
	flows := map[string]bool{}
	for _, flow := range network.GetLoginFlows() {
		flows[flow.ID] = true
	}
	for _, id := range []string{igconnector.FlowIDCookies, igconnector.FlowIDWebNative, igconnector.FlowIDAndroidNative} {
		if !flows[id] {
			t.Errorf("no way in called %q", id)
		}
	}
	if len(flows) != 3 {
		t.Errorf("the ways in are %v", flows)
	}
}

// By a browser: the step says which cookies of instagram.com it wants, and
// the session is nothing without the three that are required.
func TestSigningInByABrowserAsksForItsSessionCookies(t *testing.T) {
	network := &igconnector.IGConnector{}
	login, err := network.CreateLogin(t.Context(), nil, igconnector.FlowIDCookies)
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
	required := map[string]bool{}
	for _, field := range step.CookiesParams.Fields {
		source := field.Sources[0]
		if source.Type != bridgev2.LoginCookieTypeCookie || source.CookieDomain != "instagram.com" {
			t.Errorf("%s is read from %+v", field.ID, source)
		}
		if field.Required {
			required[field.ID] = true
		}
	}
	if len(required) != 3 || !required["sessionid"] || !required["csrftoken"] || !required["ds_user_id"] {
		t.Errorf("required: %v", required)
	}
}

// By password: two fields, the second kept from view. Instagram may then ask
// for more, which are further steps the host passes on.
func TestSigningInByPasswordAsksForTheTwo(t *testing.T) {
	network := &igconnector.IGConnector{}
	for _, id := range []string{igconnector.FlowIDWebNative, igconnector.FlowIDAndroidNative} {
		login, err := network.CreateLogin(t.Context(), nil, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := login.(bridgev2.LoginProcessUserInput); !ok {
			t.Errorf("%s takes nothing typed", id)
		}
		step, err := login.Start(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if step.Type != bridgev2.LoginStepTypeUserInput || step.UserInputParams == nil || len(step.UserInputParams.Fields) != 2 {
			t.Fatalf("%s: the first step is %+v", id, step)
		}
		if fields := step.UserInputParams.Fields; fields[0].Type != bridgev2.LoginInputFieldTypeUsername || fields[1].Type != bridgev2.LoginInputFieldTypePassword {
			t.Errorf("%s: the fields are %+v", id, fields)
		}
	}
}
