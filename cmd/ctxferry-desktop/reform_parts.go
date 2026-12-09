package main

// Parts the reform adds on top of design_components.go, ported from
// plans/desktop-reform/round-05/fixture/parts.go. The fixture's page heads
// and sample data stay there; these take live values.

import (
	"runtime"
	"strconv"

	"github.com/egoist/mygo/ui"
)

// chip is a pill with an explicit icon, for states whose meaning is not a
// tone's default (local, encrypted, published).
func chip(c *ui.Context, t tone, icon *ui.SVG, label string) ui.Element {
	strongC, soft := t.colors()
	return ui.Row(c).Gap(5).Padding(2, 8, 2, 6).Radius(radiusPill).Background(soft).Shrink(0).AlignItems(ui.Center).Children(func() {
		ico(c, icon, 12, strongC)
		cut(ui.Text(c, label).FontSize(fsMeta).FontWeight(560).TextColor(strongC))
	})
}

func chipStored(c *ui.Context) ui.Element  { return chip(c, toneOk, icCloud, "In the store") }
func chipQueued(c *ui.Context) ui.Element  { return chip(c, tonePending, icClock, "Queued") }
func chipLocal(c *ui.Context) ui.Element   { return chip(c, toneNeutral, icLaptop, "This device only") }
func chipEnc(c *ui.Context) ui.Element     { return chip(c, toneNeutral, icLock, "Encrypted") }
func chipShared(c *ui.Context) ui.Element  { return chip(c, toneNeutral, icSync, "Shared") }
func chipRouted(c *ui.Context) ui.Element  { return chip(c, toneOk, icRoute, "Routed") }
func chipNotRout(c *ui.Context) ui.Element { return chip(c, toneAttention, icRoute, "Not routed") }
func chipPage(c *ui.Context) ui.Element    { return chip(c, toneAccent, icGlobe, hostedPageLive) }

const hostedPageLive = "Hosted page live"

// chipState is the storage chip of an upload state.
func chipState(c *ui.Context, state string) ui.Element {
	switch state {
	case "stored":
		return chipStored(c)
	case "queued":
		return chipQueued(c)
	}
	return chipLocal(c)
}

// chipRun marks a run's outcome; a missing exit code is unknown.
func chipRun(c *ui.Context, exit *int) ui.Element {
	switch {
	case exit == nil:
		return chip(c, toneUnknown, icDashed, "Exit unknown")
	case *exit == 0:
		return chip(c, toneOk, icCheckCircle, "Exit 0")
	}
	return chip(c, toneBlocked, icX, "Exit "+strconv.Itoa(*exit))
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

func kindTag(c *ui.Context, kind string) ui.Element {
	return ui.Row(c).Gap(4).Padding(1, 7, 1, 5).Radius(4).Background(tk.UnknownSoft).Shrink(0).AlignItems(ui.Center).Children(func() {
		ico(c, kindIcon(kind), 12, tk.Muted)
		ui.Text(c, kind).FontSize(fsMeta - 0.5).FontWeight(520).TextColor(tk.Muted)
	})
}

type tcol struct {
	head  string
	width float32 // 0 = grow
	end   bool
}

// table is a card-hosted list: an overline header and selectable rows that
// share the column widths. pick is called with the clicked row; nil makes
// the rows static.
func table(c *ui.Context, cols []tcol, n int, selected int, label func(r int) string, pick func(r int), cell func(r, col int)) ui.Element {
	return ui.Column(c).Gap(0).Children(func() {
		ui.Row(c).Padding(sp2, sp3+sp1).Gap(sp3).Background(tk.Sunken).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).Children(func() {
			for _, col := range cols {
				o := overline(c, col.head)
				if col.width > 0 {
					o.Width(col.width).Shrink(0)
				} else {
					o.Grow(1).Basis(0)
				}
				if col.end {
					o.TextAlign(ui.End)
				}
			}
		})
		ui.Column(c).Padding(sp1).Gap(1).Children(func() {
			for r := 0; r < n; r++ {
				row := listRow(c.Key(r), r == selected, func() {
					for ci, col := range cols {
						box := ui.Row(c).Gap(sp2).AlignItems(ui.Center).MinWidth(0).ClipX()
						if col.width > 0 {
							box.Width(col.width).Shrink(0)
						} else {
							box.Grow(1).Basis(0)
						}
						if col.end {
							box.Justify(ui.End)
						}
						box.Children(func() { cell(r, ci) })
					}
				}).Padding(sp2, sp3)
				if pick != nil {
					r := r
					row.Cursor(ui.CursorPointer).OnClick(func() { pick(r) })
					if label != nil {
						row.Label(label(r))
					}
				}
			}
		})
	})
}

// panel is a card with a header row.
func panel(c *ui.Context, icon *ui.SVG, t, sub string, trailing func(), fn func()) ui.Element {
	return card(c).Children(func() {
		cardHeader(c, icon, t, sub, trailing)
		fn()
	})
}

var factLabelW, factStateW float32 = 136, 128

// fact is one separately reported finding: label, state, explanation.
func fact(c *ui.Context, label string, st func(), detail string) {
	ui.Row(c).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(560).Width(factLabelW).Shrink(0).Padding(2, 0, 0, 0)
		ui.Row(c).Width(factStateW).Shrink(0).Children(st)
		if detail != "" {
			muted(c, detail).Grow(1).Shrink(1).Padding(2, 0, 0, 0).Selectable()
		} else {
			ui.Spacer(c)
		}
	})
}

func facts(c *ui.Context, fn func()) ui.Element {
	return ui.Column(c).Gap(0).Dividers(1, tk.Border).Children(fn)
}

// note is an inline explanation with an info icon.
func note(c *ui.Context, text string) ui.Element {
	return ui.Row(c).Gap(sp2).AlignItems(ui.Start).Children(func() {
		ico(c, icInfo, 14, tk.Muted).Margin(1, 0, 0, 0)
		muted(c, text).Grow(1).Shrink(1)
	})
}

// toneNote is a soft well with a tone icon and wrapped text.
func toneNote(c *ui.Context, t tone, heading, text string) ui.Element {
	strongC, soft := t.colors()
	return ui.Row(c).Gap(sp2+2).Padding(sp2+2, sp3).Radius(radiusControl).Background(soft).AlignItems(ui.Start).Children(func() {
		ico(c, t.icon(), 15, strongC).Margin(1, 0, 0, 0)
		ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
			if heading != "" {
				ui.Text(c, heading).FontSize(fsBody).FontWeight(620).TextColor(strongC)
			}
			if text != "" {
				body(c, text).TextColor(tk.Text)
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

func (d *desktop) handoffCard(c *ui.Context, h handoff2) ui.Element {
	return card(c).Children(func() {
		cardHeader(c, icTerminal, h.title, h.why, nil)
		d.handoffBody(c, h)
	})
}

func (d *desktop) handoffBody(c *ui.Context, h handoff2) {
	if len(h.prereqs) > 0 {
		ui.Column(c).Gap(6).Children(func() {
			for _, p := range h.prereqs {
				ui.Row(c).Gap(sp2).AlignItems(ui.Start).Children(func() {
					col, _ := p.t.colors()
					ico(c, p.t.icon(), 14, col).Margin(2, 0, 0, 0)
					body(c, p.label).Grow(1).Shrink(1)
				})
			}
		})
	}
	if h.cwd != "" {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			ico(c, icFolderOp, 13, tk.Muted)
			muted(c, "Working directory")
			cut(mono(c, h.cwd).FontWeight(560)).Tooltip(h.cwd)
		})
	}
	for i, cmd := range h.commands {
		if i < len(h.steps) && h.steps[i] != "" {
			ui.Text(c.Key("step"+strconv.Itoa(i)), h.steps[i]).FontSize(fsMeta).FontWeight(600).TextColor(tk.Muted).Margin(2, 0, -4, 0)
		}
		d.commandBlock(c.Key("cmd"+strconv.Itoa(i)), cmd, i == 0)
	}
	if h.after != "" {
		d.afterRun(c, h.after)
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

func split(c *ui.Context, left, right float32, fn func()) ui.Element {
	return ui.Grid(c).ColumnTracks(ui.Fr(left), ui.Fr(right)).GapX(sp4).AlignItems(ui.Start).Children(fn)
}

func stack(c *ui.Context, gap float32, fn func()) ui.Element {
	return ui.Column(c).Gap(gap).MinWidth(0).Children(fn)
}

// reviewFooter closes a review whose write has no preview token: what
// Cancel keeps, then the buttons.
func reviewFooter(c *ui.Context, text, cancel, confirm string, busy bool, onCancel, onConfirm func()) {
	ui.Row(c).Gap(sp2).Padding(sp3, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).AlignItems(ui.Center).Wrap().Children(func() {
		muted(c, text).Grow(1).Shrink(1).MinWidth(200)
		legibleDisabled(ui.Button(c, cancel), busy).OnClick(onCancel)
		legiblePrimary(ui.PrimaryButton(c, confirm), busy).OnClick(onConfirm)
	})
}

// sectionPicker is the segmented section switch of Artifacts and This
// device. Switching a section replaces the route's state; it never pushes.
func sectionPicker(c *ui.Context, selected *int, label string, sections []string, tabs bool, changed func()) {
	before := *selected
	if tabs {
		ui.Tabs(c, selected, sections...).Label(label)
	} else {
		ui.Segmented(c, selected, sections...).Label(label)
	}
	if *selected != before && changed != nil {
		changed()
	}
}

// legiblePrimary is legibleDisabled for a primary action: it keeps a pale
// accent fill so its role stays visible.
func legiblePrimary(e ui.Element, disabled bool) ui.Element {
	e = e.Disabled(disabled)
	if disabled {
		e = e.DimDisabled(false).Background(tk.AccentSoft).TextColor(tk.Muted).Border(1, tk.AccentSoft)
	}
	return e
}

// legibleDisabled keeps a disabled action readable: full opacity, muted
// text on a sunken fill, instead of MyGo's half-opacity dimming. It stays
// disabled for input and assistive technology.
func legibleDisabled(e ui.Element, disabled bool) ui.Element {
	e = e.Disabled(disabled)
	if disabled {
		e = e.DimDisabled(false).Background(tk.Sunken).TextColor(tk.Muted).Border(1, tk.Border)
	}
	return e
}
