package main

import (
	"strings"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/app"
)

// Every reason a page is missing comes from a durable fact, and each is
// worded differently.
func TestArtifactPageNoteExplainsMissingPages(t *testing.T) {
	withSite := app.ArtifactStoreView{Configured: true, Store: &app.ArtifactStoreSpec{Site: &app.ArtifactSite{URL: "https://reports.example.com"}}}
	noSite := app.ArtifactStoreView{Configured: true, Store: &app.ArtifactStoreSpec{}}
	item := func(kind, state string, encrypted bool, url string) app.Artifact {
		a := app.Artifact{State: state, URL: url}
		a.Kind, a.Encrypted = kind, encrypted
		return a
	}
	seen := map[string]bool{}
	for _, tc := range []struct {
		item  app.Artifact
		store app.ArtifactStoreView
		want  string
	}{
		{item("report", "stored", false, "https://reports.example.com/r/x/"), withSite, ""},
		{item("trace", "stored", false, ""), withSite, "never published"},
		{item("report", "stored", true, ""), withSite, "Encrypted"},
		{item("report", "local", false, ""), withSite, "this device only"},
		{item("report", "queued", false, ""), withSite, "same ID"},
		{item("report", "stored", false, ""), noSite, "no report site"},
		{item("report", "stored", false, ""), withSite, "capture it again"},
	} {
		got := artifactPageNote(tc.item, tc.store)
		if tc.want == "" {
			if got != "" {
				t.Errorf("%+v: %q, want none", tc.item, got)
			}
			continue
		}
		if !strings.Contains(got, tc.want) || seen[got] {
			t.Errorf("%+v: %q, want a distinct note with %q", tc.item, got, tc.want)
		}
		seen[got] = true
	}
}

func TestLibraryWaitsForTheRoutedVersion(t *testing.T) {
	prior, other, target := app.Artifact{ID: "old"}, app.Artifact{ID: "other"}, app.Artifact{ID: "target"}
	prior.Name, other.Name, target.Name = "old", "other", "target"
	d := desktop{artifacts: artifactsState{
		items: []app.Artifact{prior}, selected: target.ID, reveal: target.ID,
		kind: allKinds, state: allStates, limit: 12, loading: true, loaded: true,
	}}
	window := newTester(t, revised(func() { d.libraryView(false) }), 1280, 900)
	if _, ok := window.AccessNamed("Delete this version…"); ok || d.artifacts.selected != target.ID {
		t.Fatal("Library exposed an action or changed selection before loading the routed version")
	}
	d.artifacts.items, d.artifacts.loading = []app.Artifact{other, target}, false
	redraw(window)
	if d.artifacts.selected != target.ID {
		t.Fatalf("Library selected %q, want %q", d.artifacts.selected, target.ID)
	}
	d.route.RecordID = target.ID
	d.artifacts.items = []app.Artifact{other}
	redraw(window)
	if _, ok := window.AccessNamed("Show available artifacts"); !ok {
		t.Fatal("missing the unavailable artifact state")
	}
	if _, ok := window.AccessNamed("Delete this version…"); ok {
		t.Fatal("the missing target exposed another version's delete action")
	}
}

func TestRunDurationAndVariant(t *testing.T) {
	if got := runDuration(app.Run{RunSpec: app.RunSpec{StartedAt: "2026-12-08T10:00:00Z", FinishedAt: "2026-12-08T10:01:30Z"}}); got != " · 1m30s" {
		t.Errorf("duration %q", got)
	}
	if runVariant("") != "Base env" || runVariant("staging") != "staging" {
		t.Error("variant labels")
	}
}

// The exec handoff keeps --data-dir before "--", so it reaches ctxferry.
func TestExecCommandKeepsDataDirBeforeTheProgram(t *testing.T) {
	got := execCommand("/data", []string{"--run"}, "make", "test")
	dash := strings.Index(got, "'--' ")
	if dash < 0 || strings.Index(got, "'--data-dir'") > dash || !strings.HasSuffix(got, "'make' 'test'") {
		t.Fatalf("exec command %q", got)
	}
}

// pushOutcome reports a failure as the core's error, and each stored
// version with whether it got a page.
func TestPushOutcomeReportsPages(t *testing.T) {
	stored := app.Artifact{ID: "11111111-0000", URL: "https://r.example.com/x/"}
	stored.Name = "review"
	plain := app.Artifact{ID: "22222222-0000"}
	plain.Name = "bench"
	done, warning, err := pushOutcome(app.ArtifactPushResult{Stored: []app.Artifact{stored, plain}, Warnings: []string{"site check public"}})
	if err != nil || !strings.Contains(done, "hosted page live at https://r.example.com/x/") || !strings.Contains(done, "bench@22222222: stored, no hosted page") || warning != "site check public" {
		t.Fatalf("%q %q %v", done, warning, err)
	}
	_, _, err = pushOutcome(app.ArtifactPushResult{Failed: []app.ArtifactFailure{{Error: &app.Error{Code: "artifact-store-missing"}}}})
	if app.Classify(err).Code != "artifact-store-missing" {
		t.Fatalf("failure: %v", err)
	}
}

// A link that names an artifact opens it even when the Library's filters
// would hide it; filters that already show it stay.
func TestLibraryRouteRevealsNamedArtifact(t *testing.T) {
	report, fixture := app.Artifact{ID: "r1"}, app.Artifact{ID: "f1"}
	report.Kind, fixture.Kind = "report", "fixture"
	a := artifactsState{kind: "report", state: allStates, name: "", items: []app.Artifact{report, fixture}, loaded: true}

	a.reveal = "r1"
	a.revealSelected()
	if a.kind != "report" || a.reveal != "" {
		t.Fatalf("a visible artifact cleared the filters: %+v", a)
	}
	a.reveal, a.name = "f1", "nightly"
	a.revealSelected()
	if a.kind != allKinds || a.name != "" || len(a.visible()) != 2 {
		t.Fatalf("the named fixture is still hidden: kind %q name %q", a.kind, a.name)
	}
	a.kind, a.reveal, a.loading = "report", "f1", true
	a.revealSelected()
	if a.kind != "report" || a.reveal != "f1" {
		t.Fatal("filters changed before the list was read")
	}
}


func TestLibrarySearchSortPinDateAndLatestOnly(t *testing.T) {
	now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
	mk := func(id, name, kind, summary, created string, bytes int64, runLabel string) app.Artifact {
		a := app.Artifact{
			ID:        id,
			ProjectID: "p1",
			State:     "stored",
			ArtifactSpec: app.ArtifactSpec{
				Kind:      kind,
				Name:      name,
				Summary:   summary,
				CreatedAt: created,
				Tree:      app.ArtifactTreeRef{Files: 1, Bytes: bytes},
			},
		}
		if runLabel != "" {
			a.Run = &app.Run{RunSpec: app.RunSpec{Label: runLabel, Command: []string{"go", "test"}}}
		}
		return a
	}
	v2 := mk("aaaa1111", "review", "report", "Latest latency note", now.Add(-2*time.Hour).Format(time.RFC3339), 500, "")
	v1 := mk("bbbb2222", "review", "report", "Older baseline", now.Add(-10*24*time.Hour).Format(time.RFC3339), 2000, "")
	res := mk("cccc3333", "bench", "result", "Unit metrics", now.Add(-3*24*time.Hour).Format(time.RFC3339), 9000, "nightly-suite")

	a := artifactsState{
		items:    []app.Artifact{v2, res, v1},
		projects: map[string]string{"p1": "atlas-api"},
		pins:     map[string]bool{v1.ID: true},
		loaded:   true,
	}
	a.ensureDefaults()

	// Pinned items float to the top regardless of timestamp.
	got := a.visibleAt(now)
	if len(got) != 3 || got[0].ID != v1.ID || got[1].ID != v2.ID {
		t.Fatalf("pinned ordering: %+v", got)
	}

	// Multi-field search matches summary, run label, and ID prefix.
	a.name = "nightly"
	if got := a.visibleAt(now); len(got) != 1 || got[0].ID != res.ID {
		t.Fatalf("search by run label: %+v", got)
	}
	a.name = "latency"
	if got := a.visibleAt(now); len(got) != 1 || got[0].ID != v2.ID {
		t.Fatalf("search by summary: %+v", got)
	}
	a.name = "cccc33"
	if got := a.visibleAt(now); len(got) != 1 || got[0].ID != res.ID {
		t.Fatalf("search by ID prefix: %+v", got)
	}
	a.name = ""

	// Latest per name collapses older versions of "review".
	a.latestOnly = true
	a.pins = nil
	if got := a.visibleAt(now); len(got) != 2 || got[0].ID != v2.ID || got[1].ID != res.ID {
		t.Fatalf("latestOnly: %+v", got)
	}
	a.latestOnly = false

	// Sort by largest puts 9000 B first.
	a.sortBy = sortSize
	if got := a.visibleAt(now); len(got) != 3 || got[0].ID != res.ID || got[1].ID != v1.ID {
		t.Fatalf("sortSize: %+v", got)
	}

	// Time filter last 7 days excludes the 10-day-old version.
	a.sortBy = sortNewest
	a.dateRange = time7d
	if got := a.visibleAt(now); len(got) != 2 || got[0].ID != v2.ID || got[1].ID != res.ID {
		t.Fatalf("time7d: %+v", got)
	}

	// Relative time formatting.
	if r := relativeTimeAt(now.Add(-20*time.Second).Format(time.RFC3339), now); r != "just now" {
		t.Fatalf("relative just now: %q", r)
	}
	if r := relativeTimeAt(now.Add(-3*time.Hour).Format(time.RFC3339), now); r != "3h ago" {
		t.Fatalf("relative hours: %q", r)
	}
	if r := relativeTimeAt(now.Add(-5*24*time.Hour).Format(time.RFC3339), now); r != "5d ago" {
		t.Fatalf("relative days: %q", r)
	}
}

func TestInspectorShowsVersionHistoryAndCachedPreview(t *testing.T) {
	v2 := app.Artifact{
		ID: "11111111-aaaa", ProjectID: "p1", State: "stored", URL: "https://reports.example.com/r/11111111/index.html",
		ArtifactSpec: app.ArtifactSpec{Kind: "report", Name: "review", Entry: "index.md", CreatedAt: "2026-12-30T14:00:00Z", Tree: app.ArtifactTreeRef{Files: 2, Bytes: 120}},
	}
	v1 := app.Artifact{
		ID: "22222222-bbbb", ProjectID: "p1", State: "stored",
		ArtifactSpec: app.ArtifactSpec{Kind: "report", Name: "review", Entry: "index.md", CreatedAt: "2026-12-29T14:00:00Z", Tree: app.ArtifactTreeRef{Files: 1, Bytes: 80}},
	}
	d := desktop{artifacts: artifactsState{
		items:     []app.Artifact{v2, v1},
		projects:  map[string]string{"p1": "atlas-api"},
		selected:  v2.ID,
		loaded:    true,
		previewID: v2.ID,
		preview: app.ArtifactCachedContents{
			Cached:      true,
			Files:       []app.ArtifactCachedFile{{Path: "index.md", Size: 80, Cached: true}, {Path: "chart.svg", Size: 40, Cached: true}},
			PreviewPath: "index.md",
			PreviewText: "# Findings\n\nAll good.",
		},
	}}
	d.artifacts.ensureDefaults()
	w := newTester(t, revised(func() { d.libraryView(false) }), 1280, 900)
	if _, ok := w.AccessNamed("History"); !ok {
		t.Fatal("missing version History button")
	}
	if _, ok := w.AccessNamed("Copy URL"); !ok {
		t.Fatal("missing Copy URL button")
	}
	if _, ok := w.AccessNamed("Files (2)"); !ok {
		t.Fatal("missing cached Files (2) toggle")
	}
	if _, ok := w.AccessNamed("Preview index.md"); !ok {
		t.Fatal("missing cached Preview toggle")
	}
}


func TestInspectorPartiallyCachedFilesAndPinErrorRollback(t *testing.T) {
	item := app.Artifact{
		ID: "44444444-aaaa", ProjectID: "p1", State: "stored", URL: "https://reports.example.com/r/44444444/index.html",
		ArtifactSpec: app.ArtifactSpec{Kind: "report", Name: "partial-review", Entry: "index.md", CreatedAt: "2026-12-30T14:00:00Z", Tree: app.ArtifactTreeRef{Files: 2, Bytes: 200}},
	}
	d := desktop{
		core: app.App{DataDir: "/dev/null/impossible-dir"},
		artifacts: artifactsState{
			items:     []app.Artifact{item},
			projects:  map[string]string{"p1": "atlas-api"},
			selected:  item.ID,
			loaded:    true,
			showFiles: true,
			previewID: item.ID,
			preview: app.ArtifactCachedContents{
				Cached: true,
				Files: []app.ArtifactCachedFile{
					{Path: "index.md", Size: 80, Cached: true},
					{Path: "evicted.json", Size: 120, Cached: false},
				},
			},
		},
	}
	d.artifacts.ensureDefaults()
	w := newTester(t, revised(func() { d.libraryView(false) }), 1280, 900)
	if _, ok := w.AccessNamed("Hide files (1/2 cached)"); !ok {
		t.Fatal("missing partial cache count toggle label")
	}
	if _, ok := w.AccessNamed("Readable by Cloudflare and anyone the site's Access policy admits."); !ok {
		t.Fatal("hosted reader wording missing Cloudflare")
	}

	// Pinning against an unwritable data root rolls back and reports the error.
	d.toggleArtifactPin(item.ID)
	if d.artifacts.pins[item.ID] {
		t.Fatal("failed pin write left optimistic pin active")
	}
	if d.artifacts.actionErr == nil {
		t.Fatal("failed pin write did not record actionErr")
	}
}


func TestPinToggleCoalescesOverlappingWrites(t *testing.T) {
	core := app.App{DataDir: t.TempDir()}
	pending := make(chan func(), 4)
	d := desktop{
		core:   core,
		ctx:    t.Context(),
		update: func(fn func()) { pending <- fn },
	}
	// First click starts one background write; rapid second and third clicks
	// while in flight must coalesce rather than launching overlapping saves.
	d.toggleArtifactPin("art-1")
	if !d.artifacts.pinSaving || !d.artifacts.pins["art-1"] {
		t.Fatalf("expected first pin write in flight: %+v", d.artifacts)
	}
	d.toggleArtifactPin("art-1") // unpin art-1
	d.toggleArtifactPin("art-2") // pin art-2
	if !d.artifacts.pinDirty {
		t.Fatal("expected overlapping toggles to mark pinDirty")
	}

	// Drain first write completion -> schedules the coalesced second write.
	select {
	case fn := <-pending:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for first pin write")
	}
	if !d.artifacts.pinSaving {
		t.Fatal("expected coalesced follow-up pin write to start")
	}

	// Drain second write completion -> settles cleanly with disk == UI.
	select {
	case fn := <-pending:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for follow-up pin write")
	}
	if d.artifacts.pinSaving || d.artifacts.pinDirty || d.artifacts.actionErr != nil {
		t.Fatalf("pin state did not settle cleanly: saving=%v dirty=%v err=%v", d.artifacts.pinSaving, d.artifacts.pinDirty, d.artifacts.actionErr)
	}
	onDisk := core.ReadPinnedArtifacts()
	if onDisk["art-1"] || !onDisk["art-2"] {
		t.Fatalf("disk pins disagreed with UI order: %+v", onDisk)
	}
}
