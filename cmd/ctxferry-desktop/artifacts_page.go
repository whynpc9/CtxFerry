package main

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

const (
	allKinds  = "All kinds"
	allRuns   = "All runs"
	allStates = "All states"
	noRun     = "Not attached to a run"
)

type artifactsState struct {
	project               string
	kind, run, state      string
	items, visible        []app.Artifact
	row                   int
	table                 ui.ListState
	loading, loaded, busy bool
	readID                uint64
	err, actionErr        error
	done                  string // outcome of the last action
	warning               string // a partial outcome, such as stored but not published to the site
	showRun               bool
	displayLimit          int
}

func (d *desktop) setArtifactProject(project string) {
	a := &d.artifacts
	if a.busy || a.project == project && a.loaded {
		return
	}
	a.project, a.kind, a.run, a.state = project, allKinds, allRuns, allStates
	d.route.ProjectID = project
	a.row, a.table, a.showRun, a.displayLimit = -1, ui.ListState{}, false, 8
	d.loadArtifacts()
}

func (d *desktop) loadArtifacts() {
	a := &d.artifacts
	project := a.project
	if project == "" {
		return
	}
	a.readID++
	readID := a.readID
	a.loading, a.err = true, nil
	desktopJob(d, func(ctx context.Context) (app.ArtifactList, error) {
		return d.core.ListArtifacts(ctx, project, "", app.ArtifactFilter{})
	}, func(list app.ArtifactList, err error) {
		if a.readID != readID {
			return
		}
		a.loading, a.loaded, a.items, a.err = false, true, list.Artifacts, err
		if a.displayLimit == 0 {
			a.displayLimit = 8
		}
		a.filterArtifacts()
	})
}

func (a *artifactsState) filterArtifacts() {
	var selected string
	if a.row >= 0 && a.row < len(a.visible) {
		selected = a.visible[a.row].ID
	}
	a.visible = nil
	a.row = -1
	for _, item := range a.items {
		if a.kind != allKinds && a.kind != artifactKindLabel(item.Kind) ||
			a.run != allRuns && a.run != artifactRunLabel(item) ||
			a.state != allStates && a.state != artifactStateLabel(item.State) {
			continue
		}
		if item.ID == selected {
			a.row = len(a.visible)
		}
		a.visible = append(a.visible, item)
	}
	if a.row == -1 && len(a.visible) > 0 {
		a.row = 0
	}
	a.table = ui.ListState{}
}

func (a *artifactsState) shownArtifacts() []app.Artifact {
	limit := a.displayLimit
	if limit <= 0 {
		limit = 8
	}
	return a.visible[:min(limit, len(a.visible))]
}

func (d *desktop) artifactsPage(c *ui.Context) {
	a := &d.artifacts
	kinds, runs, states := []string{allKinds}, []string{allRuns}, []string{allStates}
	for _, item := range a.items {
		kinds = append(kinds, artifactKindLabel(item.Kind))
		runs = append(runs, artifactRunLabel(item))
		states = append(states, artifactStateLabel(item.State))
	}
	for _, list := range [][]string{kinds, runs, states} {
		slices.Sort(list[1:])
	}
	kinds, runs, states = slices.Compact(kinds), slices.Compact(runs), slices.Compact(states)
	idle := a.project == "" || a.loading || a.busy
	card(c).Children(func() {
		ui.Row(c).FillWidth().Gap(sp3).Wrap().Children(func() {
			d.projectPicker(c, a.project, false, a.loading || a.busy, d.setArtifactProject)
			workPicker(c, "Kind", &a.kind, kinds, idle, a.filterArtifacts)
			workPicker(c, "Run", &a.run, runs, idle, a.filterArtifacts)
			workPicker(c, "Storage", &a.state, states, idle, a.filterArtifacts)
		})
	})
	switch {
	case a.loading || d.workProjects.loading:
		muted(c, "Reading the artifact catalog…")
		return
	case a.err != nil:
		workMessage(c, "The artifact catalog could not be read", a.err)
		return
	case a.project == "":
		muted(c, "No subscribed Project is available for this scope.")
		return
	case len(a.items) == 0:
		card(c).Children(func() {
			muted(c, "This Project has no artifacts. Agents add reports, results, traces and fixtures from the checkout:")
			cmdBlock(c, "ctxferry artifact add <path> --kind report")
		})
		return
	case len(a.visible) == 0:
		card(c).Children(func() {
			muted(c, "No artifacts match the current filters.")
			ui.Button(c, "Clear filters").OnClick(func() {
				a.kind, a.run, a.state = allKinds, allRuns, allStates
				a.filterArtifacts()
			})
		})
		return
	}
	muted(c, plural(len(a.visible), "artifact", "artifacts")+" · newest first")
	managementColumns(c, func() {
		card(c).Padding(0).Clip().Children(func() {
			a.artifactTable(c)
			shown := len(a.shownArtifacts())
			listFooter(c, fmt.Sprintf("Showing 1–%d of %d · newest first", shown, len(a.visible)), func() {
				if shown < len(a.visible) {
					ui.Button(c, fmt.Sprintf("Load %d older", len(a.visible)-shown)).OnClick(func() { a.displayLimit = len(a.visible) })
				}
			})
		})
		if a.row >= 0 && a.row < len(a.visible) {
			d.artifactRun(c, a.visible[a.row])
		}
	}, func() {
		if a.row >= 0 && a.row < len(a.visible) {
			d.artifactInspector(c, a.visible[a.row])
		}
	})
}

func (a *artifactsState) artifactTable(c *ui.Context) {
	columns := []ui.TableColumn{{Title: "Name"}, {Title: "Kind", Width: 76}, {Title: "Size", Width: 82}, {Title: "Storage", Width: 132}}
	a.table.Selected = &a.row
	shown := a.shownArtifacts()
	a.table.Key = func(row int) any { return shown[row].ID }
	a.table.Label = func(row int) string { return shown[row].Name }
	ui.Table(c, &a.table, columns, len(shown), func(row, col int) {
		item := shown[row]
		values := [4]string{item.Name, artifactKindLabel(item.Kind), artifactSize(item.Tree.Bytes), artifactStateLabel(item.State)}
		ui.Text(c, values[col]).NoWrap().Ellipsis("…").Tooltip(values[col])
	}).FillWidth().Height(float32(min(9, len(shown))+1)*31 + 10).Disabled(a.busy).OnChange(func() {
		a.actionErr, a.done, a.warning, a.showRun = nil, "", "", false
	})
}

func (d *desktop) artifactRun(c *ui.Context, item app.Artifact) {
	run := item.Run
	card(c).Children(func() {
		if run == nil {
			cardHeader(c, icActivity, "Run", "", nil)
			if item.RunID != "" {
				muted(c, "The run record has not reached this device yet · "+item.RunID)
			} else {
				muted(c, "Added outside a recorded run.")
			}
			return
		}
		heading := run.Label
		if heading == "" {
			heading = strings.Join(run.Command, " ")
		}
		cardHeader(c, icActivity, "Run", heading, func() {
			if tone, label := runOutcome(*run); label != "" {
				pill(c, tone, label)
			}
			label := "Show provenance"
			if d.artifacts.showRun {
				label = "Hide provenance"
			}
			ui.Button(c, label).OnClick(func() { d.artifacts.showRun = !d.artifacts.showRun })
		})
		exit := "Unknown"
		if run.ExitCode != nil {
			exit = fmt.Sprint(*run.ExitCode)
		}
		kvGrid(c, []kvRow{
			{k: "Exit code", v: exit},
			{k: "Started", v: workTime(run.StartedAt)},
			{k: "Finished", v: workTime(run.FinishedAt) + runDuration(*run)},
			{k: "Device", v: d.deviceLabel(run.DeviceID, run.Device) + " · " + run.OS + "/" + run.Arch},
		})
		if run.Summary != "" {
			workDetail(c, "Summary", run.Summary)
		}
		if !d.artifacts.showRun {
			return
		}
		workDetail(c, "Command", strings.Join(run.Command, " "))
		revision := run.Revision
		if revision == "" {
			revision = "Not recorded"
		}
		if run.Branch != "" {
			revision += " on " + run.Branch
		}
		if run.Dirty {
			revision += " · uncommitted changes"
		}
		workDetail(c, "Source revision", revision)
		workDetail(c, "Variant", runVariant(run.Variant))
		if len(run.Uses) > 0 {
			workDetail(c, "Resources", strings.Join(run.Uses, " · "))
		}
		if len(run.Inputs) > 0 {
			workDetail(c, "Input artifacts", strings.Join(run.Inputs, " · "))
		}
		workDetail(c, "Run ID", run.ID)
	})
}

func (d *desktop) deviceLabel(id, name string) string {
	if id == d.data.Device.ID {
		return d.data.Device.Name + " · current device"
	}
	if name != "" {
		return name
	}
	return shortID(id)
}

func (d *desktop) artifactInspector(c *ui.Context, item app.Artifact) {
	a := &d.artifacts
	card(c).Children(func() {
		cardHeader(c, icPackage, item.Name, artifactKindLabel(item.Kind), nil)
		ui.Row(c).Gap(sp2).Wrap().Children(func() {
			pill(c, artifactStateTone(item), artifactStateLabel(item.State))
			if item.Encrypted {
				pill(c, toneNeutral, "Encrypted")
			}
			if item.Run != nil {
				if tone, label := runOutcome(*item.Run); label != "" {
					pill(c, tone, label)
				}
			}
		})
		if item.Summary != "" {
			body(c, item.Summary)
		}
		if note := artifactSiteNote(item); note != "" {
			muted(c, note)
		}
		// Actions come before the details so they stay in the first view.
		if a.actionErr != nil {
			workMessage(c, "The artifact operation did not complete", a.actionErr)
		}
		if a.warning != "" {
			banner(c, toneAttention, "Uploaded with a warning", a.warning, nil)
		}
		if a.done != "" {
			banner(c, toneOk, "Done", a.done, nil)
		}
		if item.URL != "" {
			ui.PrimaryButton(c, "Open in browser").FillWidth().Disabled(a.busy).OnClick(func() { d.openArtifact(item, false) })
		}
		if item.Entry != "" || item.Kind == "result" {
			ui.Button(c, "Open local copy").FillWidth().Disabled(a.busy).OnClick(func() { d.openArtifact(item, true) })
		}
		ui.Button(c, "Download to folder…").FillWidth().Disabled(a.busy || d.window == nil).OnClick(func() { d.pullArtifact(item) })
		if item.State == "local" || item.State == "queued" {
			ui.Button(c, "Upload to the artifact store").FillWidth().Disabled(a.busy).OnClick(func() { d.pushArtifact(item) })
		}
		if a.busy {
			muted(c, "Working…")
		}
		rows := []kvRow{
			{k: "Contents", v: fmt.Sprintf("%s · %s", plural(item.Tree.Files, "file", "files"), artifactSize(item.Tree.Bytes))},
			{k: "Created", v: workTime(item.CreatedAt) + " on " + d.deviceLabel(item.DeviceID, item.Device)},
			{k: "Reference", v: item.Name + "@" + item.ID[:8], mono: true},
		}
		if item.Entry != "" {
			rows = append(rows[:1], append([]kvRow{{k: "Entry page", v: item.Entry}}, rows[1:]...)...)
		}
		kvGrid(c, rows)
		if item.URL != "" {
			workDetail(c, "Hosted page", item.URL)
		}
		if item.Error != "" {
			workDetail(c, "Last upload error", item.Error)
		}
	})
}

// artifactSiteNote explains why a stored report or result has no hosted page.
func artifactSiteNote(item app.Artifact) string {
	switch {
	case item.URL != "" || item.Kind != "report" && item.Kind != "result":
		return ""
	case item.Encrypted:
		return "Encrypted artifacts are never published to the report site. Open a local copy instead."
	case item.State == "local":
		return "Kept on this device; other devices and the report site do not have it."
	case item.State == "queued":
		return "Waiting to upload. It is published to the report site afterwards if the store has a site confirmed private."
	}
	return "Not on the report site: the store has no site, or the site was not confirmed private when this was uploaded (ctxferry artifact store check)."
}

// runOutcome marks a run that failed or has no recorded exit code.
func runOutcome(run app.Run) (tone, string) {
	switch {
	case run.ExitCode == nil:
		return toneUnknown, "Exit code unknown"
	case *run.ExitCode != 0:
		return toneBlocked, fmt.Sprintf("Run failed · exit %d", *run.ExitCode)
	}
	return toneOk, "Run passed"
}

func runDuration(run app.Run) string {
	start, err1 := time.Parse(time.RFC3339Nano, run.StartedAt)
	end, err2 := time.Parse(time.RFC3339Nano, run.FinishedAt)
	if err1 != nil || err2 != nil || end.Before(start) {
		return ""
	}
	if end.Sub(start) < time.Second {
		return " · took under 1s"
	}
	return " · took " + end.Sub(start).Round(time.Second).String()
}

func artifactRef(item app.Artifact) string { return item.ID }

func (d *desktop) openArtifact(item app.Artifact, local bool) {
	a := &d.artifacts
	project := a.project
	if !local && item.URL != "" {
		a.actionErr, a.done, a.warning = nil, "", ""
		if d.window != nil {
			a.actionErr = mygo.Shell.OpenExternal(item.URL)
		}
		return
	}
	a.busy, a.actionErr, a.done, a.warning = true, nil, "", ""
	desktopJob(d, func(ctx context.Context) (app.ArtifactOpenResult, error) {
		return d.core.OpenArtifact(ctx, project, "", artifactRef(item), true)
	}, func(result app.ArtifactOpenResult, err error) {
		a.busy, a.actionErr = false, err
		if err == nil && d.window != nil {
			a.actionErr = mygo.Shell.OpenExternal((&url.URL{Scheme: "file", Path: filepath.ToSlash(result.Path)}).String())
		}
		if a.actionErr == nil {
			a.done = "Opened " + result.Path
		}
	})
}

func (d *desktop) pullArtifact(item app.Artifact) {
	a := &d.artifacts
	project, window := a.project, d.window
	a.busy, a.actionErr, a.done, a.warning = true, nil, "", ""
	desktopJob(d, func(ctx context.Context) (app.ArtifactPullResult, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: "Choose a folder for " + item.Name, Directory: true})
		if err != nil || len(paths) == 0 {
			return app.ArtifactPullResult{}, err
		}
		if !filepath.IsAbs(paths[0]) {
			return app.ArtifactPullResult{}, app.Fail("invalid-path", "select an absolute folder")
		}
		return d.core.PullArtifact(ctx, project, "", artifactRef(item), filepath.Join(paths[0], item.Name))
	}, func(result app.ArtifactPullResult, err error) {
		a.busy, a.actionErr = false, err
		if err == nil && result.Path != "" {
			a.done = fmt.Sprintf("Verified %s and wrote them to %s", plural(result.Files, "file", "files"), result.Path)
		}
	})
}

func (d *desktop) pushArtifact(item app.Artifact) {
	a := &d.artifacts
	project := a.project
	a.busy, a.actionErr, a.done, a.warning = true, nil, "", ""
	desktopJob(d, func(ctx context.Context) (app.ArtifactPushResult, error) {
		return d.core.PushArtifacts(ctx, project, "", []string{artifactRef(item)}, false)
	}, func(result app.ArtifactPushResult, err error) {
		a.busy, a.actionErr = false, err
		switch {
		case err != nil:
		case len(result.Failed) > 0:
			e := result.Failed[0].Error
			a.actionErr = e
		case len(result.Stored) > 0:
			a.done = "Uploaded to the artifact store"
		}
		if err == nil && len(result.Warnings) > 0 {
			a.warning = strings.Join(result.Warnings, " ")
		}
		d.loadArtifacts()
	})
}

func artifactKindLabel(kind string) string {
	switch kind {
	case "report":
		return "Report"
	case "result":
		return "Result"
	case "trace":
		return "Trace"
	case "fixture":
		return "Fixture"
	}
	return kind
}

func artifactRunLabel(item app.Artifact) string {
	switch {
	case item.Run != nil && item.Run.Label != "":
		return item.Run.Label + " · " + shortID(item.Run.ID)
	case item.Run != nil:
		return filepath.Base(item.Run.Command[0]) + " · " + shortID(item.Run.ID)
	case item.RunID != "":
		return "Run " + shortID(item.RunID)
	}
	return noRun
}

func artifactStateLabel(state string) string {
	switch state {
	case "stored":
		return "In the store"
	case "queued":
		return "Waiting to upload"
	case "local":
		return "This device only"
	}
	return state
}

func artifactStateTone(item app.Artifact) tone {
	switch {
	case item.Error != "":
		return toneAttention
	case item.State == "stored":
		return toneOk
	case item.State == "queued":
		return tonePending
	}
	return toneNeutral
}

func artifactSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	scaled := float64(size) / 1024
	for _, unit := range units {
		if scaled < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", scaled, unit)
		}
		scaled /= 1024
	}
	return fmt.Sprintf("%d B", size)
}

func workTime(raw string) string {
	if stamp, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return stamp.Local().Format("2006-01-02 15:04:05")
	}
	return raw
}

// runVariant labels the env variant a run recorded; empty is the base env.
func runVariant(v string) string {
	if v == "none" || v == "" {
		return "Base env"
	}
	return v
}
