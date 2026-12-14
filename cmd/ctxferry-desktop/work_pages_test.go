package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/whynpc9/CtxFerry/internal/app"
)

func TestNavigateSkillsAndArtifacts(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	core := app.App{DataDir: t.TempDir()}
	init, err := core.Init(ctx)
	if err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	binding, err := core.BindProject(ctx, checkout, "sample")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.BindProject(ctx, t.TempDir(), "alternate"); err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	skillFile := filepath.Join(source, "SKILL.md")
	const first = "---\nname: sample-skill\n---\nSynthetic instructions\n"
	if err := os.WriteFile(skillFile, []byte(first), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := core.AddSkill(ctx, app.SkillImport{Local: source, Share: "private"}); err != nil {
		t.Fatal(err)
	}
	projectID := binding.Project.ID
	if _, err := core.SetSkillGroup(ctx, "project:"+projectID, []string{"sample-skill"}); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"first.txt", "second.txt"} {
		if err := os.WriteFile(filepath.Join(checkout, filename), []byte(filename), 0600); err != nil {
			t.Fatal(err)
		}
		exit := 0
		run, err := core.RecordRun(ctx, app.RunInput{ID: uuid.NewString(), ProjectID: binding.Project.ID, Label: "run-" + filename, Command: []string{"test"},
			ExitCode: &exit, StartedAt: time.Now(), FinishedAt: time.Now(), Dir: checkout})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := core.AddArtifact(ctx, binding.Project.ID, checkout, app.ArtifactAddInput{
			Paths: []string{filename}, Kind: "result", Summary: "synthetic " + filename, RunID: run.ID, Local: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := desktop{core: core, route: desktopRoute{Page: pageOverview}, data: snapshot,
		project: projectPage{core: core, ctx: ctx, run: func(work func() func()) { work()() }}}
	window := newTester(t, d.view, 1280, 1400)
	click := func(label string) {
		t.Helper()
		if err := window.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	see := func(label string) {
		t.Helper()
		if _, ok := window.AccessNamed(label); !ok {
			t.Fatalf("missing %q · route=%+v skills=%+v", label, d.route, d.skills.project)
		}
	}
	// Device Skills live in This device and keep no Project scope.
	d.navigate(desktopRoute{Page: pageDevice, Section: deviceSkills})
	redraw(window)
	see("Preview install…")
	if d.skills.project != "" {
		t.Fatalf("device Skills kept Project %s", d.skills.project)
	}
	d.navigate(desktopRoute{Page: pageProjects, ProjectID: projectID, Section: projectSkills})
	redraw(window)
	redraw(window)
	if d.skills.project != projectID || d.skills.name != "sample-skill" {
		t.Fatalf("Project Skills did not take the Project ID: %q %+v", d.skills.project, d.skills.entries)
	}
	click("Preview install…")
	see("install plan")
	see("Confirm install")
	if d.skills.preview.Confirmation == "" || len(d.skills.preview.Files) != 1 || d.skills.preview.Files[0].Path != "SKILL.md" {
		t.Fatal("view did not store the core preview")
	}
	target := d.skills.preview.Path
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("preview touched target: %v", err)
	}
	click("Confirm install")
	if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if d.skills.targetState.Installed == nil {
		t.Fatal("view did not reload the installation receipt")
	}

	// Library across one Project, then Run → Library filtered by the run.
	d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, ProjectID: projectID})
	redraw(window)
	see("2 versions · newest version first")
	if d.artifacts.project != projectID || len(d.artifacts.items) != 2 {
		t.Fatal("Library did not take the Project ID")
	}
	older := d.artifacts.items[1]
	d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsRuns, ProjectID: projectID, RecordID: older.RunID})
	redraw(window)
	click("Open in Library")
	redraw(window)
	see("1 version · newest version first")
	if d.route.Filter != older.RunID || d.backLabel() != "Artifacts · Runs" {
		t.Fatalf("run filter route %+v back %q", d.route, d.backLabel())
	}
	d.back()
	redraw(window)
	if d.route.Section != artifactsRuns || d.route.RecordID != older.RunID {
		t.Fatalf("Back did not restore the run: %+v", d.route)
	}

	// The Project tab owns separate Run and artifact selections. Refresh
	// and Back must still restore the artifact after choosing another Run.
	d.navigate(desktopRoute{Page: pageProjects, Section: projectRuns, ProjectID: projectID})
	redraw(window)
	redraw(window)
	newer := d.artifacts.items[0]
	click(ver(older.Name, older.ID))
	click(runTitle(*newer.Run))
	if d.runs.selected != newer.RunID || d.route.RecordID != older.ID {
		t.Fatalf("run selection overwrote the artifact route: %+v", d.route)
	}
	d.enterWorkPage(true)
	redraw(window)
	click("Open in Library")
	d.back()
	redraw(window)
	if d.artifacts.selected != older.ID || d.route.RecordID != older.ID {
		t.Fatalf("wrong artifact after refresh and Back: selected %q, route %+v", d.artifacts.selected, d.route)
	}

	// A Library link opens the exact version's review, both when Uploads
	// first loads and when a previous review is already in its history.
	d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, ProjectID: projectID, RecordID: older.ID})
	redraw(window)
	click("Review the upload in Uploads")
	see("Upload " + ver(older.Name, older.ID))
	if _, ok := window.AccessNamed("Upload all queued · sample"); ok {
		t.Fatal("bulk upload offered for local versions")
	}
	d.back()
	redraw(window)
	click(ver(newer.Name, newer.ID))
	click("Review the upload in Uploads")
	see("Upload " + ver(newer.Name, newer.ID))
	if _, ok := window.AccessNamed("Upload " + ver(older.Name, older.ID)); ok {
		t.Fatal("the previous artifact still has a review")
	}
	click("Cancel")
	d.enterWorkPage(true)
	redraw(window)
	if _, ok := window.AccessNamed("Upload this artifact"); ok {
		t.Fatal("refresh reopened the cancelled upload review")
	}
	d.back()
	redraw(window)
	click("Review the upload in Uploads")
	see("Upload this artifact")
	click("Upload this artifact")
	see("No artifact store is configured. Set one with ctxferry artifact store set. · artifact-store-missing")
	list, err := core.ListArtifacts(ctx, projectID, "", app.ArtifactFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list.Artifacts {
		if a.State != "local" {
			t.Fatalf("%s left this device: %s", a.Name, a.State)
		}
	}

	d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsRuns, ProjectID: projectID, RecordID: older.RunID})
	redraw(window)
	click("Open " + older.Name + " in the Library")
	d.deleteArtifact(older)
	d.back()
	redraw(window)
	if _, ok := window.AccessNamed("Open " + older.Name + " in the Library"); ok {
		t.Fatal("the deleted version remains linked from its run")
	}
	if _, ok := d.runs.byID[older.ID]; ok || len(d.runs.produced[older.RunID]) != 0 {
		t.Fatal("deleting the artifact left it in the Runs snapshot")
	}
	_ = init
}

// An empty Project offers both capture handoffs in its Checkout.
func TestRunsAndArtifactsEmptyOffersCapture(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	bound, err := core.BindProject(ctx, t.TempDir(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := desktop{
		core: core, data: snapshot,
		route:   desktopRoute{Page: pageProjects, ProjectID: bound.Project.ID, Section: projectRuns},
		project: projectPage{core: core, ctx: ctx, run: func(work func() func()) { work()() }},
	}
	window := newTester(t, d.view, 1180, 900)
	redraw(window)
	if _, ok := window.AccessNamed("Nothing captured yet"); !ok {
		t.Fatalf("missing the empty state; route %+v", d.route)
	}
	want := cdCommand(bound.Binding.Path, execCommand(core.DataDir, []string{"--run", "--label", "<label>", "--capture-output", "--collect", "<glob>"}, "<command>"))
	if _, ok := window.AccessNamed("Copy command: " + want); !ok {
		t.Fatalf("missing the exec --run handoff %q", want)
	}
}

// An unsubscribed Project keeps its Checkout; it must not blank Device
// context and Endpoint overrides for the Projects still subscribed.
func TestDeviceExtrasSkipUnsubscribedProjects(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	gone, err := core.BindProject(ctx, t.TempDir(), "gone")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := core.BindProject(ctx, t.TempDir(), "kept")
	if err != nil {
		t.Fatal(err)
	}
	scope, err := app.ParseContextScope("device")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.PutContext(ctx, kept.Project.ID, kept.Binding.Path, app.ContextInput{Name: "machine", Scope: scope, Body: "Use the local GPU."}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.Subscribe(ctx, gone.Project.ID, false); err != nil {
		t.Fatal(err)
	}
	d := desktop{core: core, data: app.DesktopSnapshot{Bindings: []app.DesktopBinding{
		{ProjectID: gone.Project.ID, Project: "gone", Path: gone.Binding.Path},
		{ProjectID: kept.Project.ID, Project: "kept", Path: kept.Binding.Path},
	}}}
	d.loadDeviceExtras()
	if x := d.device.extras; x.err != nil || len(x.docs) != 1 || x.docs[0].doc.Name != "machine" {
		t.Fatalf("extras %+v", x)
	}

	// Past one page of Context, every device document is still listed.
	for i := range 120 {
		name := "machine-" + strconv.Itoa(i)
		if _, err := core.PutContext(ctx, kept.Project.ID, kept.Binding.Path, app.ContextInput{Name: name, Scope: scope, Body: "Note."}); err != nil {
			t.Fatal(err)
		}
	}
	d.device.extrasBusy = true // a read started before the changes above
	d.enterDevice(deviceContext, true)
	if x := d.device.extras; x.err != nil || len(x.docs) != 121 {
		t.Fatalf("extras: %d documents, err %v", len(x.docs), x.err)
	}

	// A Checkout whose directory was deleted is read by ID, not as a failure.
	moved, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.BindProject(ctx, moved, "moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(moved); err != nil {
		t.Fatal(err)
	}
	d.loadDeviceExtras()
	if x := d.device.extras; x.err != nil || len(x.docs) != 121 {
		t.Fatalf("with a deleted Checkout: %d documents, err %v", len(x.docs), x.err)
	}
}
