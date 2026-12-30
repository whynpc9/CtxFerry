# CtxFerry desktop information architecture

**Functional specification for the desktop reform through ADR 0007.** It replaces the specification behind the round 10 design (`plans/desktop-design`). That one was written for ADR 0002: Profiles, Tasks, execution environments, routes and probes. None of those exist any more.

A developer opening CtxFerry usually asks one of five questions:

1. What needs attention on this device?
2. What does this Project give a command or an agent here?
3. Where is the report or evidence a run or an agent produced?
4. Which agents and providers are ready on this device, and what needs my approval?
5. What will travel to another device?

Home, Projects, Artifacts, This device and Sync own those questions, in that order. Names below describe destinations and actions. They can be localized independently of stored identifiers.

## Model the desktop presents

The desktop opens the same Workspace as the CLI ([ADR 0003](../docs/adr/0003-private-agents-overlay-and-minimal-execution.md), [0004](../docs/adr/0004-auto-exec-rules-and-shims.md), [0005](../docs/adr/0005-artifact-store-and-hosted-reports.md), [GLOSSARY](../GLOSSARY.md)).

| Object | Shared through sync | Evidence or choice on this device |
| --- | --- | --- |
| Project and Checkout | Identity, remotes, tags, links, base env, variants with branch patterns, auto-exec rules | Subscription, Checkout bindings, current branch and the variant it selects, execution trust per Checkout's repository and variant, pending requests and decision log |
| Context document | Overlay and reference documents in `project`, `tag:<name>` and `global` scope | `device` scope and legacy `--local` documents; the Markdown `context inject` renders for a Checkout |
| Resource and SecretBinding | Resource tree with one credential-free service URI each; SecretBindings naming a provider, locator and trust mode; named Providers | Device-local Resources; endpoint overrides; provider session; entry readability |
| Skill | Approved pins and Skill groups | Installed target, receipt, file drift |
| Run and artifact | Run and artifact records; the artifact store configuration | Upload state (`local`, `queued`, `stored`) and last error; local cache and pins; the last site privacy check (state and time only) |
| Shims and harness delivery | Nothing; the rules that shims serve are shared | Shim directory, which shims exist, whether each program resolves to its shim; the CtxFerry Skill, managed instruction blocks and the SessionStart hook |
| Sync record | Revisions eligible for exchange with the private repository | Queue, conflicts, confirmed commit, last successful sync, automatic triggers, OS service and backup destination |

These distinctions hold on every screen:

- **Shared and local:** say which one a value is, and for a shared write, that it waits for publication. Only confirmed sync evidence shows a write was published.
- **Preview and receipt:** a preview describes a possible effect. A receipt describes a completed operation, with its target, scope and outcome.
- **Separate findings:** an endpoint, a readable provider entry, execution trust, a routed shim and a stored artifact are each reported separately. One never implies another.
- **Provider-held secret values never appear.** Some core operations the desktop calls resolve a secret internally: an entry check (`StatusSecret`), store operations that read the R2 keys, and decrypting an encrypted artifact. None returns a value to the UI. Values held by a provider are absent from drafts, previews, receipts, copied commands and logs. A template such as `{{secret.pg:password}}` is shown as typed. This guarantee covers provider values only. Text people write (Context bodies, env literals, report files) is shown as written, and can contain anything.
- **Where it applies and who can read it are two facts.** A scope or tag decides where a document or rule takes effect. Storage decides who can read it: shared records are plaintext in the Workspace's sync repository, readable by anyone with access to it. Unencrypted artifacts are readable by Cloudflare. Published report and result pages are also readable by anyone the site's Access policy admits; traces and fixtures are never published. Reviews state both.

## Destination map

| Primary destination | Children in reading order | Starting scope |
| --- | --- | --- |
| Home | Setup checklist (while device setup is incomplete), Attention, Recent reports, Bound Projects, This device summary | Current Workspace and device |
| Projects | Project list → Project: Overview, Environment, Context, Resources, Credentials, Runs & artifacts, Skills | Explicit Project; Checkout where relevant |
| Artifacts | Library, Runs, Uploads, Store, Retention | All subscribed Projects, narrowed by a Project filter. Retention always needs one explicit Project |
| This device | Identity, Shims, Agent delivery, Approvals, Providers, Device context, Endpoint overrides, Device Skills, Artifact cache | This device |
| Sync | Repository, Queue → Record → Conflict resolution, Backup | Workspace, with optional queue filter |

**Catalog is removed.** Each of its tools served one Project at a time, so each becomes a Project tab. Device-wide Skills move to This device. Artifacts becomes a primary destination for two reasons: a report must be easy to reach on any device, and the store, upload queue and retention belong to the Workspace, not to one Project.

The compact window (1024×680) keeps five rail icons in the same order. A badge on a rail icon counts its open attention items, and is never a warning colour for information alone.

### Movement and return

- Keep a stack of origin routes. **Back** restores the calling destination, Project, Checkout, tab, filters and selection.
- **Cross-links push a route.** Each one below is a cross-link, and Back returns to the exact row it left:
  - Home attention item → its target;
  - Run → Library filtered by that run;
  - a Run's fixture input → Library with that artifact selected;
  - an artifact's run → Runs with that run selected;
  - Credential → Resource;
  - Endpoint overrides → Project · Resources.
- **Selections inside a view push nothing.** Choosing a row, changing a filter and switching a Library/Runs/Uploads/Store/Retention section only replace the current route's state.
- Choosing a primary destination in the rail starts at its root. Reselecting the current one returns to its root, except Sync, which returns to the queue filter the user came from inside a conflict.
- Use IDs for Workspace, Project, Checkout, variant, Resource, binding, run, artifact and record. Labels and paths are presentation data, except where the core requires a path.
- Explicit navigation scope wins over remembered filters. A parent change clears child selections, drafts, confirmations and receipts that no longer apply. An asynchronous result belongs to the scope that started it, and never becomes current evidence after the scope changed.
- While a confirmed write runs, hold its target and block navigation. After an interruption or a lost acknowledgement, show **outcome unknown**, reread durable state, and reconcile before offering a retry.
- An unavailable object yields its parent collection and an explanation. Never substitute another writable target silently.
- Before leaving unsaved input, ask whether to keep editing or discard it. After an action completes, reload the affected records and keep any surviving selection and filters.

### Writes and CLI handoffs

The desktop writes where the core already has a reviewed, previewable operation and the write is a shared record or this device's catalog. It hands off to the terminal anything that approves secret delivery, edits the user's shell or harness files, or runs a sync round. A handoff shows:

- the data root;
- the working directory where it matters, such as `trust` and `exec`, which resolve the Checkout from it;
- prerequisites;
- the exact command, with a copy action;
- what to do afterwards, usually **Refresh**.

**Written in the desktop:**

- env entries, variants and branch patterns; auto-exec rules;
- Context documents in every scope;
- SecretBindings; adopting a provider session; checking a binding's session and entry;
- endpoint overrides; device tags;
- Skill install, update, rollback and recovery;
- uploading one artifact the user selected, pull, open, delete, and prune of one Project by preview token; a run's summary;
- `artifact store check`, the repository check and Backup.

**Handed off to the terminal:**

- `trust preview`, `trust enable --preview <token>`, `trust grant <token> --request <id>`, `trust deny`, `trust watch` and per-client MCP registration;
- `shim enable [--profile …]`, `shim disable` and `shim status` (to check PATH in a terminal);
- `skill bootstrap install` with `--instructions`, `--hook` or both, `skill bootstrap uninstall`, `hook install <agent>` and `hook uninstall <agent>`, each with `--dry-run` first;
- `artifact store set …`;
- capture: `artifact add <path> [--kind] [--name] [--local] [--no-wait] [--encrypt | --no-encrypt]` in the Project, and `exec --run [--label] [--capture-output] [--collect <glob>] [--artifact <k>=<ref>] -- <command>` in a Checkout. The desktop never runs a Project's commands;
- setup: `resource add` and `provider add`;
- `artifact gc`, which runs a sync round first;
- `sync`, `sync init --preview <id>`, `sync auto on|off`, `sync uninstall-service`, `join`, `project subscribe` and `project bind`;
- `provider login` for providers that need an interactive sign-in.

**Shim refresh from the desktop.** Saving a rule refreshes enabled shims, and the core points each shim at its own executable (`refreshShims` uses `os.Executable()`, `internal/app/auto_exec.go`). Run from the desktop, that would point every shim at `ctxferry-desktop`. The implementation therefore adds an explicit shim target to the core, which the desktop sets to the `ctxferry` CLI it finds next to itself or on PATH. If none is found, the desktop still saves the rule, reports that the shims were not refreshed, and offers `ctxferry shim enable`. A saved rule and a failed refresh are reported as two outcomes.

## View contracts

Each row is a destination or a step inside one.

| View | What the user needs to know | Actions, result and recovery |
| --- | --- | --- |
| Workspace readiness | Shell-level gate above every destination: data root, loading state, catalog compatibility (schema 20), last successful local read | A fresh root offers create or join. An older catalog migrates through a matching CLI; a newer schema asks to update CtxFerry; an unreadable catalog points to `ctxferry doctor`. After a failed refresh, keep the last snapshot visible as stale and lock every write, check and Backup until a successful reread. A Workspace without a remote works locally. |
| Home | While a required setup step is open, a **Finish setting up this device** card above Attention (see **Setup checklist** below). Then one **Attention** list, grouped by owner, each item with a count, a one-line reason and its target. **Sync:** waiting, conflicts and blocked-only records, as today. **Trust:** a bound Checkout whose current variant was enabled and now reads `execution-definition-changed`, worded "Secret delivery needs review" (delivery is refused only for commands that would deliver secrets). `not-enabled` is shown on the Project, not on Home, because many Checkouts never deliver secrets. **Artifacts:** uploads `queued` with an error, and, when the store has a site, a site check that is `public`, `failed` or `unverified`, older than a day, or never run on this device. **This device:** unanswered command and definition requests in the last 24 hours, counted individually in one row with a link to Approvals. A failed read has its own warning. Also flag when rules exist but shims are disabled; a rule's program does not resolve to its shim in the desktop's environment. A missing CtxFerry Skill or agent delivery is owned by the setup checklist, not Attention. Then **Recent reports**, the newest version of up to five report names across subscribed Projects, and **Bound Projects** with each Checkout's branch, variant and trust state | Each item opens its target with the matching scope and filter. An empty Attention list says "Nothing needs attention on this device" and names the last read; under the setup card it folds to its header, "Nothing else needs attention". An item that clears after Refresh disappears without a receipt. **Recent reports** opens the hosted page in the browser, or a local copy when the report is encrypted, unpublished or not yet stored. An empty Workspace offers the `project bind` handoff in the setup card's first step; Bound Projects then points to it rather than repeating it. |
| Project list | Projects grouped by subscription, then name; for each, bound Checkouts on this device and attention counts | Open a Project. An unsubscribed Project keeps its ID, shows its identity and offers `project subscribe`. A subscribed Project without a usable Checkout still shows its shared records and explains which tabs need a Checkout (Environment's trust and branch, Context injection preview). |
| Project · Overview | Identity, tags, remotes, linked Projects (checked out here or not), local Checkouts with branch, resolved variant and trust state | Choose the Checkout that every tab uses. Linked Projects open their own overview. An unavailable directory is explained and cannot be selected. |
| Project · Environment | For the selected Checkout: branch, resolved variant (explicit, branch match, several matches → `ambiguous-variant`, or none). **Base env** and **variants** with branch patterns, one template per row. **Auto-exec rules**: each rule, what it matches (`dotnet test` matches `dotnet test --filter X`, not `dotnet build`), and on this device whether its program resolves to its shim (`Routed`). **Trust**, read from `PreviewTrust` for this Checkout's repository scope and resolved variant: `enabled` with time, `not-enabled`, `execution-definition-changed` with the changed fields (env, a binding, `autoExec`), or `not-required`. `not-enabled` can coexist with a binding that only `exec --use` delivers. A trust state applies to commands that deliver secrets, never to commands that deliver none | Add, edit and remove env entries, variants, branch patterns and rules. Each write is reviewed first. The review states: the effective result; that it is shared and waits for publication; and which reviewed definitions it changes. A rule change affects every variant. A base env change affects every variant whose effective env changes: a variant that overrides the edited name keeps its effective value and its trust. A change confined to one variant affects only that variant. The review lists the affected variants. Devices that enabled an affected definition stop delivering secrets until trust is enabled again. For a rule, the review also says whether a shim will serve it here, and that devices with shims disabled are unaffected for bare commands. Rule input follows the core: 1–8 words without whitespace, the first a program name and not a path, at most 32 rules per Project. The receipt states Written, Read back and Published separately, and the shim refresh as a separate outcome. Trust offers the `trust preview` and `trust enable --preview <token>` handoff in the Checkout's directory, and after Refresh shows the new state. Open Approvals for the selected Project to review real requests, including those from `confirm-each-run` bindings. |
| Project · Context | Documents visible to the selected Checkout by name, scope (`device`, `project`, `tag:<name>`, `global`), overlay or reference, and local-only or shared. The injection preview: the exact Markdown `context inject` prints here, including the `## CtxFerry` facts, the auto-exec line and Recent artifacts | Open a document with its scope, revision and storage. Create or edit an overlay or reference document in any scope. The review states two things. **Applies to:** this device only, this Project, Projects tagged `<name>`, or every Project. **Readable by:** this device only, or anyone with access to the Workspace's sync repository, as plaintext, whatever the tag. A new device-only document uses `device` scope. Editing a legacy `--local` document keeps it local. Describe missing content or a read failure apart from an empty result. |
| Project · Resources | Resource tree with purpose, storage (shared or this device only), service URI, the endpoint this device uses and its origin (shared, inherited from a parent, endpoint override), and the template fields env can read | Adding a Resource is a `resource add` handoff, also offered when the tree is empty. Set or remove this device's endpoint override with a review; inheriting children follow it. The app never probes a service and never describes an endpoint as reachable. |
| Project · Credentials | SecretBindings: alias, Resource or standalone, provider and locator, trust mode (`persistent`, `confirm-each-run`), the env and variants that use it. Show the full stored entry in the same format as approval requests and decisions. Separately show the CLI `--from` reference only when it resolves to that entry under current provider defaults | Add or change a binding with a review that names the users and the trust consequence. Separately check the provider session on this device and whether the entry is readable (`StatusSecret`), or adopt an existing provider CLI session. A retryable connection failure leaves entry readability unknown. Link to Project approvals on confirm-each-run bindings. A provider that does not exist yet is a `provider add` handoff; sign-in that needs a terminal is a `provider login` handoff. |
| Project · Runs & artifacts | The Artifacts Library and Runs views, filtered to this Project | As in Artifacts. Capture handoffs are scoped here: `artifact add` with the Project, and `exec --run` with `--collect`, `--capture-output` and `--artifact` in the selected Checkout's directory. The empty state offers both. Back returns to the Project. |
| Project · Skills | Pins approved for the Project, their installed state on this device | As in Skills below. |
| Artifacts · Library | Across subscribed Projects or one: name series, newest version first, kind, size and file count, storage state (in the store, queued, on this device only), encrypted, hosted page or why there is none, run outcome. **Why a page is missing** comes only from durable facts: encrypted; never published (traces and fixtures); on this device only; queued, including after a failed page write (the version stays queued and **Upload now** retries it under the same ID); the store has no site. A version already **stored** without a page says it was stored while the site was missing or not confirmed private, and that a later passing check does not publish it. Only such a stored version needs to be captured again to get a page | Filter by Project, kind, run, storage and name. Open the hosted report in the browser; open a local rendered copy; download a verified bundle into a new folder; delete one version, with a review that names what goes (the record, its site pages; blobs become garbage for `gc`) and that it cannot be undone. The receipt reports the catalog deletion and the site page removal separately. The core commits the deletion first, so pages that could not be removed stay reachable until a later `gc`; the receipt says so and offers the `gc` handoff. A run that has not arrived says "not yet on this device", never an error. |
| Artifacts · Runs | Runs newest first: label, command, exit code, duration, variant, Resources used, fixture inputs, revision, branch and dirty flag, device, summary, artifacts produced | Edit the summary (`run note`). Open the Library filtered to the run. A fixture input opens that artifact in the Library. The empty state offers the `exec --run` handoff for a chosen Checkout. |
| Artifacts · Uploads | Every artifact on this device that is not stored. **Queued:** with its last error. **On this device only** (`local`): captured with `--local`, or migrated from an older catalog. The core records no reason, so the desktop never guesses one, and both look the same | **Upload now** for one or all queued artifacts. A `local` artifact is uploaded only one at a time, chosen by the user, after a review that names it and says it leaves this device: its blobs go to R2 and its record syncs. If it has a local-only run (as migrated registrations do), the review also shows that run's command, summary and provenance, which become shared in the same step. There is no bulk action for `local` ones, because some were kept local on purpose. Report each result: stored, published or not, and the warning. When a linked local-only run was published with it, the receipt names that run and its provenance, and states that its record is now shared and queued for sync with the artifact. An unconfigured store shows `artifact-store-missing` and links to Store. |
| Artifacts · Store | Configured or not; account, blob bucket, credential sources as provider references (never values), report site bucket and URL, encryption recipient and whether it is the default; the last site check on this device, which survives a restart: state (`protected`, `public`, `failed`, `unverified`) and time | **Check now** runs `artifact store check` and shows each finding separately: blob bucket read/write, site state, encryption identity readable, problems. Those other findings are not kept, so after a restart only the site state and time are shown until the next check. Configuring or replacing the store is an `artifact store set …` handoff built from the current values; the R2 credentials it names are provider references, created with `provider add` if needed. A site that is not `protected` explains that reports uploaded meanwhile are stored without pages, and stay without them after it passes. |
| Artifacts · Retention | Prune one explicit Project by kind and age (default traces older than 30 days). `gc` reclaims blobs Workspace-wide | Prune is disabled until one Project is chosen; "All Projects" is not a prune scope. **Preview prune** lists the exact versions and bytes, then **Delete these** confirms with the preview's token. The token covers that Project, the kind and the matching versions. A new artifact that does not match keeps it valid; a change to the matching set makes it stale, so preview again. Versions are deleted one at a time. The receipt lists, per version, the deletion and any site cleanup warning, and offers `gc`. After an interruption, reread and show which versions remain before offering to preview again. `gc` is a handoff, because it runs a sync round first. |
| This device · Identity | Device name and ID, OS/arch, tags (implicit OS tags marked), other devices in the Workspace with their tags and when each device's summary was last updated (not a presence signal) | Add or remove this device's tags with a review. Tags describe capabilities to agents and never gate execution. |
| This device · Shims | Enabled or not; shim directory; whether the directory is on PATH at all (`OnPath`); each shim with the rules and Projects it serves, and whether its program resolves to the shim (`Routed`); programs named by rules that have no shim | Enable, disable and the profile line are handoffs. PATH findings are labelled "in the desktop's environment", because the desktop's PATH can differ from a terminal's, especially on macOS. It was fixed when the desktop started, so a profile edit shows only after restarting the desktop, and the view says so. The handoff includes `ctxferry shim status` to check in a terminal. |
| This device · Agent delivery | Skill and Claude Code link, instruction blocks and hooks grouped by detected agent. Registration only establishes what is present on disk | Show how current hooks use `context inject --auto-sync` and link to Sync settings. Preview installs, targeted hook updates, removal of an individual hook and full removal with `--dry-run` first. No automatic file edits. |
| This device · Approvals | Device-local requests and decisions, optionally filtered to one Project. Pending shows the exact command, directory and binding sources or the current definition, changes and Checkout. Decision log covers the latest 100 decisions from 30 days on this device and identifies the answering tool | Refresh reads requests without starting a watcher. Select a command for one run, a timed grant with a wider scope warning, or denial. Bind each to its request ID. Persistent trust uses the matching Project, variant, Checkout and preview digest. Closing or copying records nothing. Ways to approve covers the terminal watcher, Pi and opt-in agent dialogs, including automatic answers by a host. See [ADR 0007](../docs/adr/0007-approval-requests-and-surfaces.md). |
| This device · Providers | Named providers, kind and settings (no secrets) | Adopt an existing provider CLI session (`LoginNamedProvider`), a write reviewed first. `provider add` and `provider login` are handoffs. The core has no read that checks a named provider's session without adopting it, so session checks live in Project · Credentials, through a binding. |
| This device · Device context | Documents in `device` scope and legacy `--local` documents across Projects | Open and edit as in Project · Context, with the review stating they never sync. |
| This device · Endpoint overrides | Every override on this device, by Project and Resource, with the shared URI it replaces | Opens Project · Resources at that Resource. |
| This device · Device Skills | Skills installed outside a single Project, local packages, receipts and drift | Install, update, rollback and recovery as in Skills. Approving a shared pin is a CLI handoff. |
| This device · Artifact cache | Cache size and limit, bytes pinned because they have not reached the store | Read-only. Explains that a capture fails with `artifact-cache-full` before an unstored artifact is evicted. |
| Skills (Project or device) | Skill, target, approved pin, installed pin, source and ownership | Install, update, roll back to the previous version, or recover an interrupted install. Inspect the candidate and per-file changes, including installed-to-local drift and installed-to-candidate diffs. Drift blocks confirmation until reconciled and rescanned. The receipt names the target and version. |
| Sync · Repository | Remote, branch, confirmed commit, history size, last successful sync and latest remote check. Display this device's auto-sync preference, any pause and the independent OS service | Check reachability and privacy on demand. Review the first export and hand off `sync init --preview <id>`. Resume an uncertain first push with its original preview ID. After a confirmed publication, offer a single `sync` and separate `sync auto on` or `sync auto off` commands. Desktop edits wait for a sync round. Refresh reads local state. Artifact bytes stay outside Git. |
| Sync · Queue and Record | Waiting, conflicted and blocked records by stable ID, with Project, kind (including `run`, `artifact`, `artifact-store`) and revision evidence | Unchanged. An artifact record waits only after its bytes are stored. The record view says so, because a queued upload never appears here. |
| Sync · Conflict resolution | Record identity, local and remote versions, deletion state | Unchanged: keep a whole side, including deletion; replace Context content where eligible; confirm against the conflict token; reload when stale. |
| Sync · Backup | Workspace, new absolute directory, optional local-only data, plaintext exposure | Unchanged, with the ADR 0005 scope: local-only data includes upload state, pins and the bytes of artifacts not yet stored. Stored artifacts are pulled from R2 again. Execution trust, shims, agent delivery files, provider sessions and Skill receipts are never included. |

## Journeys

1. **Bring a device online.** Choose the Workspace before initializing the data root.
   - **Create:** initialize locally, then bind a directory to create the first Project. To publish, follow Repository's first publication.
   - **Join:** from a fresh root, `join` with explicit subscriptions, then bind the Checkout with `project bind . --project <id>`.
   - **Either way**, Home's setup checklist shows the two required steps until both read back as done: bind a Project directory, and deliver context to agents. Shims if any subscribed Project has rules, and a site check never run on this device, stay Attention items. Each opens This device or Artifacts · Store. Provider sessions are checked per binding in Project · Credentials.

### Setup checklist

A card on Home, **Finish setting up this device**, derived from reads Home already makes. Nothing is persisted: it shows while a required step is open, clears after Refresh once both are done, and returns when either regresses, on any device, not only on first run.

| # | Step | Done when | Opens | In the step while open |
| --- | --- | --- | --- | --- |
| 1 | Bind a Project directory | `DesktopSnapshot.Bindings` is non-empty | Projects (the list, never a previously open Project) | `ctxferry project bind . --data-dir …` |
| 2 | Deliver context to agents | `ReadAgentDelivery` reports the CtxFerry Skill `installed` and a delivery mode other than `none` | This device · Agent delivery | **Show commands** unfolds the same plan Agent delivery shows, each install with its `--dry-run` form first |

- Each step is an Attention-style row: state icon, title, one-line reason, link to its target. The header has the item count and the read time.
- A failed read is never done: `BindingsErr`, `deliveryErr`, or a delivery file read back as `unreadable` while delivery is incomplete shows "unreadable" with the classified error and no handoff, and the card stays.
- While the evidence read is in flight, step 2 shows "reading…". The card mounts for that state only when step 1 is already open, so an established device never flashes it at launch.
- Agent delivery incomplete appears only in this card; Attention has no item for it, because any such state reopens the card. The open steps count toward the Projects and This device badges and the compact Attention pill.
- An optional line links Shims, Artifacts · Store and Sync · Repository (first publication), without checkboxes. A last line points to a Project's Context tab for the injection preview; the desktop cannot verify an agent received context, so this is never reported as done.
- A Skill that is missing or stale beside a working delivery gets a plain `skill bootstrap install` step in Agent delivery's plan, which leaves the instruction blocks and hook in place.
- A `ctxferry` Skill that CtxFerry did not install (`foreign`) makes bootstrap refuse every install and uninstall. The step then says so, with no handoff, and links to Agent delivery. There, the plan offers only commands that carry `--force`, each named as replacing that Skill, never one that would stop at it.
2. **Make a bare command use the Project's env (ADR 0004).** Project → Environment → **Add rule** `dotnet test` → review: it matches `dotnet test …` but not `dotnet build`; trust on every device must be enabled again; shims are disabled here, so bare commands stay unchanged until they are enabled → save → receipt → the Trust panel shows `execution-definition-changed: autoExec` → `trust preview` / `trust enable` handoff in the Checkout → Refresh → `enabled`. Then This device → Shims → `shim enable --profile ~/.zshrc` handoff → relaunch the desktop from an environment that has the new PATH (a terminal, or a login session that reads the profile) → shim `dotnet` serves `atlas-api: dotnet test` and `Routed` is true in the relaunched desktop's environment → only then does Home clear the shim item. If the desktop is launched from somewhere that does not read the profile, the item stays, and the view points to `ctxferry shim status` in a terminal. Had shims been enabled before the rule was added, the save would have refreshed them to point at the `ctxferry` CLI, never at the desktop.
3. **A synced change stops secret delivery.** Home → Trust item "atlas-api · staging: secret delivery needs review" → Environment with the Checkout and variant selected → the changed fields: a new rule `curl`, written on another device → decide. Enable through the handoff, or remove the rule (a shared write, reviewed). Removing it restores the definition that was enabled, so trust reads `enabled` again after Refresh, with no new enable. A Checkout whose current variant was never enabled never shows this item. A change confined to another variant does not show it either.
4. **Explain a surprising value.** Home → Project → Checkout → Environment → the resolved variant and why (branch `staging/preview` matches `staging/*`) → the entry's base and variant values → the Resource's endpoint and its origin (endpoint override on this device) → Back returns to the same row.
5. **Capture, then read, an agent's report.** The agent runs `ctxferry artifact add docs/reports/architecture-review.md` (or the user copies that handoff from Project · Runs & artifacts) → on another device, Refresh after sync → Home → Recent reports → `architecture-review` → open the hosted page in the browser. If it is encrypted, open a local copy, which decrypts with the identity from the provider. If it is still queued on the device that wrote it, it does not appear here, and that device's Home shows the upload error.
6. **Capture and retrieve run evidence.** Project → Runs & artifacts (empty) → copy the `exec --run --label latency-bench --collect 'bench/**/*.json' -- …` handoff for the selected Checkout → run it in a terminal → Refresh → Runs → `latency-bench` (exit 1) → provenance: command, revision, branch, dirty flag, variant, Resources and inputs → its result artifact (a cross-link to the Library) → download to a new folder, verified → Back restores the run.
7. **Set up the artifact store.** Artifacts → Store (not configured) → `artifact store set` handoff → Refresh → **Check now** → blob bucket read/write ok; site `public` → the explanation (no Access application covers the domain) and the documented Cloudflare setup → fix outside CtxFerry → **Check now** → `protected` → Uploads → **Upload now** for the queued reports → stored and published; the hosted URLs appear in the Library. A report stored while the site was `public` stays without a page, and the Library says why.
8. **Reclaim storage.** Artifacts → Retention → choose `atlas-api` → traces older than 30 days → **Preview prune** (12 versions, 3.1 GB) → **Delete these** → receipt → `gc` handoff for the blobs.
9. **Reconcile two devices** and **take a backup while offline**: unchanged from the previous spec. Home's conflict item → filtered Queue → comparison → keep a side or replace Context → confirm → return. Backup stays blocked by an uncertain push until reconciled.

## Acceptance before visual design

- **Readiness:** fresh root, catalog needing migration (schema 19 → 20), newer schema, refresh failure after a successful read. Each shows its own recovery and locks writes.
- **Approvals:** open a pending command and a persistent trust definition, check the scope of a timed grant, and inspect a recorded denial. A retry keeps the same selection. After resolution, a later request for that command must require a new selection.
- **Auto-sync:** a confirmed repository with an independent OS service. Changing the preference externally and refreshing updates only the trigger status.
- **Trust:** one Project with two Checkouts on different branches selecting different variants. Each Checkout shows its own variant and trust state. With both enabled, adding a rule makes both show `execution-definition-changed` with `autoExec`, and Home shows two items. Editing only one variant's env changes only that variant's state. A Project whose env and bindings deliver no secrets shows `not-required`. A persistent binding reachable only through `exec --use` shows `not-enabled` on the Project and nothing on Home. A base env edit to a name that a variant overrides leaves that variant `enabled`. A `confirm-each-run` binding shows the `trust grant` handoff.
- **Rules and shims:** a rule naming a program with no shim; the shim directory on PATH but behind the real program, so `Routed` is false; a Project whose rules a disabled shim set would serve. With shims enabled, saving a rule from the desktop leaves every shim pointing at the `ctxferry` CLI, and bare `dotnet test` still runs through it. With no CLI found, the rule saves and the shim refresh is reported as not done. Invalid rule input (a path, nine words, a 33rd rule) is refused before review with the core's reason.
- **Agent delivery:** none installed, instructions only, hook only, both. Each is shown as found. The desktop writes none of these files itself.
- **Artifacts:** stored and published report; encrypted report (no hosted page, local copy); result from a failed run; trace kept with `--local` next to a migrated report, both `local`: neither is uploaded by **Upload now**, and uploading the report leaves the trace on this device. Cancelling that review keeps the report and its migrated run local; confirming queues both records for sync; a page write that fails leaves a version queued, and a retry stores and publishes it under the same ID; queued upload with an error; a report stored while the site was `public`, still without a page after a later `protected` check; a run that has not arrived; a store whose site check is `unverified` and one that `failed`; no store configured. Every artifact state, page explanation and upload result is distinct.
- **Retention:** prune is disabled with "All Projects". A new trace newer than the cutoff leaves the preview valid; an old trace deleted or added in the meantime makes it stale, and it cannot delete. An interrupted prune rereads and lists what remains. A delete of a stored version names its site pages. With the site bucket unavailable, the receipt reports the record deleted, the pages not removed, and the `gc` handoff.
- **Navigation:** Home items open the right scope and filter; Back restores them. Run → fixture input → Back restores the Run. Run → Library filtered by run → select an output → Back restores the Run (selecting the output pushes nothing). Switching the Project filter in Artifacts while a read is pending never shows the old result as current.
- **Empty, filtered, unavailable and failed:** an empty Library, a filter with no matches, an unavailable Checkout directory and a failed read are four different outcomes, with capture handoff, clear filter, select Checkout and retry actions. From an empty Project, the `exec --run --collect` handoff, run in a terminal, then Refresh, shows the run and its result linked both ways.
- **Secrets:** with a known provider value in the fixture, an entry check, a store check and opening an encrypted report all succeed, and the value appears in no draft, preview, receipt, copied command or log.
- **Previews and writes:** cancelling any review writes nothing. For a failed or interrupted write, reread the actual state before offering a retry. Every shared write reports Written, Read back and Published separately.
- **Sync and Backup:** unchanged acceptance from the previous spec: only-blocked queue, conflict holding a dependent, stopped service, lost acknowledgement during first publication and during routine sync, recovery before Backup.

## Basis

- **Model:** ADR [0003](../docs/adr/0003-private-agents-overlay-and-minimal-execution.md), [0004](../docs/adr/0004-auto-exec-rules-and-shims.md) and [0005](../docs/adr/0005-artifact-store-and-hosted-reports.md), and the [GLOSSARY](../GLOSSARY.md).
- **Core operations the views rely on:**
  - `ChangeAutoExec`, `ShimStatus`, `PreviewTrust` (`internal/app/auto_exec.go`, `trust.go`);
  - `InstallHook` with `dryRun` and the managed instruction block (`harness.go`);
  - `ShowArtifactStore`, `CheckArtifactStore`, `ListArtifacts`, `ListRuns`, `NoteRun`, `PushArtifacts`, `PullArtifact`, `OpenArtifact`, `DeleteArtifact`, `PruneArtifacts` (`artifact_*.go`);
  - `ListDevices`, `ChangeDeviceTags`, `ListProviders`, `LoginNamedProvider`, `StatusSecret` and the existing desktop reads.
- **Missing core reads** the implementation must add rather than reimplement in the desktop:
  - a harness delivery status, which `InstallHook` dry runs and `planInstructions` can provide;
  - a Workspace-wide artifact and upload listing across subscribed Projects;
  - per-Checkout trust state for Home;
  - the last site check on this device (state and time from `artifact_site_checks`), which `ShowArtifactStore` does not return;
  - artifact cache usage.
- **Core change** the implementation must make: an explicit shim target, so a rule saved from the desktop refreshes shims to the `ctxferry` CLI (see Writes and CLI handoffs).
- **Desktop rule:** call `PushArtifacts` with no refs only to upload `queued` artifacts, and with one explicit ID for a `local` one. Never pass `allLocal`.
- **Not supported by the core, and not offered:** republishing a stored version's site pages, and checking a named provider's session without adopting it.
- **Unchanged:** Sync, Conflict and Backup carry over from the [round 10 design](desktop-design/README.md) and the [ADR 0005 desktop review](../docs/development/desktop/review-adr-0005.md). The Artifacts Library starts from the implemented page.

## Independent review record

Both seats reviewed read-only against the ADRs and the code: GPT-6.2 Astra (high reasoning, `codex exec`) and K3.1 Pro (`kimi`).

| Round | GPT-6.2 Astra | K3.1 Pro |
| --- | --- | --- |
| 1 | Requested changes, 6 findings: bulk upload could send `--local` artifacts, shim refresh from the desktop targets the GUI binary, trust conflated with delivery, Context exposure, prune scope, capture handoffs | Requested changes, 6 findings: `local` origin not recorded, prune scope, capture handoffs, no durable missing-page reason, Resource and Provider setup, no non-adopting session check |
| 2 | Requested changes: shim relaunch, base env vs variant override, Back from a Run; new: migrated run goes shared, secret boundary, delete before site cleanup, page-write retry | Requested changes: `--no-wait`; new: last site check read, instruction-only removal unsupported, migrated run goes shared |
| 3 | Approved | Requested that the upload receipt name the linked run that becomes shared |

The final edit adds that run to the Uploads receipt. The three-round limit was reached before an independent recheck of this edit.
