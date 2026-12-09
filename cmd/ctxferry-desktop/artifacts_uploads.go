package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type uploadsState struct {
	project         string
	items           []app.Artifact
	projects        map[string]string
	selected        string
	reviewing       string // the local artifact under upload review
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
	if project != u.project || refresh || !u.loaded && !u.loading {
		if project != u.project {
			u.reviewing, u.receipt, u.actionErr = "", nil, nil
		}
		u.project = project
		if d.route.RecordID != "" {
			u.selected = d.route.RecordID
		}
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

func (d *desktop) uploadsView(c *ui.Context) {
	u := &d.uploads
	if u.receipt != nil {
		d.uploadReceiptView(c, *u.receipt)
	}
	if u.actionErr != nil {
		workMessage(c, "The upload did not complete", u.actionErr)
	}
	if e := d.evidence; e.loaded && e.storeErr == nil && !e.store.Configured {
		card(c).Children(func() {
			toneNote(c, toneAttention, "No artifact store is configured · artifact-store-missing", "Uploads wait until a store is set. Nothing leaves this device meanwhile.")
			linkButton(c, "Open Store", icArrowR).AlignSelf(ui.Start).OnClick(func() {
				d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsStore})
			})
		})
	}
	switch {
	case u.loading && !u.loaded:
		muted(c, "Reading uploads…")
		return
	case u.err != nil:
		workMessage(c, "Uploads could not be read", u.err)
		ui.Button(c, "Retry").AlignSelf(ui.Start).OnClick(d.loadUploads)
		return
	case len(u.items) == 0:
		card(c).Children(func() {
			cardHeader(c, icCheckCircle, "Everything is in the store", "Every artifact on this device in this scope has reached the store.", nil)
		})
		return
	}
	queued, local := u.byState("queued"), u.byState("local")
	scope := valueOr(d.projectSlug(u.project), allProjects)
	if u.project == "" {
		scope = allProjects
	}
	panel(c, icClock, "Queued", "Waiting to upload. A failed page write keeps a version here; Upload now retries it under the same ID.", func() {
		if len(queued) > 0 {
			ui.PrimaryButton(c, "Upload all queued · "+scope).Disabled(u.busy).
				Tooltip("Uploads the queued versions of " + scope + " only; versions on this device only are never included").
				OnClick(func() { d.uploadQueued(queued) })
		}
	}, func() {
		if len(queued) == 0 {
			muted(c, "Nothing is queued.")
			return
		}
		d.uploadRows(c, queued, func(item app.Artifact) {
			ui.Button(c, "Upload now").Disabled(u.busy).OnClick(func() { d.uploadOne(item, nil) })
		})
	})
	panel(c, icLaptop, "On this device only", "Captured with --local, or migrated from an older catalog. The catalog records no reason, so the two look the same. Each is uploaded alone, after a review.", nil, func() {
		if len(local) == 0 {
			muted(c, "None.")
			return
		}
		d.uploadRows(c, local, func(item app.Artifact) {
			ui.Button(c, "Review upload…").Disabled(u.busy).OnClick(func() {
				u.reviewing, u.receipt, u.actionErr = item.ID, nil, nil
			})
		})
	})
	for _, item := range local {
		if item.ID == u.reviewing {
			d.uploadReview(c, item)
		}
	}
	if u.busy {
		muted(c, "Uploading…")
	}
}

func (d *desktop) uploadRows(c *ui.Context, items []app.Artifact, action func(app.Artifact)) {
	u := &d.uploads
	facts(c, func() {
		for _, item := range items {
			item := item
			ui.Row(c.Key(item.ID)).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
				kindTag(c, item.Kind)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
						verLabel(c, item.Name, item.ID)
						if u.project == "" {
							cut(muted(c, "· "+u.projects[item.ProjectID]))
						}
						if item.Encrypted {
							chipEnc(c)
						}
					})
					if item.Error != "" {
						cut(ui.Text(c, item.Error).FontSize(fsMeta).TextColor(tk.Conflict)).Tooltip(item.Error)
					} else {
						subtle(c, artifactSize(item.Tree.Bytes)+" · "+workTime(item.CreatedAt))
					}
				})
				action(item)
			})
		}
	})
}

// uploadReview states that the version leaves this device, and names a
// local-only run that becomes shared in the same step.
func (d *desktop) uploadReview(c *ui.Context, item app.Artifact) {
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
	previewPanelWith(c, "Upload "+item.Name+"@"+shortID(item.ID), "Leaves this device", effects, nil, func() {
		if run := item.Run; run != nil && run.LocalOnly {
			card(c).Background(tk.Sunken).Children(func() {
				overline(c, "RUN THAT BECOMES SHARED")
				mono(c, strings.Join(run.Command, " ")).Selectable()
				if run.Summary != "" {
					body(c, run.Summary)
				}
				revision := valueOr(shortCommit(run.Revision), "not recorded")
				if run.Branch != "" {
					revision += " on " + run.Branch
				}
				kvGrid(c, []kvRow{
					{k: "Revision", v: revision},
					{k: "Device", v: d.deviceLabel(run.DeviceID, run.Device) + " · " + run.OS + "/" + run.Arch},
					{k: "Finished", v: workTime(run.FinishedAt)},
				})
			})
		}
		reviewFooter(c, "Cancel keeps it, and any run with it, on this device only.", "Cancel", "Upload this artifact", u.busy,
			func() { u.reviewing = "" }, func() { d.uploadOne(item, item.Run) })
	}, effectRows)
}

// uploadOne uploads exactly one version by ID; local versions are never
// uploaded in bulk.
func (d *desktop) uploadOne(item app.Artifact, run *app.Run) {
	u := &d.uploads
	u.busy, u.actionErr, u.receipt = true, nil, nil
	desktopJob(d, func(ctx context.Context) (app.ArtifactPushResult, error) {
		return d.core.PushArtifacts(ctx, item.ProjectID, "", []string{item.ID}, false)
	}, func(result app.ArtifactPushResult, err error) {
		u.busy, u.reviewing = false, ""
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

func (d *desktop) uploadReceiptView(c *ui.Context, r uploadReceipt) {
	t := toneOk
	if len(r.failed) > 0 || len(r.warnings) > 0 {
		t = toneAttention
	}
	card(c).Children(func() {
		receiptOverline(c, t, "Upload · "+r.at.Local().Format("15:04:05"))
		facts(c, func() {
			for _, s := range r.stored {
				s := s
				page := "No hosted page"
				detail := artifactPageNote(s, d.evidence.store)
				if s.URL != "" {
					page, detail = "Page published", s.URL
				}
				fact(c.Key(s.ID), s.Name+"@"+shortID(s.ID), func() { chipStored(c) }, page+". "+detail)
			}
			for _, f := range r.failed {
				f := f
				fact(c.Key(f.ID), f.Name+"@"+shortID(f.ID), func() { pill(c, toneAttention, "Not uploaded") }, "It keeps its upload state. "+f.Error.Message+" · "+f.Error.Code)
			}
		})
		for _, w := range r.warnings {
			toneNote(c, toneAttention, "Warning", w)
		}
		if run := r.sharedRun; run != nil {
			toneNote(c, toneNeutral, "Run "+runTitle(*run)+" is now shared",
				"Its record ("+strings.Join(run.Command, " ")+", "+valueOr(shortCommit(run.Revision), "no revision")+") was published with the artifact and is queued for sync with it.")
		}
		ui.Button(c, "Dismiss").AlignSelf(ui.Start).OnClick(func() { d.uploads.receipt = nil })
	})
}
