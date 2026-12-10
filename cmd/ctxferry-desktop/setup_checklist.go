package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// The setup checklist on Home (issue #89): the device setup a Workspace
// still lacks, derived from the reads Home already makes. Nothing is
// persisted; the card appears while a required step is open, clears after
// Refresh once both are done, and returns if either regresses.

type setupStepState int

const (
	stepOpen setupStepState = iota
	stepDone
	stepReading
	stepUnreadable
)

type setupStep struct {
	state  setupStepState
	reason string
	err    error  // set when unreadable
	path   string // the file that could not be read, when one is known
	full   string // the untrimmed reason, for the tooltip
	// noHandoff: the step's change needs a decision made on its target.
	noHandoff bool
}

// pending is whether the step holds the card open and counts as an open
// item: "reading…" does not, so a launch never flashes the card.
func (s setupStep) pending() bool { return s.state == stepOpen || s.state == stepUnreadable }

// bindStep: done once this device has a bound Checkout.
func (d *desktop) bindStep() setupStep {
	switch n := len(d.data.Bindings); {
	case d.data.BindingsErr != nil:
		return setupStep{state: stepUnreadable, err: d.data.BindingsErr}
	case n == 0:
		return setupStep{reason: "Run this in the repository to create a Project, or to add a Checkout of a joined one."}
	case n == 1:
		b := d.data.Bindings[0]
		return setupStep{state: stepDone, reason: b.Project + " at " + homePath(b.Path), full: b.Project + " at " + b.Path}
	default:
		return setupStep{state: stepDone, reason: plural(n, "directory", "directories") + " bound"}
	}
}

// deliveryStep: done when the CtxFerry Skill is installed and an
// instruction block or the hook delivers context inject (the condition
// deliveryAttention checks). An entry that could not be read keeps the
// step unreadable, never done.
func (d *desktop) deliveryStep() setupStep {
	e := &d.evidence
	if !e.loaded {
		return setupStep{state: stepReading, reason: "Reading agent delivery…"}
	}
	if e.deliveryErr != nil {
		return setupStep{state: stepUnreadable, err: e.deliveryErr}
	}
	if deliveryAttention(e.delivery) == "" {
		return setupStep{state: stepDone, reason: "CtxFerry Skill installed · delivery: " + deliveryMode(e.delivery)}
	}
	entries := append(append([]app.DeliveryEntry{}, e.delivery.Skill...), e.delivery.Instructions...)
	for _, entry := range append(entries, e.delivery.Hook) {
		if entry.State == "unreadable" {
			var err error = errors.New("unreadable")
			if entry.Error != nil {
				err = entry.Error
			}
			return setupStep{state: stepUnreadable, err: err, path: entry.Path}
		}
	}
	if foreign := foreignSkill(e.delivery); foreign != "" {
		// Every bootstrap install stops at it; replacing it is a decision
		// Agent delivery offers, with --force.
		return setupStep{reason: "A ctxferry Skill that CtxFerry did not install is at " + homePath(foreign) +
			". Move it aside and Refresh, or replace it from Agent delivery.", full: foreign, noHandoff: true}
	}
	// Paths stay on Agent delivery, which lists each file.
	reason := "No instruction block or SessionStart hook delivers context inject."
	for _, s := range e.delivery.Skill {
		if s.State != "installed" {
			reason = "The CtxFerry Skill is " + s.State + " on this device."
			break
		}
	}
	return setupStep{reason: reason + " Preview, then install, in a terminal."}
}

// setupVisible is whether Home shows the checklist. While the delivery
// read is in flight it shows only if binding is already known to be open.
func (d *desktop) setupVisible() bool {
	return d.bindStep().state != stepDone || d.deliveryStep().pending()
}

// setupByPage counts the open steps by the destination that owns them, for
// the rail and sidebar badges and the compact Attention pill.
func (d *desktop) setupByPage() map[string]int {
	out := map[string]int{}
	if d.bindStep().pending() {
		out[pageProjects]++
	}
	if d.deliveryStep().pending() {
		out[pageDevice]++
	}
	return out
}

func (d *desktop) setupCard(c *ui.Context) {
	steps := []setupStep{d.bindStep(), d.deliveryStep()}
	open := 0
	for _, s := range steps {
		if s.state != stepDone {
			open++
		}
	}
	read := d.data.ReadAt.Local().Format("15:04:05")
	card(c).Padding(0).Gap(0).Label("Finish setting up this device").Children(func() {
		header := ui.Row(c.Key("setup-header")).Padding(sp4).Gap(sp3).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border)
		if d.overviewState.revealSetup {
			d.overviewState.revealSetup = false
			header.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		}
		header.Children(func() {
			ui.Box(c).Size(32, 32).Radius(radiusControl).Background(tk.AccentSoft).Center().Shrink(0).Children(func() { ico(c, icListChk, 17, tk.Accent) })
			h2(c, "Finish setting up this device").Grow(1).Shrink(1)
			subtle(c, strconv.Itoa(open)+" of 2 steps open · read "+read).Shrink(0)
		})
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			d.setupRow(c.Key("bind"), 1, "Bind a Project directory", steps[0], "Projects", func() {
				d.project.selectProject("")
				d.crossLink(desktopRoute{Page: pageProjects})
			}, func(c *ui.Context) {
				d.commandBlock(c, desktopCommand(d.core.DataDir, "project", "bind", "."), true)
			})
			d.setupRow(c.Key("delivery"), 2, "Deliver context to agents", steps[1], "Agent delivery", func() {
				d.crossLink(desktopRoute{Page: pageDevice, Section: deviceDelivery})
			}, d.setupDeliveryHandoff)
		})
		ui.Column(c).Padding(sp3, sp4).Gap(sp2).Background(tk.Sunken).Radius(0, 0, radiusCard-1, radiusCard-1).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).Children(func() {
			ui.Row(c).Gap(sp3).AlignItems(ui.Center).Wrap().Children(func() {
				muted(c, "Optional next steps")
				linkButton(c, "Shims", icArrowR).Label("Optional: This device · Shims").OnClick(func() {
					d.crossLink(desktopRoute{Page: pageDevice, Section: deviceShims})
				})
				linkButton(c, "Artifact store", icArrowR).Label("Optional: Artifacts · Store").OnClick(func() {
					d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsStore})
				})
				linkButton(c, "First publication", icArrowR).Label("Optional: Sync · Repository").OnClick(func() {
					d.syncState.tab = syncRepositoryTab
					d.crossLink(desktopRoute{Page: pageSync})
				})
			})
			muted(c, "Open a Project's Context tab to read the injection preview: the exact Markdown context inject prints here.")
		})
	})
}

// setupRow has the anatomy of an Attention item: state icon, title, one
// line of reason and a link to the step's target. An open step adds its
// handoff below the reason; done, reading and unreadable steps add none.
func (d *desktop) setupRow(c *ui.Context, n int, title string, s setupStep, target string, open func(), handoff func(*ui.Context)) {
	ui.Row(c).Padding(sp3, sp4).Gap(sp3).AlignItems(ui.Start).Children(func() {
		setupStateIcon(c, n, s.state)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				t := strong(c, title)
				if s.state == stepDone {
					t.TextColor(tk.Muted)
				}
				switch s.state {
				case stepDone:
					pill(c, toneOk, "done")
				case stepReading:
					pill(c, toneNeutral, "reading…")
				case stepUnreadable:
					pill(c, toneUnknown, "unreadable")
				}
			})
			if s.state == stepUnreadable {
				// One line here; the full message is in the tooltip and on
				// the step's target.
				text := workErrorText(s.err) + ". Refresh to retry."
				if s.path != "" {
					text = homePath(s.path) + " could not be read · " + app.Classify(s.err).Code + ". Fix the file, then Refresh."
				}
				muted(c, text).Tooltip(workErrorText(s.err))
				return
			}
			reason := muted(c, s.reason)
			if s.full != "" {
				reason.Tooltip(s.full)
			}
			if s.state == stepOpen && !s.noHandoff {
				ui.Column(c).Padding(sp2, 0, 0, 0).Gap(sp2).Children(func() { handoff(c) })
			}
		})
		linkButton(c, target, icArrowR).Shrink(0).Label(target + " · " + title).Tooltip(title).OnClick(open)
	})
}

func setupStateIcon(c *ui.Context, n int, state setupStepState) {
	var (
		t    tone
		icon *ui.SVG
	)
	switch state {
	case stepDone:
		t, icon = toneOk, icCheck
	case stepReading:
		t, icon = toneNeutral, icClock
	case stepUnreadable:
		t, icon = toneUnknown, icDashed
	default:
		strongC, soft := toneAttention.colors()
		ui.Box(c).Size(28, 28).Shrink(0).Radius(radiusControl).Background(soft).Center().Children(func() {
			ui.Text(c, string(rune('0'+n))).FontSize(fsMeta).FontWeight(650).TextColor(strongC)
		})
		return
	}
	strongC, soft := t.colors()
	ui.Box(c).Size(28, 28).Shrink(0).Radius(radiusControl).Background(soft).Center().Children(func() { ico(c, icon, 15, strongC) })
}

// setupDeliveryHandoff is the step's terminal handoff, folded by default so
// the card stays short: This device · Agent delivery holds the same plan.
func (d *desktop) setupDeliveryHandoff(c *ui.Context) {
	e := &d.evidence
	if !d.overviewState.setupCommands {
		quietButton(c, icTerminal, "Show commands").AlignSelf(ui.Start).OnClick(func() { d.overviewState.setupCommands = true })
		return
	}
	add, _ := deliveryPlan(deliveryMode(e.delivery), e.delivery.Hook.State == "present", skillCondition(e.delivery))
	commands, steps := d.deliveryCommands(add)
	muted(c, "Choose one delivery; run its preview first. Nothing is installed silently.")
	d.handoffBody(c, handoff2{commands: commands, steps: steps, after: "Then Refresh."})
	quietButton(c, icChevD, "Hide commands").AlignSelf(ui.Start).OnClick(func() {
		// The card shrinks; bring its header back rather than leave the
		// view scrolled past it.
		d.overviewState.setupCommands, d.overviewState.revealSetup = false, true
	})
}

// homePath shortens a path under the home directory to ~/…, for one-line
// reasons; the full path stays in the tooltip.
func homePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rel, err := filepath.Rel(home, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Join("~", rel)
	}
	return path
}

// Skill conditions deliveryPlan plans for.
const (
	skillReady   = ""        // installed in every slot
	skillInstall = "install" // missing or stale: a plain install restores it
	skillForeign = "foreign" // a ctxferry Skill CtxFerry did not install
)

// skillCondition is what the Skill slots need. A foreign Skill wins:
// bootstrap refuses every install and uninstall while one is in a slot,
// unless --force replaces it.
func skillCondition(del app.AgentDelivery) string {
	if foreignSkill(del) != "" {
		return skillForeign
	}
	for _, s := range del.Skill {
		if s.State == "missing" || s.State == "stale" {
			return skillInstall
		}
	}
	return skillReady
}

// foreignSkill is the path of a Skill slot CtxFerry did not install, or "".
func foreignSkill(del app.AgentDelivery) string {
	for _, s := range del.Skill {
		if s.State == "foreign" {
			return s.Path
		}
	}
	return ""
}

func (d *desktop) openSetupSteps() int {
	n := 0
	for _, count := range d.setupByPage() {
		n += count
	}
	return n
}
