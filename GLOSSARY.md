# Glossary

Domain terms for CtxFerry's internals. Product terms (Workspace, Project, Checkout, Resource, SecretBinding, Provider, Device, Skill, Artifact, Plugin) are defined in `PRD.md` and `docs/content/`. [ADR 0003](docs/adr/0003-private-agents-overlay-and-minimal-execution.md) records the current model, building on [ADR 0002](docs/adr/0002-profile-environments-and-topology.md); [ADR 0005](docs/adr/0005-artifact-store-and-hosted-reports.md) moves artifacts to Cloudflare R2; [ADR 0008](docs/adr/0008-plugins.md) adds text-only plugins.

**Record kind**
A type of published record (`project`, `device`, `provider`, `artifact-store`, `context`, `resource`, `secret-binding`, `run`, `artifact`, `skill-pin`, `skill-group`, `plugin`, `plugin-scope`). Each kind is one `recordKind` entry in `internal/app/record_kind.go`. The entry covers how the kind is decoded, validated, installed, exported and planned. Sync code iterates the registry and never switches on kind names.

**Sync backend**
The seam between the sync protocol and the private remote (`syncBackend` in `internal/app/sync_backend.go`). It owns every Git and GitHub operation in a sync round. Production uses managed Git; package tests use an in-memory remote.
_Avoid_: transport (the backend also stages candidates and measures history).

**Catalog mutation**
A local write that may change shared records. It goes through `mutateCatalog`, which queues the change for sync in the same transaction.

**Live record**
A catalog row with no sync tombstone for its own ID or the IDs it depends on. `live()` is the one SQL form of this rule.

**Context show budget**
The 8192-byte limit on one agent-facing `context show` page. `FitContextPage` enforces it. The caller measures its own rendering of the page.

**Scope**
Where a context document applies: `project` (default), `tag:<name>`, `global` or `device` (stays on this device and never syncs). `context get` reads a reference document from the device scope first, then project, then tags, then global. Overlay documents of every visible scope are all injected, in that order reversed (global first, device last).
_Avoid_: layer.

**Overlay document**
A context document with `overlay: true`: a private `AGENTS.md` fragment that `context inject` prints whole at agent session start. Other documents are reference documents, read on demand by name.

**Context injection**
The Markdown `context inject` renders for a directory: the visible overlay documents, then a `## Plugins` block for active plugins, then a `## CtxFerry` block of live facts. It opens the catalog read-only and never migrates it (`internal/app/context_inject.go`).

**Plugin**
A pinned package of third-party text: context fragments that `context inject` renders while the plugin is active, and guides. It holds nothing that runs and writes nothing outside the catalog (`internal/app/plugin.go`). See [ADR 0008](docs/adr/0008-plugins.md).
_Avoid_: extension, integration.

**Shared plugin**
A plugin whose text and scopes sync as `plugin` and `plugin-scope` records (`internal/app/plugin_sync.go`). Its rows in the catalog are a projection of them. Settings and mute stay on each device.

**Fragment**
A plugin's always-on text, `context/<name>.md`, with optional conditions on device tags and settings.

**Guide**
A plugin's `skills/<name>/SKILL.md`, which agents read with `ctxferry plugin read`. Unlike a Skill install, it is never projected into an agent's directory.

**Harness delivery**
How agents receive the context injection: a managed instruction block between `<!-- ctxferry:begin -->` and `<!-- ctxferry:end -->` markers in user-level instruction files, or an opt-in session hook, extension or plugin (`internal/app/harness.go`). Neither is installed without being asked. See [ADR 0006](docs/adr/0006-harness-registry.md).

**Harness**
A coding agent CtxFerry can deliver context to. Each one is a single entry in `internal/app/harness_registry.go`: its configuration directory, instruction file, session hook and environment markers. The CLI calls it an agent.

**Checkout resolution**
Choosing the local checkout a command acts on: the bound checkout or worktree containing the working directory, else the only checkout of an explicit `--project`, else `ambiguous-checkout`.

**Env template**
A `Project.env` or variant env value with `{{res.…}}`, `{{secret.…}}` and `{{use.…}}` placeholders. `parseTemplate` reads it once; resolved values are never parsed again. Only the literal text is scanned for credentials.

**Repo scope**
The repository part of an execution trust key: `git-common-dir:<path>` for Git checkouts, so every worktree of one clone shares trust, or `path:<root>` otherwise.

**Trust lease**
A device-local approval, made with `trust grant`, for one `confirm-each-run` request: a single run of that command in that directory, or any command using the same bindings until its TTL (at most one hour) ends.

**Approval request**
What `exec` records when it needs a person: a `confirm-each-run` command, or a definition to enable. It keeps its ID while the command asks again, until someone grants or denies it. See [ADR 0007](docs/adr/0007-approval-requests-and-surfaces.md).

**Approval surface**
Where an approval request was answered, such as `cli`, `watch`, `pi-ui`, `codex-mcp` or `exec-prompt`. The trust log names the surface, not the user: a host can answer on the user's behalf.

**Watcher**
A running `trust watch`. It holds a device-local lock that tells `exec` someone can answer, so `exec` waits instead of failing at once (`internal/app/trust_watch.go`).

**Approval dialog**
The form a harness shows when its agent calls `request_approval`, the one tool of `ctxferry mcp`. It asks about one confirm-each-run command. The harness registry names the harnesses whose dialogs were tested (`internal/app/harness_registry.go`).

**Device tag**
A descriptive capability token on a Device, such as `macos-gui`. OS and `<os>/<arch>` tags are implicit; others are added with `device tag add`. Tags appear in device summaries for agents and never gate execution.

**Skill install**
One Skill target's lifecycle: plan, confirm, stage, verify, publish, finalize, and recovery of an interrupted replacement (`internal/app/skill_install.go`).

**Standalone credential**
A SecretBinding with an empty `resourceId`, referenced as `{{secret.<alias>}}`. No Resource backs it, so it has no endpoint. See `docs/adr/0001-standalone-credentials.md`.
_Avoid_: synthetic Resource.

**Auto-exec rule**
A program name and leading arguments (`dotnet test`) on a Project. An invocation that starts with them runs with the Project's env when it goes through a shim. Rules sync, and they belong to the reviewed definition, so a change needs `trust enable` again. See [ADR 0004](docs/adr/0004-auto-exec-rules-and-shims.md).

**Shim**
An entry in `<data dir>/shims` named after a program an auto-exec rule names: a symlink to `ctxferry`, or a copy on Windows. With the directory first on PATH, it runs the real program, delivering the Project's env when a rule matches and passing through otherwise (`internal/app/auto_exec.go`).
_Avoid_: wrapper, alias.

**Variant**
A named overlay on `Project.env` with optional branch patterns. Its entries replace base entries of the same name (case-insensitively); the rest of the base env still applies. Variant resolution is an explicit `--variant`, else the one variant matching the current branch (several fail with `ambiguous-variant`), else none.
_Avoid_: Profile (removed by ADR 0003).

**Service URI**
A Resource's single credential-free `endpoint`, such as `mysql://root@127.0.0.1:3306/sakila`. Templates read its parts (`url`, `scheme`, `user`, `host`, `port`, `path`, `endpoint`). A path-only child endpoint is applied to its parent's URI.

**Endpoint override**
A device-local full URI that replaces a Resource's endpoint on that device (`resource override`, table `resource_overrides`). Children that inherit the parent's endpoint follow it. It is never a network route or proxy.
_Avoid_: route.

**Artifact store**
The Workspace's Cloudflare R2 configuration (record kind `artifact-store`): the blob bucket, provider references to the R2 credentials, the optional report site and the optional age recipient. Artifact bytes live there, never in the sync repository.

**Bundle**
The immutable set of files one artifact holds. Its **tree manifest** (paths, sizes, SHA-256 digests, media types) is itself a blob; the artifact record stores only the tree's hash, object key, file count and total size.

**Upload-first publication**
An artifact record stays `local-only` with upload state `queued` until its blobs, tree and site pages are stored; only then does its policy become `shared` and the record enter the sync outbox. Another device never sees a record whose bytes are missing.
_Avoid_: share, publish preview (the retired Git payload flow).

**Report site**
The second R2 bucket, served on a custom domain behind Cloudflare Access, that holds rendered pages of unencrypted reports and results (`r/<id>/…`, `p/<project>/…`). CtxFerry publishes to it only after an anonymous request to its canary is refused.

**Run**
One `exec --run` execution with its provenance (record kind `run`). Artifacts reference runs softly: a run may arrive after the artifacts captured inside it.
