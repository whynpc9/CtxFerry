package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func init() { desktopPages[pageArtifacts] = (*desktop).artifactsPage }

const (
	allKinds  = "All kinds"
	allStates = "All states"
)

var artifactSubtitles = []string{
	"Reports, results, traces and fixtures across subscribed Projects, newest version first.",
	"Recorded runs with their provenance and the artifacts they produced.",
	"Artifacts on this device that have not reached the store.",
	"Where artifact bytes and report pages are kept, and the last privacy check of the site.",
	"Delete old versions of one Project. gc reclaims their blobs Workspace-wide.",
}

func (d *desktop) artifactsPageScoped(c *ui.Context, size ui.Reader[ui.Size]) {
	r := d.route
	section := min(max(r.Section, 0), len(artifactSections)-1)
	pageHeader("Artifacts", artifactSubtitles[section], nil)
	type barKey struct {
		section   int
		projectID string
		busy      bool
	}
	ui.DynamicOn(func() barKey {
		d.read(d.sig().other)
		return barKey{section: min(max(d.route.Section, 0), len(artifactSections)-1), projectID: d.route.ProjectID, busy: d.artifactsBusy()}
	}, func(k barKey) {
		render(c, func() {
			ui.Row().Style(style.Gap(sp3), style.Align(style.Center), style.Wrap(true)).Children(func() {
				selected := k.section
				sectionPicker(&selected, "Artifacts section", artifactSections, false, func() {
					project := d.route.ProjectID
					d.navigate(desktopRoute{Page: pageArtifacts, Section: selected, ProjectID: project})
				})
				ui.Spacer()
				if k.section != artifactsStore && k.section != artifactsRetention {
					ui.Row().Style(style.Width(240)).Children(func() {
						d.projectPicker(k.projectID, true, k.busy, func(id string) {
							d.navigate(desktopRoute{Page: pageArtifacts, Section: k.section, ProjectID: id})
						})
					})
				}
			})
		})
	})
	switch section {
	case artifactsLibrary:
		d.libraryViewScoped(c, size, false)
	default:
		type secRevKey struct {
			rev  uint64
			step int
		}
		ui.DynamicOn(func() secRevKey {
			return secRevKey{rev: d.read(d.sig().snapshot, d.sig().evidence, d.sig().other), step: widthStep(size.Get().Width)}
		}, func(_ secRevKey) {
			width = size.Peek().Width
			render(c, func() {
				switch section {
				case artifactsRuns:
					d.runsView(false)
				case artifactsUploads:
					d.uploadsView()
				case artifactsStore:
					d.storeView()
				case artifactsRetention:
					d.retentionView()
				}
			})
		})
	}
}

func (d *desktop) artifactsPage() {
	r := d.route
	section := min(max(r.Section, 0), len(artifactSections)-1)
	pageHeader("Artifacts", artifactSubtitles[section], nil)
	ui.Row().Style(style.Gap(sp3), style.Align(style.Center), style.Wrap(true)).Children(func() {
		selected := section
		sectionPicker(&selected, "Artifacts section", artifactSections, false, func() {
			project := r.ProjectID
			d.navigate(desktopRoute{Page: pageArtifacts, Section: selected, ProjectID: project})
		})
		ui.Spacer()
		if section != artifactsStore && section != artifactsRetention {
			ui.Row().Style(style.Width(240)).Children(func() {
				d.projectPicker(r.ProjectID, true, d.artifactsBusy(), func(id string) {
					d.navigate(desktopRoute{Page: pageArtifacts, Section: section, ProjectID: id})
				})
			})
		}
	})
	switch section {
	case artifactsLibrary:
		d.libraryView(false)
	case artifactsRuns:
		d.runsView(false)
	case artifactsUploads:
		d.uploadsView()
	case artifactsStore:
		d.storeView()
	case artifactsRetention:
		d.retentionView()
	}
}

func (d *desktop) artifactsBusy() bool {
	return d.artifacts.busy || d.uploads.busy || d.retention.busy || d.runs.busy
}

// ---------- Library ----------

type artifactsState struct {
	project, run    string
	runPick         string // scope: "" is every subscribed Project; run filters by run ID
	kind, state     string
	name            string
	items           []app.Artifact
	projects        map[string]string
	selected        string
	reveal          string // a routed artifact the filters must not hide
	loading, loaded bool
	readID          uint64
	busy            bool
	err, actionErr  error
	done, warning   string
	showRun         bool
	limit           int
	deleting        string // artifact ID under delete review
	deleted         *deleteReceipt
}

type deleteReceipt struct {
	item    app.Artifact
	warning string
	at      time.Time
}

// enterLibrary applies a route's scope. A change of Project rereads; a
// change of the run filter or selection keeps the list.
func (d *desktop) enterLibrary(project, run, selected string, refresh bool) {
	a := &d.artifacts
	if a.kind == "" {
		a.kind, a.state, a.limit = allKinds, allStates, 12
	}
	a.run = run
	if selected != "" {
		a.selected, a.reveal = selected, selected
	}
	if project != a.project || refresh || !a.loaded && !a.loading {
		if project != a.project {
			a.items, a.projects, a.loaded = nil, nil, false
			a.reveal = selected
			a.selected, a.deleting, a.deleted, a.actionErr, a.done, a.warning = selected, "", nil, nil, "", ""
		}
		a.project = project
		d.loadArtifacts()
	}
}

func (d *desktop) loadArtifacts() {
	a := &d.artifacts
	project := a.project
	a.readID++
	readID := a.readID
	a.loading, a.err = true, nil
	desktopJob(d, func(ctx context.Context) (app.WorkspaceArtifacts, error) {
		return d.core.ListWorkspaceArtifacts(ctx, project, app.ArtifactFilter{})
	}, func(list app.WorkspaceArtifacts, err error) {
		// A result belongs to the scope that started it.
		if a.readID != readID || a.project != project {
			return
		}
		a.loading, a.loaded, a.err = false, true, err
		a.items, a.projects = list.Artifacts, list.Projects
		slices.SortStableFunc(a.items, func(x, y app.Artifact) int { return strings.Compare(y.CreatedAt, x.CreatedAt) })
	})
}

func (a *artifactsState) visible() []app.Artifact {
	var out []app.Artifact
	name := strings.ToLower(strings.TrimSpace(a.name))
	for _, item := range a.items {
		if a.kind != allKinds && a.kind != item.Kind ||
			a.state != allStates && a.state != artifactStateLabel(item.State) ||
			a.run != "" && item.RunID != a.run ||
			name != "" && !strings.Contains(strings.ToLower(item.Name), name) {
			continue
		}
		out = append(out, item)
	}
	return out
}

// revealSelected clears the kind, storage and name filters once the list
// holds an artifact a route named but they hide, so a link opens what it
// names. The run filter is the route's own and stays.
func (a *artifactsState) revealSelected() {
	if a.reveal == "" || a.loading || !a.loaded {
		return
	}
	id := a.reveal
	a.reveal = ""
	if slices.ContainsFunc(a.visible(), func(x app.Artifact) bool { return x.ID == id }) ||
		!slices.ContainsFunc(a.items, func(x app.Artifact) bool { return x.ID == id }) {
		return
	}
	a.kind, a.state, a.name = allKinds, allStates, ""
}

func (a *artifactsState) filtered() bool {
	return a.kind != allKinds || a.state != allStates || a.run != "" || strings.TrimSpace(a.name) != ""
}

// selectArtifact replaces the route's selection; it pushes nothing.
func (d *desktop) selectArtifact(id string) {
	a := &d.artifacts
	if a.busy {
		return
	}
	a.selected, a.showRun, a.deleting, a.actionErr, a.done, a.warning = id, false, "", nil, "", ""
	d.route.RecordID = id
}

func (d *desktop) libraryViewScoped(c *ui.Context, size ui.Reader[ui.Size], embedded bool) {
	a := &d.artifacts
	// Keep the filter bar (and its search field) mounted while typing in Name
	// so focus, selection and undo stay intact and only the results remake.
	type filterBarKey struct {
		kind    string
		state   string
		run     string
		idle    bool
		runsKey string
	}
	ui.DynamicOn(func() filterBarKey {
		d.read(d.sig().other)
		var rb strings.Builder
		seen := map[string]bool{}
		for _, item := range a.items {
			if item.RunID != "" && !seen[item.RunID] {
				seen[item.RunID] = true
				rb.WriteString(item.RunID)
				rb.WriteByte('\n')
			}
		}
		return filterBarKey{
			kind:    a.kind,
			state:   a.state,
			run:     a.run,
			idle:    a.loading || a.busy,
			runsKey: rb.String(),
		}
	}, func(_ filterBarKey) {
		render(c, func() {
			idle := a.loading || a.busy
			card().Style(style.Padding(sp3, sp4)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(sp3), style.Wrap(true), style.Align(style.End)).Children(func() {
					workPicker("Kind", &a.kind, []string{allKinds, "report", "result", "trace", "fixture"}, idle, nil)
					workPicker("Storage", &a.state, []string{allStates, "In the store", "Queued", "This device only"}, idle, nil)
					ui.Column().Style(style.Grow(2), style.MinWidth(160), style.Gap(4)).Children(func() {
						ui.Text("Name").Style(style.TextColor(tk.Muted), style.FontSize(fsMeta))
						searchFieldOn(&a.name, "artifacts.name", func() { notifySignal(d.sig().artifactsFilter) }).Placeholder("Filter by name").Style(style.Width(style.Fill)).Label("Filter by name")
					})
					d.runPicker(idle)
				})
			})
		})
	})
	type resultsKey struct {
		rev  uint64
		step int
	}
	ui.DynamicOn(func() resultsKey {
		return resultsKey{
			rev:  d.read(d.sig().snapshot, d.sig().evidence, d.sig().other, d.sig().artifactsFilter),
			step: widthStep(size.Get().Width),
		}
	}, func(_ resultsKey) {
		width = size.Peek().Width
		render(c, func() { d.libraryResults(embedded) })
	})
}

func (d *desktop) libraryView(embedded bool) {
	a := &d.artifacts
	idle := a.loading || a.busy
	card().Style(style.Padding(sp3, sp4)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(sp3), style.Wrap(true), style.Align(style.End)).Children(func() {
			workPicker("Kind", &a.kind, []string{allKinds, "report", "result", "trace", "fixture"}, idle, nil)
			workPicker("Storage", &a.state, []string{allStates, "In the store", "Queued", "This device only"}, idle, nil)
			ui.Column().Style(style.Grow(2), style.MinWidth(160), style.Gap(4)).Children(func() {
				ui.Text("Name").Style(style.TextColor(tk.Muted), style.FontSize(fsMeta))
				searchField(&a.name, "artifacts.name").Placeholder("Filter by name").Style(style.Width(style.Fill)).Label("Filter by name")
			})
			d.runPicker(idle)
		})
	})
	d.libraryResults(embedded)
}

func (d *desktop) libraryResults(embedded bool) {
	a := &d.artifacts
	if a.deleted != nil {
		d.deleteReceiptView(*a.deleted)
	}
	switch {
	case a.loading:
		muted("Reading artifacts…")
		return
	case a.err != nil:
		workMessage("The artifact list could not be read", a.err)
		ui.Button("Retry").Style(style.AlignSelf(style.Start)).OnClick(act(d.loadArtifacts))
		return
	case d.route.RecordID != "" && !slices.ContainsFunc(a.items, func(item app.Artifact) bool {
		return item.ID == d.route.RecordID
	}):
		muted("The selected artifact is unavailable in this Project scope.")
		ui.Button("Show available artifacts").Style(style.AlignSelf(style.Start)).Disabled(a.busy).OnClick(act(func() {
			d.selectArtifact("")
		}))
		return
	case len(a.items) == 0:
		if !embedded {
			card().Children(func() {
				cardHeader(icPackage, "No artifacts yet", "Agents and commands add reports, results, traces and fixtures from a Checkout. Open a Project's Runs & artifacts tab for its capture commands.", nil)
				linkButton("Open Projects", icArrowR).Style(style.AlignSelf(style.Start)).OnClick(act(func() { d.navigateRoot(pageProjects) }))
			})
		}
		return
	}
	a.revealSelected()
	shown := a.visible()
	if len(shown) == 0 {
		card().Children(func() {
			muted("No artifacts match the current filters.")
			ui.Button("Clear filters").Style(style.AlignSelf(style.Start)).OnClick(act(func() {
				a.kind, a.state, a.name, a.run = allKinds, allStates, "", ""
				d.route.Filter = ""
			}))
		})
		return
	}
	selected := -1
	for i, item := range shown {
		if item.ID == a.selected {
			selected = i
		}
	}
	if selected < 0 {
		selected = 0
		a.selected = shown[0].ID
	}
	item := shown[selected]
	columns(false, 1.55, 1, func() { // compact keeps list and detail side by side (frame C3)
		stack(sp3, func() {
			card().Style(style.Padding(0), style.Overflow(style.Clip)).Children(func() {
				d.artifactTable(shown[:min(len(shown), a.limit)], selected)
				more := len(shown) - min(len(shown), a.limit)
				listFooter(fmt.Sprintf("%s · newest version first", plural(len(shown), "version", "versions")), func() {
					if more > 0 {
						ui.Button(fmt.Sprintf("Show %d older", more)).OnClick(act(func() { a.limit = len(shown) }))
					}
				})
			})
			d.artifactRun(item)
		})
	}, func() {
		if a.deleting == item.ID {
			d.deleteReview(item)
		} else {
			d.artifactInspector(item)
		}
	})
}

// artifactTable follows frame 15 with a version reference, metadata,
// contents, storage and the page outcome with its reason.
func (d *desktop) artifactTable(shown []app.Artifact, selected int) {
	a := &d.artifacts
	cols := []tcol{{head: "NAME"}, {head: "CONTENTS", width: 76}, {head: "STORAGE", width: 132}, {head: "PAGE", width: 132}}
	if d.compact { // contents join the name line
		cols = []tcol{{head: "NAME"}, {head: "STORAGE", width: 124}, {head: "PAGE", width: 120}}
	}
	table(cols, len(shown), selected, func(r int) string { return shown[r].Name + "@" + shortID(shown[r].ID) },
		func(r int) { d.selectArtifact(shown[r].ID) },
		func(r, col int) {
			item := shown[r]
			if d.compact && col > 0 {
				col++
			}
			switch col {
			case 0:
				ico(kindIcon(item.Kind), 14, tk.Muted).Style(style.NoShrink(true))
				ui.Column().Style(style.Gap(1), style.MinWidth(0), style.Grow(1)).Children(func() {
					ui.Row().Style(style.Gap(0), style.Wrap(true), style.Align(style.Baseline)).Tooltip(item.Name + "@" + item.ID).Children(func() {
						strong(item.Name).Style(style.MinWidth(0)).Multiline(true)
						monoMuted("@" + shortID(item.ID)).Style(style.NoShrink(true))
					})
					meta := []string{item.Kind}
					if item.Run != nil {
						meta = append(meta, runTitle(*item.Run))
						if item.Run.ExitCode != nil && *item.Run.ExitCode != 0 {
							meta = append(meta, "exit "+strconv.Itoa(*item.Run.ExitCode))
						}
					} else {
						meta = append(meta, a.projects[item.ProjectID])
					}
					if d.compact {
						meta = append(meta, artifactSize(item.Tree.Bytes))
					}
					muted(strings.Join(meta, " · ")).Style(style.MinWidth(0)).Multiline(true)
					if !d.compact {
						muted(workTime(item.CreatedAt))
					}
				})
			case 1:
				ui.Column().Style(style.Gap(1)).Children(func() {
					ui.Text(artifactSize(item.Tree.Bytes)).Style(style.FontFeatures("tnum"))
					files := strconv.Itoa(item.Tree.Files) + " files"
					if item.Tree.Files == 1 {
						files = "1 file"
					}
					ui.Text(files).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted))
				})
			case 2:
				chipState(item.State)
				if item.Error != "" {
					ico(icAlert, 12, tk.Conflict).Tooltip(item.Error)
				}
			case 3:
				if item.URL != "" {
					ico(icGlobe, 13, tk.Accent).Style(style.NoShrink(true))
					ui.Text(hostedPageLive).Style(style.FontSize(fsMeta), style.TextColor(tk.Accent))
					return
				}
				icon, why := pageReason(item, d.evidence.store)
				ico(icon, 13, tk.Muted).Style(style.NoShrink(true))
				ui.Column().Style(style.Gap(0), style.MinWidth(0)).Tooltip(artifactPageNote(item, d.evidence.store)).Children(func() {
					ui.Text("No hosted page").Style(style.FontSize(fsMeta), style.TextColor(tk.Muted))
					cut(ui.Text(why).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted))).Style(style.MinWidth(0))
				})
			}
		})
}

// pageReason is the short form of artifactPageNote, for a table cell.
func pageReason(item app.Artifact, store app.ArtifactStoreView) (*ui.SVG, string) {
	switch {
	case item.Kind != "report" && item.Kind != "result":
		return icBan, "kind has none"
	case item.Encrypted:
		return icLock, "encrypted"
	case item.State == "local":
		return icLaptop, "this device only"
	case item.State == "queued":
		return icClock, "not stored yet"
	case store.Configured && (store.Store == nil || store.Store.Site == nil):
		return icBan, "no report site"
	}
	return icAlert, "not on the site"
}

func (d *desktop) runLabelByID(id string) string {
	for _, item := range d.artifacts.items {
		if item.RunID == id && item.Run != nil {
			return runTitle(*item.Run)
		}
	}
	return shortID(id)
}

func runTitle(run app.Run) string {
	if run.Label != "" {
		return run.Label
	}
	if len(run.Command) > 0 {
		return filepath.Base(run.Command[0])
	}
	return shortID(run.ID)
}

// artifactRun is the run that produced the selected version, with a
// cross-link to Runs.
func (d *desktop) artifactRun(item app.Artifact) {
	run := item.Run
	panel(icActivity, "Run", "", func() {
		if run != nil {
			linkButton("Open in Runs", icArrowR).OnClick(act(func() {
				d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsRuns, ProjectID: d.route.ProjectID, RecordID: run.ID})
			}))
		}
	}, func() {
		switch {
		case run == nil && item.RunID != "":
			note("The run is not yet on this device. It arrives with the next sync · " + shortID(item.RunID))
			return
		case run == nil:
			note("Added outside a recorded run.")
			return
		}
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
			strong(runTitle(*run))
			chipRun(run.ExitCode)
			if run.LocalOnly {
				chipLocal()
			}
		})
		cut(mono(strings.Join(run.Command, " "))).Tooltip(strings.Join(run.Command, " "))
		kvGrid([]kvRow{
			{k: "Finished", v: workTime(run.FinishedAt) + runDuration(*run)},
			{k: "Device", v: d.deviceLabel(run.DeviceID, run.Device)},
			{k: "Variant", v: runVariant(run.Variant)},
		})
	})
}

func (d *desktop) deviceLabel(id, name string) string {
	if id == d.data.Device.ID {
		return d.data.Device.Name + " · this device"
	}
	if name != "" {
		return name
	}
	return shortID(id)
}

func (d *desktop) artifactInspector(item app.Artifact) {
	a := &d.artifacts
	card().Children(func() {
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			ico(kindIcon(item.Kind), 16, tk.Muted)
			verLabel(item.Name, item.ID)
			ui.Spacer()
			kindTag(item.Kind)
		})
		ui.Row().Style(style.Gap(sp2), style.Wrap(true)).Children(func() {
			chipState(item.State)
			if item.Encrypted {
				chipEnc()
			}
			if item.URL != "" {
				chipPage()
			}
		})
		if item.Summary != "" {
			body(item.Summary)
		}
		if why := artifactPageNote(item, d.evidence.store); why != "" {
			note(why)
		}
		if item.URL != "" {
			// Who can read the page, with the evidence behind the claim.
			site := d.evidence.site
			check := "never checked on this device"
			if site.State != "" {
				check = site.State + ", " + workTime(site.CheckedAt)
			}
			ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
				muted("Readable by anyone the site's Access policy admits.")
				chip(siteTone(site.State), icShield, "Last site check: "+check)
			})
		}
		if a.actionErr != nil {
			workMessage("The operation did not complete", a.actionErr)
		}
		if a.warning != "" {
			toneNote(toneAttention, "Completed with a warning", a.warning)
		}
		if a.done != "" {
			toneNote(toneOk, "", a.done)
		}
		if item.URL != "" {
			ui.PrimaryButton("Open in browser").Style(style.Width(style.Fill)).Disabled(a.busy).OnClick(act(func() { d.openArtifact(item, false) }))
		}
		if item.Entry != "" || item.Kind == "result" {
			ui.Button("Open local copy").Style(style.Width(style.Fill)).Disabled(a.busy).OnClick(act(func() { d.openArtifact(item, true) }))
		}
		ui.Button("Download to a new folder…").Style(style.Width(style.Fill)).Disabled(a.busy || d.window == nil).OnClick(act(func() { d.pullArtifact(item) }))
		if item.State == "queued" {
			ui.Button("Upload now").Style(style.Width(style.Fill)).Disabled(a.busy).OnClick(act(func() { d.retryUpload(item) }))
		}
		if item.State == "local" {
			linkButton("Review the upload in Uploads", icArrowR).OnClick(act(func() {
				d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsUploads, ProjectID: d.route.ProjectID, RecordID: item.ID})
			}))
		}
		if a.busy {
			muted("Working…")
		}
		rows := []kvRow{
			{k: "Project", v: valueOr(a.projects[item.ProjectID], shortID(item.ProjectID))},
			{k: "Contents", v: fmt.Sprintf("%s · %s", plural(item.Tree.Files, "file", "files"), artifactSize(item.Tree.Bytes))},
			{k: "Created", v: workTime(item.CreatedAt) + " on " + d.deviceLabel(item.DeviceID, item.Device)},
			{k: "Reference", v: item.Name + "@" + shortID(item.ID), mono: true},
		}
		if item.Entry != "" {
			rows = append(rows, kvRow{k: "Entry page", v: item.Entry, mono: true})
		}
		kvGrid(rows)
		if item.URL != "" {
			workDetail("Hosted page", item.URL)
		}
		if item.Error != "" {
			workDetail("Last upload error", item.Error)
		}
		ui.Divider()
		ui.Button("Delete this version…").Disabled(a.busy).Style(style.AlignSelf(style.Start)).OnClick(act(func() {
			a.deleting, a.deleted, a.actionErr, a.done, a.warning = item.ID, nil, nil, "", ""
		}))
	})
}

// artifactPageNote explains, from durable facts only, why a report or
// result has no hosted page. Traces and fixtures are never published.
func artifactPageNote(item app.Artifact, store app.ArtifactStoreView) string {
	switch {
	case item.URL != "":
		return ""
	case item.Kind != "report" && item.Kind != "result":
		return "Traces and fixtures are never published to the report site."
	case item.Encrypted:
		return "Encrypted, so never published to the report site. Open a local copy, which decrypts with the identity from the provider."
	case item.State == "local":
		return "On this device only; other devices and the report site do not have it."
	case item.State == "queued":
		return "Queued. It is published after it is stored, if the site was confirmed private. A failed page write keeps it queued; Upload now retries under the same ID."
	case store.Configured && (store.Store == nil || store.Store.Site == nil):
		return "The store has no report site."
	}
	return "Stored while the site was missing or not confirmed private. A later passing check does not publish it; capture it again to get a page."
}

func (d *desktop) openArtifact(item app.Artifact, local bool) {
	a := &d.artifacts
	if !local && item.URL != "" {
		a.actionErr, a.done, a.warning = nil, "", ""
		if d.window != nil {
			a.actionErr = mygo.Shell.OpenExternal(item.URL)
		}
		return
	}
	a.busy, a.actionErr, a.done, a.warning = true, nil, "", ""
	desktopJob(d, func(ctx context.Context) (app.ArtifactOpenResult, error) {
		return d.core.OpenArtifact(ctx, item.ProjectID, "", item.ID, true)
	}, func(result app.ArtifactOpenResult, err error) {
		a.busy, a.actionErr = false, err
		if err == nil && d.window != nil {
			a.actionErr = mygo.Shell.OpenPath(result.Path)
		}
		if a.actionErr == nil {
			a.done = "Opened a local copy at " + result.Path
		}
	})
}

func (d *desktop) pullArtifact(item app.Artifact) {
	a := &d.artifacts
	window := d.window
	a.busy, a.actionErr, a.done, a.warning = true, nil, "", ""
	desktopJob(d, func(ctx context.Context) (app.ArtifactPullResult, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: "Choose a folder for " + item.Name, Directory: true})
		if err != nil || len(paths) == 0 {
			return app.ArtifactPullResult{}, err
		}
		if !filepath.IsAbs(paths[0]) {
			return app.ArtifactPullResult{}, app.Fail("invalid-path", "select an absolute folder")
		}
		return d.core.PullArtifact(ctx, item.ProjectID, "", item.ID, filepath.Join(paths[0], item.Name))
	}, func(result app.ArtifactPullResult, err error) {
		a.busy, a.actionErr = false, err
		if err == nil && result.Path != "" {
			a.done = fmt.Sprintf("Verified %s and wrote them to %s", plural(result.Files, "file", "files"), result.Path)
		}
	})
}

// retryUpload uploads one queued version by ID; never a bulk local upload.
func (d *desktop) retryUpload(item app.Artifact) {
	a := &d.artifacts
	a.busy, a.actionErr, a.done, a.warning = true, nil, "", ""
	desktopJob(d, func(ctx context.Context) (app.ArtifactPushResult, error) {
		return d.core.PushArtifacts(ctx, item.ProjectID, "", []string{item.ID}, false)
	}, func(result app.ArtifactPushResult, err error) {
		a.busy, a.actionErr = false, err
		if err == nil {
			a.done, a.warning, a.actionErr = pushOutcome(result)
		}
		d.loadArtifacts()
		d.loadEvidence()
	})
}

// pushOutcome words an upload result: storage, hosted page and any
// warning. A failure carries the core's error.
func pushOutcome(result app.ArtifactPushResult) (done, warning string, err error) {
	if len(result.Failed) > 0 {
		return "", "", result.Failed[0].Error
	}
	var parts []string
	for _, s := range result.Stored {
		page := "no hosted page"
		if s.URL != "" {
			page = "hosted page live at " + s.URL
		}
		parts = append(parts, s.Name+"@"+shortID(s.ID)+": stored, "+page)
	}
	return strings.Join(parts, "\n"), strings.Join(result.Warnings, " "), nil
}

func (d *desktop) deleteReview(item app.Artifact) {
	a := &d.artifacts
	effects := []effect{
		{t: toneBlocked, target: "Catalog record", detail: item.Name + "@" + shortID(item.ID) + " is deleted on every device once the deletion syncs."},
	}
	if item.URL != "" {
		effects = append(effects, effect{t: toneBlocked, target: "Hosted page", detail: "Its pages are removed from the report site: " + item.URL})
	} else {
		effects = append(effects, effect{t: toneNeutral, target: "Hosted page", detail: "None to remove."})
	}
	effects = append(effects, effect{t: toneNeutral, target: "Blobs", detail: "Become garbage. ctxferry artifact gc reclaims them after a sync round."})
	previewPanelWith("Delete "+item.Name+"@"+shortID(item.ID), "Cannot be undone", effects, nil, func() {
		if a.actionErr != nil {
			workMessage("The version was not deleted", a.actionErr)
		}
		reviewFooter("Cancel keeps the version and its pages.", "Cancel", "Delete this version", a.busy,
			func() { a.deleting = "" }, func() { d.deleteArtifact(item) })
	}, effectRows)
}

func (d *desktop) deleteArtifact(item app.Artifact) {
	a := &d.artifacts
	a.busy, a.actionErr = true, nil
	desktopJob(d, func(ctx context.Context) (app.ArtifactDeleteResult, error) {
		return d.core.DeleteArtifact(ctx, item.ProjectID, "", item.ID)
	}, func(result app.ArtifactDeleteResult, err error) {
		a.busy = false
		// A deletion can commit before the core reports an error.
		d.reloadArtifactViews()
		if err != nil {
			a.actionErr = err
			return
		}
		a.deleting, a.selected = "", ""
		a.deleted = &deleteReceipt{item: item, warning: result.Warning, at: time.Now()}
		d.route.RecordID = ""
		d.loadEvidence()
	})
}

func (d *desktop) reloadArtifactViews() {
	if d.artifacts.loaded || d.artifacts.loading {
		d.loadArtifacts()
	}
	if d.runs.loaded || d.runs.loading {
		d.loadRuns()
	}
}

// deleteReceiptView reports the catalog deletion and the site cleanup as
// two outcomes. Pages that could not be removed stay reachable until gc.
func (d *desktop) deleteReceiptView(r deleteReceipt) {
	t := toneOk
	if r.warning != "" {
		t = toneAttention
	}
	card().Children(func() {
		receiptOverline(t, "Deleted "+r.at.Local().Format("15:04:05"))
		strong(r.item.Name + "@" + shortID(r.item.ID))
		facts(func() {
			fact("Catalog record", func() { pill(toneOk, "Deleted") }, "Waits for publication like any shared write.")
			switch {
			case r.item.URL == "":
				fact("Hosted page", func() { pill(toneNeutral, "None") }, "The version had no page.")
			case r.warning != "":
				fact("Hosted page", func() { pill(toneAttention, "Not removed") }, r.warning+" The pages stay reachable until a later gc removes them.")
			default:
				fact("Hosted page", func() { pill(toneOk, "Removed") }, "")
			}
			fact("Blobs", func() { pill(toneNeutral, "Garbage") }, "Reclaimed by gc after a sync round.")
		})
		d.commandBlock(desktopCommand(d.core.DataDir, "artifact", "gc", "--dry-run"), r.warning != "")
		muted("gc runs a sync round first, so it stays in the terminal. --dry-run reports totals only; the page status above stays as reported until gc runs.")
		ui.Button("Dismiss").Style(style.AlignSelf(style.Start)).OnClick(act(func() { d.artifacts.deleted = nil }))
	})
}

func artifactStateLabel(state string) string {
	switch state {
	case "stored":
		return "In the store"
	case "queued":
		return "Queued"
	case "local":
		return "This device only"
	}
	return state
}

func artifactSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	scaled := float64(size) / 1024
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if scaled < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", scaled, unit)
		}
		scaled /= 1024
	}
	return fmt.Sprintf("%d B", size)
}

func workTime(raw string) string {
	if stamp, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return stamp.Local().Format("2006-01-02 15:04")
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

func runDuration(run app.Run) string {
	start, err1 := time.Parse(time.RFC3339Nano, run.StartedAt)
	end, err2 := time.Parse(time.RFC3339Nano, run.FinishedAt)
	if err1 != nil || err2 != nil || end.Before(start) {
		return ""
	}
	if end.Sub(start) < time.Second {
		return " · under 1s"
	}
	return " · " + end.Sub(start).Round(time.Second).String()
}

// columns lays out a list and its inspector side by side, or stacked in
// the compact window.
func columns(compact bool, left, right float32, list, inspector func()) {
	if compact {
		stack(sp3, func() {
			inspector()
			list()
		})
		return
	}
	split(left, right, func() {
		stack(sp3, list)
		stack(sp3, inspector)
	})
}

const allRuns = "All runs"

// runPicker filters the Library by the run that produced a version. The
// choice is part of the route, so Run → Library and Back keep it.
func (d *desktop) runPicker(disabled bool) {
	a := &d.artifacts
	choices, ids := []string{allRuns}, map[string]string{allRuns: ""}
	seen := map[string]bool{}
	for _, item := range a.items {
		if item.RunID == "" || seen[item.RunID] {
			continue
		}
		seen[item.RunID] = true
		label := d.runLabelByID(item.RunID) + " · " + shortID(item.RunID)
		choices, ids[label] = append(choices, label), item.RunID
	}
	a.runPick = allRuns
	for label, id := range ids {
		if id == a.run && id != "" {
			a.runPick = label
		}
	}
	if a.run != "" && a.runPick == allRuns { // a run with no version listed here
		label := d.runLabelByID(a.run) + " · " + shortID(a.run)
		choices, ids[label], a.runPick = append(choices, label), a.run, label
	}
	workPicker("Run", &a.runPick, choices, disabled, func() {
		a.run = ids[a.runPick]
		d.route.Filter = a.run
	})
}
