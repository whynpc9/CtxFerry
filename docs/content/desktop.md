---
title: Native desktop
---

English · [简体中文](zh-CN/desktop.md)

CtxFerry desktop opens the same local Workspace as the CLI, using native MyGo widgets only. It has six destinations. Home answers what needs attention. Projects explain what a Project uses, one tab per concern. Artifacts collects reports, runs and the artifact store across Projects. Plugins are the third-party instructions your agents get. This device holds what belongs to this machine alone. Sync shows what can travel to another device.

## Start the app

Use a desktop session supported by MyGo Native UI and a Go toolchain compatible with `cmd/ctxferry-desktop/go.mod`. On Linux and WSL, MyGo 1.0 needs GTK 4.14 or later (`libgtk-4-1` on Debian and Ubuntu):

```sh
cd cmd/ctxferry-desktop
go run .
```

The window starts at 1280×800 and supports a compact 1024×680 layout. The compact layout uses an icon rail with each destination's attention count. It keeps env, auto-exec rule, Conflict and Backup confirmations in a pinned action bar outside the scrolling page.

To inspect an isolated Workspace, set the same data root for the CLI and desktop:

```sh
export CTXFERRY_DATA_DIR=/path/to/isolated-ctxferry
ctxferry init
cd /path/to/CtxFerry/cmd/ctxferry-desktop
go run .
```

The desktop honors `CTXFERRY_DATA_DIR`, the same variable the CLI uses to select its data root. Every CLI handoff shown by the app includes the current root explicitly.

## Open or create a Workspace

The readiness gate distinguishes a fresh root, a catalog needing migration, a newer schema and an unreadable catalog.

- **Create Workspace** previews the target and initializes the local catalog only after confirmation. No remote is configured and nothing is uploaded.
- **Join a Workspace…** generates a `ctxferry join` command with optional Project subscriptions. Run it in a terminal and choose Refresh. Bind a Checkout afterward from Projects, using the resolved Project ID.
- For migration or diagnostics, use the displayed CLI handoff and then Refresh. The desktop does not migrate a catalog implicitly or expose raw database diagnostics.

After a failed refresh, the last successful snapshot remains visible but stale. Writes, Backup and remote checks stay locked until a successful reread.

## Home

Home's **Attention** list groups what needs a decision by owner, and each item opens the place to resolve it:

- **Sync:** conflicts, blocked records and records waiting for publication, each opening Sync → Queue with the matching filter. A conflict is not also counted as blocked or waiting.
- **Trust:** a Checkout whose reviewed execution definition changed (`execution-definition-changed`) opens that Project's Environment tab on that Checkout.
- **Artifacts:** a queued upload that failed, and a report site whose last privacy check did not pass.
- **Plugins:** a plugin that is on for a Project checked out here, but has no room in its context.
- **This device** counts pending commands and trust reviews individually. Choose **Approvals** to inspect them. This group also flags shims that are off or missing from PATH.

**Finish setting up this device** appears above Attention when setup is incomplete. It covers binding a Checkout and installing agent delivery. Recent reports lists the newest version of up to five report names. Bound Projects shows each Checkout with its variant and trust state. This device reports catalog compatibility, auto-sync and the OS sync service separately.

![Home counts a pending command and a trust review as two requests](assets/desktop-home-attention.png)

*Each Attention item names its owner and opens the tab or section that resolves it.*

## Projects

Projects are grouped by subscription and then name. An unsubscribed Project keeps its identity and offers `ctxferry project subscribe`; the app never substitutes another writable target.

A Project page names its Checkout, branch and variant above seven tabs. Every tab reads from the selected Checkout; **Change Checkout** switches it on Overview.

- **Overview:** local Checkouts with their variant and trust state, tags, remotes and linked Projects.
- **Environment:** the base env and each variant, auto-exec rules, and trust for the selected Checkout.
- **Context:** documents by name and scope beside the private AGENTS.md overlay that `ctxferry context inject` prints for this Checkout.
- **Resources:** each Resource's shared service URI, the endpoint this device uses and where it comes from, and this device's endpoint override. The app never probes a service.
- **Credentials** shows each binding's provider entry, Resource, trust mode and the variants that use it. Check authentication, entry readability and the Resource endpoint separately on this device. Secret values never enter drafts, results or copied commands.
- **Runs & artifacts:** this Project's runs and Library, with `exec --run` and `artifact add` handoffs in the Checkout when nothing is captured yet.
- **Skills:** the Project's approved pins, installed receipts, and install, update, rollback and recovery previews with per-file diffs. Drift blocks confirmation until reconciled and rescanned.

![Project Overview showing atlas-api’s Checkout on staging/preview, the staging variant with trust needing review, and the linked atlas-web Project](assets/desktop-project-topology.png)

### Environment, auto-exec rules and trust

Environment shows the branch read from the selected Checkout and the variant `exec` applies there. Entries, branch patterns and whole variants are added, edited and removed through a review of the change, then a Written / Read back / Published receipt.

**Auto-exec rules** (ADR 0004) choose the commands a shim runs with the Project's env. **Add rule…** checks the rule with the core first: one to eight words, a program name rather than a path, and at most 32 rules. The review shows what matches and what does not, that every variant's definition changes, which devices lose secret delivery until trust is enabled again, and the shim state here. After saving, the receipt reports the shim refresh separately: a failed refresh does not undo the rule. Shims always point at the `ctxferry` CLI, never at the desktop.

**Trust** compares the enabled execution definition with the current one, field by field. Review `ctxferry trust preview` in the selected Checkout before running the matching `ctxferry trust enable --preview <token>`. **Approvals** opens requests for this Project across all variants. Credentials also offers **Project approvals** for a confirm-each-run binding. Choose **Show all Projects** to clear the filter.

Compare **Provider entry** in Credentials with the entry recorded in the request or decision. For Infisical, both views spell out the backend project, environment, path and key. `CLI --from` omits the project and environment when the provider supplies them. If the current provider settings would resolve the reference elsewhere, the app withholds the CLI reference.

![Environment showing the staging variant, the go test rule and a trust review for the change from debug to trace](assets/desktop-environment-trust.png)

![Review of adding the auto-exec rule dotnet test](assets/desktop-rule-review.png)

The env and rules are shared with every device of the Project. A write is queued locally until a confirmed sync includes it.

### Context and overlays

To create an overlay, choose **New overlay document…** and select a scope under **Applies to**. The Project, its tags and global scopes are shared. **This device only (never synced)** selects the `device` scope, which applies on this device even outside a bound Project. Choose **Review change**, then **Save overlay**.

The overlay card also names the plugins active in the Project and links to them.

![Context listing documents beside the injected AGENTS.md overlay preview](assets/desktop-context.png)

![Review of the workstation-rules overlay in the device scope, showing local-only storage](assets/desktop-device-overlay-review.png)

![Resources showing postgres-primary’s service URI and this device’s endpoint override](assets/desktop-resource-endpoints.png)

![Credentials showing the provider reference, trust mode and the staging variant that uses postgres-primary:password](assets/desktop-credential-bindings.png)

If the provider connection fails temporarily, **Entry readable** stays **Unknown**. Check the reported cause and attempt count, then retry after about three seconds.

## Artifacts

Artifacts works across every subscribed Project, or one chosen with the **Project** filter. Links from a Project tab supply its ID, and Back restores the tab.

- **Library** shows the newest version of each name, filtered by kind, storage and name, with contents, storage and page outcome. A link to a specific version clears any kind, storage or name filters that hide it. A version opens its run and its actions: open a hosted page in the browser, open a local copy, download a verified bundle into a new folder, or delete the version after a review. Delete shows the `artifact gc --dry-run` totals and leaves the page's state unconfirmed.
- **Runs:** recorded `exec --run` runs with their command, exit code, revision, variant and device, the artifacts they produced, and an editable summary. **Open in Library** filters the Library by the run.
- **Uploads:** queued versions, and versions kept on this device only. A version kept on this device is uploaded alone after a review naming what becomes shared. **Upload all queued** covers only queued versions of the selected Project.
- **Store** shows the shared store configuration, with credentials shown as provider references only, and the report site's last privacy check. The terminal handoff offers a replacement command when the references can be reproduced using this device's provider settings.
- **Retention:** a prune preview and its receipt, for one Project at a time.

**Hosted page live** identifies a version with a hosted report page. The inspector shows the last site privacy check, and **Sync → Queue** shows whether the artifact record has been published to the shared Git history.

![Library across subscribed Projects with a hosted page for latency-review](assets/desktop-library.png)

![Runs showing the failed latency-bench run, its provenance and collected results](assets/desktop-runs.png)

## Plugins

Plugins does what [`ctxferry plugin`](plugins.md) does, except writing one.

**Seen from** chooses a subscribed Project, or **Outside any Project**. The list shows each plugin's state there, and how much of the 4,096 characters the active ones use. Select a plugin to see why agents get it or not, and the exact text.

- **Settings** come first, if the plugin has any. They stay on this device. A setting without a value is named with the text that waits for it.
- **Where it is on** has a switch for everywhere, for this Project, and for each other Project or tag. A switch saves at once and applies to new sessions. Unlike `plugin disable`, it turns off only that one place. For a shared plugin, it changes every device after the next sync.
- **Mute on this device** keeps the plugin from every agent here, wherever it is on. It is never synced.
- A plugin with no room says how much it needs and links to those that would make room for it.
- **Add plugin…** and **Check for an update** read the source and show all of the text, or what changed in it, before anything is stored.
- **Share with your devices…** and **Remove…** say first what happens on your other devices. The first share of a Workspace asks you to confirm that CtxFerry is up to date on all of them, and a desktop started by an agent refuses it.

![Plugins seen from atlas-api: two plugins active, one muted, and browser-checks on for atlas-web only](assets/desktop-plugins.png)

## This device

This device holds what never syncs:

- **Identity:** name, platform and tags, with a review before changing tags.
- **Shims** shows whether shims are enabled and on the desktop's PATH, along with each program and its rules. An unrouted program shows the PATH fix and `ctxferry shim status` underneath it. PATH is read in the desktop's environment, which can differ from a terminal's. **Turn shims off…** opens a terminal handoff that names the shell profile to clean up.
- **Agent delivery** groups instruction files and hooks by agent. Preview a stale hook update with `--dry-run` before applying it in a terminal. For Codex, check `/hooks` to verify trust. Reload Pi after changing its extension.
- **Approvals** shows pending requests, local decisions and ways to answer from a terminal or agent.
- **Providers:** named providers, with a review before adopting a provider session.
- **Device context and Endpoint overrides** show device-scope documents, legacy local documents, and this device's endpoint overrides across subscribed Projects, including Projects without a local Checkout.
- **Device Skills and Artifact cache** show the device-wide Skill catalog and the artifact cache's size and pins.

![Shims enabled but not on PATH, with the go routing fix and the expanded turn-off command naming the shell profile](assets/desktop-device-shims.png)

### Review an approval

Open **This device → Approvals → Pending** and choose **Refresh** after a command asks for permission. This view covers unanswered requests from the last 24 hours. Selecting an option or copying a command leaves the request pending. Run the command in your own terminal outside the agent session, then refresh.

- **Once** covers the displayed program, arguments and working directory. **15 min** and **1 hour** allow **any command in any directory** with the same bindings, repository, variant and definition. Grant and deny commands include the request ID. If it is stale, review the new request.
- **Persistent trust** shows the Checkout, effective environment, rules and binding sources. Compare the terminal preview with the displayed definition before enabling it. Confirm-each-run bindings still need approval.
- **Deny** blocks the same request for two minutes. Closing the view records no decision.

![A pending command with its directory, binding source and request-specific terminal command](assets/desktop-approvals.png)

**Decision log** shows the latest 100 decisions from the last 30 days on this device. The source identifies the tool that answered. A host can answer automatically. The log can contain command arguments and stays out of sync and backups.

**Ways to approve** offers `ctxferry trust watch`, the Pi extension and optional MCP dialogs for Claude Code and Codex. Opening the desktop never starts a watcher. While a watcher is running, `exec` and shims wait up to 60 seconds. Codex in full access can approve one run without showing a dialog. See [credentials and approvals](credentials.md) before opting in.

![Watcher, Pi extension and client-specific approval options](assets/desktop-approval-methods.png)

## Sync and publication recovery

Sync has three sections:

- **Repository** shows the remote, branch, confirmed commit, last successful sync, history size and latest reachability and privacy check. **Sync once** gives you a command for a single sync.
- **Queue** filters All, Conflicts, Blocked and Waiting records by stable record ID. Inspect revision evidence, blocking reasons, and Written / Read back / Published state. Conflicts open comparison.
- **Backup** reviews source/preflight evidence, a new absolute destination, fixed data scope, optional local-only data, plaintext exposure and acknowledgement before writing.

After publication, **Auto-sync** offers `ctxferry sync auto on` or `off` for this device. When enabled, shared CLI edits can start a background sync and current managed hooks can wait up to three seconds for fresh context. Desktop edits stay queued until a sync runs. **Refresh** and plain `context inject` read local data. The **OS sync service** polls independently and keeps its setting when you switch off auto-sync.

![A confirmed repository with auto-sync on and the OS sync service absent](assets/desktop-auto-sync.png)

Before first publication, check that the remote is reachable and private, then choose **Review export…**. The app calls the core's real preview operation and displays its paths, sizes and SHA-256 digests. Inspect original shared documents separately for pasted secrets. The final `ctxferry sync init --preview <id>` handoff creates the configured branch only if absent; pushed history cannot be recalled.

If first publication loses its acknowledgement, Repository reuses the original preview ID. For an uncertain routine push, it offers one-shot reconciliation with `ctxferry sync`. Backup and Conflict stay locked until Refresh confirms the journal cleared and rereads the confirmed commit.

### Review the queue

From Home, choose **Queue · Conflicts** to open the filtered list. Select the record to inspect its revision evidence and compare the change.

Conflict resolution compares base, local and remote evidence. Keep a whole side, apply a deletion, or replace eligible Context content. Confirmation names the consequence and checks the current conflict token. A stale comparison must be reloaded and chosen again. The receipt identifies the new local revision, not a published result.

![Native Sync queue with the conflicting Deployment runbook selected](assets/desktop-publication-queue.png)

*In Queue, select a conflicted record to inspect its revisions before choosing a resolution.*

## Backup contents and recovery

Every backup includes the Workspace and shared catalog records, shared Context and Project env, Skill pins and sources, shared plugins, queue state, and confirmed Git history when present. Device-scoped and other local-only Context, Checkout bindings, endpoint overrides, subscriptions, plugins you have not shared, plugin settings, and artifacts not yet in the artifact store are included with the local-only option.

Provider-held credential values, provider sessions, Git authentication and execution trust are never included. Skill installation receipts and installed Skill files are also excluded.

Backups are plaintext. Context, env templates, Skill sources and Git history can contain embedded secrets, so review the original content rather than relying on a manifest. The receipt identifies the destination, `manifest.json`, catalog SHA-256, included scope and source snapshot. [Recovery](recovery.md) provides the restore commands and required flags.

## Validation and native capture

Run the repository and desktop suites:

```sh
go test ./...
cd cmd/ctxferry-desktop
go test ./...
go test -tags ctxferry_test ./...
```

The native capture scenario creates isolated data through real CLI/core operations and drives running MyGo windows at both supported sizes. Use a new output directory under `/tmp`.

```sh
python3 capture_redesign.py /tmp/ctxferry-desktop-capture
python3 -B capture_approvals.py /tmp/ctxferry-approvals --revision "$(git rev-parse HEAD:cmd/ctxferry-desktop)"
python3 -B capture_plugins.py /tmp/ctxferry-plugins --revision "$(git rev-parse HEAD)"
```

The last two commands assume a clean checkout. The second captures Home, Approvals, Agent delivery, Sync and Project entry points against a synthetic catalog and a local Git remote. The third captures Plugins. See the [plugins review](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-plugins.md), the [approval and sync review](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-approvals.md) and the earlier [desktop reform review](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-reform.md).
