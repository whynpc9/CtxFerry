package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func setupPerfWorkspace(tb testing.TB) (app.App, string, app.DesktopSnapshot) {
	tb.Helper()
	ctx := tb.Context()
	core := app.App{DataDir: tb.TempDir()}
	cwd, err := filepath.EvalSymlinks(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	if _, err = core.Init(ctx); err != nil {
		tb.Fatal(err)
	}
	if _, err = core.BindProject(ctx, cwd, "sample"); err != nil {
		tb.Fatal(err)
	}
	snap, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	return core, cwd, snap
}

func assertCleanReactivity(t *testing.T, w *ui.Tester) {
	t.Helper()
	if u := w.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if ow := w.OwnedWrites(); len(ow) > 0 {
		t.Errorf("owned writes outside handlers: %v", ow)
	}
	if se := w.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if dm := w.DisposedMemos(); len(dm) > 0 {
		t.Errorf("disposed memos read: %v", dm)
	}
}

func countLargeOutermostRemakes(remakes []ui.Remake) int {
	n := 0
	for _, r := range remakes {
		if r.Inside == "" && r.Remade() && r.Made > 100 {
			n++
		}
	}
	return n
}

func remakesAtFile(remakes []ui.Remake, suffix string) int {
	n := 0
	for _, r := range remakes {
		if r.Inside == "" && r.Remade() && strings.HasSuffix(r.At, suffix) {
			n++
		}
	}
	return n
}

// Regression test for issue #93:
// Opening a project and saving an env entry must not trigger repeated large
// root replacements; sidebar and top bar survive unrelated background
// completions; Context loads lazily when its tab is opened; 50- and 100-entry
// lists bound offscreen work while preserving scroll, keyboard navigation and
// accessibility.
func TestProjectOpenSaveAndEnvListScaling(t *testing.T) {
	core, _, snap := setupPerfWorkspace(t)
	ctx := t.Context()
	pending := make(chan func(), 16)
	d := desktop{
		core:   core,
		ctx:    ctx,
		update: func(f func()) { pending <- f },
		route:  desktopRoute{Page: pageProjects},
		data:   snap,
	}
	w := newTester(t, d.view, 1280, 800)

	drain := func() int {
		t.Helper()
		steps := 0
		for d.project.busy {
			steps++
			if steps > 10 {
				t.Fatal("background project work did not settle")
			}
			select {
			case f := <-pending:
				f()
				w.Frame()
			case <-time.After(3 * time.Second):
				t.Fatal("timeout waiting for background project work")
			}
		}
		return steps
	}

	drain()
	w.Advance(time.Second)

	// 1. Open Project: no large root replacements, sidebar stays mounted,
	// and env read completion with no visible change causes zero remakes.
	start := len(w.Remakes())
	statsBefore := w.Stats()
	if err := w.Click("Open Project sample"); err != nil {
		t.Fatal(err)
	}
	afterClick := len(w.Remakes())
	readSteps := drain()
	statsAfterOpen := w.Stats()

	if readSteps != 1 {
		t.Errorf("Open Project ran %d background reads on Overview, want 1 (Context should load lazily)", readSteps)
	}
	if d.project.related.loaded {
		t.Error("Open Project eagerly loaded Context while on Overview")
	}
	if large := countLargeOutermostRemakes(w.Remakes()[start:]); large > 0 {
		t.Errorf("Open Project caused %d large outermost replacements (>100 nodes), want 0", large)
	}
	// Sidebar lives in view.go:wideSidebar/rail; clicking Open Project must
	// not remake the sidebar or the outer shell.
	if bgRemakes := len(w.Remakes()) - afterClick; bgRemakes != 0 {
		t.Errorf("background env read with no visible change caused %d remakes, want 0: %+v", bgRemakes, w.Remakes()[afterClick:])
	}
	t.Logf("Open Project: made=%d measured=%d painted=%d",
		statsAfterOpen.Made-statsBefore.Made,
		statsAfterOpen.Measured-statsBefore.Measured,
		statsAfterOpen.Painted-statsBefore.Painted)

	// 2. Environment tab & 0/1/10/50/100-entry scaling.
	w.Advance(time.Second)
	clickProjectTab(t, w, "Environment")
	drain()

	mountedRows := func() int {
		n := 0
		for _, a := range w.AccessAll() {
			if strings.HasPrefix(a.Name, "Edit VAR_") {
				n++
			}
		}
		return n
	}
	paintedRows := func() int {
		n := 0
		for _, a := range w.AccessAll() {
			if strings.HasPrefix(a.Name, "Edit VAR_") && a.Bounds.H > 0 && a.Bounds.Y+a.Bounds.H > 0 && a.Bounds.Y < 800 {
				n++
			}
		}
		return n
	}

	var created50, painted50, created100, painted100 int
	for _, count := range []int{0, 1, 10, 50, 100} {
		d.project.env.Project.Env = map[string]string{}
		for i := 0; i < count; i++ {
			d.project.env.Project.Env[fmt.Sprintf("VAR_%03d", i)] = "test"
		}
		w.Advance(time.Second)
		s0 := w.Stats()
		redraw(w)
		s1 := w.Stats()
		created, painted := mountedRows(), paintedRows()
		t.Logf("%d entries: createdRows=%d visibleRows=%d madeDelta=%d measuredDelta=%d paintedDelta=%d",
			count, created, painted, s1.Made-s0.Made, s1.Measured-s0.Measured, s1.Painted-s0.Painted)
		if count == 50 {
			created50, painted50 = created, painted
		}
		if count == 100 {
			created100, painted100 = created, painted
		}
	}
	if created50 >= 50 || created50 < painted50 {
		t.Errorf("50 entries: created=%d visible=%d; expected bounded offscreen rows (< 50) and >= visible", created50, painted50)
	}
	if created100 > created50+2 || created100 < painted100 {
		t.Errorf("100 entries: created=%d visible=%d vs 50 entries created=%d; offscreen work is not bounded", created100, painted100, created50)
	}

	// Verify scrolling materializes deeper rows and preserves scroll position across tab switches.
	scroll := d.scrolls[d.pageScrollKey()]
	if scroll == nil {
		t.Fatal("missing Environment scroll state")
	}
	for range 8 {
		w.Scroll(ui.Point{X: 450, Y: 500}, 0, 260)
		w.Advance(100 * time.Millisecond)
	}
	scrolledY := ui.Untrack(scroll.Y)
	if scrolledY <= 0 {
		t.Fatal("Environment list did not scroll")
	}
	// Updating an entry preserves scroll position.
	d.project.env.Project.Env["VAR_050"] = "updated"
	redraw(w)
	if gotY := ui.Untrack(scroll.Y); gotY != scrolledY {
		t.Errorf("list update changed scroll Y from %v to %v", scrolledY, gotY)
	}
	// Tab switching preserves the Environment tab's scroll position.
	clickProjectTab(t, w, "Overview")
	clickProjectTab(t, w, "Environment")
	if gotY := ui.Untrack(scroll.Y); gotY != scrolledY {
		t.Errorf("tab switch lost Environment scroll Y: got %v want %v", gotY, scrolledY)
	}
	// Scroll back to top and check keyboard Tab navigation reaches a mounted row action.
	for range 12 {
		w.Scroll(ui.Point{X: 450, Y: 500}, 0, -260)
		w.Advance(50 * time.Millisecond)
	}
	if _, ok := w.AccessNamed("Edit VAR_000 in base env"); !ok {
		t.Fatal("scrolling back to top did not remount VAR_000")
	}
	if err := w.Focus("Edit VAR_000 in base env"); err != nil {
		t.Fatalf("could not focus first row action: %v", err)
	}
	w.Key(0, ui.KeyTab)
	w.Frame()
	if !w.Focused("Remove VAR_000 from base env") {
		t.Fatal("Tab navigation did not move from Edit to Remove on VAR_000")
	}

	// Reset to 0 entries for the Add -> Type -> Undo -> Review -> Save flow.
	d.project.env.Project.Env = map[string]string{}
	redraw(w)

	click := func(label string) {
		t.Helper()
		w.Advance(time.Second)
		if err := w.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Add entry to base env")
	remakesBeforeType := len(w.Remakes())
	click("Variable name")
	w.Type("HELLO_TEST")
	if !w.Focused("Variable name") {
		t.Fatal("typing lost focus on Variable name")
	}
	// Pause to start a new undo group, type extra text, then undo to verify
	// ordinary text entry preserves focus, selection and undo history.
	w.Advance(2 * time.Second)
	w.Type("_EXTRA")
	w.Frame()
	if got := d.project.editor.name; got != "HELLO_TEST_EXTRA" {
		t.Fatalf("typed %q, want HELLO_TEST_EXTRA", got)
	}
	w.Key(ui.Cmd, ui.KeyZ)
	w.Frame()
	if got := d.project.editor.name; got != "HELLO_TEST" {
		t.Fatalf("after undo got %q, want HELLO_TEST", got)
	}
	if !w.Focused("Variable name") {
		t.Fatal("undo lost focus on Variable name")
	}
	click("Template")
	w.Type("test-value")
	w.Advance(10 * time.Second)
	if got := len(w.Remakes()) - remakesBeforeType; got != 0 {
		t.Errorf("typing and idle caused %d remakes, want 0", got)
	}

	click("Review change")
	saveStart := len(w.Remakes())
	saveStatsBefore := w.Stats()
	click("Save to base env")
	if !d.project.busy {
		t.Fatal("Save did not enter pending busy state")
	}
	if saveBtn, ok := w.AccessNamed("Save to base env"); !ok || !saveBtn.Disabled {
		t.Errorf("Save button should be disabled while pending: ok=%v disabled=%v", ok, saveBtn.Disabled)
	}
	// Pending frame itself should remake zero regions (only disabled bindings update).
	if pendingRemakes := len(w.Remakes()) - saveStart; pendingRemakes != 0 {
		t.Errorf("entering pending save state caused %d remakes, want 0", pendingRemakes)
	}

	// Step 1: ChangeEnv completes -> written receipt appears ("Reload pending").
	select {
	case f := <-pending:
		f()
		w.Frame()
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for ChangeEnv")
	}
	if _, ok := w.AccessNamed("Reload pending"); !ok {
		t.Fatal("written receipt missing Reload pending before readback")
	}
	afterWriteRemakes := len(w.Remakes())

	// Step 2: Readback completes -> "Reread ..." updates reactively with zero remakes,
	// and HELLO_TEST row appears.
	if steps := drain(); steps != 1 {
		t.Errorf("save readback ran %d background steps, want 1 (Context should not load eagerly)", steps)
	}
	saveStatsAfter := w.Stats()
	if readbackRemakes := len(w.Remakes()) - afterWriteRemakes; readbackRemakes != 0 {
		t.Errorf("readback completion caused %d remakes, want 0", readbackRemakes)
	}
	if large := countLargeOutermostRemakes(w.Remakes()[saveStart:]); large > 0 {
		t.Errorf("Save env caused %d large outermost replacements (>100 nodes), want 0", large)
	}
	if d.project.receipt == nil || d.project.receipt.read.IsZero() {
		t.Fatal("save receipt did not record readback")
	}
	if _, ok := w.AccessNamed("Reload pending"); ok {
		t.Fatal("receipt still shows Reload pending after readback")
	}
	if _, ok := w.AccessNamed("Edit HELLO_TEST in base env"); !ok {
		t.Fatal("saved HELLO_TEST row did not appear")
	}
	t.Logf("Save env: made=%d measured=%d painted=%d",
		saveStatsAfter.Made-saveStatsBefore.Made,
		saveStatsAfter.Measured-saveStatsBefore.Measured,
		saveStatsAfter.Painted-saveStatsBefore.Painted)

	// 3. Context tab loads lazily for the current project & checkout.
	w.Advance(time.Second)
	clickProjectTab(t, w, "Context")
	if steps := drain(); steps != 1 {
		t.Errorf("opening Context tab ran %d background reads, want 1", steps)
	}
	if !d.project.related.loaded || d.project.related.err != nil {
		t.Fatalf("Context failed to load: loaded=%v err=%v", d.project.related.loaded, d.project.related.err)
	}
	assertCleanReactivity(t, w)
}

// Verify that real background updates to branch, variant, linked projects,
// device status, and save failures remain visible without whole-window rebuilds.
func TestScopedUpdatesShowBranchVariantLinksDeviceStatusAndSaveFailure(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Make cwd a real Git repo on branch "staging/demo" so branch/variant detection triggers.
	for _, args := range [][]string{
		{"init", "-b", "staging/demo"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = cwd
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(cwd, "README.md"), []byte("hi\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = cwd
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	bound, err := core.BindProject(ctx, cwd, "sample")
	if err != nil {
		t.Fatal(err)
	}
	otherDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other, err := core.BindProject(ctx, otherDir, "linked-api")
	if err != nil {
		t.Fatal(err)
	}
	patterns := []string{"staging/*"}
	if _, err := core.ChangeEnv(ctx, bound.Project.ID, cwd, app.EnvChange{
		Variant:        "staging",
		BranchPatterns: &patterns,
		Set:            map[string]string{"API_MODE": "stage"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ChangeProject(ctx, bound.Project.ID, cwd, app.ProjectChange{
		AddLink: &app.ProjectLinkInput{Target: other.Project.ID, Purpose: "Calls billing API"},
	}); err != nil {
		t.Fatal(err)
	}
	snap, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}

	pending := make(chan func(), 16)
	d := desktop{
		core:   core,
		ctx:    ctx,
		update: func(f func()) { pending <- f },
		route:  desktopRoute{Page: pageProjects},
		data:   snap,
	}
	w := newTester(t, d.view, 1280, 800)
	drain := func() {
		t.Helper()
		for i := 0; d.project.busy; i++ {
			if i > 10 {
				t.Fatal("did not settle")
			}
			select {
			case f := <-pending:
				f()
				w.Frame()
			case <-time.After(3 * time.Second):
				t.Fatal("timeout")
			}
		}
	}
	drain()

	// Open Project: env read brings branch "staging/demo", variant "staging",
	// and linked project "linked-api". All three must become visible without
	// rebuilding the sidebar or top bar.
	if err := w.Click("Open Project sample"); err != nil {
		t.Fatal(err)
	}
	afterClick := len(w.Remakes())
	drain()
	if _, ok := w.AccessNamed("staging/demo"); !ok {
		t.Fatal("branch staging/demo did not appear in scope line")
	}
	if _, ok := w.AccessNamed("staging"); !ok {
		t.Fatal("variant staging did not appear in scope line")
	}
	if _, ok := w.AccessNamed("linked-api"); !ok {
		t.Fatal("linked project linked-api did not appear in Topology card")
	}
	if large := countLargeOutermostRemakes(w.Remakes()[afterClick:]); large > 0 {
		t.Errorf("background branch/variant/link update caused %d large remakes, want 0", large)
	}

	// Device status change in snapshot updates sidebar.
	d.data.BackgroundSync.Status = "running"
	notifySignal(d.sig().snapshot)
	w.Frame()
	if _, ok := w.AccessNamed("Sync service running"); !ok {
		t.Fatal("device sync service status update did not appear in sidebar")
	}

	// Save failure (revision-conflict) displays error in editor without rebuilding window.
	clickProjectTab(t, w, "Environment")
	drain()
	if err := w.Click("Edit API_MODE in variant staging"); err != nil {
		t.Fatal(err)
	}
	// Mutate concurrently so expected revision mismatches.
	if _, err := core.ChangeEnv(ctx, bound.Project.ID, cwd, app.EnvChange{
		Variant: "staging",
		Set:     map[string]string{"API_MODE": "concurrent"},
	}); err != nil {
		t.Fatal(err)
	}
	d.project.editor.input = "mine"
	redraw(w)
	if err := w.Click("Review change"); err != nil {
		t.Fatal(err)
	}
	failStart := len(w.Remakes())
	if err := w.Click("Save to variant staging"); err != nil {
		t.Fatal(err)
	}
	drain()
	if _, ok := w.AccessNamed("This changed on another device or in the CLI since you opened it. Cancel, check the current value, and edit again. (revision-conflict)"); !ok {
		t.Fatal("revision-conflict save failure did not appear")
	}
	if large := countLargeOutermostRemakes(w.Remakes()[failStart:]); large > 0 {
		t.Errorf("save failure caused %d large remakes, want 0", large)
	}
	assertCleanReactivity(t, w)
}

// Verify Home ignores project-picker-only (workProjects) background updates
// and refresh() on Home does not trigger workProjects reads at all.
func TestHomeIgnoresProjectPickerUpdates(t *testing.T) {
	core, _, snap := setupPerfWorkspace(t)
	ctx := t.Context()
	pending := make(chan func(), 16)
	d := desktop{
		core:   core,
		ctx:    ctx,
		update: func(f func()) { pending <- f },
		route:  desktopRoute{Page: pageOverview},
		data:   snap,
	}
	w := newTester(t, d.view, 1280, 800)

	// Calling enterWorkPage on Home should not start a workProjects read.
	d.enterWorkPage(true)
	if d.workProjects.loading || len(pending) != 0 {
		t.Fatalf("Home started workProjects load: loading=%v pending=%d", d.workProjects.loading, len(pending))
	}

	// Even if a workProjects background completion arrives while on Home,
	// Home (and sidebar/top bar) must perform zero remakes.
	d.loadWorkProjects(true)
	before := len(w.Remakes())
	statsBefore := w.Stats()
	select {
	case f := <-pending:
		f()
		w.Frame()
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for workProjects")
	}
	statsAfter := w.Stats()
	if got := len(w.Remakes()) - before; got != 0 {
		t.Errorf("workProjects completion on Home caused %d remakes, want 0", got)
	}
	if delta := statsAfter.Made - statsBefore.Made; delta != 0 {
		t.Errorf("workProjects completion on Home created %d nodes, want 0", delta)
	}
	assertCleanReactivity(t, w)
}

// Verify typing in the Artifacts search field keeps the input mounted
// (preserving focus, selection and undo) without rebuilding the shell or filter bar.
func TestArtifactsSearchKeepsFieldMounted(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	bound, err := core.BindProject(ctx, cwd, "sample")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		if err := os.WriteFile(filepath.Join(cwd, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := core.AddArtifact(ctx, bound.Project.ID, cwd, app.ArtifactAddInput{
			Paths: []string{name}, Kind: "result", Summary: name, Local: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := desktop{
		core:  core,
		ctx:   ctx,
		route: desktopRoute{Page: pageArtifacts, Section: artifactsLibrary},
		data:  snap,
	}
	d.enterWorkPage(false)
	w := newTester(t, d.view, 1280, 800)

	if err := w.Click("Filter by name"); err != nil {
		t.Fatal(err)
	}
	revBefore := rev.Peek()
	remakesBefore := len(w.Remakes())
	w.Type("alpha")
	w.Frame()
	if !w.Focused("Filter by name") {
		t.Fatal("search field lost focus while typing")
	}
	if rev.Peek() != revBefore {
		t.Errorf("typing in search field bumped global rev from %d to %d", revBefore, rev.Peek())
	}
	if large := countLargeOutermostRemakes(w.Remakes()[remakesBefore:]); large > 0 {
		t.Errorf("typing in search field caused %d large remakes, want 0", large)
	}
	if _, ok := w.AccessNamed("1 version · newest version first"); !ok {
		t.Fatal("filtered artifact count did not update")
	}
	assertCleanReactivity(t, w)
}

// Regression test for PR #94 review findings:
//  1. Navigating to Project B while Project A's background read is still in
//     flight must retry route synchronization once A's work finishes.
//  2. Externally adding or removing a Checkout while Overview stays mounted
//     must update Checkouts and scope line on refresh without switching tabs.
func TestDeferredProjectRoutingAndCheckoutRefresh(t *testing.T) {
	ctx := t.Context()
	core := app.App{DataDir: t.TempDir()}
	if _, err := core.Init(ctx); err != nil {
		t.Fatal(err)
	}
	dirA, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dirB, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	projA, err := core.BindProject(ctx, dirA, "alpha-proj")
	if err != nil {
		t.Fatal(err)
	}
	projB, err := core.BindProject(ctx, dirB, "beta-proj")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := core.ReadDesktopSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}

	pending := make(chan func(), 16)
	d := desktop{
		core:   core,
		ctx:    ctx,
		update: func(f func()) { pending <- f },
		route:  desktopRoute{Page: pageProjects},
		data:   snap,
	}
	w := newTester(t, d.view, 1280, 800)
	drain := func() {
		t.Helper()
		for i := 0; d.project.busy; i++ {
			if i > 10 {
				t.Fatal("did not settle")
			}
			select {
			case f := <-pending:
				f()
				w.Frame()
			case <-time.After(3 * time.Second):
				t.Fatal("timeout")
			}
		}
	}
	drain()

	// 1. Click Open Project alpha-proj so its env read is in flight (busy == true).
	if err := w.Click("Open Project alpha-proj"); err != nil {
		t.Fatal(err)
	}
	if !d.project.busy || d.project.target.ProjectID != projA.Project.ID {
		t.Fatalf("expected alpha-proj busy read, got busy=%v target=%+v", d.project.busy, d.project.target)
	}
	// While alpha-proj is still loading, navigate Home and open beta-proj.
	d.navigateRoot(pageOverview)
	d.crossLink(desktopRoute{Page: pageProjects, ProjectID: projB.Project.ID, Checkout: dirB})
	redraw(w)
	// Drain alpha-proj's finishing read; work() must retry applyProjectRoute() and switch to beta-proj.
	drain()
	if d.project.target.ProjectID != projB.Project.ID {
		t.Fatalf("deferred routing stayed on %q, want beta-proj %q", d.project.target.ProjectID, projB.Project.ID)
	}
	if _, ok := w.AccessNamed("Select Checkout " + dirB); !ok {
		t.Fatal("beta-proj Overview did not render after deferred route retry")
	}

	// 2. While beta-proj Overview remains mounted, externally bind a second checkout and refresh.
	dirB2, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.BindProjectWith(ctx, dirB2, "", projB.Project.ID, ""); err != nil {
		t.Fatal(err)
	}
	d.project.refresh()
	drain()
	if _, ok := w.AccessNamed("Select Checkout " + dirB2); !ok {
		t.Fatal("newly bound checkout did not appear in mounted Overview card after refresh")
	}
	if _, ok := w.AccessNamed("Change Checkout"); !ok {
		t.Fatal("scopeLine did not update to show Change Checkout after second checkout was bound")
	}

	// 3. On Environment tab: Refresh notifies Project bindings immediately so
	// Edit/New variant stay disabled while Refresh's project work is in flight,
	// and a Refresh completing while an editor is open is retried on Cancel.
	clickProjectTab(t, w, "Environment")
	drain()
	if err := w.Click("Add entry to base env"); err != nil {
		t.Fatal(err)
	}
	// Mutate env externally and complete a snapshot Refresh while the editor is open.
	if _, err := core.ChangeEnv(ctx, projB.Project.ID, dirB, app.EnvChange{
		Set: map[string]string{"EXTERNAL_KEY": "from-cli"},
	}); err != nil {
		t.Fatal(err)
	}
	d.refresh()
	// Drain snapshot + evidence updates while editor stays open (project refresh deferred).
	for i := 0; i < 10 && (d.loading || d.evidence.loading); i++ {
		select {
		case f := <-pending:
			f()
			w.Frame()
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for refresh while editor open")
		}
	}
	if d.project.busy {
		t.Fatal("project refresh should stay deferred while env editor is open")
	}
	// Closing the editor via Cancel must trigger the deferred refresh immediately.
	if err := w.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if !d.project.busy {
		t.Fatal("Cancel did not start deferred project refresh")
	}
	drain()
	if _, ok := w.AccessNamed("Edit EXTERNAL_KEY in base env"); !ok {
		t.Fatal("deferred refresh after editor Cancel did not load EXTERNAL_KEY")
	}
	// Now trigger Refresh with editor closed: once snapshot completes, Project
	// controls must immediately disable while p.refresh() is in flight.
	d.refresh()
	foundBusyDisabled := false
	for i := 0; i < 10 && (d.loading || d.project.busy || len(pending) > 0); i++ {
		select {
		case f := <-pending:
			f()
			w.Frame()
			if d.project.busy {
				if btn, ok := w.AccessNamed("New variant…"); ok && btn.Disabled {
					foundBusyDisabled = true
				}
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timeout draining refresh")
		}
	}
	if !foundBusyDisabled {
		t.Fatal("New variant… was not disabled while Refresh's project work was in flight")
	}
	assertCleanReactivity(t, w)
}

func BenchmarkOpenProjectCycle(b *testing.B) {
	core, _, snap := setupPerfWorkspace(b)
	ctx := b.Context()
	pending := make(chan func(), 16)
	d := desktop{core: core, ctx: ctx, update: func(f func()) { pending <- f }, route: desktopRoute{Page: pageProjects}, data: snap}
	w := ui.NewTester(d.view, 1280, 800)
	defer w.Close()
	drain := func() {
		for d.project.busy {
			f := <-pending
			f()
			w.Frame()
		}
	}
	drain()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := w.Click("Open Project sample"); err != nil {
			b.Fatal(err)
		}
		drain()
		if err := w.Click("Back to Projects"); err != nil {
			b.Fatal(err)
		}
		drain()
	}
}

func BenchmarkEnvList50Update(b *testing.B) {
	benchmarkEnvListUpdate(b, 50)
}

func BenchmarkEnvList100Update(b *testing.B) {
	benchmarkEnvListUpdate(b, 100)
}

func benchmarkEnvListUpdate(b *testing.B, count int) {
	core, _, snap := setupPerfWorkspace(b)
	ctx := b.Context()
	d := desktop{core: core, ctx: ctx, route: desktopRoute{Page: pageProjects}, data: snap,
		project: projectPage{core: core, ctx: ctx, run: func(work func() func()) { work()() }}}
	w := ui.NewTester(d.view, 1280, 800)
	defer w.Close()
	if err := w.Click("Open Project sample"); err != nil {
		b.Fatal(err)
	}
	for _, control := range w.AccessAll() {
		if (control.Segment || control.Role == ui.RoleTab) && control.Name == "Environment" {
			box := control.Bounds
			w.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
			break
		}
	}
	d.project.env.Project.Env = map[string]string{}
	for i := 0; i < count; i++ {
		d.project.env.Project.Env[fmt.Sprintf("VAR_%03d", i)] = "test"
	}
	redraw(w)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.project.env.Project.Env["VAR_000"] = fmt.Sprintf("val-%d", i)
		redraw(w)
	}
}

func BenchmarkSaveEnvEntry(b *testing.B) {
	core, _, snap := setupPerfWorkspace(b)
	ctx := b.Context()
	pending := make(chan func(), 16)
	d := desktop{core: core, ctx: ctx, update: func(f func()) { pending <- f }, route: desktopRoute{Page: pageProjects}, data: snap}
	w := ui.NewTester(d.view, 1280, 1200)
	defer w.Close()
	drain := func() {
		for d.project.busy {
			f := <-pending
			f()
			w.Frame()
		}
	}
	drain()
	if err := w.Click("Open Project sample"); err != nil {
		b.Fatal(err)
	}
	drain()
	for _, control := range w.AccessAll() {
		if (control.Segment || control.Role == ui.RoleTab) && control.Name == "Environment" {
			box := control.Bounds
			w.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
			break
		}
	}
	drain()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.project.receipt = nil
		d.project.openEditor(projectEditor{open: true, mode: editEntry, name: "HELLO_TEST", input: fmt.Sprintf("v-%d", i), review: true})
		redraw(w)
		if err := w.Click("Save to base env"); err != nil {
			b.Fatal(err)
		}
		drain()
	}
}
