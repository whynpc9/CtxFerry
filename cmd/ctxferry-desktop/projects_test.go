package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func clickProjectTab(t *testing.T, window *ui.Tester, name string) {
	t.Helper()
	for _, control := range window.AccessAll() {
		if (control.Segment || control.Role == ui.RoleTab) && control.Name == name {
			box := control.Bounds
			window.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
			return
		}
	}
	t.Fatalf("missing Project tab %q", name)
}

func TestProjectEnvRemovalThroughNativeView(t *testing.T) {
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
	for _, change := range []app.EnvChange{
		{Set: map[string]string{"LOG": "info"}},
		{Variant: "dev", Set: map[string]string{"LOG": "debug"}},
	} {
		if _, err := core.ChangeEnv(ctx, project.Project.ID, checkout, change); err != nil {
			t.Fatal(err)
		}
	}
	overlay := true
	if _, err := core.PutContext(ctx, project.Project.ID, checkout, app.ContextInput{Name: "house-rules", Overlay: &overlay, Body: "Prefer table-driven tests."}); err != nil {
		t.Fatal(err)
	}

	d := desktop{
		route: desktopRoute{Page: pageOverview},
		data:  app.DesktopSnapshot{ReadAt: time.Now()},
		project: projectPage{
			core: core, ctx: ctx, run: func(work func() func()) { work()() },
		}}
	window := newTester(t, d.view, 1280, 1400)
	click := func(label string) {
		t.Helper()
		if err := window.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	access := func(label string) {
		t.Helper()
		if _, ok := window.AccessNamed(label); !ok {
			t.Fatalf("missing %q", label)
		}
	}
	click("Projects")
	access("sample")
	click("Open Project sample")
	access("sample")
	// The injection preview lives in Context.
	clickProjectTab(t, window, "Context")
	access("Private AGENTS.md overlay")
	access("project/house-rules")
	clickProjectTab(t, window, "Environment")
	click("Remove LOG from variant dev")
	access("debug → Removed · the base env's info applies")
	click("Cancel")
	before, err := core.ListEnv(ctx, project.Project.ID, checkout, "")
	if err != nil || len(before.Variants) != 1 {
		t.Fatalf("cancel changed the env: %#v, %v", before, err)
	}
	click("Remove LOG from variant dev")
	click("Remove from variant dev")
	access("Remove from variant dev · LOG")

	after, err := core.ListEnv(ctx, project.Project.ID, checkout, "")
	if err != nil || len(after.Variants) != 0 || after.Env["LOG"] != "info" {
		t.Fatalf("env after removing the variant's only entry: %#v, %v", after, err)
	}

	// A variant selected only with --variant needs a first entry to exist.
	click("New variant…")
	d.project.editor.variant = "ci"
	redraw(window)
	access("A variant needs branch patterns or at least one entry; one with neither is removed.")
	d.project.editor.entry, d.project.editor.template = "LOG", "trace"
	redraw(window)
	click("Review change")
	access("Not set → trace")
	click("Create variant ci")
	created, err := core.ListEnv(ctx, project.Project.ID, checkout, "")
	if err != nil || len(created.Variants) != 1 || created.Variants[0].Name != "ci" || created.Variants[0].Env["LOG"] != "trace" || len(created.Variants[0].BranchPatterns) != 0 {
		t.Fatalf("explicit-only variant: %#v, %v", created, err)
	}

	// A save refuses an entry that changed after its editor opened.
	click("Edit LOG in base env")
	if _, err := core.ChangeEnv(ctx, project.Project.ID, checkout, app.EnvChange{Set: map[string]string{"LOG": "warn"}}); err != nil {
		t.Fatal(err)
	}
	d.project.editor.input = "debug"
	redraw(window)
	click("Review change")
	click("Save to base env")
	access("This changed on another device or in the CLI since you opened it. Cancel, check the current value, and edit again. (revision-conflict)")
	if current, err := core.ListEnv(ctx, project.Project.ID, checkout, ""); err != nil || current.Env["LOG"] != "warn" {
		t.Fatalf("a stale edit overwrote the env: %#v, %v", current, err)
	}
	click("Cancel")

	// Edit the overlay document through review.
	clickProjectTab(t, window, "Context")
	click("Edit overlay document project/house-rules")
	if d.project.overlay.body != "Prefer table-driven tests." {
		t.Fatalf("overlay editor read %q", d.project.overlay.body)
	}
	d.project.overlay.body = "Prefer table-driven tests.\nRun go vet first."
	redraw(window)
	click("Review change")
	access("Body replaced · 1 line → 2 lines")
	click("Save overlay")
	access("Saved overlay project/house-rules · queued for publication")
	doc, err := core.GetContext(ctx, project.Project.ID, checkout, "house-rules", "project")
	if err != nil || doc.Document == nil || doc.Document.Body == nil {
		t.Fatalf("overlay after save: %+v %v", doc.Document, err)
	}
	if !doc.Document.Overlay || !strings.Contains(*doc.Document.Body, "Run go vet first.") {
		t.Fatalf("overlay after save: %+v", doc.Document)
	}
	if !strings.Contains(d.project.env.Overlay.Markdown, "Run go vet first.") {
		t.Fatal("the overlay preview was not reread")
	}

	clickProjectTab(t, window, "Resources")
	if _, ok := window.AccessNamed("Saved locally"); ok {
		t.Fatal("the Context save notice is still shown on Resources")
	}
	clickProjectTab(t, window, "Context")

	// A new overlay never replaces a document of the same name, such as a
	// reference document the overlay list does not show.
	if _, err := core.PutContext(ctx, project.Project.ID, checkout, app.ContextInput{Name: "runbook", Body: "Deploy from main."}); err != nil {
		t.Fatal(err)
	}
	click("New overlay document…")
	d.project.overlay.name, d.project.overlay.body = "runbook", "Overlay text."
	redraw(window)
	click("Review change")
	click("Save overlay")
	access("A document with this name already exists in this scope, possibly a reference document. Choose another name, or open that document to edit it. (document-exists)")
	ref, err := core.GetContext(ctx, project.Project.ID, checkout, "runbook", "project")
	if err != nil || ref.Document == nil || ref.Document.Overlay || ref.Document.Body == nil || *ref.Document.Body != "Deploy from main." {
		t.Fatalf("the reference document was replaced: %+v %v", ref.Document, err)
	}
}

// Every Project tab renders in place, and choosing one replaces the
// route's section without pushing an origin.
func TestProjectTabsRenderInPlace(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	bound, err := core.BindProject(ctx, t.TempDir(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	d := desktop{
		core:  core,
		route: desktopRoute{Page: pageProjects, ProjectID: bound.Project.ID},
		data:  app.DesktopSnapshot{ReadAt: time.Now()},
		project: projectPage{
			core: core, ctx: ctx, run: func(work func() func()) { work()() },
		},
	}
	window := newTester(t, d.view, 1280, 900)
	if _, ok := window.AccessNamed("sample"); !ok {
		t.Fatal("project route did not open the requested Project")
	}
	for i, tab := range projectTabs {
		clickProjectTab(t, window, tab)
		if d.route.Section != i || d.route.ProjectID != bound.Project.ID || len(d.origins) != 0 {
			t.Fatalf("%s: route %+v origins %v", tab, d.route, d.origins)
		}
	}
	if _, ok := window.AccessNamed("Catalog"); ok {
		t.Fatal("Catalog is still reachable")
	}
}

// A rule is checked by the core before review, written only on confirm,
// and read back in its receipt.
func TestAutoExecRuleThroughReview(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir(), ShimTarget: filepath.Join(t.TempDir(), "missing-ctxferry")}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	bound, err := core.BindProject(ctx, t.TempDir(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := desktop{core: core, data: snap, route: desktopRoute{Page: pageProjects, ProjectID: bound.Project.ID, Section: projectEnv},
		project: projectPage{core: core, ctx: ctx, run: func(work func() func()) { work()() }}}
	w := newTester(t, d.view, 1280, 1800)
	if err := w.Click("Add rule…"); err != nil {
		t.Fatal(err)
	}
	box, ok := w.AccessNamed("Program and leading arguments")
	if !ok {
		t.Fatal("missing the rule field")
	}
	w.ClickAt(ui.Point{X: box.Bounds.X + 5, Y: box.Bounds.Y + box.Bounds.H/2})
	w.Type("/usr/bin/go test")
	if err := w.Click("Review"); err != nil {
		t.Fatal(err)
	}
	if d.project.rule.review || d.project.rule.err == nil {
		t.Fatal("a path was not refused before review")
	}
	d.project.rule.input = "dotnet test"
	redraw(w)
	if err := w.Click("Review"); err != nil {
		t.Fatal(err)
	}
	if !d.project.rule.review {
		t.Fatalf("no review: %v", d.project.rule.err)
	}
	if env, _ := core.ListEnv(ctx, bound.Project.ID, bound.Binding.Path, ""); len(env.Project.AutoExec) != 0 {
		t.Fatal("review wrote the rule")
	}
	if err := w.Click("Add rule"); err != nil {
		t.Fatal(err)
	}
	env, err := core.ListEnv(ctx, bound.Project.ID, bound.Binding.Path, "")
	if err != nil || len(env.Project.AutoExec) != 1 || env.Project.AutoExec[0] != "dotnet test" {
		t.Fatalf("rule not written: %+v %v", env.Project.AutoExec, err)
	}
	if d.project.ruleReceipt == nil {
		t.Fatal("no receipt")
	}
}

// A record whose definition already changed still had trust enabled: the
// rule review must name it, not claim nothing is enabled.
func TestTrustAffectedCountsChangedRecords(t *testing.T) {
	trust := []app.CheckoutTrust{
		{ProjectID: "p", Review: app.ExecutionReview{Variant: "staging", State: "execution-definition-changed", EnabledAt: "2026-12-09T06:56:00Z"}},
		{ProjectID: "p", Review: app.ExecutionReview{State: "not-enabled"}},
		{ProjectID: "other", Review: app.ExecutionReview{Variant: "prod", State: "enabled", EnabledAt: "2026-12-01T00:00:00Z"}},
	}
	got := trustAffected(trust, "p")
	if !strings.HasPrefix(got, "Here: staging, enabled ") || strings.Contains(got, "prod") || strings.Contains(got, "Base env") {
		t.Fatalf("got %q", got)
	}
	if got := trustAffected(trust[1:2], "p"); !strings.HasPrefix(got, "No Checkout") {
		t.Fatalf("got %q", got)
	}
}

// A route to another Project's Checkout reads that Checkout in its first
// read: with reads running in the background, a second read is dropped.
func TestProjectRouteReadsRequestedCheckout(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	first, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	second, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bound, err := core.BindProject(ctx, first, "sample")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.BindProjectWith(ctx, second, "", bound.Project.ID, ""); err != nil {
		t.Fatal(err)
	}
	d := desktop{core: core, data: app.DesktopSnapshot{ReadAt: time.Now()}}
	d.project = projectPage{core: core, ctx: ctx, run: func(work func() func()) { work()() }}
	d.project.refresh()
	if projects := d.project.projects; len(projects) != 1 || len(projects[0].Checkouts) != 2 {
		t.Fatalf("projects %+v", projects)
	}

	var reads []string
	var pending func() func()
	d.project.run = func(work func() func()) {
		reads = append(reads, d.project.checkoutPath())
		pending = work
	}
	d.route = desktopRoute{Page: pageProjects, ProjectID: bound.Project.ID, Section: projectEnv, Checkout: second}
	d.applyProjectRoute()
	if len(reads) != 1 || reads[0] != second {
		t.Fatalf("reads %q, want one read of %s", reads, second)
	}
	// Finishing the env read starts the Context read, for the same Checkout.
	pending()()
	d.applyProjectRoute()
	for _, read := range reads {
		if read != second {
			t.Fatalf("reads %q, want only %s", reads, second)
		}
	}
	if d.project.checkoutPath() != second || d.route.Checkout != second || d.project.tab != projectEnv {
		t.Fatalf("checkout %q tab %d route %+v", d.project.checkoutPath(), d.project.tab, d.route)
	}
}
