# CtxFerry desktop reform · design round 05

Status: selected final round. Supersedes [round 04](../round-04/README.md), [round 03](../round-03/README.md), [round 02](../round-02/README.md) and [round 01](../round-01/README.md). Spec: [`plans/desktop-information-architecture.md`](../../desktop-information-architecture.md). Basis: ADR 0003, [ADR 0004](../../../docs/adr/0004-auto-exec-rules-and-shims.md), [ADR 0005](../../../docs/adr/0005-artifact-store-and-hosted-reports.md) and the core in `internal/app`.

Every frame is a pure MyGo `ui` tree (`github.com/egoist/mygo v0.10.0`) rendered offscreen by MyGo's own renderer. No HTML, CSS, browser or web view is involved.

## The proposal

The desktop is one window with five destinations: **Home**, **Projects**, **Artifacts**, **This device** and **Sync**. Each answers one question.

| Destination | Question it answers | What it contains |
| --- | --- | --- |
| Home | What needs me? | Attention grouped by owner (Sync, Trust, Artifacts, This device). Recent reports across all subscribed Projects. Bound Projects with each Checkout's branch → variant → trust. |
| Projects | What is this Project's shared truth, seen from this Checkout? | Overview, Environment, Context, Resources, Credentials, Runs & artifacts and Skills. A scope bar (Checkout · Branch · Variant and why) sits above every tab. |
| Artifacts | What was captured, where are the bytes, who can read them? | Library, Runs, Uploads, Store and Retention. A Project filter applies Workspace-wide. |
| This device | What is true only here? | Identity & tags, Shims, Agent delivery, Providers, Device context, Endpoint overrides, Device Skills and Artifact cache. |
| Sync | Has this device's shared truth been published, and is it recoverable? | Repository, Queue and Backup. Carried over from round 10. |

Why this shape:

- **Every state has one owner and one place.** A Home item names its owner and opens that owner's scope and filter. Back restores Home. Sidebar badges count the same items as Home's groups, so a number never means two things.
- **Shared and device-local are never mixed silently.** Shared writes (rules, Context, Resources) go through a review that says *Shared write to Project …*. Device-local state (shims, delivery files, overrides, sessions, cache) lives under This device, or carries a *This device only* chip where it appears inside a Project.
- **Trust is separate from delivery, and routing is separate from rules.** A rule saved is not a command routed. Frame 08 reports the shim refresh separately ("Not run · shims disabled"). Frame 27 shows `Routed` per program, as resolved in the desktop's own environment.
- **Artifacts show three independent facts:** storage (*In the store*, *Queued*, *This device only*), the hosted page (*Hosted page live*, or *No hosted page* with its reason: not stored yet, encrypted, kind has none, this device only, not on the site) and who can read it. Traces and fixtures never get a page, and encrypted artifacts never get one either.
- **The desktop writes only what the core lets it write.** Some operations need a terminal, a profile file or a provider CLI: trust enable, shim enable, hook install, store set, provider login, migration, `artifact gc`. Those become copyable **handoffs**: why it is needed, working directory, numbered commands with `--data-dir`, and what Refresh will show afterwards.
- **Every write reports three facts separately:** WRITTEN, READ BACK and SYNC (queued, or published at a commit). SYNC is about the record reaching other devices, never about the hosted page (frames 08, 20, 24 and 25b).
- **Every version is named as the CLI accepts it:** `name@<id-prefix>` wherever a single immutable version is acted on (uploads, delete, pins, backup).

## Frame inventory

The previews in this directory are 1280×800 px, or 1024×680 px for C1 to C4. Reviewers used 2× renders from the [frozen Round 05 commit](https://github.com/whynpc9/CtxFerry/tree/2d442767d88cb3d5271c5aa25cb5158c0c36fbc9/plans/desktop-reform/round-05). "Today" is Tue 8 Dec. The sidebar's *Confirmed* and the top bar's *Read* come from that snapshot. Full state descriptions are in `frames/manifest.json` (`dataState`).

| id | title | destination | data state |
| --- | --- | --- | --- |
| 01 | Readiness gate: catalog needs migration | Shell gate | Mon 5 Oct 09:41. Schema 17 catalog; this build reads 18. Destinations and writes locked. Migrate handoff. |
| 02 | Home with attention | Home | Today 14:05. 5 items: 1 Sync conflict, 1 Trust (atlas-api · staging), 2 Artifacts (queued upload error, site unverified), 1 This device (shims disabled). Under Sync, a subdued line: 2 records in the outbox, not yet published → Queue · Waiting, counted nowhere. |
| 03 | Home, all clear | Home | Today 17:36. Uploads published, trust enabled, shims 2 of 2 routed, site protected 17:21. |
| 04 | Project list | Projects | atlas-api (2 Checkouts, 1 item), atlas-web (no Checkout here), billing-worker not subscribed, with subscribe handoff. |
| 05 | Project overview | Projects | atlas-api identity, linked atlas-web, 2 Checkouts: staging/preview → staging (needs review), main → no variant (`not-enabled`: the persistent `password` binding is reachable through `exec --use`; shown on the Project, not on Home). |
| 06 | Environment, trust changed | Projects | From Home's Trust item (Back to Home). Base env, variant staging by branch, rule `dotnet test` not routed, `execution-definition-changed: autoExec`. Every env entry, variant and rule has the same quiet Edit… and Remove… row actions. |
| 07 | Add-rule review | Projects | Today 14:01. `dotnet test` validated. Matches / does not match, every variant affected, trust on every device, shims disabled here, sync. |
| 08 | Rule receipt | Projects | Today 14:02:31. Written / Read back / Sync queued, in the outbox. Shim refresh reported separately. Trust now changed. |
| 09 | Trust handoff | Projects | Changed field autoExec. `trust preview` / `trust enable --preview <digest>` in /home/dev/code/atlas-api. `trust grant <token>` for confirm-each-run, in a command block with Copy, beside the rule that each run is approved before any secret resolves. |
| 09b | Synced rule stops delivery | Projects | Today 16:12. Rule `curl` is new since trust was enabled: revision 2c7d9e14, written on studio-mac, read in sync commit 3b95c07. Trust enabled 14:38 is now changed. Enable (STRIPE_KEY is confirm-each-run, so each run is approved before any secret is read: a terminal prompts; otherwise the run stops with `approval-required` and receives nothing, PGPASSWORD included), or remove the rule, which restores the enabled definition so trust reads `enabled` after Refresh with no new enable. |
| 10 | Context and injection preview | Projects | Today 14:44. 8 documents in 5 scopes, including the device overlays local-notes and proxy-setup. Exact output of `context inject` in a scroll panel, scrolled to `## CtxFerry` (line 23 of 49), with sizes and an Outline tab kept separate. |
| 11 | Overlay review | Projects | New overlay gpu-bench in tag:backend. Applies to / Readable by. |
| 12 | Resource with endpoint override | Projects | From This device · Endpoint overrides (Back). postgres-primary overridden on legion-pc. Child reporting follows. |
| 13 | Credentials checks | Projects | password (persistent), stripe-test (confirm-each-run), each with its source as typed (`infisical://northwind-infisical/#PG_PASSWORD`, `bitwarden://team-bw/<item-uuid>`). Session, entry, trust and override are each separate. team-bw adoption handoff. |
| 14 | Runs & artifacts, empty | Projects | Tue 6 Oct 09:30, before the first run. `artifact add` creates one artifact and no run. `exec --run --capture-output --collect` creates a run, a trace and a result. |
| 15 | Library, all Projects | Artifacts | 9 versions covering every storage and page state. architecture-review selected; its inspector reads Versions: Newest of 3 · History. |
| 16 | Stored without a page | Artifacts | migration-plan (atlas-web) stored, URL empty. The row reads No hosted page. The inspector says the site was missing or not confirmed private when this version was uploaded, and that a page needs a new capture. Pull and add-again handoff. |
| 17 | Run provenance | Artifacts | latency-bench exit 1, dirty, variant staging, Resources, fixture input (cross-link), 2 outputs. |
| 18 | Uploads | Artifacts | Every row names its version: release-checklist@92e6b1c4 queued with its stored last error, shown as recorded and without a time; perf-baseline@f3d27a90 and agent-session-1208@6c3f9e21 local, one Upload… each, no bulk action. |
| 19 | Upload review of a local artifact | Artifacts | perf-baseline@f3d27a90 leaves this device (heading, breadcrumb, button). Its linked run b14f0a6e becomes shared. agent-session-1208@6c3f9e21 stays. |
| 20 | Upload receipt | Artifacts | Today 14:26. perf-baseline@f3d27a90 stored · hosted page live. Written / Read back / Sync queued: artifact and run records in the outbox. Run now shared. 2 still not stored. |
| 21 | Store, site public | Artifacts | Mon 5 Oct 10:41. Check now: blob bucket ok, site `public`, Cloudflare steps. |
| 22 | Store not configured | Artifacts | Mon 5 Oct 10:14. `artifact-store-missing`. `artifact store set` handoff with placeholders; `provider add`, then `provider login`, each copyable. |
| 23 | Retention, All Projects | Artifacts | Preview prune disabled, with the reason. gc handoff. |
| 23b | Retention preview | Artifacts | Today 14:28. atlas-api traces > 30 days: 12 versions, 3.1 GB across them. Token 7c1e93a4. |
| 24 | Prune receipt | Artifacts | Today 14:31. 12 traces deleted, 3.1 GB across the deleted versions. No hosted pages to remove, no warnings. Read back: none of the 12 listed. 12 tombstones in the outbox. gc dry run, then apply. |
| 25 | Delete one version | Artifacts | latency-bench-results@9b3e57c1. Record, hosted page (removed if the site bucket answers), blobs no other version uses (gc deletes each once its own modification time is over 7 days old), and run. Cannot be undone. |
| 25b | Delete receipt, site cleanup incomplete | Artifacts | Today 14:06. Leads with "Version deleted. Site cleanup incomplete." The `DeleteArtifact` warning verbatim. The URL may still be reachable. No cleanup date: once the store responds, `artifact gc --dry-run` lists what is eligible, each object by its own modification time; then apply. |
| 26 | Identity and tags | This device | Implicit and explicit tags. Add-tag review. studio-mac summary, which is not a presence signal. |
| 27 | Shims, one program not routed | This device | Today 14:44, desktop relaunched 14:41. dotnet routed. npm not routed: observed that nvm's bin directory precedes the shim directory in the launch PATH; reordering is a recommendation. Read-only `shim status` command. Shim status card with the disable handoff beside it (`shim disable --profile ~/.zshrc --dry-run`, then apply). |
| 27b | Shims disabled, turn-on handoff | This device | Today 14:05, from Home (Back to Home). Both rules not routed. `shim enable --profile ~/.zshrc --dry-run`, then apply, then relaunch. |
| 28 | Agent delivery, instructions only | This device | Skill installed, two managed instruction blocks, no hook. Hook install and full uninstall, each a dry run, then apply, with the state after Refresh. |
| 29 | Providers | This device | northwind-infisical, team-bw. bw session adopted via `provider login` in a terminal. |
| 29b | Device context | This device | local-notes and proxy-setup in device scope apply to all Projects on legion-pc. db-access is a legacy `--local` document of atlas-api. None sync. |
| 29c | Endpoint overrides | This device | 1 override. Opens Project · Resources (frame 12). |
| 29d | Artifact cache | This device | 1.8 GB of 5 GiB, 9.9 MB pinned for 3 versions named `name@<id-prefix>`, `artifact-cache-full` explained. |
| 30 | Sync repository | Sync | Remote, branch, confirmed commit, history, service, check, sync handoff. |
| 31 | Queue filtered to Conflicts | Sync | From Home (Back to Home). rollback-runbook with base, local and remote revision prefixes, each with device and edit time. Queued uploads never appear here. |
| 32 | Conflict resolution | Sync | Both sides headed by revision prefix (e3a91c05, 6b0d4f28). Keep studio-mac's version, confirmed against conflict ID a51f7e08. |
| 33 | Backup review | Sync | ADR 0005 scope. Every backup: Git history to 8c41d2e, including the old-format artifact bytes the upgrade removed from the tree. Local-only: run b14f0a6e linked to perf-baseline@f3d27a90, with command, summary and provenance. Never-included list from `backupBoundary`. |
| C1 | Compact Home | Home | 1024×680. Icon rail with badges. Same data and actions as 02: waiting line, all 5 Recent reports with Open page / Local copy, Bound Projects, This device · Open. |
| C2 | Compact add-rule review | Projects | 1024×680. Same review as 07, with Cancel and Add rule pinned under the page. |
| C3 | Compact Library with inspector | Artifacts | 1024×680. Same data as 15. 7 of 9 rows plus Load 2 more. The inspector carries Versions · History, as 15. |
| C4 | Compact Shims | This device | 1024×680. Same cards and actions as 27: shim table, status card, `shim status`, and the disable handoff (dry run, then apply). |

44 frames in total: 40 at 1280×800 and 4 compact.

## Timeline of the synthetic data

Workspace **Northwind Labs** has these devices:

- **legion-pc** (linux/amd64): this device, with data root `/home/dev/.local/share/ctxferry`.
- **studio-mac** (darwin/arm64).

It has these Projects:

- **atlas-api** (tags backend, dotnet): bound. Checkout `~/code/atlas-api` on `staging/preview` selects variant staging. Checkout `~/code/atlas-api-main` on `main` selects no variant.
- **atlas-web**: linked, not checked out.
- **billing-worker**: not subscribed.

| When | Event | Frames |
| --- | --- | --- |
| Mon 5 Oct 09:41 | Upgrade opens the catalog: migration 17 → 18 needed | 01 |
| Mon 5 Oct 10:14 to 10:41 | No store yet; `artifact store set`; first check finds the site `public` | 22, 21 |
| Tue 6 Oct 09:30 | atlas-api has no runs yet. The first latency-bench at 09:52 becomes the oldest trace pruned later. | 14 |
| Today 14:01 to 14:05 | Rule `dotnet test` reviewed, saved, published at 14:03; trust now changed; shims still disabled | 07, 08, 02, 06, 09, 27b |
| Today 14:06 | One version of latency-bench-results deleted while the store is still unreachable; its pages remain | 25, 25b |
| Today 14:26 | perf-baseline uploaded; the site check passed at 14:26 | 19, 20 |
| Today 14:28 to 14:31 | Prune of atlas-api traces | 23b, 24 |
| Today 14:38 to 14:44 | Trust enabled; shims enabled; desktop relaunched at 14:41 | 27, 10, 11 |
| Today 16:12 | studio-mac adds rule `curl` (revision 2c7d9e14, read in sync commit 3b95c07) | 09b |
| Today 16:12 to 17:36 | The `curl` rule is removed, which restores the definition enabled at 14:38. nvm moves into `~/.zshrc` above the shim block, and the desktop is relaunched. release-checklist's queued upload succeeds on retry, and a site check passes at 17:21. | 03 |
| Today 17:36 | All clear. The main Checkout still reads `not-enabled`, shown on the Project only. | 03 |

Frames not listed read at today 14:05:10 (snapshot `snapNow`). Badge counts follow each snapshot.

## Journeys traced across frames

- **J1 · Bring a device online.**
  1. A fresh or old root stops at the readiness gate (01), whose migration handoff checks with `project list`.
  2. Home (02) lists the remaining device setup under This device and Artifacts.
  3. Project list (04) offers the subscribe handoff for billing-worker.
  4. A store with no configuration shows 22.
- **J2 · Make a bare command use the Project's env.**
  1. Environment (06): Add rule.
  2. Review (07, compact C2): matches `dotnet test …` but not `dotnet build`. Trust must be enabled again on every device. Shims are disabled here.
  3. Receipt (08): Written / Read back / Sync queued. Shim refresh "Not run". Trust shows `execution-definition-changed: autoExec`.
  4. Trust handoff (09): `trust preview` then `trust enable --preview <64-hex digest>` in `/home/dev/code/atlas-api`. Enabled at 14:38.
  5. Home's This device item opens Shims while disabled (27b): `shim enable --profile ~/.zshrc --dry-run`, then the same command without `--dry-run`, then relaunch the desktop from a terminal.
  6. This device · Shims (27, C4) after the relaunch: `dotnet` serves `atlas-api: dotnet test` and is Routed. `npm` is not routed: the frame shows the observed PATH order (nvm's bin directory before the shim directory) and recommends loading nvm above the `# ctxferry:shims:begin` block, and points to the read-only `shim status`. The disable handoff sits beside the shim status at both sizes.
  7. Context (10): injection preview now carries the shim line.
  8. Home all clear (03) once both programs route.
- **J3 · A synced change stops secret delivery.**
  1. Home's Trust item (02) opens Environment (06/09b) with the Checkout and variant selected.
  2. At 16:12, 09b shows the changed rules (`curl` new since trust was enabled; revision 2c7d9e14 from studio-mac).
  3. Two ways forward: the enable handoff (09), or Remove rule… (a reviewed shared write). Enabling does not make `curl` unattended: STRIPE_KEY is confirm-each-run, so `authorize` approves each run before any secret resolves; without a terminal or a grant, the run stops with `approval-required` and gets no secret at all. Removing `curl` restores the definition enabled at 14:38, so trust reads `enabled` after Refresh, with no new enable.
- **J4 · Explain a surprising value.**
  1. Environment (06): branch `staging/preview` matches `staging/*` → variant staging. The base and variant values sit side by side.
  2. Resources (12): postgres-primary's shared URI, replaced on legion-pc by an endpoint override. Opened from This device (29c); Back returns there.
- **J5 · Capture, then read, a report.**
  1. Runs & artifacts handoff `artifact add` (14), which creates the report and no run.
  2. Home Recent reports (02): architecture-review · Hosted page live → Open page.
  3. Library (15, compact C3): the inspector with Open in browser and Versions · History.
  4. The encrypted threat-model offers Local copy only. The queued release-checklist shows its error on its own device (18).
- **J6 · Capture and retrieve run evidence.**
  1. Empty Runs & artifacts (14) with the `exec --run --label latency-bench --capture-output --collect … --` handoff for the Checkout.
  2. Runs (17): latency-bench, exit 1. Provenance: command, revision, branch, dirty, variant, Resources, fixture input as a cross-link.
  3. Its result artifact links to the Library (15), with download.
- **J7 · Set up the artifact store.**
  1. Store not configured (22): `artifact store set` handoff.
  2. Check now (21): blob bucket ok, site `public`, why, Cloudflare Access steps.
  3. Later, a protected check (Home 03, Store state).
  4. Uploads (18): Upload now for the queued report; Upload… with review for a local one (19).
  5. Receipt (20): perf-baseline@f3d27a90 stored, hosted page live; its artifact and run records are in the outbox.
  6. A stored report with no URL reads No hosted page; the inspector says the site was missing or not confirmed private at upload and that a page needs a new capture (16).
- **J8 · Reclaim storage.**
  1. Retention with All Projects (23): prune disabled, with the reason.
  2. Choose atlas-api, traces older than 30 days → preview, 12 versions and 3.1 GB (23b).
  3. Delete these 12 → receipt (24): 3.1 GB across the deleted versions. Traces have no hosted page, so there is nothing to clean up and no warning → `artifact gc --dry-run`, then `artifact gc`.
  4. One stored version with a hosted page: review (25), then a receipt (25b) where the site bucket could not be reached. It leads with "Version deleted. Site cleanup incomplete.", shows the core's warning verbatim, and says the URL may still be reachable. It gives no date: once the store responds, `artifact gc --dry-run` lists what is eligible, each object judged by its own modification time; then `artifact gc`.
- **J9 · Reconcile and back up.**
  1. Home's Sync item (02) opens the Queue filtered to Conflicts (31). The subdued line under it opens the Queue filtered to Waiting: 2 records in the outbox; the sync service is running.
  2. The comparison and choice (32), confirmed against the conflict ID.
  3. Backup (33) shows the ADR 0005 scope and the plaintext exposure, naming any artifact bytes synced before schema 18 that remain in history and the local-only run linked to perf-baseline.

## Changes from round 4

Five findings in two classes (claims the core does not support; actions missing at compact size), fixed everywhere rather than only where reported. Checked against `internal/app` and the built CLI's `--help` (read only).

| # | Finding | Fix | Frames |
| --- | --- | --- | --- |
| 1 | 09b said PGPASSWORD is delivered unattended. `Execute` calls `authorize` (exec.go:427) before `resolveSecrets`, and `authorize` approves confirm-each-run for the whole run: no secret resolves and no process starts until a terminal approves or a valid grant is consumed. | Option A: "each run is approved before any secret is read: a terminal prompts; otherwise curl stops with approval-required and receives nothing until a trust grant." 09's confirm-each-run note joins "What staging delivers" and says "PGPASSWORD included". | 09b, 09 |
| 2 | 25b led with success, gave a cleanup date, and did not say the URL may still work. `gc` judges each object by its own `LastModified` against a 7-day grace. | Heading "Version deleted. Site cleanup incomplete." Site pages: the URL "may still be reachable, and the Project index may still list it". Cleanup: once the store responds, `artifact gc --dry-run` lists what is eligible, each object by its own modification time; no date. 25's effects say the same, and that pages are removed only if the site bucket answers. | 25, 25b |
| 3 | 06 had no way to edit or remove base entries, variants, branch patterns or rules. | Quiet row actions (`rowActions`: Edit… pencil, Remove… trash, 26 DIP, muted) on every base and variant entry and every rule; Edit branch patterns… beside `staging/*`; Remove variant… on the variant bar. The same component on 06, 08 and 09b. Rule rows put the match text under the rule so the actions align. | 06, 08, 09b |
| 4 | Compact frames dropped actions: C3 relied on a list-footer "All versions"; C4 had no way to turn shims off. | Audited every compact frame against its full-size frame. C1 (vs 02): all 5 Recent reports, and This device · Open. C2 (vs 07): Cancel and Add rule already pinned; nothing missing. C3 (vs 15): Versions "Newest of 3 · History" in the inspector at both sizes; the footer link is gone. C4 (vs 27): 27 and C4 now share the same cards: status, table, the npm finding with `shim status`, and the disable handoff (`shim disable --profile ~/.zshrc --dry-run`, then apply; flags from `shim disable --help`). | C1, C3, 15, C4, 27 |
| 5 | Command blocks were not uniformly copyable. | Every command block is `cmdBlockP`: a "Run in a terminal" header with Copy command at the top right. Copy carries the full text, `--data-dir` included (and `--ttl` where chosen). 09's bare `trust grant` line became such a block. `-margin` registers every rendered command and checks it fits. No command is drawn outside a block. | 09 and all handoffs |

**Rule (b) re-sweep of receipts and outcomes.** Each statement now says what the core observed, not what must happen next:
- Sync column on 08, 20, 24, 25b: "Waits for the running sync service" → "In the outbox · sync service running", "Artifact and run records in the outbox", "12 tombstones in the outbox", "Tombstone in the outbox".
- 24 Read back "None of the 12 remain" → "None of the 12 listed". 25b Record "gone from this Library" → "not listed in this Library".
- 20's run row "waits for sync with the artifact" → "in the outbox with the artifact".
- Home's waiting line (02, C1): "The sync service publishes them" → "in the outbox, not yet published. The sync service is running".
- 11's effects: "Other devices read it only after that" → "Other devices read it once the sync service publishes it".
- 25's site cleanup is conditional ("if the site bucket answers").

## Changes from round 3

Six findings, then a systematic evidence sweep. Every fix was checked against `internal/app` and `internal/cli` (read only) and the CLI's `--help`.

| # | Finding | Fix | Frames |
| --- | --- | --- | --- |
| 1 | "Keep curl and enable trust" implied bare `curl` then runs unattended with PGPASSWORD and STRIPE_KEY. STRIPE_KEY is confirm-each-run, so `authorize` (exec.go) still prompts each run in a terminal, or records the request and fails with `approval-required`. | The choice now says so beside it: PGPASSWORD is delivered unattended; STRIPE_KEY stays confirm-each-run, so every run asks in a terminal and, unprompted, stops with `approval-required`. One "Review and enable…" action leads to 09, where the grant details live. 09 now states the lease rules from `GrantLease`/`leaseToken`: a 24-character token; without `--ttl` one run within 1h; with `--ttl` (at most 1h) every run of the same definition and bindings until expiry. | 09b, 09 |
| 2 | "stored while public" and "before any site check passed" were history the record cannot establish. | Row: "No hosted page · not on the site". Inspector, in the spirit of `artifactSiteNote` (artifacts_page.go): "The site was missing or not confirmed private when this version was uploaded. A page needs a new capture." The capture handoff follows (pull, then `artifact add` after `artifact store check` passes). Home's site item and 21 say "Until a check passes, reports are stored without pages." | 15, 16, 02, 21, C3 |
| 3 | `runbooks/rollback.md` fails `validDocName` (`^[a-z0-9][a-z0-9_-]{0,62}$`). Both comparison headers said "revision 8", but revisions are UUIDs (`validUUID(r.Revision)`, sync_round.go). | Renamed `rollback-runbook` everywhere (Home, Queue, comparison, Context list, injection text). 31 shows Base 91f3c7a2 (common base), This device e3a91c05 · legion-pc · today 12:10 and Remote 6b0d4f28 · studio-mac · today 13:52. 32's side headers carry the same prefixes. The token is labelled "conflict ID", as `sync resolve --if-conflict` names it (a UUID from `uuid.NewString`). All other "revision N" text became UUID prefixes (08: 3f09c2d1 → 8b41e6a7; 09b: 2c7d9e14; 29b: 7f2a0c93). | 02, 08, 09b, 10, 29b, 31, 32, C1 |
| 4 | 22's `artifact store set` lacked the encryption flags that 21 shows configured. | Added `--encryption-recipient <age1-recipient>` and `--encryption-identity-from bitwarden://team-bw/<item-uuid>` (both checked against `artifact store set --help`), and a prerequisite for the age identity: an `AGE-SECRET-KEY-1…` saved as a provider item, with its `age1…` recipient. `--encrypt-by-default` is deliberately absent, matching 21's "Not the default". Filling the placeholders with 21's values reproduces 21 exactly. | 22 → 21 |
| 5 | "No Cloudflare Access application covers reports.northwind.dev" asserted a cause; the check only observes that an anonymous request was served. | The fact reads "Served the canary to an anonymous request". The Problem note quotes `checkSite` verbatim: "the site served a file to an anonymous request; protect reports.northwind.dev with a Cloudflare Access application before publishing reports". The Cloudflare steps are now "Recommended: protect the site". | 21 |
| 6 | Backup's Never included lacked shims and agent-delivery files. | Never included now lists, item for item, the union of `backupBoundary` and the spec: provider-held credential values, provider sessions, Git authentication, execution trust, shims, agent-delivery files, Skill installation receipts and installed Skill files. Always included and local-only follow the `copyBackupCatalog` allowlist (Projects, devices, provider definitions without values, Skill records, queue and conflict state; Project subscriptions added to local-only). | 33 |

**Margin pass (before freeze).** A new `-margin` gate (`fixture/margin.go`) lays every frame out headlessly. It reports any text or accessible widget whose right edge passes the window width minus the page padding. It also compares every command's natural width with its code block, requiring 4 DIP of clearance. On its first run it found three problems, all now fixed:
- 09's scope bar ended 8 DIP past the margin. The label "Repository scope" became "Repository", and the value `git-common-dir · ~/code/atlas-api/.git` is kept whole.
- 09's `trust enable` digest line reached its block's padding. `--data-dir` now comes before `--preview`, so the 64-hex digest is the last line, without a trailing backslash. It needs 476 of the block's 492 DIP.
- 25b's two `artifact gc` lines had 1 DIP to spare. The receipt/handoff columns went from 1.45 : 1 to 1.4 : 1, which leaves 9 DIP.

**Correction to the round 3 report.** That report said an unsubscribed linked Project could print an empty slug in `context inject`. This is wrong. `LinkStatus` embeds the stored `ProjectLink`, whose `TargetSlug` is validated on read (identification.go:379), and `projectTopology` only overwrites it when the target is subscribed. No frame relied on the claim.

## Evidence audit

Each frame was read string by string (`grep` of every literal in `screens_*.go`, plus the data states in `frames.go`) against the core's validators and recorded fields.

| Claim type | Rule | Frames checked | Fixes made |
| --- | --- | --- | --- |
| (a) Context names | `validDocName` = `resourceName` `^[a-z0-9][a-z0-9_-]{0,62}$`, not a UUID | 02, 10, 11, 29b, 31, 32, C1 | `runbooks/rollback.md` → `rollback-runbook`. security-baseline, dotnet-conventions, house-rules, local-notes, proxy-setup, onboarding, db-access, gpu-bench pass. |
| (a) Artifact names | `artifactName` `^[a-z0-9][a-z0-9._-]{0,62}$`; default name from `artifactNameFor` | 15–20, 23b–25b, 29d, 33, C3 | None needed. `artifact add ~/tmp/mp/migration-plan.md` yields `migration-plan` (extension stripped). |
| (a) Project slugs, variants | `validSlug` `^[a-z0-9]+(-[a-z0-9]+)*$`, ≤63; `variantName` = slug | 04–14, 17 | None needed (atlas-api, atlas-web, billing-worker; staging, prod). |
| (a) Providers, Resources, bindings | `validateNamedProvider` (`resourceName`, `resourceToken` type/method, project and environment both or neither); Resource and binding names `resourceName`; sources per `parseSecretSource` | 12, 13, 21, 22, 29 | None needed. team-bw, northwind-infisical, postgres-primary, reporting, redis-cache, minio-dev, password, stripe-test pass; `bitwarden://team-bw/<uuid>` and `infisical://northwind-infisical/#PG_PASSWORD` parse. |
| (a) Rule words, shim programs, tags | `parseAutoExecRule` (1–8 words, `shimProgram`, not ctxferry), ≤32 rules; `capabilityTag` | 06–09b, 26, 27, 27b | None needed. |
| (a) Revisions and IDs | Record IDs, revisions, conflict IDs, run and artifact IDs are UUIDs; frames show 8-hex prefixes | 08, 09b, 29b, 31, 32, and every `name@id` | "revision 14 → 15", "revision 15", "revision 16", "revision 8" (twice), "revision 3" replaced by UUID prefixes. "conflict token" relabelled "conflict ID". Unused non-conforming constants (a UUID grant token, a `sha256:` preview, a backup token) removed from data.go. |
| (a) Tokens and digests | Trust preview = `Digest()` 64 hex; lease token `hex(sha256)[:24]`; prune preview 32 hex; R2 account 32 hex; buckets `r2Bucket` | 09, 21, 22, 23b, 24 | 09 now names the 24-character token. Others already conformed. |
| (a) Paths and URLs | Page key `r/<id>/` + `localPage(entry)`; single `.md` entry → `<name>.html`; multi-file with `index.md` → `index.html`; `bundleEntry` | 10, 15, 20, C3 | 20's URL `…/index.html` → `…/perf-baseline.html` (one-file report); Stored row names `perf-baseline.md`. |
| (a) Commands and flags | Each handoff checked with the built CLI's `--help` | 01, 04, 09, 13, 14, 16, 22, 23, 24, 27, 27b, 28, 29, 30 | 22 gained the encryption flags; no other flag was wrong. |
| (b) Causes | Show what was observed; phrase remediation as a recommendation | 09b, 21, 27, C4, 18, 02 | 21 Access diagnosis → core wording + recommended steps. 27/C4 "`~/.zlogin` loads nvm after `~/.zshrc`" → observed PATH order + recommendation. 18/02 "the store did not answer" and the code `artifact-store-unreachable` → the stored `artifact_uploads.error` message, which is what the core keeps. 09b "studio-mac added the rule" → "the rule curl is new since trust was enabled", revision from studio-mac. |
| (b) History and times | No past state or time the core does not record | 16, 15, 19, 20, 27, C4, 18, 02, 30, 33, 25b | 16 (F2). 19 "linked by the migration" → "linked to this version" (the core records no reason a version is local). 20 "last pass was over a day old" → the 24h recheck rule (the old check time is overwritten). 27/C4 "since 14:40, enabled in a terminal" → "directory present · read 14:44:20" (`ShimStatus` has no time). 18/02 "last try 11:30" removed (no upload attempt time is stored). 30 "418 commits" → "19.2 MB of reachable objects" (`history_bytes` only); "sync init, before the schema 18 upgrade" and the claim that history holds old artifact bytes → stated as a condition; check time marked "this session". 33 exposure likewise conditional. |
| (c) Outcomes | Every "after this" true for the shown data, including trust modes, confirm-each-run, variants, shims | 07, 08, 09, 09b, 14, 16, 19, 20, 25, 25b, 27b, 28 | 09b option A (F1); 09 grant scope. 14 "prints the URL" → a report gets a page URL only while the site check passes (on 6 Oct the last check was public). Option B verified: `Digest()` excludes revisions and binding refs, so removing `curl` restores the enabled digest. Sync refreshes shims (`RefreshShims` in sync_round/sync_serve), so a synced `curl` rule is Routed. |
| (d) Journey continuity | A handoff must produce the later frame's state exactly | 22 → 21, 27b → 27, 16 → library, 23b → 24, 25 → 25b, 19 → 20 | 22 → 21 (F4). 16's pull + add creates a new `migration-plan` version, which gets a page only if the check passes first, as 16 now says. |
| (e) Include and exclude lists | Item for item with the spec and the core | 33, 01, 19, 25, 29d, 10 | 33 Never included (F6); Always included and local-only aligned with the `copyBackupCatalog` allowlist; "3 device Context documents" → "3 local-only Context documents" (2 device-scope + 1 legacy `--local`). 10's Recent artifacts and Resources lists re-checked against `recentArtifacts` and `projectResources`. |
| (b) Run approval order | `Execute`: `authorize` (trust, then confirm-each-run approval) runs before `resolveSecrets`; no secret is read for an unapproved run | 09, 09b | Round 4's "PGPASSWORD is delivered unattended" removed; both frames say each run is approved before any secret is read. |
| (b) Receipts | A receipt states what was written, read back and queued; nothing about later sync, cleanup or other devices | 08, 20, 24, 25b, 02, C1 | "Waits for", "remain", "gone" → outbox state and "listed / not listed" (see Changes from round 4). |
| (b) Delete and gc | `DeleteArtifact`: tombstone, then `removeSite`; on error the warning, nothing else. `gc`: per-object `LastModified` + 7 days | 25, 25b | No cleanup date; URL "may still be reachable"; `artifact gc --dry-run` once the store responds. |
| (f) Compact parity | Every action at 1280×800 is reachable at 1024×680 | C1–C4 vs 02, 07, 15, 27 | C1 Recent reports 5 of 5 and This device · Open; C3 Versions · History; C4 disable handoff. |
| (g) Copy | Every command block has Copy with the full command, `--data-dir` and any `--ttl` | all | 09's `trust grant` moved into a block. |

## Changes from round 2

Both seats again scored Clarity lowest (7.9 and 8.0), then Spacing & density and Consistency & polish. Each finding was fixed against `internal/app` and `internal/cli`, and density was treated as a goal of its own (see the spacing rules under Design rules).

| # | Finding | Fix | Frames |
| --- | --- | --- | --- |
| 1 | Backup described history only as possibly holding text, and left out the local-only run linked to perf-baseline. | Plaintext exposure is now itemised. Every backup: Git history to 8c41d2e, which `createWorkspaceBundle` bundles in full, so it carries the old-format artifact bytes the schema 18 upgrade removed from the tree but not from history (ADR 0005). Local-only data: run b14f0a6e, linked to perf-baseline@f3d27a90, with `npm run bench`, its summary and its provenance (91ac3e2 on main, clean, legion-pc, 14 Sep 16:02). "Never included" now follows `backupBoundary`, including Git authentication and installed Skill files. | 33 |
| 2 | "3.1 GB of blobs are now unreferenced" overstated what is known; the gc handoff was one step. | The receipt says "3.1 GB across the deleted versions"; the preview says "3.1 GB across them". The gc card is the same component as 23 and 25b: `artifact gc --dry-run`, then `artifact gc`, explaining that only blobs no live artifact uses go. The single-version review (25) says the same for its blobs. | 23b, 24, 25 |
| 3 | Home hid the 2 records waiting for publication that 30 and 31 show at the same read. | A subdued line under the Sync group: clock icon in muted grey, "2 records waiting for publication. The sync service publishes them; nothing to do.", and Queue · Waiting. It adds to neither the Attention count (still 5) nor the Sync rail badge (still 1); warning tones stay reserved for items that need a person. | 02, C1 |
| 4 | The injection preview claimed to be exact but collapsed three sections under changed headings. | The preview is now the verbatim Markdown `renderInjection` returns, in a mono scroll panel: the header comment, each overlay under its `<!-- ctxferry overlay: scope/name -->` marker in core order, then the `## CtxFerry` block line for line. It opens scrolled to `## CtxFerry` (line 23 of 49). Sizes are measured from the text: header and overlays 1.0 KB, the block 1.9 KB of its 8 KB `InjectBudget`. An Outline tab is a separate view and is not selected. Checked against the code: device-only Resources such as minio-dev are listed (`projectResources` reads every live Resource of the Project); a child inherits its parent's secrets (`resourceSecrets`); atlas-web prints as `not-checked-out`, the raw `LinkStatus`; Reference documents print as `name` (scope) — title, project before tags. | 10 |
| 5 | Uploads named only the series; the version ID first appeared in the receipt. | One `verLabel` component shows `name@<id-prefix>`, the form `resolveArtifactRef` accepts, on every Uploads row, in the review heading, breadcrumb, "Stays here" row and button, on the receipt heading and facts, in Still not stored, and in the cache pins. | 18, 19, 20, 29d, 33 |
| 6 | "Stored and published" sat above "PUBLISHED · Not yet". | Two vocabularies, never mixed. The site: *Hosted page live* or *No hosted page* plus a reason. The record: the evidence strip's third column is now **SYNC**, reading *Queued* (or *Published at <commit>*). Applied to every receipt (08, 20, 24, 25b), every review's last row (07, C2, 11, 26: "Sync"), the Library page column, Home's Recent reports, chips and inspectors. Every receipt opens with the same RECEIPT line: outcome tone, scope and time. | 02, 03, 07, 08, 11, 15, 16, 17, 20, 24, 25, 25b, 26, C1, C2, C3 |

Other corrections from the sweep against the core:

- **06, 09b:** what stops is stated once: "Commands that deliver secrets are refused until trust is enabled again." `Execute` authorises only when the plan delivers secrets.
- **13:** the table title is "Secret bindings", not the type name.
- **16:** the reason no page exists is the fact the Library holds (stored before any site check passed), without a clock time the core does not record for it.
- **22:** "No provider yet?" is now a two-step handoff, `provider add team-bw --provider bitwarden --method personal` (the adapter's only method), then `provider login team-bw`, each with Copy command. The "Until it is configured" card moved into the banner.
- **27b:** `--dry-run` sits on its own continuation line, so no line wraps.

Spacing and consistency: card gaps are 16 everywhere at 1280×800 (Home and Backup used 12); tables, review rows and footers share one rhythm; confirm footers put the token left and the actions right in one row (32 matched 23b); review panels lost their doubled rule above the footer; 27 and 27b share one column split, as do the hook and uninstall handoffs on 28; 29c's override fits on two lines; C4 dropped its banner like 27. Where a frame was crowded, text went first: 09b, 16, 22, 26 and 28 were shortened rather than tightened, and every frame now ends at least 24 DIP above the window (16 in compact) instead of scrolling.

## Changes from round 1

Both reviewer seats scored Clarity (truth to spec and core) lowest. Each finding was fixed and checked against `internal/app` and `internal/cli`.

| # | Finding | Fix | Frames |
| --- | --- | --- | --- |
| 1 | The prune receipt showed site-page cleanup warnings for traces. `deleteArtifact` skips site removal when `Site` is empty, and traces are never published. | The trace prune stays. Its receipt says there are no pages to remove and gives no warnings. The site-cleanup failure moves to a coherent case: deleting one stored, hosted result while the store is unreachable. The new receipt shows the core warning verbatim (`the artifact is deleted, but its site pages remain until artifact gc can reach the store: could not remove the artifact's site pages: …`). The prune token is now 32 hex digits, as `PruneArtifacts` makes it. | 23b, 24, 25, **25b** (new) |
| 2 | Empty Runs & artifacts claimed both commands create a run. | Each handoff states what it creates. `artifact add` creates one artifact and no run. `exec --run --capture-output --collect` creates a run, a trace of its output and a result, linked both ways. | 14 |
| 3 | "Remove everything" showed only the dry run. | Hook install and `skill bootstrap uninstall` are each two steps (dry run, then apply), each with its own Copy command and the state after Refresh. Shims got the same pattern in a new frame for the disabled state (`shim enable --profile ~/.zshrc --dry-run`, then apply). `shim status` is read-only and stays a single command. The "Rewrite profile line…" action was removed: `planManagedBlock` rewrites the block where it is, so re-running `shim enable` cannot reorder PATH. | 28, **27b** (new), 27, C4 |
| 4 | A device-scope document was labelled as applying "in atlas-api". | Device scope reads "All Projects on legion-pc" (and context inject outside any Project). Project-scoped documents keep their Project, including the legacy `--local` db-access. proxy-setup is now a device overlay, so the atlas-api injection preview's device layer holds both device overlays. The `## CtxFerry` block was rechecked against `injectionFacts`: blank line after the heading, Other devices, Resources, Reference documents, and the five newest artifact names of every kind with "…and 2 more". | 10, 11, 29b |
| 5 | The main Checkout showed "Not required" although `password` is a persistent binding. | `trustApplies` is true whenever any persistent binding exists (`exec.go`), so `review` returns `not-enabled` for main, which was never enabled. Shown on Overview, the add-rule review, Credentials and Home's Bound Projects. It is not an Attention item, per the spec. | 02, 03, 05, 07, 13, C1 |
| 6 | The store handoff added `team-bw` but referenced `bitwarden://team/…`. | Every secret source is built from the provider name in use, in the syntax `parseSecretSource` accepts: `bitwarden://team-bw/<item-uuid>` (an exact item UUID) and `infisical://northwind-infisical/#PG_PASSWORD` (provider defaults for project and environment). | 13, 21, 22 |

Spec updates since round 1:

- **J3 (09b):** option B now says that removing `curl` restores the definition enabled at 14:38, so trust reads `enabled` after Refresh, with no new enable.
- **Home site-check item:** shown only when the store has a site. It is unchanged in 02, which has a site and an `unverified` check.

Other corrections from the sweep against the core:

- **09:** the repository scope reads `git-common-dir · ~/code/atlas-api/.git` (`repoScope`). "PreviewTrust" became "trust preview". The confirm-each-run text matches `consumeLease` and the 1h TTL cap.
- **09b, 08:** what stops is "commands that deliver secrets", not just bare `curl`.
- **13, 29:** bitwarden adoption is `provider login team-bw` in the terminal where `bw unlock` exported `BW_SESSION`. The desktop offers no in-app "Adopt session" button, because the adapter reads `BW_SESSION` from its own environment.
- **25, 25b, 24, 23:** gc wording follows `CollectArtifactGarbage`: it runs a sync round first, then deletes unreferenced blobs and site pages older than 7 days.
- **27, C4:** the shim marker is `# ctxferry:shims:begin`, and the cause of npm not being routed is now consistent with a block appended to the end of `~/.zshrc`.
- **21:** the age recipient and identity source no longer overflow their card.

Spacing: 09 and 10 were rebalanced so that commands and the full digest fit without wrapping. Agent delivery became one facts card over two equal handoffs. 27 lost its banner; the launch-time PATH caveat now sits in the On PATH fact.

## Design rules

**Type and spacing.**

- Type: Inter (UI) and JetBrains Mono (IDs, paths, commands, digests), vendored in `fixture/fonts` under the OFL.
- Sizes:

  | Use | Size |
  | --- | --- |
  | Page title | 26 |
  | Section | 16 |
  | Body | 13 |
  | Meta | 12 |
  | Overline | 11 |
  | Mono | 12 |

- Spacing scale: 4 / 8 / 12 / 16 / 20 / 24 / 32.
- Radii: 8 for cards, 6 for controls, pill for chips.

**Spacing and layout rules (settled in round 3).**

- Page padding 20 top and 24 on the other sides at 1280×800; 16 in compact frames. Nothing scrolls at the default size: content ends at least 24 DIP above the window (16 compact), apart from the action bar pinned under a compact review (C2).
- Cards: padding 16, gap 12 between their children, radius 8. Card-to-card gap 16 vertically and horizontally (12 compact).
- Card header: 28 DIP icon tile, title 16, one subtitle line at most; actions top-aligned with the title, flush with the card's right content edge.
- Tables: header and rows 8 DIP vertical padding; a two-line cell (value over a subtle reason) instead of a wider column.
- Fact grids (`kvGrid`): a fixed key column per card. Fact rows with a state chip use three columns (label, chip, detail) wherever they appear.
- Review panels: effect label column 152 DIP, 8 DIP row padding, one rule above the rows and one above the footer, never two.
- Footers: one row, explanation or token at the left, Cancel then the primary or destructive action at the right.
- Handoffs: steps "1 See the change" / "2 Apply", "Run in a terminal" with Copy command (primary for the first step only), command blocks wrapped by the fixture at flag boundaries, then one line of what Refresh shows with Refresh at the right.
- When a frame is crowded, shorten copy before reducing any of the above.

**Tones.** Each tone has one meaning and is never reused for another.

| Tone | Meaning | Icon |
| --- | --- | --- |
| Accent (teal) | navigation, primary action, links, info, hosted page | info, globe |
| Ok (green) | confirmed, verified, stored, routed | check-circle |
| Pending (indigo) | waiting, queued for sync | clock |
| Conflict (amber) | conflicting revisions, plus "attention": changed, stale, unverified, not routed | merge, alert |
| Blocked (red) | failed, blocked, public site, destructive actions | ban, trash |
| Unknown (grey) | not checked, not present, not required | dashed circle |

**Fixed chips.** These words and icons mean the same thing on every frame:

- *In the store* (cloud, green)
- *Queued* (clock, indigo)
- *This device only* (laptop, grey)
- *Encrypted* (lock)
- *Hosted page live* (globe, teal) and *No hosted page* (with its reason on a second line)
- *Routed* (route, green)
- *Not routed* (route, amber)
- *Exit N* (red unless 0)

Kind icons: report = file, result = checklist, trace = activity, fixture = flask.

**Components.**

- Card with a header icon tile.
- `kvGrid` with fixed key columns.
- Tables with a selected row marked by an accent edge bar.
- **Preview panel:** dashed border, black PREVIEW tag, "Nothing has changed yet". Each effect row has an icon, a label and its consequence. It closes with Cancel plus the primary action, or with a red destructive action.
- **Receipt panel:** solid border, an edge in the outcome tone, a RECEIPT line with scope and time, the heading, facts, then the WRITTEN / READ BACK / SYNC evidence strip.
- **Handoff:** terminal icon, why, numbered steps, Copy command, a dark command block with continuation lines, then what Refresh will show.
- **Banner:** tone well with a title and one sentence.

**Wording.**

- Use the spec's nouns exactly: Workspace, Project, Checkout, variant, rule, shim, trust, artifact, version, store, site, run.
- State names are the core's words in code font: `execution-definition-changed`, `artifact-store-unreachable`, `artifact-cache-full`.
- Every command shown is valid CLI syntax and carries `--data-dir /home/dev/.local/share/ctxferry`. For `exec`, the flag comes before `--`.
- Secret values never appear. Templates are shown as typed, and the trust digest is a digest, not a value.
- A preview token is shown only where the core issues one: trust enable, prune, conflict resolution. Reviews for writes the core applies without a token (rule add, tag add, Context create) say "Cancel writes nothing."

## How to reproduce

Run these from `plans/desktop-reform/round-05/fixture` with Go 1.27 or newer. No cgo is needed for offscreen rendering.

```sh
go run . -check                       # no text laid out beyond the window, at both sizes
go run . -audit                       # no one-line text cut with an ellipsis
go run . -margin                      # nothing past the page content margin; every command line fits its block
go run . -contrast                    # every text/surface pair ≥ 4.5:1 (WCAG AA)
go run . -out /tmp/ctxferry-round-05-frames             # 44 PNGs at 2× and a manifest
go run . -out /tmp/ctxferry-round-05-frames -contact /tmp/ctxferry-round-05-sheets
go run . -list                        # inventory with data states
go run . -only 27 -scale 1 -out /tmp/f   # one frame
go run . -window 27                   # one frame in a native window
```

Gate results for this freeze:

- `-check`: 44 frames, nothing beyond the window or sliced by a pinned bar.
- `-audit`: 44 frames, 0 ellipsis-cut one-line texts.
- `-margin`: 44 frames, no text or widget past the page content margin (window width minus 24, compact 16), and no command line wider than its code block less 4 DIP of clearance. `-check` only tests the window edge, so this gate catches overflow into the page padding.
- `-contrast`: 52 pairs, all ≥ 4.5:1. The lowest is 5.11. No pairs were added in round 5.

Run `sha256sum -c SHA256SUMS` from this directory to verify the previews and listed fixture files. Use the checksum file in the frozen commit to verify the original 2× renders.

## Known limitations

- **Acceptance states not drawn.** Each of these is named in text but has no frame of its own:
  - **Readiness:** newer schema and refresh failure. 01 lists them as text.
  - **Agent delivery:** only *instructions only* is drawn. None, hook only and both are not.
  - **Retention:** the stale preview and an interrupted prune. 23b states the staleness rule.
  - **Library:** an empty Library, a filter with no matches, a failed read, and a run that has not arrived.
  - **Overview:** an unavailable Checkout directory. Overview keeps 2 Checkouts, consistent with Home.
  - **Store:** site `failed`. Only `public` (21) and `unverified` (Home 02) are drawn.
  - **Uploads:** a page write that fails and is retried under the same ID.
  - **Home:** two trust items, one per Checkout. Here the main Checkout was never enabled, so it reads `not-enabled` and shows on the Project only.
  - **Trust:** a truly `not-required` Checkout. atlas-api has a persistent binding, so every one of its definitions needs trust.
  - **Sync:** a stopped service, a lost acknowledgement, and an only-blocked queue.
- **Device Skills** has a tab but no frame.
- **Shim refresh target.** Frame 08 says that, with shims enabled, a rule saved from the desktop refreshes the shims to the `ctxferry` CLI. That relies on the core change the spec requires: today `refreshShims` links the shims to the running executable.
- **Injection preview (10).** The text is exact for the fixture's data, but that data (overlay bodies, Resource purposes, document titles) is synthetic, not read from a real catalog. Long lines wrap in the panel; `context inject` prints them unwrapped. The Outline view is a tab only and is not drawn.
- **Waiting records (02, 31).** Home counts 2 records waiting; the Queue's Waiting filter with those two records is not drawn.
- **The compact frames** show 4 representative screens, each with every action of its full-size frame. Every other screen is laid out for 1280×800 only.
- **Edit… and Remove… on 06** open reviews that are not drawn; their shape follows 07 (review) and 08 (receipt).
- **Version History (15, C3)** is a link; the list of a name's versions is not drawn.
- **Copy is static.** Interaction states (hover, focus, pending reads) and the Back stack are implied by breadcrumbs and Back buttons, not animated.
- **Missing core reads.** These are drawn as if the reads the spec lists as missing exist:
  - harness delivery status (28);
  - the Workspace-wide artifact and upload listing (15, 18);
  - per-Checkout trust for Home (02);
  - the last site check (02, 21);
  - cache usage (29d).
- **Recorded times the core lacks.** The upload error (18, 02) has no time, and the repository check on 30 is held for this session only; both are drawn that way. The desktop's own launch time (14:41) is the desktop's, not the core's.
- **Tooltips.** Some secondary buttons carry tooltips naming their CLI handoff. Tooltips are not visible in static frames.
