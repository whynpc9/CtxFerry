package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// newTester opens view in a Tester that closes as the test ends, so the
// views of earlier tests no longer follow the desktop's revision.
func newTester(t *testing.T, view func(), width, height float32) *ui.Tester {
	t.Helper()
	window := ui.NewTester(view, width, height)
	t.Cleanup(window.Close)
	return window
}

// redraw makes the content anew from the state a test changed in place,
// then lays it out, as the next frame did before MyGo 1.0.
func redraw(window *ui.Tester) {
	invalidate()
	window.Frame()
}

// revised is a view made anew from the desktop's state as rev changes, as
// the window's content is, for a test of one part of a page.
func revised(fn func()) func() {
	return func() {
		c := ui.Current()
		ui.DynamicOn(rev.Get, func(uint64) { render(c, fn) })
	}
}
