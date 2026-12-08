# 0005: Artifacts outside Git — Cloudflare R2, runs captured by `exec`, and reports behind Cloudflare Access

- Status: accepted
- Date: 2026-12-08
- Supersedes: the artifact design from issues #23, #24 and #32 (the PRD's "小型 Artifacts" section, Git-carried payloads, share modes, history and publication budgets, format exclusions and Observations), and the P2 note in [ADR 0003](0003-private-agents-overlay-and-minimal-execution.md) ("Non-goals and boundaries") that promised this ADR. Projects, sync records, SecretBindings, Providers and `exec` from ADR 0003 stay as they are.

## Context

Day-to-day development produces three kinds of files that must follow the developer to another machine:

1. **Experiment traces and logs.** Training and benchmark output, profiler traces, long agent sessions. They are large, mostly text and often short-lived.
2. **Validation material.** *Fixtures* are the input samples and datasets needed to repeat a check. *Results* are the evidence the check produced: `*.trx` and JUnit files, screenshots, diff reports. The `ofdrw.net` `*.trx` workflow that ADR 0003 deferred is one example.
3. **Reports written by agents.** Markdown or HTML files such as the output of `/improve-codebase-architecture`. People read them in a browser, often on a device other than the one that wrote them.

Before this ADR, payload bytes travelled in the private sync Git repository. That worked against all three uses:

- **Git is the wrong store for these bytes.** History keeps every byte forever, so deleting an artifact freed nothing. That forced quotas (1 MiB per automatic payload, 5 MiB explicit, 5 MiB per round, a 320 MiB staging cap, a history warning at 100 MiB and a pause at 250 MiB) and format exclusions (`.log`, `.jsonl`, `.zip`, …). Traces travelled as metadata only, so the other machine could not continue the work.
- **Recording a run was too much ceremony.** One file per `artifact add`, eight provenance flags and run UUIDs copied by hand. `exec` already knew the command, exit code, variant, revision and checkout, but it recorded nothing.
- **Nothing could be read in a browser.** A report had to be fetched to a file and opened locally, or served from an improvised HTTP server on whichever machine held it.
- **Artifacts were single files**, but reports have assets, fixtures are directories, and validation runs emit many files.

CtxFerry is pre-v1. As in ADR 0002 and 0003, we fix the model now instead of building on the Git payload path.

## Decisions taken with the user

1. **Cloudflare only, for now.** The store is Cloudflare R2 and the report site is an R2 custom domain behind Cloudflare Access. Other providers (S3, OSS, COS, MinIO) are future work; the S3 client is generic, but no other provider is configured, documented or tested.
2. **No sharing.** Reports are for the user's own devices. There are no share links, presigned URLs or per-report access rules.
3. **Optional encryption.** Artifacts can be sealed with [age](https://age-encryption.org) before upload, per artifact or by default for the Workspace.

## Design principles

- **Git carries metadata only.** Payload bytes never enter the sync repository. Records are small, bounded and immutable.
- **The user's own bucket.** Bytes go to an R2 bucket the user owns, so storage can be deleted, bills are the user's and the user sets retention. CtxFerry stores provider references to the R2 credentials, never the credentials themselves.
- **Hosting is static files behind the user's own login.** CtxFerry writes static pages to a second bucket; a custom domain behind Cloudflare Access serves them. CtxFerry runs no server and handles no browser login, as ADR 0003 kept it out of networking.
- **Capture where the work happens.** `exec` records runs and collects their outputs. An agent publishes a report with one command and gets its URL back.
- **Offline first.** Capture always works locally. Uploads wait in a queue until the store is reachable.

## Decision

### Overview

```mermaid
flowchart LR
    subgraph A["Device A"]
        X["ctxferry exec --run --collect '**/*.trx' -- dotnet test"] --> R[Run record]
        X --> V[Artifact: result]
        AG["agent: ctxferry artifact add review.md"] --> P[Artifact: report]
        V & P --> Q[(local cache + upload queue)]
    end
    Q -->|"1. blobs + tree"| B[(R2 blob bucket)]
    Q -->|"2. rendered pages"| S[(R2 site bucket)]
    Q -->|"3. then: record"| G[(private sync Git)]
    S --> E["custom domain + Cloudflare Access"]
    E --> BR[browser on any device]
    G --> DB["Device B: catalog, context inject"]
    B -->|"artifact pull / exec --artifact"| DB
```

### 1. Model

Three record kinds join the sync registry.

**Artifact store** (`artifact-store`, Workspace scope, one per Workspace):

```json
{
  "accountId": "<32 hex>",
  "bucket": "ctx-blobs",
  "accessKeyId": {"provider": {…}, "locator": {…}},
  "secretAccessKey": {"provider": {…}, "locator": {…}},
  "site": {"bucket": "ctx-site", "url": "https://reports.example.com/"},
  "encryption": {"recipient": "age1…", "identity": {"provider": {…}, "locator": {…}}, "default": false}
}
```

- The endpoint is `https://<accountId>.r2.cloudflarestorage.com` with region `auto` and path-style requests signed with AWS Signature Version 4. A hidden `--endpoint` flag exists for tests.
- Credentials are provider references, parsed like `secret bind --from` (`bitwarden://team/<item>`, `infisical://…`). Each device reads them through its own provider login. A device without that login can still capture locally and see remote records, but cannot upload or pull.
- `site` is optional. It must be a separate bucket from the blob bucket, so the browser-facing hostname can never serve raw blobs.
- `artifact store set` replaces the whole configuration.

**Run** (`run`, Project scope, immutable): one execution with its provenance.

| Field | Source |
| --- | --- |
| `deviceId`, `os`, `arch` | the device |
| `startedAt`, `finishedAt`, `exitCode` | `exec` |
| `command`, `variant`, `uses` (Resource aliases only), `inputs` (fixture IDs) | `exec` |
| `revision`, `branch`, `dirty` | the checkout, read with `git` without contacting a remote |
| `label`, `summary` | `--label`; `run note <id> --summary` later |

Runs are created only by `exec --run`. Provenance is never typed in by hand.

**Artifact** (`artifact`, Project scope, immutable): one bundle of files.

```json
{
  "kind": "report",
  "name": "architecture-review",
  "summary": "One line for lists and context inject",
  "runId": "<uuid>",
  "entry": "index.md",
  "tree": {"sha256": "<hash of the tree manifest>", "object": "blobs/sha256/…", "files": 14, "bytes": 482113},
  "encrypted": false,
  "site": "r/<artifact-id>/index.html",
  "createdAt": "…", "deviceId": "…"
}
```

- The **tree manifest** lists every path with its size, SHA-256 and media type. It is a blob in R2, not part of the record, so a record stays small for 1 file or 100 000.
- **Kinds** select defaults and drive filtering and retention:

| Kind | Typical content | On the site | Suggested retention |
| --- | --- | --- | --- |
| `report` | `.md`, `.html` with assets | yes; Markdown is rendered | keep |
| `result` | `.trx`, JUnit XML, screenshots, diffs | a generated file index | keep |
| `trace` | logs, traces, experiment output | no | `prune` after 30 days |
| `fixture` | samples and datasets used as inputs | no | keep |

`artifact add` defaults to `report` for a single `.md` or `.html` page (or a directory with one) and to `result` otherwise.

- **Names make a series.** `name` defaults to the first path without its extension. `<name>` resolves to the newest version in the Project, `<name>@<id-prefix>` and a full UUID resolve to one version. Versions are immutable, so "latest" moves while every URL with an ID stays valid.
- **`runId` is a soft reference.** An artifact captured inside `exec --run` names a run that is recorded only when the child exits, and records of the two kinds arrive in any order. A missing run is shown as "not yet on this device", never as an error.
- **`--local`** keeps an artifact on this device: it is never uploaded and its record never syncs, like `context put --local`.

### 2. Storage layout and transfer

Blob bucket:

```text
blobs/sha256/<aa>/<sha256>     plain file bytes and tree manifests, named by their hash
blobs/age/<aa>/<sha256>        encrypted objects, named by the hash of the ciphertext
.ctxferry-probe/<device-id>    written, read and deleted by artifact store check
```

Site bucket:

```text
r/<artifact-id>/…                    one immutable version: copied files plus rendered .md pages
p/<project-slug>/index.html          the Project's published reports and results
p/<project-slug>/latest/<name>.html  redirect to the newest version of a name
index.html                           the Workspace's Projects
.ctxferry-canary                     privacy probe
```

- **Upload first, publish second.** `artifact add` writes the files and the tree manifest into the local content-addressed cache and saves the record as `local-only` with upload state `queued`. The uploader `HEAD`s each blob, uploads the missing ones, uploads the tree, publishes the site pages, and only then flips the record's policy to `shared` with a new revision, which puts it in the sync outbox. Another device therefore never sees a record whose bytes are missing, and the Git sync round knows nothing about blobs.
- **When uploads run:** synchronously in `artifact add` and `exec --run`, so the URL is live when the command returns; `--no-wait` only enqueues. `ctxferry sync` and `sync serve` drain the queue before each round, and `artifact push` drains it on request. An unreachable or unconfigured store does not fail the capture: the command succeeds, reports `queued` and a warning, and records the error for `artifact list`.
- **Downloads are lazy.** `artifact pull <ref> [--to <dir>]` fetches the tree into the cache, verifies every hash, writes the bundle into a temporary directory and renames it into a new destination; it never overwrites and refuses destinations inside the data directory.
- **Local cache.** Blobs live at `<data>/workspaces/default/artifacts/objects/sha256/<hash>`, up to 5 GiB by default (`CTXFERRY_ARTIFACT_CACHE_BYTES`). Least recently used blobs are evicted. Blobs of artifacts that have not reached the store are pinned (`artifact_pins`) and never evicted; a capture that cannot fit fails with `artifact-cache-full` instead.
- A bundle over 1 GiB requires `--yes`. A bundle holds at most 100000 files, and its tree manifest, allowing for an encrypted object key per file, must stay under 64 MiB.

### 3. Optional encryption

- `artifact store set --encryption-recipient age1… --encryption-identity-from <source> [--encrypt-by-default]` configures X25519 age encryption. The recipient is in the record; the identity (`AGE-SECRET-KEY-1…`) stays in the secret provider and is read only to decrypt.
- `artifact add --encrypt` or `--no-encrypt` overrides the Workspace default.
- Each file and the tree manifest are encrypted separately and stored under `blobs/age/`, named by the ciphertext's hash. The uploaded tree records each file's object key; the record's `tree.sha256` is the hash of that plaintext tree, so integrity is checked after decryption. File names, sizes and content are opaque to R2; the record in the sync repository still shows the artifact's name, kind, file count and total size.
- **Encrypted artifacts are never published to the site.** Pages on the site are plaintext by nature. An encrypted report is read with `artifact open --local` or `artifact pull`.
- Decryption verifies that the identity matches the recipient and fails with `encryption-unavailable` otherwise.

### 4. Capture: `exec --run`, `artifact add` and fixtures

```sh
# Record a run; keep its redacted output as a trace; collect evidence as one result
ctxferry exec --run --label "ofd regression" --capture-output \
  --collect 'TestResults/**/*.trx' -- dotnet test

# Publish an agent-written report; prints its URL
ctxferry artifact add docs/reports/architecture-review.md --json

# Register a fixture directory and use its newest version elsewhere
ctxferry artifact add ./samples --kind fixture --name ofd-samples
ctxferry exec --artifact samples=ofd-samples -- dotnet test
```

- **`exec --run`** pre-generates a run ID, gives the child `CTXFERRY_RUN_ID` and `CTXFERRY_DATA_DIR`, records the run when the child exits and adds `runId`, `artifacts[]` (ID, kind, name, state, URL) and `warnings[]` to the final JSONL `result` event. In text mode a short summary goes to stderr. `artifact add` inside the child attaches to that run. `--capture-output` and `--collect` imply `--run`.
- **`--capture-output`** tees the stdout and stderr that `exec` forwards, which are already redacted, into a `trace` artifact `<label>-output` holding `output.log`. A secret delivered by `exec` therefore never reaches a trace through it.
- **`--collect <glob>`** (repeatable, relative to the Project root, `**` for any directories) runs after the child exits, including when it fails, and bundles every match into one `result` artifact `<label>-results`. CtxFerry never watches directories.
- **`--artifact <k>=<ref>`** (repeatable) pulls an artifact into a per-run temporary directory, sets `CTXFERRY_ARTIFACT_<K>` to it, records the artifact ID among the run's inputs and removes the directory afterwards.
- Recording and capture never change the child's exit code; their failures become warnings.

### 5. Hosted reports

**Rendering at publish time.**

- A report's files are copied under `r/<id>/`. Each Markdown file is also rendered to `<name>.html` (GitHub Flavored Markdown, a small inline stylesheet with light and dark themes, links to `.md` files rewritten to `.html`, and Mermaid diagrams through a pinned CDN script when present).
- A result gets a generated index page that lists its files with sizes and links, under the run's command, exit code, revision and device. If the bundle has its own `index.html`, the generated page is `_ctxferry-index.html`.
- After each publish or delete, the uploader rewrites the Project index, the name aliases and the Workspace index from the synced catalog. Two devices may race; the next upload repairs the pages. Records stay the source of truth.

**URLs name a file.** R2 custom domains do not serve index documents for directories, so every URL CtxFerry prints ends in a file name:

```text
<site>/r/<artifact-id>/index.html           one immutable version
<site>/p/<project-slug>/latest/<name>.html  newest version of a name
<site>/p/<project-slug>/index.html          the Project's reports and results
```

**Cloudflare setup (documented, not managed by CtxFerry).** Two R2 buckets; an R2 API token with Object Read & Write on both; the site bucket connected to a custom domain; the `r2.dev` public URL disabled; a Cloudflare Access application covering the custom domain; and a Response Header Transform Rule on that hostname adding:

```text
Content-Security-Policy: sandbox allow-scripts allow-popups allow-forms
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
```

The `sandbox` policy without `allow-same-origin` gives each agent-written page an opaque origin, so a report cannot read another report, cookies or the Access session. CDN scripts such as Mermaid still run.

**Privacy check.** `artifact store check` writes `.ctxferry-canary` to the site bucket and requests `<site>/.ctxferry-canary` anonymously, without following redirects. Only a 401 or 403, or a redirect to another host (the Access login), counts as `protected`. A 2xx is `public`; anything else is `unverified`. The uploader runs the same check before publishing when the last passing check on this device is older than a day, and stores reports without publishing them otherwise, with a warning. `check` also writes, reads and deletes a probe object in the blob bucket.

**Without a site**, or for encrypted and unpublished reports, `artifact open <ref> --local` renders the bundle into `<data>/…/artifacts/open/<id>/` and prints the page's path. No HTTP server is started.

### 6. Deletion, retention and garbage collection

Bytes are outside Git, so deletion frees storage.

- **`artifact delete <ref>`** deletes one version. A version that never left this device is removed outright; a stored one gets a tombstone record, its `r/<id>/` pages are removed and the listings refreshed. Its blobs become garbage.
- **`artifact prune [--kind trace] [--older-than 30d]`** previews the versions it would delete, and deletes exactly that set when given the preview's token with `--preview`. Retention never runs implicitly.
- **`artifact gc [--dry-run]`** first runs a sync round so that the catalog holds every artifact other devices published, and stops if the round fails (a Workspace without sync skips it). It then lists the blob bucket and deletes blobs that no live record and no local pin references and that are older than 7 days, plus site pages of deleted artifacts. The grace period covers a blob another device has uploaded but not yet published.

### 7. Agent and Desktop surface

- **`context inject`**: the `## CtxFerry` block gains "Recent artifacts": the newest version of up to 5 names, at most 600 bytes, with kind, date, state and URL or summary.
- **Skill entry**: publish a report with `artifact add` and give the user the URL; wrap verification in `exec --run --collect`; use `--artifact` for fixtures; handoff codes `artifact-store-missing`, `artifact-store-denied`, `artifact-store-unreachable` and `encryption-unavailable`.
- **Desktop Artifacts page** filters by kind, run and storage state, shows the run's provenance and offers *Open in browser*, *Open local copy*, *Download to folder…* and *Upload to the artifact store*.

### 8. CLI

| Command | Purpose |
| --- | --- |
| `artifact store set --account … --bucket … --access-key-id-from … --secret-access-key-from … [--site-bucket … --site-url …] [--encryption-recipient … --encryption-identity-from … --encrypt-by-default]` · `artifact store show` · `artifact store check` | Configure and verify the Workspace's store |
| `artifact add <path>... [--kind] [--name] [--summary] [--run] [--local] [--no-wait] [--encrypt\|--no-encrypt] [--yes]` | Capture a bundle and upload it |
| `artifact list [--kind] [--name] [--run] [--latest]` · `artifact inspect <ref>` · `run list` · `run inspect <id>` · `run note <id> --summary` | Browse |
| `artifact push [<ref>...] [--all-local]` | Upload queued artifacts now; `--all-local` also uploads local ones, such as migrated registrations |
| `artifact pull <ref> [--to <dir>]` · `artifact open <ref> [--local]` | Retrieve and view |
| `artifact delete <ref>` · `artifact prune` · `artifact gc` | Delete and reclaim storage |
| `exec [--run] [--label] [--capture-output] [--collect <glob>]... [--artifact <k>=<ref>]...` | Capture runs and supply fixtures |

Removed: `artifact share` and its modes and preview flow, `artifact fetch` (replaced by `pull`), the provenance flags of `artifact add`, sensitivity classes and Observations.

## Alternatives considered

- **Keep payloads in the sync Git repository.** Rejected for the reasons in Context.
- **Git LFS on the sync repository.** Rejected. Bytes stay bound to the Git host's quotas, deleting an LFS object needs history rewriting or host support, and it gives no browsing.
- **Peer-to-peer transfer between devices.** Rejected. Both devices must be online and reachable, which puts CtxFerry into networking (excluded by ADR 0003); it is the "server on some random device" this ADR removes.
- **Records in the bucket instead of Git**, listing the bucket to discover artifacts. Rejected. Project and device identities already come from Git sync, `context inject` must read local SQLite only, and one catalog is simpler than two sources of truth.
- **Several S3-compatible providers from the start.** Deferred by decision 1. The protocol layer is provider-neutral; adding a provider means an endpoint rule, a setup guide and a privacy check for its edge.
- **A Cloudflare Worker serving pages from `blobs/`.** Deferred. Static pages behind Access need no code; a Worker becomes worthwhile only to avoid the site copy or to serve encrypted reports.
- **Presigned or share links.** Rejected by decision 2.

## Boundaries and non-goals

- CtxFerry does not create buckets, API tokens, DNS records, Access applications or Transform Rules. It documents the setup and checks the result.
- The site holds only unencrypted `report` and `result` bundles. Traces and fixtures are never written to it.
- What a report or a collected file contains is the author's responsibility, as with Context documents. Only `exec --capture-output` is redacted.
- No directory watching, no capture outside `exec`, no executing artifact content.

## Migration

- **Schema 18.** `artifact_runs`, `artifacts` and `artifact_observations` are replaced by `artifact_uploads` (state `local | queued | stored` and the last error), `artifact_pins` and `artifact_site_checks`. Artifact and run records live in `records` like every other kind.
- **Local registrations.** Each registration becomes a `local-only` single-file artifact (`report` for `.md` and `.html`, otherwise `result`) with upload state `local`, and its provenance becomes a `local-only` run. IDs are derived from the old IDs, so an interrupted upgrade repeats identically. The payload stays where it was in the cache; its tree manifest is written beside it and both are pinned. Nothing uploads until the user runs `artifact push --all-local`, which also publishes the migrated run.
- **Synced records of the old format.** The kind name `artifact` is kept, so old-format records are recognized by payload shape (no `tree`). The upgrade removes them, with their outbox, conflict, tombstone and baseline state, from the catalog. Upgraded devices drop them from fetched snapshots and republish without them; `pruneUnreferencedObjects` then removes their `objects/<sha256>` files from the current tree. **Git history keeps those bytes**; rewriting the sync repository's history remains a manual choice. Unreferenced legacy objects in a snapshot are accepted up to the old per-object and total limits, and `join` fails with `migration-required` while old-format records remain. Every device must upgrade: an older binary cannot read the new `artifact` payload.
- **Backups.** `workspace backup --include-local-only` copies `artifact_uploads`, `artifact_pins` and the pinned blobs; stored artifacts are pulled again from R2. Recovery of an older backup reads its `artifacts` table.

## Consequences

- Traces, fixtures and results of any size travel between devices. Capacity and cost are set by the user's R2 bucket, not by Git history thresholds; R2 has no egress fees.
- Reports get stable, authenticated URLs that open in any browser, including on a phone, with no machine kept online.
- Recording a verification run is one flag on a command the agent already runs, and its evidence is linked to the revision, variant and device.
- The sync repository stops growing with payloads. Deleting an artifact frees storage.
- **New dependency:** cross-device artifacts need a Cloudflare account, two R2 buckets and, for browsing, a custom domain with Access. Setup is longer than `sync enable`; `artifact store check` and the guide cover it. Local capture works without any of it.
- **New trust boundary:** Cloudflare can read unencrypted artifacts, as GitHub can read the sync repository. The Access policy is the only control on the site, and a misconfigured policy exposes reports; the anonymous-request check, repeated daily before publishing, reduces that risk but cannot remove it. Encryption removes R2 from the trust boundary for the artifacts it covers, at the cost of browser hosting.
- An age identity lost from the secret provider makes its encrypted artifacts unreadable. CtxFerry keeps no copy.
