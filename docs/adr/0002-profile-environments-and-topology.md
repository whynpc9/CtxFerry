# 0002: First-principles simplification — Profile-centered environments, topology, and minimal CLI

- Status: accepted; superseded in part by [ADR 0003](0003-private-agents-overlay-and-minimal-execution.md) (layered `config`, Profiles, network routing and probes)
- Date: 2026-12-06
- Supersedes: parts of [ADR 0001](0001-standalone-credentials.md) (`exec`-only Tasks, `--like` flag, and per-Task slot/requirement mappings; standalone credentials and the `default` Profile remain)

## Context

Daily use across multi-repository services, multi-database development environments, multiple AI subscriptions, and parallel Git worktree workflows exposed both transitional over-engineering and missing capabilities in CtxFerry's pre-v1 model:

1. **Transitional indirection layers (`Task`, `Repository`, `Membership`).** Connecting a database-backed command required six hops: `Resource` → `Task.ResourceSlots` → `Profile.ResourceMappings` → `Task.CredentialRequirements` → `SecretBinding` → `Profile.SecretMappings`. Once environments move to `Profile` and independent repositories are modeled as separate Projects with soft links, `Task` becomes an empty command-alias shell (duplicating repo-native `Makefile`/`justfile`/`package.json` and drifting across Git branches), and exposing `Repository` and `Membership` UUIDs adds two unnecessary layers between `Project` and a local `Checkout`.
2. **Device-local routes do not reach child processes.** Execution injected only neutral base variables and raw SecretProvider values. Resolved `Resource` endpoints, device-local `resource route` overrides (such as SSH tunnels), and non-secret database parameters were never delivered to child processes. Furthermore, `Resource` endpoints accepted only TCP `host:port` (blocking HTTP/Nexus feeds, SQLite paths, and shared default loopback hints), and `requireReachable` blocked execution on stale or missing TCP probes.
3. **Worktree execution friction and flat privilege trust.** While `git-common-dir` identification already recognized worktrees, checkout selection ignored `cwd` and failed with `ambiguous-checkout` whenever multiple worktrees existed, while Trust v1 hashed absolute `CheckoutRoot` paths so every temporary agent worktree required manual re-approval. Conversely, once enabled, execution trust was flat even for high-privilege credentials (such as occasional database admin access).
4. **No cross-project topology or non-GitHub remotes.** Independent repositories that depend on shared libraries or pair with a separate frontend could not express cross-project links or surface resolved local checkout paths in `context show`. `normalizeRemote` rejected every host except `github.com`, breaking self-hosted GitLab and private Git servers.
5. **Parallel overlapping subsystems and bloated CLI/agent tool surface.**
   - Capability matching was split across `Resource.network`, `resource_routes.network`, `Resource.platforms`, and device metadata.
   - `Resource.kind`/`stage` and `SecretBinding.type` existed only for `Task` slot matching, yet remained mandatory.
   - `config` maintained a 5-layer engine with 3 hardcoded unused fields (`parallelism`, `timeoutSeconds`, `workingDirectory`) while using `--layer` instead of `context`'s `--scope`.
   - `ContextDoc` carried a 4-mode `disclosure` state machine, mandatory UUID + `--if-revision` updates, and 12 CLI flags; `secret bind` carried 12 flags plus `--like`; `onboard` duplicated core commands behind an 8-command stateful wizard; global `--format` split `json` and `jsonl` across commands.

Because CtxFerry is pre-v1, we rebuild directly around first principles rather than preserving transitional abstractions.

## Design principles

- **First-principles minimalism.** CtxFerry's irreducible core is: (1) ferrying out-of-Git knowledge, topology, and preferences across devices; and (2) delivering routed environments and vault-backed secrets into local command execution without leaking plaintext secrets. Every entity or field not required by this core is removed.
- **Agent-ergonomic CLI = tool schema.** Treat CLI arguments as agent tool-call parameters: anything inferable from Git, `cwd`, or defaults must not be a required argument; use readable names/slugs instead of UUIDs; prefer single-purpose booleans (`--json`, `--local`) over multi-value enums; minimize round-trips.
- **One mechanism per concern.** One capability model (`Device.tags`), one scoping model (`--scope`), one env delivery mechanism (`Profile.env` templates + `--use`), one execution command (`exec`), and one privilege boundary (`Trust v2` + `SecretBinding.trustMode`).
- **Keep CtxFerry's product boundary intact.** CtxFerry carries declarative preferences, environment routing, credential references, and topology across machines. It does not become a multi-agent orchestrator, model proxy, PR manager, or container/database provisioner.
- **Preserve core security invariants.** Secrets never enter SQLite, `context show`, `ContextDoc`, or the plaintext Git sync repository. Local checkout paths, route overrides, provider sessions, and trust approvals/leases stay strictly on the device.

## Decision

### Overview

```mermaid
flowchart LR
    subgraph Before["Before: 11 record kinds, 6-hop bindings, bloated CLI"]
        B1["Project -> Membership -> Repository -> Checkout"]
        B2["Task (slots + reqs + argv) + run/exec"]
        B3["Profile (per-Task mappings)"]
        B4["Resource (kind/stage/network/platform, host:port)"]
        B5["SecretBinding (type + 12-flag bind + --like)"]
        B6["ContextDoc (4-mode disclosure, 12 flags) + 5-layer Config (3 unused fields)"]
    end

    subgraph After["After: 5 orthogonal core concepts, 4-command agent surface"]
        A1["Project (remotes + subdir + tags + links) -> local Checkout"]
        A2["Resource (parentId + URI + tags/attrs + requiresTags) -> local Route"]
        A3["SecretBinding (compact URI + trustMode) -> named Provider"]
        A4["Profile (branchPatterns + env templates) -> exec & Trust v2"]
        A5["Unified --scope Context & Config + Device tags"]
        A2 --> A4
        A3 --> A4
        A1 --> A4
        A5 --> A4
    end
```

This decision **removes three synced record kinds** (`repository`, `membership`, `task`) and adds one lightweight workspace record kind (`device`), reducing total record kinds from 11 to 9.

---

### 1. Project identity, generic Git remotes, and cross-project topology

#### Fold `Repository` and `Membership` into `Project`

Independent repositories (such as a backend, its paired frontend, and a shared NuGet library) are modeled as separate Projects connected via `links`. Monorepo subdirectories are modeled directly on `Project` via `subdir`:

```json
{
  "id": "<project-uuid>",
  "slug": "unidmr-core",
  "summary": "Core .NET backend service for UniDmr",
  "remotes": ["gitlab.internal/platform/unidmr-core"],
  "subdir": ".",
  "tags": ["dotnet", "gitlab-internal"],
  "links": [
    {
      "targetProjectId": "<project-uuid>",
      "targetSlug": "uniweb-infrastructure",
      "purpose": "Shared NuGet infrastructure source for traceability"
    },
    {
      "targetProjectId": "<project-uuid>",
      "targetSlug": "unidmr-web",
      "purpose": "Frontend repository for E2E verification"
    }
  ],
  "createdAt": "..."
}
```

- **`remotes` & generic remote normalization:** Replace the `github.com`-only restriction in `normalizeRemote` with generic credential-free Git remote normalization:
  - Accepted forms: `git@<host>:<path>`, `ssh://git@<host>[:port]/<path>`, `https://<host>[:port]/<path>`, and `http://<host>[:port]/<path>` (credential-free only; reject embedded `userinfo`, query strings, fragments, `file://`, empty segments, and `.` / `..`).
  - Normalized form: `<lowercase-host>[:port]/<lowercase-path-without-.git>`, preserving nested group paths (e.g., `gitlab.internal/platform/uniweb-infrastructure`) and fork safety.
- **`subdir`:** Portable slash-separated relative path inside the Git repository (default `"."`). Multiple Projects in a monorepo may share normalized remotes as long as their `(remote, subdir)` pairs are distinct; when resolving `cwd`, the longest matching `subdir` wins.
- **Local `Checkout`:** Local-only binding of `(device_id, project_id, path, git_common_dir)`. Neither `Repository` nor `Membership` exists as a separate record kind or user-visible UUID.
- **`links` (soft cross-project references):** Do not block sync if the target Project is not subscribed on a device. When resolved locally (in `context show` and `project inspect`), each link reports `bound` (with local checkout path(s)), `not-checked-out`, or `not-subscribed`, alongside `purpose`.
- **`tags`:** Distinct lowercase slug tokens (at most 32 per Project) used for `tag:<name>` scoped ContextDocs and Config.

---

### 2. Hierarchical Resources, typed URI endpoints, and Device-tag gating

Streamline `ResourceSpec` by removing legacy `Task`-slot metadata (`kind`, `stage`, `network`, `platforms`, mandatory `storage`) and unifying around `parentId`, typed URIs, `tags`, `attributes`, and `requiresTags`:

```json
{
  "identity": "dameng-dev",
  "purpose": "Internal Dameng development instance",
  "endpoints": ["tcp://10.0.1.50:5236"],
  "requiresTags": ["corp-vpn"],
  "tags": ["db-instance", "dev", "no-docker"],
  "attributes": { "engine": "dameng", "version": "8" }
}
```

```json
{
  "identity": "dameng-biz",
  "parentId": "<dameng-dev-uuid>",
  "purpose": "Business database on dameng-dev",
  "endpoints": [],
  "tags": ["database", "dev", "biz"],
  "attributes": { "database": "dmr_biz", "schema": "DMR_BIZ" }
}
```

- **Parent-child hierarchy (`parentId`, max depth 1):** A Resource may reference one parent Resource in the same Project (which must not itself have a `parentId`). Sync validation includes `parentId` in `resourceKind.dependencies()`.
- **Route and attribute inheritance:** When a child Resource omits `endpoints` or `requiresTags`, it inherits them—along with the device-local `resource_routes` override—from its parent. A child-level `resource route` overrides the inherited route if set. `attributes` merge shallowly (child overrides parent). Configuring one SSH tunnel route on `dameng-dev` applies automatically to `dameng-biz`, `dameng-auth`, and `dameng-hangfire`.
- **Typed URI endpoints:**
  - `tcp://host:port` — cross-device TCP host and port (loopback forbidden for synced Resources; bare `host:port` from earlier records decodes as `tcp://host:port`).
  - `local-tcp://127.0.0.1:port` (or `[::1]:port` / `localhost:port`) — allowed in synced Resources to declare a per-device default loopback port (e.g., local container databases), overridable via `resource route`.
  - `https://...` / `http://...` — credential-free URL (rejects `userinfo` and fragments; rejects loopback in synced Resources), enabling package feeds and HTTP services such as private Nexus NuGet endpoints.
  - `file://<relative-path>` / `unix://<path>` — checkout-relative file or local socket endpoints (e.g., SQLite fixtures), overridable to device-local absolute paths via `resource route`.
- **Unified capability gating (`requiresTags`):** Replaces `Resource.network`, `resource_routes.network`, and `Resource.platforms`. Every device automatically exposes implicit OS/arch tags (`darwin`, `linux`, `windows`, and `<os>/<arch>` such as `darwin/arm64`) plus user-configured tags (`ctxferry device tag add corp-vpn macos-gui`). A Resource is eligible on the current device iff all `requiresTags` are present on the device; otherwise route resolution reports `device-tag-missing`.
- **Synced by default (`--local` opt-out):** Resources (like ContextDocs) are synced by default. Passing `--local` keeps a Resource device-local (cannot be referenced as a `parentId` by a synced child).
- **Remove `resource check` as an execution gate:** Execution checks only that `Route.Status == "resolved"` (no `route-missing`, `route-ambiguous`, or `device-tag-missing`). Missing or stale TCP probe observations never block `exec`; `resource check` remains an explicit diagnostic tool.

---

### 3. Named Providers, streamlined SecretBindings, and Profile-centered `exec`

#### Named Provider profiles and compact `SecretBinding`

Configure each vault connection once as a named Provider profile (e.g., `ctxferry provider add team --provider infisical --method universal-auth --backend-project <id> --environment dev`), storing non-secret connection defaults in workspace config and authentication sessions strictly on-device (`ctxferry provider login team`).

```json
{
  "alias": "admin",
  "resourceId": "<dameng-dev-uuid>",
  "trustMode": "confirm-each-run",
  "purpose": "Schema DDL and administrative operations",
  "providerProfile": { "provider": "infisical", "name": "team", "method": "universal-auth" },
  "locator": { "projectId": "...", "environment": "dev", "path": "/dameng", "key": "DM_ADMIN_PASSWORD" }
}
```

- `resourceId` is empty for standalone credentials (ADR 0001) and references a synced Resource UUID for service credentials.
- Multiple bindings on the same Resource (e.g., `app` and `admin`) are distinguished by `alias` (unique per `(projectId, resourceId)`). A child Resource without a binding of a given `alias` inherits the matching `alias` from its `parentId` Resource.
- `trustMode` is `"persistent"` (default) or `"confirm-each-run"`.
- **Removed:** `SecretBinding.type`, `SecretBinding.defaultEnv`, and the CLI `--like` / 12-flag binding syntax. On the CLI, `secret bind` accepts a single compact `--from` reference parsed into `providerProfile` + `locator`:
  - `infisical://<provider-name>[/<project>/<env>][/<path>]#<key>` (omitting `<project>/<env>` uses the named provider's defaults)
  - `bitwarden://<provider-name>/<entry-id>`

#### Minimal `Profile` schema (single env delivery mechanism)

Remove `Task` completely, along with `Profile.ResourceMappings`, `Profile.SecretMappings`, separate `resources`/`secrets` alias tables, and `Profile.allowUse` filter DSLs. A `Profile` is simply a named execution environment:

```json
{
  "profile": "dameng",
  "branchPatterns": ["dameng", "dameng/*"],
  "env": {
    "ASPNETCORE_ENVIRONMENT": "Development",
    "OPENAI_API_KEY": "{{secret.openai}}",
    "ConnectionStrings__Biz": "Server={{res.dameng-biz.host}};Port={{res.dameng-biz.port}};Database={{res.dameng-biz.attr.database}};Password={{secret.dameng-biz:app}}",
    "ConnectionStrings__Auth": "Server={{res.dameng-auth.host}};Port={{res.dameng-auth.port}};Database={{res.dameng-auth.attr.database}};Password={{secret.dameng-auth:app}}",
    "ConnectionStrings__Hangfire": "Server={{res.dameng-hangfire.host}};Port={{res.dameng-hangfire.port}};Database={{res.dameng-hangfire.attr.database}};Password={{secret.dameng-hangfire:app}}"
  },
  "values": {},
  "updatedAt": "...",
  "revision": "..."
}
```

- **Effective Profile resolution order:**
  1. Explicit `--profile <name>`
  2. Explicit checkout-local selection (`ctxferry profile select <name>`)
  3. Unique matching `branchPatterns` (`path.Match` glob against current Git branch; skipped on detached HEAD or non-Git directories; multiple matches fail closed with `ambiguous-profile`)
  4. Project Profile named `default` (ADR 0001)
- **Controlled single-pass template interpolation (`env`):**
  - Supported placeholders:
    - `{{res.<name>.endpoint}}`, `{{res.<name>.host}}`, `{{res.<name>.port}}`, `{{res.<name>.url}}`, `{{res.<name>.attr.<key>}}` — resolved from the named Resource's effective route (with parent inheritance and local `resource route` overrides) and merged `attributes`.
    - `{{secret.<alias>}}` — standalone SecretBinding with `alias`.
    - `{{secret.<resource>:<alias>}}` — SecretBinding `alias` on `<resource>` (inheriting from `parentId` if absent on the child).
    - `{{use.<k>.endpoint|host|port|url|attr.<key>|secret}}` — optional runtime placeholder bound by `--use <k>=<resource>[:<binding>]`.
  - **Static dependency analysis:** Placeholders in `Profile.env` are parsed at write and sync validation time so missing Resources or SecretBindings fail closed before execution.
  - **Single-pass only:** Placeholders are scanned once from the template string. Resolved values are never re-parsed for `{{...}}`, never passed to a shell, and cannot read caller environment variables. Unknown placeholders or missing attributes fail closed (`invalid-template` / `binding-missing`).
  - **Dual redaction and memory wiping:** For any env var whose template interpolated one or more secrets (and any `CTXFERRY_USE_<K>_SECRET`), **both** each raw secret value **and** the full rendered env var value are registered with the stdout/stderr redactor and wiped from memory via `clear()` when execution finishes.
- **Dynamic runtime attachment (`--use`):**
  - `ctxferry exec [--profile <name>] [--use <k>=<resource>[:<binding>]]... -- <program> [args...]`
  - Attaches any Project Resource at runtime (e.g., heterogeneous database migration pairs `--use src=mysql-fixture:app --use dst=dameng-biz:app`) without editing the Profile or invalidating trust.
  - Delivers `CTXFERRY_USE_<K>_ENDPOINT`, `_HOST`, `_PORT`, `_URL`, `_ATTR_<KEY>`, and (when `:<binding>` is specified) `CTXFERRY_USE_<K>_SECRET`, in addition to fulfilling any `{{use.<k>.*}}` templates.
- **Single execution command:** `ctxferry run` and `ctxferry task *` are removed. `ctxferry exec` is the sole execution entrypoint.

---

### 4. Worktree-native checkout resolution and Execution Trust v2

#### CWD-first checkout resolution (no `--checkout` flag)

`resolveCheckout` uses the caller's `cwd`:
1. If `cwd` lies inside a bound checkout/worktree of the target Project, select it immediately (longest matching `subdir` wins for monorepos).
2. Else if `--project` was passed explicitly and the Project has exactly one bound checkout on this device, select it.
3. Else fail closed with `ambiguous-checkout` (listing bound paths) or `project-not-found`.

Because agents and humans invoke `exec` with `cwd` set to the target worktree, the `--checkout` flag is removed.

#### `ctxferry-execution-trust-v2`

Bump `trustFormat` from `ctxferry-execution-trust-v1` to `ctxferry-execution-trust-v2`:

- **Simplified single-target primary key:** `(device_id, profile_id, repo_scope)` — no `task_id`, `target_kind`, or `membership_subdir` polymorphism.
- **Repository-scoped trust for Git worktrees:** `repoScope` is `"git-common-dir:" + canonical(commonDir)` for Git checkouts (or `"path:" + canonical(checkoutRoot)` for non-Git bindings). Every worktree sharing the same local clone's `git_common_dir` produces the identical trust digest and inherits approval automatically; a separate clone in another directory requires its own approval.
- **Reviewed digest:** Covers `profileId`, `repoScope`, `subdir`, sorted `env` template strings (never secret values), every referenced `SecretBinding` (`id`, `resourceId`, `trustMode`, `providerProfile`, `locator`), and the sorted set of synced `persistent` SecretBindings in the Project (so `--use` can dynamically attach any reviewed `persistent` fixture without re-approval, while a newly synced or altered binding triggers `execution-definition-changed` until reviewed).
- **Privilege tiering (`confirm-each-run`) without `--elevate`:**
  - Any execution touching a `SecretBinding` with `trustMode: "confirm-each-run"` (via `Profile.env` or `--use`) is **never** satisfied by permanent `execution_trust`.
  - No `--elevate` flag is required:
    - On an interactive TTY, `exec` prints the exact command, resource, and secret locator and prompts `[y/N]`.
    - In non-interactive / agent invocations, `exec` checks the device-local `trust_leases` table; if no active lease matches, it fails closed with `approval-required` and a preview `<token>` so a human can run `ctxferry trust grant <token> [--ttl <duration>]` (default single-use / 1 execution; max TTL `1h`). Leases never sync.

---

### 5. Unified `--scope` Context & Config, Device tags, and upgraded `context show`

#### Unified 5-scope hierarchy (`--scope`)

Replace `config`'s 6-layer `--layer` (dropping the redundant `checkout` layer and the 3 unused legacy fields `parallelism`, `timeoutSeconds`, `workingDirectory`) and align it with `ContextDoc`'s `--scope`:

**`global` → `tag:<name>` → `project` → `profile:<name>` → `local`**

- **`config`** supports all 5 scopes (`global`, `tag:<name>`, `project`, `profile:<name>`, `local` for device-local overrides).
  - Open namespaced keys:
    - `workflow.*` and `agent.*` — declarative model, review, verification, and harness preferences (at most 16 KiB per key, 64 KiB per config record).
    - `env.*` — non-secret string environment variables inherited across scopes and delivered to `exec` (`Profile.env` may override `env.*`).
  - Plain string values are accepted directly on the CLI; `--json` parses structured JSON objects/arrays.
  - **Multi-tag conflict rule:** If two tags on a Project define the same key differently with no higher-scope override, report `ambiguous-config`.
  - **Plaintext guardrail:** `config set` runs the secret-pattern scanner and refuses high-confidence secret patterns.
- **`context` (`ContextDoc`)** supports `global`, `tag:<name>`, and `project` (default `project`), plus `--local` opt-out for device-only notes.
  - **Addressable by `name` (slug):** Unique per scope, supporting direct upsert (`context put <name> ...`) and lookup (`context get <name>`) without hunting for UUIDs. Optional `--if-revision` remains available for optimistic concurrency.
  - **Remove `disclosure` state machine and ceremony fields:** Remove `disclosure` (`full`/`summary`/`reference`/`local-tool`), `--purpose`, `--source`, `--valid-until`, and `--summary-file`. Content stored in `ContextDoc` is agent-visible by definition; secrets belong in `SecretBinding`, not hidden behind a disclosure policy.

#### Lightweight `Device` tags and peer sync

- `ctxferry device tag add|remove <tag...>` manages explicit device capability/network tags (e.g., `macos-gui`, `corp-vpn`), complementing implicit OS/arch tags (`darwin`, `darwin/arm64`, `linux`, etc.).
- Add one workspace-scoped `recordKind`: `device`, syncing only `{id, name, os, arch, tags, updatedAt}` (never paths, IPs, routes, or tokens).
- Device-specific model/subscription overrides use `config set <key> <value> --scope local`.

#### Upgraded `context show` within the 8192-byte budget

Page 1 of `context show` returns a high-signal agent landing header:
- `project` (`id`, `slug`, `summary`, `tags`)
- `environment` (`device` including `tags`, `os`, `arch`, `cwd`, current Git `branch`, active `profile` and resolution origin)
- `topology` (Project's own local checkouts plus `links` with resolved local paths or `not-checked-out` / `not-subscribed`)
- `preferences` (effective `workflow.*` and `agent.*` entries with their winning scope; peer device hints when a preference declares `requiresDeviceTag` not present on the current device; `--explain` expands full scope provenance)
- `profiles` (Project Profiles with `branchPatterns` and referenced resource/secret aliases so the agent immediately knows valid `--profile` targets for `exec`)
- Paginated indexes of `resources` (`identity`, `tags`, `routeStatus`, `purpose`) and `documents` (`name`, `scope`, `summary`).

`FitContextPage` preserves `project`, `environment`, `topology`, `preferences`, and `profiles` on page 1 (compacting long strings if needed) while paginating `documents` and `resources` via `nextCursor` within 8192 bytes.

---

### 6. Minimal CLI & Agent Tool Surface

#### Global flags
- `--project <slug-or-uuid>` — explicit Project override when outside a bound checkout.
- `--json` — machine-readable output (JSON envelope for queries/mutations; JSONL stream for `exec`), replacing the 3-way `--format text|json|jsonl`.
- `CTXFERRY_DATA_DIR` environment variable replaces `--data-dir` in agent-facing schemas.

#### Agent high-frequency surface (4 commands)

| Command | Signature | Purpose |
| --- | --- | --- |
| `context show` | `ctxferry context show [--profile <p>] [--cursor <c>] [--explain]` | Landing page: project, topology, profiles, preferences, resources, doc index (absorbs `context explain`) |
| `context get` / `search` | `ctxferry context get <name>` / `ctxferry context search <query> [--cursor <c>]` | Read or search docs by readable name across `project` + `tags` + `global` |
| `exec` | `ctxferry exec [--profile <p>] [--use <k>=<res>[:<binding>]]... -- <program> [args...]` | Execute any command with routed endpoints, env templates, and redacted secrets |
| `secret status` | `ctxferry secret status [--profile <p>] [alias]` | Check readiness of one or all credentials in the active Profile without revealing values |

#### Setup & management commands

| Area | Streamlined CLI | Removed compared to pre-ADR 0002 |
| --- | --- | --- |
| Project | `project bind [path] [--slug <s>]` · `project list [--all]` · `project inspect [slug]` · `project subscribe\|unsubscribe <slug>` · `project remote add <url>` · `project tag add\|remove <tag...>` · `project link add <target> --purpose <text>` · `project link remove <target>` | `--repository`, `--remote` on `bind`, `<repository-uuid>` on `remote add` |
| Context | `context put <name> [--scope <s>] [--local] [--title <t>] [--summary <t>] (--body <t> \| --file <p>)` · `context delete <name>` · `context import <file> [--scan]` | UUID positional, mandatory `--if-revision`, `--purpose`, `--source`, `--summary-file`, `--storage`, `--disclosure`, `--valid-until`, `onboard scan/import` |
| Config | `config set <key> <value> [--scope <s>] [--json]` · `config unset <key> [--scope <s>]` | `--layer` (unified into `--scope`), `checkout` layer, 3 unused legacy fields |
| Profile | `profile create\|select <name>` · `profile clear` · `profile env set <k> <v>` / `unset <k>` · `profile branch set <pattern...>` | `profile map-resource` |
| Resource | `resource add <name> [--parent <p>] [--endpoint <uri>]... [--tag <t>]... [--attr k=v]... [--requires-tag <t>]... [--purpose <t>] [--local]` · `resource list [--tag <t>]` · `resource inspect\|check <name>` · `resource route <name> [endpoint] [--proxy <addr>] [--clear]` | `--identity`, mandatory `--kind`/`--stage`/`--storage`, `--network`, `--platform`, `route --network` |
| Provider & Secret | `provider add <name> --provider <p> --method <m> [--backend-project <id>] [--environment <e>]` · `provider login <name>` · `secret bind <alias> --from <uri> [--resource <r>] [--confirm-each-run] [--purpose <t>]` · `secret list` · `secret import-env <file> [--scan-only]` | `<task>`/`<requirement>`, `--like`, `--binding`, 7 repeated provider/locator flags, `secret unmap`, `onboard scan-env/import-env` |
| Trust & Device | `trust preview [--profile <p>]` · `trust enable [--profile <p>] [--preview <tok>]` · `trust grant <token> [--ttl <d>]` · `device tag add\|remove <tag...>` | `task trust *`, `<task>`, `--checkout`, `--elevate`, `--preview` flag on `grant` |
| Removed completely | *(none)* | `task *`, `run`, `onboard *` |

---

## Non-goals and boundaries

- **Multi-harness orchestration and PR babysitting** remain in external tools (e.g., T3 Code, Claude Code, Codex); CtxFerry stores and syncs declarative preferences and serves worktree-friendly context and execution.
- **Model proxying and subscription billing** remain outside CtxFerry.
- **Bulk verification artifact capture and `artifact` CLI cleanup** (inferring Git `dirty`, `source-revision`, and active `profile` instead of requiring 14 manual flags) remain out of scope for this ADR and will be addressed in P2.

## Forward compatibility and migration

- **SQLite schema v15 (`internal/store/store.go`):**
  - Merge `remotes` and `subdir` into `projects` (`summary`, `remotes`, `subdir`, `tags`, `links`); drop `repositories`, `memberships`, `tasks`, and `onboarding_state` tables.
  - Simplify `checkouts` to bind `(device_id, project_id, path, git_common_dir)` directly.
  - Add `scope_kind`, `scope_id`, and `name` (slug) columns to `records`, `context_fts`, and `configurations`; allow `project_id` to be NULL for `workspace` and `tag` scopes; drop `disclosure` / `purpose` / `source` / `valid_until` columns from context projections.
  - Update `resources` for `parent_id`, `tags`, `attributes`, `requires_tags`, and typed endpoints; drop `network` from `resource_routes`.
  - Add `tags` to local `device` table and a synced `devices` table for peer summaries.
  - Update `execution_trust` primary key to `(device_id, profile_id, repo_scope)` and add local-only `trust_leases` table.
- **Sync protocol (`internal/app/record_kind.go`):**
  - Remove `repositoryKind`, `membershipKind`, and `taskKind`; register `deviceKind` (workspace-scoped).
  - `configuration` and `context` accept `workspace` and `tag` scopes.
  - Per the pre-v1 contract established in ADR 0001, older clients reject synced records using new shapes with `unsupported-schema` until upgraded; they never silently drop fields.
- **Breaking model replacement (pre-v1):**
  - Existing pre-v1 local catalogs containing `task`, `repository`, or `membership` records are migrated once on upgrade (folding `repository.remotes` and `membership.subdirectory` onto `project` and converting `task` credential mappings into `Profile.env` where unambiguous) or rejected with `migration-required` guiding re-initialization.
  - Because `trustFormat` bumps to `ctxferry-execution-trust-v2`, each device performs a one-time `trust preview` / `trust enable` after upgrading.
- **Desktop UI impact:**
  - Remove the Tasks screen and Repository/Membership UUID selectors.
  - Center Project screens on Topology (`tags`/`links` + local checkouts), Resources (hierarchy/URIs/routes), Secrets (Provider profiles + compact bindings), Profile Environments (`branchPatterns` + `env` templates), and unified `--scope` Context & Config.

## Consequences

- **Drastically smaller mental model:** 5 orthogonal core concepts (`Project`, `Context & Config`, `Resource`, `SecretBinding`, `Profile`) and a 4-command agent tool surface (`context show`, `context get/search`, `exec`, `secret status`), shrinking `skill_entry.md` and lowering agent tool-call error rates.
- **Zero-ceremony daily workflows:** Multi-repo projects (`UniDmrCore`, `unidmrweb`, `uniweb-infrastructure`) resolve local paths across self-hosted GitLab remotes; multi-DB instances (`dameng-dev` → `biz`/`auth`/`hangfire`) inherit one parent SSH route; `dbark` dynamically pairs any reviewed `persistent` fixtures via `exec --use` without touching Profiles or Trust; high-privilege `confirm-each-run` bindings prompt cleanly at TTY or require a `trust grant` lease for agents; multi-worktree sessions inherit trust via `git_common_dir` and auto-resolve from `cwd`.
- **Stricter template and redaction testing surface:** Single-pass template parsing, static placeholder validation, and dual redaction (both raw secrets and rendered values, including secrets containing `{{...}}`, overlapping substrings, and empty/NUL values) require comprehensive unit and CLI end-to-end tests.

## Implementation phases

1. **M1 — Worktree ergonomics, Project consolidation, & generic remotes:** Fold `Repository`/`Membership` into `Project` (`remotes`, `subdir`, `summary`), CWD-first checkout resolution, `ctxferry-execution-trust-v2` keyed by `(device_id, profile_id, repo_scope)`, generic `normalizeRemote`, and removal of the `resource check` execution gate.
2. **M2 — Schema v15, hierarchical Resources, Device tags, & template delivery:** SQLite schema v15 foundation, `device` sync record + implicit/explicit `Device.tags`, `Resource` `parentId`/typed URIs/`tags`/`attributes`/`requiresTags`, and controlled single-pass `Profile.env` template rendering with dual redaction.
3. **M3 — Remove `Task`, named Providers, direct `exec --use`, & privilege leases:** Delete `Task` / `run` / `task *`, introduce named Provider profiles + compact `--from` `SecretBinding` + `trustMode: confirm-each-run` + `trust grant` leases, enable `exec --use` with reviewed `persistent` bindings, and update Desktop views.
4. **M4 — Topology, unified `--scope` Context/Config, & CLI consolidation:** `Project.tags`/`links`, unified 5-scope `config` and slug-based `context` (without `disclosure` or unused legacy fields), upgraded `context show` (with `profiles` summary and `--explain`), `--json` global flag, `onboard` removal, `skill_entry.md` rewrite, and `GLOSSARY.md` update upon acceptance.
