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

The window starts at 1280×800 and supports a compact 1024×680 layout. The compact layout uses an icon rail and keeps Configuration, Conflict and Backup confirmations in a pinned action bar outside the scrolling page.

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

![Native Home with one conflict, the bound atlas-api Project and schema 15](assets/desktop-workspace-overview.png)

*Home in the example workspace. The Conflicts tile opens the queue filtered to the one record that needs a decision.*

## Projects and Configuration

Projects are grouped by subscription and then name. An unsubscribed Project retains its identity and offers `ctxferry project subscribe`; the app never substitutes another writable target.

A subscribed Project overview lists its local Checkouts. Select the exact Checkout before changing its saved Profile. A Profile change shows the affected Checkout before saving, then reloads Configuration and Context.

![Project Overview showing atlas-api’s Checkout, staging Profile, tags, remote and linked atlas-web Project](assets/desktop-project-topology.png)

Configuration provides:

- effective values with the scope that supplies each one;
- the scopes each value overrides, in global → tag → project → profile → local order;
- an explicit writing scope (Global, Project, the Checkout's Profile, or Local);
- a review of the change and its publication effect before saving, and new keys or Profiles;
- a Written / Read back / Published receipt.

Only the Local scope stays on this device, so another device can override a shared value locally in ways this device cannot see. A shared write is queued locally until a confirmed sync includes it.

![Configuration review for removing the local override on atlas-api](assets/desktop-configuration-preview.png)

*Removing the Local override for `workflow.test` exposes the value from the staging Profile. The review shows both values before you confirm.*

Context lists documents by name and scope for the selected Checkout and opens one with its scope, revision and storage. Resources lists the Project's Resources with their purpose, endpoint and tags, and each opens in Resources & routes.

![Context tab listing deployment-runbook as a project-scoped document](assets/desktop-context.png)

## Catalog

Catalog links four tools with an explicit subscribed-Project scope:

- **Resources & routes:** configured endpoints, tags and required device tags, local overrides, per-device routes and observations, and confirmed TCP probes. Unknown evidence remains unknown, especially for another device.
- **Credential bindings:** the Project's SecretBindings with their `--from` source, Resource, trust mode and the Profiles that use them; new bindings; and separate authentication, entry-readability and route checks on this device. Secret values never enter drafts, results or copied commands.
- **Skills:** approved pins, installed receipts, candidate selection, install/update/rollback/recovery previews, and per-file diffs. A drifted file offers both installed-to-local drift and installed-to-candidate comparisons. Drift blocks confirmation until reconciled and rescanned.
- **Run artifacts:** run/source/content filters, provenance, full digests, content availability and metadata-only explanations. Available bytes can be verified and exported to a new file.

The device-wide Skill catalog remains available without a Project. Related links from a Project supply its ID automatically, and Back restores the originating Project section and selection.

![Catalog showing Resources & routes, Credential bindings, Skills and Run artifacts for atlas-api](assets/desktop-catalog.png)

*With atlas-api selected, Catalog opens each tool in that Project’s scope.*

![Resources & routes showing a reachable local route and an unknown observation for another device](assets/desktop-resource-routes.png)

![Credential bindings showing the provider reference, Resource, trust mode and staging Profile for postgres-primary:password](assets/desktop-credential-bindings.png)

## Sync and publication recovery

Sync has three sections:

- **Repository** shows the remote, branch, confirmed commit, history size, service and latest reachability/privacy check. Routine synchronization is an explicit `ctxferry sync` handoff.
- **Queue** filters All, Conflicts, Blocked and Waiting records by stable record ID. Inspect revision evidence, blocking reasons, and Written / Read back / Published state. Conflicts open comparison.
- **Backup** reviews source/preflight evidence, a new absolute destination, fixed data scope, optional local-only data, plaintext exposure and acknowledgement before writing.

Before first publication, check that the remote is reachable and private, then choose **Review export…**. The app calls the core's real preview operation and displays its paths, sizes and SHA-256 digests. Inspect original shared documents and artifact payloads separately for pasted secrets. The final `ctxferry sync init --preview <id>` handoff creates the configured branch only if absent; pushed history cannot be recalled.

If first publication loses its acknowledgement, Repository reuses the original preview ID. For an uncertain routine push, it offers one-shot reconciliation with `ctxferry sync`. Backup and Conflict stay locked until Refresh confirms the journal cleared and rereads the confirmed commit.

### Review the queue

From Home, choose **Queue · Conflicts** to open the filtered list. Select the record to inspect its revision evidence and compare the change.

Conflict resolution compares base, local and remote evidence. Keep a whole side, apply a deletion, or replace eligible Context content. Confirmation names the consequence and checks the current conflict token. A stale comparison must be reloaded and chosen again. The receipt identifies the new local revision, not a published result.

![Native Sync queue with the conflicting Deployment runbook selected](assets/desktop-publication-queue.png)

*In Queue, select a conflicted record to inspect its revisions before choosing a resolution.*

## Backup contents and recovery

Every backup includes the Workspace and shared catalog records, shared Context and Configuration, Skill pins and sources, queue state, and confirmed Git history when present. Local-only bindings, overrides, routes, observations, subscriptions, run records and available artifact bytes are included only with the single local-only option.

Provider-held credential values, provider sessions, Git authentication and execution trust are never included. Skill installation receipts and installed Skill files are also excluded.

Backups are plaintext. Context, Configuration, Skill sources and Git history can contain embedded secrets, so review the original content rather than relying on a manifest. The receipt identifies the destination, `manifest.json`, catalog SHA-256, included scope and source snapshot. [Recovery](recovery.md) provides the restore commands and required flags.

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

The screenshots on this page were captured from the macOS build used to verify ADR 0002 and the follow-up Queue layout fix. See the fixture and independent visual findings in the [ADR 0002 desktop implementation review](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-adr-0002.md#pr-82-merge-verification).
