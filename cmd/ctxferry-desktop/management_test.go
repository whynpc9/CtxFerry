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
	resource := app.Resource{ID: "db", ResourceSpec: app.ResourceSpec{Identity: "test-database", Purpose: "Integration checks", Tags: []string{"test"}}}
	binding := app.SecretBinding{ID: "binding", Resource: "test-database", SecretBindingSpec: app.SecretBindingSpec{
		Alias: "reader", ResourceID: resource.ID, TrustMode: "persistent",
		ProviderProfile: provider.Profile{Provider: "infisical", Name: "team", Method: "personal"},
		Locator:         provider.Locator{ProjectID: "backend", Environment: "dev", Path: "/db", Key: "DB_READER"},
	}}
	d := desktop{route: desktopRoute{Page: pageOverview}, data: app.DesktopSnapshot{Device: local, ReadAt: time.Now()},
		projects:       desktopProjects{ready: true, items: []app.Project{p}},
		workProjects:   workProjects{loaded: true, items: []app.Project{p}},
		catalogProject: p.ID,
		secrets: secretsView{ready: true, project: p.ID, binding: binding.ID,
			catalog: app.DesktopSecrets{
				Bindings:  []app.SecretBinding{binding},
				Resources: []app.Resource{resource},
				Providers: []app.ProviderEntry{{Name: "team", NamedProvider: app.NamedProvider{Provider: "infisical", Method: "personal"}}},
				Profiles:  []app.Profile{{Name: "dev", Secrets: []string{"test-database:reader"}}},
				Routes:    map[string]app.ResourceRoute{"test-database": {Status: "resolved", Source: "device-local", Endpoint: "tcp://127.0.0.1:5432"}},
			},
			status: &app.SecretStatus{Ref: binding.Ref(), Binding: &binding, Authenticated: new(false)},
		},
		fleet: fleetView{ready: true, project: p.ID, resource: resource.ID, data: app.DesktopFleet{
			Resources: []app.Resource{resource}, Selected: resource,
			Devices: []app.DesktopEnvironment{
				{Device: local, Local: true},
				{Device: app.Device{ID: "win", OS: "windows", Arch: "amd64"}},
				{Device: app.Device{ID: "wsl", OS: "linux", Arch: "amd64"}, Kind: "WSL"},
			},
			Probe: &app.DesktopResourceProbe{DeviceID: local.ID, Scope: app.ObservationScope{Target: "127.0.0.1:5432"}},
		}},
	}
	window := ui.NewTester(d.view, 1280, 1400)
	if err := window.Click("Catalog"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Open Credential bindings"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"test-database:reader", "infisical://team/backend/dev/db#DB_READER", "Used by Profile dev",
		"Sign-in required", "Entry readable", "Route resolved", "tcp://127.0.0.1:5432 · local route", "Persistent", "Check authentication and entry", "Open Infisical console ↗"} {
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
	for _, label := range []string{"Windows · amd64", "WSL · wsl", "127.0.0.1:5432", "Probe TCP on this device…"} {
		if _, ok := window.Access(label); !ok {
			t.Errorf("fleet page missing %q", label)
		}
	}
	d.fleet.devices.Choose(2)
	window.Frame()
	if _, ok := window.Access("Session state is unknown on this device"); !ok {
		t.Error("remote selection did not report unknown provider state")
	}
	if _, ok := window.Access("Probe TCP on this device…"); ok {
		t.Error("probe was offered from a remote selection")
	}
	if err := window.Click("Home"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Catalog"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Open Resources & routes"); err != nil {
		t.Fatal(err)
	}
	if _, ok := window.Access("Session state is unknown on this device"); !ok {
		t.Error("returning to Resources lost the selected environment")
	}
}
