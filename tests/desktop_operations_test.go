package tests

import (
	"encoding/json"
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
	resource := resourceString(t, h.Run(t, "resource", "add", "test-db", "--purpose", "Integration service", "--endpoint", "postgres://app@db.internal/app", "--json").Success(t), "id")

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
	if _, err := core.ChangeEnv(ctx, project, "", app.EnvChange{Variant: "dev", Set: map[string]string{"DB_PASSWORD": "{{secret.test-db:login}}"}}); err != nil {
		t.Fatal(err)
	}
	view, err := core.DesktopSecrets(ctx, project)
	if err != nil || len(view.Bindings) != 1 || view.Bindings[0].Ref() != "test-db:login" || len(view.Resources) != 1 ||
		len(view.Providers) != 1 || !slices.Equal(app.BindingUsers(view.Project, view.Bindings[0]), []string{"variant dev"}) ||
		view.Endpoints["test-db"].URI != "postgres://app@db.internal/app" ||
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

	// The Resources page reads endpoints without contacting the service and
	// edits only this device's override.
	if _, err := core.SetDesktopResourceOverride(ctx, project, resource, "postgres://app@127.0.0.1:15432/app", false); err != nil {
		t.Fatal(err)
	}
	fleet, err := core.DesktopFleetView(ctx, project, resource)
	if err != nil || len(fleet.Resources) != 1 || fleet.Selected == nil || fleet.Selected.Endpoint.Source != "override" ||
		fleet.Resources[0].Override != "postgres://app@127.0.0.1:15432/app" {
		t.Fatalf("desktop Resources view: %+v, %v", fleet, err)
	}
	if _, err := core.SetDesktopResourceOverride(ctx, project, resource, "", true); err != nil {
		t.Fatal(err)
	}
	if fleet, err = core.DesktopFleetView(ctx, project, resource); err != nil || fleet.Selected.Endpoint.Source != "resource" {
		t.Fatalf("cleared override: %+v, %v", fleet, err)
	}
}
