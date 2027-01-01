package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// writeTestPlugin writes a plugin with one fragment, which needs the setting
// host if text inserts it, and one guide.
func writeTestPlugin(t *testing.T, dir, name, version, text string) {
	t.Helper()
	settings, when := "", ""
	if strings.Contains(text, "{{host}}") {
		settings, when = `"settings":{"host":{"description":"A host"}},`, `,"when":{"settings":["host"]}`
	}
	for file, body := range map[string]string{
		"plugin.json": `{"name":"` + name + `","version":"` + version + `","description":"A test plugin","extensions":{"io.github.whynpc9.ctxferry":{` +
			settings + `"context":[{"file":"context/all.md"` + when + `}]}}}`,
		"context/all.md":        text + "\n",
		"skills/howto/SKILL.md": "---\nname: howto\ndescription: How to do it\n---\nGUIDE-BODY\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func addTestPlugin(t *testing.T, core app.App, name, text string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	writeTestPlugin(t, dir, name, "1.0.0", text)
	plan, err := core.AddPlugin(t.Context(), app.PluginAddInput{Source: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = core.AddPlugin(t.Context(), app.PluginAddInput{Source: dir, Confirm: plan.Confirm}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func pluginsDesktop(t *testing.T, core app.App) (*desktop, *ui.Tester) {
	t.Helper()
	d := &desktop{core: core, ctx: t.Context(), route: desktopRoute{Page: pageOverview}}
	d.refresh()
	w := newTester(t, d.view, 1280, 2400)
	clickDesktopControl(t, w, "Plugins")
	return d, w
}

func typeInto(t *testing.T, w *ui.Tester, field, text string) {
	t.Helper()
	f, ok := w.AccessByRole(ui.RoleTextField, field) // Its caption has the same name.
	if !ok {
		t.Fatalf("no field %q", field)
	}
	w.ClickAt(ui.Point{X: f.Bounds.X + f.Bounds.W/2, Y: f.Bounds.Y + f.Bounds.H/2})
	w.Key(ui.Cmd, ui.KeyA)
	w.Type(text)
	w.Frame()
}

func storedPlugin(t *testing.T, d *desktop, name string) app.DesktopPlugin {
	t.Helper()
	data, err := d.core.ReadDesktopPlugins(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range data.Plugins {
		if v.Name == name {
			return v
		}
	}
	return app.DesktopPlugin{}
}

func TestPluginAddedSetAndTurnedOn(t *testing.T) {
	core, _, snap := setupPerfWorkspace(t)
	d, w := pluginsDesktop(t, core)
	requireLabels(t, w, "No plugins yet")
	if d.plugins.project != snap.Bindings[0].ProjectID {
		t.Fatal("the first visit does not look from the Project checked out here")
	}

	clickDesktopControl(t, w, "Add plugin…")
	typeInto(t, w, "Git URL or folder", filepath.Join(t.TempDir(), "missing"))
	clickDesktopControl(t, w, "Preview")
	requireLabels(t, w, "The plugin could not be read")
	if d.plugins.source == "" {
		t.Fatal("a failed read dropped the source")
	}
	dir := filepath.Join(t.TempDir(), "demo")
	writeTestPlugin(t, dir, "demo", "1.0.0", "Connect to {{host}}.")
	typeInto(t, w, "Git URL or folder", dir)
	clickDesktopControl(t, w, "Preview")
	requireLabels(t, w, "Add demo 1.0.0", "Starts off", "Sent only when host has a value", "Text of all.md")
	if storedPlugin(t, d, "demo").Name != "" {
		t.Fatal("a preview stored the plugin")
	}
	clickDesktopControl(t, w, "Read howto")
	requireLabels(t, w, "Text of howto", "Close howto")
	clickDesktopControl(t, w, "Add demo")
	const unset = "Agents do not get all.md until you set host."
	requireLabels(t, w, "Added demo", "demo 1.0.0", "No value", "Needs host", unset)
	if v := storedPlugin(t, d, "demo"); v.Name == "" || v.Reason != app.PluginOff {
		t.Fatalf("%+v", v)
	}

	clickDesktopControl(t, w, "demo everywhere")
	requireLabels(t, w, "On everywhere", "Active here", "Needs host")
	typeInto(t, w, "host", "https://u:p4ssw0rd@box/")
	clickDesktopControl(t, w, "Save settings")
	requireLabels(t, w, "The settings were not saved")
	if got := *d.plugins.values["host"]; got != "https://u:p4ssw0rd@box/" {
		t.Fatalf("a refused value was dropped: %q", got)
	}
	typeInto(t, w, "host", "box-1")
	// Another change rereads the page and must not take the draft along.
	clickDesktopControl(t, w, "Mute demo on this device")
	requireLabels(t, w, "Muted on this device")
	if got := *d.plugins.values["host"]; got != "box-1" {
		t.Fatalf("the draft is now %q", got)
	}
	clickDesktopControl(t, w, "Mute demo on this device")
	clickDesktopControl(t, w, "Save settings")
	requireLabels(t, w, "Settings saved", "Active here")
	forbidLabels(t, w, unset, "Needs host")
	if got := *d.plugins.values["host"]; got != "box-1" {
		t.Fatalf("after saving, the field shows %q", got)
	}
	if v := storedPlugin(t, d, "demo"); v.Values["host"] != "box-1" || !v.Active || v.Muted {
		t.Fatalf("%+v", v)
	}
	if b, ok := w.AccessNamed("Save settings"); !ok || !b.Disabled {
		t.Fatal("Save settings is enabled with nothing to save")
	}
}

func TestPluginScopesAreSeparateSwitches(t *testing.T) {
	core, _, snap := setupPerfWorkspace(t)
	addTestPlugin(t, core, "demo", "ALWAYS")
	project := snap.Bindings[0]
	d, w := pluginsDesktop(t, core)
	clickDesktopControl(t, w, "demo in sample")
	clickDesktopControl(t, w, "demo everywhere")
	requireLabels(t, w, "On everywhere", "On through Everywhere", "This Project. Stays on without Everywhere")
	clickDesktopControl(t, w, "demo everywhere")
	requireLabels(t, w, "Off everywhere", "Active here")
	v := storedPlugin(t, d, "demo")
	if len(v.Scopes) != 1 || v.Scopes[0].ID != project.ProjectID || v.Reason != app.PluginElsewhere {
		t.Fatalf("Everywhere took the Project's own scope along: %+v", v.Scopes)
	}

	d.navigate(desktopRoute{Page: pagePlugins, RecordID: "demo", Filter: outsideProjects})
	redraw(w)
	requireLabels(t, w, "On elsewhere", "It is on, but not outside any Project.")
	if d.plugins.project != "" || !d.plugins.outside {
		t.Fatal("the page does not look from outside any Project")
	}
}

func TestPluginUpdateAndRemoveAreReviewed(t *testing.T) {
	core, _, _ := setupPerfWorkspace(t)
	dir := addTestPlugin(t, core, "demo", "ONE {{host}}")
	if _, err := core.SetPlugin(t.Context(), "demo", []string{"host=box"}, core.DataDir); err != nil {
		t.Fatal(err)
	}
	d, w := pluginsDesktop(t, core)
	clickDesktopControl(t, w, "Check for an update")
	requireLabels(t, w, "Up to date")
	writeTestPlugin(t, dir, "demo", "2.0.0", "TWO")
	clickDesktopControl(t, w, "Check for an update")
	requireLabels(t, w, "Update demo from 1.0.0 to 2.0.0", "Changes to all.md", "Settings lost", "Change to when all.md is sent", "Sent in every session")
	clickDesktopControl(t, w, "Cancel")
	if v := storedPlugin(t, d, "demo"); v.Version != "1.0.0" {
		t.Fatalf("Cancel stored %s", v.Version)
	}
	clickDesktopControl(t, w, "Check for an update")
	clickDesktopControl(t, w, "Show all of the new text of all.md")
	requireLabels(t, w, "Text of all.md")
	clickDesktopControl(t, w, "Update demo")
	requireLabels(t, w, "Updated to demo 2.0.0", "demo 2.0.0")

	clickDesktopControl(t, w, "Remove…")
	requireLabels(t, w, "Remove demo", "It is not on anywhere.")
	clickDesktopControl(t, w, "Remove demo")
	requireLabels(t, w, "No plugins yet", "Removed demo")
	if storedPlugin(t, d, "demo").Name != "" {
		t.Fatal("the plugin is still stored")
	}
}

func TestFirstPluginShareNeedsThePerson(t *testing.T) {
	core, _, _ := setupPerfWorkspace(t)
	addTestPlugin(t, core, "demo", "ALWAYS")
	d, w := pluginsDesktop(t, core)
	clickDesktopControl(t, w, "Share with your devices…")
	requireLabels(t, w, "Share demo with your devices", "Update CtxFerry everywhere first")
	clickDesktopControl(t, w, "Read context/all.md")
	requireLabels(t, w, "Text of context/all.md")
	if b, ok := w.AccessNamed("Cancel"); !ok || b.Disabled {
		t.Fatal("Cancel waits for the acknowledgement")
	}
	if b, ok := w.AccessNamed("Share demo"); !ok || !b.Disabled {
		t.Fatal("the first share does not wait for the acknowledgement")
	}
	clickDesktopControl(t, w, "CtxFerry is up to date on all my devices")
	t.Setenv("CLAUDECODE", "1")
	clickDesktopControl(t, w, "Share demo")
	requireLabels(t, w, "The plugin was not shared")
	if storedPlugin(t, d, "demo").Shared {
		t.Fatal("an agent's desktop shared the Workspace's first plugin")
	}
}

func TestPluginShareShowsTheTextItConfirms(t *testing.T) {
	core, _, _ := setupPerfWorkspace(t)
	dir := addTestPlugin(t, core, "demo", "OLD-TEXT")
	d, w := pluginsDesktop(t, core)
	old := d.plugins.data
	writeTestPlugin(t, dir, "demo", "1.1.0", "NEW-TEXT")
	plan, err := core.UpdatePlugin(t.Context(), "demo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = core.UpdatePlugin(t.Context(), "demo", "", plan.Confirm); err != nil {
		t.Fatal(err)
	}
	clickDesktopControl(t, w, "Share with your devices…")
	d.plugins.data = old // The page is read again after the preview opens.
	w.Frame()
	clickDesktopControl(t, w, "Read context/all.md")
	requireLabels(t, w, "NEW-TEXT")

	share, err := core.SharePlugin(t.Context(), "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = core.SharePlugin(t.Context(), "demo", share.Confirm); err != nil {
		t.Fatal(err)
	}
	clickDesktopControl(t, w, "Cancel")
	clickDesktopControl(t, w, "Share with your devices…")
	requireLabels(t, w, "Already shared")
}

func TestPluginResultIsDroppedAfterLeaving(t *testing.T) {
	core, _, _ := setupPerfWorkspace(t)
	addTestPlugin(t, core, "aa", "FIRST")
	addTestPlugin(t, core, "bb", "SECOND")
	d, _ := pluginsDesktop(t, core)
	p := &d.plugins
	pluginWork(d, "add", false, func(context.Context) (string, error) {
		p.choose("bb") // The user moves on while the source is read.
		return "late", nil
	}, func(string) { t.Error("a result came back to a page the user had left") })
	if p.name != "bb" || p.busy != "" || p.mode != pluginDetail {
		t.Fatalf("name %q, busy %q, mode %q", p.name, p.busy, p.mode)
	}
}

func TestPluginAddedWhileAnotherPageIsOpen(t *testing.T) {
	core, _, _ := setupPerfWorkspace(t)
	d, _ := pluginsDesktop(t, core)
	dir := filepath.Join(t.TempDir(), "aa")
	writeTestPlugin(t, dir, "aa", "1.0.0", "AA")
	d.plugins.source = dir
	d.previewPluginAdd()
	d.navigate(desktopRoute{Page: pageArtifacts, RecordID: "a-report"})
	d.confirmPluginPlan()
	if d.route.Page != pageArtifacts || d.route.RecordID != "a-report" {
		t.Errorf("the other page lost its selection: %+v", d.route)
	}
	if storedPlugin(t, d, "aa").Name != "aa" || d.plugins.name != "aa" {
		t.Errorf("not stored or not selected: %q, %v", d.plugins.name, d.plugins.actionErr)
	}
}

func TestPluginWithoutRoomIsOnHome(t *testing.T) {
	core, _, snap := setupPerfWorkspace(t)
	project := snap.Bindings[0].ProjectID
	for _, name := range []string{"aa", "bb", "cc", "dd"} {
		addTestPlugin(t, core, name, strings.Repeat("x", 1200))
		if _, err := core.SetPluginScope(t.Context(), name, app.Scope{Kind: "workspace", ID: snap.Workspace.ID}, true, false); err != nil {
			t.Fatal(err)
		}
	}
	d := &desktop{core: core, ctx: t.Context(), route: desktopRoute{Page: pageOverview}}
	d.project = projectPage{core: core, ctx: t.Context(), host: d, run: func(work func() func()) { work()() }}
	d.refresh()
	d.project.refresh()
	w := newTester(t, d.view, 1280, 2400)
	requireLabels(t, w, "No room for dd")
	if len(d.evidence.pluginGaps) != 1 || d.evidence.pluginGaps[0].Projects[0].ID != project {
		t.Fatalf("%+v", d.evidence.pluginGaps)
	}
	for _, item := range d.attention() {
		if item.title == "No room for dd" {
			item.open()
		}
	}
	if d.route.Page != pagePlugins || d.route.RecordID != "dd" || d.route.ProjectID != project {
		t.Fatalf("%+v", d.route)
	}
	redraw(w)
	requireLabels(t, w, "dd 1.0.0", "Left out", "Back to Home", "No room in sample")
	if v := d.plugins.selected(); !slices.Equal(v.MakeRoom, []string{"aa", "bb", "cc"}) {
		t.Fatalf("%v", v.MakeRoom)
	}
	clickDesktopControl(t, w, "bb · frees 1,265")
	requireLabels(t, w, "bb 1.0.0", "Back to dd")
	clickDesktopControl(t, w, "bb everywhere")
	clickDesktopControl(t, w, "Back to dd")
	requireLabels(t, w, "dd 1.0.0", "Active here", "Back to Home")

	d.navigate(desktopRoute{Page: pageProjects, ProjectID: project, Checkout: snap.Bindings[0].Path, Section: projectContext})
	redraw(w)
	requireLabels(t, w, "Plugins active here: aa, cc, dd.")
}
