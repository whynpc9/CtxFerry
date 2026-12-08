package main

import "github.com/egoist/mygo/ui"

// ---------- Identity ----------

func tagChip(c *ui.Context, t string, implicit, removable bool) {
	ui.Row(c).Gap(5).Padding(3, 8, 3, 9).Radius(radiusPill).Background(tk.Surface).Border(1, tk.BorderStrong).AlignItems(ui.Center).Shrink(0).Children(func() {
		ico(c, icTag, 12, tk.Muted)
		ui.Text(c, t).Font(fontMono).FontSize(fsMono)
		if implicit {
			subtle(c, "implicit")
		}
		if removable {
			ico(c, icX, 12, tk.Muted).Label("Remove tag " + t)
		}
	})
}

func identityPage(c *ui.Context) {
	deviceHead(c, "Identity", "")
	split(c, 1.1, 1, func() {
		stack(c, sp4, func() {
			card(c).Children(func() {
				cardHeader(c, icLaptop, deviceName, "This device", nil)
				kvGrid(c, []kvRow{
					{k: "Device ID", v: deviceID, mono: true},
					{k: "OS / arch", v: deviceOSArc},
					{k: "Tags", fn: func() {
						tagChip(c, "linux", true, false)
						tagChip(c, "linux/amd64", true, false)
						tagChip(c, "gpu-cuda", false, true)
						tagChip(c, "docker", false, true)
					}},
				}).ColumnTracks(ui.Fixed(96), ui.Fr(1))
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					v := "bench-host"
					ui.TextInput(c, &v).Font(fontMono).Grow(1).Label("New tag")
					ui.Button(c, "Review…")
				})
			})
			previewPanelWith(c, "Add tag bench-host to legion-pc", "", []effect{
				{toneAccent, "Effect", "Listed in legion-pc's device summary, which context inject prints."},
				{toneNeutral, "Never gates", "Tags describe capabilities. They never decide where a command runs."},
				{tonePending, "Sync", "Queued with the device record until the sync service publishes it."},
			}, nil, func() {
				plainFooter(c, "Cancel writes nothing.", "Cancel", "Add tag")
			}, effectRows)
		})
		card(c).Children(func() {
			cardHeader(c, icUser, "Other devices in Northwind Labs", "From each device's synced summary", nil)
			ui.Row(c).Gap(sp3).Padding(sp3).Radius(radiusControl).Background(tk.Sunken).AlignItems(ui.Start).Children(func() {
				ico(c, icLaptop, 16, tk.Muted).Margin(2, 0, 0, 0)
				ui.Column(c).Grow(1).Gap(6).Children(func() {
					ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
						strong(c, macName)
						subtle(c, macOSArc)
						idChip(c, macID)
					})
					ui.Row(c).Gap(6).Wrap().Children(func() {
						tagChip(c, "darwin", true, false)
						tagChip(c, "darwin/arm64", true, false)
						tagChip(c, "macos-gui", false, false)
					})
					muted(c, "Summary updated today 13:40")
				})
			})
			note(c, "When a summary was last updated is not a presence signal: it says nothing about whether studio-mac is online.")
		})
	})
}

// ---------- Shims ----------

func shimTable(c *ui.Context, compact bool) {
	card(c).Padding(0).Gap(0).Children(func() {
		ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).Children(func() {
			h2(c, "Shims · 2").Grow(1)
			subtle(c, "Resolution in the desktop's environment")
		})
		compact = true
		cols := []tcol{{"PROGRAM", 72, false}, {"SERVES · RESOLVES TO", 0, false}, {"ROUTED", 112, false}}
		rows := [][]string{
			{"dotnet", "atlas-api: dotnet test", shimDir + "/dotnet", "yes"},
			{"npm", "atlas-web: npm test", "/home/dev/.nvm/versions/node/v22.11.0/bin/npm", "no"},
		}
		table(c, cols, 2, -1, func(r, col int) {
			x := rows[r]
			if compact && col == 2 {
				col = 3
			}
			switch col {
			case 0:
				mono(c, x[0]).FontWeight(600).FontSize(fsBody)
			case 1:
				if compact {
					ui.Column(c).Gap(2).MinWidth(0).Children(func() {
						body(c, x[1])
						mono(c, x[2]).FontSize(11).TextColor(tk.Muted)
					})
				} else {
					body(c, x[1])
				}
			case 2:
				mono(c, x[2]).FontSize(11).TextColor(tk.Muted)
			case 3:
				if x[3] == "yes" {
					chipRouted(c)
				} else {
					chipNotRout(c)
				}
			}
		})
		listFooter(c, "Rules without a shim: none", nil)
	})
}

// shimFacts is shim status as ShimStatus reports it, the same card at both
// window sizes.
func shimFacts(c *ui.Context) {
	card(c).Padding(sp3, sp4).Gap(sp2).Children(func() {
		ui.Row(c).Gap(sp2).Wrap().AlignItems(ui.Center).Children(func() {
			pill(c, toneOk, "Enabled · directory present").Tooltip("Shims, read 14:44:20")
			pill(c, toneOk, "On PATH at launch, 14:41").Tooltip("As the desktop saw PATH when it launched")
			mono(c, shimDir).FontSize(11).TextColor(tk.Muted)
		})
	})
}

func shimsPage(c *ui.Context) {
	deviceHead(c, "Shims", "")
	split(c, 1.3, 1, func() {
		stack(c, sp4, func() {
			shimFacts(c)
			shimTable(c, false)
			npmNotRouted(c)
		})
		shimsOffCard(c)
	})
}

// npmNotRouted is the routing finding with its read-only check, the same
// card at both window sizes.
func npmNotRouted(c *ui.Context) {
	card(c).Padding(sp3, sp4).Gap(sp2).Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			ico(c, icRoute, 14, tk.Conflict)
			strong(c, "npm is not routed")
			subtle(c, "atlas-web's npm test runs without its env here").Grow(1)
		})
		muted(c, "Observed: nvm's bin directory precedes the shim directory in the launch PATH. Recommended: load nvm above the # ctxferry:shims:begin block, then relaunch the desktop.")
		cmdBlock(c, cli(dataRoot, "shim status"))
	})
}

// shimsOffCard is the disable handoff, drawn wherever shim status is, at
// both window sizes: a dry run first, then the change.
func shimsOffCard(c *ui.Context) {
	handoffCard(c, handoff2{
		title:    "Turn shims off in a terminal",
		why:      "Removes the shim directory and the PATH block in ~/.zshrc.",
		steps:    []string{"1  See the change", "2  Apply"},
		commands: []string{cli(dataRoot, "shim disable --profile ~/.zshrc", "--dry-run"), cli(dataRoot, "shim disable --profile ~/.zshrc")},
		after:    "The desktop's PATH is fixed at launch: relaunch it, then Refresh.",
	})
}

// shimsDisabledPage is Shims before they are enabled: the rules exist, the
// shims do not, and turning them on is a terminal handoff.
func shimsDisabledPage(c *ui.Context) {
	deviceHead(c, "Shims", "")
	split(c, 1.3, 1, func() {
		stack(c, sp4, func() {
			card(c).Children(func() {
				facts(c, func() {
					fact(c, "Shims", func() { pill(c, toneUnknown, "Disabled") }, "No shim directory")
					fact(c, "Directory", func() { pill(c, toneUnknown, "Absent") }, shimDir)
					fact(c, "On PATH", func() { pill(c, toneUnknown, "No") }, "As the desktop saw it at launch")
				})
			})
			card(c).Padding(0).Gap(0).Children(func() {
				ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).Children(func() {
					h2(c, "Rules that would use a shim · 2").Grow(1)
				})
				table(c, []tcol{{"PROGRAM", 72, false}, {"RULE", 0, false}, {"ROUTED", 112, false}}, 2, -1, func(r, col int) {
					x := [][2]string{{"dotnet", "atlas-api: dotnet test"}, {"npm", "atlas-web: npm test"}}[r]
					switch col {
					case 0:
						mono(c, x[0]).FontWeight(600).FontSize(fsBody)
					case 1:
						body(c, x[1])
					case 2:
						chipNotRout(c)
					}
				})
				listFooter(c, "Bare commands run without the Project's env until shims are on", nil)
			})
		})
		handoffCard(c, handoff2{
			title:    "Turn shims on in a terminal",
			why:      "Creates the shims and the PATH block in ~/.zshrc.",
			steps:    []string{"1  See the change", "2  Apply"},
			commands: []string{cli(dataRoot, "shim enable --profile ~/.zshrc", "--dry-run"), cli(dataRoot, "shim enable --profile ~/.zshrc")},
			after:    "Relaunch the desktop from a terminal, then Refresh: each program shows Routed or why not.",
		})
	})
}

// ---------- Agent delivery ----------

func agentPage(c *ui.Context) {
	deviceHead(c, "Agent delivery", "")
	card(c).Children(func() {
		cardHeader(c, icBot, "What agents receive on this device", "Read from the files; the desktop writes none of them", func() {
			pill(c, toneOk, "Active: instructions only")
		})
		ui.Grid(c).ColumnTracks(ui.Fr(1), ui.Fr(1)).GapX(sp6).Children(func() {
			facts(c, func() {
				fact(c, "CtxFerry Skill", func() { pill(c, toneOk, "Installed") }, "~/.agents/skills/ctxferry")
				fact(c, "SessionStart hook", func() { pill(c, toneUnknown, "Not present") }, "~/.claude/settings.json")
			})
			facts(c, func() {
				fact(c, "Codex instructions", func() { pill(c, toneOk, "Block present") }, "~/.codex/AGENTS.md")
				fact(c, "Claude instructions", func() { pill(c, toneOk, "Block present") }, "~/.claude/CLAUDE.md")
			})
		})
		note(c, "Instruction blocks sit between <!-- ctxferry:begin --> and <!-- ctxferry:end -->. ~/.claude/skills links to the Skill. There is no instructions-only removal.")
	})
	split(c, 1, 1, func() {
		handoffCard(c, handoff2{
			title:    "Add the Claude Code hook",
			why:      "Runs context inject at session start.",
			steps:    []string{"1  See the change", "2  Apply"},
			commands: []string{cli(dataRoot, "hook install claude-code --dry-run"), cli(dataRoot, "hook install claude-code")},
			after:    "Refresh shows Active: instructions and hook.",
		})
		handoffCard(c, handoff2{
			title:    "Remove everything",
			why:      "Removes the Skill, both instruction blocks and any hook.",
			steps:    []string{"1  See the change", "2  Apply"},
			commands: []string{cli(dataRoot, "skill bootstrap uninstall --dry-run"), cli(dataRoot, "skill bootstrap uninstall")},
			after:    "Refresh shows nothing installed; Home lists it.",
		})
	})
}

// ---------- Providers ----------

func providersPage(c *ui.Context) {
	deviceHead(c, "Providers", "")
	card(c).Padding(0).Gap(0).Children(func() {
		ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).Children(func() {
			h2(c, "Named providers · 2")
			subtle(c, "Settings are shared; sessions stay on each device").Grow(1)
			iconButton(c, icTerminal, "Add provider…", false).Tooltip("provider add is a terminal handoff")
		})
		table(c, []tcol{{"NAME", 190, false}, {"KIND", 100, false}, {"SETTINGS", 0, false}, {"USED BY", 200, false}}, 2, 1, func(r, col int) {
			rows := [][]string{
				{provInf, "infisical", "method universal-auth · backend project atlas · environment staging", "atlas-api · password"},
				{provBW, "bitwarden", "method personal", "atlas-api · stripe-test"},
			}
			x := rows[r]
			switch col {
			case 0:
				mono(c, x[0]).FontWeight(600)
			case 1:
				body(c, x[1])
			case 2:
				muted(c, x[2])
			case 3:
				body(c, x[3])
			}
		})
		listFooter(c, "Whether a session is signed in, and an entry readable, is checked per binding in Project · Credentials", nil)
	})
	split(c, 1, 1.1, func() {
		card(c).Children(func() {
			cardHeader(c, icKey, "team-bw on legion-pc", "bitwarden · personal", nil)
			muted(c, "CtxFerry adopts the session that bw unlock gives a terminal, through BW_SESSION. bw owns sign-in and unlock; CtxFerry never receives a master password.")
			muted(c, "The desktop's own environment has no BW_SESSION, so adoption runs in the terminal where you unlocked bw.")
			note(c, "A provider session is device-local. It never syncs and is never in a backup.")
		})
		handoffCard(c, handoff2{
			title:    "Adopt the bw session in a terminal",
			why:      "Run bw unlock first and export the BW_SESSION it prints.",
			commands: []string{cli(dataRoot, "provider login "+provBW)},
			after:    "Refresh, then check stripe-test in Credentials.",
		})
	})
}

// ---------- Device context ----------

func deviceContextPage(c *ui.Context) {
	deviceHead(c, "Device context", "")
	banner(c, toneNeutral, "These documents never sync", "Device-scope documents apply to every Project on legion-pc. A legacy --local document keeps its Project. Both stay on this device.", nil)
	card(c).Padding(0).Gap(0).Children(func() {
		table(c, []tcol{{"NAME", 0, false}, {"APPLIES TO", 220, false}, {"SCOPE", 150, false}, {"TYPE", 100, false}, {"UPDATED", 110, true}}, 3, 0, func(r, col int) {
			rows := [][]string{
				{"local-notes", "All Projects on legion-pc", "device", "overlay", "today 09:20"},
				{"proxy-setup", "All Projects on legion-pc", "device", "overlay", "18 Nov"},
				{"db-access", atlasAPI, "project · --local", "reference", "2 Sep"},
			}
			x := rows[r]
			switch col {
			case 0:
				strong(c, x[0])
			case 1:
				body(c, x[1])
			case 2:
				mono(c, x[2]).TextColor(tk.Muted)
			case 3:
				body(c, x[3])
			case 4:
				subtle(c, x[4])
			}
		})
		listFooter(c, "3 documents · 2 in device scope · 1 legacy --local in atlas-api", nil)
	})
	card(c).Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			h2(c, "local-notes")
			subtle(c, "device · overlay · revision "+shortID(revLocalNotes)).Grow(1)
			chipDevOnly(c)
			ui.Button(c, "Edit…")
		})
		ui.Column(c).Padding(sp3).Radius(radiusControl).Background(tk.Sunken).Gap(2).Children(func() {
			mono(c, "On legion-pc, staging services are reached through an SSH tunnel on 127.0.0.1.")
			mono(c, "Start it with ~/bin/tunnel.sh before running tests.")
		})
		muted(c, "Applies to: all Projects on legion-pc, and context inject outside any Project. Readable by: this device only.")
	})
}

// ---------- Endpoint overrides ----------

func overridesPage(c *ui.Context) {
	deviceHead(c, "Endpoint overrides", "")
	split(c, 1.9, 1, func() {
		card(c).Padding(0).Gap(0).Children(func() {
			ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).Children(func() {
				h2(c, "Overrides on legion-pc · 1").Grow(1)
				subtle(c, "By Project and Resource")
			})
			listRow(c, true, func() {
				ico(c, icDatabase, 15, tk.Muted)
				ui.Column(c).Grow(1).Shrink(1).Gap(4).Children(func() {
					ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
						strong(c, resPG)
						subtle(c, atlasAPI+" · set 18 Nov")
					})
					ui.Grid(c).ColumnTracks(ui.Fixed(92), ui.Fr(1)).GapX(sp2).GapY(4).Children(func() {
						subtle(c, "Replaces")
						mono(c, resPGURI).FontSize(11).TextColor(tk.Muted)
						subtle(c, "Used here")
						mono(c, resPGLocal).FontSize(11).FontWeight(600)
						subtle(c, "Followed by")
						body(c, "reporting, which inherits the parent's endpoint")
					})
				})
				linkButton(c, "Resources", icArrowR).Tooltip("Opens Project · Resources at this Resource; Back returns here")
			}).Padding(sp3, sp4).Margin(sp1)
		})
		card(c).Children(func() {
			cardHeader(c, icInfo, "What an override is", "", nil)
			muted(c, "A full URI that replaces a Resource's shared endpoint on this device only. It never syncs and is never a network route or proxy.")
			muted(c, "Set or remove it in Project · Resources, with a review. CtxFerry never probes the endpoint.")
		})
	})
}

// ---------- Artifact cache ----------

func cachePage(c *ui.Context) {
	deviceHead(c, "Artifact cache", "")
	split(c, 1, 1, func() {
		card(c).Children(func() {
			cardHeader(c, icDrive, "Local cache", "Read-only", nil)
			ui.Row(c).Gap(sp2).AlignItems(ui.End).Children(func() {
				ui.Text(c, "1.8 GB").FontSize(fsStat).FontWeight(680)
				muted(c, "of 5 GiB").Margin(0, 0, 4, 0)
			})
			ui.Progress(c, 0.34).Label("Cache usage")
			kvGrid(c, []kvRow{
				{k: "Pinned", v: "9.9 MB · 3 artifacts not yet in the store"},
				{k: "Evictable", v: "1.79 GB · least recently used first"},
				{k: "Location", v: dataRoot + "/workspaces/default/artifacts/objects/sha256", mono: true},
				{k: "Limit", v: "5 GiB · CTXFERRY_ARTIFACT_CACHE_BYTES"},
			}).ColumnTracks(ui.Fixed(84), ui.Fr(1))
		})
		card(c).Children(func() {
			cardHeader(c, icPin, "Why pinned bytes matter", "", nil)
			muted(c, "Blobs of artifacts that have not reached the store are pinned and never evicted. When a capture would not fit, it fails with artifact-cache-full instead of evicting them.")
			ui.Column(c).Dividers(1, tk.Border).Children(func() {
				for _, p := range [][3]string{{artSession, artSessionID, "9.8 MB · this device only"}, {artBaseline, artBaseID, "86 KB · this device only"}, {artChecklist, artCheckID, "18 KB · queued"}} {
					ui.Row(c).Gap(sp2).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
						ico(c, icPin, 13, tk.Muted)
						verLabel(c, p[0], p[1])
						ui.Spacer(c)
						subtle(c, p[2])
					})
				}
			})
		})
	})
}
