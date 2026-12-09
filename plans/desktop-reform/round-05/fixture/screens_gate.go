package main

import "github.com/egoist/mygo/ui"

func gateChrome() chrome {
	return chrome{crumbs: []string{"Workspace readiness"}, s: snapGate}
}

// gatePage: the catalog at this data root is schema 17 and this build reads
// schema 18 (ADR 0005). Every destination is locked until a matching CLI
// migrates it.
func gatePage(c *ui.Context) {
	pageHeader(c, "This catalog needs a migration", "The data root holds a schema 17 catalog. This CtxFerry reads schema 18. Every destination is locked until the catalog is migrated.", nil)
	split(c, 1.25, 1, func() {
		stack(c, sp4, func() {
			card(c).Children(func() {
				cardHeader(c, icDatabase, "Data root", "Every action on this screen uses this exact location.", nil)
				mono(c, dataRoot).FontSize(fsBody)
				ui.Divider(c)
				kvGrid(c, []kvRow{
					{k: "Loading", fn: func() { pill(c, toneOk, "Read complete · 09:41:07") }},
					{k: "Catalog", fn: func() { pill(c, toneAttention, "Schema 17"); muted(c, "this build needs schema 18") }},
					{k: "Last successful read", v: "None with schema 18 on this device"},
					{k: "Writes and checks", fn: func() { chip(c, toneBlocked, icLock, "Locked"); muted(c, "every write, check and Backup") }},
				})
			})
			handoffCard(c, handoff2{
				title: "Migrate with the matching CLI",
				why:   "Opening the catalog once with ctxferry of this desktop's version migrates it in place, 17 → 18.",
				prereqs: []prereq{
					{toneAccent, "ctxferry at the same version as this desktop, on this device."},
					{toneAccent, "Every device of the Workspace must upgrade: an older build cannot read the new artifact records."},
				},
				commands: []string{cli(dataRoot, "project list")},
				after:    "Refresh reopens the catalog and unlocks the destinations.",
			})
		})
		stack(c, sp4, func() {
			panel(c, icPackage, "What the migration changes", "ADR 0005 · schema 18", nil, func() {
				ui.Column(c).Gap(sp3).Children(func() {
					migrLine(c, icLaptop, "Local artifact registrations stay on this device", "Each becomes a single-file artifact with upload state local, and its provenance a local-only run. Nothing uploads.")
					migrLine(c, icTrash, "Old-format synced artifact records leave the catalog", "Git history of the sync repository keeps their bytes. Rewriting that history stays a manual choice.")
					migrLine(c, icCloud, "Artifact bytes move to Cloudflare R2", "After migration, Artifacts · Store shows whether a store is configured.")
				})
			})
			panel(c, icInfo, "Other readiness states", "Each has its own recovery; all lock writes", nil, func() {
				ui.Column(c).Dividers(1, tk.Border).Children(func() {
					stateLine(c, "Fresh data root", "Create a Workspace or join one")
					stateLine(c, "Newer schema", "Update CtxFerry; no write is offered")
					stateLine(c, "Unreadable catalog", "Diagnose with ctxferry doctor")
					stateLine(c, "Refresh failed after a read", "Last snapshot shown as stale until a reread")
				})
			})
		})
	})
}

func migrLine(c *ui.Context, icon *ui.SVG, head, text string) {
	ui.Row(c).Gap(sp3).AlignItems(ui.Start).Children(func() {
		ico(c, icon, 15, tk.Muted).Margin(2, 0, 0, 0)
		ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
			strong(c, head)
			muted(c, text)
		})
	})
}

func stateLine(c *ui.Context, state, recovery string) {
	ui.Row(c).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, state).FontSize(fsBody).FontWeight(560).Width(176).Shrink(0)
		muted(c, recovery).Grow(1)
	})
}
