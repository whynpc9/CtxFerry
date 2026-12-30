package main

// Parts the reform adds on top of design_components.go, ported from
// plans/desktop-reform/round-05/fixture/parts.go. The fixture's page heads
// and sample data stay there; these take live values.

import (
	"runtime"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// chip is a pill with an explicit icon, for states whose meaning is not a
// tone's default (local, encrypted, published).
func chip(t tone, icon *ui.SVG, label string) ui.Element {
	strongC, soft := t.colors()
	return ui.Row().Style(s.Gap(5), s.Padding(2, 8, 2, 6), s.Radius(radiusPill), s.Background(soft), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ico(icon, 12, strongC)
		cut(ui.Text(label).Style(s.FontSize(fsMeta), s.FontWeight(560), s.TextColor(strongC)))
	})
}

func chipStored() ui.Element  { return chip(toneOk, icCloud, "In the store") }
func chipQueued() ui.Element  { return chip(tonePending, icClock, "Queued") }
func chipLocal() ui.Element   { return chip(toneNeutral, icLaptop, "This device only") }
func chipEnc() ui.Element     { return chip(toneNeutral, icLock, "Encrypted") }
func chipShared() ui.Element  { return chip(toneNeutral, icSync, "Shared") }
func chipRouted() ui.Element  { return chip(toneOk, icRoute, "Routed") }
func chipNotRout() ui.Element { return chip(toneAttention, icRoute, "Not routed") }
func chipPage() ui.Element    { return chip(toneAccent, icGlobe, hostedPageLive) }

const hostedPageLive = "Hosted page live"

// chipState is the storage chip of an upload state.
func chipState(state string) ui.Element {
	switch state {
	case "stored":
		return chipStored()
	case "queued":
		return chipQueued()
	}
	return chipLocal()
}

// chipRun marks a run's outcome; a missing exit code is unknown.
func chipRun(exit *int) ui.Element {
	switch {
	case exit == nil:
		return chip(toneUnknown, icDashed, "Exit unknown")
	case *exit == 0:
		return chip(toneOk, icCheckCircle, "Exit 0")
	}
	return chip(toneBlocked, icX, "Exit "+strconv.Itoa(*exit))
}

func kindIcon(kind string) *ui.SVG {
	switch kind {
	case "report":
		return icFile
	case "result":
		return icListChk
	case "trace":
		return icActivity
	case "fixture":
		return icFlask
	}
	return icPackage
}

func kindColors(kind string) (s.Color, s.Color) {
	switch kind {
	case "report":
		return tk.Accent, tk.AccentSoft
	case "result":
		return tk.Pending, tk.PendingSoft
	case "fixture":
		return tk.Conflict, tk.ConflictSoft
	default:
		return tk.Muted, tk.UnknownSoft
	}
}

func kindBadge(kind string, boxSize, iconSize float32) ui.Element {
	fg, bg := kindColors(kind)
	return ui.Box().Style(
		s.Width(boxSize), s.Height(boxSize), s.Radius(radiusControl), s.Background(bg),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
	).Tooltip(kind).Children(func() {
		ico(kindIcon(kind), iconSize, fg)
	})
}

func kindTag(kind string) ui.Element {
	fg, bg := kindColors(kind)
	return ui.Row().Style(s.Gap(4), s.Padding(1, 7, 1, 5), s.Radius(4), s.Background(bg), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ico(kindIcon(kind), 12, fg)
		ui.Text(kind).Style(s.FontSize(fsMeta-0.5), s.FontWeight(560), s.TextColor(fg))
	})
}

type tcol struct {
	head  string
	width float32 // 0 = grow
	end   bool
}

// table is a card-hosted list: an overline header and selectable rows that
// share the column widths. pick is called with the clicked row; nil makes
// the rows static. Larger tables virtualize offscreen rows through ui.List
// with MadeWhileShown so scrolling the page keeps work bounded to the viewport.
func table(cols []tcol, n int, selected int, label func(r int) string, pick func(r int), cell func(r, col int)) ui.Element {
	renderRow := func(r int) {
		row := listRow(r == selected, func() {
			for ci, col := range cols {
				box := ui.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MinWidth(0), s.Overflow(s.ClipX))
				if col.width > 0 {
					box.Style(s.Width(col.width), s.Shrink(0))
				} else {
					box.Style(s.Grow(1), s.Basis(0))
				}
				if col.end {
					box.Style(s.Justify(s.End))
				}
				box.Children(func() { cell(r, ci) })
			}
		}).Style(s.Padding(sp2, sp3))
		if pick != nil {
			r := r
			row.Style(s.Cursor(s.CursorPointer)).OnClick(act(func() { pick(r) }))
			if label != nil {
				row.Label(label(r))
			}
		}
	}
	return ui.Column().Style(s.Gap(0)).Children(func() {
		ui.Row().Style(s.Padding(sp2, sp3+sp1), s.Gap(sp3), s.Background(tk.Sunken), s.BorderColor(tk.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			for _, col := range cols {
				o := overline(col.head)
				if col.width > 0 {
					o.Style(s.Width(col.width), s.Shrink(0))
				} else {
					o.Style(s.Grow(1), s.Basis(0))
				}
				if col.end {
					o.Style(s.TextAlign(s.End))
				}
			}
		})
		if n > 12 {
			indices := make([]int, n)
			for i := range indices {
				indices[i] = i
			}
			ui.List(indices, func(i int) int { return i }, func(r int, _ ui.ListRow) {
				renderRow(r)
			}).RowStyle(s.Radius(0)).EstimatedRowHeight(52).MadeWhileShown(func(int) bool { return true }).
				Style(s.Width(s.Fill), s.Padding(sp1), s.Gap(1))
			return
		}
		ui.Column().Style(s.Padding(sp1), s.Gap(1)).Children(func() {
			for r := 0; r < n; r++ {
				renderRow(r)
			}
		})
	})
}

// panel is a card with a header row.
func panel(icon *ui.SVG, t, sub string, trailing func(), fn func()) ui.Element {
	return card().Children(func() {
		cardHeader(icon, t, sub, trailing)
		fn()
	})
}

var factLabelW, factStateW float32 = 136, 128

// fact is one separately reported finding: label, state, explanation.
func fact(label string, st func(), detail string) {
	ui.Row().Style(s.Gap(sp3), s.Padding(sp2, 0), s.Align(s.Start)).Children(func() {
		ui.Text(label).Style(s.FontSize(fsBody), s.FontWeight(560), s.Width(factLabelW), s.NoShrink(true), s.Padding(2, 0, 0, 0))
		ui.Row().Style(s.Width(factStateW), s.NoShrink(true)).Children(st)
		if detail != "" {
			muted(detail).Style(s.Grow(1), s.Shrink(1), s.Padding(2, 0, 0, 0)).Selectable()
		} else {
			ui.Spacer()
		}
	})
}

func facts(fn func()) ui.Element {
	return ui.Column().Style(s.Gap(0)).Dividers(s.Rule{Width: 1, Color: tk.Border}).Children(fn)
}

// note is an inline explanation with an info icon.
func note(text string) ui.Element {
	return ui.Row().Style(s.Gap(sp2), s.Align(s.Start)).Children(func() {
		ico(icInfo, 14, tk.Muted).Style(s.Margin(1, 0, 0, 0))
		muted(text).Style(s.Grow(1), s.Shrink(1))
	})
}

// toneNote is a soft well with a tone icon and wrapped text.
func toneNote(t tone, heading, text string) ui.Element {
	strongC, soft := t.colors()
	return ui.Row().Style(s.Gap(sp2+2), s.Padding(sp2+2, sp3), s.Radius(radiusControl), s.Background(soft), s.Align(s.Start)).Children(func() {
		ico(t.icon(), 15, strongC).Style(s.Margin(1, 0, 0, 0))
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
			if heading != "" {
				ui.Text(heading).Style(s.FontSize(fsBody), s.FontWeight(620), s.TextColor(strongC))
			}
			if text != "" {
				body(text).Style(s.TextColor(tk.Text))
			}
		})
	})
}

// handoff2 is a terminal handoff: prerequisites, the working directory where
// the command resolves a Checkout from it, labelled commands and what to do
// afterwards. Every command carries --data-dir.
type handoff2 struct {
	title, why string
	cwd        string
	prereqs    []prereq
	commands   []string
	steps      []string
	after      string
}

func (d *desktop) handoffCard(h handoff2) ui.Element {
	return card().Children(func() {
		cardHeader(icTerminal, h.title, h.why, nil)
		d.handoffBody(h)
	})
}

func (d *desktop) handoffBody(h handoff2) {
	if len(h.prereqs) > 0 {
		ui.Column().Style(s.Gap(6)).Children(func() {
			for _, p := range h.prereqs {
				ui.Row().Style(s.Gap(sp2), s.Align(s.Start)).Children(func() {
					col, _ := p.t.colors()
					ico(p.t.icon(), 14, col).Style(s.Margin(2, 0, 0, 0))
					body(p.label).Style(s.Grow(1), s.Shrink(1))
				})
			}
		})
	}
	if h.cwd != "" {
		ui.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			ico(icFolderOp, 13, tk.Muted)
			muted("Working directory")
			cut(mono(h.cwd).Style(s.FontWeight(560))).Tooltip(h.cwd)
		})
	}
	for i, cmd := range h.commands {
		if i < len(h.steps) && h.steps[i] != "" {
			ui.Text(h.steps[i]).Key("step"+strconv.Itoa(i)).Style(s.FontSize(fsMeta), s.FontWeight(600), s.TextColor(tk.Muted), s.Margin(2, 0, -4, 0))
		}
		d.commandBlock(cmd, i == 0)
	}
	if h.after != "" {
		d.afterRun(h.after)
	}
}

// cdCommand prefixes a command with the directory it must run in, so the
// copied text resolves the same Checkout the view shows.
func cdCommand(dir, command string) string {
	if dir == "" {
		return command
	}
	if runtime.GOOS == "windows" {
		return "Set-Location -LiteralPath " + shellArgument(dir) + "; if ($?) { " + command + " }"
	}
	return "cd " + shellArgument(dir) + " && " + command
}

func split(left, right float32, fn func()) ui.Element {
	return ui.Box().Style(s.Columns(s.Tracks(s.Fr(left), s.Fr(right))), s.GapX(sp4), s.Align(s.Start)).Children(fn)
}

func stack(gap float32, fn func()) ui.Element {
	return ui.Column().Style(s.Gap(gap), s.MinWidth(0)).Children(fn)
}

// reviewFooter closes a review whose write has no preview token: what
// Cancel keeps, then the buttons.
func reviewFooter[V ui.BoolValue](text, cancel, confirm string, busy V, onCancel, onConfirm func()) {
	ui.Row().Style(s.Gap(sp2), s.Padding(sp3, 0, 0, 0), s.BorderColor(tk.Border), s.Align(s.Center), s.Wrap(true), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		muted(text).Style(s.Grow(1), s.Shrink(1), s.MinWidth(200))
		legibleDisabled(ui.Button(cancel), busy).OnClick(act(onCancel))
		legiblePrimary(ui.PrimaryButton(confirm), busy).OnClick(act(onConfirm))
	})
}

// sectionPicker is the segmented section switch of Artifacts and This
// device. Switching a section replaces the route's state; it never pushes.
func sectionPicker(selected *int, label string, sections []string, tabs bool, changed func()) {
	sig := bindChoice(selected, changed)
	if tabs {
		// Keep all device tabs in reach when the sidebar first expands.
		row := ui.Tabs(sig, sections...)
		row.Label(label).Style(s.Wrap(true))
		for i := range sections {
			row.Choice(i).Style(s.Padding(8, 6))
		}
	} else {
		ui.Segmented(sig, sections...).Label(label)
	}
}

// legiblePrimary is legibleDisabled for a primary action: it keeps a pale
// accent fill so its role stays visible.
func legiblePrimary[V ui.BoolValue](e ui.Element, disabled V) ui.Element {
	return e.Disabled(disabled).DimDisabled(false).
		Style(s.Disabled(s.Background(tk.AccentSoft), s.TextColor(tk.Muted), s.BorderWidth(1), s.BorderColor(tk.AccentSoft)))
}

// legibleDisabled keeps a disabled action readable: full opacity, muted
// text on a sunken fill, instead of MyGo's half-opacity dimming. It stays
// disabled for input and assistive technology.
func legibleDisabled[V ui.BoolValue](e ui.Element, disabled V) ui.Element {
	return e.Disabled(disabled).DimDisabled(false).
		Style(s.Disabled(s.Background(tk.Sunken), s.TextColor(tk.Muted), s.BorderWidth(1), s.BorderColor(tk.Border)))
}
