package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// An edit that clears a stale result makes the content anew; the field
// made anew keeps the focus and the caret, so typing goes on where it was.
func TestTypingKeepsTheFieldAcrossARemake(t *testing.T) {
	d := desktop{route: desktopRoute{Page: pageSync}, syncState: syncPageState{tab: syncBackupTab, backupPath: "/backup"},
		data: app.DesktopSnapshot{ReadAt: time.Now(), Device: app.Device{Name: "dev"}}}
	window := newTester(t, d.view, 1280, 800)
	if err := window.Click("Backup destination"); err != nil {
		t.Fatal(err)
	}
	d.syncState.backupErr = "stale"
	redraw(window)
	if !window.Focused("Backup destination") {
		t.Fatal("making the content anew took the focus from the field")
	}
	window.Key(0, ui.KeyHome)
	window.Type("/new")
	window.Frame()
	if d.syncState.backupErr != "" {
		t.Fatal("the edit did not clear the stale result")
	}
	if got := d.syncState.backupPath; got != "/new/backup" || !window.Focused("Backup destination") {
		t.Fatalf("typed %q (focused %v), want /new/backup", got, window.Focused("Backup destination"))
	}
	if _, ok := window.AccessNamed("Review backup"); !ok {
		t.Fatal("missing Review backup")
	}
	if u := window.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := window.OwnedWrites(); len(w) > 0 {
		t.Fatalf("writes outside handlers: %v", w)
	}
}

// A button that follows a text field is enabled as the field is filled,
// without making the content anew.
func TestTypedFollowsTheField(t *testing.T) {
	d := desktop{route: desktopRoute{Page: pageSync}, syncState: syncPageState{tab: syncBackupTab},
		data: app.DesktopSnapshot{ReadAt: time.Now(), Device: app.Device{Name: "dev"}}}
	window := newTester(t, d.view, 1280, 800)
	if review, _ := window.AccessNamed("Review backup"); !review.Disabled {
		t.Fatal("Review backup is enabled without a destination")
	}
	before := rev.Peek()
	if err := window.Click("Backup destination"); err != nil {
		t.Fatal(err)
	}
	window.Type("/backup")
	window.Frame()
	if review, _ := window.AccessNamed("Review backup"); review.Disabled {
		t.Fatal("Review backup did not follow the destination")
	}
	if rev.Peek() != before {
		t.Fatal("typing made the content anew")
	}
}

// A chosen row keeps its table focused when the content is made anew, as
// a click or a finished read does, so the row keeps the focused accent.
func TestTableKeepsTheFocusAcrossARemake(t *testing.T) {
	d := desktop{route: desktopRoute{Page: pageSync}, syncState: syncPageState{tab: syncQueueTab},
		data: app.DesktopSnapshot{ReadAt: time.Now(), Device: app.Device{Name: "dev"}, Queue: []app.DesktopQueueRecord{
			{ID: "first", Kind: "context", Title: "First runbook", Pending: true},
			{ID: "second", Kind: "context", Title: "Second runbook", Pending: true},
		}}}
	window := newTester(t, d.view, 1280, 800)
	if err := window.Click("Second runbook"); err != nil {
		t.Fatal(err)
	}
	window.Frame()
	if d.syncState.selected != 1 {
		t.Fatalf("selected row %d, want 1", d.syncState.selected)
	}
	focused := func() string {
		for _, a := range window.AccessAll() {
			if a.Focused {
				return a.Name
			}
		}
		return ""
	}
	if got := focused(); got != "Second runbook" {
		t.Fatalf("the click left the focus on %q", got)
	}
	redraw(window)
	if got := focused(); got != "Second runbook" {
		t.Fatalf("making the content anew moved the focus to %q", got)
	}
}

// A new queue filter chooses its first record rather than whichever
// record now sits at the old row, which Open comparison would open.
func TestQueueFilterChoosesItsFirstRecord(t *testing.T) {
	d := desktop{route: desktopRoute{Page: pageSync}, syncState: syncPageState{tab: syncQueueTab},
		data: app.DesktopSnapshot{ReadAt: time.Now(), Device: app.Device{Name: "dev"}, Queue: []app.DesktopQueueRecord{
			{ID: "a", Kind: "context", Title: "Alpha", Pending: true},
			{ID: "b", Kind: "context", Title: "Beta", Pending: true, Conflict: true},
			{ID: "c", Kind: "context", Title: "Gamma", Pending: true, Conflict: true},
		}}}
	window := newTester(t, d.view, 1280, 800)
	if err := window.Click("Gamma"); err != nil {
		t.Fatal(err)
	}
	window.Frame()
	if d.syncState.selected != 2 {
		t.Fatalf("selected row %d, want 2", d.syncState.selected)
	}
	if err := window.Click("Conflicts"); err != nil {
		t.Fatal(err)
	}
	window.Frame()
	if d.syncState.filter != int(queueConflicts) || d.syncState.selected != 0 {
		t.Fatalf("filter %d selected %d, want conflicts and the first record", d.syncState.filter, d.syncState.selected)
	}
}

// Every event handler runs through act or typing, which sync the bound
// fields and make the content anew; a bare handler changes the state
// while the window goes on showing the old one.
func TestHandlersRunThroughAct(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	exempt := map[string]bool{"OnFocus": true, "OnClosed": true, "OnCleanup": true}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !strings.HasPrefix(sel.Sel.Name, "On") || exempt[sel.Sel.Name] {
				return true
			}
			if inner, ok := call.Args[0].(*ast.CallExpr); ok {
				if id, ok := inner.Fun.(*ast.Ident); ok && (id.Name == "act" || id.Name == "typing") {
					return true
				}
			}
			t.Errorf("%s: %s is not wrapped in act or typing", fset.Position(call.Pos()), sel.Sel.Name)
			return true
		})
	}
}
