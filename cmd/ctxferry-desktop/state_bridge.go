package main

import (
	"github.com/egoist/mygo/ui"
)

// The desktop keeps its state in plain Go structs: the route, each page's
// state and the last snapshot. MyGo 1.0 runs a view once and updates only
// what reads signals, so the window's content is made in a DynamicOn keyed
// by rev, and every change to that state ends with invalidate, which makes
// the content anew from the structs. Handlers are wrapped with act, results
// of work off the render thread are applied through runDesktop, and the
// widgets that edit a field are given a signal by bindValue or bindText.
//
// What a remake would lose is kept outside it: the page scroll in a
// ScrollState per page, and the text field being typed in, which takes the
// focus and selection back (keepFocus).

// rev is the revision of the desktop's state that the window shows.
var rev = ui.NewSignal(uint64(0))

// edits counts the user's edits of text fields. Typing does not remake the
// content, as that would take the caret from the field; what follows the
// text as it is typed reads edits in a binding (typed).
var edits = ui.NewSignal(uint64(0))

// invalidate makes the content anew from the desktop's state, as a handler
// or an applied result ends. Called while the content is being made, as by
// work a page starts and a test runs in place, it makes it anew once that
// is done: what was made before the change shows it, as the next frame did
// before MyGo 1.0.
func invalidate() {
	if rendering {
		if !again {
			again = true
			post(func() {
				again = false
				invalidate()
			})
		}
		return
	}
	restoreField, restoreSel = focusedField, focusedSel()
	rev.Update(func(n uint64) uint64 { return n + 1 })
}

var (
	// rendering is true while the content is being made, in the window's
	// post, and again while a remake waits for it.
	rendering, again bool
	post             func(func())
)

// render makes the content with fn, for the window c.
func render(c *ui.Context, fn func()) {
	bound = bound[:0]
	post, rendering = c.Post, true
	defer func() { rendering = false }()
	fn()
}

// act wraps a handler that changes the desktop's state: the fields bound to
// widgets take what the user set first, and the content is made anew after.
func act(fn func()) func() {
	return func() {
		syncBound()
		if fn != nil {
			fn()
		}
		invalidate()
	}
}

// typing wraps the OnChange of a text field: reset clears what the edit
// makes stale, as a preview of the text before, and reports whether it
// cleared anything. Only then is the content made anew, which takes the
// field's undo with it; an edit that clears nothing wakes what follows the
// text (typed).
func typing(reset func() bool) func() {
	return func() {
		syncBound()
		if reset() {
			invalidate()
		}
	}
}

// live makes the elements of fn, and makes them anew as the user types:
// for what shows the text of a field as it is typed, as a command built of
// it. The field itself stays outside, so that it keeps the caret.
func live(fn func()) {
	ui.Dynamic(func() {
		edits.Get()
		ui.Untrack(func() struct{} {
			fn()
			return struct{}{}
		})
	})
}

// typed returns cond as a binding that runs again as the user types, for a
// property that follows a text field, as a button enabled once it is filled.
func typed(cond func() bool) func() bool {
	return func() bool {
		edits.Get()
		return cond()
	}
}

// bound syncs, for each widget of the content made last, its signal's
// value back into the field it edits.
var bound []func()

func syncBound() {
	for _, sync := range bound {
		sync()
	}
}

// bindValue returns a signal holding *p for a widget that edits it, as a
// select, a check box or a tab bar: what the user chooses goes into *p and
// makes the content anew.
func bindValue[T comparable](p *T) *ui.Signal[T] {
	return bindSignal(p, invalidate)
}

// bindChoice is bindValue that runs chosen, as a handler, once the user's
// choice is in *p.
func bindChoice[T comparable](p *T, chosen func()) *ui.Signal[T] {
	return bindSignal(p, act(chosen))
}

func bindSignal[T comparable](p *T, edited func()) *ui.Signal[T] {
	sig := ui.NewSignal(*p)
	// Whichever comes first, a handler syncing the bound fields or the
	// watch after it, takes the value in and tells what follows it.
	sync := func() {
		if v := sig.Peek(); *p != v {
			*p = v
			edited()
		}
	}
	bound = append(bound, sync)
	ui.Watch(sig.Get, func(_, _ T) { sync() })
	return sig
}

// bindIndex returns the selection of a list or table showing items, by
// their keys, for the index *p of the item chosen: what the user chooses
// goes into *p, then chosen runs, if given, and the content is made anew.
func bindIndex[T any, K comparable](p *int, items []T, key func(T) K, chosen func()) *ui.Signal[K] {
	var at K
	if *p >= 0 && *p < len(items) {
		at = key(items[*p])
	}
	sig := ui.NewSignal(at)
	sync := func() bool {
		for i, item := range items {
			if key(item) == sig.Peek() && i != *p {
				*p = i
				return true
			}
		}
		return false
	}
	take := func() {
		if sync() {
			act(chosen)()
		}
	}
	bound = append(bound, take)
	ui.Watch(sig.Get, func(_, _ K) { take() })
	return sig
}

// bindText returns a signal holding *p for a text field: what the user
// types goes into *p, and wakes what follows it (typed), without making
// the content anew.
func bindText(p *string) *ui.Signal[string] {
	return bindSignal(p, func() { edits.Update(func(n uint64) uint64 { return n + 1 }) })
}

// The text field with the focus, by its key, and where its selection was
// as the content was last made anew.
var (
	focusedField string
	focusedSel   = func() [2]int { return [2]int{} }
	restoreField string
	restoreSel   [2]int
)

// textInput is a text field editing *p, known by key: a handler running
// as the user types, as one clearing a preview, makes the content anew, and
// the field made anew takes back the focus and selection it had.
func textInput(p *string, key string) *ui.TextInputElement {
	in := ui.TextInput(bindText(p))
	keepFocus(in.Element, key, in.TextSelection, func(start, end int) { in.SetTextSelection(start, end) })
	return in
}

// searchField is a search field filtering what the content shows by *p:
// each edit makes the content anew, and the field keeps the focus.
func searchField(p *string, key string) *ui.TextInputElement {
	in := ui.SearchField(bindSignal(p, invalidate))
	keepFocus(in.Element, key, in.TextSelection, func(start, end int) { in.SetTextSelection(start, end) })
	return in
}

// textArea is textInput for text of several lines.
func textArea(p *string, key string) *ui.TextAreaElement {
	in := ui.TextArea(bindText(p))
	keepFocus(in.Element, key, in.TextSelection, func(start, end int) { in.SetTextSelection(start, end) })
	return in
}

func keepFocus(el ui.Element, key string, sel func() (int, int), setSel func(start, end int)) {
	el.OnFocus(func(on bool) {
		switch {
		case on:
			focusedField = key
			focusedSel = func() [2]int {
				start, end := sel()
				return [2]int{start, end}
			}
		case focusedField == key:
			focusedField = ""
			focusedSel = func() [2]int { return [2]int{} }
		}
	})
	if key != "" && key == restoreField {
		el.AutoFocus(ui.FocusOptions{PreventScroll: true})
		setSel(restoreSel[0], restoreSel[1])
	}
}

// never is a condition that holds nothing back.
func never() bool { return false }
