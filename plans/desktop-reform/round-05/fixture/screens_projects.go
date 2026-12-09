package main

import "github.com/egoist/mygo/ui"

// ---------- Project list ----------

func projectListPage(c *ui.Context) {
	pageHeader(c, "Projects", "Grouped by subscription on this device, then by name.", func() {
		iconButton(c, icTerminal, "Bind a directory…", false).Tooltip("ctxferry project bind is a terminal handoff")
	})
	split(c, 1.2, 1, func() {
		card(c).Padding(0).Gap(0).Children(func() {
			groupHead(c, "SUBSCRIBED · 2")
			ui.Column(c).Padding(sp1).Gap(1).Children(func() {
				listRow(c, false, func() {
					projIcon(c, true)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, atlasAPI)
							tag(c, "backend")
							tag(c, "dotnet")
						})
						subtle(c, "2 Checkouts here · staging/preview, main")
					})
					countBadge(c, 1, "1 attention item: secret delivery needs review")
					ico(c, icChevR, 14, tk.Muted)
				}).Padding(sp2+2, sp3)
				listRow(c, false, func() {
					projIcon(c, true)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, atlasWeb)
							tag(c, "frontend")
						})
						subtle(c, "No Checkout on this device · linked from atlas-api")
					})
					ico(c, icChevR, 14, tk.Muted)
				}).Padding(sp2+2, sp3)
			})
			groupHead(c, "NOT SUBSCRIBED · 1")
			ui.Column(c).Padding(sp1).Gap(1).Children(func() {
				listRow(c, true, func() {
					projIcon(c, false)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, billing)
							idChip(c, billingID)
						})
						subtle(c, "Shared in the Workspace · not subscribed here")
					})
					ico(c, icChevR, 14, tk.Muted)
				}).Padding(sp2+2, sp3)
			})
			listFooter(c, "3 Projects in Northwind Labs", nil)
			ui.Row(c).Padding(sp3).Gap(sp2).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).AlignItems(ui.Start).Children(func() {
				ico(c, icInfo, 14, tk.Muted).Margin(1, 0, 0, 0)
				muted(c, "atlas-web has no usable Checkout here. Its shared records open normally; Environment's branch and trust, and Context's injection preview, need a Checkout.").Grow(1).Shrink(1)
			})
		})
		stack(c, sp4, func() {
			card(c).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					title(c, billing).FontSize(20)
					idChip(c, billingID)
					ui.Spacer(c)
					pill(c, toneUnknown, "Not subscribed")
				})
				kvGrid(c, []kvRow{
					{k: "Project ID", v: billingID, mono: true},
					{k: "Summary", v: "Invoice queue worker"},
					{k: "Tags", fn: func() { tag(c, "backend"); tag(c, "go") }},
					{k: "Remote", v: "git@github.com:northwind/billing-worker.git", mono: true},
				}).ColumnTracks(ui.Fixed(92), ui.Fr(1))
				note(c, "Its env, Context, Resources and runs are not read on this device until you subscribe.")
			})
			handoffCard(c, handoff2{
				title:    "Subscribe in a terminal",
				why:      "Subscribing reads its shared records onto this device. Bind a Checkout afterwards.",
				commands: []string{cli(dataRoot, "project subscribe", billingID)},
				after:    "Refresh moves billing-worker to Subscribed.",
			})
		})
	})
}

func groupHead(c *ui.Context, s string) {
	ui.Row(c).Padding(sp3, sp4, sp1, sp4).Children(func() { overline(c, s) })
}

func projIcon(c *ui.Context, on bool) {
	bg, fg := tk.AccentSoft, tk.Accent
	if !on {
		bg, fg = tk.UnknownSoft, tk.Muted
	}
	ui.Box(c).Size(28, 28).Radius(radiusControl).Background(bg).Center().Shrink(0).Children(func() {
		ico(c, icFolder, 15, fg)
	})
}

// ---------- Overview ----------

func overviewPage(c *ui.Context) {
	projectHead(c, "Overview", false)
	split(c, 1.05, 1, func() {
		stack(c, sp4, func() {
			panel(c, icFolder, "Identity", "Shared through sync", nil, func() {
				kvGrid(c, []kvRow{
					{k: "Project ID", v: atlasAPIID, mono: true},
					{k: "Summary", v: "Public REST API for Atlas, ASP.NET Core"},
					{k: "Tags", fn: func() { tag(c, "backend"); tag(c, "dotnet") }},
					{k: "Remote", v: atlasRemote, mono: true},
				})
			})
			panel(c, icLink, "Linked Projects", "", nil, func() {
				ui.Row(c).Gap(sp3).Padding(sp2, sp3).Radius(radiusControl).Background(tk.Sunken).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, atlasWeb)
							idChip(c, atlasWebID)
						})
						muted(c, "Web client that calls this API")
					})
					pill(c, toneUnknown, "Not checked out here")
					linkButton(c, "Overview", icArrowR)
				})
			})
		})
		panel(c, icLaptop, "Checkouts on this device", "Choose the Checkout every tab uses", nil, func() {
			ckRow := func(sel bool, path, id, br, variant, why, trust string) {
				ui.Row(c).Gap(sp3).Padding(sp3).Radius(radiusControl).Border(1, tk.Border).AlignItems(ui.Start).Children(func() {
					on := sel
					radioDot(c, on)
					ui.Column(c).Grow(1).Gap(6).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							mono(c, path).FontWeight(600).FontSize(fsBody)
							idChip(c, id)
							ui.Spacer(c)
							trustChip(c, trust)
						})
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							ico(c, icBranch, 12, tk.Muted)
							body(c, br)
							ico(c, icArrowR, 12, tk.Muted)
							ico(c, icLayers, 12, tk.Muted)
							body(c, variant)
							subtle(c, "· "+why)
						})
					})
				}).Background(func() ui.Color {
					if sel {
						return tk.AccentSoft
					}
					return tk.Surface
				}())
			}
			ckRow(true, chkMain, chkMainID, chkMainBr, "staging", "branch matches staging/*", "changed")
			ckRow(false, chkTrunk, chkTrunkID, chkTrunkBr, "no variant", "no pattern matches", "not-enabled")
			note(c, "main is not enabled: its definition includes the persistent binding password, which exec --use can reach. That shows here, not on Home. Both worktrees share one repository scope; trust is kept per variant.")
		})
	})
}

func radioDot(c *ui.Context, on bool) {
	ui.Box(c).Size(16, 16).Radius(8).Border(1.5, func() ui.Color {
		if on {
			return tk.Accent
		}
		return tk.BorderStrong
	}()).Center().Shrink(0).Margin(2, 0, 0, 0).Background(tk.Surface).Children(func() {
		if on {
			ui.Box(c).Size(8, 8).Radius(4).Background(tk.Accent)
		}
	})
}
