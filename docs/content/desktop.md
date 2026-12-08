---
title: Native desktop
---

English · [简体中文](zh-CN/desktop.md)

CtxFerry desktop opens the same local Workspace as the CLI, using native MyGo widgets only. Home answers what needs attention, Projects explain what a Project uses on this device, Catalog holds cross-Project tools, and Sync shows what can travel to another device.

## Start the app

Use a desktop session supported by MyGo Native UI and a Go toolchain compatible with `cmd/ctxferry-desktop/go.mod`:

```sh
cd cmd/ctxferry-desktop
go run .
```

The window starts at 1280×800 and supports a compact 1024×680 layout. The compact layout uses an icon rail and keeps env, Conflict and Backup confirmations in a pinned action bar outside the scrolling page.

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

Home separates **Waiting**, **Conflicts**, and **Blocked** counts. A conflict is not also counted as blocked-only or waiting. Each tile opens Sync → Queue with the matching filter.

The Bound Projects card shows real local directories and flags unavailable paths. This device shows catalog compatibility, local read time, sync service state and the last confirmed commit separately from provider or publication claims. An empty Workspace includes a real `ctxferry project bind` handoff.

![Native Home with one conflict and the bound atlas-api Project](assets/desktop-workspace-overview.png)

*Home in the example workspace. The Conflicts tile opens the queue filtered to the one record that needs a decision.*

## Projects and Environment

Projects are grouped by subscription and then name. An unsubscribed Project retains its identity and offers `ctxferry project subscribe`; the app never substitutes another writable target.

A subscribed Project overview lists its local Checkouts and its topology. The selected Checkout's Git branch decides which env variant applies there.

![Project Overview showing atlas-api’s local Checkout, the staging variant, tags, remote and linked atlas-web Project](assets/desktop-project-topology.png)

Environment provides:

- the branch read from the selected Checkout and the variant `exec` applies there, with a warning when several variants match;
- the base env and each variant with its branch patterns, one template per row;
- add, edit and remove for entries, branch patterns and whole variants, each with a review of the change before saving, and a Written / Read back / Published receipt;
- the private AGENTS.md overlay, with an editor for each applicable document and the Markdown `ctxferry context inject` prints for this Checkout. The preview includes the active variant's env names and each Resource's effective SecretBinding aliases, including any confirmation requirement.

The env is shared with every device of the Project. A write is queued locally until a confirmed sync includes it, and it changes the reviewed execution definition, so devices with secret delivery enabled review trust again.

To create an overlay, choose **New overlay document…** and select a scope under **Applies to**. The Project, its tags and global scopes are shared. **This device only (never synced)** selects the `device` scope, which applies on this device even outside a bound Project. Choose **Review change** to check who receives the overlay, then **Save overlay**.

Context lists documents by name and scope for the selected Checkout, marks overlays and local-only documents, and opens a document with its scope, revision and storage. Resources lists the Project's Resources with their purpose and endpoint, and each opens in Resources & endpoints.

![Review of removing a variant entry on atlas-api, naming the base value that applies afterwards](assets/desktop-environment-preview.png)

*Removing a variant's entry is a review first. It names the base env value that applies afterwards.*

![Review of the workstation-rules overlay in the device scope, showing local-only storage](assets/desktop-device-overlay-review.png)

![Context tab listing the device-only workstation-rules overlay, the shared house-rules overlay and the deployment runbook](assets/desktop-context.png)

## Catalog

Catalog links four tools with an explicit subscribed-Project scope:

- **Resources & endpoints:** each Resource's shared service URI, the endpoint this device uses and where it comes from, attributes, the template fields to use in env, and an editor for this device's endpoint override. The app never probes a service.
- **Credential bindings:** the Project's SecretBindings with their `--from` source, Resource, trust mode and the env or variants that use them; new bindings; and separate authentication, entry-readability and endpoint checks on this device. Secret values never enter drafts, results or copied commands.
- **Skills:** approved pins, installed receipts, candidate selection, install/update/rollback/recovery previews, and per-file diffs. A drifted file offers both installed-to-local drift and installed-to-candidate comparisons. Drift blocks confirmation until reconciled and rescanned.
- **Artifacts:** kind, run and storage filters, the run's provenance, and actions to open a hosted report in the browser, open a local copy, download a verified bundle into a new folder, or upload an artifact still on this device.

The device-wide Skill catalog remains available without a Project. Related links from a Project supply its ID automatically, and Back restores the originating Project section and selection.

![Catalog showing Resources and endpoints, Credential bindings, Skills and Artifacts for atlas-api](assets/desktop-catalog.png)

*With atlas-api selected, Catalog opens each tool in that Project’s scope.*

![Resources and endpoints showing postgres-primary’s service URI and this device’s endpoint override](assets/desktop-resource-endpoints.png)

![Credential bindings showing the provider reference, Resource endpoint, trust mode and the staging variant that uses postgres-primary:password](assets/desktop-credential-bindings.png)

## Sync and publication recovery

Sync has three sections:

- **Repository** shows the remote, branch, confirmed commit, history size, service and latest reachability/privacy check. Routine synchronization is an explicit `ctxferry sync` handoff.
- **Queue** filters All, Conflicts, Blocked and Waiting records by stable record ID. Inspect revision evidence, blocking reasons, and Written / Read back / Published state. Conflicts open comparison.
- **Backup** reviews source/preflight evidence, a new absolute destination, fixed data scope, optional local-only data, plaintext exposure and acknowledgement before writing.

Before first publication, check that the remote is reachable and private, then choose **Review export…**. The app calls the core's real preview operation and displays its paths, sizes and SHA-256 digests. Inspect original shared documents separately for pasted secrets. The final `ctxferry sync init --preview <id>` handoff creates the configured branch only if absent; pushed history cannot be recalled.

If first publication loses its acknowledgement, Repository reuses the original preview ID. For an uncertain routine push, it offers one-shot reconciliation with `ctxferry sync`. Backup and Conflict stay locked until Refresh confirms the journal cleared and rereads the confirmed commit.

### Review the queue

From Home, choose **Queue · Conflicts** to open the filtered list. Select the record to inspect its revision evidence and compare the change.

Conflict resolution compares base, local and remote evidence. Keep a whole side, apply a deletion, or replace eligible Context content. Confirmation names the consequence and checks the current conflict token. A stale comparison must be reloaded and chosen again. The receipt identifies the new local revision, not a published result.

![Native Sync queue with the conflicting Deployment runbook selected](assets/desktop-publication-queue.png)

*In Queue, select a conflicted record to inspect its revisions before choosing a resolution.*

## Backup contents and recovery

Every backup includes the Workspace and shared catalog records, shared Context and Project env, Skill pins and sources, queue state, and confirmed Git history when present. Device-scoped and other local-only Context, Checkout bindings, endpoint overrides, subscriptions, and artifacts not yet in the artifact store are included with the local-only option.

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
```

The screenshots on this page were captured from the macOS build used to verify ADR 0003 and device-scoped Context. See the fixture and verification results in the [ADR 0003 desktop implementation review](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-adr-0003.md#pr-83-and-pr-85-merge-verification).
