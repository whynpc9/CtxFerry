package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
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
	window := ui.NewTester(func(c *ui.Context) { d.libraryView(c, false) }, 1280, 900)
	if _, ok := window.Access("Delete this version…"); ok || d.artifacts.selected != target.ID {
		t.Fatal("Library exposed an action or changed selection before loading the routed version")
	}
	d.artifacts.items, d.artifacts.loading = []app.Artifact{other, target}, false
	window.Frame()
	if d.artifacts.selected != target.ID {
		t.Fatalf("Library selected %q, want %q", d.artifacts.selected, target.ID)
	}
	d.route.RecordID = target.ID
	d.artifacts.items = []app.Artifact{other}
	window.Frame()
	if _, ok := window.Access("Show available artifacts"); !ok {
		t.Fatal("missing the unavailable artifact state")
	}
	if _, ok := window.Access("Delete this version…"); ok {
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
