package main

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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
	expandCmd       bool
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

func (d *desktop) runsView(embedded bool) {
	r := &d.runs
	switch {
	case r.loading:
		muted("Reading runs…")
		return
	case r.err != nil:
		workMessage("Runs could not be read", r.err)
		ui.Button("Retry").Style(s.AlignSelf(s.Start)).OnClick(act(d.loadRuns))
		return
	case len(r.runs) == 0:
		if !embedded {
			d.runHandoff(r.project, "No recorded runs", "A run is recorded when a command runs through exec --run in a Checkout. The desktop never runs a Project's commands.")
		}
		return
	}
	selected := slices.IndexFunc(r.runs, func(run app.Run) bool { return run.ID == r.selected })
	if selected < 0 {
		selected = 0
		r.selected = r.runs[0].ID
	}
	run := r.runs[selected]
	columns(d.compact, 1.25, 1, func() {
		card().Style(s.Padding(0), s.Overflow(s.Clip)).Children(func() {
			cols := []tcol{{head: "RUN"}, {head: "EXIT", width: 96}, {head: "FINISHED", width: 128}}
			if r.project == "" {
				cols = slices.Insert(cols, 1, tcol{head: "PROJECT", width: 104})
			}
			table(cols, len(r.runs), selected, func(i int) string { return runTitle(r.runs[i]) },
				func(i int) {
					if !r.busy {
						r.selected, r.editing, r.expandCmd, r.noteErr, r.noteDone = r.runs[i].ID, "", false, nil, ""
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
						ui.Column().Style(s.Gap(2), s.MinWidth(0), s.Grow(1)).Children(func() {
							cut(strong(runTitle(item)))
							cut(monoMuted(strings.Join(item.Command, " ")))
						})
					case 1:
						cut(muted(r.projects[item.ProjectID]))
					case 2:
						chipRun(item.ExitCode)
					case 3:
						muted(workTime(item.FinishedAt))
					}
				})
			listFooter(plural(len(r.runs), "run", "runs")+" · newest first", nil)
		})
	}, func() { d.runDetail(run) })
}

func (d *desktop) runDetail(run app.Run) {
	r := &d.runs
	card().Children(func() {
		ui.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ico(icActivity, 16, tk.Muted)
			strong(runTitle(run))
			chipRun(run.ExitCode)
			if run.LocalOnly {
				chipLocal()
			}
		})
		cmd := strings.Join(run.Command, " ")
		const cmdClamp = 96
		if len(cmd) > cmdClamp || strings.Contains(cmd, "\n") {
			if r.expandCmd {
				mono(cmd).Selectable()
				linkButton("Hide full command", icChevD).Style(s.AlignSelf(s.Start)).OnClick(act(func() { r.expandCmd = false }))
			} else {
				ui.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					cut(mono(cmd)).Style(s.Grow(1), s.MinWidth(0)).Tooltip(cmd)
					linkButton("Full command", icChevR).Style(s.NoShrink(true)).OnClick(act(func() { r.expandCmd = true }))
				})
			}
		} else {
			mono(cmd).Selectable()
		}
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
		kvGrid(rows)
		sectionLabel("FIXTURE INPUTS", nil)
		if len(run.Inputs) == 0 {
			muted("None. exec --run --artifact k=<ref> records each fixture it pulls.")
		} else {
			for _, ref := range run.Inputs {
				input, ok := d.resolveInput(ref)
				if !ok {
					monoMuted(ref + " · not on this device")
					continue
				}
				linkButton(input.Name+"@"+shortID(input.ID), icFlask).Style(s.AlignSelf(s.Start)).OnClick(act(func() {
					d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, RecordID: input.ID})
				}))
			}
		}
		sectionLabel("ARTIFACTS PRODUCED", func() {
			if len(r.produced[run.ID]) > 0 {
				linkButton("Open in Library", icArrowR).OnClick(act(func() {
					d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, ProjectID: r.project, Filter: run.ID})
				}))
			}
		})
		if len(r.produced[run.ID]) == 0 {
			muted("None registered from this run.")
		}
		for _, item := range r.produced[run.ID] {
			item := item
			ui.Row().Key(item.ID).Style(s.Gap(sp2), s.Align(s.Center), s.Cursor(s.CursorPointer)).Label("Open " + item.Name + " in the Library").
				OnClick(act(func() {
					d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary, ProjectID: r.project, Filter: run.ID, RecordID: item.ID})
				})).Children(func() {
				kindTag(item.Kind)
				verLabel(item.Name, item.ID)
				ui.Spacer()
				chipState(item.State)
			})
		}
		ui.Divider()
		sectionLabel("SUMMARY", nil)
		if r.editing == run.ID {
			textArea(&r.summary, "artifacts_runs.r.summary").Label("Run summary").Style(s.Width(s.Fill), s.Height(88))
			if r.noteErr != nil {
				workMessage("The summary was not saved", r.noteErr)
			}
			reviewFooter("A shared write: it waits for publication.", "Cancel", "Save summary", r.busy,
				func() { r.editing, r.noteErr = "", nil }, func() { d.saveRunNote(run) })
			return
		}
		if run.Summary != "" {
			body(run.Summary)
		} else {
			muted("No summary.")
		}
		if r.noteDone != "" {
			toneNote(toneOk, "", r.noteDone)
		}
		ui.Button("Edit summary…").Style(s.AlignSelf(s.Start)).Disabled(r.busy).OnClick(act(func() {
			r.editing, r.summary, r.noteErr, r.noteDone = run.ID, run.Summary, nil, ""
		}))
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
func (d *desktop) runHandoff(project, title, why string) {
	checkout := ""
	for _, b := range d.data.Bindings {
		if project == "" || b.ProjectID == project {
			checkout = b.Path
			break
		}
	}
	d.runHandoffIn(project, checkout, title, why)
}

// runHandoffIn is the capture handoff in one Checkout's directory.
func (d *desktop) runHandoffIn(project, checkout, title, why string) {
	if checkout == "" {
		card().Children(func() {
			cardHeader(icTerminal, title, why, nil)
			muted("Capture runs in a Checkout. Bind one on this device first, then Refresh.")
			d.commandBlock(desktopCommand(d.core.DataDir, "project", "bind", "."), true)
		})
		return
	}
	run := execCommand(d.core.DataDir, []string{"--run", "--label", "<label>", "--capture-output", "--collect", "<glob>"}, "<command>")
	add := desktopCommand(d.core.DataDir, "artifact", "add", "<path>", "--kind", "report")
	d.handoffCard(handoff2{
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
