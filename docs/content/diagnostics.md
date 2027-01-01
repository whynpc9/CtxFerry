---
title: Diagnostics and sync status
---

English · [简体中文](zh-CN/diagnostics.md)

Start with local evidence, then choose only the network or provider check that
matches the failed capability. A local record, a successful TCP connection, a
provider login, and a successful command are separate facts.

## Read doctor without changing the Workspace

From the checkout you want to diagnose, run:

```sh
ctxferry doctor --json
```

`doctor` works offline and does not initialize a missing catalog, migrate a
catalog, connect to Resources, or perform live Git or provider authentication. It
returns a report successfully even when individual capabilities are missing or
unknown, so inspect each check rather than treating exit code 0 as an overall
health verdict. Diagnostics never dump the full environment.

The report's `data.observedAt`, `os`, and `arch` identify this observation. Use
these fields to choose a next step:

| Field | What it reports | What it does not prove |
| --- | --- | --- |
| `cli` | This CLI is running | That any other capability works |
| `catalog` | The local catalog was read, is absent, needs migration, or uses an unsupported schema | That the catalog is synchronized |
| `directoryBinding` | Whether the current directory resolves through local binding evidence | That an explicit `--project` binds this directory |
| `pathResolution` | Current directory, Git checkout, the local checkout, and how checkout resolution chose it | That a command has run successfully |
| `gitAuth` | Historical sync state and safe local configuration hints | Live Git authentication; its status commonly remains `unknown` |
| `providerAuth` | Each referenced provider profile, stored-session metadata, and scoped headless-session presence | Live provider authentication or entry retrievability |
| `lastSync` | Recorded state, pending count when available, and last successful timestamp | Current remote reachability |
| `credentialStorage` | Whether secure OS credential storage or its safe metadata inspection is available | Permission to read a particular business credential |
| `backgroundSync` | `running`, `installed`, `foreground-only`, or `unavailable` for this store | That a sync has just succeeded |
| `dependencies` | Whether `git`, `gh`, `infisical`, and `bw` resolve on `PATH` | That an optional tool is authenticated |
| `resources` | Each Resource's effective endpoint on this device and its source (`override`, `resource`, `parent`, `parent-override`), or `missing` | That the service is reachable; CtxFerry never probes it |
| `agentDelivery` | The CtxFerry Skill, each supported agent's instruction block and hook on this device (`harnesses`), the size of the context here (`contextCharacters`), and whether `ctxferry` is on `PATH` | That an agent ran `context inject`, or that Codex trusts its hook |
| `plugins` | Active plugins here and their character count against the 4,096-character plugin budget, or `unavailable` when an enabled plugin does not fit | That a plugin's source is reachable, or that its settings work |

A successful sync becomes `stale` in `lastSync` after 24 hours, independently of
queued changes and the recorded sync state. A future timestamp is reported as
unknown rather than accepted as fresh. Git mechanism hints report only facts
such as an SSH agent socket or metadata-token environment being configured;
they do not print their values.

For a different Project, `ctxferry doctor --project <slug-or-uuid> --json`
changes Project-specific evaluation, but `directoryBinding` still describes the
actual current directory. This helps distinguish an explicit selection from a
local checkout binding.

## Read sync status locally

After sync is configured, run:

```sh
ctxferry sync status --json
```

This command reads local state without contacting the remote. Before
configuration it returns `sync-disabled`; use `doctor` for general local health
and [Private sync](sync.md) to configure a destination.

The important fields are:

- `state`: the last observed outcome, including `enabled`, `synced`, `pending`,
  `conflict`, `offline`, `auth-required`, `unlock-required`, `incomplete`,
  `unsupported-schema`, or `history-rewritten`.
- `pending`: the number of records with queued changes. It is not a count of
  successful remote publications.
- `head` and `epoch`: the last locally confirmed published commit and history
  generation, not a live remote reading.
- `lastSyncAt`: the last successful sync timestamp, distinct from the latest
  failed attempt.
- `conflicts`: active record IDs, conflict tokens, and observed heads.
- `blocked`: records held by a dependency or uniqueness reason.
- `history.rawBytes`: the recorded estimate of distinct reachable raw Git object
  bytes when measured.

`enabled` means a destination was configured but no confirmed head exists yet.
`pending` can mean local edits are queued or a publication result needs
reconciliation. Active conflicts remain visible even when a later attempt is
offline; a more fundamental authentication, history, or catalog failure can
remain the top-level state.

## Choose an active check

Use the narrowest check that supplies new evidence:

| Need | Command | Side effect and result |
| --- | --- | --- |
| Recheck configured Git reachability and authenticated GitHub privacy | `ctxferry sync check --json` | Network reads only; returns `check.gitReachable`, `check.privacy`, stable identity when available, and `failure` |
| Fetch and publish shared changes | `ctxferry sync --json` | A bounded sync round; local work is retained on failure |
| Check the secrets the env delivers here, or one | `ctxferry secret status [alias] [--variant <name>] --json` | Resolves each binding and checks this device's provider session and exact entry; returns no value |
| See a Resource's endpoint on this device | `ctxferry resource inspect <name> --json` | Reads the shared URI and this device's override; opens no connection |

For `sync check`, `gitReachable: true` and `privacy: "private"` are independent
requirements. A successful SSH or HTTPS check alone does not prove privacy.
`privacy: "unknown"` or `failure: "auth-required"` calls for authenticated
GitHub metadata access; do not initialize over an unverified destination.

## Match the state to the next action

| Error or evidence | Meaning | Specific next check or action |
| --- | --- | --- |
| `not-initialized` or unavailable catalog on a new installation | No local Workspace exists at the selected data root | Verify `CTXFERRY_DATA_DIR`; run `ctxferry init` only for a genuinely new root |
| Catalog needs migration or has a newer schema | This viewer or CLI cannot safely use the current catalog version | Use a matching current CLI; do not delete or replace the catalog |
| `project-unbound` or unavailable `directoryBinding` | No unique local binding matched | Run `project inspect --json` for candidates, then `project bind --project <slug>` deliberately |
| `ambiguous-checkout` | An explicit `--project` has several checkouts on this device | Run the command from inside the intended checkout or worktree |
| `ambiguous-variant` | Several variants' branch patterns match the current branch | Pass `--variant <name>`, or narrow the patterns with `env set --variant <name> --branch …` |
| `variant-not-found` | `--variant` names a variant the Project does not have | Choose one listed by `env list` |
| `migration-required` | The catalog or a synced record needs an upgrade this CLI cannot finish, such as a literal `env.*` value containing `{{`, two tags setting one variable differently, or an unresolved sync conflict on a configuration or Resource record | Read the message, fix the value or resolve the conflict with an older CLI (or by hand) as it describes, then rerun; or upgrade the device that published the record |
| `sync-disabled` | No sync destination is configured | Continue locally, or follow [Private sync](sync.md) |
| `enabled` with no confirmed head | First publication has not completed | Review `sync preview`, then explicitly run `sync init --preview <id>` |
| `pending` | Local work or an uncertain publication awaits reconciliation | Run `ctxferry sync`; retrying checks whether an accepted candidate already exists |
| `offline` or `git-error` | Transport or Git operation failed; local work remains | Verify network and system Git access, run `sync check`, then retry `sync` |
| `auth-required` or `unlock-required` for sync | Git/helper access needs authentication or unlock | Restore this device's Git, SSH agent, credential helper, or GitHub metadata authentication, then run `sync check` |
| `authentication-required` for a credential | This device has no usable session for the named provider | Follow the provider-specific login in [Credentials](credentials.md), then rerun `secret status` |
| `secret-unavailable` | The exact backend item is missing, denied, or has no usable value | Verify the locator and provider permissions; do not substitute a similar item |
| `provider-deleted` | `provider add` names a provider deleted from the Workspace, for example by a workspace restore | Add it under another name, then rebind its secrets with `secret bind` using that name in `--from` |
| `binding-missing` or `binding-conflict` | A template references a SecretBinding that is absent, or its record is in conflict | Bind the alias with `secret bind`, or resolve the conflict in Sync; see [Credentials](credentials.md) |
| `invalid-template` | An env placeholder is unknown, or names a field the Resource's endpoint lacks | Fix the template with `env set`, or give the Resource a URI with that field |
| `endpoint-missing` | A rendered Resource has no endpoint on this device | Give it one with `resource add <name> --endpoint <uri>`, or set this device's with `resource override <name> <uri>` |
| `execution-definition-changed` | A reviewed field of the env changed, or the trust format changed in an upgrade | Run `trust preview`, compare the named changes, and enable the exact new preview on this device |
| `approval-required` | The command uses a confirm-each-run secret and no terminal can ask | A human runs `trust grant <token>`; then repeat the same command. With `trust watch` open, `exec` waits for the answer. With [`ctxferry mcp`](credentials.md#answer-in-claude-code-or-codex) set up, the agent asks in its own interface |
| `dialog-unavailable` from the tool `request_approval` | `ctxferry mcp` has not been tested with this harness, or the harness cannot show a form | Approve with `trust watch` or `trust grant <token>` |
| `approval-denied` | Someone declined this command or trust review, at the prompt of `exec` or with `trust deny` in the last two minutes | Do not retry it. To approve it after all, a human runs `trust grant <token>` or `trust enable` |
| `approval-stale` | The request passed with `--request` was already granted or denied | Review the current one with `trust pending` |
| `human-required` | `trust enable`, `trust grant`, `trust deny` or `trust watch`, or a workspace's first `plugin share`, ran inside a coding agent's session | Run it in your own terminal, outside the agent |
| `secret-detected` from `artifact add` or `plugin set` | A file holds a token, a private key, or an env file's credential fields; or a plugin setting value looks like a credential | Remove the secret (or pass `--accept-file <path>` for a checked artifact file); never put secrets in plugin settings |
| `plugin-still-enabled` | `plugin disable` with `--project` or `--tag` would leave the plugin active through a wider scope (everywhere or a tag) | Disable the wider scope and enable only the Projects or tags that need it, or run `plugin mute` on this device |
| `plugin-source-unknown` | `plugin update` ran for a shared plugin whose local directory or SSH source is known only on the device that shared it | Run `plugin update` on the sharing device, then `ctxferry sync` |
| `plugin-changed` | A plugin's source content or sharing state changed after the preview was created | Rerun the command without `--confirm` (or reopen the review in desktop) and check the new preview |
| `conflict` | One or more records have preserved base/local/remote versions | Follow [Resolve a record conflict](recovery.md#resolve-a-record-conflict) |
| `branch-exists` | First initialization found an existing sync branch | Inspect and validate that Workspace; to join it, use a fresh data root rather than overwriting the branch |
| `missing-branch` | Routine sync or join cannot find the configured branch | Verify the repository and branch and restore access; routine sync and join never initialize a missing branch |
| `incomplete` | Remote records or objects are missing, partial, corrupt, or fail validation | Preserve the last confirmed local data; inspect and repair the remote catalog before retrying |
| `unsupported-schema` | This client does not understand the local or remote record schema (for example, a Workspace that has shared a plugin on a pre-plugin build) | Upgrade to a compatible CLI and desktop app; do not force publication that could drop unknown fields |
| `history-rewritten` | The remote head no longer extends confirmed history | Stop automatic publication, preserve local work, and inspect remote history; do not force publication or assume a restore can bypass the ancestry check |
| `store-busy` or `sync-busy` | Another local writer or sync owner is active | Retry, or use explicit `sync` to wait for the existing driver; do not run a second service for the same store |

The [native desktop](desktop.md) shows local evidence on Home. Choose **Sync → Repository → Check remote** to check Git reachability and repository privacy.
Its refresh button does not perform any of the active checks above. When its
snapshot is unavailable, `doctor` is the next local diagnostic.
