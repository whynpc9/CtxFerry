package main

import "github.com/egoist/mygo/ui"

func homeChrome(s snap) chrome { return chrome{nav: "home", crumbs: []string{"Home"}, s: s} }

type attnItem struct {
	t      tone
	icon   *ui.SVG
	count  string
	reason string
	target string
}

type attnGroup struct {
	owner string
	items []attnItem
}

var homeAttention = []attnGroup{
	{"Sync", []attnItem{{toneConflict, icMerge, "1 conflict", "rollback-runbook in atlas-api changed here and on studio-mac. Keep a side or replace the document.", "Queue · Conflicts"}}},
	{"Trust", []attnItem{{toneAttention, icShield, "atlas-api · staging: secret delivery needs review", "~/code/atlas-api · execution-definition-changed: autoExec. Commands that deliver no secrets still run.", "Environment"}}},
	{"Artifacts", []attnItem{
		{tonePending, icUpload, "1 queued upload with an error", "release-checklist · could not upload a blob: context deadline exceeded. It stays queued; the sync service tries again.", "Uploads"},
		{toneAttention, icGlobe, "Site check unverified", "Last check on this device today 11:30. Until a check passes, reports are stored without pages.", "Store"},
	}},
	{"This device", []attnItem{{toneAttention, icRoute, "Rules exist but shims are disabled", "2 rules (atlas-api: dotnet test, atlas-web: npm test). Bare commands run without the Project's env.", "Shims"}}},
}

// attentionCard lists what needs a person, grouped by owner. Under the Sync
// items, a subdued line counts records waiting for publication: the sync
// service publishes them by itself, so the line has no tinted icon, no
// warning tone, and adds to neither the item count nor the rail badge.
func attentionCard(c *ui.Context, groups []attnGroup, waiting int, compact bool) {
	n := 0
	for _, g := range groups {
		n += len(g.items)
	}
	card(c).Padding(0).Gap(0).Children(func() {
		ui.Row(c).Padding(sp3, sp4).Gap(sp3).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).Children(func() {
			ui.Box(c).Size(28, 28).Radius(radiusControl).Background(tk.ConflictSoft).Center().Shrink(0).Children(func() {
				ico(c, icAlert, 15, tk.Conflict)
			})
			h2(c, "Attention").Grow(1)
			muted(c, plural(n, "item", "items")+" · grouped by owner · read "+snapNow.read)
		})
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			for _, g := range groups {
				ui.Row(c).Padding(sp2, sp4).Gap(sp4).AlignItems(ui.Start).Children(func() {
					ui.Row(c).Width(110).Shrink(0).Gap(6).Padding(3, 0, 0, 0).AlignItems(ui.Center).Children(func() {
						overline(c, upper(g.owner))
						ui.Text(c, itoa(len(g.items))).FontSize(fsOverline).FontWeight(650).TextColor(tk.Conflict)
					})
					ui.Column(c).Grow(1).Gap(sp2).MinWidth(0).Children(func() {
						for _, it := range g.items {
							ui.Row(c).Gap(sp3).AlignItems(ui.Start).Children(func() {
								col, soft := it.t.colors()
								ui.Box(c).Size(24, 24).Radius(radiusControl).Background(soft).Center().Shrink(0).Children(func() {
									ico(c, it.icon, 13, col)
								})
								ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
									strong(c, it.count)
									muted(c, it.reason)
								})
								linkButton(c, it.target, icArrowR).Shrink(0).Margin(2, 0, 0, 0)
							})
						}
						if g.owner == "Sync" && waiting > 0 {
							ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
								ui.Box(c).Size(24, 24).Center().Shrink(0).Children(func() { ico(c, icClock, 13, tk.Muted) })
								muted(c, plural(waiting, "record", "records")+" in the outbox, not yet published. The sync service is running; nothing to do.").Grow(1).Shrink(1)
								linkButton(c, "Queue · Waiting", icArrowR).Shrink(0)
							})
						}
					})
				})
			}
		})
	})
}

type recent struct {
	name, project, when, how string
	t                        tone
	icon                     *ui.SVG
	state                    string
	hosted                   bool
}

var recentReports = []recent{
	{artReview, atlasAPI, "Today 13:40", "Open page", toneAccent, icGlobe, "Hosted page live", true},
	{artChecklist, atlasAPI, "Today 11:30", "Local copy", tonePending, icClock, "Queued", false},
	{artThreat, atlasAPI, "3 Dec", "Local copy", toneNeutral, icLock, "Encrypted", false},
	{artPlan, atlasWeb, "5 Oct", "Local copy", toneNeutral, icCloud, "No hosted page", false},
	{artBaseline, atlasWeb, "14 Sep", "Local copy", toneNeutral, icLaptop, "This device only", false},
}

var recentReportsClear = []recent{
	{artReview, atlasAPI, "Today 13:40", "Open page", toneAccent, icGlobe, "Hosted page live", true},
	{artChecklist, atlasAPI, "Today 11:30", "Open page", toneAccent, icGlobe, "Hosted page live", true},
	{artThreat, atlasAPI, "3 Dec", "Local copy", toneNeutral, icLock, "Encrypted", false},
	{artPlan, atlasWeb, "5 Oct", "Local copy", toneNeutral, icCloud, "No hosted page", false},
	{artBaseline, atlasWeb, "14 Sep", "Open page", toneAccent, icGlobe, "Hosted page live", true},
}

func recentCard(c *ui.Context, rows []recent, compact ...bool) {
	narrow := len(compact) > 0 && compact[0]
	card(c).Children(func() {
		head, sub := "Recent reports", "Newest version of up to five report names, all subscribed Projects"
		if narrow {
			head, sub = "Recent reports", ""
		}
		cardHeader(c, icFile, head, sub, func() {
			linkButton(c, "Library", icArrowR)
		})
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			for _, r := range rows {
				ui.Row(c).Gap(sp3).Padding(func() float32 {
					if narrow {
						return 5
					}
					return 7
				}(), 0).AlignItems(ui.Center).Children(func() {
					if narrow {
						ui.Row(c).Grow(1).Shrink(1).Gap(sp2).MinWidth(0).AlignItems(ui.Center).Children(func() {
							cut(ui.Text(c, r.name).FontSize(fsBody).FontWeight(600)).Shrink(1)
							cut(subtle(c, r.when))
						})
					} else {
						ui.Row(c).Grow(1).Shrink(1).Gap(sp2).MinWidth(0).AlignItems(ui.Center).Children(func() {
							cut(ui.Text(c, r.name).FontSize(fsBody).FontWeight(600)).Shrink(1)
							cut(subtle(c, r.project))
						})
						subtle(c, r.when).Width(74).Shrink(0)
					}
					ui.Row(c).Width(122).Shrink(0).Children(func() { chip(c, r.t, r.icon, r.state) })
					ui.Row(c).Width(96).Shrink(0).Justify(ui.End).Children(func() {
						if r.hosted {
							linkButton(c, r.how, icExternal).Tooltip("Opens the hosted page in the browser")
						} else {
							linkButton(c, r.how, icFolderOp).Tooltip("Renders a local copy on this device")
						}
					})
				})
			}
		})
	})
}

func trustChip(c *ui.Context, state string) ui.Element {
	switch state {
	case "changed":
		return chip(c, toneAttention, icShield, "Needs review")
	case "enabled":
		return chip(c, toneOk, icShield, "Enabled")
	case "not-enabled":
		return chip(c, toneUnknown, icShield, "Not enabled")
	}
	return chip(c, toneNeutral, icShield, "Not required")
}

func boundCard(c *ui.Context, mainTrust string) {
	card(c).Children(func() {
		cardHeader(c, icFolder, "Bound Projects", "atlas-api · branch → variant · trust", func() {
			linkButton(c, "All Projects", icArrowR)
		})
		ui.Column(c).Gap(6).Children(func() {
			for _, ck := range []struct{ path, br, v, trust string }{
				{chkMain, chkMainBr, "staging", mainTrust},
				{chkTrunk, chkTrunkBr, "no variant", "not-enabled"},
			} {
				ui.Row(c).Gap(sp2).Padding(6, sp3).Radius(radiusControl).Background(tk.Sunken).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Shrink(1).Gap(1).MinWidth(0).Children(func() {
						cut(mono(c, ck.path))
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ico(c, icBranch, 12, tk.Muted)
							subtle(c, ck.br+"  →  "+ck.v)
						})
					})
					trustChip(c, ck.trust)
				})
			}
		})
	})
}

func deviceSummary(c *ui.Context, shims string, shimTone tone, site string, siteTone tone) {
	card(c).Padding(sp3, sp4).Gap(sp2).Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			ico(c, icLaptop, 15, tk.Accent)
			strong(c, "This device")
			subtle(c, deviceName+" · "+deviceOSArc).Grow(1)
			linkButton(c, "Open", icChevR)
		})
		ui.Row(c).Gap(sp2).GapY(6).Wrap().AlignItems(ui.Center).Children(func() {
			pill(c, shimTone, shims).Tooltip("Shims")
			pill(c, toneOk, "Agent delivery: instructions").Tooltip("Managed instruction blocks present; no SessionStart hook")
			pill(c, siteTone, site).Tooltip("Last site check on this device")
		})
	})
}

func homePage(c *ui.Context) {
	pageHeader(c, "Home", "", func() { subtle(c, "What needs attention on "+deviceName) })
	attentionCard(c, homeAttention, 2, false)
	ui.Grid(c).ColumnTracks(ui.Fr(1.42), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		recentCard(c, recentReports)
		stack(c, sp4, func() {
			boundCard(c, "changed")
			deviceSummary(c, "Shims disabled · 2 rules", toneAttention, "Site unverified · 11:30", toneAttention)
		})
	})
}

// homeClear is Home at 17:36, after every item was resolved.
func homeClearPage(c *ui.Context) {
	pageHeader(c, "Home", "", func() { subtle(c, "What needs attention on "+deviceName) })
	card(c).Padding(0).Gap(0).Children(func() {
		ui.Row(c).Padding(sp4, sp4).Gap(sp3).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(36, 36).Radius(18).Background(tk.OkSoft).Center().Shrink(0).Children(func() {
				ico(c, icCheckCircle, 18, tk.Ok)
			})
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				h2(c, "Nothing needs attention on this device")
				muted(c, "Last read today 17:36:02 from "+dataRoot+". Items that clear after Refresh disappear without a receipt.")
			})
		})
	})
	ui.Grid(c).ColumnTracks(ui.Fr(1.42), ui.Fr(1)).GapX(sp4).AlignItems(ui.Start).Children(func() {
		recentCard(c, recentReportsClear)
		stack(c, sp4, func() {
			boundCard(c, "enabled")
			deviceSummary(c, "Shims: 2 of 2 routed", toneOk, "Site protected · 17:21", toneOk)
		})
	})
}

func upper(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'a' && r <= 'z' {
			b[i] = r - 32
		}
	}
	return string(b)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
