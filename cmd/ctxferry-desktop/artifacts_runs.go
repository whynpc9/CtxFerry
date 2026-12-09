package main

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type runsState struct {
	project         string
	runs            []app.Run
	produced        map[string][]app.Artifact // run ID → its artifacts
	byID            map[string]app.Artifact
	projects        map[string]string
	selected        string
	loading, loaded bool
	readID          uint64
	err             error
	busy            bool
	summary         string
	editing         string // run whose summary is being edited
	noteErr         error
	noteDone        string
}

type runsRead struct {
	runs      []app.Run
	artifacts app.WorkspaceArtifacts
}

func (d *desktop) enterRuns(project, selected string, refresh bool) {
	r := &d.runs
	if selected != "" {
		r.selected = selected
	}
	if project != r.project || refresh || !r.loaded && !r.loading {
		if project != r.project {
			r.runs, r.produced, r.byID, r.projects, r.loaded = nil, nil, nil, nil, false
			r.selected, r.editing, r.noteErr, r.noteDone = selected, "", nil, ""
		}
		r.project = project
		d.loadRuns()
	}
}

func (d *desktop) loadRuns() {
	r := &d.runs
	project := r.project
	r.readID++
	readID := r.readID
	r.loading, r.err = true, nil
	desktopJob(d, func(ctx context.Context) (runsRead, error) {
		var out runsRead
		var err error
		if out.artifacts, err = d.core.ListWorkspaceArtifacts(ctx, project, app.ArtifactFilter{}); err != nil {
			return out, err
		}
		for id := range out.artifacts.Projects {
			list, err := d.core.ListRuns(ctx, id, "")
			if err != nil {
				return out, err
			}
			out.runs = append(out.runs, list.Runs...)
		}
		if project != "" && len(out.artifacts.Projects) == 0 {
			list, err := d.core.ListRuns(ctx, project, "")
			if err != nil {
				return out, err
			}
			out.runs = list.Runs
		}
		slices.SortStableFunc(out.runs, func(x, y app.Run) int { return strings.Compare(y.FinishedAt, x.FinishedAt) })
		return out, nil
	}, func(out runsRead, err error) {
		if r.readID != readID || r.project != project {
			return
		}
		r.loading, r.loaded, r.err = false, true, err
		r.runs, r.projects = out.runs, out.artifacts.Projects
		r.produced, r.byID = map[string][]app.Artifact{}, map[string]app.Artifact{}
		for _, a := range out.artifacts.Artifacts {
			r.byID[a.ID] = a
			if a.RunID != "" {
				r.produced[a.RunID] = append(r.produced[a.RunID], a)
			}
		}
	})
}

func (d *desktop) runsView(c *ui.Context, embedded bool) {
	r := &d.runs
	switch {
	case r.loading:
		muted(c, "Reading runs…")
		return
	case r.err != nil:
		workMessage(c, "Runs could not be read", r.err)
		ui.Button(c, "Retry").AlignSelf(ui.Start).OnClick(d.loadRuns)
		return
	case len(r.runs) == 0:
		if !embedded {
			d.runHandoff(c, r.project, "No recorded runs", "A run is recorded when a command runs through exec --run in a Checkout. The desktop never runs a Project's commands.")
		}
		return
	}
	selected := slices.IndexFunc(r.runs, func(run app.Run) bool { return run.ID == r.selected })
	if selected < 0 {
		selected = 0
		r.selected = r.runs[0].ID
	}
	run := r.runs[selected]
	columns(c, d.compact, 1.25, 1, func() {
		card(c).Padding(0).Clip().Children(func() {
			cols := []tcol{{head: "RUN"}, {head: "EXIT", width: 96}, {head: "FINISHED", width: 128}}
			if r.project == "" {
				cols = slices.Insert(cols, 1, tcol{head: "PROJECT", width: 104})
			}
			table(c, cols, len(r.runs), selected, func(i int) string { return runTitle(r.runs[i]) },
				func(i int) {
					if !r.busy {
						r.selected, r.editing, r.noteErr, r.noteDone = r.runs[i].ID, "", nil, ""
						if !embedded {
							d.route.RecordID = r.selected
						}
					}
				},
				func(i, col int) {
					item := r.runs[i]
					if r.project != "" && col >= 1 {
						col++
					}
					switch col {
					case 0:
						ui.Column(c).Gap(2).MinWidth(0).Grow(1).Children(func() {
							cut(strong(c, runTitle(item)))
							cut(monoMuted(c, strings.Join(item.Command, " ")))
						})
					case 1:
						cut(muted(c, r.projects[item.ProjectID]))
					case 2:
						chipRun(c, item.ExitCode)
					case 3:
						muted(c, workTime(item.FinishedAt))
					}
				})
			listFooter(c, plural(len(r.runs), "run", "runs")+" · newest first", nil)
		})
	}, func() { d.runDetail(c, run) })
}

func (d *desktop) runDetail(c *ui.Context, run app.Run) {
	r := &d.runs
	card(c).Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Wrap().Children(func() {
			ico(c, icActivity, 16, tk.Muted)
			strong(c, runTitle(run))
			chipRun(c, run.ExitCode)
			if run.LocalOnly {
				chipLocal(c)
			}
		})
		mono(c, strings.Join(run.Command, " ")).Selectable()
		revision := valueOr(shortCommit(run.Revision), "Not recorded")
		if run.Branch != "" {
			revision += " on " + run.Branch
		}
		if run.Revision != "" {
			if run.Dirty {
				revision += " · uncommitted changes"
			} else {
				revision += " · clean"
			}
		}
		rows := []kvRow{
			{k: "Project", v: valueOr(r.projects[run.ProjectID], shortID(run.ProjectID))},
			{k: "Finished", v: workTime(run.FinishedAt) + runDuration(run)},
			{k: "Revision", v: revision},
			{k: "Variant", v: runVariant(run.Variant)},
			{k: "Device", v: d.deviceLabel(run.DeviceID, run.Device) + " · " + run.OS + "/" + run.Arch},
		}
		// Every provenance group is shown, so an empty one reads as none.
		rows = append(rows, kvRow{k: "Resources", v: valueOr(strings.Join(run.Uses, ", "), "None used")})
		kvGrid(c, rows)
		sectionLabel(c, "FIXTURE INPUTS", nil)
		if len(run.Inputs) == 0 {
			muted(c, "None. exec --run --artifact k=<ref> records each fixture it pulls.")
		} else {
			for _, ref := range run.Inputs {
				input, ok := d.resolveInput(ref)
				if !ok {
					monoMuted(c, ref+" · not on this device")
					continue
				}
				linkButton(c.Key(ref), input.Name+"@"+shortID(input.ID), icFlask).AlignSelf(ui.Start).OnClick(func() {
					d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, RecordID: input.ID})
				})
			}
		}
		sectionLabel(c, "ARTIFACTS PRODUCED", func() {
			if len(r.produced[run.ID]) > 0 {
				linkButton(c, "Open in Library", icArrowR).OnClick(func() {
					d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, ProjectID: r.project, Filter: run.ID})
				})
			}
		})
		if len(r.produced[run.ID]) == 0 {
			muted(c, "None registered from this run.")
		}
		for _, item := range r.produced[run.ID] {
			item := item
			ui.Row(c.Key(item.ID)).Gap(sp2).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label("Open " + item.Name + " in the Library").
				OnClick(func() {
					d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, ProjectID: r.project, Filter: run.ID, RecordID: item.ID})
				}).Children(func() {
				kindTag(c, item.Kind)
				verLabel(c, item.Name, item.ID)
				ui.Spacer(c)
				chipState(c, item.State)
			})
		}
		ui.Divider(c)
		sectionLabel(c, "SUMMARY", nil)
		if r.editing == run.ID {
			ui.TextArea(c, &r.summary).Label("Run summary").FillWidth().Height(88)
			if r.noteErr != nil {
				workMessage(c, "The summary was not saved", r.noteErr)
			}
			reviewFooter(c, "A shared write: it waits for publication.", "Cancel", "Save summary", r.busy,
				func() { r.editing, r.noteErr = "", nil }, func() { d.saveRunNote(run) })
			return
		}
		if run.Summary != "" {
			body(c, run.Summary)
		} else {
			muted(c, "No summary.")
		}
		if r.noteDone != "" {
			toneNote(c, toneOk, "", r.noteDone)
		}
		ui.Button(c, "Edit summary…").AlignSelf(ui.Start).Disabled(r.busy).OnClick(func() {
			r.editing, r.summary, r.noteErr, r.noteDone = run.ID, run.Summary, nil, ""
		})
	})
}

// resolveInput finds a fixture input by ID or <name>@<id-prefix>.
func (d *desktop) resolveInput(ref string) (app.Artifact, bool) {
	r := &d.runs
	if a, ok := r.byID[ref]; ok {
		return a, true
	}
	name, prefix, ok := strings.Cut(ref, "@")
	for _, a := range r.byID {
		if ok && a.Name == name && strings.HasPrefix(a.ID, prefix) {
			return a, true
		}
	}
	return app.Artifact{}, false
}

func (d *desktop) saveRunNote(run app.Run) {
	r := &d.runs
	summary := strings.TrimSpace(r.summary)
	r.busy, r.noteErr = true, nil
	desktopJob(d, func(ctx context.Context) (app.Run, error) {
		return d.core.NoteRun(ctx, run.ProjectID, "", run.ID, summary)
	}, func(_ app.Run, err error) {
		r.busy, r.noteErr = false, err
		if err == nil {
			r.editing, r.noteDone = "", "Summary written locally; it waits for publication."
			d.loadRuns()
			d.refresh()
		}
	})
}

// runHandoff is the capture handoff: exec --run in a Checkout of the
// Project, and artifact add for a file already written.
func (d *desktop) runHandoff(c *ui.Context, project, title, why string) {
	checkout := ""
	for _, b := range d.data.Bindings {
		if project == "" || b.ProjectID == project {
			checkout = b.Path
			break
		}
	}
	d.runHandoffIn(c, project, checkout, title, why)
}

// runHandoffIn is the capture handoff in one Checkout's directory.
func (d *desktop) runHandoffIn(c *ui.Context, project, checkout, title, why string) {
	if checkout == "" {
		card(c).Children(func() {
			cardHeader(c, icTerminal, title, why, nil)
			muted(c, "Capture runs in a Checkout. Bind one on this device first, then Refresh.")
			d.commandBlock(c, desktopCommand(d.core.DataDir, "project", "bind", "."), true)
		})
		return
	}
	run := execCommand(d.core.DataDir, []string{"--run", "--label", "<label>", "--capture-output", "--collect", "<glob>"}, "<command>")
	add := desktopCommand(d.core.DataDir, "artifact", "add", "<path>", "--kind", "report")
	d.handoffCard(c, handoff2{
		title: title, why: why, cwd: checkout,
		commands: []string{cdCommand(checkout, run), cdCommand(checkout, add)},
		steps: []string{"Run a command and capture its output and files",
			"Or register a file a command or an agent already wrote"},
		after: "After it finishes, Refresh shows the run and its artifacts, linked both ways.",
	})
}

// execCommand keeps --data-dir before "--", so it reaches ctxferry and not
// the program.
func execCommand(dataRoot string, flags []string, program ...string) string {
	args := append([]string{"exec"}, flags...)
	args = append(args, "--data-dir", dataRoot, "--")
	parts := []string{"ctxferry"}
	for _, a := range append(args, program...) {
		parts = append(parts, shellArgument(a))
	}
	return strings.Join(parts, " ")
}
