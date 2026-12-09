package main

import "github.com/egoist/mygo/ui"

// Compact window, 1024x680: the minimum supported size. The sidebar is a
// rail with the same five destinations and their count badges; reviews pin
// their confirm under the page.

func compactChrome(ch chrome) chrome {
	ch.compact = true
	return ch
}

func homeCompact(c *ui.Context) {
	attentionCard(c, homeAttention, 2, true)
	ui.Grid(c).ColumnTracks(ui.Fr(1.3), ui.Fr(1)).GapX(sp3).AlignItems(ui.Start).Children(func() {
		recentCard(c, recentReports, true)
		stack(c, sp3, func() {
			boundCard(c, "changed")
			// The full-size This device card, reduced to its action: its
			// findings are already Attention items above.
			card(c).Padding(sp2+2, sp4).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					ico(c, icLaptop, 15, tk.Accent)
					strong(c, "This device")
					subtle(c, deviceName+" · "+deviceOSArc).Grow(1)
					linkButton(c, "Open", icChevR)
				})
			})
		})
	})
}

func ruleReviewCompact(c *ui.Context) {
	projectHead(c, "Environment", true)
	card(c).Padding(sp3, sp4).Gap(sp2).Children(func() {
		ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
			ico(c, icRoute, 15, tk.Accent)
			strong(c, "New auto-exec rule")
			v := ruleDotnet
			ui.TextInput(c, &v).Font(fontMono).Width(220).Label("Rule")
			ico(c, icCheck, 13, tk.Ok)
			muted(c, "2 words · a program name, not a path · rule 1 of 32").Grow(1)
		})
	})
	previewPanel(c, "Add rule dotnet test to atlas-api", "Shared write to Project atlas-api. Rules after the change: dotnet test (1 of 32).", ruleEffects, nil, nil)
}

func ruleReviewActions(c *ui.Context) {
	ico(c, icInfo, 13, tk.Muted)
	muted(c, "Add rule dotnet test to atlas-api · Cancel writes nothing")
	ui.Spacer(c)
	ui.Button(c, "Cancel")
	ui.PrimaryButton(c, "Add rule")
}

func libraryCompact(c *ui.Context) {
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
		title(c, "Artifacts").FontSize(22)
		sel := 0
		ui.Segmented(c, &sel, artifactSections...).Label("Artifacts section")
		ui.Spacer(c)
		p := "All Projects"
		ui.Select(c, &p, []string{"All Projects", atlasAPI, atlasWeb}).Width(150).Label("Project filter")
	})
	libraryFilters(c, true)
	ui.Grid(c).ColumnTracks(ui.Fr(1.32), ui.Fr(1)).GapX(sp3).AlignItems(ui.Start).Children(func() {
		card(c).Padding(0).Gap(0).Children(func() {
			n := 7
			table(c, []tcol{{"NAME", 0, false}, {"STORAGE", 136, false}, {"PAGE", 120, false}}, n, 0, func(r, col int) {
				a := library[r]
				switch col {
				case 0:
					ui.Column(c).Gap(1).MinWidth(0).Children(func() {
						ui.Text(c, a.name).FontSize(fsBody).FontWeight(600)
						subtle(c, a.kind+" · "+a.project+" · "+a.size)
					})
				case 1:
					storageChip(c, a)
				case 2:
					pageCell(c, a.page)
				}
			})
			listFooter(c, "Showing 7 of 9 · newest first", func() { linkButton(c, "Load 2 more", nil) })
		})
		reviewInspectorCompact(c)
	})
}

func reviewInspectorCompact(c *ui.Context) {
	a := library[0]
	card(c).Gap(sp2 + 2).Children(func() {
		inspHead(c, a)
		ui.Row(c).Gap(6).Wrap().Children(func() { chipStored(c); chipPage(c) })
		body(c, "Module boundaries in atlas-api and three deepening candidates.")
		iconButton(c, icExternal, "Open in browser", true)
		ui.Row(c).Gap(sp2).Children(func() {
			iconButton(c, icFolderOp, "Local copy", false).Grow(1)
			iconButton(c, icDownload, "Download…", false).Grow(1)
		})
		kvGrid(c, []kvRow{
			{k: "Created", v: "Today 13:40 · studio-mac"},
			{k: "Contents", v: "6 files · 412 KB · index.md"},
			{k: "Run", v: "Captured outside a run"},
			{k: "Versions", fn: func() { versionsCell(c) }},
			{k: "Readable by", v: "Cloudflare, and people the Access policy admits"},
		}).ColumnTracks(ui.Fixed(84), ui.Fr(1))
		ui.Row(c).Padding(sp2, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).Children(func() {
			dangerLink(c, "Delete this version…")
		})
	})
}

func shimsCompact(c *ui.Context) {
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
		title(c, "This device").FontSize(22)
	})
	sel := 1
	ui.Tabs(c, &sel, deviceSections...).Label("This device sections")
	ui.Grid(c).ColumnTracks(ui.Fr(1.25), ui.Fr(1)).GapX(sp3).AlignItems(ui.Start).Children(func() {
		stack(c, sp3, func() {
			shimTable(c, true)
			npmNotRouted(c)
		})
		stack(c, sp3, func() {
			shimFacts(c)
			shimsOffCard(c)
		})
	})
}
