package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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
	d := desktop{route: desktopRoute{Page: pageOverview}, data: app.DesktopSnapshot{Device: local, ReadAt: time.Now()},
		projects:       desktopProjects{ready: true, items: []app.Project{p}},
		workProjects:   workProjects{loaded: true, items: []app.Project{p}},
		catalogProject: p.ID,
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
	window := ui.NewTester(d.view, 1280, 1400)
	if err := window.Click("Catalog"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Open Credential bindings"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"test-database:reader", "infisical://team/backend/dev/db#DB_READER", "Used by variant dev",
		"Sign-in required", "Entry readable", "Resource endpoint", "postgres://app@127.0.0.1:15432/app", "Persistent", "Check authentication and entry", "Open Infisical console ↗"} {
		if _, ok := window.Access(label); !ok {
			t.Errorf("credential page missing %q", label)
		}
	}
	if err := window.Click("New binding…"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Bind a credential", "Alias", "Source", "Review shared change…"} {
		if _, ok := window.Access(label); !ok {
			t.Errorf("binding editor missing %q", label)
		}
	}
	if err := window.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Open Resource test-database"); err != nil {
		t.Fatal(err)
	}
	if expected := (desktopRoute{Page: pageFleet, ProjectID: p.ID, RecordID: resource.ID}); d.route != expected {
		t.Fatalf("resource navigation lost its scope: %+v", d.route)
	}
	for _, label := range []string{"Endpoint on this device", "postgres://app@db.internal:5432/app", "This device", "{{res.test-database.url}}", "Save override", "Clear"} {
		if _, ok := window.Access(label); !ok {
			t.Errorf("Resources page missing %q", label)
		}
	}
	if _, ok := window.Access("Probe TCP on this device…"); ok {
		t.Error("the Resources page still offers a probe")
	}
	if err := window.Click("Home"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Catalog"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Open Resources & endpoints"); err != nil {
		t.Fatal(err)
	}
	if _, ok := window.Access("Endpoint on this device"); !ok || d.fleet.resource != resource.ID {
		t.Error("returning to Resources lost the selected Resource")
	}
}
