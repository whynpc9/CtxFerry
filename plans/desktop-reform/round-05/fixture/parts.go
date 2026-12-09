package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Components the reform adds on top of the shipped design_components.go.
// Each is built from the same tokens and text roles.

// chip is a pill with an explicit icon, for states whose meaning is not a
// tone's default (local, encrypted, published).
func chip(c *ui.Context, t tone, icon *ui.SVG, label string) ui.Element {
	strongC, soft := t.colors()
	return ui.Row(c).Gap(5).Padding(2, 8, 2, 6).Radius(radiusPill).Background(soft).Shrink(0).AlignItems(ui.Center).Children(func() {
		ico(c, icon, 12, strongC)
		cut(ui.Text(c, label).FontSize(fsMeta).FontWeight(560).TextColor(strongC))
	})
}

// Fixed meanings, used on every frame.
func chipStored(c *ui.Context) ui.Element  { return chip(c, toneOk, icCloud, "In the store") }
func chipQueued(c *ui.Context) ui.Element  { return chip(c, tonePending, icClock, "Queued") }
func chipLocal(c *ui.Context) ui.Element   { return chip(c, toneNeutral, icLaptop, "This device only") }
func chipEnc(c *ui.Context) ui.Element     { return chip(c, toneNeutral, icLock, "Encrypted") }
func chipShared(c *ui.Context) ui.Element  { return chip(c, toneNeutral, icSync, "Shared") }
func chipDevOnly(c *ui.Context) ui.Element { return chip(c, toneNeutral, icLaptop, "This device only") }
func chipRouted(c *ui.Context) ui.Element  { return chip(c, toneOk, icRoute, "Routed") }
func chipNotRout(c *ui.Context) ui.Element { return chip(c, toneAttention, icRoute, "Not routed") }
func chipPage(c *ui.Context) ui.Element    { return chip(c, toneAccent, icGlobe, "Hosted page live") }
func chipExit(c *ui.Context, code string) ui.Element {
	if code == "0" {
		return chip(c, toneOk, icCheckCircle, "Exit 0")
	}
	return chip(c, toneBlocked, icX, "Exit "+code)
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

// kindTag: neutral tag with the kind's icon.
func kindTag(c *ui.Context, kind string) ui.Element {
	return ui.Row(c).Gap(4).Padding(1, 7, 1, 5).Radius(4).Background(tk.UnknownSoft).Shrink(0).AlignItems(ui.Center).Children(func() {
		ico(c, kindIcon(kind), 12, tk.Muted)
		ui.Text(c, kind).FontSize(fsMeta - 0.5).FontWeight(520).TextColor(tk.Muted)
	})
}

// ---------- Tables ----------

type tcol struct {
	head  string
	width float32 // 0 = grow
	end   bool
}

// table is a card-hosted list: an overline header and selectable rows. The
// column widths are shared by header and rows.
func table(c *ui.Context, cols []tcol, n int, selected int, cell func(r, col int)) ui.Element {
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
				listRow(c, r == selected, func() {
					for ci, col := range cols {
						box := ui.Row(c).Gap(sp2).AlignItems(ui.Center).MinWidth(0)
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
			}
		})
	})
}

// ---------- Sections ----------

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
			muted(c, detail).Grow(1).Shrink(1).Padding(2, 0, 0, 0)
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

// toneNote: a soft well with a tone icon and wrapped text.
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

// ---------- CLI handoff ----------

type handoff2 struct {
	title, why string
	cwd        string // working directory, where the command resolves a Checkout from it
	prereqs    []prereq
	commands   []string
	after      string
	refresh    string
	steps      []string // labels above each command, for multi-step handoffs
}

// handoffCard is cliHandoff with the working directory row and labelled
// steps. Every command carries --data-dir, which names the data root.
func handoffCard(c *ui.Context, h handoff2) ui.Element {
	return card(c).Children(func() {
		cardHeader(c, icTerminal, h.title, h.why, nil)
		handoffBody(c, h)
	})
}

func handoffBody(c *ui.Context, h handoff2) {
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
			mono(c, h.cwd).FontWeight(560)
		})
	}
	for i, cmd := range h.commands {
		if i < len(h.steps) && h.steps[i] != "" {
			ui.Text(c, h.steps[i]).FontSize(fsMeta).FontWeight(600).TextColor(tk.Muted).Margin(2, 0, -4, 0)
		}
		cmdBlockP(c, cmd, i == 0)
	}
	if h.after != "" {
		afterRun(c, h.after, h.refresh)
	}
}

func dd(s string) string { return strings.TrimSpace(s) }

// ---------- Project header ----------

var projectTabs = []string{"Overview", "Environment", "Context", "Resources", "Credentials", "Runs & artifacts", "Skills"}

// projectHead is the shared head of every Project tab: name, tags, the
// Checkout every tab uses, its branch and resolved variant, and the tabs.
func projectHead(c *ui.Context, tab string, compact bool) {
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
		title(c, atlasAPI)
		idChip(c, atlasAPIID)
		tag(c, "backend")
		tag(c, "dotnet")
		ui.Spacer(c)
		chip(c, toneNeutral, icCheck, "Subscribed")
	})
	items := []scopeItem{
		{label: "Checkout", value: chkMain, id: chkMainID, icon: icFolder},
		{label: "Branch", value: chkMainBr, icon: icBranch},
		{label: "Variant", value: "staging", icon: icLayers},
	}
	scopeBar(c, items, func() {
		if !compact {
			ui.Text(c, "matches "+stagingPat).FontSize(fsMeta).TextColor(tk.Muted)
			ui.Box(c).Width(1).Height(18).Background(tk.Border)
		}
		linkButton(c, "Change Checkout", nil)
	})
	sel := 0
	for i, t := range projectTabs {
		if t == tab {
			sel = i
		}
	}
	ui.Tabs(c, &sel, projectTabs...).Label("Project tabs")
}

func projectsChrome(s snap, crumbs ...string) chrome {
	return chrome{nav: "projects", crumbs: append([]string{"Projects"}, crumbs...), s: s}
}

// ---------- Artifacts header ----------

var artifactSections = []string{"Library", "Runs", "Uploads", "Store", "Retention"}

func artifactsHead(c *ui.Context, section, sub string, scope string) {
	pageHeader(c, "Artifacts", sub, nil)
	sel := 0
	for i, t := range artifactSections {
		if t == section {
			sel = i
		}
	}
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
		ui.Segmented(c, &sel, artifactSections...).Label("Artifacts section")
		ui.Spacer(c)
		if scope != "" {
			muted(c, "Project")
			p := scope
			ui.Select(c, &p, []string{"All Projects", atlasAPI, atlasWeb}).Width(170).Label("Project filter")
		}
	})
}

func artifactsChrome(s snap, crumbs ...string) chrome {
	return chrome{nav: "artifacts", crumbs: append([]string{"Artifacts"}, crumbs...), s: s}
}

// ---------- This device header ----------

var deviceSections = []string{"Identity", "Shims", "Agent delivery", "Providers", "Device context", "Endpoint overrides", "Device Skills", "Artifact cache"}

func deviceHead(c *ui.Context, section, sub string) {
	pageHeader(c, "This device", sub, nil)
	sel := 0
	for i, t := range deviceSections {
		if t == section {
			sel = i
		}
	}
	ui.Tabs(c, &sel, deviceSections...).Label("This device sections")
}

func deviceChrome(s snap, crumbs ...string) chrome {
	return chrome{nav: "device", crumbs: append([]string{"This device"}, crumbs...), s: s}
}

func syncChrome(s snap, back string, crumbs ...string) chrome {
	return chrome{nav: "sync", back: back, crumbs: append([]string{"Sync"}, crumbs...), s: s}
}

// ---------- Two-column layouts ----------

func split(c *ui.Context, left, right float32, fn func()) ui.Element {
	return ui.Grid(c).ColumnTracks(ui.Fr(left), ui.Fr(right)).GapX(sp4).AlignItems(ui.Start).Children(fn)
}

func stack(c *ui.Context, gap float32, fn func()) ui.Element {
	return ui.Column(c).Gap(gap).MinWidth(0).Children(fn)
}

// cliExec keeps --data-dir before "--", so it reaches ctxferry, not the
// program. The last argument is the "-- program …" part.
func cliExec(first string, more ...string) string {
	tail := more[len(more)-1]
	lines := append([]string{"ctxferry " + first}, more[:len(more)-1]...)
	lines = append(lines, "--data-dir "+dataRoot, tail)
	return strings.Join(lines, " \\\n    ")
}

// plainFooter closes a review whose write has no preview token: what
// Cancel keeps, then the buttons.
func plainFooter(c *ui.Context, text, cancel, confirm string) {
	ui.Row(c).Gap(sp2).Padding(sp3, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).AlignItems(ui.Center).Children(func() {
		muted(c, text).Grow(1).Shrink(1)
		ui.Button(c, cancel)
		ui.PrimaryButton(c, confirm)
	})
}
