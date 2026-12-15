package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type uploadsState struct {
	project         string
	items           []app.Artifact
	projects        map[string]string
	loading, loaded bool
	readID          uint64
	err, actionErr  error
	busy            bool
	receipt         *uploadReceipt
}

type uploadReceipt struct {
	at       time.Time
	stored   []app.Artifact
	failed   []app.ArtifactFailure
	warnings []string
	// sharedRun is the local-only run published with a local artifact.
	sharedRun *app.Run
}

func (d *desktop) enterUploads(project string, refresh bool) {
	u := &d.uploads
	if !refresh && d.route.RecordID != "" {
		u.receipt, u.actionErr = nil, nil
	}
	if project != u.project || refresh || !u.loaded && !u.loading {
		if project != u.project {
			u.items, u.loaded, u.receipt, u.actionErr = nil, false, nil, nil
		}
		u.project = project
		d.loadUploads()
	}
}

func (d *desktop) loadUploads() {
	u := &d.uploads
	project := u.project
	u.readID++
	readID := u.readID
	u.loading, u.err = true, nil
	desktopJob(d, func(ctx context.Context) (app.WorkspaceArtifacts, error) {
		return d.core.ListWorkspaceArtifacts(ctx, project, app.ArtifactFilter{})
	}, func(list app.WorkspaceArtifacts, err error) {
		if u.readID != readID || u.project != project {
			return
		}
		u.loading, u.loaded, u.err, u.projects = false, true, err, list.Projects
		u.items = nil
		for _, a := range list.Artifacts {
			if a.State != "stored" {
				u.items = append(u.items, a)
			}
		}
		slices.SortStableFunc(u.items, func(x, y app.Artifact) int { return strings.Compare(y.CreatedAt, x.CreatedAt) })
	})
}

func (u *uploadsState) byState(state string) []app.Artifact {
	var out []app.Artifact
	for _, a := range u.items {
		if a.State == state {
			out = append(out, a)
		}
	}
	return out
}

func (d *desktop) uploadsView() {
	u := &d.uploads
	if u.receipt != nil {
		d.uploadReceiptView(*u.receipt)
	}
	if u.actionErr != nil {
		workMessage("The upload did not complete", u.actionErr)
	}
	if e := d.evidence; e.loaded && e.storeErr == nil && !e.store.Configured {
		card().Children(func() {
			toneNote(toneAttention, "No artifact store is configured · artifact-store-missing", "Uploads wait until a store is set. Nothing leaves this device meanwhile.")
			linkButton("Open Store", icArrowR).Style(style.AlignSelf(style.Start)).OnClick(act(func() {
				d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsStore})
			}))
		})
	}
	switch {
	case u.loading && !u.loaded:
		muted("Reading uploads…")
		return
	case u.err != nil:
		workMessage("Uploads could not be read", u.err)
		ui.Button("Retry").Style(style.AlignSelf(style.Start)).OnClick(act(d.loadUploads))
		return
	case len(u.items) == 0:
		card().Children(func() {
			cardHeader(icCheckCircle, "Everything is in the store", "Every artifact on this device in this scope has reached the store.", nil)
		})
		return
	}
	queued, local := u.byState("queued"), u.byState("local")
	scope := valueOr(d.projectSlug(u.project), allProjects)
	if u.project == "" {
		scope = allProjects
	}
	panel(icClock, "Queued", "Waiting to upload. A failed page write keeps a version here; Upload now retries it under the same ID.", func() {
		if len(queued) > 0 {
			ui.PrimaryButton("Upload all queued · " + scope).Disabled(u.busy).
				Tooltip("Uploads the queued versions of " + scope + " only; versions on this device only are never included").
				OnClick(act(func() { d.uploadQueued(queued) }))
		}
	}, func() {
		if len(queued) == 0 {
			muted("Nothing is queued.")
			return
		}
		d.uploadRows(queued, func(item app.Artifact) {
			ui.Button("Upload now").Disabled(u.busy).OnClick(act(func() { d.uploadOne(item, nil) }))
		})
	})
	panel(icLaptop, "On this device only", "Captured with --local, or migrated from an older catalog. The catalog records no reason, so the two look the same. Each is uploaded alone, after a review.", nil, func() {
		if len(local) == 0 {
			muted("None.")
			return
		}
		d.uploadRows(local, func(item app.Artifact) {
			ui.Button("Review upload…").Disabled(u.busy).OnClick(act(func() {
				d.route.RecordID = item.ID
				u.receipt, u.actionErr = nil, nil
			}))
		})
	})
	for _, item := range local {
		if item.ID == d.route.RecordID {
			d.uploadReview(item)
		}
	}
	if u.busy {
		muted("Uploading…")
	}
}

func (d *desktop) uploadRows(items []app.Artifact, action func(app.Artifact)) {
	u := &d.uploads
	ui.List(items, func(item app.Artifact) string { return item.ID }, func(item app.Artifact, row ui.ListRow) {
		ui.Row().Style(
			style.Width(style.Fill), style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center),
			style.BorderColor(tk.Border),
			style.When(func() bool { return row.Index() > 0 }, style.BorderWidth(1, 0, 0, 0)),
		).Children(func() {
			kindTag(item.Kind)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					verLabel(item.Name, item.ID)
					if u.project == "" {
						cut(muted("· " + u.projects[item.ProjectID]))
					}
					if item.Encrypted {
						chipEnc()
					}
				})
				if item.Error != "" {
					cut(ui.Text(item.Error).Style(style.FontSize(fsMeta), style.TextColor(tk.Conflict))).Tooltip(item.Error)
				} else {
					subtle(artifactSize(item.Tree.Bytes) + " · " + workTime(item.CreatedAt))
				}
			})
			action(item)
		})
	}).RowStyle(style.Radius(0)).EstimatedRowHeight(56).MadeWhileShown(func(app.Artifact) bool { return true }).
		RowLabel(func(item app.Artifact) string { return ver(item.Name, item.ID) }).
		Style(style.Width(style.Fill))
}

// uploadReview states that the version leaves this device, and names a
// local-only run that becomes shared in the same step.
func (d *desktop) uploadReview(item app.Artifact) {
	u := &d.uploads
	effects := []effect{
		{t: toneAttention, target: "Artifact bytes", detail: "Uploaded to the store's R2 bucket" + map[bool]string{true: ", encrypted.", false: ", unencrypted: readable by Cloudflare."}[item.Encrypted]},
		{t: toneAttention, target: "Artifact record", detail: "Becomes shared and syncs, readable as plaintext by anyone with access to the Workspace's sync repository."},
	}
	if (item.Kind == "report" || item.Kind == "result") && !item.Encrypted {
		effects = append(effects, effect{t: toneNeutral, target: "Hosted page", detail: "Published if the site's last check is protected; readable by anyone the site's Access policy admits."})
	}
	if run := item.Run; run != nil && run.LocalOnly {
		effects = append(effects, effect{t: toneAttention, target: "Run " + runTitle(*run), detail: "Kept on this device until now. It becomes shared with this artifact, with its command, summary and provenance below."})
	}
	previewPanelWith("Upload "+item.Name+"@"+shortID(item.ID), "Leaves this device", effects, nil, func() {
		if run := item.Run; run != nil && run.LocalOnly {
			card().Style(style.Background(tk.Sunken)).Children(func() {
				overline("RUN THAT BECOMES SHARED")
				mono(strings.Join(run.Command, " ")).Selectable()
				if run.Summary != "" {
					body(run.Summary)
				}
				revision := valueOr(shortCommit(run.Revision), "not recorded")
				if run.Branch != "" {
					revision += " on " + run.Branch
				}
				kvGrid([]kvRow{
					{k: "Revision", v: revision},
					{k: "Device", v: d.deviceLabel(run.DeviceID, run.Device) + " · " + run.OS + "/" + run.Arch},
					{k: "Finished", v: workTime(run.FinishedAt)},
				})
			})
		}
		reviewFooter("Cancel keeps it, and any run with it, on this device only.", "Cancel", "Upload this artifact", u.busy,
			func() { d.route.RecordID = "" }, func() { d.uploadOne(item, item.Run) })
	}, effectRows)
}

// uploadOne uploads exactly one version by ID; local versions are never
// uploaded in bulk.
func (d *desktop) uploadOne(item app.Artifact, run *app.Run) {
	u := &d.uploads
	d.route.RecordID = ""
	u.busy, u.actionErr, u.receipt = true, nil, nil
	desktopJob(d, func(ctx context.Context) (app.ArtifactPushResult, error) {
		return d.core.PushArtifacts(ctx, item.ProjectID, "", []string{item.ID}, false)
	}, func(result app.ArtifactPushResult, err error) {
		u.busy = false
		d.finishUpload(result, err, run)
	})
}

// uploadQueued uploads the queued versions in the current scope, one
// Project at a time. No refs and allLocal false is the core's "queued only".
func (d *desktop) uploadQueued(queued []app.Artifact) {
	u := &d.uploads
	var projects []string
	for _, a := range queued {
		if !slices.Contains(projects, a.ProjectID) {
			projects = append(projects, a.ProjectID)
		}
	}
	u.busy, u.actionErr, u.receipt = true, nil, nil
	desktopJob(d, func(ctx context.Context) (app.ArtifactPushResult, error) {
		out := app.ArtifactPushResult{}
		for _, p := range projects {
			result, err := d.core.PushArtifacts(ctx, p, "", nil, false)
			out.Stored = append(out.Stored, result.Stored...)
			out.Failed = append(out.Failed, result.Failed...)
			out.Warnings = append(out.Warnings, result.Warnings...)
			if err != nil {
				return out, err
			}
		}
		return out, nil
	}, func(result app.ArtifactPushResult, err error) {
		u.busy = false
		d.finishUpload(result, err, nil)
	})
}

func (d *desktop) finishUpload(result app.ArtifactPushResult, err error, run *app.Run) {
	u := &d.uploads
	u.actionErr = err
	if err == nil && len(result.Failed) > 0 {
		u.actionErr = result.Failed[0].Error
	}
	if len(result.Stored)+len(result.Failed) > 0 {
		r := &uploadReceipt{at: time.Now(), stored: result.Stored, failed: result.Failed, warnings: result.Warnings}
		if run != nil && run.LocalOnly && len(result.Stored) > 0 {
			r.sharedRun = run
		}
		u.receipt = r
	}
	// Reread durable state before offering anything else.
	d.loadUploads()
	d.loadEvidence()
	d.refresh()
	if d.artifacts.loaded {
		d.loadArtifacts()
	}
}

func (d *desktop) uploadReceiptView(r uploadReceipt) {
	t := toneOk
	if len(r.failed) > 0 || len(r.warnings) > 0 {
		t = toneAttention
	}
	card().Children(func() {
		receiptOverline(t, "Upload · "+r.at.Local().Format("15:04:05"))
		facts(func() {
			for _, s := range r.stored {
				s := s
				page := "No hosted page"
				detail := artifactPageNote(s, d.evidence.store)
				if s.URL != "" {
					page, detail = hostedPageLive, s.URL
				}
				fact(s.Name+"@"+shortID(s.ID), func() { chipStored() }, page+". "+detail)
			}
			for _, f := range r.failed {
				f := f
				fact(f.Name+"@"+shortID(f.ID), func() { pill(toneAttention, "Not uploaded") }, "It keeps its upload state. "+f.Error.Message+" · "+f.Error.Code)
			}
		})
		for _, w := range r.warnings {
			toneNote(toneAttention, "Warning", w)
		}
		if run := r.sharedRun; run != nil {
			toneNote(toneNeutral, "Run "+runTitle(*run)+" is now shared",
				"Its record ("+strings.Join(run.Command, " ")+", "+valueOr(shortCommit(run.Revision), "no revision")+") was published with the artifact and is queued for sync with it.")
		}
		ui.Button("Dismiss").Style(style.AlignSelf(style.Start)).OnClick(act(func() { d.uploads.receipt = nil }))
	})
}
