package main

import (
	"github.com/egoist/mygo/ui"
)

// The desktop keeps its state in plain Go structs: the route, each page's
// state and the last snapshot. MyGo 1.0 runs a view once and updates only
// what reads signals, so stable shell and page regions stay mounted in
// scoped DynamicOn boundaries keyed by comparable summaries of the state
// they actually show, while properties like disabled state and readback
// status bind locally. Handlers are wrapped with act, results of work off
// the render thread are applied through runDesktop / runDesktopOn, and the
// widgets that edit a field are given a signal by bindValue or bindText.
//
// Each mounted binding registers with ui.OnCleanup so rerendering one
// region never clears another region's bindings. What a remake would lose
// is kept outside it: the page scroll in a ScrollState per page, and the
// text field being typed in, which takes the focus and selection back
// (keepFocus).

// rev is the revision of the desktop's state bumped by user actions and
// test redraws. Scoped regions compare their own keys before remaking.
var rev = ui.NewSignal(uint64(0))

// edits counts the user's edits of text fields. Typing does not remake the
// content, as that would take the caret from the field; what follows the
// text as it is typed reads edits in a binding (typed).
var edits = ui.NewSignal(uint64(0))

// desktopSignals separates background update notifications by data domain so
// unrelated regions do not even re-evaluate their keys when a background
// read finishes.
type desktopSignals struct {
	snapshot        *ui.Signal[uint64]
	evidence        *ui.Signal[uint64]
	workProjects    *ui.Signal[uint64]
	project         *ui.Signal[uint64]
	artifactsFilter *ui.Signal[uint64]
	other           *ui.Signal[uint64]
}

func (d *desktop) sig() *desktopSignals {
	if d.signals == nil {
		d.signals = &desktopSignals{
			snapshot:        ui.NewSignal(uint64(0)),
			evidence:        ui.NewSignal(uint64(0)),
			workProjects:    ui.NewSignal(uint64(0)),
			project:         ui.NewSignal(uint64(0)),
			artifactsFilter: ui.NewSignal(uint64(0)),
			other:           ui.NewSignal(uint64(0)),
		}
	}
	return d.signals
}

// read subscribes the current computation to rev and any domain signals
// whose state it reads.
func (d *desktop) read(sigs ...*ui.Signal[uint64]) uint64 {
	n := rev.Get()
	for _, s := range sigs {
		if s != nil {
			n += s.Get()
		}
	}
	return n
}

// bumpSignal advances sig now, or once the current render pass finishes.
func bumpSignal(sig *ui.Signal[uint64], recordFocus bool) {
	if renderDepth > 0 {
		if pendingSignals == nil {
			pendingSignals = map[*ui.Signal[uint64]]bool{}
		}
		pendingSignals[sig] = pendingSignals[sig] || recordFocus
		if !again {
			again = true
			post(func() {
				again = false
				queued := pendingSignals
				pendingSignals = nil
				for s, focus := range queued {
					bumpSignal(s, focus)
				}
			})
		}
		return
	}
	if recordFocus {
		restoreField, restoreSel = focusedField, focusedSel()
	}
	if sig == rev {
		pullBound()
	}
	sig.Update(func(n uint64) uint64 { return n + 1 })
}

// invalidate notifies state changes after a handler or test redraw.
func invalidate() {
	bumpSignal(rev, true)
}

// notify advances a single domain signal without waking unrelated regions.
func notifySignal(sig *ui.Signal[uint64]) {
	if sig == nil {
		invalidate()
		return
	}
	bumpSignal(sig, false)
}

var (
	// renderDepth tracks nested render passes, post is the window's Post
	// callback, and again / pendingSignals coalesce invalidations queued
	// while a render pass is running.
	renderDepth    int
	again          bool
	pendingSignals map[*ui.Signal[uint64]]bool
	post           func(func())
)

// render runs fn while tracking the render pass for the window c.
// Unlike a single whole-window render, it does not clear sibling regions'
// bindings; each binding cleans itself up via ui.OnCleanup.
func render(c *ui.Context, fn func()) {
	post = c.Post
	renderDepth++
	defer func() { renderDepth-- }()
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

// activeBindings syncs, for each currently mounted widget, its signal's
// value back into the field it edits (sync) and pushes programmatic struct
// mutations back into still-mounted widget signals (pull). Each binding
// unregisters itself through ui.OnCleanup when its region is disposed so
// remaking one region cannot clear another region's input bindings.
type boundEntry struct {
	sync func()
	pull func()
}

var (
	nextBindingID  uint64
	activeBindings = map[uint64]boundEntry{}
)

func registerBinding(sync, pull func()) {
	nextBindingID++
	id := nextBindingID
	activeBindings[id] = boundEntry{sync: sync, pull: pull}
	ui.OnCleanup(func() {
		delete(activeBindings, id)
	})
}

func syncBound() {
	if len(activeBindings) == 0 {
		return
	}
	fns := make([]func(), 0, len(activeBindings))
	for _, b := range activeBindings {
		if b.sync != nil {
			fns = append(fns, b.sync)
		}
	}
	for _, sync := range fns {
		sync()
	}
}

func pullBound() {
	if len(activeBindings) == 0 {
		return
	}
	fns := make([]func(), 0, len(activeBindings))
	for _, b := range activeBindings {
		if b.pull != nil {
			fns = append(fns, b.pull)
		}
	}
	for _, pull := range fns {
		pull()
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
	last := *p
	sig := ui.NewSignal(last)
	// Whichever comes first, a handler syncing the bound fields or the
	// watch after it, takes the widget's value in and tells what follows it.
	sync := func() {
		if v := sig.Peek(); v != last {
			last = v
			if *p != v {
				*p = v
				edited()
			}
		}
	}
	// When Go code mutates *p while this widget remains mounted (for example
	// a file dialog or a test calling redraw), push *p into the widget signal.
	pull := func() {
		if v := *p; v != last {
			last = v
			if sig.Peek() != v {
				sig.Set(v)
				edits.Update(func(n uint64) uint64 { return n + 1 })
			}
		}
	}
	registerBinding(sync, pull)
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
	registerBinding(take, nil)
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
	return searchFieldOn(p, key, invalidate)
}

// searchFieldOn is a search field whose edits notify onEdit, allowing the
// field itself to stay mounted (preserving focus, selection and undo) while
// only the filtered list updates.
func searchFieldOn(p *string, key string, onEdit func()) *ui.TextInputElement {
	in := ui.SearchField(bindSignal(p, onEdit))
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
		restoreField = ""
	}
}

// never is a condition that holds nothing back.
func never() bool { return false }
