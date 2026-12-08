package main

import "github.com/egoist/mygo/ui"

func pc(s snap, back string, crumbs ...string) chrome {
	ch := projectsChrome(s, crumbs...)
	ch.back = back
	return ch
}

func allFrames() []frame {
	return []frame{
		{id: "01", slug: "readiness-migration", title: "Workspace readiness: catalog needs migration (17 → 18)", dest: "Shell gate",
			state: "snapGate Mon 5 Oct 09:41; schema 17 catalog, this build reads 18; destinations disabled; writes, checks and Backup locked; migrate handoff; other readiness states listed",
			view:  func(c *ui.Context) { shell(c, gateChrome(), func() { gatePage(c) }) }},
		{id: "02", slug: "home-attention", title: "Home: mixed Attention list", dest: "Home",
			state: "snapNow today 14:05; Attention 5 items: Sync 1 conflict, Trust atlas-api · staging, Artifacts queued upload error + site unverified, This device shims disabled; subdued Sync line: 2 records in the outbox, not yet published, Queue · Waiting, not counted or badged; Recent reports 5; Bound Projects 2 Checkouts",
			view:  func(c *ui.Context) { shell(c, homeChrome(snapNow), func() { homePage(c) }) }},
		{id: "03", slug: "home-all-clear", title: "Home: nothing needs attention", dest: "Home",
			state: "snapClear today 17:36; empty Attention names the last read; uploads published; trust enabled; shims 2 of 2 routed; site protected 17:21",
			view:  func(c *ui.Context) { shell(c, homeChrome(snapClear), func() { homeClearPage(c) }) }},
		{id: "04", slug: "project-list", title: "Project list: subscribed and not subscribed", dest: "Projects",
			state: "snapNow; atlas-api (2 Checkouts, 1 attention), atlas-web (no Checkout here), billing-worker not subscribed and selected with project subscribe handoff",
			view:  func(c *ui.Context) { shell(c, projectsChrome(snapNow), func() { projectListPage(c) }) }},
		{id: "05", slug: "project-overview", title: "Project · Overview", dest: "Projects",
			state: "snapNow; atlas-api identity, linked atlas-web not checked out, 2 Checkouts: ~/code/atlas-api staging/preview → staging (needs review), ~/code/atlas-api-main main → no variant (not enabled: persistent password binding, reachable through exec --use; shown here, not on Home)",
			view: func(c *ui.Context) {
				shell(c, projectsChrome(snapNow, atlasAPI, "Overview"), func() { overviewPage(c) })
			}},
		{id: "06", slug: "environment-trust-changed", title: "Project · Environment: trust changed by a rule", dest: "Projects",
			state: "snapNow, opened from Home's Trust item (Back to Home); base env, variant staging applies by branch, rule dotnet test not routed (shims disabled), trust execution-definition-changed: autoExec; every env entry, variant and rule has quiet Edit… and Remove… row actions",
			view: func(c *ui.Context) {
				shell(c, pc(snapNow, "Home", atlasAPI, "Environment"), func() { environmentPage(c) })
			}},
		{id: "07", slug: "rule-review", title: "Environment: add-rule review", dest: "Projects",
			state: "snapRule today 14:01; rule dotnet test validated; review: matches / does not match, every variant affected, trust on every device, shims disabled here, publication; the core gives auto-exec writes no preview token",
			view: func(c *ui.Context) {
				shell(c, projectsChrome(snapRule, atlasAPI, "Environment", "Add rule"), func() { ruleReviewPage(c) })
			}},
		{id: "08", slug: "rule-receipt", title: "Environment: rule receipt and shim refresh outcome", dest: "Projects",
			state: "snapRuleSaved today 14:02:31; Written 14:02:30 / Read back 14:02:31 / Sync queued, in the outbox; shim refresh reported separately: not run, shims disabled; trust now changed",
			view: func(c *ui.Context) {
				shell(c, projectsChrome(snapRuleSaved, atlasAPI, "Environment"), func() { ruleReceiptPage(c) })
			}},
		{id: "09", slug: "trust-handoff", title: "Trust handoff for staging, with confirm-each-run grant", dest: "Projects",
			state: "snapNow; Back to Environment; changed field autoExec; staging delivers PGPASSWORD (persistent) and STRIPE_KEY (confirm-each-run); trust preview / enable --preview in /home/dev/code/atlas-api; trust grant <token>",
			view: func(c *ui.Context) {
				shell(c, pc(snapNow, "Environment", atlasAPI, "Environment", "Trust · staging"), func() { trustDetailPage(c) })
			}},
		{id: "09b", slug: "environment-synced-rule", title: "Environment: a rule synced from another device", dest: "Projects",
			state: "snapCurl today 16:12; latest atlas-api revision 2c7d9e14 written on studio-mac, read with sync commit 3b95c07, adds rule curl; trust enabled 14:38 now changed: dotnet test → curl, dotnet test; decide: enable (each run is then approved before any secret resolves, because STRIPE_KEY is confirm-each-run: a terminal prompt or a trust grant, otherwise approval-required and nothing delivered) or remove the rule",
			view:  func(c *ui.Context) { shell(c, pc(snapCurl, "Home", atlasAPI, "Environment"), func() { curlPage(c) }) }},
		{id: "10", slug: "context-injection", title: "Project · Context with injection preview", dest: "Projects",
			state: "snapShims today 14:44; 8 documents visible to ~/code/atlas-api in 5 scopes, 3 on this device only (device overlays local-notes and proxy-setup apply to all Projects here), 1 in conflict; exact output of context inject in a scroll panel, scrolled to ## CtxFerry (line 23 of 49): header comment, 5 overlays, then the block as injectionFacts renders it; Outline is a separate view",
			view: func(c *ui.Context) {
				shell(c, projectsChrome(snapShims, atlasAPI, "Context"), func() { contextPage(c) })
			}},
		{id: "11", slug: "context-overlay-review", title: "Context: overlay review, Applies to vs Readable by", dest: "Projects",
			state: "snapShims; new overlay gpu-bench in tag:backend; Applies to Projects tagged backend; Readable by anyone with access to the sync repository as plaintext; injection order; device scope hint",
			view: func(c *ui.Context) {
				shell(c, projectsChrome(snapShims, atlasAPI, "Context", "New document"), func() { overlayReviewPage(c) })
			}},
		{id: "12", slug: "resources-override", title: "Project · Resources: endpoint origin and override", dest: "Projects",
			state: "snapNow; opened from This device · Endpoint overrides (Back); postgres-primary shared URI replaced on legion-pc by an endpoint override; child reporting follows; template fields; no probe",
			view: func(c *ui.Context) {
				shell(c, pc(snapNow, "Endpoint overrides", atlasAPI, "Resources"), func() { resourcesPage(c) })
			}},
		{id: "13", slug: "credentials-checks", title: "Project · Credentials: session and entry checks", dest: "Projects",
			state: "snapNow; bindings password (persistent) and stripe-test (confirm-each-run, standalone); password: session signed in, entry readable, trust needs review, endpoint override, each separate; team-bw provider login handoff",
			view: func(c *ui.Context) {
				shell(c, projectsChrome(snapNow, atlasAPI, "Credentials"), func() { credentialsPage(c) })
			}},
		{id: "14", slug: "runs-artifacts-empty", title: "Project · Runs & artifacts: empty, with capture handoffs", dest: "Projects",
			state: "snapEmpty Tue 6 Oct 09:30, before the first run of atlas-api; artifact add creates an artifact and no run; exec --run --capture-output --collect creates a run, a trace and a result; both in /home/dev/code/atlas-api",
			view: func(c *ui.Context) {
				shell(c, projectsChrome(snapEmpty, atlasAPI, "Runs & artifacts"), func() { runsEmptyPage(c) })
			}},
		{id: "15", slug: "library-all-projects", title: "Artifacts · Library across Projects, with inspector", dest: "Artifacts",
			state: "snapNow; 9 newest versions across atlas-api and atlas-web: stored + hosted report, queued, failed-run result, trace (no hosted page for its kind), local trace, encrypted, fixture, stored without page, local report with a local-only run (the core records no reason it is local); architecture-review selected, its inspector shows Newest of 3 with History",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapNow, "Library"), func() { libraryPage(c, 0, false, func() { reviewInspector(c) }) })
			}},
		{id: "16", slug: "library-stored-no-page", title: "Library: a stored version without a page", dest: "Artifacts",
			state: "snapNow; migration-plan (atlas-web) stored, URL empty: row reads No hosted page; inspector says the site was missing or not confirmed private when this version was uploaded and a page needs a new capture after a passing check; pull and add again handoff",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapNow, "Library"), func() { libraryPage(c, 7, true, func() { planInspector(c) }) })
			}},
		{id: "17", slug: "runs-provenance", title: "Artifacts · Runs with provenance", dest: "Artifacts",
			state: "snapNow; latency-bench today 11:04 exit 1, dirty, variant staging, uses postgres-primary, fixture input bench-dataset (cross-link), summary, 2 produced artifacts",
			view:  func(c *ui.Context) { shell(c, artifactsChrome(snapNow, "Runs"), func() { runsPage(c) }) }},
		{id: "18", slug: "uploads", title: "Artifacts · Uploads: queued with error and two local", dest: "Artifacts",
			state: "snapNow; every row names its version as name@id-prefix; release-checklist@92e6b1c4 queued with its stored last error (could not upload a blob: context deadline exceeded; no time is recorded for it), Upload now / Upload all queued; perf-baseline (linked local-only run) and agent-session-1208 local, one Upload… each, no bulk action",
			view:  func(c *ui.Context) { shell(c, artifactsChrome(snapNow, "Uploads"), func() { uploadsPage(c) }) }},
		{id: "19", slug: "upload-local-review", title: "Uploads: review uploading one local report", dest: "Artifacts",
			state: "snapNow; perf-baseline@f3d27a90 leaves this device; bytes to R2 unencrypted; record syncs; linked run b14f0a6e becomes shared, with its command, summary and provenance; agent-session-1208 stays",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapNow, "Uploads", "Upload "+ver(artBaseline, artBaseID)), func() { uploadReviewPage(c) })
			}},
		{id: "20", slug: "upload-receipt", title: "Uploads: receipt naming the run now shared", dest: "Artifacts",
			state: "snapUploaded today 14:26; perf-baseline@f3d27a90 stored 14:26:04, site check protected 14:26:03, hosted page live; Sync queued: run b14f0a6e now shared and queued with the artifact; 2 still not stored",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapUploaded, "Uploads"), func() { uploadReceiptPage(c) })
			}},
		{id: "21", slug: "store-site-public", title: "Artifacts · Store: configured, site check public", dest: "Artifacts",
			state: "snapStoreSet Mon 5 Oct 10:41; store set from the CLI; Check now: blob bucket ok, site public, identity readable; 1 problem shown in the core wording; Access setup as recommended remediation",
			view:  func(c *ui.Context) { shell(c, artifactsChrome(snapStoreSet, "Store"), func() { storePage(c) }) }},
		{id: "22", slug: "store-not-configured", title: "Artifacts · Store: not configured", dest: "Artifacts",
			state: "snapNoStore Mon 5 Oct 10:14; artifact-store-missing; artifact store set handoff with placeholders, including --encryption-recipient and --encryption-identity-from and no --encrypt-by-default, so filled in it yields frame 21; provider add, then provider login, each with its own copy action",
			view:  func(c *ui.Context) { shell(c, artifactsChrome(snapNoStore, "Store"), func() { storeMissingPage(c) }) }},
		{id: "23", slug: "retention-all-projects", title: "Artifacts · Retention: prune disabled for All Projects", dest: "Artifacts",
			state: "snapNow; Project All Projects, kind trace, older than 30 days; Preview prune disabled with the reason; gc handoff",
			view:  func(c *ui.Context) { shell(c, artifactsChrome(snapNow, "Retention"), func() { retentionPage(c) }) }},
		{id: "23b", slug: "retention-preview", title: "Retention: prune preview for atlas-api", dest: "Artifacts",
			state: "snapPreview today 14:28; atlas-api traces before 8 Nov 14:28: 12 versions, 3.1 GB across them; Delete these 12 against token 7c1e93a4; staleness rule",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapPreview, "Retention"), func() { retentionPreviewPage(c) })
			}},
		{id: "24", slug: "prune-receipt", title: "Retention: prune receipt, no pages to remove", dest: "Artifacts",
			state: "snapPruned today 14:31; 12 traces deleted one by one; 3.1 GB across the deleted versions; no hosted pages to remove (traces never get one), no warnings; Deleted / Read back / Sync queued; gc dry run, then apply",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapPruned, "Retention"), func() { pruneReceiptPage(c) })
			}},
		{id: "25", slug: "delete-version-review", title: "Library: review deleting one version", dest: "Artifacts",
			state: "snapNow; latency-bench-results@9b3e57c1 of 5 Dec (stored, hosted); record tombstone, pages removed if the site bucket answers, unreferenced blobs left to gc by each object's own modification time, run stays; cannot be undone",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapNow, "Library", "Delete version"), func() { deleteReviewPage(c) })
			}},
		{id: "25b", slug: "delete-receipt-site-pages-remain", title: "Delete receipt: site cleanup incomplete", dest: "Artifacts",
			state: "snapDeleted today 14:06, site page removal returned context deadline exceeded; leads with Version deleted. Site cleanup incomplete.; tombstone queued; DeleteArtifact warning verbatim; URL may still be reachable; no cleanup date; artifact gc --dry-run shows eligible objects once the store responds, then apply",
			view: func(c *ui.Context) {
				shell(c, artifactsChrome(snapDeleted, "Library", "Delete version"), func() { deleteReceiptPage(c) })
			}},
		{id: "26", slug: "device-identity", title: "This device · Identity and tags", dest: "This device",
			state: "snapNow; legion-pc linux/amd64, implicit tags linux and linux/amd64, explicit gpu-cuda and docker; add tag bench-host review; studio-mac summary updated 13:40, not a presence signal",
			view:  func(c *ui.Context) { shell(c, deviceChrome(snapNow, "Identity"), func() { identityPage(c) }) }},
		{id: "27", slug: "device-shims", title: "This device · Shims: one program not routed", dest: "This device",
			state: "snapShims today 14:44, desktop relaunched 14:41; shims enabled, directory on PATH; dotnet routed; npm not routed (observed: nvm's bin directory precedes the shim directory in the launch PATH; reordering is a recommendation, not a diagnosis); PATH as the desktop saw it at launch; read-only shim status command; the disable handoff (dry run, then apply) beside the shim status",
			view:  func(c *ui.Context) { shell(c, deviceChrome(snapShims, "Shims"), func() { shimsPage(c) }) }},
		{id: "27b", slug: "device-shims-disabled", title: "This device · Shims disabled, turn-on handoff", dest: "This device",
			state: "snapNow today 14:05, opened from Home's This device item; shims disabled, rules dotnet test and npm test not routed; shim enable --profile ~/.zshrc --dry-run, then apply; relaunch",
			view: func(c *ui.Context) {
				ch := deviceChrome(snapNow, "Shims")
				ch.back = "Home"
				shell(c, ch, func() { shimsDisabledPage(c) })
			}},
		{id: "28", slug: "device-agent-delivery", title: "This device · Agent delivery: instructions only", dest: "This device",
			state: "snapNow; Skill installed, managed blocks in ~/.codex/AGENTS.md and ~/.claude/CLAUDE.md, no SessionStart hook; hook install and skill bootstrap uninstall, each --dry-run then apply, with the state after Refresh",
			view:  func(c *ui.Context) { shell(c, deviceChrome(snapNow, "Agent delivery"), func() { agentPage(c) }) }},
		{id: "29", slug: "device-providers", title: "This device · Providers", dest: "This device",
			state: "snapNow; northwind-infisical (universal-auth) and team-bw (personal); bw session adopted through BW_SESSION in a terminal (provider login handoff); session and entry checks live in Credentials",
			view:  func(c *ui.Context) { shell(c, deviceChrome(snapNow, "Providers"), func() { providersPage(c) }) }},
		{id: "29b", slug: "device-context", title: "This device · Device context", dest: "This device",
			state: "snapNow; local-notes and proxy-setup in device scope apply to all Projects on legion-pc; db-access is a legacy --local document of atlas-api; none sync",
			view: func(c *ui.Context) {
				shell(c, deviceChrome(snapNow, "Device context"), func() { deviceContextPage(c) })
			}},
		{id: "29c", slug: "device-endpoint-overrides", title: "This device · Endpoint overrides", dest: "This device",
			state: "snapNow; 1 override: atlas-api postgres-primary, shared URI and the one used here; opens Project · Resources (frame 12)",
			view: func(c *ui.Context) {
				shell(c, deviceChrome(snapNow, "Endpoint overrides"), func() { overridesPage(c) })
			}},
		{id: "29d", slug: "device-artifact-cache", title: "This device · Artifact cache", dest: "This device",
			state: "snapNow; 1.8 GB of 5 GiB; 9.9 MB pinned for 3 unstored versions, each as name@id-prefix; artifact-cache-full explained; read-only",
			view:  func(c *ui.Context) { shell(c, deviceChrome(snapNow, "Artifact cache"), func() { cachePage(c) }) }},
		{id: "30", slug: "sync-repository", title: "Sync · Repository", dest: "Sync",
			state: "snapNow; remote, branch ctxferry-v1, confirmed 8c41d2e 14:03, history 19.2 MB, new artifact bytes go to R2; any artifact bytes synced before schema 18 stay in Git history (stated as a condition, not as a recorded fact), service running, session check 13:10; sync handoff",
			view:  func(c *ui.Context) { shell(c, syncChrome(snapNow, "", "Repository"), func() { repositoryPage(c) }) }},
		{id: "31", slug: "queue-conflicts", title: "Sync · Queue filtered to Conflicts, from Home", dest: "Sync",
			state: "snapNow; Back to Home; rollback-runbook: base 91f3c7a2, local e3a91c05 on legion-pc 12:10, remote 6b0d4f28 on studio-mac 13:52; queued uploads never appear here",
			view: func(c *ui.Context) {
				shell(c, syncChrome(snapNow, "Home", "Queue", "Conflicts"), func() { queueConflictsPage(c) })
			}},
		{id: "32", slug: "conflict-resolution", title: "Sync · Conflict resolution", dest: "Sync",
			state: "snapNow; Back to Queue · Conflicts; both sides; Keep studio-mac's version chosen; confirms against conflict ID a51f7e08",
			view: func(c *ui.Context) {
				shell(c, syncChrome(snapNow, "Queue · Conflicts", "Queue", "Conflicts", "rollback-runbook"), func() { conflictPage(c) })
			}},
		{id: "33", slug: "backup-review", title: "Sync · Backup review with ADR 0005 scope", dest: "Sync",
			state: "snapNow; from Northwind Labs, new directory, local-only data selected (upload state, pins, 9.9 MB unstored bytes), stored artifacts pulled from R2 again, never-included list (core boundary plus shims and agent-delivery files from the spec), plaintext exposure: Git history to 8c41d2e with any artifact bytes synced before schema 18, and local-only run b14f0a6e with its command, summary and provenance; write disabled until acknowledged",
			view:  func(c *ui.Context) { shell(c, syncChrome(snapNow, "", "Backup"), func() { backupPage(c) }) }},
		{id: "C1", slug: "compact-home", title: "Compact: Home", dest: "Home", w: compactW, h: compactH,
			state: "snapNow at 1024x680; icon rail with the five destinations and count badges 1 · 2 · 1 · 1; same Attention list and waiting line, all 5 Recent reports, Bound Projects and This device · Open as 02",
			view:  func(c *ui.Context) { shell(c, compactChrome(homeChrome(snapNow)), func() { homeCompact(c) }) }},
		{id: "C2", slug: "compact-rule-review", title: "Compact: add-rule review with pinned action bar", dest: "Projects", w: compactW, h: compactH,
			state: "snapRule at 1024x680; same review as 07; Cancel and Add rule pinned under the page",
			view: func(c *ui.Context) {
				ch := compactChrome(projectsChrome(snapRule, atlasAPI, "Environment", "Add rule"))
				ch.actions = func() { ruleReviewActions(c) }
				shell(c, ch, func() { ruleReviewCompact(c) })
			}},
		{id: "C3", slug: "compact-library", title: "Compact: Library with inspector", dest: "Artifacts", w: compactW, h: compactH,
			state: "snapNow at 1024x680; same data as 15; 7 of 9 shown with Load 2 more; architecture-review inspector with Newest of 3 and History, as 15",
			view: func(c *ui.Context) {
				shell(c, compactChrome(artifactsChrome(snapNow, "Library")), func() { libraryCompact(c) })
			}},
		{id: "C4", slug: "compact-shims", title: "Compact: This device · Shims", dest: "This device", w: compactW, h: compactH,
			state: "snapShims at 1024x680; same findings and actions as 27: shim status card, shim status command, disable handoff (dry run, then apply); no banner",
			view: func(c *ui.Context) {
				shell(c, compactChrome(deviceChrome(snapShims, "Shims")), func() { shimsCompact(c) })
			}},
	}
}
