package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// ---------- Context ----------

type ctxDoc struct {
	name, scope, typ string
	local, conflict  bool
}

var ctxDocs = []ctxDoc{
	{"security-baseline", "global", "overlay", false, false},
	{"dotnet-conventions", "tag:dotnet", "overlay", false, false},
	{"house-rules", "project", "overlay", false, false},
	{"local-notes", "device", "overlay", true, false},
	{"proxy-setup", "device", "overlay", true, false},
	{"onboarding", "tag:backend", "reference", false, false},
	{"rollback-runbook", "project", "reference", false, true},
	{"db-access", "project", "reference", true, false},
}

func docTable(c *ui.Context, sel int) {
	table(c, []tcol{{"NAME", 0, false}, {"SCOPE", 88, false}, {"STORAGE", 128, false}}, len(ctxDocs), sel, func(r, col int) {
		d := ctxDocs[r]
		switch col {
		case 0:
			ui.Column(c).Gap(0).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, d.name).FontSize(fsBody).FontWeight(560)
					if d.conflict {
						ico(c, icMerge, 13, tk.Conflict).Tooltip("In conflict · see Sync · Queue")
					}
				})
				subtle(c, d.typ)
			})
		case 1:
			mono(c, d.scope).TextColor(tk.Muted)
		case 2:
			if d.local {
				chipDevOnly(c)
			} else {
				chipShared(c)
			}
		}
	})
}

// The injection preview is the Markdown context inject prints in
// ~/code/atlas-api at 14:44, character for character: renderInjection's
// header comment, each overlay in scope order (global, tag:backend,
// tag:dotnet, project, device; within a scope synced before local, then by
// name), then the ## CtxFerry block as injectionFacts renders it
// (internal/app/context_inject.go).
const injectHeader = "<!-- Private AGENTS.md overlay for Project atlas-api, rendered by `ctxferry context inject`. Follow it like AGENTS.md; do not commit it. -->\n\n"

var injectOverlays = []struct{ ref, body string }{
	{"global/security-baseline", "Never paste secret values into chat, commits or artifacts.\nAsk for `ctxferry exec` instead of reading .env files."},
	{"tag:dotnet/dotnet-conventions", "Target .NET 9. Run `dotnet format` before committing.\nPrefer `dotnet test --filter` to running the whole suite."},
	{"project/house-rules", "Public API changes need an entry in docs/api-changes.md.\nKeep migrations backwards compatible for one release."},
	{"device/local-notes", "On legion-pc, staging services are reached through an SSH tunnel on 127.0.0.1.\nStart it with ~/bin/tunnel.sh before running tests."},
	{"device/proxy-setup", "Outbound HTTP from legion-pc goes through proxy.northwind.internal:3128.\nNO_PROXY already covers *.northwind.internal and 127.0.0.1."},
}

const injectFacts = "## CtxFerry\n" +
	"\n" +
	"- Project: `atlas-api` — Public REST API for Atlas, ASP.NET Core (tags: backend, dotnet)\n" +
	"- Checkout: /home/dev/code/atlas-api on branch `staging/preview`\n" +
	"- This device: legion-pc (linux/amd64; gpu-cuda, docker)\n" +
	"- Run commands with this Project's env and secrets: `ctxferry exec <program> [args...]`; it delivers ASPNETCORE_ENVIRONMENT, DATABASE_URL, LOG_LEVEL, PGPASSWORD, STRIPE_KEY. Variant `staging` applies on this branch. Variants: prod, staging (`ctxferry env list`). List secrets with `ctxferry secret list`; check readiness with `ctxferry secret status`.\n" +
	"- These commands receive this env automatically through CtxFerry shims; run them without `ctxferry exec`: `dotnet test`\n" +
	"- Linked Projects:\n" +
	"  - `atlas-web`: not-checked-out — Web client that calls this API\n" +
	"- Other devices:\n" +
	"  - studio-mac (darwin/arm64; macos-gui)\n" +
	"- Resources (`ctxferry exec --use <k>=<resource>[:<alias>]`):\n" +
	"  - `minio-dev` — Local object store\n" +
	"  - `postgres-primary` (secrets: `password`) — Primary Postgres for the API\n" +
	"  - `redis-cache` — Session cache\n" +
	"  - `reporting` (secrets: `password`) — Reporting database on the primary\n" +
	"- Reference documents (`ctxferry context get <name>`):\n" +
	"  - `db-access` (project) — Reaching the staging database\n" +
	"  - `rollback-runbook` (project) — Rolling back a release\n" +
	"  - `onboarding` (tag:backend) — Backend onboarding\n" +
	"- Recent artifacts (`ctxferry artifact pull <name>` / `open <name>`):\n" +
	"  - `architecture-review` (report, 2026-12-08) https://reports.northwind.dev/r/7d2a5e90-1c4b-4f86-b3d7-e82f06a91c45/index.html\n" +
	"  - `release-checklist` (report, 2026-12-08, queued) — Go/no-go list for 2.14\n" +
	"  - `latency-bench-results` (result, 2026-12-08) https://reports.northwind.dev/r/4a9d2f71-e3c0-4b68-95a1-d7f08c2e6b13/index.html\n" +
	"  - `latency-bench-output` (trace, 2026-12-08)\n" +
	"  - `agent-session-1208` (trace, 2026-12-08, local)\n" +
	"  - …and 2 more (`ctxferry artifact list`)\n"

// injectBefore is everything context inject prints before ## CtxFerry.
func injectBefore() string {
	var b strings.Builder
	b.WriteString(injectHeader)
	for _, o := range injectOverlays {
		b.WriteString("<!-- ctxferry overlay: " + o.ref + " -->\n" + o.body + "\n\n")
	}
	return b.String()
}

// injectScroll keeps the exact-output panel scrolled so that ## CtxFerry
// is its first line, as after the user scrolled down to it.
var injectScroll ui.ScrollState

func kb(n int) string { return fmt.Sprintf("%.1f KB", float64(n)/1024) }

func contextPage(c *ui.Context) {
	projectHead(c, "Context", false)
	split(c, 0.9, 1.1, func() {
		card(c).Padding(0).Gap(0).Children(func() {
			ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).Children(func() {
				h2(c, "Documents").Grow(1)
				ui.Button(c, "New document…")
			})
			docTable(c, -1)
			listFooter(c, "8 visible · device scope covers all Projects here", nil)
		})
		card(c).Children(func() {
			view := 0
			cardHeader(c, icBot, "Injection preview", "What context inject prints in "+chkMain, func() {
				ui.Segmented(c, &view, "Exact output", "Outline").Label("View")
			})
			before, facts := injectBefore(), injectFacts
			lines := strings.Count(before+facts, "\n")
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				muted(c, "Header and 5 overlays · "+kb(len(before))).Grow(1)
				muted(c, "## CtxFerry block · "+kb(len(facts))+" of its 8 KB budget")
			})
			const lh = 15
			ui.Column(c).Background(tk.Sunken).Radius(radiusControl).Border(1, tk.Border).Padding(sp2, 0).Children(func() {
				ui.Scroll(c).TrackScroll(&injectScroll).Height(lh * 25).Children(func() {
					ui.Column(c).Padding(0, sp3).Gap(0).Children(func() {
						ui.Text(c, strings.TrimSuffix(before, "\n")).Font(fontMono).FontSize(10.5).LineHeight(lh / 10.5)
						ui.Text(c, strings.TrimSuffix(facts, "\n")).Font(fontMono).FontSize(10.5).LineHeight(lh / 10.5).ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
					})
				})
			})
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				ico(c, icInfo, 13, tk.Muted)
				muted(c, fmt.Sprintf("Scrolled to ## CtxFerry, line %d of %d. Long lines wrap here only.", strings.Count(before, "\n")+1, lines)).Grow(1)
				iconButton(c, icCopy, "Copy", false)
			})
		})
	})
}

// ---------- Overlay review ----------

func overlayReviewPage(c *ui.Context) {
	projectHead(c, "Context", false)
	split(c, 0.82, 1.18, func() {
		card(c).Children(func() {
			cardHeader(c, icFile, "New document", "", nil)
			name, scope := "gpu-bench", "tag:backend"
			kind := 0
			ui.Column(c).Gap(6).Children(func() {
				muted(c, "Name")
				ui.TextInput(c, &name).Font(fontMono).Label("Name")
			})
			ui.Grid(c).ColumnTracks(ui.Fr(1), ui.Fr(1)).GapX(sp3).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					muted(c, "Scope")
					ui.Select(c, &scope, []string{"device", "project", "tag:backend", "tag:dotnet", "global"}).Label("Scope")
				})
				ui.Column(c).Gap(6).Children(func() {
					muted(c, "Type")
					ui.Segmented(c, &kind, "Overlay", "Reference").Label("Type")
				})
			})
			ui.Column(c).Gap(6).Children(func() {
				muted(c, "Body · Markdown, shown as written")
				ui.Column(c).Padding(sp3).Radius(radiusControl).Border(1, tk.Border).Background(tk.Surface).Gap(2).Children(func() {
					for _, ln := range []string{"# GPU benchmarks", "Run latency benchmarks with", "`ctxferry exec --run --label latency-bench`.", "Compare against the newest", "latency-bench-results before merging."} {
						mono(c, ln)
					}
				})
			})
		})
		previewPanel(c, "Create overlay gpu-bench in tag:backend", "Shared write to tag:backend.", []effect{
			{toneAccent, "Applies to", "Projects tagged backend: atlas-api on this device, and billing-worker wherever it is subscribed."},
			{toneAttention, "Readable by", "Anyone with access to the sync repository northwind/ctxferry-workspace, as plaintext. The tag decides where it applies, not who can read it."},
			{toneNeutral, "Injection here", "Printed by context inject in " + chkMain + " with the other tag overlays: after global ones, before project and device ones."},
			{tonePending, "Sync", "Saved here and queued in the outbox. Other devices read it once the sync service publishes it."},
		}, nil, func() {
			note(c, "To keep it on legion-pc only, choose device scope: it applies to every Project here and never syncs.")
			plainFooter(c, "Cancel writes nothing.", "Cancel", "Create document")
		})
	})
}

// ---------- Resources ----------

func resourcesPage(c *ui.Context) {
	projectHead(c, "Resources", false)
	split(c, 0.72, 1.28, func() {
		card(c).Padding(0).Gap(0).Children(func() {
			ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).Children(func() {
				h2(c, "Resources").Grow(1)
				iconButton(c, icTerminal, "Add…", false).Tooltip("resource add is a terminal handoff")
			})
			ui.Column(c).Padding(sp1).Gap(1).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).Children(func() {
				resRow := func(sel bool, indent float32, name, sub string, st func()) {
					listRow(c, sel, func() {
						ui.Box(c).Width(indent).Shrink(0)
						ico(c, icDatabase, 14, tk.Muted)
						ui.Column(c).Grow(1).Gap(1).Children(func() {
							strong(c, name)
							subtle(c, sub)
						})
						st()
					}).Padding(sp2, sp3)
				}
				resRow(true, 0, resPG, "Primary Postgres", func() { chip(c, toneAccent, icLaptop, "Override") })
				resRow(false, 18, resRep, "Inherits · path /atlas_reporting", func() { subtle(c, "follows") })
				resRow(false, 0, resCache, "Session cache", func() { chipShared(c) })
				resRow(false, 0, "minio-dev", "Local object store", func() { chipDevOnly(c) })
			})
			listFooter(c, "4 Resources · 1 this device only", nil)
		})
		card(c).Children(func() {
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				h2(c, resPG)
				idChip(c, resPGID)
				ui.Spacer(c)
				chipShared(c)
			})
			kvGrid(c, []kvRow{
				{k: "Purpose", v: "Primary Postgres for the API"},
				{k: "Service URI · shared", v: resPGURI, mono: true},
				{k: "Used on this device", fn: func() { mono(c, resPGLocal).FontWeight(600) }},
				{k: "Origin", fn: func() { chip(c, toneAccent, icLaptop, "Endpoint override · legion-pc"); subtle(c, "set 18 Nov") }},
				{k: "Child reporting", fn: func() {
					ui.Column(c).Gap(2).Children(func() {
						mono(c, "postgresql://atlas@127.0.0.1:15432/atlas_reporting")
						subtle(c, "Inherited from the parent, so it follows the override")
					})
				}},
			}).ColumnTracks(ui.Fixed(140), ui.Fr(1))
			ui.Column(c).Gap(6).Children(func() {
				ui.Text(c, "Template fields env can read").FontSize(fsMeta).FontWeight(600).TextColor(tk.Muted)
				ui.Grid(c).ColumnTracks(ui.Fixed(236), ui.Fr(1)).GapX(sp3).GapY(4).Padding(sp2, sp3).Background(tk.Sunken).Radius(radiusControl).Children(func() {
					for _, f := range [][2]string{{"{{res.postgres-primary.scheme}}", "postgresql"}, {"{{res.postgres-primary.user}}", "atlas"}, {"{{res.postgres-primary.host}}", "127.0.0.1"}, {"{{res.postgres-primary.port}}", "15432"}, {"{{res.postgres-primary.path}}", "/atlas"}, {"{{res.postgres-primary.url}}", resPGLocal}} {
						mono(c, f[0]).FontSize(11).TextColor(tk.Muted)
						mono(c, f[1]).FontSize(11)
					}
				})
			})
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				ui.Button(c, "Change override…")
				ui.Button(c, "Remove override…")
				ui.Spacer(c)
			})
			note(c, "CtxFerry never probes a service and never describes an endpoint as reachable.")
		})
	})
}

// ---------- Credentials ----------

func credentialsPage(c *ui.Context) {
	projectHead(c, "Credentials", false)
	card(c).Padding(0).Gap(0).Children(func() {
		ui.Row(c).Padding(sp3, sp4).Gap(sp2).AlignItems(ui.Center).Children(func() {
			h2(c, "Secret bindings")
			subtle(c, "Shared · provider references, never values").Grow(1)
			iconButton(c, icTerminal, "New provider…", false).Tooltip("provider add is a terminal handoff")
			ui.Button(c, "Add binding…")
		})
		table(c, []tcol{{"ALIAS", 116, false}, {"RESOURCE", 128, false}, {"PROVIDER · LOCATOR", 0, false}, {"TRUST MODE", 148, false}, {"USED BY", 176, false}}, 2, 0, func(r, col int) {
			rows := [][]string{
				{bindPW, resPG, provInf + " · " + srcPGPass, "persistent", "PGPASSWORD · staging"},
				{bindStripe, "Standalone", provBW + " · " + srcStripe, "confirm-each-run", "STRIPE_KEY · staging"},
			}[r]
			switch col {
			case 0:
				mono(c, rows[0]).FontWeight(600)
			case 1:
				body(c, rows[1])
			case 2:
				p := strings.SplitN(rows[2], " · ", 2)
				ui.Column(c).Gap(1).Children(func() {
					body(c, p[0])
					mono(c, p[1]).TextColor(tk.Muted)
				})
			case 3:
				if rows[3] == "persistent" {
					chip(c, toneNeutral, icShield, "persistent")
				} else {
					chip(c, tonePending, icClock, "confirm-each-run")
				}
			case 4:
				muted(c, rows[4])
			}
		})
	})
	split(c, 1.25, 1, func() {
		card(c).Children(func() {
			cardHeader(c, icKey, "password", "Checks on this device · each finding is separate", func() {
				iconButton(c, icShield, "Check session and entry", true)
			})
			facts(c, func() {
				fact(c, "Provider session", func() { pill(c, toneOk, "Signed in") }, provInf+" · 14:04:52")
				fact(c, "Entry readable", func() { pill(c, toneOk, "Readable") }, "Checked 14:04:53 · value not shown")
				fact(c, "Execution trust", func() { pill(c, toneAttention, "Needs review") }, "staging here · not enabled on main")
				fact(c, "Endpoint", func() { chip(c, toneAccent, icLaptop, "Override") }, "127.0.0.1:15432 · not probed")
			})
			ui.Row(c).Gap(sp2).Children(func() {
				ui.Button(c, "Edit binding…")
				linkButton(c, "Resource "+resPG, icArrowR).Tooltip("Opens Resources; Back returns here")
			})
		})
		card(c).Children(func() {
			cardHeader(c, icKey, "stripe-test · provider session", "", func() { pill(c, toneUnknown, "Not signed in") })
			muted(c, "bw owns sign-in and unlock. Run bw unlock in a terminal, export the BW_SESSION it prints, then adopt that session there. CtxFerry never receives a master password.")
			cmdBlock(c, cli(dataRoot, "provider login "+provBW))
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				muted(c, "Then check the entry again here.").Grow(1)
				quietButton(c, icSync, "Refresh")
			})
		})
	})
}

// ---------- Runs & artifacts, empty ----------

func runsEmptyPage(c *ui.Context) {
	projectHead(c, "Runs & artifacts", false)
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
		sel := 0
		ui.Segmented(c, &sel, "Library", "Runs").Label("Section")
		muted(c, "atlas-api only · the same views as Artifacts, filtered to this Project")
	})
	card(c).Children(func() {
		ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(36, 36).Radius(18).Background(tk.UnknownSoft).Center().Shrink(0).Children(func() { ico(c, icPackage, 18, tk.Muted) })
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				h2(c, "No runs or artifacts in atlas-api yet")
				muted(c, "Capture happens in a terminal; the desktop never runs a Project's commands. Each command below says what it creates.")
			})
		})
	})
	split(c, 1, 1.18, func() {
		handoffCard(c, handoff2{
			title:    "Capture a report or a file",
			why:      "Creates one artifact and no run. It uploads to the store; a report gets a page URL only while the site check passes.",
			cwd:      chkMainAbs,
			commands: []string{cli(dataRoot, "artifact add", "docs/reports/architecture-review.md", "--project "+atlasAPI)},
			after:    "Refresh shows it in the Library. Runs stays empty.",
		})
		handoffCard(c, handoff2{
			title:    "Record a run and collect its evidence",
			why:      "Creates a run, a trace of its output and a result of the collected files, linked both ways.",
			cwd:      chkMainAbs,
			commands: []string{cliExec("exec --run --label latency-bench --capture-output", "--collect 'bench/**/*.json'", "-- dotnet run --project bench/Atlas.Bench -c Release")},
			after:    "Refresh shows the run in Runs, its trace and result in the Library.",
		})
	})
}
