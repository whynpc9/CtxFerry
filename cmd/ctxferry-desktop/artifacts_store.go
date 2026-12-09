package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// ---------- Store ----------

type storeState struct {
	busy     bool
	check    *app.ArtifactStoreCheck
	checkAt  time.Time
	checkErr error
}

func (d *desktop) enterStore(refresh bool) {
	if refresh {
		d.loadEvidence()
	}
}

// secretSource spells a store credential as the source URI the CLI reads,
// using the provider settings to omit defaults. Never a value. ok is false
// when that URI would not read back to the stored locator.
func (d *desktop) secretSource(s app.SecretSource) (uri string, ok bool) {
	if s.Provider.Name == "" {
		return "—", false
	}
	providers := map[string]app.NamedProvider{}
	for _, p := range d.evidence.providers.Providers {
		providers[p.Name] = p.NamedProvider
	}
	return app.FormatSecretSource(s.Provider, s.Locator, providers)
}

// sourceText is a store credential for display: the URI when it is exact,
// otherwise the stored fields spelled out.
func (d *desktop) sourceText(s app.SecretSource) string {
	uri, ok := d.secretSource(s)
	if ok || s.Provider.Name == "" || s.Locator.EntryID != "" {
		return uri
	}
	l := s.Locator
	return fmt.Sprintf("%s://%s · project %s · env %s · %s#%s", s.Provider.Provider, s.Provider.Name, l.ProjectID, l.Environment, l.Path, l.Key)
}

func (d *desktop) storeView(c *ui.Context) {
	e := &d.evidence
	switch {
	case !e.loaded:
		muted(c, "Reading the artifact store…")
		return
	case e.storeErr != nil:
		workMessage(c, "The store configuration could not be read", e.storeErr)
		return
	case !e.store.Configured || e.store.Store == nil:
		d.handoffCard(c, handoff2{
			title: "No artifact store is configured",
			why:   "Artifacts stay on this device until a store is set. The store is a shared record: every device in the Workspace uses it.",
			prereqs: []prereq{
				{t: toneNeutral, label: "An R2 bucket for blobs, and API keys held by a provider. Add the provider with ctxferry provider add if needed."},
				{t: toneNeutral, label: "Optional: a second bucket served as the report site behind Cloudflare Access."},
			},
			commands: []string{desktopCommand(d.core.DataDir, "artifact", "store", "set", "--account", "<account-id>", "--bucket", "<bucket>",
				"--access-key-id-from", "<provider>://<name>/<locator>", "--secret-access-key-from", "<provider>://<name>/<locator>",
				"--site-bucket", "<site-bucket>", "--site-url", "https://<reports-domain>")},
			after: "After setting it, Refresh, then Check now.",
		})
		return
	}
	spec := e.store.Store
	split(c, 1.2, 1, func() {
		stack(c, sp3, func() {
			panel(c, icCloud, "Configuration", "A shared record. Credentials are provider references; values stay in the provider.", nil, func() {
				var rows []kvRow
				if spec.AccountID != "" {
					rows = append(rows, kvRow{k: "Account", v: spec.AccountID, mono: true})
				}
				rows = append(rows, []kvRow{
					{k: "Endpoint", v: e.store.Endpoint, mono: true},
					{k: "Blob bucket", v: spec.Bucket, mono: true},
					{k: "Access key ID", v: d.sourceText(spec.AccessKeyID), mono: true},
					{k: "Secret key", v: d.sourceText(spec.SecretAccessKey), mono: true},
				}...)
				if spec.Site != nil {
					rows = append(rows, kvRow{k: "Site bucket", v: spec.Site.Bucket, mono: true}, kvRow{k: "Site URL", v: spec.Site.URL, mono: true})
				} else {
					rows = append(rows, kvRow{k: "Report site", v: "None: reports are stored without pages"})
				}
				if enc := spec.Encryption; enc != nil {
					def := "only with --encrypt"
					if enc.Default {
						def = "by default"
					}
					rows = append(rows, kvRow{k: "Encryption", v: shortID(enc.Recipient) + "… · " + def},
						kvRow{k: "Identity", v: d.sourceText(enc.Identity), mono: true})
				} else {
					rows = append(rows, kvRow{k: "Encryption", v: "Not configured"})
				}
				kvGrid(c, rows)
			})
			if args, ok := d.storeSetArgs(spec); ok {
				d.handoffCard(c, handoff2{
					title:    "Replace the configuration",
					why:      "Built from the current values. Changing the store is a terminal step because it names credential sources.",
					commands: []string{desktopCommand(d.core.DataDir, args...)},
					after:    "After it changes, Refresh and Check now.",
				})
			} else {
				banner(c, toneNeutral, "No replace command is offered",
					"A credential source cannot be written as a URI that reads back to the stored one with this device's provider settings. Write the sources by hand with ctxferry artifact store set.", nil)
			}
		})
		stack(c, sp3, func() { d.siteCheckPanel(c, spec) })
	})
}

// storeSetArgs rebuilds the store's set command. ok is false when a
// credential source would not read back to the stored one, so the command
// would retarget the shared store.
func (d *desktop) storeSetArgs(spec *app.ArtifactStoreSpec) (args []string, ok bool) {
	ok = true
	source := func(s app.SecretSource) string {
		uri, exact := d.secretSource(s)
		ok = ok && exact
		return uri
	}
	args = []string{"artifact", "store", "set"}
	if spec.AccountID != "" { // a custom endpoint stands in for the account
		args = append(args, "--account", spec.AccountID)
	}
	args = append(args, "--bucket", spec.Bucket,
		"--access-key-id-from", source(spec.AccessKeyID), "--secret-access-key-from", source(spec.SecretAccessKey))
	if spec.Endpoint != "" {
		args = append(args, "--endpoint", spec.Endpoint)
	}
	if spec.Site != nil {
		args = append(args, "--site-bucket", spec.Site.Bucket, "--site-url", spec.Site.URL)
	}
	if enc := spec.Encryption; enc != nil {
		args = append(args, "--encryption-recipient", enc.Recipient, "--encryption-identity-from", source(enc.Identity))
		if enc.Default {
			args = append(args, "--encrypt-by-default")
		}
	}
	return args, ok
}

func siteTone(state string) tone {
	switch state {
	case "protected":
		return toneOk
	case "public", "failed":
		return toneBlocked
	}
	return toneAttention
}

// siteCheckPanel shows the last site check, which survives a restart, and
// the findings of a check run now, each separately.
func (d *desktop) siteCheckPanel(c *ui.Context, spec *app.ArtifactStoreSpec) {
	e, s := &d.evidence, &d.storePage
	panel(c, icShield, "Privacy check", "Uploads publish report pages only while the site's last check on this device is protected.", func() {
		ui.PrimaryButton(c, "Check now").Disabled(s.busy || d.err != nil).OnClick(d.checkStore)
	}, func() {
		if spec.Site == nil {
			note(c, "The store has no report site, so nothing is published and there is nothing to check.")
		} else {
			state := "Never checked"
			when := "No check has run on this device."
			if e.site.State != "" {
				state = e.site.State
				when = "Checked " + workTime(e.site.CheckedAt)
				if e.site.Stale {
					when += " · older than a day, so the next upload checks again"
				}
			}
			fact(c, "Site, last check", func() { pill(c, siteTone(e.site.State), state) }, when)
			if e.site.State != "" && e.site.State != "protected" {
				toneNote(c, toneAttention, "Reports uploaded now get no page",
					"They are stored without pages, and stay without them after the site passes. The usual cause is no Cloudflare Access application covering "+spec.Site.URL+".")
			}
		}
		if s.checkErr != nil {
			workMessage(c, "The check did not complete", s.checkErr)
		}
		if s.busy {
			muted(c, "Checking the store…")
		}
		if ch := s.check; ch != nil {
			ui.Divider(c)
			overline(c, "THIS CHECK · "+s.checkAt.Local().Format("15:04:05"))
			facts(c, func() {
				fact(c, "Blob bucket", func() { pill(c, map[bool]tone{true: toneOk, false: toneBlocked}[ch.Blobs == "ok"], ch.Blobs) }, "Read and write of "+ch.Bucket)
				if ch.Site != "" {
					fact(c, "Site", func() { pill(c, siteTone(ch.Site), ch.Site) }, ch.SiteURL)
				}
				if ch.Encryption != "" {
					fact(c, "Encryption identity", func() {
						pill(c, map[bool]tone{true: toneOk, false: toneAttention}[ch.Encryption == "ok"], ch.Encryption)
					}, "Readable from its provider; the value is never shown.")
				}
			})
			for _, p := range ch.Problems {
				toneNote(c, toneAttention, "", p)
			}
			muted(c, "Only the site state and time are kept; these other findings are gone after a restart.")
		}
	})
}

func (d *desktop) checkStore() {
	s := &d.storePage
	s.busy, s.checkErr = true, nil
	desktopJob(d, d.core.CheckArtifactStore, func(check app.ArtifactStoreCheck, err error) {
		s.busy, s.checkErr, s.checkAt = false, err, time.Now()
		if err == nil {
			s.check = &check
		}
		d.loadEvidence()
	})
}

// ---------- Retention ----------

var retentionKinds = []string{"trace", "result", "report", "fixture"}

type retentionState struct {
	project     string
	kind, age   string
	busy        bool
	preview     *app.ArtifactPrunePreview
	receipt     *app.ArtifactPrunePreview
	err         error
	interrupted bool
	at          time.Time
}

func (d *desktop) enterRetention(project string) {
	r := &d.retention
	if r.kind == "" {
		r.kind, r.age = "trace", "30d"
	}
	if project != r.project {
		r.project, r.preview, r.receipt, r.err = project, nil, nil, nil
	}
}

func (d *desktop) retentionView(c *ui.Context) {
	r := &d.retention
	card(c).Children(func() {
		ui.Row(c).FillWidth().Gap(sp3).Wrap().AlignItems(ui.End).Children(func() {
			ui.Row(c).Width(220).Children(func() {
				d.projectPicker(c, r.project, true, r.busy, func(id string) {
					d.navigate(desktopRoute{Page: pageArtifacts, Section: artifactsRetention, ProjectID: id})
				})
			})
			workPicker(c, "Kind", &r.kind, retentionKinds, r.busy, func() { r.preview, r.receipt = nil, nil })
			ui.Column(c).Width(120).Gap(4).Children(func() {
				ui.Text(c, "Older than").TextColor(tk.Muted).FontSize(fsMeta)
				ui.TextInput(c, &r.age).Label("Older than").Placeholder("30d").Disabled(r.busy).OnChange(func() { r.preview = nil })
			})
			legiblePrimary(ui.PrimaryButton(c, "Preview prune"), r.busy || r.project == "" || d.err != nil).OnClick(func() { d.prune("") })
		})
		if r.project == "" {
			note(c, "Choose one Project. All Projects is not a prune scope: the preview's token covers one Project, one kind and the matching versions.")
		}
	})
	if r.err != nil {
		workMessage(c, "The prune did not complete", r.err)
		if r.interrupted {
			note(c, "The versions below are reread from the catalog. Preview again before deleting more.")
		}
	}
	if p := r.receipt; p != nil {
		card(c).Children(func() {
			t := toneOk
			if len(p.Warnings) > 0 {
				t = toneAttention
			}
			receiptOverline(c, t, d.projectSlug(r.project)+" · "+r.at.Local().Format("15:04:05"))
			strong(c, fmt.Sprintf("Deleted %s · %s", plural(len(p.Artifacts), "version", "versions"), artifactSize(p.Bytes)))
			facts(c, func() {
				for _, a := range p.Artifacts {
					a := a
					fact(c.Key(a.ID), a.Name+"@"+shortID(a.ID), func() { pill(c, toneOk, "Deleted") }, map[bool]string{true: "Its pages were in the cleanup.", false: "No hosted page."}[a.URL != ""])
				}
			})
			for _, w := range p.Warnings {
				toneNote(c, toneAttention, "Site cleanup incomplete", w+" Those pages stay reachable until a later gc.")
			}
			if len(p.Warnings) == 0 && !slices.ContainsFunc(p.Artifacts, func(a app.Artifact) bool { return a.URL != "" }) {
				note(c, "No pages to remove.")
			}
			d.commandBlock(c, desktopCommand(d.core.DataDir, "artifact", "gc", "--dry-run"), true)
			muted(c, "Blobs become garbage. gc reclaims them Workspace-wide after a sync round, so it runs in a terminal. --dry-run reports totals.")
		})
	}
	p := r.preview
	if p == nil {
		d.gcHandoff(c)
		return
	}
	effects := []effect{}
	for _, a := range p.Artifacts {
		detail := artifactSize(a.Tree.Bytes) + " · " + workTime(a.CreatedAt)
		if a.URL != "" {
			detail += " · its hosted pages are removed"
		}
		effects = append(effects, effect{t: toneBlocked, target: a.Name + "@" + shortID(a.ID), detail: detail})
	}
	if len(effects) == 0 {
		card(c).Children(func() {
			muted(c, fmt.Sprintf("No %s versions of %s are older than %s.", p.Kind, d.projectSlug(r.project), p.OlderThan))
		})
		return
	}
	title := fmt.Sprintf("Delete %s · %s", plural(len(p.Artifacts), "version", "versions"), artifactSize(p.Bytes))
	previewPanelWith(c, title, d.projectSlug(r.project)+" · "+p.Kind+" older than "+p.OlderThan, effects,
		nil, func() {
			confirmToken(c, confirmSpec{tokenLabel: "preview token", token: p.Preview})
			note(c, "A new version that does not match keeps this token valid. If a matching version is added or deleted meanwhile, the token is stale and nothing is deleted: preview again.")
			reviewFooter(c, "Cancel deletes nothing.", "Cancel", "Delete these", r.busy,
				func() { r.preview = nil }, func() { d.prune(p.Preview) })
		}, effectRows)
}

func (d *desktop) prune(confirm string) {
	r := &d.retention
	project, kind, age := r.project, r.kind, strings.TrimSpace(r.age)
	r.busy, r.err, r.interrupted = true, nil, false
	if confirm == "" {
		r.receipt = nil
	}
	desktopJob(d, func(ctx context.Context) (app.ArtifactPrunePreview, error) {
		return d.core.PruneArtifacts(ctx, project, "", kind, age, confirm)
	}, func(result app.ArtifactPrunePreview, err error) {
		r.busy = false
		if confirm != "" {
			d.reloadArtifactViews()
		}
		if r.project != project {
			return
		}
		if err != nil {
			r.err = err
			if confirm != "" {
				// Interrupted or stale: reread what remains.
				r.interrupted, r.preview = true, nil
				d.prune("")
				r.err = err
			}
			return
		}
		if confirm == "" {
			r.preview = &result
			return
		}
		r.preview, r.receipt, r.at = nil, &result, time.Now()
		d.loadEvidence()
	})
}

// gcHandoff reclaims unreferenced blobs Workspace-wide. It is a terminal
// step: --dry-run reports totals (objects and bytes), not each object.
func (d *desktop) gcHandoff(c *ui.Context) {
	d.handoffCard(c, handoff2{
		title:    "Reclaim store space",
		why:      "Deleted and pruned versions leave blobs and pages that gc removes for the whole Workspace, after a sync round has carried the deletions.",
		commands: []string{desktopCommand(d.core.DataDir, "artifact", "gc", "--dry-run"), desktopCommand(d.core.DataDir, "artifact", "gc")},
		steps:    []string{"Preview: reports the totals it would delete", "Delete what the preview reported"},
		after:    "Then Refresh.",
	})
}
