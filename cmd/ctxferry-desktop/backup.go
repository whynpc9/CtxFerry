package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func (d *desktop) backupPage() {
	s := &d.syncState
	if !s.backupAt.IsZero() {
		d.backupReceipt()
		return
	}
	if d.err != nil || d.loading || d.publicationUnknown() {
		message := "A fresh successful local read is required before Backup."
		if d.publicationUnknown() {
			message = "A publication has an uncertain outcome. Reconcile its journal in Repository and Refresh before Backup; local work remains preserved."
		}
		card().Children(func() {
			cardHeader(icLock, "Backup is temporarily locked", message, func() { pill(toneAttention, "Blocked") })
			ui.PrimaryButton("Open Repository recovery").Style(style.AlignSelf(style.Start)).OnClick(act(func() { s.tab = syncRepositoryTab }))
		})
		return
	}
	if s.backingUp {
		card().Children(func() {
			cardHeader(icDrive, "Writing backup", "Navigation is locked until the core acknowledges the result.", nil)
			muted("Writing the catalog, any confirmed Git history, selected local-only data and finally manifest.json…")
		})
		return
	}

	card().Children(func() {
		cardHeader(icDatabase, "1 · From Workspace", "The source snapshot used for this backup.", nil)
		kvGrid([]kvRow{
			{k: "Workspace", fn: func() { strong("Local Workspace"); idChip(d.data.Workspace.ID) }},
			{k: "Data root", v: d.core.DataDir, mono: true},
			{k: "Preflight", fn: func() {
				pill(toneOk, "Journal clear")
				body("·")
				mono(valueOr(shortCommit(d.data.Sync.Head), "no confirmed commit"))
				body("· read " + d.data.ReadAt.Local().Format("15:04:05"))
			}},
		})
	})
	card().Children(func() {
		cardHeader(icFolder, "2 · To a new directory", "The target must be absolute and must not exist yet.", nil)
		ui.Row().Style(style.Gap(sp2), style.Align(style.End)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Gap(sp1)).Children(func() {
				ui.Text("Destination").Style(style.FontSize(fsMeta), style.TextColor(tk.Muted))
				textInput(&s.backupPath, "backup.s.backupPath").Placeholder("/absolute/path/to/new-backup").Key("backup-destination").Style(style.Width(style.Fill)).Label("Backup destination").Disabled(s.backupReview).OnChange(typing(func() bool {
					stale := s.backupReview || s.backupAck || s.backupErr != ""
					s.backupReview, s.backupAck, s.backupErr = false, false, ""
					return stale
				}))
			})
			ui.Button("Choose parent…").Disabled(s.backupReview || d.window == nil).OnClick(act(d.chooseBackupParent))
		})
		live(d.backupDestinationState)
	})
	d.backupScope()
	d.backupExposure()
	if s.backupErr != "" {
		banner(toneBlocked, "Backup did not complete", s.backupErr, nil)
	}
	if !s.backupReview {
		ui.Row().Style(style.Justify(style.End)).Children(func() {
			ui.PrimaryButton("Review backup").Disabled(typed(func() bool { return strings.TrimSpace(s.backupPath) == "" })).OnClick(act(d.reviewBackup))
		})
		return
	}
	previewBadge()
	if d.compact {
		return
	}
	ui.Row().Style(style.Gap(sp3), style.Align(style.Center)).Children(func() {
		ui.Checkbox(bindValue(&s.backupAck), "I reviewed what this plaintext backup exposes").Label("Acknowledge plaintext backup exposure")
		ui.Spacer()
		ui.Button("Back to backup options").OnClick(act(func() { s.backupReview, s.backupAck = false, false }))
		legiblePrimary(ui.PrimaryButton("Write backup"), !s.backupAck).OnClick(act(func() { d.createBackup(strings.TrimSpace(s.backupPath), s.includeLocal) }))
	})
}

func (d *desktop) backupDestinationState() {
	path := strings.TrimSpace(d.syncState.backupPath)
	switch {
	case path == "":
		muted("No destination selected.")
	case !filepath.IsAbs(path):
		banner(toneAttention, "Absolute path required", "Enter an absolute path to a directory that does not exist yet.", nil)
	default:
		_, err := os.Stat(path)
		switch {
		case err == nil:
			banner(toneBlocked, "Destination already exists", "Choose another new directory. Backup never overwrites an existing target.", nil)
		case os.IsNotExist(err):
			ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
				ico(icCheckCircle, 13, tk.Ok)
				muted("New directory · does not exist yet")
			})
		default:
			muted("Destination availability is unknown; the core will validate it again before writing.")
		}
	}
}

func (d *desktop) backupScope() {
	s := &d.syncState
	card().Children(func() {
		cardHeader(icLayers, "3 · Data scope", "One option. The rest is fixed by the backup format.", nil)
		if n := d.blockedCount(); n > 0 {
			ui.Row().Style(style.Gap(sp2), style.Padding(sp2, sp3), style.Radius(radiusControl), style.Background(tk.Sunken), style.Align(style.Center)).Children(func() {
				ico(icTasks, 14, tk.Muted)
				body(fmt.Sprintf("Includes %s as saved local revisions.", plural(n, "blocked record", "blocked records"))).Style(style.Grow(1))
				pill(toneBlocked, plural(n, "blocked", "blocked"))
			})
		}
		ui.Box().Style(style.Columns(style.Tracks(style.Fr(1.2), style.Fr(1), style.Fr(1))), style.GapX(sp4), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Gap(sp2)).Children(func() {
				overline("ALWAYS INCLUDED")
				backupScopeLine(icDatabase, "Workspace, Projects with their env, providers, shared Context and plugins, and other shared records")
				backupScopeLine(icSkill, "Skill pins, approvals and sources")
				backupScopeLine(icSync, "Queue state, conflicts, blocked records and tombstones")
				backupScopeLine(icCommit, "Git history to "+valueOr(shortCommit(d.data.Sync.Head), "the confirmed head, when one exists"))
			})
			ui.Column().Style(style.Gap(sp2)).Children(func() {
				overline("OPTIONAL")
				ui.Checkbox(bindValue(&s.includeLocal), "Local-only data on "+d.data.Device.Name).Disabled(s.backupReview).OnChange(act(func() {
					s.backupReview, s.backupAck = false, false
				}))
				muted("Local-only Context, plugins that are not shared, plugin settings, Checkout bindings and paths, subscriptions, endpoint overrides, run records and available artifact bytes.")
			})
			ui.Column().Style(style.Gap(sp2)).Children(func() {
				overline("NEVER INCLUDED")
				backupScopeLine(icKey, "Provider-held credential values, provider sessions and Git authentication")
				backupScopeLine(icShield, "Execution trust · rechecked per device")
				backupScopeLine(icSkill, "Skill installation receipts and installed Skill files")
			})
		})
	})
}

func backupScopeLine(icon *ui.SVG, text string) {
	ui.Row().Style(style.Gap(sp2), style.Align(style.Start)).Children(func() {
		ico(icon, 13, tk.Muted).Style(style.Margin(2, 0, 0, 0))
		body(text).Style(style.Grow(1))
	})
}

func (d *desktop) backupExposure() {
	localLabel := "Local-only data · not selected"
	if d.syncState.includeLocal {
		localLabel = "Local-only data · selected"
	}
	card().Style(style.Background(tk.ConflictSoft)).Children(func() {
		cardHeader(icAlert, "4 · Plaintext exposure", "Not encrypted. Anyone who can read the new directory can read its contents.", nil)
		ui.Box().Style(style.Columns(style.Tracks(style.Fr(1), style.Fr(1))), style.GapX(sp4), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Gap(sp2)).Children(func() {
				overline("EVERY BACKUP")
				body("Shared Context documents and Project env templates")
				body("Skill pins and their sources")
				body("Published Git history and its plaintext contents")
			})
			ui.Column().Style(style.Gap(sp2)).Children(func() {
				overline(localLabel)
				if d.syncState.includeLocal {
					body("Checkout paths · subscriptions")
					body("Resource endpoint overrides")
					body("Artifact upload state and bytes not yet in the artifact store")
				} else {
					muted("Enable the single local-only option to include this group.")
				}
			})
		})
		ui.Divider()
		strong("Context, env templates, Skill sources and Git history can contain embedded secrets. Review the original plaintext, not only its manifest.")
		muted("Provider-held credential values are never included. Local-only artifact bytes are included only when that option is selected.")
	})
}

func (d *desktop) reviewBackup() {
	s := &d.syncState
	path := strings.TrimSpace(s.backupPath)
	s.backupErr = ""
	switch {
	case !filepath.IsAbs(path):
		s.backupErr = "Choose an absolute path to a new directory."
		return
	case d.err != nil || d.loading || d.publicationUnknown():
		s.backupErr = "Refresh and reconcile any uncertain publication before reviewing Backup."
		return
	}
	if _, err := os.Stat(path); err == nil {
		s.backupErr = "The destination already exists. Choose another new directory."
		return
	} else if !os.IsNotExist(err) {
		s.backupErr = "The destination cannot be checked. Choose another new directory."
		return
	}
	s.backupReview, s.backupAck = true, false
}

func (d *desktop) chooseBackupParent() {
	if d.window == nil {
		return
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.window, Title: "Choose a parent for the new backup directory", Directory: true})
	if err != nil || len(paths) == 0 {
		return
	}
	d.syncState.backupPath = filepath.Join(paths[0], "ctxferry-backup")
	d.syncState.backupReview, d.syncState.backupAck, d.syncState.backupErr = false, false, ""
}

func (d *desktop) createBackup(path string, includeLocal bool) {
	s := &d.syncState
	if !s.backupReview || !s.backupAck || s.backingUp {
		return
	}
	s.backingUp, s.backupErr = true, ""
	sourceRead := d.data.ReadAt
	runDesktop(d, func(ctx context.Context) (app.WorkspaceBackupResult, error) {
		return d.core.BackupWorkspace(ctx, path, includeLocal)
	}, func(result app.WorkspaceBackupResult, err error) {
		s.backingUp = false
		if err != nil {
			s.backupErr = valueOr(map[string]string{
				"destination-exists": "The destination already exists. Choose a new directory.",
				"push-pending":       "A publication outcome is uncertain. Reconcile it in Repository, Refresh, then review Backup again.",
				"sync-busy":          "Sync is using this Workspace. Wait for it to finish, Refresh and retry.",
			}[app.Classify(err).Code], "Backup was not acknowledged. Inspect the destination and reread local state before choosing another new directory.")
			s.backupReview, s.backupAck = false, false
			return
		}
		if result.WorkspaceID != d.data.Workspace.ID {
			s.backupErr = "Backup completed for a different Workspace. Refresh and verify the destination before any other action."
			d.refresh()
			return
		}
		s.backup, s.backupAt, s.backupSourceRead = result, time.Now(), sourceRead
		s.backupPath, s.backupReview, s.backupAck, s.includeLocal = "", false, false, false
	})
}

func (d *desktop) backupReceipt() {
	s := &d.syncState
	result := s.backup
	scope := "Shared records"
	if result.IncludesLocalOnly {
		scope += " and local-only data on " + d.data.Device.Name
	}
	if result.Head != "" {
		scope += " · history to " + shortCommit(result.Head)
	}
	receiptPanel(receipt{
		heading: "Backup written",
		rows: []kvRow{
			{k: "Destination", v: result.Destination, mono: true},
			{k: "Manifest", v: filepath.Join(result.Destination, "manifest.json"), mono: true},
			{k: "Included", v: scope},
			{k: "Catalog SHA-256", v: result.CatalogSHA256, mono: true},
			{k: "Not included", v: "Provider-held credential values, provider sessions, Git authentication, execution trust, Skill installation receipts and installed Skill files"},
		},
		ev: evidence{
			source: "Read " + s.backupSourceRead.Local().Format("15:04:05"), sourceDetail: "Confirmed " + valueOr(shortCommit(result.Head), "head unavailable") + " · journal clear",
			written: "Written " + s.backupAt.Local().Format("15:04:05"), writtenDetail: "Manifest written last, with catalog and bundle SHA-256",
			published: "Nothing", pubDetail: "A backup does not publish or change the Queue", pubTone: toneNeutral,
		},
	})
	card().Children(func() {
		cardHeader(icFile, "Recovery guide", "Restore republishes under a new epoch. Local recovery rebuilds a device in a new data directory.", nil)
		from := shellArgument(result.Destination)
		mono("ctxferry workspace restore --from " + from + " --new-epoch --if-head <current-head>")
		mono("ctxferry workspace recover-local --from " + from + " --data-dir <new-data-dir>")
		ui.Button("Open recovery guide").Style(style.AlignSelf(style.Start)).OnClick(act(func() {
			_ = mygo.Shell.OpenExternal("https://github.com/whynpc9/CtxFerry/blob/main/docs/content/recovery.md")
		}))
		ui.Button("Create another backup").Style(style.AlignSelf(style.Start)).OnClick(act(func() {
			s.backupAt, s.backup, s.backupErr = time.Time{}, app.WorkspaceBackupResult{}, ""
		}))
	})
}

func (d *desktop) backupStatus() {
	s := &d.syncState
	switch {
	case s.backingUp:
		detail("Workspace backup", "Writing plaintext backup…")
	case !s.backupAt.IsZero():
		detail("Backup written", s.backupAt.Format("2006-01-02 15:04:05")+" · manifest.json")
	default:
		detail("Workspace backup", "No backup receipt in this window")
	}
}
