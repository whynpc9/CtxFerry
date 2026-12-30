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

	anyTime = "Any time"
	time24h = "Today"
	time7d  = "Last 7 days"
	time30d = "Last 30 days"

	sortNewest = "Newest"
	sortName   = "Name"
	sortSize   = "Largest"
)

var (
	artifactDateChoices = []string{anyTime, time24h, time7d, time30d}
	artifactSortChoices = []string{sortNewest, sortName, sortSize}
)

var artifactSubtitles = []string{
	"Reports, results, traces and fixtures across subscribed Projects, newest version first.",
	"Recorded runs with their provenance and the artifacts they produced.",
	"Artifacts on this device that have not reached the store.",
	"Where artifact bytes and report pages are kept, and the last privacy check of the site.",
	"Delete old versions of one Project. gc reclaims their blobs Workspace-wide.",
}

func (d *desktop) pendingUploadCounts(projectID string) (queued, local int) {
	items := d.evidence.artifacts.Artifacts
	if len(items) == 0 {
		items = d.artifacts.items
	}
	for _, item := range items {
		if projectID != "" && item.ProjectID != projectID {
			continue
		}
		switch item.State {
		case "queued":
			queued++
		case "local":
			local++
		}
	}
	return queued, local
}

func (d *desktop) artifactsPageScoped(c *ui.Context, size ui.Reader[ui.Size]) {
	r := d.route
	section := min(max(r.Section, 0), len(artifactSections)-1)
	sub := artifactSubtitles[section]
	if d.compact {
		sub = ""
	}
	pageHeader("Artifacts", sub, nil)
	type barKey struct {
		section   int
		projectID string
		busy      bool
		queued    int
		local     int
	}
	ui.DynamicOn(func() barKey {
		d.read(d.sig().other, d.sig().evidence)
		sec := min(max(d.route.Section, 0), len(artifactSections)-1)
		q, l := d.pendingUploadCounts(d.route.ProjectID)
		return barKey{section: sec, projectID: d.route.ProjectID, busy: d.artifactsBusy(), queued: q, local: l}
	}, func(k barKey) {
		render(c, func() {
			d.artifactsTopBar(k.section, k.projectID, k.busy, k.queued, k.local)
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

func (d *desktop) artifactsTopBar(section int, projectID string, busy bool, queued, local int) {
	ui.Row().Style(style.Gap(sp3), style.Align(style.Center), style.Wrap(true)).Children(func() {
		selected := section
		sectionPicker(&selected, "Artifacts section", artifactSections, false, func() {
			d.navigate(desktopRoute{Page: pageArtifacts, Section: selected, ProjectID: projectID})
		})
		if section != artifactsUploads && (queued > 0 || local > 0) {
			ui.Row().Style(style.Gap(sp1+2), style.Align(style.Center)).Children(func() {
				if queued > 0 {
					ui.ButtonBase().Style(style.Cursor(style.CursorPointer)).Label(fmt.Sprintf("Open Uploads: %d queued", queued)).
						Tooltip("Review queued uploads in Uploads").
						OnClick(act(func() {
							d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsUploads, ProjectID: projectID})
						})).Children(func() {
						chip(tonePending, icUpload, fmt.Sprintf("%d queued", queued))
					})
				}
				if local > 0 {
					ui.ButtonBase().Style(style.Cursor(style.CursorPointer)).Label(fmt.Sprintf("Open Uploads: %d local", local)).
						Tooltip("Review device-only artifacts in Uploads").
						OnClick(act(func() {
							d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsUploads, ProjectID: projectID})
						})).Children(func() {
						chip(toneNeutral, icLaptop, fmt.Sprintf("%d local", local))
					})
				}
			})
		}
		ui.Spacer()
		if section != artifactsStore && section != artifactsRetention {
			ui.Row().Style(style.Width(240)).Children(func() {
				d.projectPicker(projectID, true, busy, func(id string) {
					d.navigate(desktopRoute{Page: pageArtifacts, Section: section, ProjectID: id})
				})
			})
		}
	})
}

func (d *desktop) artifactsPage() {
	r := d.route
	section := min(max(r.Section, 0), len(artifactSections)-1)
	sub := artifactSubtitles[section]
	if d.compact {
		sub = ""
	}
	pageHeader("Artifacts", sub, nil)
	q, l := d.pendingUploadCounts(r.ProjectID)
	d.artifactsTopBar(section, r.ProjectID, d.artifactsBusy(), q, l)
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
	dateRange       string
	sortBy          string
	latestOnly      bool
	pinnedOnly      bool
	name            string
	items           []app.Artifact
	projects        map[string]string
	pins            map[string]bool
	pinPrev         map[string]bool
	pinsLoaded      bool
	pinSaving       bool
	pinDirty        bool
	selected        string
	reveal          string // a routed artifact the filters must not hide
	loading, loaded bool
	readID          uint64
	busy            bool
	err, actionErr  error
	done, warning   string
	copied          string
	showRun         bool
	showMoreFilters bool
	showHistory     bool
	showFiles       bool
	showPreview     bool
	limit           int
	deleting        string // artifact ID under delete review
	deleted         *deleteReceipt
	previewID       string
	previewReadID   uint64
	previewLoading  bool
	preview         app.ArtifactCachedContents
}

type deleteReceipt struct {
	item    app.Artifact
	warning string
	at      time.Time
}

func (a *artifactsState) ensureDefaults() {
	if a.kind == "" {
		a.kind = allKinds
	}
	if a.state == "" {
		a.state = allStates
	}
	if a.dateRange == "" {
		a.dateRange = anyTime
	}
	if a.sortBy == "" {
		a.sortBy = sortNewest
	}
	if a.limit <= 0 {
		a.limit = 12
	}
}

// enterLibrary applies a route's scope. A change of Project rereads; a
// change of the run filter or selection keeps the list.
func (d *desktop) enterLibrary(project, run, selected string, refresh bool) {
	a := &d.artifacts
	a.ensureDefaults()
	a.run = run
	if selected != "" {
		a.selected, a.reveal = selected, selected
	}
	if project != a.project || refresh || !a.loaded && !a.loading {
		if project != a.project {
			a.items, a.projects, a.loaded = nil, nil, false
			a.reveal = selected
			a.selected, a.deleting, a.deleted, a.actionErr, a.done, a.warning, a.copied = selected, "", nil, nil, "", "", ""
			a.showHistory, a.showFiles, a.showPreview = false, false, false
			a.previewID, a.preview, a.previewLoading = "", app.ArtifactCachedContents{}, false
		}
		a.project = project
		d.loadArtifacts()
	} else if selected != "" {
		if item, ok := a.findByID(selected); ok {
			d.loadArtifactPreview(item)
		}
	}
}

type artifactsLoadResult struct {
	list app.WorkspaceArtifacts
	pins map[string]bool
}

func (d *desktop) loadArtifacts() {
	a := &d.artifacts
	project := a.project
	a.readID++
	readID := a.readID
	a.loading, a.err = true, nil
	desktopJob(d, func(ctx context.Context) (artifactsLoadResult, error) {
		list, err := d.core.ListWorkspaceArtifacts(ctx, project, app.ArtifactFilter{})
		if err != nil {
			return artifactsLoadResult{}, err
		}
		return artifactsLoadResult{list: list, pins: d.core.ReadPinnedArtifacts()}, nil
	}, func(res artifactsLoadResult, err error) {
		// A result belongs to the scope that started it.
		if a.readID != readID || a.project != project {
			return
		}
		a.loading, a.loaded, a.err = false, true, err
		a.items, a.projects = res.list.Artifacts, res.list.Projects
		if err == nil {
			a.pins, a.pinPrev, a.pinsLoaded = res.pins, clonePinMap(res.pins), true
		}
		slices.SortStableFunc(a.items, func(x, y app.Artifact) int { return strings.Compare(y.CreatedAt, x.CreatedAt) })
		a.revealSelected()
		if shown := a.visible(); len(shown) > 0 {
			sel := shown[0]
			if item, ok := a.findByID(a.selected); ok && slices.ContainsFunc(shown, func(x app.Artifact) bool { return x.ID == item.ID }) {
				sel = item
			} else if a.selected == "" {
				a.selected = sel.ID
			}
			d.loadArtifactPreview(sel)
		}
	})
}

func (a *artifactsState) findByID(id string) (app.Artifact, bool) {
	for _, item := range a.items {
		if item.ID == id {
			return item, true
		}
	}
	return app.Artifact{}, false
}

func (d *desktop) loadArtifactPreview(item app.Artifact) {
	a := &d.artifacts
	if item.ID == "" || d.core.DataDir == "" {
		return
	}
	if a.previewID == item.ID && !a.previewLoading {
		return
	}
	a.previewReadID++
	readID := a.previewReadID
	a.previewID = item.ID
	a.previewLoading = true
	a.preview = app.ArtifactCachedContents{}
	desktopJob(d, func(_ context.Context) (app.ArtifactCachedContents, error) {
		return d.core.ReadCachedArtifactContents(item), nil
	}, func(contents app.ArtifactCachedContents, _ error) {
		if a.previewReadID != readID || a.previewID != item.ID {
			return
		}
		a.previewLoading = false
		a.preview = contents
	})
}

func clonePinMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		if v && k != "" {
			out[k] = true
		}
	}
	return out
}

func (d *desktop) toggleArtifactPin(id string) {
	a := &d.artifacts
	if id == "" || a.busy {
		return
	}
	if !a.pinSaving {
		a.pinPrev = clonePinMap(a.pins)
	}
	next := clonePinMap(a.pins)
	if next[id] {
		delete(next, id)
	} else {
		next[id] = true
	}
	a.pins = next
	a.actionErr = nil
	if d.core.DataDir == "" {
		return
	}
	if a.pinSaving {
		a.pinDirty = true
		return
	}
	d.flushArtifactPins()
}

func (d *desktop) flushArtifactPins() {
	a := &d.artifacts
	a.pinSaving = true
	a.pinDirty = false
	snapshot := clonePinMap(a.pins)
	desktopJob(d, func(_ context.Context) (map[string]bool, error) {
		return d.core.SavePinnedArtifacts(snapshot)
	}, func(saved map[string]bool, err error) {
		a.pinSaving = false
		if a.pinDirty {
			// User toggled again while this save was in flight: serialize
			// the newer desired snapshot next so disk matches UI order.
			d.flushArtifactPins()
			return
		}
		if err != nil {
			a.pins = clonePinMap(a.pinPrev)
			a.actionErr = err
			return
		}
		a.pins, a.pinPrev, a.pinsLoaded = saved, clonePinMap(saved), true
	})
}

func inArtifactDateRange(raw, rangeLabel string, now time.Time) bool {
	if rangeLabel == "" || rangeLabel == anyTime {
		return true
	}
	stamp, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return false
	}
	var cutoff time.Time
	switch rangeLabel {
	case time24h:
		y, m, day := now.Local().Date()
		cutoff = time.Date(y, m, day, 0, 0, 0, 0, now.Local().Location())
	case time7d:
		cutoff = now.Add(-7 * 24 * time.Hour)
	case time30d:
		cutoff = now.Add(-30 * 24 * time.Hour)
	default:
		return true
	}
	return !stamp.Before(cutoff)
}

func (a *artifactsState) matchesQuery(item app.Artifact, q string) bool {
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(item.Name), q) ||
		strings.Contains(strings.ToLower(item.Summary), q) ||
		strings.Contains(strings.ToLower(item.ID), q) ||
		strings.Contains(strings.ToLower(a.projects[item.ProjectID]), q) {
		return true
	}
	if item.Run != nil {
		if strings.Contains(strings.ToLower(item.Run.Label), q) ||
			strings.Contains(strings.ToLower(strings.Join(item.Run.Command, " ")), q) {
			return true
		}
	}
	return false
}

func (a *artifactsState) visible() []app.Artifact {
	return a.visibleAt(time.Now())
}

func (a *artifactsState) visibleAt(now time.Time) []app.Artifact {
	var out []app.Artifact
	q := strings.ToLower(strings.TrimSpace(a.name))
	seenSeries := map[string]bool{}
	for _, item := range a.items {
		if a.kind != "" && a.kind != allKinds && a.kind != item.Kind ||
			a.state != "" && a.state != allStates && a.state != artifactStateLabel(item.State) ||
			a.run != "" && item.RunID != a.run ||
			a.pinnedOnly && !a.pins[item.ID] ||
			!inArtifactDateRange(item.CreatedAt, a.dateRange, now) ||
			!a.matchesQuery(item, q) {
			continue
		}
		if a.latestOnly {
			seriesKey := item.ProjectID + "\x00" + item.Name
			if seenSeries[seriesKey] {
				continue
			}
			seenSeries[seriesKey] = true
		}
		out = append(out, item)
	}
	sortMode := a.sortBy
	if sortMode == "" {
		sortMode = sortNewest
	}
	slices.SortStableFunc(out, func(x, y app.Artifact) int {
		px, py := a.pins[x.ID], a.pins[y.ID]
		if px != py {
			if px {
				return -1
			}
			return 1
		}
		switch sortMode {
		case sortName:
			if c := strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)); c != 0 {
				return c
			}
			return strings.Compare(y.CreatedAt, x.CreatedAt)
		case sortSize:
			if x.Tree.Bytes != y.Tree.Bytes {
				if x.Tree.Bytes > y.Tree.Bytes {
					return -1
				}
				return 1
			}
			return strings.Compare(y.CreatedAt, x.CreatedAt)
		default:
			return strings.Compare(y.CreatedAt, x.CreatedAt)
		}
	})
	return out
}

func (a *artifactsState) seriesVersions(item app.Artifact) []app.Artifact {
	var out []app.Artifact
	for _, x := range a.items {
		if x.ProjectID == item.ProjectID && x.Name == item.Name {
			out = append(out, x)
		}
	}
	return out
}

func (a *artifactsState) seriesCounts() map[string]int {
	counts := make(map[string]int, len(a.items))
	for _, item := range a.items {
		counts[item.ProjectID+"\x00"+item.Name]++
	}
	return counts
}

func (a *artifactsState) pinnedCount() int {
	n := 0
	for _, item := range a.items {
		if a.pins[item.ID] {
			n++
		}
	}
	return n
}

// revealSelected clears the kind, storage, date, pin, latest and name filters
// once the list holds an artifact a route named but they hide, so a link opens
// what it names. The run filter is the route's own and stays.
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
	a.kind, a.state, a.dateRange, a.name, a.latestOnly, a.pinnedOnly = allKinds, allStates, anyTime, "", false, false
}

func (a *artifactsState) filtered() bool {
	return (a.kind != "" && a.kind != allKinds) ||
		(a.state != "" && a.state != allStates) ||
		(a.dateRange != "" && a.dateRange != anyTime) ||
		a.run != "" ||
		a.latestOnly ||
		a.pinnedOnly ||
		strings.TrimSpace(a.name) != ""
}

func (a *artifactsState) clearFilters() {
	a.kind, a.state, a.dateRange, a.name, a.run, a.latestOnly, a.pinnedOnly = allKinds, allStates, anyTime, "", "", false, false
}

// selectArtifact replaces the route's selection; it pushes nothing.
func (d *desktop) selectArtifact(id string) {
	a := &d.artifacts
	if a.busy {
		return
	}
	a.selected, a.showRun, a.deleting, a.actionErr, a.done, a.warning, a.copied = id, false, "", nil, "", "", ""
	a.showHistory, a.showFiles, a.showPreview = false, false, false
	d.route.RecordID = id
	if item, ok := a.findByID(id); ok {
		d.loadArtifactPreview(item)
	}
}

func (d *desktop) libraryViewScoped(c *ui.Context, size ui.Reader[ui.Size], embedded bool) {
	a := &d.artifacts
	a.ensureDefaults()
	// Keep the filter bar (and its search field) mounted while typing in Name
	// so focus, selection and undo stay intact and only the results remake.
	type filterBarKey struct {
		kind       string
		state      string
		run        string
		dateRange  string
		sortBy     string
		latestOnly bool
		pinnedOnly bool
		moreOpen   bool
		pinnedCnt  int
		idle       bool
		runsKey    string
		countsKey  string
	}
	ui.DynamicOn(func() filterBarKey {
		d.read(d.sig().other)
		var rb strings.Builder
		seen := map[string]bool{}
		kindCnt := map[string]int{}
		stateCnt := map[string]int{}
		for _, item := range a.items {
			kindCnt[item.Kind]++
			stateCnt[artifactStateLabel(item.State)]++
			if item.RunID != "" && !seen[item.RunID] {
				seen[item.RunID] = true
				rb.WriteString(item.RunID)
				rb.WriteByte('\n')
			}
		}
		countsKey := fmt.Sprintf("%d:%d,%d,%d,%d:%d,%d,%d",
			len(a.items),
			kindCnt["report"], kindCnt["result"], kindCnt["trace"], kindCnt["fixture"],
			stateCnt["In the store"], stateCnt["Queued"], stateCnt["This device only"],
		)
		return filterBarKey{
			kind:       a.kind,
			state:      a.state,
			run:        a.run,
			dateRange:  a.dateRange,
			sortBy:     a.sortBy,
			latestOnly: a.latestOnly,
			pinnedOnly: a.pinnedOnly,
			moreOpen:   a.showMoreFilters,
			pinnedCnt:  a.pinnedCount(),
			idle:       a.loading || a.busy,
			runsKey:    rb.String(),
			countsKey:  countsKey,
		}
	}, func(_ filterBarKey) {
		render(c, func() {
			d.libraryFilterCard(true)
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
	d.artifacts.ensureDefaults()
	d.libraryFilterCard(false)
	d.libraryResults(embedded)
}

func (a *artifactsState) secondaryFilterCount() int {
	n := 0
	if a.dateRange != "" && a.dateRange != anyTime {
		n++
	}
	if a.sortBy != "" && a.sortBy != sortNewest {
		n++
	}
	if a.latestOnly {
		n++
	}
	if a.pinnedOnly {
		n++
	}
	return n
}

func (d *desktop) libraryFilterCard(scopedSearch bool) {
	a := &d.artifacts
	idle := a.loading || a.busy
	extraActive := a.secondaryFilterCount()
	moreLabel := "More filters"
	if extraActive > 0 {
		moreLabel = fmt.Sprintf("More filters (%d)", extraActive)
	}
	card().Style(style.Padding(sp2+2, sp3), style.Gap(sp2)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(sp2), style.Wrap(true), style.Align(style.Center)).Children(func() {
			d.countedKindPickerInline(idle)
			d.countedStatePickerInline(idle)
			d.runPickerInline(idle)
			ui.Box().Style(style.Grow(1), style.MinWidth(170)).Children(func() {
				if scopedSearch {
					searchFieldOn(&a.name, "artifacts.name", func() { notifySignal(d.sig().artifactsFilter) }).
						Placeholder("Search name, summary, run, or ID…").Style(style.Width(style.Fill)).Label("Filter by name")
				} else {
					searchField(&a.name, "artifacts.name").
						Placeholder("Search name, summary, run, or ID…").Style(style.Width(style.Fill)).Label("Filter by name")
				}
			})
			filterToggle(icFilter, moreLabel, a.showMoreFilters || extraActive > 0, idle, func() {
				a.showMoreFilters = !a.showMoreFilters
			})
		})
		if a.showMoreFilters {
			ui.Row().Style(
				style.Width(style.Fill), style.Gap(sp2+2), style.Wrap(true), style.Align(style.Center),
				style.Padding(sp2, 0, 0, 0), style.BorderColor(tk.Border), style.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					ui.Text("Time").Style(style.TextColor(tk.Muted), style.FontSize(fsMeta))
					ui.Select(bindChoice(&a.dateRange, nil), artifactDateChoices).Style(style.Width(122)).Label("Time range").Disabled(idle)
				})
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					ui.Text("Sort").Style(style.TextColor(tk.Muted), style.FontSize(fsMeta))
					ui.Select(bindChoice(&a.sortBy, nil), artifactSortChoices).Style(style.Width(104)).Label("Sort artifacts").Disabled(idle)
				})
				filterToggle(icLayers, "Latest per name", a.latestOnly, idle, func() {
					a.latestOnly = !a.latestOnly
				})
				pinLabel := "Pinned"
				if n := a.pinnedCount(); n > 0 {
					pinLabel = fmt.Sprintf("Pinned (%d)", n)
				}
				filterToggle(icPin, pinLabel, a.pinnedOnly, idle, func() {
					a.pinnedOnly = !a.pinnedOnly
				})
			})
		}
	})
}

func filterToggle(icon *ui.SVG, label string, active, disabled bool, onClick func()) {
	bg, border, fg := tk.Surface, tk.Border, tk.Muted
	if active {
		bg, border, fg = tk.AccentSoft, tk.Accent, tk.Accent
	}
	ui.ButtonBase().Disabled(disabled).Label(label).Style(
		style.Gap(5), style.Padding(5, 10), style.Radius(radiusControl),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
		style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true),
	).OnClick(act(onClick)).Children(func() {
		ico(icon, 13, fg)
		cut(ui.Text(label).Style(style.FontSize(fsMeta), style.FontWeight(560), style.TextColor(fg)))
	})
}

func (d *desktop) countedKindPickerInline(disabled bool) {
	a := &d.artifacts
	counts := map[string]int{}
	for _, item := range a.items {
		counts[item.Kind]++
	}
	raws := []string{allKinds, "report", "result", "trace", "fixture"}
	choices := make([]string, 0, len(raws))
	toRaw := make(map[string]string, len(raws))
	current := allKinds
	for _, r := range raws {
		label := r
		if len(a.items) > 0 {
			if r == allKinds {
				label = fmt.Sprintf("%s (%d)", r, len(a.items))
			} else if n := counts[r]; n > 0 {
				label = fmt.Sprintf("%s (%d)", r, n)
			}
		}
		choices = append(choices, label)
		toRaw[label] = r
		if a.kind == r {
			current = label
		}
	}
	ui.Select(bindChoice(&current, func() {
		if v, ok := toRaw[current]; ok {
			a.kind = v
		}
	}), choices).Style(style.Width(124)).Label("Kind").Disabled(disabled || len(choices) == 0)
}

func (d *desktop) countedStatePickerInline(disabled bool) {
	a := &d.artifacts
	counts := map[string]int{}
	for _, item := range a.items {
		counts[artifactStateLabel(item.State)]++
	}
	raws := []string{allStates, "In the store", "Queued", "This device only"}
	choices := make([]string, 0, len(raws))
	toRaw := make(map[string]string, len(raws))
	current := allStates
	for _, r := range raws {
		label := r
		if len(a.items) > 0 {
			if r == allStates {
				label = fmt.Sprintf("%s (%d)", r, len(a.items))
			} else if n := counts[r]; n > 0 {
				label = fmt.Sprintf("%s (%d)", r, n)
			}
		}
		choices = append(choices, label)
		toRaw[label] = r
		if a.state == r {
			current = label
		}
	}
	ui.Select(bindChoice(&current, func() {
		if v, ok := toRaw[current]; ok {
			a.state = v
		}
	}), choices).Style(style.Width(134)).Label("Storage").Disabled(disabled || len(choices) == 0)
}

func sortFooterLabel(sortBy string) string {
	switch sortBy {
	case sortName:
		return "sorted by name"
	case sortSize:
		return "largest first"
	default:
		return "newest version first"
	}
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
				a.clearFilters()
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
	columns(false, 1.72, 1, func() { // compact keeps list and detail side by side (frame C3)
		stack(sp3, func() {
			card().Style(style.Padding(0), style.Overflow(style.Clip)).Children(func() {
				d.artifactTable(shown[:min(len(shown), a.limit)], selected)
				more := len(shown) - min(len(shown), a.limit)
				footerText := fmt.Sprintf("%s · %s", plural(len(shown), "version", "versions"), sortFooterLabel(a.sortBy))
				listFooter(footerText, func() {
					if a.filtered() {
						muted(fmt.Sprintf("of %d total", len(a.items)))
						linkButton("Clear filters", icX).OnClick(act(func() {
							a.clearFilters()
							d.route.Filter = ""
						}))
					}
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

// artifactTable follows frame 15 with a version reference, tinted kind badge,
// relative timestamp, contents, storage and the page outcome with its reason.
func (d *desktop) artifactTable(shown []app.Artifact, selected int) {
	a := &d.artifacts
	seriesCnt := a.seriesCounts()
	cols := []tcol{{head: "NAME"}, {head: "CONTENTS", width: 74}, {head: "STORAGE", width: 124}, {head: "PAGE", width: 122}}
	if d.compact { // contents join the name line
		cols = []tcol{{head: "NAME"}, {head: "STORAGE", width: 124}, {head: "PAGE", width: 118}}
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
				kindBadge(item.Kind, 24, 13)
				ui.Column().Style(style.Gap(1), style.MinWidth(0), style.Grow(1)).Children(func() {
					ui.Row().Style(style.Gap(0), style.Wrap(true), style.Align(style.Baseline), style.MinWidth(0)).Tooltip(item.Name + "@" + item.ID + "\n" + workTime(item.CreatedAt)).Children(func() {
						if a.pins[item.ID] {
							ico(icPin, 11, tk.Accent).Style(style.NoShrink(true), style.Margin(0, 4, 0, 0)).Tooltip("Pinned on this device")
						}
						strong(item.Name).Style(style.MinWidth(0)).Multiline(true)
						monoMuted("@" + shortID(item.ID)).Style(style.NoShrink(true))
					})
					meta := []string{item.Kind}
					if item.Run != nil {
						meta = append(meta, runTitle(*item.Run))
						if item.Run.ExitCode != nil && *item.Run.ExitCode != 0 {
							meta = append(meta, "exit "+strconv.Itoa(*item.Run.ExitCode))
						}
					} else if slug := a.projects[item.ProjectID]; slug != "" {
						meta = append(meta, slug)
					}
					if n := seriesCnt[item.ProjectID+"\x00"+item.Name]; n > 1 {
						meta = append(meta, fmt.Sprintf("%d versions", n))
					}
					if d.compact {
						meta = append(meta, artifactSize(item.Tree.Bytes))
					}
					meta = append(meta, relativeTime(item.CreatedAt))
					muted(strings.Join(meta, " · ")).Style(style.MinWidth(0)).Multiline(true).Tooltip(workTime(item.CreatedAt))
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

func (d *desktop) copyArtifactText(text, notice string) {
	mygo.Clipboard.WriteText(text)
	d.artifacts.copied = notice
}

func (d *desktop) artifactInspector(item app.Artifact) {
	a := &d.artifacts
	pinned := a.pins[item.ID]
	versions := a.seriesVersions(item)
	card().Children(func() {
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			kindBadge(item.Kind, 28, 15)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				cut(ui.Text(item.Name).Style(style.FontSize(fsSection), style.FontWeight(650))).Tooltip(item.Name + "@" + item.ID)
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					subtle(item.Kind + " · " + valueOr(a.projects[item.ProjectID], shortID(item.ProjectID)))
					idChip(item.ID)
				})
			})
			pinBg, pinBorder, pinFg := tk.Surface, tk.Border, tk.Muted
			pinLabel := "Pin on this device"
			if pinned {
				pinBg, pinBorder, pinFg = tk.AccentSoft, tk.Accent, tk.Accent
				pinLabel = "Unpin"
			}
			ui.ButtonBase().Disabled(a.busy).Label(pinLabel).Tooltip(pinLabel).Style(
				style.Width(28), style.Height(28), style.Radius(radiusControl),
				style.Background(pinBg), style.BorderWidth(1), style.BorderColor(pinBorder),
				style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true),
			).OnClick(act(func() { d.toggleArtifactPin(item.ID) })).Children(func() {
				ico(icPin, 14, pinFg)
			})
		})
		ui.Row().Style(style.Gap(sp2), style.Wrap(true)).Children(func() {
			chipState(item.State)
			if item.Encrypted {
				chipEnc()
			}
			if item.URL != "" {
				chipPage()
			}
			if item.Run != nil && item.Run.ExitCode != nil && *item.Run.ExitCode != 0 {
				chipRun(item.Run.ExitCode)
			}
		})
		if item.Summary != "" {
			body(item.Summary)
		}
		if why := artifactPageNote(item, d.evidence.store); why != "" {
			note(why)
		}
		if item.URL != "" {
			site := d.evidence.site
			check := "never checked on this device"
			if site.State != "" {
				check = site.State + ", " + workTime(site.CheckedAt)
			}
			ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
				muted("Readable by Cloudflare and anyone the site's Access policy admits.")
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
		// Compact action cluster: primary full-width, secondary pair side-by-side.
		openableLocal := item.Entry != "" || item.Kind == "result"
		ui.Column().Style(style.Gap(sp2), style.Width(style.Fill)).Children(func() {
			if item.URL != "" {
				iconButton(icExternal, "Open in browser", true).Style(style.Width(style.Fill)).Disabled(a.busy).
					OnClick(act(func() { d.openArtifact(item, false) }))
				ui.Row().Style(style.Gap(sp2), style.Width(style.Fill)).Children(func() {
					if openableLocal {
						iconButton(icFolderOp, "Local copy", false).Label("Open local copy").Tooltip("Open a rendered local copy").
							Style(style.Grow(1), style.Basis(0)).Disabled(a.busy).
							OnClick(act(func() { d.openArtifact(item, true) }))
					}
					iconButton(icDownload, "Download…", false).Label("Download to a new folder…").Tooltip("Download verified files to a new folder").
						Style(style.Grow(1), style.Basis(0)).Disabled(a.busy || d.window == nil).
						OnClick(act(func() { d.pullArtifact(item) }))
				})
			} else if openableLocal {
				iconButton(icFolderOp, "Open local copy", true).Style(style.Width(style.Fill)).Disabled(a.busy).
					OnClick(act(func() { d.openArtifact(item, true) }))
				iconButton(icDownload, "Download to a new folder…", false).Style(style.Width(style.Fill)).Disabled(a.busy || d.window == nil).
					OnClick(act(func() { d.pullArtifact(item) }))
			} else {
				iconButton(icDownload, "Download to a new folder…", false).Style(style.Width(style.Fill)).Disabled(a.busy || d.window == nil).
					OnClick(act(func() { d.pullArtifact(item) }))
			}
			ui.Row().Style(style.Gap(sp3), style.Align(style.Center), style.Wrap(true)).Children(func() {
				if item.URL != "" {
					quietButton(icCopy, "Copy URL").Tooltip("Copy hosted page URL").OnClick(act(func() {
						d.copyArtifactText(item.URL, "Copied URL")
					}))
				}
				quietButton(icLink, "Copy ref").Tooltip("Copy " + ver(item.Name, item.ID)).OnClick(act(func() {
					d.copyArtifactText(ver(item.Name, item.ID), "Copied "+ver(item.Name, item.ID))
				}))
				if a.copied != "" {
					ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
						ico(icCheck, 12, tk.Ok)
						ui.Text(a.copied).Style(style.FontSize(fsMeta), style.TextColor(tk.Ok))
					})
				}
			})
		})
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
			{k: "Contents", v: fmt.Sprintf("%s · %s", plural(item.Tree.Files, "file", "files"), artifactSize(item.Tree.Bytes))},
			{k: "Created", v: workTime(item.CreatedAt) + " · " + d.deviceLabel(item.DeviceID, item.Device)},
			{k: "Reference", v: item.Name + "@" + shortID(item.ID), mono: true},
		}
		if item.Entry != "" {
			rows = append(rows, kvRow{k: "Entry page", v: item.Entry, mono: true})
		}
		if len(versions) > 1 {
			pos := slices.IndexFunc(versions, func(v app.Artifact) bool { return v.ID == item.ID })
			verText := fmt.Sprintf("Version %d of %d", pos+1, len(versions))
			if pos == 0 {
				verText = fmt.Sprintf("Newest of %d", len(versions))
			}
			rows = append(rows, kvRow{
				k: "Versions",
				fn: func() {
					body(verText)
					toggleLabel := "History"
					if a.showHistory {
						toggleLabel = "Hide history"
					}
					linkButton(toggleLabel, icHistory).OnClick(act(func() { a.showHistory = !a.showHistory }))
				},
			})
		}
		compactKVGrid(rows)
		if a.showHistory && len(versions) > 1 {
			d.versionHistoryWell(versions, item.ID)
		}
		d.cachedContentsSection(item)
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

func compactKVGrid(rows []kvRow) ui.Element {
	return ui.Box().Style(style.Columns(style.Tracks(style.Fixed(86), style.Fr(1))), style.GapX(sp3), style.GapY(sp2)).Children(func() {
		for _, r := range rows {
			ui.Text(r.k).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted), style.Padding(1, 0, 0, 0))
			switch {
			case r.fn != nil:
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(r.fn)
			case r.mono:
				mono(r.v)
			default:
				body(r.v)
			}
		}
	})
}

func (d *desktop) versionHistoryWell(versions []app.Artifact, currentID string) {
	well().Children(func() {
		overline("VERSION HISTORY")
		for i, v := range versions {
			v := v
			isCurrent := v.ID == currentID
			bg := style.Transparent
			if isCurrent {
				bg = tk.AccentSoft
			}
			ui.Row().Key(v.ID).Style(
				style.Gap(sp2), style.Padding(4, 6), style.Radius(radiusControl),
				style.Background(bg), style.Align(style.Center), style.Cursor(style.CursorPointer),
			).Label("Select version " + ver(v.Name, v.ID)).OnClick(act(func() {
				if !isCurrent {
					d.selectArtifact(v.ID)
					d.artifacts.showHistory = true
				}
			})).Children(func() {
				mono("@" + shortID(v.ID)).Style(style.NoShrink(true))
				if i == 0 {
					tag("latest")
				}
				muted(relativeTime(v.CreatedAt)).Tooltip(workTime(v.CreatedAt))
				ui.Spacer()
				chipState(v.State)
			})
		}
	})
}

func (d *desktop) cachedContentsSection(item app.Artifact) {
	a := &d.artifacts
	if a.previewID != item.ID || a.previewLoading {
		return
	}
	if !a.preview.Cached {
		muted("Manifest not cached on this device · Download or open local copy to fetch.")
		return
	}
	total := len(a.preview.Files)
	cachedCount := 0
	for _, f := range a.preview.Files {
		if f.Cached {
			cachedCount++
		}
	}
	ui.Column().Style(style.Gap(sp2)).Children(func() {
		ui.Row().Style(style.Gap(sp3), style.Align(style.Center), style.Wrap(true)).Children(func() {
			filesLabel := fmt.Sprintf("Files (%d)", total)
			if cachedCount < total {
				filesLabel = fmt.Sprintf("Files (%d/%d cached)", cachedCount, total)
			}
			if a.showFiles {
				filesLabel = "Hide " + strings.ToLower(filesLabel[:1]) + filesLabel[1:]
			}
			quietButton(icFolder, filesLabel).OnClick(act(func() { a.showFiles = !a.showFiles }))
			if a.preview.PreviewText != "" {
				prevLabel := "Preview " + filepath.Base(a.preview.PreviewPath)
				if a.showPreview {
					prevLabel = "Hide preview"
				}
				quietButton(icEye, prevLabel).OnClick(act(func() { a.showPreview = !a.showPreview }))
			}
		})
		if a.showFiles && total > 0 {
			well().Children(func() {
				head := fmt.Sprintf("BUNDLE FILES · ALL %d CACHED", total)
				if cachedCount < total {
					head = fmt.Sprintf("BUNDLE FILES · %d OF %d CACHED", cachedCount, total)
				}
				overline(head)
				limit := min(total, 10)
				for _, f := range a.preview.Files[:limit] {
					ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
						cut(mono(f.Path)).Style(style.Grow(1), style.MinWidth(0)).Tooltip(f.Path)
						if !f.Cached {
							tag("not cached")
						}
						subtle(artifactSize(f.Size)).Style(style.NoShrink(true))
					})
				}
				if total > limit {
					muted(fmt.Sprintf("…and %d more files", total-limit))
				}
			})
		}
		if a.showPreview && a.preview.PreviewText != "" {
			well().Children(func() {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					overline("PREVIEW · " + strings.ToUpper(a.preview.PreviewPath))
					ui.Spacer()
					if a.preview.PreviewTruncated {
						subtle("first 16 KiB")
					}
				})
				ui.ScrollView().Style(style.Height(168), style.Width(style.Fill)).Label("Cached file preview").Children(func() {
					mono(a.preview.PreviewText).Style(style.LineHeight(1.45)).Multiline(true).Selectable()
				})
			})
		}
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

func relativeTime(raw string) string {
	return relativeTimeAt(raw, time.Now())
}

func relativeTimeAt(raw string, now time.Time) string {
	stamp, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	diff := now.Sub(stamp)
	if diff < 0 {
		diff = -diff
	}
	switch {
	case diff < time.Minute:
		return "just now"
	case diff < time.Hour:
		return fmt.Sprintf("%dm ago", int(diff/time.Minute))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(diff/time.Hour))
	case diff < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(diff/(24*time.Hour)))
	case stamp.Local().Year() == now.Local().Year():
		return stamp.Local().Format("2 Jan")
	default:
		return stamp.Local().Format("2006-01-02")
	}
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
func (d *desktop) runPickerInline(disabled bool) {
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
	ui.Select(bindChoice(&a.runPick, func() {
		a.run = ids[a.runPick]
		d.route.Filter = a.run
	}), choices).Style(style.Width(130)).Label("Run").Disabled(disabled || len(choices) == 0)
}
