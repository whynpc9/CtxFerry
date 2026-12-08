package main

import "github.com/egoist/mygo/ui"

type art struct {
	name, id, project, kind, when string
	files, size                   string
	state                         string // stored, queued, local
	enc                           bool
	page                          string // hosted, queued, encrypted, never, local, before
	run                           string
}

var library = []art{
	{artReview, artReviewID, atlasAPI, "report", "today 13:40", "6 files", "412 KB", "stored", false, "hosted", ""},
	{artChecklist, artCheckID, atlasAPI, "report", "today 11:30", "1 file", "18 KB", "queued", false, "queued", ""},
	{artResults, artResultsID, atlasAPI, "result", "today 11:09", "14 files", "2.3 MB", "stored", false, "hosted", "latency-bench · exit 1"},
	{artOutput, artOutputID, atlasAPI, "trace", "today 11:09", "1 file", "4.2 MB", "stored", false, "never", "latency-bench · exit 1"},
	{artSession, artSessionID, atlasAPI, "trace", "today 10:15", "3 files", "9.8 MB", "local", false, "local", ""},
	{artThreat, artThreatID, atlasAPI, "report", "3 Dec", "2 files", "96 KB", "stored", true, "encrypted", ""},
	{artDataset, artDatasetID, atlasAPI, "fixture", "1 Dec", "240 files", "860 MB", "stored", false, "never", ""},
	{artPlan, artPlanID, atlasWeb, "report", "5 Oct", "1 file", "31 KB", "stored", false, "before", ""},
	{artBaseline, artBaseID, atlasWeb, "report", "14 Sep", "1 file", "86 KB", "local", false, "local", "local-only run"},
}

func storageChip(c *ui.Context, a art) {
	switch a.state {
	case "stored":
		if a.enc {
			chip(c, toneOk, icLock, "Stored, encrypted")
		} else {
			chipStored(c)
		}
	case "queued":
		chipQueued(c)
	default:
		chipLocal(c)
	}
}

// pageCell states whether a version has a hosted page, and if not, why,
// from durable facts only.
func pageCell(c *ui.Context, page string) {
	line := func(icon *ui.SVG, col ui.Color, s, why string) {
		ui.Column(c).Gap(1).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ico(c, icon, 12, col)
				ui.Text(c, s).FontSize(fsMeta).TextColor(col)
			})
			if why != "" {
				ui.Text(c, why).FontSize(fsMeta).TextColor(tk.Subtle).Margin(0, 0, 0, 17)
			}
		})
	}
	switch page {
	case "hosted":
		line(icGlobe, tk.Accent, "Hosted page live", "")
	case "queued":
		line(icClock, tk.Muted, "No hosted page", "not stored yet")
	case "encrypted":
		line(icLock, tk.Muted, "No hosted page", "encrypted")
	case "never":
		line(icBan, tk.Muted, "No hosted page", "kind has none")
	case "local":
		line(icLaptop, tk.Muted, "No hosted page", "this device only")
	case "before":
		line(icAlert, tk.Muted, "No hosted page", "not on the site")
	}
}

func libraryFilters(c *ui.Context, compact bool) {
	ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
		kind, run, st := "All kinds", "All runs", "All storage"
		q := ""
		ui.Select(c, &kind, []string{"All kinds", "report", "result", "trace", "fixture"}).Width(120).Label("Kind")
		ui.Select(c, &run, []string{"All runs", "latency-bench"}).Width(120).Label("Run")
		ui.Select(c, &st, []string{"All storage", "In the store", "Queued", "This device only"}).Width(134).Label("Storage")
		ui.TextInput(c, &q).Placeholder("Filter by name").Grow(1).Label("Name")
	})
}

func libraryTable(c *ui.Context, sel int, compact bool) {
	card(c).Padding(0).Gap(0).Children(func() {
		cols := []tcol{{"NAME", 0, false}, {"CONTENTS", 78, false}, {"STORAGE", 136, false}, {"PAGE", 122, false}}
		if compact {
			cols = []tcol{{"NAME", 0, false}, {"STORAGE", 136, false}, {"PAGE", 122, false}}
		}
		table(c, cols, len(library), sel, func(r, col int) {
			a := library[r]
			if compact && col > 0 {
				col++
			}
			switch col {
			case 0:
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).MinWidth(0).Children(func() {
					ico(c, kindIcon(a.kind), 14, tk.Muted).Tooltip(a.kind)
					ui.Column(c).Gap(1).MinWidth(0).Shrink(1).Children(func() {
						ui.Text(c, a.name).FontSize(fsBody).FontWeight(600)
						sub := a.kind + " · " + a.project + " · " + a.when
						if a.run != "" && a.run != "local-only run" {
							sub = a.kind + " · " + a.run
						}
						subtle(c, sub)
					})
				})
			case 1:
				ui.Column(c).Gap(1).Children(func() {
					body(c, a.size)
					subtle(c, a.files)
				})
			case 2:
				storageChip(c, a)
			case 3:
				pageCell(c, a.page)
			}
		})
		listFooter(c, "9 versions · newest version of each name, newest first", nil)
	})
}

func libraryPage(c *ui.Context, sel int, wide bool, inspector func()) {
	artifactsHead(c, "Library", "", "All Projects")
	libraryFilters(c, false)
	l, r := float32(2.05), float32(1)
	if wide {
		l = 1.12
	}
	ui.Grid(c).ColumnTracks(ui.Fr(l), ui.Fr(r)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		libraryTable(c, sel, wide)
		inspector()
	})
}

func inspHead(c *ui.Context, a art) {
	ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(28, 28).Radius(radiusControl).Background(tk.AccentSoft).Center().Shrink(0).Children(func() {
			ico(c, kindIcon(a.kind), 15, tk.Accent)
		})
		ui.Column(c).Grow(1).Gap(1).MinWidth(0).Children(func() {
			ui.Text(c, a.name).FontSize(fsSection).FontWeight(650)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				subtle(c, a.kind+" · "+a.project)
				idChip(c, a.id)
			})
		})
	})
}

func reviewInspector(c *ui.Context) {
	a := library[0]
	card(c).Gap(sp3).Children(func() {
		inspHead(c, a)
		ui.Row(c).Gap(6).Wrap().Children(func() { chipStored(c); chipPage(c) })
		body(c, "Module boundaries in atlas-api and three deepening candidates.")
		ui.Column(c).Gap(sp2).Children(func() {
			iconButton(c, icExternal, "Open in browser", true)
			ui.Row(c).Gap(sp2).Children(func() {
				iconButton(c, icFolderOp, "Local copy", false).Grow(1)
				iconButton(c, icDownload, "Download…", false).Grow(1)
			})
		})
		kvGrid(c, []kvRow{
			{k: "Created", v: "Today 13:40 · studio-mac"},
			{k: "Contents", v: "6 files · 412 KB · index.md"},
			{k: "Run", v: "Captured outside a run"},
			{k: "Versions", fn: func() { versionsCell(c) }},
			{k: "Readable by", v: "Cloudflare, and people the site's Access policy admits"},
		}).ColumnTracks(ui.Fixed(84), ui.Fr(1))
		ui.Column(c).Gap(4).Children(func() {
			subtle(c, "Hosted page")
			mono(c, "reports.northwind.dev/r/7d2a5e90-1c4b-4f86-b3d7-e82f06a91c45/index.html").FontSize(11).TextColor(tk.Accent)
		})
		ui.Row(c).Padding(sp2, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).Children(func() {
			dangerLink(c, "Delete this version…")
		})
	})
}

// versionsCell names the version count and opens the series' history. It
// sits in the inspector at both sizes, so history is reachable from the
// selected artifact, never only from a list footer.
func versionsCell(c *ui.Context) {
	ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
		body(c, "Newest of 3")
		linkButton(c, "History", icHistory)
	})
}

func dangerLink(c *ui.Context, label string) ui.Element {
	return ui.ButtonBase(c).Gap(5).Padding(4, 0).Cursor(ui.CursorPointer).Children(func() {
		ico(c, icTrash, 13, tk.Blocked)
		ui.Text(c, label).FontSize(fsBody).FontWeight(560).TextColor(tk.Blocked)
	})
}

func dangerButton(c *ui.Context, label string) ui.Element {
	return ui.ButtonBase(c).Gap(6).Padding(6, 14).Radius(radiusControl).Background(tk.Blocked).Cursor(ui.CursorPointer).AlignItems(ui.Center).Children(func() {
		ico(c, icTrash, 14, tk.Surface)
		ui.Text(c, label).FontSize(fsBody).FontWeight(560).TextColor(tk.Surface)
	})
}

func planInspector(c *ui.Context) {
	a := library[7]
	card(c).Gap(sp3).Children(func() {
		inspHead(c, a)
		ui.Row(c).Gap(6).Wrap().Children(func() { chipStored(c); chip(c, toneAttention, icAlert, "No hosted page") })
		toneNote(c, toneAttention, "Why there is no page", "The site was missing or not confirmed private when this version was uploaded. A page needs a new capture.")
		ui.Row(c).Gap(sp2).Children(func() {
			iconButton(c, icFolderOp, "Open local copy", true)
			iconButton(c, icDownload, "Download to folder…", false)
		})
		ui.Divider(c)
		strong(c, "To get a page, capture it again")
		muted(c, "After artifact store check passes, pull it and add it as a new version.")
		handoffBody(c, handoff2{
			commands: []string{
				cli(dataRoot, "artifact pull migration-plan@58c1e0b7", "--project atlas-web --to ~/tmp/mp"),
				cli(dataRoot, "artifact add ~/tmp/mp/migration-plan.md", "--project atlas-web"),
			},
		})
	})
}

// ---------- Runs ----------

type runRow struct{ label, cmd, exit, dur, variant, dev, when string }

var runs = []runRow{
	{runBench, "dotnet run --project bench/Atlas.Bench -c Release", "1", "5m 12s", "staging", "legion-pc", "today 11:04"},
	{"unit-tests", "dotnet test", "0", "1m 48s", "staging", "studio-mac", "today 09:12"},
	{runBench, "dotnet run --project bench/Atlas.Bench -c Release", "0", "4m 57s", "staging", "legion-pc", "5 Dec 18:20"},
	{"e2e-smoke", "npm run e2e", "0", "3m 05s", "no variant", "studio-mac", "4 Dec 10:41"},
}

func runsPage(c *ui.Context) {
	artifactsHead(c, "Runs", "", "All Projects")
	ui.Grid(c).ColumnTracks(ui.Fr(1.1), ui.Fr(1.15)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		card(c).Padding(0).Gap(0).Children(func() {
			table(c, []tcol{{"RUN", 0, false}, {"EXIT", 70, false}, {"WHEN", 92, true}}, len(runs), 0, func(r, col int) {
				x := runs[r]
				switch col {
				case 0:
					ui.Column(c).Gap(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							strong(c, x.label)
							subtle(c, x.variant+" · "+x.dev)
						})
						mono(c, x.cmd).FontSize(11).TextColor(tk.Muted)
					})
				case 1:
					chipExit(c, x.exit)
				case 2:
					ui.Column(c).Gap(1).AlignItems(ui.End).Children(func() {
						body(c, x.when)
						subtle(c, x.dur)
					})
				}
			})
			listFooter(c, "4 runs · newest first · atlas-api and atlas-web", nil)
		})
		card(c).Gap(sp3).Children(func() {
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(28, 28).Radius(radiusControl).Background(tk.AccentSoft).Center().Shrink(0).Children(func() { ico(c, icPlay, 14, tk.Accent) })
				ui.Column(c).Grow(1).Gap(1).Children(func() {
					h2(c, runBench)
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() { subtle(c, "atlas-api · run"); idChip(c, runBenchID) })
				})
				chipExit(c, "1")
			})
			kvGrid(c, []kvRow{
				{k: "Command", v: "dotnet run --project bench/Atlas.Bench -c Release", mono: true},
				{k: "Ran", v: "Today 11:04:07 → 11:09:19 · 5m 12s"},
				{k: "Variant · uses", fn: func() { body(c, "staging"); subtle(c, "·"); mono(c, resPG) }},
				{k: "Revision", fn: func() { mono(c, runBenchRev); body(c, "on staging/preview"); chip(c, toneAttention, icPencil, "Dirty") }},
				{k: "Device", v: "legion-pc · linux/amd64"},
				{k: "Fixture input", fn: func() {
					linkButton(c, "bench-dataset@a1f04c87", icArrowR).Tooltip("Opens the Library with this artifact selected; Back returns here")
				}},
				{k: "Summary", fn: func() { body(c, "p95 up 18% against 5 Dec."); linkButton(c, "Edit", nil) }},
			}).ColumnTracks(ui.Fixed(104), ui.Fr(1))
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					overline(c, "PRODUCED · 2").Grow(1)
					linkButton(c, "Library, filtered by this run", icArrowR)
				})
				prod := func(a art) {
					ui.Row(c).Gap(sp2).Padding(sp2, sp3).Radius(radiusControl).Background(tk.Sunken).AlignItems(ui.Center).Children(func() {
						ico(c, kindIcon(a.kind), 14, tk.Muted)
						ui.Column(c).Grow(1).Gap(1).Children(func() {
							ui.Text(c, a.name).FontSize(fsBody).FontWeight(560)
							subtle(c, a.kind+" · "+a.files+" · "+a.size)
						})
						pageCell(c, a.page)
					})
				}
				prod(library[2])
				prod(library[3])
			})
		})
	})
}

// ---------- Uploads ----------

func uploadsPage(c *ui.Context) {
	artifactsHead(c, "Uploads", "", "")
	ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
		muted(c, "Every artifact on this device that is not stored. Store")
		pill(c, toneOk, "Configured")
		muted(c, "· last site check")
		pill(c, toneAttention, "Unverified · 11:30")
		ui.Spacer(c)
		linkButton(c, "Store", icArrowR)
	})
	card(c).Padding(0).Gap(0).Children(func() {
		ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).Children(func() {
			ico(c, icClock, 15, tk.Pending)
			h2(c, "Queued · 1").Grow(1)
			iconButton(c, icUpload, "Upload all queued", false)
		})
		ui.Row(c).Padding(sp3, sp4).Gap(sp3).AlignItems(ui.Start).Children(func() {
			ico(c, icFile, 15, tk.Muted).Margin(2, 0, 0, 0)
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					verLabel(c, artChecklist, artCheckID)
					subtle(c, "report · atlas-api · 1 file · 18 KB · today 11:30")
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ico(c, icAlert, 13, tk.Blocked)
					ui.Text(c, "Last error").FontSize(fsMeta).FontWeight(600).TextColor(tk.Blocked)
					muted(c, "could not upload a blob: context deadline exceeded")
				})
			})
			iconButton(c, icUpload, "Upload now", true)
		})
	})
	card(c).Padding(0).Gap(0).Children(func() {
		ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).Children(func() {
			ico(c, icLaptop, 15, tk.Muted)
			h2(c, "On this device only · 2")
			muted(c, "· one at a time, after a review · no bulk upload").Grow(1)
		})
		localRow := func(sel bool, a art, sub, run string) {
			ui.Row(c).Padding(sp3, sp4).Gap(sp3).AlignItems(ui.Start).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).Children(func() {
				ico(c, kindIcon(a.kind), 15, tk.Muted).Margin(2, 0, 0, 0)
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
						verLabel(c, a.name, a.id)
						subtle(c, sub)
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ico(c, icPlay, 12, tk.Muted)
						muted(c, run)
					})
				})
				ui.Button(c, "Upload…")
			})
		}
		localRow(false, library[8], "report · atlas-web · 1 file · 86 KB · 14 Sep", "Linked run b14f0a6e is local-only: npm run bench · exit 0")
		localRow(false, library[4], "trace · atlas-api · 3 files · 9.8 MB · today 10:15", "No linked run")
		ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Start).Children(func() {
			ico(c, icInfo, 14, tk.Muted).Margin(1, 0, 0, 0)
			muted(c, "CtxFerry records no reason an artifact is local. One captured with --local and one migrated from an older catalog look the same, and some were kept local on purpose, so Upload all queued never includes them.").Grow(1).Shrink(1)
		})
	})
	note(c, "Stored artifacts are not listed here. An artifact record enters Sync · Queue only after its bytes are stored.")
}

// ---------- Upload one local artifact ----------

func uploadReviewPage(c *ui.Context) {
	artifactsHead(c, "Uploads", "", "")
	ui.Grid(c).ColumnTracks(ui.Fr(1.35), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		previewPanelWith(c, "Upload "+ver(artBaseline, artBaseID)+" from atlas-web", "This version leaves this device: its bytes go to R2 and its record syncs.", []effect{
			{toneAttention, "Bytes", "1 file · 86 KB to the blob bucket northwind-ctx-blobs. Not encrypted (the store's default), so Cloudflare can read it."},
			{toneAttention, "Record", "Becomes shared once its bytes are stored, then syncs. Anyone with access to the sync repository can read it."},
			{toneAttention, "Linked run", "Run b14f0a6e, kept only on this device until now, becomes shared in the same step."},
			{toneAccent, "Hosted page", "Goes live on reports.northwind.dev only if a site check passes first. People the Access policy admits can read it."},
			{toneNeutral, "Stays here", ver(artSession, artSessionID) + ". Nothing else is uploaded."},
		}, nil, func() {
			ui.Row(c).Gap(sp2).Padding(sp3, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).AlignItems(ui.Center).Children(func() {
				muted(c, "Cancel keeps this version and its run on this device.").Grow(1)
				ui.Button(c, "Cancel")
				iconButton(c, icUpload, "Upload "+ver(artBaseline, artBaseID), true)
			})
		}, effectRows)
		card(c).Children(func() {
			cardHeader(c, icPlay, "Run that becomes shared", "Local-only run linked to this version", nil)
			kvGrid(c, []kvRow{
				{k: "Run", fn: func() { idChip(c, runMigID); subtle(c, "no label") }},
				{k: "Command", v: "npm run bench", mono: true},
				{k: "Exit", fn: func() { chipExit(c, "0") }},
				{k: "Ran", v: "14 Sep 16:02 · 2m 40s"},
				{k: "Revision", fn: func() { mono(c, "91ac3e2"); body(c, "on main · clean") }},
				{k: "Device", v: "legion-pc · linux/amd64"},
				{k: "Summary", v: "Baseline before the CDN switch"},
			}).ColumnTracks(ui.Fixed(84), ui.Fr(1))
		})
	})
}

// ---------- Upload receipt ----------

func uploadReceiptPage(c *ui.Context) {
	artifactsHead(c, "Uploads", "", "")
	ui.Grid(c).ColumnTracks(ui.Fr(1.5), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		receiptPanel(c, receipt{
			meta:    "atlas-web · report · 14:26:05",
			heading: ver(artBaseline, artBaseID) + " stored · hosted page live",
			rows: []kvRow{
				{k: "Version", fn: func() { verLabel(c, artBaseline, artBaseID); subtle(c, "report · atlas-web") }},
				{k: "Stored", v: "perf-baseline.md · 86 KB in northwind-ctx-blobs · 14:26:04"},
				{k: "Site check", fn: func() {
					pill(c, toneOk, "Protected · 14:26:03")
					subtle(c, "upload checks again when the last pass is over 24h old")
				}},
				{k: "Hosted page", fn: func() {
					ui.Column(c).Gap(4).AlignItems(ui.Start).Children(func() {
						pill(c, toneOk, "Live")
						mono(c, "reports.northwind.dev/r/f3d27a90-4e61-4c08-b9a5-82c1e6f0d7b4/perf-baseline.html")
					})
				}},
				{k: "Run now shared", fn: func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() { idChip(c, runMigID); body(c, "npm run bench · exit 0") })
						subtle(c, "91ac3e2 on main, clean · legion-pc · 14 Sep 16:02")
						subtle(c, "Its record is shared and in the outbox with the artifact.")
					})
				}},
				{k: "Warnings", v: "None"},
			},
			ev: evidence{
				written: "Stored 14:26:04", writtenDetail: "Blobs, tree and hosted page",
				read: "Read back 14:26:05", readDetail: "State stored · both records shared",
				published: "Queued", pubDetail: "Artifact and run records in the outbox", pubTone: tonePending,
			},
		})
		stack(c, sp4, func() {
			card(c).Children(func() {
				cardHeader(c, icInbox, "Still not stored", "", nil)
				ui.Column(c).Dividers(1, tk.Border).Children(func() {
					left := func(n, id, s string, ch func()) {
						ui.Row(c).Gap(sp2).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Gap(1).Children(func() { verLabel(c, n, id); subtle(c, s) })
							ch()
						})
					}
					left(artChecklist, artCheckID, "report · atlas-api", func() { chipQueued(c) })
					left(artSession, artSessionID, "trace · atlas-api", func() { chipLocal(c) })
				})
			})
		})
	})
}

// ---------- Store ----------

func storeConfig(c *ui.Context) {
	card(c).Children(func() {
		cardHeader(c, icCloud, "Artifact store", "Workspace record · shared through sync", func() { pill(c, toneOk, "Configured") })
		kvGrid(c, []kvRow{
			{k: "Account", v: r2Account, mono: true},
			{k: "Blob bucket", v: blobBucket, mono: true},
			{k: "Access key ID", v: srcR2Key, mono: true},
			{k: "Secret key", v: srcR2Secret, mono: true},
			{k: "Site", fn: func() {
				ui.Column(c).Gap(2).Children(func() { mono(c, siteBucket); mono(c, siteURL).TextColor(tk.Accent) })
			}},
			{k: "Encryption", fn: func() {
				ui.Column(c).Gap(2).Children(func() {
					mono(c, ageRecip[:31])
					mono(c, ageRecip[31:])
					subtle(c, "Not the default · identity from")
					mono(c, srcAgeID)
				})
			}},
		}).ColumnTracks(ui.Fixed(104), ui.Fr(1))
		note(c, "Credentials are provider references. Values are read on each device through its own provider login and never shown.")
		ui.Row(c).Children(func() {
			iconButton(c, icTerminal, "Replace configuration…", false).Tooltip("artifact store set is a terminal handoff built from these values")
		})
	})
}

func storePage(c *ui.Context) {
	artifactsHead(c, "Store", "", "")
	ui.Grid(c).ColumnTracks(ui.Fr(1), ui.Fr(1.12)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		storeConfig(c)
		stack(c, sp4, func() {
			card(c).Children(func() {
				cardHeader(c, icShield, "Check now · results", "artifact store check · 5 Oct 10:41:15 · this session only", func() {
					iconButton(c, icSync, "Check now", true)
				})
				facts(c, func() {
					fact(c, "Blob bucket", func() { pill(c, toneOk, "Read/write ok") }, "Probe written, read and deleted")
					fact(c, "Report site", func() { pill(c, toneBlocked, "Public") }, "Served the canary to an anonymous request")
					fact(c, "Encryption identity", func() { pill(c, toneOk, "Readable") }, "Matches the recipient")
				})
				toneNote(c, toneBlocked, "Problem, as the check reports it", "the site served a file to an anonymous request; protect reports.northwind.dev with a Cloudflare Access application before publishing reports")
			})
			card(c).Children(func() {
				cardHeader(c, icGlobe, "Recommended: protect the site", "Last site check on this device survives a restart: Public · 10:41", nil)
				muted(c, "Until a check passes, reports are stored without pages. A page then needs a new capture.")
				ui.Column(c).Gap(4).Children(func() {
					for i, s := range []string{"Disable the r2.dev public URL of " + siteBucket, "Add an Access application covering reports.northwind.dev", "Add the Response Header Transform Rule (CSP sandbox)", "Check now: protected"} {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							stepNumber(c, itoa(i+1), toneAccent).Size(20, 20)
							body(c, s)
						})
					}
				})
				ui.Row(c).Children(func() { linkButton(c, "Cloudflare setup guide", icExternal) })
			})
		})
	})
}

func storeMissingPage(c *ui.Context) {
	artifactsHead(c, "Store", "", "")
	banner(c, toneAttention, "artifact-store-missing", "No artifact store is configured for Northwind Labs. artifact add and exec --run still capture here and report the artifact queued, with a warning.", nil)
	ui.Grid(c).ColumnTracks(ui.Fr(1.3), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		handoffCard(c, handoff2{
			title: "Configure the store in a terminal",
			why:   "Replaces the whole configuration. Values in <> are yours to fill in.",
			prereqs: []prereq{
				{toneAccent, "Two R2 buckets: blobs, and a separate one for the report site."},
				{toneAccent, "An R2 API token with Object Read & Write on both, saved in a provider."},
				{toneAccent, "Optional: an age identity (AGE-SECRET-KEY-1…) saved as a provider item, with its age1… recipient."},
			},
			commands: []string{cli(dataRoot, "artifact store set", "--account <account-id> --bucket <blob-bucket>", "--access-key-id-from bitwarden://"+provBW+"/<item-uuid>", "--secret-access-key-from bitwarden://"+provBW+"/<item-uuid>", "--site-bucket <site-bucket> --site-url https://<domain>/", "--encryption-recipient <age1-recipient>", "--encryption-identity-from bitwarden://"+provBW+"/<item-uuid>")},
			after:    "Then Refresh, and Check now.",
		})
		stack(c, sp4, func() {
			handoffCard(c, handoff2{
				title:    "No provider " + provBW + " yet?",
				why:      "Add it first. Sign in where bw unlock exported BW_SESSION.",
				steps:    []string{"1  Add the provider", "2  Adopt the bw session"},
				commands: []string{cli(dataRoot, "provider add "+provBW, "--provider bitwarden --method personal"), cli(dataRoot, "provider login "+provBW)},
			})
		})
	})
}

// ---------- Retention ----------

func retentionControls(c *ui.Context, project string, disabled bool) {
	card(c).Children(func() {
		cardHeader(c, icScissors, "Prune one Project", "Deletes versions of one kind older than a cutoff. Retention never runs by itself.", nil)
		ui.Row(c).Gap(sp3).AlignItems(ui.End).Children(func() {
			p, k, a := project, "trace", "30 days"
			field := func(label string, fn func()) {
				ui.Column(c).Gap(6).Children(func() { muted(c, label); fn() })
			}
			field("Project", func() {
				ui.Select(c, &p, []string{"All Projects", atlasAPI, atlasWeb}).Width(180).Label("Project")
			})
			field("Kind", func() { ui.Select(c, &k, []string{"trace", "result", "report", "fixture"}).Width(120).Label("Kind") })
			field("Older than", func() { ui.Select(c, &a, []string{"7 days", "30 days", "90 days"}).Width(120).Label("Older than") })
			ui.Spacer(c)
			iconButton(c, icEye, "Preview prune", !disabled).Disabled(disabled)
		})
		if disabled {
			toneNote(c, toneUnknown, "Choose one Project to preview", "All Projects is not a prune scope. A preview and its token cover exactly one Project, one kind and the versions that match.")
		}
	})
}

func gcCard(c *ui.Context) {
	handoffCard(c, handoff2{
		title:    "Reclaim blobs Workspace-wide",
		why:      "A sync round first, then it deletes blobs and site pages no live artifact uses once they are 7 days old.",
		commands: []string{cli(dataRoot, "artifact gc --dry-run"), cli(dataRoot, "artifact gc")},
		steps:    []string{"1  See what it would delete", "2  Delete"},
		after:    "Refresh shows usage after gc.",
	})
}

func retentionPage(c *ui.Context) {
	artifactsHead(c, "Retention", "", "")
	retentionControls(c, "All Projects", true)
	gcCard(c)
}

type pv struct{ id, name, when, size string }

var pruneSet = []pv{
	{"e1a7c3d0", artOutput, "6 Nov 18:31", "512 MB"}, {"5b20f9e4", artOutput, "4 Nov 18:28", "398 MB"}, {"c93d1a75", artOutput, "2 Nov 18:30", "405 MB"},
	{"07f4b8e2", "nightly-profile", "1 Nov 02:10", "96 MB"}, {"a4c61e09", artOutput, "30 Oct 18:26", "377 MB"}, {"3e8d0b51", artOutput, "28 Oct 18:29", "391 MB"},
	{"9f2c7a36", "nightly-profile", "25 Oct 02:10", "88 MB"}, {"d6b05e18", artOutput, "23 Oct 18:31", "260 MB"}, {"62e9f3c4", artOutput, "19 Oct 18:24", "214 MB"},
	{"b8a14d07", artOutput, "14 Oct 18:22", "188 MB"}, {"4d3f6c92", "nightly-profile", "11 Oct 02:10", "79 MB"}, {"f05a2e81", artOutput, "6 Oct 09:52", "112 MB"},
}

func pruneList(c *ui.Context, receipt bool) {
	tracks := []ui.Track{ui.Fr(1), ui.Fr(1)}
	if receipt {
		tracks = tracks[:1]
	}
	ui.Grid(c).ColumnTracks(tracks...).GapX(sp4).GapY(0).Children(func() {
		for _, v := range pruneSet {
			ui.Row(c).Gap(sp2).Padding(6, 0).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).AlignItems(ui.Center).Children(func() {
				if receipt {
					ico(c, icCheckCircle, 13, tk.Ok)
				} else {
					ico(c, icActivity, 13, tk.Muted)
				}
				ui.Text(c, v.name).FontSize(fsBody).FontWeight(560)
				mono(c, v.id).FontSize(11).TextColor(tk.Subtle)
				ui.Spacer(c)
				subtle(c, v.when)
				ui.Text(c, v.size).FontSize(fsMeta).TextColor(tk.Muted).Width(52).TextAlign(ui.End)
			})
		}
	})
}

func retentionPreviewPage(c *ui.Context) {
	artifactsHead(c, "Retention", "", "")
	retentionControls(c, atlasAPI, false)
	previewPanel(c, "Delete 12 trace versions from atlas-api", "12 traces created before 8 Nov 14:28, 3.1 GB across them. Traces never get a hosted page, so there are no pages to remove. Each version is deleted on its own and cannot be undone.",
		nil, nil, func() {
			pruneList(c, false)
			note(c, "A new trace newer than the cutoff keeps this preview valid. If a matching version is added or deleted meanwhile, the token is stale: preview again.")
			dangerFooter(c, prunePrev, "Delete these 12")
		})
}

func pruneReceiptPage(c *ui.Context) {
	artifactsHead(c, "Retention", "", "")
	ui.Grid(c).ColumnTracks(ui.Fr(1.2), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		ui.Row(c).Radius(radiusCard).Border(1, tk.Border).Background(tk.Surface).Clip().Children(func() {
			ui.Box(c).Width(4).FillHeight().Background(tk.Ok)
			ui.Column(c).Grow(1).Padding(sp4).Gap(sp3).Children(func() {
				receiptOverline(c, toneOk, "atlas-api · trace · older than 30 days · 14:31:50")
				ui.Column(c).Gap(2).Children(func() {
					h2(c, "12 of 12 versions deleted")
					muted(c, "3.1 GB across the deleted versions · token 7c1e93a4")
				})
				pruneList(c, true)
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					ico(c, icGlobe, 14, tk.Muted)
					muted(c, "No hosted pages to remove: traces never get one. No warnings.")
				})
				evidenceStrip(c, evidence{
					written: "Deleted 14:31:50", writtenDetail: "12 tombstones",
					read: "Read back 14:31:52", readDetail: "None of the 12 listed",
					published: "Queued", pubDetail: "12 tombstones in the outbox", pubTone: tonePending,
				})
			})
		})
		gcCard(c)
	})
}

// ---------- Delete one version ----------

func deleteReviewPage(c *ui.Context) {
	artifactsHead(c, "Library", "", "All Projects")
	ui.Grid(c).ColumnTracks(ui.Fr(1), ui.Fr(1.35)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		card(c).Gap(sp3).Children(func() {
			inspHead(c, art{name: artResults, id: "9b3e57c1-a2d4-4e60-b18f-6c07d9e2a3f5", kind: "result", project: atlasAPI})
			ui.Row(c).Gap(6).Wrap().Children(func() { chipStored(c); chipPage(c) })
			kvGrid(c, []kvRow{
				{k: "Version", v: "Older of 2 · 5 Dec 18:25"},
				{k: "Run", v: "latency-bench · exit 0 · 5 Dec"},
				{k: "Contents", v: "12 files · 1.9 MB"},
			}).ColumnTracks(ui.Fixed(76), ui.Fr(1))
			muted(c, "The newer version from today stays, and latest keeps pointing at it.")
		})
		previewPanelWith(c, "Delete latency-bench-results@9b3e57c1", "One version of atlas-api. This cannot be undone.", []effect{
			{toneBlocked, "Record", "Deleted here; a tombstone syncs to every device."},
			{toneBlocked, "Hosted page", "Its pages under r/9b3e57c1-…/ are removed and the Project index rewritten, if the site bucket answers."},
			{toneAttention, "Blobs", "Those no other version uses become unreferenced. artifact gc deletes each one once its own modification time is over 7 days old."},
			{toneNeutral, "Run", "latency-bench of 5 Dec stays, without this output."},
		}, nil, func() {
			note(c, "The record is deleted first. If removing the pages fails, the receipt shows the core's warning and the pages may stay reachable.")
			dangerFooter(c, "", "Delete this version")
		}, effectRows)
	})
}

// dangerFooter closes an irreversible review: the token it confirms
// against, if any, then Cancel and the destructive action in red.
func dangerFooter(c *ui.Context, token, label string) {
	ui.Row(c).Gap(sp2).Padding(sp3, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).AlignItems(ui.Center).Children(func() {
		if token != "" {
			confirmToken(c, confirmSpec{tokenLabel: "preview token", token: token})
		}
		ui.Spacer(c)
		ui.Button(c, "Cancel")
		dangerButton(c, label)
	})
}

// ---------- Delete receipt: site pages not removed ----------

func deleteReceiptPage(c *ui.Context) {
	artifactsHead(c, "Library", "", "All Projects")
	ui.Grid(c).ColumnTracks(ui.Fr(1.4), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		ui.Row(c).Radius(radiusCard).Border(1, tk.Border).Background(tk.Surface).Clip().Children(func() {
			ui.Box(c).Width(4).FillHeight().Background(tk.Conflict)
			ui.Column(c).Grow(1).Padding(sp4).Gap(sp3).Children(func() {
				receiptOverline(c, toneAttention, "atlas-api · result · 14:06:20")
				h2(c, "Version deleted. Site cleanup incomplete.")
				muted(c, "latency-bench-results@9b3e57c1 is deleted here. Removing its site pages returned an error, so some or all of them may remain.")
				toneNote(c, toneAttention, "Site cleanup warning",
					"the artifact is deleted, but its site pages remain until artifact gc can reach the store: could not remove the artifact's site pages: context deadline exceeded")
				ui.Column(c).Gap(sp2).Children(func() {
					line := func(icon *ui.SVG, col ui.Color, head, text string) {
						ui.Row(c).Gap(sp2).AlignItems(ui.Start).Children(func() {
							ico(c, icon, 14, col).Margin(2, 0, 0, 0)
							ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
								ui.Text(c, head).FontSize(fsBody).FontWeight(600)
								muted(c, text)
							})
						})
					}
					line(icCheckCircle, tk.Ok, "Record", "Deleted here and not listed in this Library. Its tombstone is in the outbox.")
					line(icAlert, tk.Conflict, "Site pages", "reports.northwind.dev/r/9b3e57c1-…/ may still be reachable, and the Project index may still list it.")
					line(icClock, tk.Pending, "Cleanup", "Once the store responds, artifact gc --dry-run lists which unused pages and blobs are eligible: each object by its own modification time, over 7 days old.")
				})
				evidenceStrip(c, evidence{
					written: "Deleted 14:06:20", writtenDetail: "Tombstone saved here",
					read: "Read back 14:06:22", readDetail: "Not listed in the Library",
					published: "Queued", pubDetail: "Tombstone in the outbox", pubTone: tonePending,
				})
			})
		})
		gcCard(c)
	})
}
