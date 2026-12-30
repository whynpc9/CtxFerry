package main

import (
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
)

func TestNavigateCredentialsAndFleet(t *testing.T) {
	p := app.Project{ID: "project", Slug: "integration"}
	local := app.Device{ID: "local", Name: "desktop-test", OS: "darwin", Arch: "arm64"}
	resource := app.Resource{ID: "db", ResourceSpec: app.ResourceSpec{Identity: "test-database", Purpose: "Integration checks", Endpoint: "postgres://app@db.internal:5432/app"}}
	binding := app.SecretBinding{ID: "binding", Resource: "test-database", SecretBindingSpec: app.SecretBindingSpec{
		Alias: "reader", ResourceID: resource.ID, TrustMode: "persistent",
		ProviderProfile: provider.Profile{Provider: "infisical", Name: "team", Method: "personal"},
		Locator:         provider.Locator{ProjectID: "backend", Environment: "dev", Path: "/db", Key: "DB_READER"},
	}}
	p.Variants = map[string]app.Variant{"dev": {Env: map[string]string{"DB_PASSWORD": "{{secret.test-database:reader}}"}}}
	here := app.ResourceEndpoint{Status: "resolved", Source: "override", URI: "postgres://app@127.0.0.1:15432/app"}
	read := time.Now()
	d := desktop{route: desktopRoute{Page: pageProjects, ProjectID: p.ID, Section: projectCredentials}, data: app.DesktopSnapshot{Device: local, ReadAt: read},
		projects:     desktopProjects{ready: true, items: []app.Project{p}},
		workProjects: workProjects{loaded: true, items: []app.Project{p}},
		project: projectPage{started: true, observedAt: read, run: func(work func() func()) { work()() },
			projects: []app.DesktopProject{{Project: p, Subscribed: true}}},
		secrets: secretsView{ready: true, project: p.ID, binding: binding.ID,
			catalog: app.DesktopSecrets{
				Bindings:  []app.SecretBinding{binding},
				Resources: []app.Resource{resource},
				Providers: []app.ProviderEntry{{Name: "team", NamedProvider: app.NamedProvider{Provider: "infisical", Method: "personal"}}},
				Project:   p,
				Endpoints: map[string]app.ResourceEndpoint{"test-database": here},
			},
			status: &app.SecretStatus{Ref: binding.Ref(), Binding: &binding, Authenticated: new(false)},
		},
		fleet: fleetView{ready: true, project: p.ID, resource: resource.ID, editing: resource.ID, override: here.URI, data: app.DesktopFleet{
			Resources: []app.DesktopResource{{Resource: resource, Endpoint: here, Override: here.URI}},
			Selected:  &app.ResourceDetail{Resource: resource, Endpoint: here, Override: here.URI},
			Device:    local,
		}},
	}
	window := newTester(t, d.view, 1280, 1400)
	for _, label := range []string{"test-database:reader", "infisical://team/backend/dev/db#DB_READER", "Used by variant dev",
		"Sign-in required", "Entry readable", "Resource endpoint", "postgres://app@127.0.0.1:15432/app", "Persistent", "Check authentication and entry", "Open Infisical console ↗"} {
		if _, ok := window.AccessNamed(label); !ok {
			t.Errorf("credential page missing %q", label)
		}
	}
	// Provider defaults change --from syntax, never the recorded entry.
	const entry = "infisical://team · project backend · env dev · /db#DB_READER"
	requireLabels(t, window, "Provider entry", entry, "CLI --from")
	profile := &d.secrets.catalog.Providers[0]
	profile.ProjectID, profile.Environment = "backend", "dev"
	redraw(window)
	requireLabels(t, window, entry, "infisical://team/db#DB_READER")
	forbidLabels(t, window, "infisical://team/backend/dev/db#DB_READER")
	profile.Environment = "prod"
	redraw(window)
	requireLabels(t, window, entry, "No exact reference with current provider settings")
	forbidLabels(t, window, "infisical://team/db#DB_READER", "infisical://team/backend/dev/db#DB_READER")
	profile.ProjectID, profile.Environment = "", ""
	redraw(window)
	if err := window.Click("New binding…"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Bind a credential", "Alias", "Source", "Review shared change…"} {
		if _, ok := window.AccessNamed(label); !ok {
			t.Errorf("binding editor missing %q", label)
		}
	}
	if err := window.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Open Resource test-database"); err != nil {
		t.Fatal(err)
	}
	if expected := (desktopRoute{Page: pageProjects, ProjectID: p.ID, Section: projectResources, RecordID: resource.ID}); d.route != expected {
		t.Fatalf("resource navigation lost its scope: %+v", d.route)
	}
	for _, label := range []string{"Endpoint on this device", "postgres://app@db.internal:5432/app", "This device", "{{res.test-database.url}}", "Save override", "Clear"} {
		if _, ok := window.AccessNamed(label); !ok {
			t.Errorf("Resources tab missing %q", label)
		}
	}
	if _, ok := window.AccessNamed("Probe TCP on this device…"); ok {
		t.Error("the Resources tab still offers a probe")
	}
	// Credential → Resource is a cross-link: Back returns to Credentials.
	if got := d.backLabel(); got != "integration · Credentials" {
		t.Fatalf("back label %q", got)
	}
	d.back()
	redraw(window)
	if d.route.Section != projectCredentials || d.route.ProjectID != p.ID {
		t.Fatalf("Back did not restore Credentials: %+v", d.route)
	}
}

func TestProviderEntryReferences(t *testing.T) {
	profile := provider.Profile{Provider: "infisical", Name: "team"}
	loc := provider.Locator{ProjectID: "atlas", Environment: "dev", Path: "/db#old/a b", Key: "KEY#ONE"}
	if got := providerEntryText(profile, loc); got != "infisical://team · project atlas · env dev · /db%23old/a%20b#KEY%23ONE" {
		t.Fatalf("ambiguous path or key: %q", got)
	}
	if _, ok := sourceURI(profile, loc, nil); ok {
		t.Error("offered a CLI reference for an unknown provider")
	}
	profile = provider.Profile{Provider: "bitwarden", Name: "vault"}
	loc = provider.Locator{EntryID: "0b5b1b56-6b4f-4f67-9b53-0c3c1c1d1e1f"}
	providers := []app.ProviderEntry{{Name: "vault", NamedProvider: app.NamedProvider{Provider: "bitwarden"}}}
	if uri, ok := sourceURI(profile, loc, providers); !ok || uri != "bitwarden://vault/"+loc.EntryID || uri != providerEntryText(profile, loc) {
		t.Fatalf("Bitwarden reference: %q, exact=%t", uri, ok)
	}
}
