package main

import "github.com/egoist/mygo/ui"

type envRow struct{ name, tmpl, note string }

var baseEnv = []envRow{
	{"ASPNETCORE_ENVIRONMENT", "Development", ""},
	{"DATABASE_URL", "{{res.postgres-primary.url}}", ""},
	{"LOG_LEVEL", "info", ""},
}

var stagingEnv = []envRow{
	{"ASPNETCORE_ENVIRONMENT", "Staging", "overrides base"},
	{"LOG_LEVEL", "debug", "overrides base"},
	{"PGPASSWORD", "{{secret.postgres-primary:password}}", "secret"},
	{"STRIPE_KEY", "{{secret.stripe-test}}", "secret"},
}

func envRows(c *ui.Context, rows []envRow, scope string) {
	ui.Column(c).Dividers(1, tk.Border).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).Children(func() {
		for _, r := range rows {
			ui.Row(c).Gap(sp3).Padding(7, 0).AlignItems(ui.Center).Children(func() {
				mono(c, r.name).Width(164).Shrink(0)
				mono(c, r.tmpl).TextColor(tk.Muted).Grow(1).Shrink(1)
				if r.note != "" && r.note != "secret" {
					subtle(c, r.note).Shrink(0)
				}
				rowActions(c, scope+" entry "+r.name)
			})
		}
	})
}

func baseEnvCard(c *ui.Context) {
	panel(c, icSliders, "Base env", "Every branch · shared · one template per row", func() {
		ui.Button(c, "Add entry…")
	}, func() { envRows(c, baseEnv, "base") })
}

func variantCard(c *ui.Context) {
	card(c).Children(func() {
		cardHeader(c, icLayers, "Variants", "Entries replace base entries of the same name", func() {
			ui.Button(c, "New variant…")
		})
		ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
			sel := 0
			ui.Segmented(c, &sel, "staging", "prod").Label("Variant")
			subtle(c, "Branches")
			mono(c, stagingPat).FontWeight(560).Shrink(0)
			quietIcon(c, icPencil, "Edit branch patterns of staging…")
			ui.Spacer(c)
			chip(c, toneAccent, icCheck, "Applies here")
			quietIcon(c, icTrash, "Remove variant staging…")
		})
		envRows(c, stagingEnv, "staging")
	})
}

type ruleState int

const (
	rulesDisabled ruleState = iota // shims disabled on this device
	rulesRouted                    // shims enabled, dotnet routed
	rulesCurl                      // curl synced from studio-mac
)

func rulesCard(c *ui.Context, st ruleState, added bool) {
	sub := "Shared · in every variant's reviewed definition · 1 of 32"
	if st == rulesCurl {
		sub = "Shared · in every variant's reviewed definition · 2 of 32"
	}
	card(c).Children(func() {
		cardHeader(c, icRoute, "Auto-exec rules", sub, func() { ui.Button(c, "Add rule…") })
		ruleRow := func(rule, matches string, routed func(), hl bool) {
			r := ui.Row(c).Gap(sp3).Padding(6, sp3).Radius(radiusControl).AlignItems(ui.Center)
			if hl {
				r.Background(tk.OkSoft)
			} else {
				r.Background(tk.Sunken)
			}
			r.Children(func() {
				ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
					ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
						mono(c, rule).FontWeight(600).FontSize(fsBody).Grow(1)
						routed()
						rowActions(c, "rule "+rule)
					})
					muted(c, matches)
				})
			})
		}
		if st == rulesCurl {
			ruleRow("curl", "Matches every curl call", func() { chipRouted(c) }, true)
		}
		ruleRow(ruleDotnet, "Matches dotnet test --filter X, not dotnet build", func() {
			if st == rulesDisabled {
				chip(c, toneUnknown, icRoute, "No shim · disabled")
			} else {
				chipRouted(c)
			}
		}, added)
		if st == rulesCurl {
			return
		}
		if st == rulesDisabled {
			note(c, "Routed is read in the desktop's environment. Shims are disabled on legion-pc, so bare dotnet test runs without the Project's env.")
		} else {
			note(c, "Routed: in the desktop's environment, the program resolves to its shim in "+shimDir+".")
		}
	})
}

// trustCard is read from PreviewTrust for the selected Checkout's
// repository scope and resolved variant.
func trustCard(c *ui.Context, changes [][2]string, enabledAt, extra string) {
	card(c).Children(func() {
		cardHeader(c, icShield, "Trust · staging", "This device · repository of "+chkMain, nil)
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			chip(c, toneAttention, icShield, "execution-definition-changed")
			subtle(c, "enabled "+enabledAt)
		})
		ui.Column(c).Gap(0).Radius(radiusControl).Border(1, tk.Border).Dividers(1, tk.Border).Children(func() {
			ui.Row(c).Gap(sp3).Padding(6, sp3).Background(tk.Sunken).Children(func() {
				overline(c, "CHANGED FIELD").Width(96)
				overline(c, "ENABLED").Width(96)
				overline(c, "NOW").Grow(1)
			})
			for _, ch := range changes {
				ui.Row(c).Gap(sp3).Padding(sp2, sp3).AlignItems(ui.Start).Children(func() {
					mono(c, "autoExec").FontWeight(600).Width(96)
					mono(c, ch[0]).TextColor(tk.Muted).Width(96)
					mono(c, ch[1]).Grow(1).Shrink(1)
				})
			}
		})
		body(c, "Commands that deliver secrets are refused until trust is enabled again.").TextColor(tk.Text)
		if extra != "" {
			muted(c, extra)
		}
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			iconButton(c, icTerminal, "Review and enable…", true)
			ui.Spacer(c)
			subtle(c, "Terminal handoff")
		})
	})
}

func otherCheckout(c *ui.Context) {
	ui.Row(c).Gap(sp3).Padding(sp3).Radius(radiusCard).Border(1, tk.Border).Background(tk.Surface).AlignItems(ui.Center).Children(func() {
		ico(c, icFolder, 14, tk.Muted)
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			mono(c, chkTrunk).FontWeight(560)
			subtle(c, "main → no variant · password reachable through exec --use")
		})
		trustChip(c, "not-enabled")
	})
}

// ---------- Frame 06: Environment after the rule save ----------

func environmentPage(c *ui.Context) {
	projectHead(c, "Environment", false)
	split(c, 1.4, 1, func() {
		stack(c, sp4, func() {
			baseEnvCard(c)
			variantCard(c)
		})
		stack(c, sp4, func() {
			trustCard(c, [][2]string{{"none", ruleDotnet}}, trustEnabled, "")
			rulesCard(c, rulesDisabled, false)
		})
	})
}

// ---------- Frame 07: Add-rule review ----------

func ruleEditor(c *ui.Context, compact bool) {
	card(c).Children(func() {
		cardHeader(c, icRoute, "Add auto-exec rule", "Shared · 0 of 32 rules today", nil)
		v := ruleDotnet
		ui.Column(c).Gap(6).Children(func() {
			ui.Text(c, "Program and leading arguments").FontSize(fsMeta).FontWeight(600).TextColor(tk.Muted)
			ui.TextInput(c, &v).Font(fontMono).FontSize(fsBody).Label("Rule")
		})
		ui.Column(c).Gap(6).Children(func() {
			check := func(s string) {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					ico(c, icCheck, 13, tk.Ok)
					muted(c, s)
				})
			}
			check("2 words of 1–8, none with whitespace")
			check("dotnet is a program name, not a path")
			check("Rule 1 of at most 32 for atlas-api")
		})
		if !compact {
			ui.Divider(c)
			muted(c, "Refused before review, with the core's reason: a path such as ./dotnet, a ninth word, a 33rd rule.")
		}
	})
}

var ruleEffects = []effect{
	{toneOk, "Matches", "dotnet test · dotnet test --filter Category=Unit"},
	{toneNeutral, "Does not match", "dotnet build · dotnet run · an absolute path, which skips a shim"},
	{toneAttention, "Affected definitions", "Every variant: staging, prod and no variant. A rule change affects all of them."},
	{toneAttention, "Trust on every device", "Each device that enabled an affected definition stops delivering secrets until trust is enabled again. Here: staging, enabled 2 Dec 16:20."},
	{toneUnknown, "Shims on legion-pc", "Disabled. Bare dotnet test runs unchanged until shims are enabled. Devices with shims disabled are unaffected for bare commands."},
	{tonePending, "Sync", "Saved here, then queued until the sync service publishes it."},
}

func ruleReviewPage(c *ui.Context) {
	projectHead(c, "Environment", false)
	split(c, 0.72, 1.28, func() {
		stack(c, sp4, func() {
			ruleEditor(c, false)
			trustAfter(c)
		})
		previewPanel(c, "Add rule dotnet test to atlas-api", "Shared write to Project atlas-api. Rules after the change: dotnet test (1 of 32).",
			ruleEffects, nil, func() { plainFooter(c, "Cancel writes nothing.", "Cancel", "Add rule") })
	})
}

// ---------- Frame 08: Rule receipt ----------

func ruleReceiptPage(c *ui.Context) {
	projectHead(c, "Environment", false)
	split(c, 1.28, 0.72, func() {
		stack(c, sp4, func() {
			receiptPanel(c, receipt{
				meta:    "atlas-api · shared write · 14:02:30",
				heading: "Rule dotnet test added to atlas-api",
				rows: []kvRow{
					{k: "Target", fn: func() { body(c, "Project atlas-api · auto-exec rules"); idChip(c, atlasAPIID) }},
					{k: "Record", fn: func() {
						tag(c, "project")
						body(c, "revision")
						idChip(c, revRulesBefore)
						body(c, "→")
						idChip(c, revRulesAfter)
					}},
					{k: "Rules now", fn: func() { mono(c, ruleDotnet); subtle(c, "1 of 32") }},
				},
				ev: evidence{
					written: "Written 14:02:30", writtenDetail: "Shared record, revision " + shortID(revRulesAfter),
					read: "Read back 14:02:31", readDetail: "Rule present in the catalog",
					published: "Queued", pubDetail: "In the outbox · sync service running", pubTone: tonePending,
				},
			})
			rulesCard(c, rulesDisabled, true)
		})
		stack(c, sp4, func() {
			card(c).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					ico(c, icRoute, 15, tk.Muted)
					strong(c, "Shim refresh").Grow(1)
					pill(c, toneUnknown, "Not run")
				})
				muted(c, "A separate outcome. Shims are disabled on legion-pc, so there was nothing to refresh.")
				muted(c, "With shims enabled, saving a rule refreshes them to point at the ctxferry CLI the desktop finds, never at the desktop.")
				ui.Row(c).Children(func() { linkButton(c, "This device · Shims", icArrowR) })
			})
			card(c).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					ico(c, icShield, 15, tk.Conflict)
					strong(c, "Trust · staging").Grow(1)
				})
				muted(c, "Now reads execution-definition-changed: autoExec. Commands that deliver secrets stop until you enable it again.")
				ui.Row(c).Children(func() { iconButton(c, icTerminal, "Review and enable…", true) })
			})
		})
	})
}

// ---------- Frame 09: Trust handoff ----------

const trustDigest = "2b7f90c1e4a85d36f0b19c7e2a4d8f61c35e09b7d2a6f418e0c93b57d1f26a84"

func trustDetailPage(c *ui.Context) {
	pageHeader(c, "Secret delivery · staging", "Enable trust in a terminal for exactly the definition shown here.", nil)
	scopeBar(c, []scopeItem{
		{label: "Project", value: atlasAPI, id: atlasAPIID, icon: icFolder},
		{label: "Checkout", value: chkMain, id: chkMainID, icon: icFolder},
		{label: "Variant", value: "staging", icon: icLayers},
		{label: "Repository", value: "git-common-dir · ~/code/atlas-api/.git", icon: icDatabase},
	}, nil)
	split(c, 0.888, 1.232, func() {
		stack(c, sp4, func() {
			card(c).Children(func() {
				cardHeader(c, icShield, "Why delivery stopped", "Read from trust preview · 14:05:10", nil)
				kvGrid(c, []kvRow{
					{k: "State", fn: func() { chip(c, toneAttention, icShield, "execution-definition-changed") }},
					{k: "Enabled", v: trustEnabled + " on this device"},
					{k: "Changed field", fn: func() { mono(c, "autoExec"); subtle(c, "none → dotnet test") }},
				})
			})
			card(c).Children(func() {
				cardHeader(c, icKey, "What staging delivers", "Values never appear here", nil)
				ui.Column(c).Dividers(1, tk.Border).Children(func() {
					delRow(c, "PGPASSWORD", "postgres-primary:password", provInf, "persistent")
					delRow(c, "STRIPE_KEY", "stripe-test", provBW, "confirm-each-run")
				})
				ui.Row(c).Gap(sp2).Padding(sp1, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					ico(c, icClock, 15, tk.Pending)
					strong(c, "stripe-test is confirm-each-run")
				})
				muted(c, "Each run is approved before any secret, PGPASSWORD included, is read: a terminal prompts; otherwise approval-required with a 24-character token. A grant covers one run within 1h, or with --ttl (at most 1h) every run of this definition.")
				cmdBlockP(c, cli(dataRoot, "trust grant <token>"), false)
			})
		})
		handoffCard(c, handoff2{
			title: "Enable trust in a terminal",
			why:   "trust resolves the Checkout and variant from the working directory.",
			cwd:   chkMainAbs,
			steps: []string{"1  Review the definition", "2  Enable exactly the reviewed definition"},
			commands: []string{
				cli(dataRoot, "trust preview --variant staging"),
				// The digest goes last, so its long line carries no
				// trailing backslash.
				"ctxferry trust enable --variant staging \\\n    --data-dir " + dataRoot + " \\\n    --preview \\\n    " + trustDigest,
			},
			after: "Refresh reads the new state. It shows enabled only when the definition still matches.",
		})
	})
}

func delRow(c *ui.Context, name, ref, provider, mode string) {
	ui.Row(c).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			mono(c, name).FontWeight(600)
			subtle(c, ref)
		})
		if mode == "persistent" {
			chip(c, toneNeutral, icShield, "persistent")
		} else {
			chip(c, tonePending, icClock, "confirm-each-run")
		}
	})
}

// ---------- Frame 09b: a synced rule from another device ----------

func curlPage(c *ui.Context) {
	projectHead(c, "Environment", false)
	banner(c, toneAttention, "The rule curl is new since trust was enabled",
		"Revision "+shortID(revRulesCurl)+" from studio-mac, read in sync commit 3b95c07. Commands that deliver secrets now stop with execution-definition-changed.", nil)
	split(c, 1, 1, func() {
		stack(c, sp4, func() {
			trustCard(c, [][2]string{{ruleDotnet, "curl, dotnet test"}}, "today 14:38", "")
			rulesCard(c, rulesCurl, false)
		})
		card(c).Children(func() {
			cardHeader(c, icMerge, "Decide", "Either path is reviewed; nothing changes here until you act", nil)
			opt := func(n, head, text string, fn func()) {
				ui.Row(c).Gap(sp3).Padding(sp3).Radius(radiusControl).Border(1, tk.Border).AlignItems(ui.Start).Children(func() {
					stepNumber(c, n, toneAccent)
					ui.Column(c).Grow(1).Gap(sp2).Children(func() {
						strong(c, head)
						muted(c, text)
						ui.Row(c).Gap(sp2).Children(fn)
					})
				})
			}
			opt("A", "Keep curl and enable trust", "Bare curl here then runs with staging's env. STRIPE_KEY is confirm-each-run, so each run is approved before any secret is read: a terminal prompts; otherwise curl stops with approval-required and receives nothing until a trust grant.", func() {
				iconButton(c, icTerminal, "Review and enable…", false)
			})
			opt("B", "Remove the rule curl", "A shared write with its own review. It restores the definition this device enabled at 14:38, so after Refresh trust reads enabled again, with no new enable.", func() {
				iconButton(c, icTrash, "Remove rule curl…", false)
			})
			note(c, "A Checkout whose variant was never enabled shows no Home item for this. Neither does a change confined to another variant.")
		})
	})
}

// trustAfter: this device's trust per variant, now and after the save.
func trustAfter(c *ui.Context) {
	card(c).Children(func() {
		cardHeader(c, icShield, "Trust on legion-pc after saving", "", nil)
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			row := func(v, where string, after func()) {
				ui.Row(c).Gap(sp2).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(1).Children(func() {
						strong(c, v)
						subtle(c, where)
					})
					after()
				})
			}
			row("staging", chkMain+" · enabled 2 Dec", func() { chip(c, toneAttention, icShield, "Will need review") })
			row("prod", "No Checkout on release/*", func() { trustChip(c, "not-enabled") })
			row("no variant", chkTrunk, func() { trustChip(c, "not-enabled") })
		})
	})
}
