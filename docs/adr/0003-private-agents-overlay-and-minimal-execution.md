# 0003: Private AGENTS.md overlays, Project-direct environments, and dropping network routing

- Status: accepted
- Date: 2026-12-07
- Supersedes: parts of [ADR 0002](0002-profile-environments-and-topology.md) (5-scope `config` for `workflow.*`/`agent.*`, network routing/probes/`Resource.requiresTags`/`Resource.tags`, and mandatory `Profile` as the primary execution anchor; Project topology, worktree `git-common-dir` resolution, hierarchical Resources, named Providers, compact `SecretBinding`, single-pass env templates, `--use`, and `confirm-each-run` Trust leases remain)

## Context

Walking through six concrete daily workflows against the implemented [ADR 0002](0002-profile-environments-and-topology.md) codebase (`ad8e809`) exposed four remaining over-abstractions and delivery gaps:

1. **Structured `workflow.*` / `agent.*` JSON in `config` does not take effect reliably in harnesses—what is actually needed is a private, syncable `AGENTS.md` overlay.**
   - Personal model/subscription habits (e.g., running a local Kimi K3.1 Pro subagent review for internal GitLab repos without review bots, using Terra computer-use on macOS for visual verification in `ofdrw.net`, or following a T3 Code Astra → Neon/K3.1 Pro → Sol worktree workflow) do not belong in a team or open-source repository's committed `AGENTS.md`.
   - In ADR 0002, storing these as JSON in `config` failed in two ways: (a) harnesses never read CtxFerry JSON natively, and `skill_entry.md` only triggered when the task mentioned CtxFerry, databases, or credentials—so normal coding and planning sessions never saw `workflow.*` at all; (b) because the sole consumer is an LLM, plain Markdown is far easier to author and more reliably followed than ad-hoc JSON schemas (which also suffered from silent string fallback on malformed `--json` input and device-wide `--scope local` ambiguity).
   - At the same time, many developers strongly dislike silent hook injection, so harness delivery must remain an explicit user choice between an opt-in `SessionStart` hook and a hook-free instruction/skill mode.
2. **Network routing, proxies, reachability probes, and network tags are out of scope.**
   - VPNs, Tailscale, WireGuard, DNS, and SSH tunnels belong to the OS and infrastructure layer, not CtxFerry.
   - `resource route --proxy` is dead code never delivered to `exec` (only read by `resource check`); `resource check` and `observations` probe history no longer gate execution; `Resource.requiresTags` checked ahead of `resource_routes` actively blocked SSH-tunnel overrides when off VPN; and multi-endpoint `endpoints []string` introduced a `route-ambiguous` state machine for a single-value concept.
3. **`Profile` is unnecessary ceremony for 90% of Projects.**
   - Across all six motivating workflows, five need no `Profile` at all—only one (`UniDmrCore` using different `ConnectionStrings__*` targets on `main` vs `dameng/*` branches) requires switching env values for the same variable names within one Project.
   - Requiring `Profile` (`default` conventions, `profile create/select/clear/list`, `profile_selections`, `profile:<name>` config scope, and `profile_id` trust keys) imposes ongoing conceptual and CLI tax on single-environment Projects.
4. **`Resource --tag` and routine `--attr` are net negative for agents.**
   - `Resource.tags` adds setup verbosity and consumes `context show` budget without driving any automation that an LLM cannot read more accurately from a one-line `purpose`.
   - `Resource.attributes` is not even included in `context show`, and splitting non-secret DB parameters (`engine`, `database`, `user`) into `--attr` only to re-interpolate them in templates is avoidable indirection when a standard credential-free service URI (`mysql://root@127.0.0.1:3306/sakila`, `dm://dmr_app@10.0.1.50:5236/DMR_BIZ`, `sqlite://fixtures/sample.db`) carries all of those fields directly.

## Design principles

- **Markdown for LLMs; structured fields only for code.** Anything consumed by an LLM (workflow habits, model preferences, review rules) is stored and delivered as Markdown. Structured schemas exist only where CtxFerry's runtime parses them (URIs, secret locators, env templates, links, device summaries).
- **Explicit user choice for harness integration.** Never install hooks silently. Provide one fast read-only render command (`context inject`) consumed by either an explicit opt-in `SessionStart` hook (Mode A) or hook-free user-level instruction/skill guidance (Mode B).
- **Stay strictly out of networking.** CtxFerry stores service URIs (with an optional per-device endpoint override for local port/path differences) and never manages VPNs, proxies, or TCP probes.
- **Project-first, overlay-when-needed.** Bind `env` and `trust` directly to `Project`; introduce lightweight branch/named env variants only when a Project genuinely needs multiple sets of values for the same variable names.

## Decision

### Overview

```mermaid
flowchart LR
    subgraph Before["ADR 0002 (ad8e809)"]
        B1["5-scope Config (workflow.*/agent.* JSON + env.*)"]
        B2["Profile (default + select/clear + branchPatterns + env)"]
        B3["Resource (endpoints[], tags, requiresTags, route+proxy, check probes)"]
        B4["Skill trigger (DB/credential tasks only)"]
    end

    subgraph After["ADR 0003: Private AGENTS.md Overlay + Minimal Execution"]
        A1["ContextDoc overlays (global/tag/project + --local) -> context inject"]
        A2["Harness delivery: Mode A (opt-in hook) OR Mode B (hook-free instructions)"]
        A3["Project (remotes, subdir, tags, links, env + optional variants) -> exec & Trust v3"]
        A4["Resource (parentId + single credential-free service URI + optional local override)"]
        A5["Named Provider + compact SecretBinding (persistent / confirm-each-run)"]
        A1 --> A2
        A4 --> A3
        A5 --> A3
    end
```

---

### 1. Private, syncable `AGENTS.md` overlays and `context inject` (replacing `config`)

#### Overlay documents on `ContextDoc`

Instead of a separate `config` engine for `workflow.*` and `agent.*` JSON, extend `ContextDoc` with one optional boolean field: `overlay` (default `false`).

- **Overlay docs (`--overlay`)** are compact private `AGENTS.md` fragments meant to be loaded automatically at session start:
  - Scopes: `global`, `tag:<name>`, and `project` (default `project`), each supporting `--local` to keep a machine-specific fragment strictly on this device.
  - This cleanly resolves device-wide vs. device+project local overrides: `--scope global --local` applies to all Projects on this machine (e.g., available AI subscriptions), while `--scope project --local` applies only to the current Project on this machine.
- **Reference docs (default, `overlay: false`)** remain on-demand documents listed in `context show` and retrieved with `context get <name>` / `context search <query>`.

Examples:
```bash
# Universal personal workflow (synced across machines)
ctxferry context put t3-workflow --overlay --scope global --file ~/notes/t3-workflow.md

# Cross-project rule for all internal GitLab repos
ctxferry context put gitlab-review --overlay --scope tag:gitlab-internal \
  --body "This repo pushes to internal GitLab (no review bot). After completing a task, run a local Kimi K3.1 Pro subagent for independent code review before pushing."

# Project-specific visual verification preference
ctxferry context put visual-verify --overlay \
  --body "For desktop/rendering changes, run visual verification on macOS using Terra computer-use."

# Device-only note (not synced)
ctxferry context put subscriptions --overlay --scope global --local \
  --body "This Linux workstation has no macOS GUI; hand off visual verification to Air-MacBook-Pro."
```

#### `ctxferry context inject`

Add a fast, read-only, pure-Markdown rendering command (`ctxferry context inject`, reading only local SQLite in `<10ms`, zero network calls, zero file writes):

1. Resolves the current Project from `cwd` (via bound checkout path or `git_common_dir` for any worktree of a bound clone).
2. Concatenates effective `overlay: true` documents in deterministic order:
   `global` (synced, then `--local`) → `tag:<name>` (sorted by tag; synced, then `--local`) → `project` (synced, then `--local`), ordered by document `name` within each tier.
3. Appends a compact dynamic context block (omitting empty sections):
   - **Project & topology:** `summary` and resolved local checkout paths of `Project.links` (`bound` path, `not-checked-out`, or `not-subscribed`).
   - **Device summary:** current device `(name, os/arch, tags)` and synced peer devices so agents immediately see cross-machine capabilities (e.g., an available macOS peer) without a rigid `requiresDeviceTag` JSON schema.
   - **Execution & reference index:** brief hint of available `ctxferry exec` variants/resources and reference doc names (bounded within the 8192-byte budget).
4. **Outside any bound Project:** emits only `global` overlays (or exits `0` with empty stdout if none exist), making it completely safe to run from any directory in a shell hook.

The 8 KiB facts block includes effective credential-free endpoints, standalone secret aliases and approval requirements. Plain injection remains offline and read-only. The explicit `--auto-sync` option adds a separate pre-render step only after this device opts in with `sync auto on`. It requests a sync when the last success is at least 30 seconds old, waits at most three seconds and leaves the detached driver running. The same read-only renderer can include a stale-data warning. The preference and freshness timestamp stay on this device.

The Pi extension offers human approval for local pending requests, matching fresh tokens and definition digests before presenting any automatic dialog. One-run grants bind the working directory and argument vector. Time-limited grants cover the binding set within the same trust scope. Both the pending reviews and grant records stay local.

#### User-selected harness delivery: Mode A (opt-in hook) vs. Mode B (hook-free)

Both modes use the same local renderer. CtxFerry **never installs hooks silently**:

- **Mode B — Hook-free instructions & Skill (default):**
  - `ctxferry skill bootstrap` installs the updated `ctxferry` Skill (zero hooks modified) and prints (or updates with user confirmation) a minimal managed instruction snippet for user-level harness files (`~/.codex/AGENTS.md`, `~/.claude/CLAUDE.md`, etc.) instructing the agent to run `ctxferry context inject` at the start of any repository session—not only when databases or credentials are mentioned.
- **Mode A — Opt-in `SessionStart` hook:**
  - Users who want guaranteed automatic injection run `ctxferry hook install <target>` (or `ctxferry skill bootstrap --hook`), which previews the exact hook entry before writing and registers `ctxferry context inject --auto-sync` as a `SessionStart` hook for hook-capable harnesses (such as Claude Code).
  - Automatic delivery works immediately inside newly spawned temporary worktrees (e.g., T3 Code / Astra worktree fan-out) with zero files written into the target Git repository.
  - `ctxferry hook uninstall <target>` cleanly removes the managed hook entry.

#### Remove the `config` subsystem

With `workflow.*`/`agent.*` replaced by `ContextDoc` overlays, `env.*` moved directly onto `Project`, and named vault providers stored in a simple workspace-scoped `provider` record, the entire `config` command group (`config set/unset/show`, 5-scope JSON merge, `ambiguous-config`, `--explain`) is removed.

---

### 2. Drop network routing, probes, `Resource.requiresTags`, and `Resource.tags`; adopt credential-free service URIs

Simplify `ResourceSpec` to:

```json
{
  "identity": "mysql-sakila",
  "parentId": "<mysql-dev-uuid>",
  "purpose": "MySQL 8 Sakila test migration source",
  "endpoint": "mysql://root@127.0.0.1:3306/sakila",
  "attributes": {}
}
```

- **Single `endpoint` string with credential-free service URIs:**
  - Replace `endpoints []string` (and `route-ambiguous`) with a single `endpoint string`.
  - Support standard credential-free service URIs alongside `tcp://`, `local-tcp://`, `http(s)://`, `file://`, and `unix://`—for example `mysql://root@127.0.0.1:3306/sakila`, `postgres://postgres@127.0.0.1:5432/dbark_test`, `dm://dmr_app@10.0.1.50:5236/DMR_BIZ`, and `sqlite://fixtures/sample.db`.
  - **Secret invariant preserved:** URIs containing an embedded password (`user:pass@`), query password parameters, or fragments are rejected; passwords always come from `SecretBinding`.
  - Loopback hosts (`127.0.0.1`, `[::1]`, `localhost`) are permitted directly in service URIs for local container defaults without requiring a separate `local-tcp://` scheme (`local-tcp://` remains accepted as an alias for `tcp://`).
  - Placeholders and `--use` exports parse fields directly from the URI: `.url`, `.endpoint` (`host:port` or resolved OS file path), `.scheme`, `.user`, `.host`, `.port`, and `.path` (database/path without leading `/`), plus optional `.attr.<key>` when extra metadata is genuinely needed.
- **Parent-child inheritance (`parentId`, max depth 1):**
  - Remains for multi-database instances (`dameng-dev` → `dameng-biz`, `dameng-auth`, `dameng-hangfire`).
  - A child Resource with only a database/path (or attributes) inherits its parent's `scheme`, `host`, `port`, `user`, and device-local endpoint override, overriding only the child-specific fields (e.g., parent `dm://dmr_app@10.0.1.50:5236` + child path `DMR_BIZ` resolves to `dm://dmr_app@10.0.1.50:5236/DMR_BIZ`).
- **Remove networking & tag bloat:**
  - **Removed:** `Resource.tags`, `Resource.requiresTags`, `resource list --tag`, `resource check`, `observations` table, `resource route`, `resource route --proxy`, `route-ambiguous`, and `device-tag-missing`.
  - **Minimal per-device endpoint override:** `ctxferry resource override <name> <endpoint>` (and `--clear`) provides a simple device-local endpoint string override for machines where a local Docker port or fixture path differs (never proxies, never network gates).
- **`Device.tags` remains lightweight:** Keeps descriptive tags (`macos-gui`, `gpu`, etc.) plus implicit OS/arch tags solely for peer device summaries in `context inject` / `context show` / `device list`—no longer used to block Resource execution.

---

### 3. Project-direct `env` and `trust`; optional lightweight env variants (removing `Profile`)

Remove `Profile` as a top-level concept (`profile create/select/clear/list/env/branch`, the `default` Profile convention, and `profile_selections` checkout state). Bind execution environments directly to `Project`:

```json
{
  "id": "<project-uuid>",
  "slug": "unidmr-core",
  "summary": "Core .NET backend for UniDmr",
  "remotes": ["gitlab.internal/platform/unidmr-core"],
  "subdir": ".",
  "tags": ["dotnet", "gitlab-internal"],
  "links": [
    { "targetProjectId": "<uuid>", "targetSlug": "uniweb-infrastructure", "purpose": "Shared NuGet infrastructure source for traceability" },
    { "targetProjectId": "<uuid>", "targetSlug": "unidmrweb", "purpose": "Frontend repository for E2E verification" }
  ],
  "env": {
    "NUGET_FEED_URL": "{{res.nexus-nuget.url}}",
    "NUGET_API_KEY": "{{secret.nexus-nuget:api}}"
  },
  "variants": {
    "dameng": {
      "branchPatterns": ["dameng", "dameng/*"],
      "env": {
        "ConnectionStrings__Biz": "Server={{res.dameng-biz.host}};Port={{res.dameng-biz.port}};Database={{res.dameng-biz.path}};User Id={{res.dameng-biz.user}};Password={{secret.dameng-biz:app}}",
        "ConnectionStrings__Auth": "Server={{res.dameng-auth.host}};Port={{res.dameng-auth.port}};Database={{res.dameng-auth.path}};User Id={{res.dameng-auth.user}};Password={{secret.dameng-auth:app}}",
        "ConnectionStrings__Hangfire": "Server={{res.dameng-hangfire.host}};Port={{res.dameng-hangfire.port}};Database={{res.dameng-hangfire.path}};User Id={{res.dameng-hangfire.user}};Password={{secret.dameng-hangfire:app}}"
      }
    }
  },
  "createdAt": "..."
}
```

- **90% single-environment Projects** (`ofdrw.net`, `dbark`, `unidmrweb`, `uniweb-infrastructure`) use only `Project.env` (or `--use` with zero `env` entries) and never define a variant:
  ```bash
  ctxferry env set NUGET_FEED_URL '{{res.nexus-nuget.url}}'
  ctxferry trust enable
  ctxferry exec -- dotnet test
  ```
- **Multi-branch / multi-environment Projects** (`UniDmrCore` `dameng` branch) define an optional variant overlay on top of `Project.env` (variant keys override base keys; non-overlapping base keys such as `NUGET_FEED_URL` are inherited automatically!):
  ```bash
  ctxferry env set --variant dameng --branch dameng --branch 'dameng/*' \
    ConnectionStrings__Biz 'Server={{res.dameng-biz.host}};Port={{res.dameng-biz.port}};Database={{res.dameng-biz.path}};User Id={{res.dameng-biz.user}};Password={{secret.dameng-biz:app}}'
  ```
- **Variant resolution order for `exec`:**
  1. Explicit `--variant <name>`
  2. Unique matching `branchPatterns` for the current Git branch (skipped on detached HEAD or non-Git directories; multiple matches fail closed with `ambiguous-variant`)
  3. Base `Project.env` only (no variant)
- **`ctxferry-execution-trust-v3`:**
  - Primary key: `(device_id, project_id, variant, repo_scope)` (`variant = ""` for base Project execution).
  - Keeps repository-scoped worktree sharing (`git-common-dir:<path>`), reviewed `persistent` bindings for `exec --use`, and `confirm-each-run` interactive TTY prompts and device-local grants.

---

### 4. Resulting minimal CLI & Agent surface

#### Agent surface (4 commands)

| Command | Signature | Purpose |
| --- | --- | --- |
| `context inject` | `ctxferry context inject` | Render private `AGENTS.md` overlay + live topology/device/exec facts (called by Mode A hook or Mode B instruction) |
| `context get` / `search` | `ctxferry context get <name>` / `ctxferry context search <query>` | Read on-demand reference docs across `project`, `tag`, and `global` |
| `exec` | `ctxferry exec [--variant <v>] [--use <k>=<res>[:<binding>]]... [--json] -- <program> [args...]` | Execute any command with Project env (plus optional variant), `--use` fixtures, and redacted secrets |
| `secret status` | `ctxferry secret status [--variant <v>] [alias]` | Check readiness of credentials without revealing values |

*(Structured inspection via `ctxferry context show [--json]` remains available for paginated doc/resource browsing and debugging.)*

#### Management CLI deltas vs. ADR 0002

| Area | Streamlined CLI | Removed compared to ADR 0002 |
| --- | --- | --- |
| Overlay & Context | `context put <name> [--overlay] [--scope <s>] [--local] [--title <t>] [--summary <t>] (--body <t> \| --file <p>)` · `context inject` · `context show\|get\|search\|delete\|import` | `config *` (entire command group) |
| Harness integration | `skill bootstrap [--hook]` · `hook install\|uninstall <target>` | Silent/implicit hook installation (explicit opt-in only) |
| Env & Variants | `env set [--variant <v>] [--branch <glob>]... <NAME> <template>` · `env unset [--variant <v>] <NAME...>` · `env list` | `profile *` (entire command group), `default` Profile convention |
| Resource | `resource add <name> [--parent <p>] [--endpoint <uri>] [--purpose <t>] [--attr k=v]... [--local]` · `resource list` · `resource inspect <name>` · `resource override <name> [endpoint] [--clear]` | `resource check`, `resource route`, `--proxy`, `--tag`, `--requires-tag`, `list --tag` |
| Trust | `trust preview [--variant <v>]` · `trust enable [--variant <v>] [--preview <tok>]` · `trust pending` · `trust grant [token] [--ttl <d>]` | `--profile` (replaced by optional `--variant`) |

---

## Non-goals and boundaries

- **Networking and connectivity** (VPN, Tailscale, WireGuard, SSH tunnels, proxies, TCP health checks) are explicitly out of scope.
- **Multi-harness orchestration, model proxying, and PR babysitting** remain in external tools (e.g., T3 Code); CtxFerry provides the private `AGENTS.md` overlay and worktree-safe `exec`.
- **Bulk verification artifact capture** (`*.trx` evidence files in `ofdrw.net`) remains P2 and will be addressed in a dedicated ADR simplifying `artifact` ingestion and external storage.

## Forward compatibility and migration

- **SQLite schema v16 (`internal/store/store.go`):**
  - Add `overlay` flag to `context` projections; drop `configurations`, `local_configurations`, `profile_selections`, and `observations` tables.
  - Add `env` and `variants` columns to `projects`; add workspace-scoped `providers` table.
  - Replace `resource_routes(resource_id, device_id, endpoint, proxy)` with `resource_overrides(resource_id, device_id, endpoint)`; drop `tags` and `requires_tags` from `resources` and change `endpoints` to single `endpoint`.
  - Update `execution_trust` primary key to `(device_id, project_id, variant, repo_scope)` and bump `trustFormat` to `ctxferry-execution-trust-v3`.
- **Sync protocol (`internal/app/record_kind.go`):**
  - Replace `configurationKind` with `providerKind` (workspace-scoped, storing `{id, name, provider, method, projectId, environment}`); `projectKind` carries `env` and optional `variants`; `contextKind` adds optional `overlay: bool`; `resourceKind` uses single `endpoint` without `tags`/`requiresTags`.
  - Total `recordKinds` remains 9 (`project`, `device`, `provider`, `context`, `resource`, `secret-binding`, `artifact`, `skill-pin`, `skill-group`) with the entire multi-layer configuration merge engine removed.
  - Pre-v1 migration converts existing `configuration` records (`provider.*` → `provider` records, `default` Profile `env` → `Project.env`, named Profiles → `Project.variants`, and `workflow.*`/`agent.*` → an initial `--overlay` `ContextDoc`) or fails with `migration-required`.
- **Desktop UI impact:**
  - Replace the 5-scope Configuration editor and Profiles screen with a clean Project Environment (`env` + optional branch variants) editor and a Private `AGENTS.md` Overlay preview/editor showing the exact rendered Markdown agents receive.
  - Remove probe history, proxy inputs, and Resource tag/requires-tag editors from the Resources screen.

## Consequences

- **Real, reliable harness delivery without Git pollution:** Personal model/review/orchestration habits sync across machines as plain Markdown and arrive at session start via the user's chosen delivery mode (Mode A opt-in `SessionStart` hook or Mode B hook-free instructions), including inside newly created worktrees.
- **Zero-ceremony single-env Projects:** 90% of Projects never create a Profile/variant, never configure network tags or proxies, and define DB resources in a single credential-free URI instead of 6+ `--tag`/`--attr` flags.
- **Dramatically smaller codebase:** Deletes the 5-scope JSON config engine, `profile` command family and checkout selection state, `resource check` probing and `observations`, proxy handling, and `Resource` tag/requires-tag matching.
- **Tradeoff on `Project.env` + `variants` inheritance:** Variant env overlays inherit non-overlapping base `Project.env` keys automatically, which removes duplication (e.g., `NUGET_FEED_URL` is declared once on `Project.env` and inherited by `dameng`). Because `trustFormat` bumps to `ctxferry-execution-trust-v3`, devices perform a one-time `trust enable` after upgrading.

## Implementation phases

1. **M1 — Private `AGENTS.md` overlays, `context inject`, & Mode A/B harness delivery:** Add `ContextDoc.overlay`, implement `ctxferry context inject`, update `ctxferry skill bootstrap` (Mode B default + `--hook` / `ctxferry hook install|uninstall` for Mode A), extract workspace `provider` records, and remove the `config` subsystem.
2. **M2 — Project-direct `env` & optional `variants`, Trust v3:** Move `env` and optional `variants` onto `Project`, add `ctxferry env set|unset|list`, switch `exec`/`secret status`/`trust` to `--variant` with `ctxferry-execution-trust-v3`, and remove `profile *` and `profile_selections`.
3. **M3 — Service URIs & network-routing cleanup:** Support credential-free service URIs (`mysql://`, `postgres://`, `dm://`, `sqlite://`, etc.) and `.scheme`/`.user`/`.path` template fields, replace `resource route` with minimal `resource override`, remove `resource check`/`observations`/`--proxy`/`Resource.tags`/`Resource.requiresTags`, and update Desktop views and `GLOSSARY.md`.

## Implementation notes

Decisions made while implementing this ADR, where the text above left room:

- **Migration (schema v16).** Global `env.*` values, each tag's `env.*` values, the Project's `env.*` values and the `default` Profile's env templates fold into `Project.env`. Higher scopes win, and names match without case. Two tags that set one variable differently, with no Project value to decide between them, stop the upgrade with `migration-required`. So does a literal `env.*` value containing `{{` or `}}`, because values now render as templates. Each named Profile becomes a variant with its branch patterns, its `env.*` values and its templates. The `default` Profile's branch patterns are dropped, since the base env applies everywhere.
- **Device-local `env.*` values** have no synced home. The upgrade does not refuse them. It lists them under "Device-local env" in the device's local overlay document (`local-preferences`, global scope), so the user and the agent still see them. `exec` no longer delivers them.
- **Preferences.** The `workflow.*` and `agent.*` values of each configuration record become one overlay document in the record's scope, named `preferences`. A Profile's preferences go to a Project-scoped document named `preferences-<profile>`. Document IDs and revisions derive from the configuration record, so devices that upgrade independently publish identical documents.
- **Identities.** A published Project, provider or Resource takes a successor revision derived from its previous revision and the configuration it absorbed (a `ctxferry-v16/` namespace, as v15 used `ctxferry-v15/`). Configuration records are a retired kind: a device that has not upgraded and publishes one blocks sync with `migration-required` until it upgrades.
- **Env names.** `env set` replaces an entry whose name differs only in case, because Windows matches environment names without case.
- **Harness delivery.** `ctxferry hook install|uninstall` supports `claude-code` (its `settings.json` under `$CLAUDE_CONFIG_DIR` or `~/.claude`). Every other key keeps its order, and `--dry-run` previews the change. `skill bootstrap install` prints the managed block for `~/.codex/AGENTS.md` (`$CODEX_HOME`) and `~/.claude/CLAUDE.md`. `--instructions` writes it between `<!-- ctxferry:begin -->` and `<!-- ctxferry:end -->` markers, and `--hook` adds the SessionStart hook. `skill bootstrap uninstall` removes all three.
- **Codex hook (added 2026-12-18).** `hook install codex` writes the same entry to `hooks.json` under `$CODEX_HOME` or `~/.codex`, with `additionalContextLimit: 0` so that a long overlay is not cut to a preview. Codex runs it only after the user trusts it in `/hooks`. `skill bootstrap --hook` still means Claude Code.
- **Other harnesses (added 2026-12-21).** [ADR 0006](0006-harness-registry.md) extends both modes to more agents and changes what `skill bootstrap --hook` covers.
- **Approvals inside agent sessions (added 2026-12-18).** `trust enable` and `trust grant` fail with `human-required`, and `exec` does not prompt, when a variable shows that a coding agent runs the command. This is a guard rail against self-approval, not a security boundary: the agent has the user's rights. [ADR 0007](0007-approval-requests-and-surfaces.md) adds `trust deny` and `trust log`, and lets a harness's own dialog answer.
- **`context inject`** opens the catalog read-only. Before `ctxferry init` it prints nothing. On a catalog that a newer CLI has not yet upgraded, it fails with `migration-required` rather than upgrading in a session hook.
