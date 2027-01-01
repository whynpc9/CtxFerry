package main

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func init() { desktopPages[pagePlugins] = (*desktop).pluginsPage }

// outsideProjects is the route filter of Plugins seen from outside any
// Project, so that it differs from a route that leaves the choice open.
const outsideProjects = "outside"

// What the right column of Plugins shows instead of the selected plugin.
const (
	pluginDetail = ""
	pluginSource = "source" // the add form, or an update's new tag
	pluginPlan   = "plan"   // the preview of an add or update
	pluginShare  = "share"
	pluginRemove = "remove"
)

type pluginsState struct {
	// project is where the plugins are seen from; outside means no Project.
	project         string
	outside         bool
	data            app.DesktopPlugins
	loading, loaded bool
	readID          uint64
	err             error

	name string // the selected plugin
	mode string
	// busy names the write or source read that runs; jobID drops the result
	// of one the user has left.
	busy    string
	writing bool
	jobID   uint64
	// actionErr is why the last write or source read failed.
	actionErr error
	// at is the card the last change belongs to. Its outcome shows there,
	// below the controls, so that no switch moves as it is used.
	at       string
	done     string // what the last write did
	doneNote string // what follows from it
	doneSync bool   // the change waits for a sync

	// The add form. updating is the plugin an update is for, or "".
	source, subdir, ref string
	updating            string
	plan                app.PluginPlan
	share               app.PluginShare
	ack                 bool
	scopeChoice         string
	values              map[string]*string
	opened              map[string]bool
}

func (p *pluginsState) selected() *app.DesktopPlugin {
	for i := range p.data.Plugins {
		if p.data.Plugins[i].Name == p.name {
			return &p.data.Plugins[i]
		}
	}
	return nil
}

// place names where the plugins are seen from.
func (p *pluginsState) place() string {
	if p.data.Project != nil {
		return p.data.Project.Slug
	}
	return outsideLabel
}

const outsideLabel = "Outside any Project"

// inPlace is place inside a sentence.
func (p *pluginsState) inPlace() string {
	if p.data.Project != nil {
		return "in " + p.data.Project.Slug
	}
	return "outside any Project"
}

func (d *desktop) enterPlugins(refresh bool) {
	p := &d.plugins
	r := d.route
	project, outside := r.ProjectID, r.Filter == outsideProjects
	if project == "" && !outside {
		// The first visit looks from a Project checked out here.
		project, outside = p.project, p.outside
		if project == "" && !outside {
			if len(d.data.Bindings) > 0 {
				project = d.data.Bindings[0].ProjectID
			} else {
				outside = true
			}
		}
		d.route.ProjectID = project
		if outside {
			d.route.Filter = outsideProjects
		}
	}
	if r.RecordID != "" && r.RecordID != p.name {
		p.choose(r.RecordID)
	}
	if moved := project != p.project || outside != p.outside; moved || refresh || !p.loaded && !p.loading {
		p.project, p.outside = project, outside
		if moved {
			p.done = ""
		}
		d.loadPlugins()
	}
}

// choose selects a plugin and leaves whatever was under review.
func (p *pluginsState) choose(name string) {
	p.name = name
	p.leave()
	p.done, p.values, p.scopeChoice, p.opened = "", nil, "", nil
}

// leave returns to the selected plugin and drops the work in flight, unless
// it writes.
func (p *pluginsState) leave() {
	p.mode, p.at, p.actionErr, p.updating, p.ack = pluginDetail, atPlugin, nil, "", false
	p.source, p.subdir, p.ref = "", "", ""
	p.plan, p.share = app.PluginPlan{}, app.PluginShare{}
	p.jobID++
	p.busy, p.writing = "", false
}

func (d *desktop) loadPlugins() {
	p := &d.plugins
	p.readID++
	readID := p.readID
	p.loading = true
	project := p.project
	desktopJob(d, func(ctx context.Context) (app.DesktopPlugins, error) {
		return d.core.ReadDesktopPlugins(ctx, project)
	}, func(data app.DesktopPlugins, err error) {
		if p.readID != readID {
			return
		}
		p.loading, p.loaded, p.err = false, true, err
		if err != nil {
			return
		}
		if v := p.selected(); v != nil && !p.edited(v) {
			p.values = nil // Show what is stored now.
		}
		p.data = data
		if p.selected() == nil {
			name := ""
			if len(data.Plugins) > 0 {
				name = data.Plugins[0].Name
			}
			if p.mode == pluginDetail || p.mode == pluginShare || p.mode == pluginRemove {
				done, note, sync := p.done, p.doneNote, p.doneSync
				p.choose(name)
				p.done, p.doneNote, p.doneSync = done, note, sync
			} else {
				p.name = name
			}
		}
		if d.route.Page == pagePlugins {
			d.route.RecordID = p.name
		}
	})
}

// pluginWork runs one write or source read. Navigation stays possible; a
// result the user left is dropped, and a write is read back either way.
func pluginWork[T any](d *desktop, label string, writes bool, run func(context.Context) (T, error), apply func(T)) {
	p := &d.plugins
	if p.busy != "" || d.err != nil {
		return
	}
	p.jobID++
	job := p.jobID
	p.busy, p.writing, p.actionErr, p.done = label, writes, nil, ""
	desktopJob(d, run, func(out T, err error) {
		if p.jobID == job {
			p.busy, p.writing, p.actionErr = "", false, err
			if err == nil {
				apply(out)
			}
		}
		if writes {
			d.refreshPlugins()
		}
	})
}

// refreshPlugins rereads what a plugin write can change: the page, Home's
// left-out item and the sync queue.
func (d *desktop) refreshPlugins() {
	d.loadPlugins()
	d.refresh()
}

// ---------- Page ----------

func (d *desktop) pluginsPage() {
	p := &d.plugins
	pageHeader("Plugins", "Third-party instructions for your agents. Each one is text you can turn on, off or remove.", func() {
		if p.mode == pluginDetail {
			b := iconButton(icPlus, "Add plugin…", true)
			legiblePrimary(b, d.pluginsLocked()).OnClick(act(func() {
				p.leave()
				p.done = ""
				p.mode = pluginSource
			}))
		}
	})
	switch {
	case !p.loaded:
		muted("Reading plugins…")
		return
	case p.err != nil:
		workMessage("Plugins could not be read", p.err)
		d.seenFrom()
		return
	}
	if len(p.data.Plugins) == 0 && p.mode == pluginDetail {
		d.noPlugins()
		return
	}
	if len(p.data.Plugins) == 0 { // adding the first one
		d.pluginWorkView()
		return
	}
	left, right := float32(0.62), float32(1)
	if d.compact {
		left = 0.66
	}
	split(left, right, func() {
		list := stack(sp3, d.pluginList)
		if len(p.data.Plugins) <= mostHeld { // A longer list scrolls with the page.
			list.Style(style.Position(style.Sticky), style.Top(sp4))
		}
		stack(sp3, d.pluginWorkView)
	})
}

// mostHeld is how many plugins fit beside the page as it scrolls, in the
// smallest window.
const mostHeld = 6

// pluginWorkView is the selected plugin, or the form or review in its place.
func (d *desktop) pluginWorkView() {
	p := &d.plugins
	switch p.mode {
	case pluginSource:
		d.pluginSourceForm()
	case pluginPlan:
		d.pluginPlanView()
	case pluginShare:
		d.pluginShareView()
	case pluginRemove:
		d.pluginRemoveView()
	default:
		if v := p.selected(); v != nil {
			d.pluginView(v)
		}
	}
}

func (d *desktop) pluginsLocked() bool { return d.plugins.busy != "" || d.err != nil }

func (d *desktop) noPlugins() {
	p := &d.plugins
	if p.done != "" {
		p.doneView(d)
	}
	card().Style(style.Padding(sp6)).Children(func() {
		cardHeader(icPuzzle, "No plugins yet", "A plugin tells your agents how to use one outside tool or machine.", nil)
		facts(func() {
			for _, row := range [][2]string{
				{"Text only", "A few lines at session start, and guides agents read when they need them. No scripts, hooks or credentials."},
				{"You choose where", "Everywhere, for a tag, or for one Project. Off means agents see nothing of it."},
				{"Leaves nothing behind", "CtxFerry keeps the text in its own catalog and never writes it into an agent's files."},
			} {
				ui.Row().Style(style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Start)).Children(func() {
					strong(row[0]).Style(style.Width(168), style.NoShrink(true))
					body(row[1]).Style(style.Grow(1), style.Shrink(1), style.TextColor(tk.Muted))
				})
			}
		})
	})
}

// ---------- List ----------

func (d *desktop) seenFrom() {
	p := &d.plugins
	options := []string{}
	label := outsideLabel
	for _, project := range p.data.Projects {
		options = append(options, project.Slug)
		if project.ID == p.project {
			label = project.Slug
		}
	}
	options = append(options, outsideLabel)
	if p.project != "" && label == outsideLabel {
		label = "Project unavailable"
	}
	workPicker("Seen from", &label, options, p.writing, func() {
		route := desktopRoute{Page: pagePlugins, RecordID: p.name, Filter: outsideProjects}
		for _, project := range p.data.Projects {
			if project.Slug == label {
				route.ProjectID, route.Filter = project.ID, ""
			}
		}
		d.navigate(route)
	})
}

func pluginStateChip(reason string) ui.Element {
	switch reason {
	case app.PluginActive:
		return chip(toneOk, icCheckCircle, "Active here")
	case app.PluginMuted:
		return chip(toneNeutral, icBan, "Muted on this device")
	case app.PluginElsewhere:
		return chip(toneNeutral, icRoute, "On elsewhere")
	case app.PluginLeftOut:
		return chip(toneAttention, icAlert, "Left out")
	case app.PluginNothingApplies:
		return chip(toneAttention, icDashed, "Nothing applies")
	}
	return chip(toneNeutral, icDashed, "Off")
}

// needs names one missing setting, or counts several.
func needs(unset []string) string {
	if len(unset) == 1 {
		return unset[0]
	}
	return fmt.Sprintf("%d settings", len(unset))
}

func characterCount(n int) string {
	if n == 1 {
		return "1 character"
	}
	return groupedDigits(n) + " characters"
}

// groupedDigits writes 4096 as 4,096.
func groupedDigits(n int) string {
	text := fmt.Sprint(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

func (d *desktop) pluginList() {
	p := &d.plugins
	card().Style(style.Padding(0), style.Gap(0)).Children(func() {
		ui.Column().Style(style.Padding(sp4), style.Gap(sp3), style.BorderColor(tk.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			d.seenFrom()
			d.pluginBudget()
		})
		ui.Column().Style(style.Padding(sp1), style.Gap(1)).Children(func() {
			for i := range p.data.Plugins {
				v := &p.data.Plugins[i]
				name := v.Name
				on := name == p.name && p.mode != pluginSource && !(p.mode == pluginPlan && p.updating == "")
				listRow(on, func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(sp1)).Children(func() {
						ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							cut(strong(name)).Style(style.MinWidth(0))
							cut(muted(v.Version)).Style(style.NoShrink(true))
							ui.Spacer()
							if v.Reason == app.PluginLeftOut {
								muted("needs " + characterCount(v.Characters)).Style(style.NoShrink(true))
							}
							if v.Active {
								muted(characterCount(v.Characters)).Style(style.NoShrink(true))
							}
						})
						ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
							pluginStateChip(v.Reason)
							if v.Reason != app.PluginMuted && len(v.Unset) > 0 {
								chip(toneAttention, icSliders, "Needs "+needs(v.Unset))
							}
							if v.Shared {
								chipShared()
							}
						})
					})
				}).Key(name).Label(name + ", " + v.State).Style(style.Cursor(style.CursorPointer)).OnClick(act(func() {
					if p.writing {
						return
					}
					p.choose(name)
					d.route.RecordID = name
				}))
			}
		})
	})
}

// pluginBudget shows how much of the shared limit the active plugins use.
func (d *desktop) pluginBudget() {
	p := &d.plugins
	active := 0
	for _, v := range p.data.Plugins {
		if v.Active {
			active++
		}
	}
	ui.Column().Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(sp2), style.Align(style.Baseline)).Children(func() {
			strong(plural(active, "plugin active", "plugins active")).Style(style.Grow(1))
			muted(groupedDigits(p.data.Characters) + " of " + groupedDigits(app.PluginBudget) + " characters")
		})
		used := float32(p.data.Characters) / float32(app.PluginBudget)
		ui.Row().Style(style.Width(style.Fill), style.Height(6), style.Radius(3), style.Background(tk.UnknownSoft), style.Overflow(style.Clip)).
			Label(fmt.Sprintf("Plugin text: %d of %d characters", p.data.Characters, app.PluginBudget)).Children(func() {
			if used > 0 {
				ui.Box().Style(style.Width(style.Percent(max(used*100, 1))), style.Height(6), style.Radius(3), style.Background(tk.Accent))
			}
		})
		total := "Whole context here: " + groupedDigits(p.data.Context)
		if p.data.Characters > 0 {
			total = "Includes a heading · whole context here: " + groupedDigits(p.data.Context)
		}
		if p.data.Context > app.PluginContextLimit {
			toneNote(toneAttention, "", fmt.Sprintf("All of the context here has %s characters. Some agents show only part of anything over %s.", groupedDigits(p.data.Context), groupedDigits(app.PluginContextLimit)))
			return
		}
		muted(total)
	})
}

// ---------- One plugin ----------

func (d *desktop) pluginView(v *app.DesktopPlugin) {
	p := &d.plugins
	d.pluginHeader(v)
	p.outcome(d)
	if n := d.pluginConflict(v.Name); n {
		banner(toneConflict, "This plugin is in conflict", "Another device changed it too. Changes for every device wait until you resolve it. Mute and settings still work.", func() {
			linkButton("Open the conflict", icArrowR).OnClick(act(func() {
				d.syncState.tab = syncQueueTab
				d.syncState.setFilter(queueConflicts)
				d.crossLink(desktopRoute{Page: pageSync})
			}))
		})
	}
	if len(v.Settings) > 0 {
		d.pluginSettings(v)
	}
	d.pluginScopes(v)
	d.pluginText(v)
	d.pluginFacts(v)
}

// pluginConflict reports an unresolved conflict in the plugin or where it is
// on.
func (d *desktop) pluginConflict(name string) bool {
	return slices.ContainsFunc(d.data.Queue, func(r app.DesktopQueueRecord) bool {
		return r.Conflict && (r.Kind == "plugin" || r.Kind == "plugin-scope") && r.Title == name
	})
}

func pluginTitle(name, version string) string { return strings.TrimSpace(name + " " + version) }

func (d *desktop) pluginHeader(v *app.DesktopPlugin) {
	p := &d.plugins
	locked := d.pluginsLocked()
	card().Children(func() {
		cardHeader(icPuzzle, pluginTitle(v.Name, v.Version), v.Description, func() { pluginStateChip(v.Reason) })
		if v.Reason == app.PluginLeftOut {
			d.noRoomNote(v)
		} else {
			body(d.pluginReason(v))
		}
		ui.Row().Style(style.Gap(sp2), style.Wrap(true), style.Align(style.Center)).Children(func() {
			if v.Source != "" {
				label := "Check for an update"
				if p.busy == "update" {
					label = "Reading the source…"
				}
				legibleDisabled(ui.Button(label), locked).OnClick(act(func() {
					if v.Ref != "" {
						p.leave()
						p.updating, p.mode = v.Name, pluginSource
						return
					}
					d.previewPluginUpdate(v.Name, "")
				}))
			}
			if !v.Shared {
				legibleDisabled(ui.Button("Share with your devices…"), locked).OnClick(act(func() { d.previewPluginShare(v.Name) }))
			}
			legibleDisabled(ui.Button("Remove…"), locked).OnClick(act(func() {
				p.leave()
				p.done, p.mode = "", pluginRemove
			}))
		})
	})
}

// pluginReason says in one sentence whether agents get the plugin, and why.
func (d *desktop) pluginReason(v *app.DesktopPlugin) string {
	p := &d.plugins
	here := p.inPlace()
	switch v.Reason {
	case app.PluginActive:
		return "Agents " + here + " get " + characterCount(v.Characters) + " of it at session start."
	case app.PluginMuted:
		return "It is muted, so agents on this device do not get it anywhere."
	case app.PluginElsewhere:
		return "It is on, but not " + here + "."
	case app.PluginNothingApplies:
		return "It is on, but none of its text fits this device's tags and settings."
	}
	return "It is off. Agents do not see anything of it."
}

// noRoomNote says what a plugin that is left out needs, and leads to the
// plugins that would make room for it.
func (d *desktop) noRoomNote(v *app.DesktopPlugin) {
	p := &d.plugins
	strongC, soft := toneAttention.colors()
	ui.Row().Style(style.Gap(sp2+2), style.Padding(sp2+2, sp3), style.Radius(radiusControl), style.Background(soft), style.Align(style.Start)).Children(func() {
		ico(toneAttention.icon(), 15, strongC).Style(style.Margin(1, 0, 0, 0))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(sp1)).Children(func() {
			strong("No room " + p.inPlace()).Style(style.TextColor(strongC))
			body("It is on, but it needs " + characterCount(v.Characters) + " and " + groupedDigits(max(app.PluginBudget-p.data.Characters, 0)) + " are left. Plugins go in by name.")
			if len(v.MakeRoom) == 0 {
				body("Turning off one of the active plugins is not enough to make room for it.")
				return
			}
			body("Turn off one of these to make room:")
			ui.Row().Style(style.GapX(sp4), style.GapY(sp1), style.Wrap(true)).Children(func() {
				for _, other := range p.data.Plugins {
					if name := other.Name; slices.Contains(v.MakeRoom, name) {
						linkButton(name+" · frees "+groupedDigits(other.Characters), icArrowR).Key(name).OnClick(act(func() {
							route := d.route
							route.RecordID = name
							d.crossLink(route)
						}))
					}
				}
			})
		})
	})
}

// waitingText names the text that agents miss while settings have no value.
func waitingText(unset []string, fragments []app.PluginFragment) string {
	var waiting []string
	for _, f := range fragments {
		if slices.ContainsFunc(f.When.Settings, func(key string) bool { return slices.Contains(unset, key) }) {
			waiting = append(waiting, path.Base(f.File))
		}
	}
	if len(waiting) == 0 {
		return ""
	}
	return "Agents do not get " + strings.Join(waiting, " and ") + " until you set " + strings.Join(unset, " and ") + "."
}

// switchRow is a switch with what it covers. change gets the new state.
// through names what turns the same thing on without this switch; reach says
// whether agents get it from there.
func switchRow(label, through string, reach tone, detail string, on, disabled bool, accessible string, change func(bool)) {
	value := on
	ui.Row().Key(label).Style(style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
				strong(label)
				if through != "" {
					chip(reach, icCheckCircle, "On through "+through)
				}
			})
			muted(detail)
		})
		ui.Switch(bindChoice(&value, func() { change(value) }), "").Label(accessible).Disabled(disabled)
	})
}

type pluginScopeChoice struct {
	label string
	scope app.Scope
}

func (d *desktop) pluginScopes(v *app.DesktopPlugin) {
	p := &d.plugins
	locked := d.pluginsLocked() || v.Shared && d.pluginConflict(v.Name)
	reach := "Applies to this device only, until you share the plugin."
	if v.Shared {
		reach = "Other devices get a change at their next sync, except Mute."
	}
	card().Children(func() {
		cardHeaderWith(icRoute, "Where it is on", func() {
			if !p.receipt(d, atScopes) {
				muted(reach)
			}
		}, func() {
			// The receipt takes the place of reach, so what a switch covers is
			// also said where it always stays.
			if v.Shared {
				chip(toneNeutral, icSync, "All devices")
			} else {
				chipLocal()
			}
		})
		if p.at == atScopes && p.actionErr != nil {
			pluginFailure("The plugin was not changed", p.actionErr)
		}
		on := func(kind, id string) bool {
			return slices.ContainsFunc(v.Scopes, func(s app.PluginScopeView) bool { return s.Kind == kind && (id == "" || s.ID == id) })
		}
		set := func(scope app.Scope, label string) func(bool) {
			return func(on bool) { d.setPluginScope(v, scope, label, on) }
		}
		// A wider place is good news only where agents get the plugin from it.
		covered := toneNeutral
		if v.Reason == app.PluginActive || v.Reason == app.PluginElsewhere {
			covered = toneOk
		}
		facts(func() {
			switchRow("Everywhere", "", covered, "Every Project, and directories outside one", on("workspace", ""), locked, v.Name+" everywhere", set(app.Scope{Kind: "workspace"}, "everywhere"))
			if project := p.data.Project; project != nil {
				through, own := p.through(v, "project", project.ID), on("project", project.ID)
				switchRow(project.Slug, through, covered, "This Project"+without(through, own), own, locked, v.Name+" in "+project.Slug, set(app.Scope{Kind: "project", ID: project.ID}, "in "+project.Slug))
			}
			for _, s := range v.Scopes {
				if s.Kind == "workspace" || s.Kind == "project" && p.data.Project != nil && s.ID == p.data.Project.ID {
					continue
				}
				name := strings.TrimPrefix(strings.TrimPrefix(s.Name, "project:"), "tag:")
				detail, where := "Project", "in "+name
				if s.Kind == "tag" {
					detail, where = "Projects tagged "+name, "for tag "+name
					if s.Here {
						detail += ", including " + p.place()
					}
				}
				through := p.through(v, s.Kind, s.ID)
				switchRow(name, through, covered, detail+without(through, true), true, locked, v.Name+" "+where, set(s.Scope, where))
			}
		})
		if choices := d.pluginScopeChoices(v); len(choices) > 0 {
			labels := []string{pickScope}
			for _, c := range choices {
				labels = append(labels, c.label)
			}
			if p.scopeChoice == "" {
				p.scopeChoice = pickScope
			}
			ui.Select(bindChoice(&p.scopeChoice, func() {
				chosen := p.scopeChoice
				p.scopeChoice = pickScope
				for _, c := range choices {
					if c.label == chosen {
						where := "in " + c.label
						if c.scope.Kind == "tag" {
							where = "for tag " + c.scope.ID
						}
						d.setPluginScope(v, c.scope, where, true)
					}
				}
			}), labels).Style(style.Width(style.Fill)).Label("Turn on for another Project or tag").Disabled(locked)
		}
		ui.Divider()
		d.muteRow(v)
	})
}

// through names the wider place that a Project or tag gets the plugin from,
// whatever its own switch says.
func (p *pluginsState) through(v *app.DesktopPlugin, kind, id string) string {
	var tags []string
	if kind == "project" {
		if i := slices.IndexFunc(p.data.Projects, func(project app.Project) bool { return project.ID == id }); i >= 0 {
			tags = p.data.Projects[i].Tags
		}
	}
	tag := ""
	for _, s := range v.Scopes {
		switch {
		case s.Kind == "workspace":
			return "Everywhere"
		case s.Kind == "tag" && slices.Contains(tags, s.ID):
			tag = "tag " + s.ID
		}
	}
	return tag
}

// without says what the own switch of a covered place still decides.
func without(through string, own bool) string {
	switch {
	case through == "":
		return ""
	case own:
		return ". Stays on without " + through
	}
	return ". Goes off together with " + through
}

const pickScope = "Turn on for another Project or tag…"

// pluginScopeChoices are the Projects and tags the plugin is not on for and
// has no row of its own.
func (d *desktop) pluginScopeChoices(v *app.DesktopPlugin) []pluginScopeChoice {
	p := &d.plugins
	on := func(kind, id string) bool {
		return slices.ContainsFunc(v.Scopes, func(s app.PluginScopeView) bool { return s.Kind == kind && s.ID == id })
	}
	var out []pluginScopeChoice
	tags := map[string]bool{}
	for _, project := range p.data.Projects {
		for _, t := range project.Tags {
			tags[t] = true
		}
		if (p.data.Project == nil || p.data.Project.ID != project.ID) && !on("project", project.ID) {
			out = append(out, pluginScopeChoice{project.Slug, app.Scope{Kind: "project", ID: project.ID}})
		}
	}
	for _, t := range slices.Sorted(maps.Keys(tags)) {
		if !on("tag", t) {
			out = append(out, pluginScopeChoice{"Projects tagged " + t, app.Scope{Kind: "tag", ID: t}})
		}
	}
	return out
}

func (d *desktop) setPluginScope(v *app.DesktopPlugin, scope app.Scope, where string, on bool) {
	p := &d.plugins
	name, shared := v.Name, v.Shared
	if scope.Kind == "workspace" {
		scope.ID = d.data.Workspace.ID
	}
	others := len(v.Scopes) > 1
	p.at = atScopes
	pluginWork(d, "scope", true, func(ctx context.Context) (bool, error) {
		return d.core.SetPluginScope(ctx, name, scope, on, shared)
	}, func(bool) {
		word := "On "
		p.doneNote = ""
		if !on {
			word = "Off "
			if others {
				p.doneNote = "still on in the places below"
			}
		}
		p.done, p.doneSync = word+where, shared
	})
}

const nextSession = "Agents see the change when a new session starts."

// The cards a change can belong to.
const (
	atPlugin   = ""
	atScopes   = "scopes"
	atSettings = "settings"
)

// outcome shows how the last change of the plugin itself went.
func (p *pluginsState) outcome(d *desktop) {
	switch {
	case p.at != atPlugin:
	case p.actionErr != nil:
		pluginFailure("The plugin was not changed", p.actionErr)
	case p.done != "":
		p.doneView(d)
	}
}

// receipt says in one line what the last change in a card did. It takes the
// place of a line that is there anyway, so that no control moves.
func (p *pluginsState) receipt(d *desktop, at string) bool {
	if p.at != at || p.done == "" {
		return false
	}
	parts := []string{"new sessions see it"}
	if p.doneNote != "" {
		parts = []string{p.doneNote, parts[0]}
	}
	if p.doneSync {
		if d.data.Sync.Config == nil {
			parts = append(parts, "no sync repository yet")
		} else {
			parts = append(parts, "other devices after a sync")
		}
	}
	ui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		ico(icCheckCircle, 12, tk.Ok)
		ui.Text(p.done).Style(style.FontSize(fsMeta), style.FontWeight(620), style.TextColor(tk.Ok), style.NoShrink(true))
		cut(muted("· " + strings.Join(parts, " · "))).Style(style.MinWidth(0))
	})
	return true
}

// pluginFailure is a failed read or write: the reason as a sentence, then the
// code to look it up by.
func pluginFailure(heading string, err error) {
	strongC, soft := toneAttention.colors()
	code := app.Classify(err).Code
	text := strings.TrimSuffix(workErrorText(err), " · "+code)
	ui.Row().Style(style.Gap(sp2+2), style.Padding(sp2+2, sp3), style.Radius(radiusControl), style.Background(soft), style.Align(style.Start)).Children(func() {
		ico(toneAttention.icon(), 15, strongC).Style(style.Margin(1, 0, 0, 0))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			strong(heading).Style(style.TextColor(strongC))
			body(sentence(text)).Selectable()
			if code != "" {
				monoMuted(code)
			}
		})
	})
}

// sentence writes a message of the core, which starts in lower case and has
// no full stop, as a sentence.
func sentence(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(first)) + strings.TrimSuffix(text[size:], ".") + "."
}

// doneView is the receipt of the last change.
func (p *pluginsState) doneView(d *desktop) {
	text := p.doneNote
	if p.doneSync {
		if d.data.Sync.Config == nil {
			text += " This Workspace has no sync repository yet, so nothing leaves this device."
		} else {
			text += " Your other devices get it after the next sync."
		}
	}
	toneNote(toneOk, p.done, strings.TrimSpace(text))
}

// ---------- This device ----------

// muteRow is the one switch among the scopes that is only for this device.
func (d *desktop) muteRow(v *app.DesktopPlugin) {
	p := &d.plugins
	name := v.Name
	switchRow("Mute on this device", "", toneNeutral, "Keeps it from every agent on "+valueOr(d.data.Device.Name, "this device")+", wherever it is on. Never synced", v.Muted, d.pluginsLocked(), "Mute "+name+" on this device", func(mute bool) {
		p.at = atScopes
		pluginWork(d, "mute", true, func(ctx context.Context) (app.PluginReceipt, error) {
			return d.core.MutePlugin(ctx, name, mute, d.core.DataDir)
		}, func(app.PluginReceipt) {
			p.done, p.doneNote, p.doneSync = "Muted on this device", "", false
			if !mute {
				p.done = "No longer muted on this device"
			}
		})
	})
}

// pluginSettings comes before the switches, because text that needs a
// setting waits for its value.
func (d *desktop) pluginSettings(v *app.DesktopPlugin) {
	p := &d.plugins
	locked := d.pluginsLocked()
	panel(icSliders, "Settings", "They stay on "+valueOr(d.data.Device.Name, "this device")+" and never sync. Agents read them, so enter no password or key.", nil, func() {
		if p.values == nil {
			p.values = map[string]*string{}
		}
		names := slices.Sorted(maps.Keys(v.Settings))
		for _, key := range names {
			if p.values[key] == nil {
				value := v.Values[key]
				p.values[key] = &value
			}
			ui.Column().Key("setting " + key).Style(style.Gap(sp1)).Children(func() {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					strong(key)
					if v.Values[key] == "" {
						chip(toneAttention, icSliders, "No value")
					}
				})
				muted(v.Settings[key].Description)
				textInput(p.values[key], "plugin."+v.Name+"."+key).Label(key).Style(style.Width(style.Fill)).Disabled(locked)
			})
		}
		ui.Row().Style(style.Gap(sp3), style.Align(style.Center)).Children(func() {
			strongC, _ := toneAttention.colors()
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				if text := waitingText(v.Unset, v.Context); !p.receipt(d, atSettings) && text != "" {
					body(text).Style(style.TextColor(strongC))
				}
			})
			legibleDisabled(ui.Button("Save settings"), typed(func() bool { return locked || !p.edited(v) })).OnClick(act(func() { d.savePluginSettings(v, names) }))
		})
		if p.at == atSettings && p.actionErr != nil {
			pluginFailure("The settings were not saved", p.actionErr)
		}
	})
}

// edited reports that a setting's field differs from its stored value.
func (p *pluginsState) edited(v *app.DesktopPlugin) bool {
	for key, value := range p.values {
		if strings.TrimSpace(*value) != v.Values[key] {
			return true
		}
	}
	return false
}

func (d *desktop) savePluginSettings(v *app.DesktopPlugin, names []string) {
	p := &d.plugins
	name := v.Name
	var pairs []string
	for _, key := range names {
		pairs = append(pairs, key+"="+*p.values[key])
	}
	p.at = atSettings
	pluginWork(d, "settings", true, func(ctx context.Context) (app.PluginReceipt, error) {
		return d.core.SetPlugin(ctx, name, pairs, d.core.DataDir)
	}, func(app.PluginReceipt) {
		p.done, p.doneNote, p.doneSync = "Settings saved", "", false
	})
}

// ---------- Text and source ----------

// readingWidth keeps a line of monospaced text near 95 characters.
const readingWidth = 720

// textWell holds text in full, so that reviewing it needs no second scroll
// bar. Only a guide can be so long that it gets one.
func textWell(label, text string) ui.Element {
	if len(text) > 20_000 {
		return ui.ScrollView().Style(style.Width(style.Fill), style.Background(tk.Sunken), style.Radius(radiusControl), style.MaxHeight(480)).Label(label)
	}
	return ui.Column().Style(style.Width(style.Fill), style.Background(tk.Sunken), style.Radius(radiusControl)).Role(ui.RoleGroup).Label(label)
}

func markdownWell(label, text string) {
	textWell(label, text).Children(func() {
		mono(strings.TrimRight(text, "\n")).Multiline(true).Selectable().Style(style.Padding(sp3), style.LineHeight(1.5), style.MaxWidth(readingWidth))
	})
}

// diffWell shows a line diff of the core, whose lines start with "- ", "+ "
// or two spaces.
func diffWell(label, diff string) {
	textWell(label, diff).Children(func() {
		ui.Column().Style(style.Padding(sp2, 0)).Children(func() {
			for i, line := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
				mark, text := "", line
				if len(line) >= 2 && line[1] == ' ' {
					mark, text = line[:1], line[2:]
				}
				row := ui.Row().Key(i).Style(style.Gap(sp3), style.Padding(1, sp3), style.Align(style.Start))
				col := tk.Text
				switch mark {
				case "+":
					row.Style(style.Background(tk.OkSoft))
					col = tk.Ok
				case "-":
					row.Style(style.Background(tk.BlockedSoft))
					col = tk.Blocked
				}
				row.Children(func() {
					mono(mark).Style(style.Width(sp2), style.NoShrink(true), style.TextColor(col), style.LineHeight(1.5))
					mono(text).Multiline(true).Selectable().Style(style.Grow(1), style.Shrink(1), style.LineHeight(1.5), style.MaxWidth(readingWidth))
				})
			}
		})
	})
}

func (d *desktop) pluginText(v *app.DesktopPlugin) {
	p := &d.plugins
	heading, sub := "What agents get", "The exact text at session start "+p.inPlace()
	if !v.Active {
		heading, sub = "What agents would get", "The text at session start, if it were active "+p.inPlace()
	}
	panel(icFile, heading, sub, func() { tag(characterCount(v.Characters)) }, func() {
		if v.Text == "" {
			muted("Nothing: no text fits this device's tags and settings.")
		} else {
			markdownWell("Text of "+v.Name, v.Text)
		}
		for i, f := range v.Context {
			if i < len(v.Applies) && !v.Applies[i] {
				note("Left out on this device: " + path.Base(f.File) + ", sent " + pluginCondition(f.When) + ".")
			}
		}
		if len(v.Guides) == 0 {
			return
		}
		overline("GUIDES, READ ON DEMAND")
		facts(func() {
			for _, g := range v.Guides {
				d.pluginFileRow(g.Name, g.Description, v.Files[g.File], "", "")
			}
		})
	})
}

// pluginFileRow is a file that opens in place, as its diff if it has one.
func (d *desktop) pluginFileRow(name, detail, text, diff, badge string) {
	p := &d.plugins
	open := p.opened[name]
	ui.Column().Key("file "+name).Style(style.Gap(sp2), style.Padding(sp2, 0)).Children(func() {
		ui.Row().Style(style.Gap(sp3), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					strong(name)
					if badge != "" {
						tag(badge)
					}
				})
				if detail != "" {
					muted(detail)
				}
			})
			label := "Read"
			if open {
				label = "Close"
			}
			linkButton(label, nil).Label(label + " " + name).Style(style.NoShrink(true)).OnClick(act(func() {
				if p.opened == nil {
					p.opened = map[string]bool{}
				}
				p.opened[name] = !open
			}))
		})
		switch {
		case open && diff != "":
			diffWell("Changes to "+name, diff)
			d.fullText(name, text)
		case open:
			markdownWell("Text of "+name, text)
		}
	})
}

// fullText offers the whole new text below a diff, which skips what stays.
func (d *desktop) fullText(name, text string) {
	p := &d.plugins
	key := "full " + name
	open := p.opened[key]
	label := "Show all of the new text"
	if open {
		label = "Hide the full text"
	}
	linkButton(label, nil).Label(label + " of " + name).Style(style.AlignSelf(style.Start)).OnClick(act(func() {
		if p.opened == nil {
			p.opened = map[string]bool{}
		}
		p.opened[key] = !open
	}))
	if open {
		markdownWell("Text of "+name, text)
	}
}

// pluginCondition says when a fragment is sent.
func pluginCondition(w app.PluginWhen) string {
	var parts []string
	if len(w.DeviceTags) > 0 {
		parts = append(parts, "the device has the tag "+strings.Join(w.DeviceTags, " and "))
	}
	if len(w.Settings) > 0 {
		verb := " has a value"
		if len(w.Settings) > 1 {
			verb = " have values"
		}
		parts = append(parts, strings.Join(w.Settings, " and ")+verb)
	}
	if len(parts) == 0 {
		return "in every session"
	}
	return "only when " + strings.Join(parts, " and ")
}

func pluginSourceRows(pkg app.PluginPackage) []kvRow {
	source := pkg.Source
	if source == "" {
		source = "Not known on this device"
	}
	rows := []kvRow{{k: "Source", v: source, mono: pkg.Source != ""}}
	if pkg.Subdir != "" {
		rows = append(rows, kvRow{k: "Subdirectory", v: pkg.Subdir, mono: true})
	}
	if pkg.Ref != "" {
		rows = append(rows, kvRow{k: "Pinned to", v: pkg.Ref, mono: true})
	}
	switch {
	case pkg.Commit != "":
		rows = append(rows, kvRow{k: "Commit", v: pkg.Commit, mono: true})
	case pkg.Source != "":
		rows = append(rows, kvRow{k: "Commit", v: "None. A folder is read as it is now"})
	}
	return rows
}

func (d *desktop) pluginFacts(v *app.DesktopPlugin) {
	panel(icPackage, "Source", "", nil, func() {
		rows := pluginSourceRows(v.PluginPackage)
		kept := "This device only"
		if v.Shared {
			kept = "Shared with every device in the Workspace"
		}
		kvGrid(append(rows, kvRow{k: "Kept on", v: kept}))
		if v.Source == "" {
			note("It was shared from a folder or a private address. Update it on a device that knows the source; the new version syncs here.")
		}
	})
}

// ---------- Add and update ----------

func (d *desktop) pluginSourceForm() {
	p := &d.plugins
	reading := p.busy != ""
	card().Children(func() {
		if p.updating != "" {
			cardHeader(icPuzzle, "Update "+p.updating, "It is pinned, so name the tag or commit to move to.", nil)
		} else {
			cardHeader(icPuzzle, "Add a plugin", "CtxFerry reads the source and shows you all of its text. Nothing is stored before you confirm.", nil)
			ui.Column().Style(style.Gap(sp1)).Children(func() {
				strong("Git URL or folder")
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					textInput(&p.source, "plugins.source").Placeholder("https://github.com/owner/repository").Label("Git URL or folder").Style(style.Grow(1)).Disabled(reading)
					legibleDisabled(ui.Button("Choose folder…"), reading).OnClick(act(d.choosePluginFolder))
				})
			})
			ui.Column().Style(style.Gap(sp1)).Children(func() {
				strong("Folder inside the source")
				muted("Optional. Where plugin.json is, if not at the top.")
				textInput(&p.subdir, "plugins.subdir").Placeholder("e.g. plugins/example").Label("Folder inside the source").Style(style.Width(style.Fill)).Disabled(reading)
			})
		}
		ui.Column().Style(style.Gap(sp1)).Children(func() {
			strong("Tag or commit")
			if p.updating == "" {
				muted("Optional, for Git. Without one, the newest commit of the default branch is pinned. A plain folder is read as it is now.")
			}
			textInput(&p.ref, "plugins.ref").Placeholder("e.g. v1.2.0").Label("Tag or commit").Style(style.Width(style.Fill)).Disabled(reading)
		})
		if p.actionErr != nil {
			pluginFailure("The plugin could not be read", p.actionErr)
			if name, ok := strings.CutPrefix(app.Classify(p.actionErr).Message, "plugin "); ok && app.Classify(p.actionErr).Code == "plugin-exists" {
				name, _, _ = strings.Cut(name, " ")
				linkButton("Open "+name, icArrowR).Style(style.AlignSelf(style.Start)).OnClick(act(func() {
					p.choose(name)
					d.route.RecordID = name
				}))
			}
		}
		ready := func() bool {
			if p.updating != "" {
				return strings.TrimSpace(p.ref) != ""
			}
			return strings.TrimSpace(p.source) != ""
		}
		ui.Row().Style(style.Gap(sp2), style.Padding(sp3, 0, 0, 0), style.BorderColor(tk.Border), style.BorderWidth(1, 0, 0, 0), style.Align(style.Center)).Children(func() {
			ui.Spacer()
			ui.Button("Cancel").OnClick(act(p.leave))
			label := "Preview"
			if reading {
				label = "Reading the source…"
			}
			legiblePrimary(ui.PrimaryButton(label), typed(func() bool { return reading || !ready() })).OnClick(act(func() {
				if p.updating != "" {
					d.previewPluginUpdate(p.updating, strings.TrimSpace(p.ref))
				} else {
					d.previewPluginAdd()
				}
			}))
		})
	})
}

func (d *desktop) choosePluginFolder() {
	p := &d.plugins
	window := d.window
	pluginWork(d, "folder", false, func(context.Context) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: "Choose the plugin's folder", Directory: true})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}, func(chosen string) {
		if chosen != "" {
			p.source, p.subdir, p.ref = chosen, "", ""
		}
	})
}

func (p *pluginsState) addInput(confirm string) app.PluginAddInput {
	return app.PluginAddInput{Source: strings.TrimSpace(p.source), Subdir: strings.TrimSpace(p.subdir), Ref: strings.TrimSpace(p.ref), Confirm: confirm}
}

func (d *desktop) previewPluginAdd() {
	p := &d.plugins
	in := p.addInput("")
	pluginWork(d, "add", false, func(ctx context.Context) (app.PluginPlan, error) { return d.core.AddPlugin(ctx, in) }, func(plan app.PluginPlan) {
		p.plan, p.mode, p.opened = plan, pluginPlan, nil
	})
}

func (d *desktop) previewPluginUpdate(name, ref string) {
	p := &d.plugins
	p.updating, p.ref, p.at = name, ref, atPlugin
	pluginWork(d, "update", false, func(ctx context.Context) (app.PluginPlan, error) {
		return d.core.UpdatePlugin(ctx, name, ref, "")
	}, func(plan app.PluginPlan) {
		if plan.Status == "unchanged" {
			p.leave()
			p.done, p.doneNote, p.doneSync = "Up to date", "The source has nothing newer than what is stored.", false
			return
		}
		p.plan, p.mode, p.opened = plan, pluginPlan, nil
	})
}

func (d *desktop) confirmPluginPlan() {
	p := &d.plugins
	plan, name := p.plan, p.plan.Plugin.Name
	updating, ref, in := p.updating, strings.TrimSpace(p.ref), p.addInput(plan.Confirm)
	pluginWork(d, "store", true, func(ctx context.Context) (app.PluginPlan, error) {
		if updating != "" {
			return d.core.UpdatePlugin(ctx, updating, ref, plan.Confirm)
		}
		return d.core.AddPlugin(ctx, in)
	}, func(app.PluginPlan) {
		p.choose(name)
		if d.route.Page == pagePlugins { // The write goes on while the user looks elsewhere.
			d.route.RecordID = name
		}
		p.doneSync = plan.Shared
		if updating != "" {
			p.done, p.doneNote = "Updated to "+pluginTitle(name, plan.Plugin.Version), nextSession
		} else {
			p.done, p.doneNote = "Added "+name, "It is off. Turn it on where you want it."
		}
	})
}

func (d *desktop) pluginPlanView() {
	p := &d.plugins
	plan := p.plan
	updating := plan.Before != nil
	heading := "Add " + pluginTitle(plan.Plugin.Name, plan.Plugin.Version)
	confirm := "Add " + plan.Plugin.Name
	if updating {
		heading = "Update " + plan.Plugin.Name
		if plan.Before.Version != plan.Plugin.Version {
			heading += " from " + valueOr(plan.Before.Version, "no version") + " to " + valueOr(plan.Plugin.Version, "no version")
		}
		confirm = "Update " + plan.Plugin.Name
	}
	dashedCard(func() {
		previewBadge()
		h2(heading)
		if plan.Plugin.Description != "" {
			muted(plan.Plugin.Description)
		}
		effects := []effect{}
		if updating {
			reach := "This device only."
			if plan.Shared {
				reach = "Every device gets the new text after the next sync."
			}
			effects = append(effects, effect{toneNeutral, "Who gets it", reach})
		} else {
			effects = append(effects, effect{toneNeutral, "Starts off", "Agents get nothing until you turn it on."})
		}
		effects = append(effects, effect{toneNeutral, "Cost when on", fmt.Sprintf("At most %s characters at session start. The limit for a plugin is %s characters.", groupedDigits(plan.Characters), groupedDigits(app.PluginTextLimit))})
		if len(plan.Discarded) > 0 {
			effects = append(effects, effect{toneAttention, "Settings lost", "The new version has no " + strings.Join(plan.Discarded, ", ") + ". The value here is deleted."})
		}
		if len(plan.Unset) > 0 {
			effects = append(effects, effect{toneAttention, "Needs a setting", valueOr(waitingText(plan.Unset, plan.Plugin.Context), strings.Join(plan.Unset, " and ")+" has no value here.")})
		}
		effectRows(effects)
		kvGrid(pluginSourceRows(plan.Plugin)).Style(style.Columns(style.Tracks(style.Fixed(planLabel), style.Fr(1))))
		if len(plan.Plugin.Settings) > 0 {
			planSection("SETTINGS")
			for _, key := range slices.Sorted(maps.Keys(plan.Plugin.Settings)) {
				ui.Row().Key("setting "+key).Style(style.Gap(sp3), style.Align(style.Start)).Children(func() {
					ui.Row().Style(style.Width(planLabel), style.NoShrink(true), style.Gap(sp2)).Children(func() {
						strong(key)
						if updating {
							if _, had := plan.Before.Settings[key]; !had {
								tag("new")
							}
						}
					})
					muted(plan.Plugin.Settings[key].Description).Style(style.Grow(1), style.Shrink(1))
					if slices.Contains(plan.Unset, key) {
						chip(toneAttention, icSliders, "No value")
					}
				})
			}
		}
		d.pluginPlanFiles(plan)
		if len(plan.Unused) > 0 {
			const most = 6
			names := strings.Join(plan.Unused[:min(len(plan.Unused), most)], ", ")
			if len(plan.Unused) > most {
				names += fmt.Sprintf(" and %d more", len(plan.Unused)-most)
			}
			note("In the source but not stored or used: " + names + ".")
		}
		if p.actionErr != nil {
			pluginFailure("Nothing was stored", p.actionErr)
		}
		if p.busy == "store" {
			confirm = "Storing…"
		}
		d.pluginFooter(plan.Confirm, "", confirm, false, d.pluginsLocked(), d.confirmPluginPlan)
	})
}

// pluginFooter stays at the bottom of the window while the review above it
// scrolls. It names what the confirm is bound to, or says text.
func (d *desktop) pluginFooter(token, text, confirm string, danger, busy bool, onConfirm func()) {
	ui.Row().Style(style.Position(style.Sticky), style.Bottom(0), style.Gap(sp2), style.Padding(sp3, 0), style.Background(tk.Surface),
		style.BorderColor(tk.Border), style.BorderWidth(1, 0, 0, 0), style.Align(style.Center), style.Wrap(true)).Children(func() {
		if token != "" {
			confirmToken(confirmSpec{tokenLabel: "this exact text", token: token})
		} else {
			muted(text)
		}
		ui.Spacer()
		legibleDisabled(ui.Button("Cancel"), d.plugins.busy != "").OnClick(act(d.plugins.leave))
		button := legiblePrimary(ui.PrimaryButton(confirm), busy)
		if danger && !busy {
			button.Style(style.Background(tk.Blocked), style.BorderColor(tk.Blocked), style.Hover(style.Background(tk.Blocked.Alpha(0.88))))
		}
		button.OnClick(act(onConfirm))
	})
}

// planLabel is as wide as an effect row's icon, gap and target, so that all
// values of a preview start on one line.
const planLabel = 15 + sp3 + 152

// planSection starts a part of a preview.
func planSection(title string) { overline(title).Style(style.Padding(sp2, 0, 0, 0)) }

// dashedCard is the frame of a preview whose content is its own.
func dashedCard(fn func()) {
	ui.Column().Style(style.Gap(sp3), style.Padding(sp4, sp4, sp1, sp4), style.Radius(radiusCard), style.Background(tk.Surface), style.BorderWidth(1.5), style.BorderColor(tk.BorderStrong), style.BorderStyle(style.Dashed)).Children(fn)
}

// pluginPlanFiles shows everything that would be stored. Session text is
// open, as every session pays for it; guides open in place.
func (d *desktop) pluginPlanFiles(plan app.PluginPlan) {
	updating := plan.Before != nil
	guides := map[string]app.PluginGuide{}
	for _, g := range plan.Plugin.Guides {
		guides[g.File] = g
	}
	badge := func(f app.PluginPreviewFile) string {
		if updating {
			return f.Change
		}
		return ""
	}
	show := func(session bool) {
		for _, f := range plan.Files {
			if (path.Dir(f.File) == "context") != session {
				continue
			}
			if !session {
				name, detail := guides[f.File].Name, guides[f.File].Description
				if name == "" { // a removed guide
					name = path.Base(path.Dir(f.File))
				}
				switch {
				case f.Change == "removed":
					ui.Row().Key(f.File).Style(style.Gap(sp2), style.Padding(sp2, 0), style.Align(style.Center)).Children(func() {
						strong(name)
						tag("removed")
					})
				default:
					d.pluginFileRow(name, detail, f.Body, f.Diff, badge(f))
				}
				continue
			}
			ui.Column().Key(f.File).Style(style.Gap(sp2), style.Padding(sp2, 0)).Children(func() {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					strong(path.Base(f.File))
					if b := badge(f); b != "" {
						tag(b)
					}
				})
				if f.When != nil {
					now := "Sent " + pluginCondition(*f.When)
					if f.Was != nil {
						diffWell("Change to when "+path.Base(f.File)+" is sent", "- Sent "+pluginCondition(*f.Was)+"\n+ "+now)
					} else {
						muted(now).Style(style.Margin(-4, 0, 0, 0))
					}
				}
				switch {
				case f.Change == "removed":
				case updating && f.Diff != "":
					diffWell("Changes to "+path.Base(f.File), f.Diff)
					d.fullText(path.Base(f.File), f.Body)
				default:
					markdownWell("Text of "+path.Base(f.File), f.Body)
				}
			})
		}
	}
	has := func(session bool) bool {
		return slices.ContainsFunc(plan.Files, func(f app.PluginPreviewFile) bool { return (path.Dir(f.File) == "context") == session })
	}
	if has(true) {
		planSection("TEXT AT SESSION START")
		facts(func() { show(true) })
	}
	if has(false) {
		planSection("GUIDES, READ ON DEMAND")
		facts(func() { show(false) })
	}
}

// ---------- Share and remove ----------

func (d *desktop) previewPluginShare(name string) {
	p := &d.plugins
	p.leave()
	pluginWork(d, "share", false, func(ctx context.Context) (app.PluginShare, error) { return d.core.SharePlugin(ctx, name, "") }, func(share app.PluginShare) {
		if v := p.selected(); v == nil || v.Digest != share.Plugin.Digest || share.Confirm == "" {
			d.loadPlugins() // It changed elsewhere since the page was read.
		}
		if share.Confirm == "" {
			p.done, p.doneNote, p.doneSync = "Already shared", "The CLI or another window shared it.", false
			return
		}
		p.share, p.mode, p.opened = share, pluginShare, nil
	})
}

func (d *desktop) confirmPluginShare() {
	p := &d.plugins
	name, confirm := p.name, p.share.Confirm
	first := p.share.First
	pluginWork(d, "store", true, func(ctx context.Context) (app.PluginShare, error) {
		if agent := app.AgentSession(); first && agent != "" {
			return app.PluginShare{}, app.Fail("human-required", "sharing a Workspace's first plugin is a human's decision, and this desktop was started inside "+agent+"; open it yourself and share again")
		}
		return d.core.SharePlugin(ctx, name, confirm)
	}, func(app.PluginShare) {
		p.leave()
		p.done, p.doneNote, p.doneSync = "Shared "+name, "Turning it on or off, updating and removing it now apply to every device.", true
	})
}

func (d *desktop) pluginShareView() {
	p := &d.plugins
	v := p.selected()
	if v == nil {
		return
	}
	share := p.share
	size := 0
	for _, f := range share.Plugin.Files {
		size += f.Size
	}
	where := "Nowhere yet"
	if len(share.Enabled) > 0 {
		where = pluginPlaces(share.Enabled)
	}
	source := "Not sent, because it is a folder on this device. Only this device can update the plugin."
	if v.Git {
		source = "Not sent, because it is a private address. Only a device that knows it can update the plugin."
	}
	if share.Plugin.Source != "" {
		source = "Sent, so every device can update the plugin."
	}
	stays := effect{toneNeutral, "Stays here", "Settings and mute. Each device sets its own."}
	if text := waitingText(slices.Sorted(maps.Keys(share.Plugin.Settings)), share.Plugin.Context); text != "" {
		stays = effect{toneNeutral, "Set on each device", "Settings and mute stay here. On the other devices too: " + strings.ToLower(text[:1]) + text[1:]}
	}
	dashedCard(func() {
		previewBadge()
		h2("Share " + share.Plugin.Name + " with your devices")
		muted("Your other devices get this text and where it is on after their next sync. Their agents use it without asking again.")
		if share.First {
			toneNote(toneAttention, "Update CtxFerry everywhere first", "This is the Workspace's first shared plugin. A device with an older CtxFerry stops syncing until it is updated, even if you remove the plugin later. It loses nothing.")
			ui.Checkbox(bindValue(&p.ack), "CtxFerry is up to date on all my devices").Disabled(p.busy != "")
		}
		effectRows([]effect{
			{toneNeutral, "Text", fmt.Sprintf("%s, %s, readable by anyone with access to the sync repository.", plural(len(share.Plugin.Files), "file", "files"), artifactSize(int64(size)))},
			{toneNeutral, "Where it is on", where + ", and the same on every device."},
			{toneNeutral, "Source", source},
			stays,
			{toneAttention, "Same name elsewhere", "A device that already has its own plugin named " + share.Plugin.Name + " gets this text and these places instead. It keeps its settings and mute."},
			{toneAttention, "From now on", "Turning it on or off, updating it and removing it apply to every device. It cannot be unshared."},
		})
		token := share.Confirm
		if share.First && !p.ack {
			token = "" // The footer says what is missing instead.
		}
		planSection("TEXT THAT BECOMES SHARED")
		facts(func() {
			for _, f := range share.Plugin.Files {
				detail := artifactSize(int64(f.Size))
				if i := slices.IndexFunc(share.Plugin.Context, func(c app.PluginFragment) bool { return c.File == f.File }); i >= 0 {
					detail += " · sent " + pluginCondition(share.Plugin.Context[i].When)
				} else {
					detail += " · guide, read on demand"
				}
				d.pluginFileRow(f.File, detail, share.Text[f.File], "", "")
			}
		})
		if !share.Syncing {
			note("This Workspace has no sync repository yet. Nothing leaves this device until you set one up in Sync.")
		}
		if p.actionErr != nil {
			pluginFailure("The plugin was not shared", p.actionErr)
		}
		d.pluginFooter(token, "Confirm above that your devices are up to date.", "Share "+share.Plugin.Name, false, d.pluginsLocked() || share.First && !p.ack, d.confirmPluginShare)
	})
}

// pluginPlaces names scopes in a sentence.
func pluginPlaces(scopes []string) string {
	out := make([]string, len(scopes))
	for i, s := range scopes {
		switch {
		case s == "everywhere":
			out[i] = "Everywhere"
		case strings.HasPrefix(s, "tag:"):
			out[i] = "Projects tagged " + strings.TrimPrefix(s, "tag:")
		default:
			out[i] = strings.TrimPrefix(s, "project:")
		}
	}
	return strings.Join(out, ", ")
}

func (d *desktop) pluginRemoveView() {
	p := &d.plugins
	v := p.selected()
	if v == nil {
		return
	}
	name, digest, shared := v.Name, v.Digest, v.Shared
	dashedCard(func() {
		previewBadge()
		h2("Remove " + name)
		where := "It is not on anywhere."
		if len(v.Enabled) > 0 {
			where = "Stop getting it in new sessions. On now: " + pluginPlaces(v.Enabled) + "."
		}
		effects := []effect{{toneNeutral, "Agents", where}}
		confirm := "Remove " + name
		set := []string{}
		for _, key := range slices.Sorted(maps.Keys(v.Values)) {
			if v.Values[key] != "" {
				set = append(set, key)
			}
		}
		if len(set) > 0 {
			effects = append(effects, effect{toneNeutral, "Settings here", "The value of " + strings.Join(set, " and ") + " is deleted with the plugin."})
		}
		if shared {
			confirm = "Remove from all devices"
			effects = append(effects, effect{toneAttention, "Other devices", "Lose the plugin and their settings for it at their next sync. If one of them updates it before that, you choose which change to keep."},
				effect{toneAttention, "Older CtxFerry", "A device that stopped syncing because its CtxFerry is too old for plugins still needs the update."})
		}
		effects = append(effects, effect{toneNeutral, "Files", "None. A plugin writes nothing outside CtxFerry."})
		effectRows(effects)
		if p.actionErr != nil {
			pluginFailure("The plugin was not removed", p.actionErr)
		}
		d.pluginFooter("", "Added again, it starts off and without settings.", confirm, true, d.pluginsLocked() || shared && d.pluginConflict(name), func() {
			pluginWork(d, "store", true, func(ctx context.Context) (app.PluginRemoval, error) {
				return d.core.RemoveReviewedPlugin(ctx, name, digest, shared)
			}, func(app.PluginRemoval) {
				p.leave()
				p.done, p.doneNote, p.doneSync = "Removed "+name, nextSession, shared
			})
		})
	})
}
