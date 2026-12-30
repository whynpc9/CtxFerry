package main

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type queueFilter int

const (
	queueAll queueFilter = iota
	queueConflicts
	queueBlocked
	queuePending
)

const (
	syncRepositoryTab = iota
	syncQueueTab
	syncBackupTab
)

type syncPageState struct {
	tab           int
	filter        int
	selected      int
	returnRoute   desktopRoute
	restoreRecord string
	scroll        *ui.ScrollState

	checking   bool
	remote     remoteObservation
	remoteErr  bool
	browserErr bool

	previewing   bool
	firstPreview app.SyncResult
	previewErr   string

	backupPath       string
	includeLocal     bool
	backupReview     bool
	backupAck        bool
	backingUp        bool
	backup           app.WorkspaceBackupResult
	backupAt         time.Time
	backupSourceRead time.Time
	backupErr        string
}

type remoteObservation struct {
	config app.SyncConfig
	check  app.SyncCheck
	at     time.Time
}

func (s *syncPageState) setFilter(filter queueFilter) {
	if s.filter != int(filter) {
		s.filter = int(filter)
		s.selected = 0
	}
}

func (d *desktop) syncPage() {
	state := &d.syncState
	pageHeader("Sync", "Repository evidence, local publication state and recovery.", func() { d.syncSummary() })
	if d.data.SyncErr != nil {
		banner(toneBlocked, "Local sync records are unavailable", "Run ctxferry doctor, then Refresh. Other local Project data remains available.", nil)
	} else if message := syncProblem(d.data.LastOutcome); message != "" {
		banner(toneAttention, "Repository attention", message, nil)
	}
	queueLabel := "Queue"
	if d.data.SyncErr == nil {
		queueLabel = fmt.Sprintf("Queue · %d", len(d.data.Queue))
	}
	// Each tab opens at its top: the tabs share one scroll state.
	ui.Tabs(bindChoice(&state.tab, func() { state.scroll = nil }), "Repository", queueLabel, "Backup").Label("Sync sections")
	switch state.tab {
	case syncQueueTab:
		if d.data.SyncErr == nil {
			d.queue()
		}
	case syncBackupTab:
		d.backupPage()
	default:
		d.repository()
	}
}

func (d *desktop) queue() {
	state := &d.syncState
	ui.Row().Style(style.Width(style.Fill), style.Gap(sp2), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
			section("Publication queue")
			muted("Waiting means pending with neither a conflict nor a blocked-only flag. Each stable record ID appears once.")
		})
		// A new filter chooses its first record, not the row at the old index.
		ui.Segmented(bindChoice(&state.filter, func() { state.selected = 0 }), "All", "Conflicts", "Blocked", "Waiting").Key("queue-filter").Label("Queue filter")
	})
	if d.route.ProjectID != "" {
		name := d.route.ProjectID
		for _, row := range d.data.Queue {
			if row.ProjectID == d.route.ProjectID {
				name = row.Project
				break
			}
		}
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			scopeBar([]scopeItem{{label: "Project", value: name, id: d.route.ProjectID, icon: icFolder}}, nil).Style(style.Grow(1))
			ui.Button("Clear Project filter").OnClick(act(func() {
				d.route.ProjectID = ""
				state.selected = 0
			}))
		})
	}
	rows := d.filteredQueue()
	restore := state.restoreRecord
	state.restoreRecord = ""
	if len(rows) == 0 {
		card().Children(func() {
			cardHeader(icInbox, "No records in this view", "", nil)
			switch {
			case len(d.data.Queue) == 0:
				muted("The Workspace queue is empty: there are no waiting, conflicted or blocked records.")
			case state.filter == int(queueConflicts):
				muted("No active conflicts match this filter. The last resolution receipt remains separate from publication evidence.")
			default:
				muted("No records match this filter. Choose All to inspect the complete local queue.")
			}
			if state.filter != int(queueAll) {
				ui.Button("Show all records").Style(style.AlignSelf(style.Start)).OnClick(act(func() { state.setFilter(queueAll) }))
			}
		})
		return
	}
	if restore != "" {
		for i, row := range rows {
			if row.ID == restore {
				state.selected = i
				break
			}
		}
	}
	managementColumns(func() {
		card().Style(style.Padding(0), style.Overflow(style.Clip)).Children(func() {
			columns := []ui.TableColumn{{Title: "Record"}, {Title: "Project", Width: 130}, {Title: "State", Width: 92}}
			key := func(r app.DesktopQueueRecord) string { return r.ID }
			table := ui.Table(rows, key, columns, func(r app.DesktopQueueRecord, col int) {
				ui.Text([]string{recordName(r), valueOr(r.Project, "—"), recordState(r)}[col]).Style(style.NoWrap(true))
			}).Select(bindIndex(&state.selected, rows, key, nil)).RowHeight(34).RowLabel(recordName).
				Label("Sync record queue")
			table.Key("sync-queue").Style(style.Grow(1), style.Height(tableHeight(len(rows))))
			if restore != "" {
				table.AutoFocus()
			}
			listFooter(fmt.Sprintf("Showing %d of %d · stable record IDs", len(rows), len(rows)), nil)
		})
	}, func() {
		if state.selected < 0 || state.selected >= len(rows) {
			card().Children(func() { muted("Select a record to inspect its local evidence.") })
			return
		}
		d.queueInspector(rows[state.selected])
	})
}

func (d *desktop) filteredQueue() []app.DesktopQueueRecord {
	var rows []app.DesktopQueueRecord
	for _, r := range d.data.Queue {
		if d.route.ProjectID != "" && r.ProjectID != d.route.ProjectID {
			continue
		}
		switch queueFilter(d.syncState.filter) {
		case queuePending:
			if !r.Waiting() {
				continue
			}
		case queueConflicts:
			if !r.Conflict {
				continue
			}
		case queueBlocked:
			if !r.Blocked || r.Conflict {
				continue
			}
		}
		rows = append(rows, r)
	}
	return rows
}

func (d *desktop) queueInspector(r app.DesktopQueueRecord) {
	t := tonePending
	if r.Conflict {
		t = toneConflict
	} else if r.Blocked {
		t = toneBlocked
	}
	card().Children(func() {
		cardHeader(t.icon(), recordName(r), valueOr(r.Kind, "Shared record"), func() { pill(t, recordState(r)) })
		fields := []kvRow{
			{k: "Record ID", v: r.ID, mono: true},
			{k: "Project", v: valueOr(r.Project, "Unknown or unavailable locally")},
			{k: "Project ID", v: valueOr(r.ProjectID, "—"), mono: true},
		}
		if r.Revision != "" {
			fields = append(fields, kvRow{k: "Local revision", v: r.Revision, mono: true})
		}
		kvGrid(fields)
		if r.Revision != "" && r.Revision == d.resolvedRevision {
			pill(tonePending, "New local revision · waiting")
		}
		if r.Blocked {
			for _, blocked := range d.data.Sync.Blocked {
				if blocked.ID == r.ID {
					detail("Blocking reason", blocked.Reason)
				}
			}
		}
		if r.Waiting() {
			evidenceList(evidence{
				written: "Saved locally", writtenDetail: valueOr(r.Revision, "Revision evidence unavailable"),
				read: "Read " + d.data.ReadAt.Local().Format("15:04:05"), readDetail: "Still in Waiting after the latest local reread",
				published: "Not yet", pubDetail: valueOr(d.waitingHold(), "Queued for the running service"), pubTone: tonePending,
			})
			d.commandBlock(desktopCommand(d.core.DataDir, "sync"), false)
			d.afterRun("After sync finishes, Refresh rereads the confirmed commit, journal and queue.")
		}
		if r.Conflict {
			ui.PrimaryButton("Open comparison").OnClick(act(func() {
				d.navigate(desktopRoute{Page: pageConflict, ProjectID: r.ProjectID, RecordID: r.ID})
			}))
		} else if r.Blocked {
			d.commandBlock(desktopCommand(d.core.DataDir, "sync", "status"), true)
			muted("Repair the named definition or dependency in the CLI, run sync, then Refresh to see whether this record can publish.")
			if r.ProjectID != "" {
				ui.Button("Open Project").Style(style.AlignSelf(style.Start)).OnClick(act(func() {
					d.navigate(desktopRoute{Page: pageProjects, ProjectID: r.ProjectID})
				}))
			}
		}
	})
}

func tableHeight(rows int) float32 { return float32(min(rows, 8)*35 + 35) }

func recordName(r app.DesktopQueueRecord) string { return valueOr(r.Title, r.ID) }
func recordState(r app.DesktopQueueRecord) string {
	switch {
	case r.Conflict:
		return "Conflict"
	case r.Blocked:
		return "Blocked"
	default:
		return "Waiting"
	}
}

func syncState(state string) string {
	return valueOr(map[string]string{
		"enabled": "Waiting for first publication", "pending": "Local changes waiting", "synced": "Confirmed version available",
		"conflict": "Unresolved conflicts", "offline": "Remote unavailable during the last sync", "auth-required": "Authentication required",
		"unlock-required": "Credential helper unlock required", "history-rewritten": "Remote history rewritten",
		"incomplete": "Sync data incomplete", "unsupported-schema": "Remote format unsupported",
		"privacy-unconfirmed": "Repository privacy unconfirmed", "missing-branch": "Remote branch missing",
	}[state], "Local sync records")
}

func syncProblem(outcome string) string {
	return map[string]string{
		"offline":             "The remote was unreachable during the last sync. Local records and the last confirmed version remain inspectable.",
		"auth-required":       "The last sync requires Git or GitHub authentication. Update the local login, then check the remote again.",
		"unlock-required":     "The last sync requires an unlocked local credential helper or SSH agent.",
		"history-rewritten":   "Remote history was rewritten and safe synchronization is paused. Run ctxferry sync status for recovery.",
		"incomplete":          "The last sync found incomplete remote data. Check the remote and compare retained local records.",
		"unsupported-schema":  "The remote uses a format this version cannot read. Update CtxFerry.",
		"privacy-unconfirmed": "The remote could not be confirmed private. Review the repository before any publication.",
		"missing-branch":      "The configured remote branch was not found during the last sync.",
	}[outcome]
}

func (d *desktop) repository() {
	s := d.data.Sync
	if d.data.SyncErr != nil {
		return
	}
	if d.publicationUnknown() {
		d.publicationRecovery()
	}
	switch {
	case s.Config == nil:
		card().Children(func() {
			cardHeader(icCloudOff, "No private repository configured", "Local work is fully available without a remote.", nil)
			kvGrid([]kvRow{{k: "Remote", v: "Not configured"}, {k: "Confirmed commit", v: "None"}, {k: "Sync service", v: d.serviceLabel()}})
		})
		d.recoveryCommand("Connect a private repository", "Replace the example with a dedicated private GitHub repository. Privacy must be verified before publication.", desktopCommand(d.core.DataDir, "sync", "enable", "--remote", "git@github.com:OWNER/REPO.git"))
	case s.Head == "" || d.publicationUnknown():
		d.repositoryEvidence()
		if !d.publicationUnknown() {
			d.firstPublication()
		}
	default:
		split(1, 1, func() {
			stack(sp3, func() {
				d.repositoryEvidence()
				d.routineSync()
			})
			d.autoSyncPanel()
		})
	}
}

func (d *desktop) repositoryEvidence() {
	s, state := d.data.Sync, &d.syncState
	panel(icDatabase, "Sync repository", syncState(s.State), nil, func() {
		rows := []kvRow{
			{k: "Remote", v: s.Config.Remote, mono: true},
			{k: "Branch", v: s.Config.Branch, mono: true},
			{k: "Confirmed head", v: valueOr(s.Head, "No confirmed publication"), mono: true},
			{k: "Last successful sync", v: timeLabel(s.LastSuccessAt)},
			{k: "History size", v: d.historyLabel()},
		}
		if s.Head == "" || d.publicationUnknown() {
			rows = append(rows, kvRow{k: "Auto-sync", fn: func() { pill(d.autoSyncStatus()) }},
				kvRow{k: "OS sync service", v: d.serviceLabel()})
		}
		kvGrid(rows)
		note("Only artifact records sync through Git. The artifact store holds the files.")
		ui.Row().Style(style.Gap(sp2), style.Wrap(true)).Children(func() {
			ui.Button("Check remote").Disabled(d.err != nil || d.loading || state.checking).OnClick(act(d.remoteButton))
			ui.Button("Open in browser").Disabled(d.err != nil || d.loading).OnClick(act(func() {
				state.browserErr = mygo.Shell.OpenExternal(d.data.RepositoryURL) != nil
			}))
			if state.browserErr {
				muted("The system browser could not be opened.")
			}
		})
		d.remoteStatus()
	})
	if h := s.History; h != nil && h.Warning != "" {
		banner(toneAttention, "History size warning", "Git history is large. Previously published plaintext remains in history.", nil)
	}
}

// Auto is a local trigger preference. Neither it nor the OS service proves
// that a driver is running or a particular edit has reached the remote.
func (d *desktop) autoSyncStatus() (tone, string) {
	s := d.data.Sync
	switch {
	case d.data.SyncErr != nil || s.Config == nil:
		return toneUnknown, "Unavailable"
	case s.Auto == "off":
		return toneNeutral, "Off"
	case s.Auto != "on":
		return toneUnknown, "Unknown"
	case s.Head == "":
		return tonePending, "Awaiting publication"
	case s.Paused:
		return toneAttention, "On · paused"
	case d.publicationUnknown():
		return toneAttention, "On · check push"
	}
	return toneOk, "On"
}

func (d *desktop) autoSyncPanel() {
	root, s := d.core.DataDir, d.data.Sync
	panel(icSync, "Auto-sync", "This device only", func() { pill(d.autoSyncStatus()) }, func() {
		body("When on, shared CLI edits start a background sync. Managed hooks wait up to 3 seconds to refresh stale context.")
		note("Desktop edits stay queued until a sync runs. Plain context inject and Refresh read local data only.")
		if d.loading || d.err != nil {
			muted("Refresh the local view to check the setting.")
		} else {
			if s.Paused || s.Auto != "on" && s.Auto != "off" {
				strong("Check sync status")
				d.commandBlock(desktopCommand(root, "sync", "status"), true)
			}
			if s.Auto == "on" {
				strong("Turn off automatic triggers")
				d.commandBlock(desktopCommand(root, "sync", "auto", "off"), false)
			} else if s.Auto == "off" && !s.Paused {
				strong("Turn on automatic triggers")
				d.commandBlock(desktopCommand(root, "sync", "auto", "on"), true)
			}
		}
		ui.Divider()
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			strong("OS sync service").Style(style.Grow(1))
			pill(d.serviceTone(), d.serviceLabel())
		})
		muted("The service polls independently. Turning off auto-sync leaves the service unchanged.")
		if status := d.data.BackgroundSync.Status; (status == "running" || status == "installed") && !d.loading && d.err == nil {
			strong("Remove the service separately")
			d.commandBlock(desktopCommand(root, "sync", "uninstall-service"), false)
		}
		d.afterRun("Refresh after changing either setting.")
	})
}

func (d *desktop) historyLabel() string {
	if d.data.Sync.History == nil {
		return "Not measured"
	}
	return historySize(d.data.Sync.History.RawBytes)
}

func (d *desktop) firstPublication() {
	state := &d.syncState
	check := d.currentRemoteCheck()
	verified := check != nil && check.GitReachable && check.Privacy == "private"
	card().Children(func() {
		cardHeader(icUpload, "Review first publication", "A preview describes possible effects; only sync init publishes.", nil)
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			stepNumber("1", map[bool]tone{true: toneOk, false: toneUnknown}[verified])
			body("Check that the remote is reachable and private.").Style(style.Grow(1))
			if !verified {
				muted("Use Check remote above first")
			}
		})
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			stepNumber("2", toneUnknown)
			body("Generate and inspect the actual export manifest.").Style(style.Grow(1))
			ui.Button("Review export…").Disabled(!verified || state.previewing || d.err != nil).OnClick(act(d.reviewFirstPublication))
		})
		if state.previewing {
			muted("Building the local export preview…")
		}
		if state.previewErr != "" {
			banner(toneBlocked, "Preview failed", state.previewErr, nil)
		}
		if state.firstPreview.PreviewID != "" {
			preview := state.firstPreview
			previewBadge()
			detail("Preview ID", preview.PreviewID)
			detail("Files", plural(len(preview.Files), "export file", "export files")+" with paths, sizes and SHA-256 digests")
			ui.ScrollView().Style(style.Height(132), style.Width(style.Fill)).Children(func() {
				ui.Column().Style(style.Gap(sp2)).Children(func() {
					for _, file := range preview.Files {
						ui.Row().Style(style.Gap(sp2), style.Align(style.Start)).Children(func() {
							mono(file.Path).Style(style.Width(220), style.NoShrink(true))
							muted(fmt.Sprintf("%d B", file.Bytes)).Style(style.Width(76), style.NoShrink(true))
							monoMuted(file.SHA256).Style(style.Grow(1)).Selectable()
						})
					}
				})
			})
			banner(toneAttention, "Plaintext review is separate", "Inspect original shared documents and artifact payloads for pasted secrets. A manifest hash does not make sensitive content safe to publish.", nil)
			strong("Creates " + d.data.Sync.Config.Branch + " only if absent. Pushed history cannot be recalled.")
			d.commandBlock(desktopCommand(d.core.DataDir, "sync", "init", "--preview", preview.PreviewID), true)
			d.afterRun("After it finishes, Refresh rereads the confirmed commit and publication journal before unlocking Backup or Conflict.")
		}
	})
}

func (d *desktop) reviewFirstPublication() {
	state := &d.syncState
	state.previewing, state.previewErr, state.firstPreview = true, "", app.SyncResult{}
	runDesktop(d, d.core.PreviewSync, func(result app.SyncResult, err error) {
		state.previewing = false
		if err != nil {
			state.previewErr = "The export was not generated. Reread the Workspace and retry (" + app.Classify(err).Code + ")."
			return
		}
		state.firstPreview = result
	})
}

func (d *desktop) routineSync() {
	card().Children(func() {
		cardHeader(icTerminal, "Sync once", "Run a single sync for this data root without changing automatic triggers.", nil)
		if d.waitingCount() > 0 {
			muted(valueOr(d.waitingHold(), "The service is running. Publication still needs a confirmed commit."))
		}
		d.commandBlock(desktopCommand(d.core.DataDir, "sync"), true)
		d.afterRun("After it finishes, Refresh rereads the confirmed commit, journal and queue.")
	})
}

func (d *desktop) publicationRecovery() {
	if d.data.Sync.Head == "" {
		preview := d.data.PublicationPreview
		card().Children(func() {
			cardHeader(icAlert, "Resume first publication", "The first push lost its acknowledgement. Reuse the original reviewed preview ID; a new ID cannot reconcile this journal.", func() {
				pill(toneAttention, "Outcome unknown")
			})
			detail("Original preview ID", valueOr(preview, "Unavailable · inspect sync status"))
			if preview != "" {
				d.commandBlock(desktopCommand(d.core.DataDir, "sync", "init", "--preview", preview), true)
			} else {
				d.commandBlock(desktopCommand(d.core.DataDir, "sync", "status"), true)
			}
			d.afterRun("After reconciliation, Refresh rereads the confirmed commit and journal before unlocking Backup or Conflict.")
		})
		return
	}
	card().Children(func() {
		cardHeader(icAlert, "Reconcile publication", "A routine push has an uncertain outcome. Local work is preserved; Backup and Conflict remain locked until the journal clears.", func() {
			pill(toneAttention, "Outcome unknown")
		})
		d.commandBlock(desktopCommand(d.core.DataDir, "sync"), true)
		d.afterRun("After reconciliation, Refresh rereads the confirmed commit and clears the journal before another write.")
	})
}

func historySize(bytes int64) string {
	if bytes < 1<<20 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.1f MiB (%d B)", float64(bytes)/(1<<20), bytes)
}

func (d *desktop) remoteButton() {
	state := &d.syncState
	if state.checking {
		return
	}
	state.checking, state.remoteErr, state.remote = true, false, remoteObservation{}
	workspace := d.data.Workspace.ID
	runDesktop(d, func(ctx context.Context) (remoteObservation, error) {
		config, check, err := d.core.CheckDesktopRemote(ctx)
		return remoteObservation{config, check, time.Now()}, err
	}, func(result remoteObservation, err error) {
		if workspace != d.data.Workspace.ID {
			return
		}
		current := &d.syncState
		current.checking = false
		if err != nil {
			current.remoteErr = true
			return
		}
		current.remote = result
		current.firstPreview = app.SyncResult{}
	})
}

func (d *desktop) currentRemoteCheck() *app.SyncCheck {
	s := d.data.Sync
	remote := &d.syncState.remote
	if d.data.SyncErr != nil || s.Config == nil || remote.at.IsZero() || *s.Config != remote.config {
		return nil
	}
	return &remote.check
}

func (d *desktop) remoteStatus() {
	if d.syncState.remoteErr {
		banner(toneBlocked, "Remote check did not complete", "Run ctxferry sync check to inspect local Git configuration, then Refresh and retry.", nil)
	}
	check := d.currentRemoteCheck()
	if check == nil {
		detail("Latest check", "Not checked in this window")
		return
	}
	git := "Remote read failed"
	if check.GitReachable {
		git = "Remote readable"
	}
	privacy := valueOr(map[string]string{"private": "private repository verified", "public": "public repository · publication blocked"}[check.Privacy], "privacy unconfirmed")
	detail("Latest check", git+" · "+privacy+" · "+d.syncState.remote.at.Format("15:04:05"))
	if check.Failure != "" {
		message := valueOr(map[string]string{
			"offline": "The GitHub privacy check could not be reached.", "git-error": "Git read failed; check network and authentication.",
			"auth-required": "This check requires Git or GitHub authentication.", "unlock-required": "Unlock the Git credential helper or SSH agent.",
			"privacy-unconfirmed": "The remote did not pass the privacy check.",
		}[check.Failure], "The remote check did not pass completely.")
		banner(toneAttention, "Remote check", message, nil)
	}
}
