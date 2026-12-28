// mearem-bridge: runs a mautrix bridge with no Matrix homeserver.
// Copyright (C) 2026 Turbo Labs, LLC. GNU AGPL v3 or later; see LICENSE.

package main

import (
	"errors"
	"testing"

	"go.mau.fi/mautrix-twitter/pkg/connector"
	"go.mau.fi/util/l10n"
	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2"
)

// The config is laid over the connector's own example as the host lays it,
// and what comes of it is one the connector accepts.
func TestTheConfigIsOneTheConnectorAccepts(t *testing.T) {
	network := &reader{&connector.TwitterConnector{}}
	example, data, _ := network.GetConfig()
	if err := yaml.Unmarshal([]byte(example), data); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(config), data); err != nil {
		t.Fatal(err)
	}
	cfg := network.Config
	// Every conversation, not the latest twenty.
	if cfg.ConversationSyncLimit != -1 {
		t.Errorf("the conversations read are %d", cfg.ConversationSyncLimit)
	}
	// What the example has and this does not say is left as it was.
	if !cfg.CacheSession || cfg.LogRedactedLoginResponses {
		t.Errorf("the example's own settings were lost: %+v", cfg)
	}
	if got := cfg.FormatDisplayname("annlee", "Ann Lee"); got != "Ann Lee" {
		t.Errorf("a person is called %q", got)
	}
	// The ids say "twitter", which is what the connector calls the network
	// and never changes; what a person reads is "X".
	if name := network.GetName(); name.NetworkID != "twitter" || name.DisplayName != "X" {
		t.Errorf("the network is %q, called %q", name.NetworkID, name.DisplayName)
	}
}

// The ways in: a signed-in browser's cookies; or the account's username and
// password, or its Google or Apple account, each of which wants a browser
// the connector drives unseen.
func TestTheWaysIn(t *testing.T) {
	network := &reader{&connector.TwitterConnector{}}
	flows := map[string]bool{}
	for _, flow := range network.GetLoginFlows() {
		flows[flow.ID] = true
	}
	for _, id := range []string{connector.LoginFlowIDCookies, connector.LoginFlowIDPassword, connector.LoginFlowIDGoogle, connector.LoginFlowIDApple} {
		if !flows[id] {
			t.Errorf("no way in called %q", id)
		}
	}
	if len(flows) != 4 {
		t.Errorf("the ways in are %v", flows)
	}
}

// By a browser: the step says where X's sign-in page is and which two
// cookies of it are the session. It names no site for them: they are the
// page's own.
func TestSigningInByABrowserAsksForItsSessionCookies(t *testing.T) {
	network := &reader{&connector.TwitterConnector{}}
	login, err := network.CreateLogin(t.Context(), nil, connector.LoginFlowIDCookies)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := login.(bridgev2.LoginProcessCookies); !ok {
		t.Fatal("the sign-in takes no cookies")
	}
	// The passcode is typed after them.
	if _, ok := login.(bridgev2.LoginProcessUserInput); !ok {
		t.Fatal("the sign-in takes nothing typed")
	}
	step, err := login.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if step.Type != bridgev2.LoginStepTypeCookies || step.CookiesParams == nil {
		t.Fatalf("the first step is %q", step.Type)
	}
	if step.CookiesParams.URL != "https://x.com/i/flow/login" {
		t.Errorf("the page is %q", step.CookiesParams.URL)
	}
	required := map[string]bool{}
	for _, field := range step.CookiesParams.Fields {
		source := field.Sources[0]
		if source.Type != bridgev2.LoginCookieTypeCookie || source.Name != field.ID || source.CookieDomain != "" {
			t.Errorf("%s is read from %+v", field.ID, source)
		}
		if field.Required {
			required[field.ID] = true
		}
	}
	if len(required) != 2 || !required["ct0"] || !required["auth_token"] {
		t.Errorf("required: %v", required)
	}
}

// The sign-in this program hands out is the connector's with the step that
// makes a passcode taken out, whichever way in was chosen.
func TestEverySignInIsTheOneThatMakesNoPasscode(t *testing.T) {
	network := &reader{&connector.TwitterConnector{}}
	for _, flow := range network.GetLoginFlows() {
		login, err := network.CreateLogin(t.Context(), nil, flow.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := login.(*signIn); !ok {
			t.Errorf("%s: the sign-in is a %T", flow.ID, login)
		}
	}
	if _, err := network.CreateLogin(t.Context(), nil, "no such way"); err == nil {
		t.Error("a way in the connector does not have was accepted")
	}
}

// The steps this program refuses are known by the connector's own names for
// what they say: both are still names it has, and they say what is thought.
func TestTheStepsRefusedAreOnesTheConnectorHas(t *testing.T) {
	said := map[string]string{}
	for _, entry := range l10n.Catalog(connector.L) {
		said[entry.Key] = entry.English
	}
	for key := range makesPasscode {
		if english, ok := said[key]; !ok {
			t.Errorf("the connector has no %q", key)
		} else if want := "Create your X Chat PIN below."; len(english) < len(want) || english[len(english)-len(want):] != want {
			t.Errorf("%q says %q", key, english)
		}
	}
	if len(makesPasscode) != 2 {
		t.Errorf("the steps refused are %v", makesPasscode)
	}
	// The step that asks for a passcode the account has is not one of them.
	for _, key := range []string{"mautrix-twitter:login.step.pin.instructions", "mautrix-twitter:login.step.pin.error.instructions"} {
		if _, ok := said[key]; !ok || makesPasscode[key] {
			t.Errorf("%q: known %v, refused %v", key, ok, makesPasscode[key])
		}
	}
}

// An account with no passcode is not given one: the sign-in ends, and says
// where one is chosen. Any other step is passed on as it came.
func TestAPasscodeIsNotMadeUp(t *testing.T) {
	asks := func(key string) *bridgev2.LoginStep {
		return &bridgev2.LoginStep{
			Type: bridgev2.LoginStepTypeUserInput, StepID: connector.LoginStepJuiceboxPIN,
			Instructions:    l10n.Message{Key: key, Text: "…"},
			UserInputParams: &bridgev2.LoginUserInputParams{Fields: []bridgev2.LoginInputDataField{{ID: "pin"}}},
		}
	}
	for key := range makesPasscode {
		login := &signIn{&connector.TwitterLogin{}}
		if step, err := login.unlessItMakesAPasscode(asks(key), nil); step != nil || !errors.Is(err, errNoPasscode) {
			t.Errorf("%s: went on with %v, %v", key, step, err)
		}
	}
	login := &signIn{&connector.TwitterLogin{}}
	has := asks("mautrix-twitter:login.step.pin.instructions")
	if step, err := login.unlessItMakesAPasscode(has, nil); step != has || err != nil {
		t.Errorf("the account's own passcode was not asked for: %v, %v", step, err)
	}
	failed := errors.New("X said no")
	if step, err := login.unlessItMakesAPasscode(nil, failed); step != nil || err != failed {
		t.Errorf("a failure became %v, %v", step, err)
	}
}
