# Glossary

Domain terms for CtxFerry's internals. Product terms (Workspace, Project, Checkout, Profile, Resource, SecretBinding, Provider, Device, Skill, Artifact) are defined in `PRD.md` and `docs/content/`. [ADR 0002](docs/adr/0002-profile-environments-and-topology.md) records the current model.

**Record kind**
A type of published record (`project`, `device`, `context`, `configuration`, `resource`, `secret-binding`, `artifact`, `skill-pin`, `skill-group`). Each kind is one `recordKind` entry in `internal/app/record_kind.go`. The entry covers how the kind is decoded, validated, installed, exported and planned. Sync code iterates the registry and never switches on kind names.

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
Where a configuration value or context document applies: `global`, `tag:<name>`, `project`, `profile:<name>` (configuration only) or `local` (configuration only; a document uses `--local`). Configuration resolves the scopes in that order and a later scope wins.
_Avoid_: layer.

**Checkout resolution**
Choosing the local checkout a command acts on: the bound checkout or worktree containing the working directory, else the only checkout of an explicit `--project`, else `ambiguous-checkout`.

**Profile env template**
A `Profile.env` value with `{{res.…}}`, `{{secret.…}}` and `{{use.…}}` placeholders. `parseTemplate` reads it once; resolved values are never parsed again. Only the literal text is scanned for credentials.

**Repo scope**
The repository part of an execution trust key: `git-common-dir:<path>` for Git checkouts, so every worktree of one clone shares trust, or `path:<root>` otherwise.

**Trust lease**
A device-local approval, made with `trust grant`, for one `confirm-each-run` request: a single run, or identical runs until its TTL (at most one hour) ends.

**Device tag**
A capability token on a Device. OS and `<os>/<arch>` tags are implicit; others are added with `device tag add`. A Resource's `requiresTags` must all be present for it to route.

**Skill install**
One Skill target's lifecycle: plan, confirm, stage, verify, publish, finalize, and recovery of an interrupted replacement (`internal/app/skill_install.go`).

**Standalone credential**
A SecretBinding with an empty `resourceId`, referenced as `{{secret.<alias>}}`. No Resource backs it, so it has no route or reachability. See `docs/adr/0001-standalone-credentials.md`.
_Avoid_: synthetic Resource.

**Default Profile**
The Project's Profile named `default`. Profile resolution falls back to it after an explicit `--profile`, the checkout's selection and a unique branch-pattern match.
