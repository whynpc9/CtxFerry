package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func clickProjectTab(t *testing.T, window *ui.Tester, name string) {
	t.Helper()
	for _, control := range window.AccessAll() {
		if control.Segment && control.Name == name {
			box := control.Bounds
			window.ClickAt(box.X+box.W/2, box.Y+box.H/2)
			return
		}
	}
	t.Fatalf("missing Project tab %q", name)
}

func TestProjectConfigurationRemovalThroughNativeView(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	checkout, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	project, err := core.BindProject(ctx, checkout, "sample")
	if err != nil {
		t.Fatal(err)
	}
	for scope, value := range map[string]string{"project": `"go test ./..."`, "local": `"make test"`} {
		_, err := core.ChangeConfiguration(ctx, project.Project.ID, checkout, app.ConfigurationChange{
			Scope: app.ConfigScope{Kind: scope}, Key: "workflow.test", Value: json.RawMessage(value),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	d := desktop{
		route: desktopRoute{Page: pageOverview},
		data:  app.DesktopSnapshot{ReadAt: time.Now()},
		project: projectPage{
			core: core, ctx: ctx, run: func(work func() func()) { work()() },
		}}
	window := ui.NewTester(d.view, 1280, 1400)
	click := func(label string) {
		t.Helper()
		if err := window.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	access := func(label string) {
		t.Helper()
		if _, ok := window.Access(label); !ok {
			t.Fatalf("missing %q", label)
		}
	}
	click("Projects")
	access("sample")
	click("Open Project sample")
	access("sample")
	clickProjectTab(t, window, "Configuration")
	click("Remove from Local…")
	access("make test · Local → Project supplies the value")
	click("Cancel")
	before, err := core.ExplainConfiguration(ctx, project.Project.ID, checkout, "", false)
	if err != nil || len(before.Values) != 1 || string(before.Values[0].Value) != `"make test"` {
		t.Fatalf("cancel changed the configuration: %#v, %v", before, err)
	}
	click("Remove from Local…")
	click("Remove from Local")
	access("Removed · workflow.test · Local scope · local only")

	after, err := core.ExplainConfiguration(ctx, project.Project.ID, checkout, "", false)
	if err != nil || len(after.Values) != 1 || string(after.Values[0].Value) != `"go test ./..."` || after.Values[0].Origin.Scope != "project" {
		t.Fatalf("config show did not read the restored Project value: %#v, %v", after, err)
	}
}

func TestProjectManagementLinksUseRegisteredRoutes(t *testing.T) {
	for _, tc := range []struct{ page, tab, action string }{
		{pageFleet, "Resources", "Open Resources & environments"},
		{pageSkills, "Skills", "Open Skills"},
		{pageArtifacts, "Artifacts", "Open Run artifacts"},
	} {
		t.Run(tc.page, func(t *testing.T) {
			ctx := t.Context()
			core := app.App{DataDir: t.TempDir()}
			if _, err := core.Init(ctx); err != nil {
				t.Fatal(err)
			}
			bound, err := core.BindProject(ctx, t.TempDir(), "sample")
			if err != nil {
				t.Fatal(err)
			}
			prior, alreadyRegistered := desktopPages[tc.page]
			t.Cleanup(func() {
				if alreadyRegistered {
					desktopPages[tc.page] = prior
				} else {
					delete(desktopPages, tc.page)
				}
			})
			delete(desktopPages, tc.page)
			d := desktop{
				route: desktopRoute{Page: pageProjects, ProjectID: bound.Project.ID},
				data:  app.DesktopSnapshot{ReadAt: time.Now()},
				project: projectPage{
					core: core, ctx: ctx, run: func(work func() func()) { work()() },
				},
			}
			window := ui.NewTester(d.view, 1280, 800)
			if _, ok := window.Access("sample"); !ok {
				t.Fatal("project route did not open the requested Project")
			}
			clickProjectTab(t, window, tc.tab)
			if _, ok := window.Access(tc.action); ok {
				t.Fatal("showed an entry for an unavailable management page")
			}
			desktopPages[tc.page] = func(d *desktop, c *ui.Context) {
				if ui.Button(c, "Return to Project").Clicked() {
					d.navigate(desktopRoute{Page: pageProjects, ProjectID: d.route.ProjectID})
				}
			}
			clickProjectTab(t, window, "Configuration")
			clickProjectTab(t, window, tc.tab)
			if err := window.Click(tc.action); err != nil {
				t.Fatal(err)
			}
			if want := (desktopRoute{Page: tc.page, ProjectID: bound.Project.ID}); d.route != want {
				t.Fatalf("management route got %#v; want %#v", d.route, want)
			}
			if err := window.Click("Return to Project"); err != nil {
				t.Fatal(err)
			}
			if _, ok := window.Access(tc.action); !ok || d.project.target.CheckoutID != bound.Binding.ID {
				t.Fatal("return discarded the project tab or Checkout")
			}
		})
	}
}
