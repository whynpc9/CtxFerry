package main

import (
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
