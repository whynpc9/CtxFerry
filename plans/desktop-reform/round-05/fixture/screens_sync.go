package main

import "github.com/egoist/mygo/ui"

// Sync carries over from the round 10 design; only the counts, the record
// kinds and the ADR 0005 Backup scope change.

func syncHeader(c *ui.Context, sel int) {
	ui.Row(c).Gap(sp5).AlignItems(ui.End).Children(func() {
		title(c, "Sync")
		ui.Row(c).Gap(sp4).AlignItems(ui.Center).Margin(0, 0, 7, 0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ico(c, icMerge, 14, tk.Conflict)
				ui.Text(c, "1").FontSize(fsBody).FontWeight(700).TextColor(tk.Conflict)
				body(c, "conflict")
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ico(c, icClock, 14, tk.Pending)
				ui.Text(c, "2").FontSize(fsBody).FontWeight(700).TextColor(tk.Pending)
				body(c, "waiting")
			})
			muted(c, "· confirmed "+confirmed+" at "+confirmedAt)
		})
	})
	ui.Tabs(c, &sel, "Repository", "Queue · 3", "Backup").Label("Sync sections")
}

func repositoryPage(c *ui.Context) {
	syncHeader(c, 0)
	split(c, 1, 1, func() {
		card(c).Children(func() {
			cardHeader(c, icDatabase, "Private repository", "Shared records travel here; artifact bytes do not", nil)
			kvGrid(c, []kvRow{
				{k: "Remote", v: remoteURL, mono: true},
				{k: "Branch", v: syncBranch, mono: true},
				{k: "Confirmed commit", fn: func() { mono(c, confirmed); body(c, "today 14:03") }},
				{k: "History", fn: func() {
					ui.Column(c).Gap(2).Children(func() {
						body(c, "19.2 MB of reachable objects")
						subtle(c, "Artifact bytes now go to Cloudflare R2, not here.")
					})
				}},
				{k: "Sync service", fn: func() { pill(c, toneOk, "Running") }},
				{k: "Latest check", fn: func() {
					pill(c, toneOk, "Reachable")
					pill(c, toneOk, "Private")
					subtle(c, "today 13:10 · this session")
				}},
			})
			ui.Row(c).Children(func() { iconButton(c, icShield, "Check reachability & privacy", false) })
		})
		stack(c, sp4, func() {
			handoffCard(c, handoff2{
				title:    "Sync now in a terminal",
				why:      "The running service already publishes. Run one round now if you need it sooner.",
				commands: []string{cli(dataRoot, "sync")},
				after:    "Refresh reads the new confirmed commit.",
			})
			card(c).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					ico(c, icCheckCircle, 15, tk.Ok)
					strong(c, "First publication complete")
					subtle(c, "a confirmed commit exists").Grow(1)
				})
				muted(c, "If artifacts were synced before schema 18, Git history still holds their bytes; the upgrade only removes them from the tree. Rewriting history is a manual choice.")
			})
		})
	})
}

func recRow(c *ui.Context, sel bool, t tone, name, kind, project, id string) {
	listRow(c, sel, func() {
		col, _ := t.colors()
		ico(c, t.icon(), 15, col)
		ui.Text(c, name).FontSize(fsBody).FontWeight(560)
		subtle(c, kind)
		ui.Spacer(c)
		subtle(c, project)
		idChip(c, id)
	}).Padding(sp2, sp3)
}

func queueConflictsPage(c *ui.Context) {
	syncHeader(c, 1)
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
		sel := 1
		ui.Segmented(c, &sel, "All", "Conflicts", "Blocked", "Waiting").Label("Queue filter")
		muted(c, "Filter from Home · Conflicts").Grow(1)
		linkButton(c, "Show all", nil)
	})
	split(c, 0.9, 1.1, func() {
		card(c).Padding(sp1).Gap(0).Children(func() {
			ui.Row(c).Padding(sp2, sp3, sp1, sp3).Gap(sp2).AlignItems(ui.Center).Children(func() {
				dot(c, tk.Conflict)
				overline(c, "CONFLICTS · 1")
			})
			recRow(c, true, toneConflict, "rollback-runbook", "context", atlasAPI, conflictRec)
			listFooter(c, "1 of 1", nil)
		})
		stack(c, sp4, func() {
			card(c).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					h2(c, "rollback-runbook").Grow(1)
					pill(c, toneConflict, "Conflict")
				})
				kvGrid(c, []kvRow{
					{k: "Record", fn: func() { idChip(c, conflictRec); tag(c, "context") }},
					{k: "Project", v: atlasAPI + " · scope project · reference"},
					{k: "Base", fn: func() { body(c, "revision"); idChip(c, revRunbookBase); body(c, "· common base") }},
					{k: "This device", fn: func() { body(c, "revision"); idChip(c, revRunbookLocal); body(c, "· legion-pc · today 12:10") }},
					{k: "Remote", fn: func() { body(c, "revision"); idChip(c, revRunbookRemote); body(c, "· studio-mac · today 13:52") }},
				})
				ui.Row(c).Children(func() { ui.Spacer(c); iconButton(c, icMerge, "Open comparison", true) })
			})
			note(c, "An artifact record waits here only after its bytes are stored. A queued upload never appears in this Queue: see Artifacts · Uploads.")
		})
	})
}

func sideCard(c *ui.Context, head, sub string, lines []string, mark int, chosen bool) {
	card(c).Gap(sp2).Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			strong(c, head).Grow(1)
			subtle(c, sub)
		})
		ui.Column(c).Padding(sp2, sp3).Radius(radiusControl).Background(tk.Sunken).Gap(2).Children(func() {
			for i, l := range lines {
				t := mono(c, l)
				if i == mark {
					t.Background(tk.ConflictSoft)
				}
			}
		})
	})
}

func conflictPage(c *ui.Context) {
	pageHeader(c, "Resolve conflict", "Keep one whole side, or replace the document with new content. The result is saved here, then queued for publication.", nil)
	scopeBar(c, []scopeItem{
		{label: "Record", value: "rollback-runbook", id: conflictRec, icon: icFile},
		{label: "Project", value: atlasAPI, id: atlasAPIID, icon: icFolder},
		{label: "Kind", value: "context · reference"},
	}, nil)
	split(c, 1, 1, func() {
		sideCard(c, "This device · legion-pc", "revision "+shortID(revRunbookLocal)+" · today 12:10", []string{"# Rollback", "1. Scale atlas-api to 0 on staging.", "2. Restore the snapshot from 02:00.", "3. Run dotnet test before scaling up."}, 3, false)
		sideCard(c, "Remote · studio-mac", "revision "+shortID(revRunbookRemote)+" · today 13:52", []string{"# Rollback", "1. Scale atlas-api to 0 on staging.", "2. Restore the snapshot from 02:00.", "3. Page #atlas-oncall before scaling up."}, 3, true)
	})
	card(c).Children(func() {
		strong(c, "Choose the result")
		ui.Column(c).Gap(sp2).Children(func() {
			opt := func(on bool, label, detail string) {
				ui.Row(c).Gap(sp3).Padding(sp2, sp3).Radius(radiusControl).Border(1, func() ui.Color {
					if on {
						return tk.Accent
					}
					return tk.Border
				}()).AlignItems(ui.Center).Children(func() {
					radioDot(c, on)
					strong(c, label).Width(250)
					muted(c, detail).Grow(1)
				})
			}
			opt(false, "Keep this device's version", "Republishes legion-pc's text as the next revision")
			opt(true, "Keep studio-mac's version", "Replaces this device's text with the remote one")
			opt(false, "Replace with new content", "Write a merged document; eligible for Context records")
		})
		confirmFooter(c, confirmSpec{tokenLabel: "conflict ID", token: conflictTok, cancel: "Cancel", confirm: "Keep studio-mac's version"})
	})
}

func backupPage(c *ui.Context) {
	syncHeader(c, 2)
	ui.Grid(c).ColumnTracks(ui.Fr(1), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		stack(c, sp4, func() {
			card(c).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() { stepNumber(c, "1", toneOk); strong(c, "From Northwind Labs") })
				muted(c, "No uncertain publication · confirmed "+confirmed+" · read 14:05:10")
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() { stepNumber(c, "2", toneAccent); strong(c, "To a new directory") })
				ui.Row(c).Gap(sp2).Children(func() {
					v := "/home/dev/backups/northwind-2026-12-08"
					ui.TextInput(c, &v).Font(fontMono).Grow(1).Label("Destination")
					ui.Button(c, "Choose…")
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() { ico(c, icCheck, 13, tk.Ok); muted(c, "Does not exist yet · absolute path") })
			})
			card(c).Gap(sp2).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() { stepNumber(c, "3", toneAccent); strong(c, "Data scope") })
				scope := func(label string, t tone, items string) {
					col, _ := t.colors()
					ui.Row(c).Gap(sp2).AlignItems(ui.Start).Children(func() {
						ico(c, t.icon(), 14, col).Margin(2, 0, 0, 0)
						ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
							ui.Text(c, label).FontSize(fsBody).FontWeight(600)
							muted(c, items)
						})
					})
				}
				scope("Always included", toneOk, "Shared records with Context bodies, Projects, devices, provider definitions without values, Skill records, queue and conflict state, and published history to "+confirmed+".")
				on := true
				ui.Row(c).Gap(sp2).Padding(sp2).Radius(radiusControl).Background(tk.AccentSoft).AlignItems(ui.Start).Children(func() {
					ui.Checkbox(c, &on, "").Label("Include local-only data")
					ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
						ui.Text(c, "Local-only data on legion-pc").FontSize(fsBody).FontWeight(600)
						muted(c, "Device settings, device Context, Checkout bindings, Project subscriptions, endpoint overrides, upload state, pins, and the bytes of 3 artifacts not yet stored.")
					})
				})
				scope("Not copied: pulled from R2 again", toneNeutral, "Bytes of stored artifacts.")
				scope("Never included", toneBlocked, "Provider-held credential values, provider sessions, Git authentication, execution trust, shims, agent-delivery files, Skill installation receipts and installed Skill files.")
			})
		})
		card(c).Children(func() {
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() { stepNumber(c, "4", toneAttention); strong(c, "Plaintext exposure") })
			body(c, "Not encrypted. Anyone who can read the new directory can read:")
			exposure := func(head string, items [][2]string) {
				ui.Column(c).Padding(sp3).Radius(radiusControl).Background(tk.ConflictSoft).Gap(sp2).Children(func() {
					overline(c, head)
					for _, it := range items {
						ui.Column(c).Gap(1).Children(func() {
							ui.Text(c, it[0]).FontSize(fsBody).FontWeight(600)
							muted(c, it[1]).TextColor(tk.Text)
						})
					}
				})
			}
			exposure("EVERY BACKUP", [][2]string{
				{"Git history to " + confirmed, "Every commit, including any artifact bytes synced before schema 18, which the upgrade removes from the tree but not from history."},
				{"14 Context documents · env templates of 3 Projects", "As written, with any text people pasted into them."},
			})
			exposure("LOCAL-ONLY DATA · SELECTED", [][2]string{
				{"Run b14f0a6e, linked to " + ver(artBaseline, artBaseID), "npm run bench · \"Baseline before the CDN switch\" · 91ac3e2 on main, clean · legion-pc · 14 Sep 16:02"},
				{"3 unstored artifacts, 9.9 MB · 3 local-only Context documents", "Bytes and text as written."},
				{"2 Checkout paths · 1 endpoint override", "Paths and the override URI on legion-pc."},
			})
			ui.Row(c).Gap(sp2).Padding(sp3, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).AlignItems(ui.Center).Children(func() {
				ack := false
				ui.Checkbox(c, &ack, "I reviewed the plaintext exposure").Grow(1)
				ui.Button(c, "Cancel")
				ui.PrimaryButton(c, "Write backup").Disabled(true)
			})
		})
	})
}
