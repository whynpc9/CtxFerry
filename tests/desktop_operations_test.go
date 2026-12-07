package tests

import (
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/providertest"
)

func TestDesktopCredentialAndResourceActions(t *testing.T) {
	h := gitHarness(t)
	ctx := t.Context()
	bound := bind(t, h, "--slug=checkout")
	project := obj(t, bound, "project")["id"].(string)
	h.Run(t, "profile", "create", "dev", "--json").Success(t)
	resource := resourceString(t, h.Run(t, "resource", "add", "test-db", "--purpose", "Integration service", "--json").Success(t), "id")

	profile := provider.Profile{Provider: "fake", Name: "team", Method: "machine"}
	ref := provider.Locator{ProjectID: "backend", Environment: "sandbox", Path: "/apps", Key: "BACKEND_DB"}
	fake := &providertest.Fake{
		Methods: []provider.MethodCapabilities{{Method: profile.Method}},
		Entries: map[providertest.Reference]string{{Profile: profile, Locator: ref}: dbPassword},
	}
	core := app.App{DataDir: h.DataDir, Providers: provider.Services{
		Adapters: map[string]provider.Adapter{profile.Provider: fake}, Credentials: &providertest.MemoryStore{},
	}}
	if _, err := core.AddProvider(ctx, "team", app.NamedProvider{Provider: "fake", Method: "machine", ProjectID: "backend", Environment: "sandbox"}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.BindSecret(ctx, project, "", app.SecretBindInput{Alias: "login", From: "fake://team/apps#BACKEND_DB", Resource: "test-db"}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ChangeProfile(ctx, project, "", "dev", app.ProfileChange{SetEnv: map[string]string{"DB_PASSWORD": "{{secret.test-db:login}}"}}); err != nil {
		t.Fatal(err)
	}
	view, err := core.DesktopSecrets(ctx, project)
	if err != nil || len(view.Bindings) != 1 || view.Bindings[0].Ref() != "test-db:login" || len(view.Resources) != 1 ||
		len(view.Providers) != 1 || len(view.Profiles) != 1 || !slices.Equal(view.Profiles[0].Secrets, []string{"test-db:login"}) ||
		fake.LoginCount() != 0 || len(fake.Lookups()) != 0 {
		t.Fatalf("desktop secret metadata: %+v, %v", view, err)
	}
	check := func(code string) app.SecretStatus {
		t.Helper()
		report, err := core.StatusSecret(ctx, project, "", "dev", "test-db:login")
		if (code == "" && err != nil) || (code != "" && (err == nil || app.Classify(err).Code != code)) {
			t.Fatalf("check returned unexpected status code: %v", err)
		}
		wire, _ := json.Marshal(report)
		if strings.Contains(string(wire), dbPassword) || strings.Contains(string(wire), providertest.SyntheticSession) {
			t.Fatal("status exposed provider data")
		}
		return report.Secrets[0]
	}
	signedOut := check("authentication-required")
	if signedOut.Authenticated == nil || *signedOut.Authenticated || signedOut.EntryRetrievable != nil {
		t.Fatal("signed-out state conflated authentication and entry readability")
	}
	if _, err := core.LoginNamedProvider(ctx, "team"); err != nil {
		t.Fatal(err)
	}
	if available := check(""); available.EntryRetrievable == nil || !*available.EntryRetrievable ||
		!slices.Equal(fake.Lookups(), []providertest.Reference{{Profile: profile, Locator: ref}}) {
		t.Fatal("entry check did not use the exact binding")
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	h.Run(t, "resource", "route", "test-db", "localhost:5432", "--proxy", listener.Addr().String(), "--json").Success(t)
	fleet, err := core.DesktopFleetView(ctx, project, resource)
	if err != nil || fleet.Probe == nil || fleet.Probe.Scope.Kind != "proxy-endpoint" ||
		fleet.Probe.Scope.Target != listener.Addr().String() || len(fleet.Devices) != 1 || len(fleet.Devices[0].Observations) != 0 {
		t.Fatalf("passive fleet route and observation metadata: %+v, %v", fleet, err)
	}
	h.Run(t, "resource", "route", "test-db", "--clear", "--json").Success(t)
	h.Run(t, "resource", "route", "test-db", listener.Addr().String(), "--json").Success(t)
	if _, err := core.ProbeDesktopResource(ctx, *fleet.Probe); err == nil || app.Classify(err).Code != "selection-changed" {
		t.Fatalf("obsolete probe target was accepted: %v", err)
	}
	fleet, err = core.DesktopFleetView(ctx, project, resource)
	if err != nil || fleet.Probe == nil || len(fleet.Devices[0].Observations) != 0 {
		t.Fatalf("reading the route performed or recorded a probe: %+v, %v", fleet, err)
	}
	observation, err := core.ProbeDesktopResource(ctx, *fleet.Probe)
	if err != nil || observation.Status != "reachable" || observation.ServiceVerified {
		t.Fatalf("local TCP probe: %+v, %v", observation, err)
	}
	fleet, err = core.DesktopFleetView(ctx, project, resource)
	if err != nil || len(fleet.Devices[0].Observations) != 1 || fleet.Devices[0].Observations[0].ID != observation.ID {
		t.Fatal("desktop did not reread its persisted observation", err)
	}
}
