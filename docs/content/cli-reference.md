---
title: CLI reference
---

English · [简体中文](zh-CN/cli-reference.md)

This page lists the commands and command-specific flags in the current CLI. Use
the linked guides for complete workflows and safety checks. Run
`ctxferry <command> --help` or `ctxferry help <command>` for the help text of a
particular command.

## Invocation, output, and selection

```sh
ctxferry [global flags] <command> [arguments] [command flags]
```

In the tables below, angle brackets denote required positional arguments and
square brackets denote optional ones. **Repeatable** flags accept multiple
values by repeating the flag. Every command also accepts these global flags:

| Flag | Meaning |
| --- | --- |
| `--json` | Machine-readable output: one JSON envelope, or a JSONL event stream for `exec`. |
| `--project <slug-or-uuid>` | Explicitly select a Project. This does not bind the current directory to that Project. |
| `-h`, `--help` | Print help for the selected command. |

Set `CTXFERRY_DATA_DIR` to use an application data root other than the
platform default. With `--json`, standard output contains exactly one envelope,
including for help and failures:

```json
{"schemaVersion":1,"ok":true,"data":{},"error":null}
```

A failure has `ok: false`, `data: null`, and an `error` containing a stable
`code`, a human-readable `message`, and optional structured `details`; the
message also goes to standard error. `exec --json` writes execution events
instead of this envelope.

The general exit codes are 0 for success, 1 for an application, storage, or
execution control-plane error, and 2 for a usage error. After the program
starts, `exec` returns the child process's exit code.

Commands that act on a Project resolve it from the working directory: a bound
checkout, or any worktree of a bound Git clone. With `--project`, a Project
that has one checkout on this device uses it.

## Workspace and Projects

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry init` | — | Create or reuse the local Workspace and Device identity without logging in. |
| `ctxferry project bind [path]` | `--slug <slug>`, `--summary <text>` | Bind a directory (default: the current one) to a new Project, or to the one `--project` selects. Records the checkout's Git remotes. |
| `ctxferry project list` | `--all` | List subscribed local Projects; `--all` also includes unsubscribed Projects. |
| `ctxferry project inspect [slug-or-uuid]` | — | Inspect a Project, its checkouts on this device, and its links. |
| `ctxferry project summary <text>` | — | Replace the Project summary. |
| `ctxferry project remote add <url>` | — | Add a credential-free Git remote. |
| `ctxferry project tag add\|remove <tag...>` | — | Add or remove Project tags, which select `tag:<name>` scopes. |
| `ctxferry project link add <project>` | `--purpose <text>` | Link a related Project. |
| `ctxferry project link remove <project>` | — | Remove a link. |
| `ctxferry project subscribe <project>` | — | Subscribe this Device to a Project. |
| `ctxferry project unsubscribe <project>` | — | Remove this Device's Project subscription without deleting the shared Project. |
| `ctxferry device list` | — | List the Workspace's devices with their OS, architecture and tags. |
| `ctxferry device tag add\|remove <tag...>` | — | Add or remove this device's capability tags. OS and architecture tags are implicit. |

## Context and configuration

### `context`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry context put <name>` | `--body <markdown>`, `--file <path\|->`, `--title <title>`, `--summary <text>`, `--scope <project\|tag:<name>\|global>`, `--local`, `--if-revision <revision>` | Create or replace a named document. Use exactly one of `--body` or `--file`. A replacement keeps the title and summary unless passed again. `--local` keeps it on this device. |
| `ctxferry context show` | `--profile <name>`, `--cursor <cursor>`, `--explain`, `--sync` | The agent landing page within 8 KiB: Project, environment, topology, preferences, Profiles, and Resource and document indexes. |
| `ctxferry context get <name>` | `--scope <scope>`, `--sync` | Read a document: project scope, then the Project's tags, then global. |
| `ctxferry context search <keywords>` | `--cursor <cursor>`, `--sync` | Search documents with literal keywords, at most 100 results per page. |
| `ctxferry context delete <name>` | `--scope <scope>`, `--if-revision <revision>` | Delete a document. |
| `ctxferry context restore <document-uuid>` | `--from-commit <sha>`, `--if-revision <revision>` | Restore a synchronized deletion from the required ancestor commit. |
| `ctxferry context import <file>` | `--scan`, `--name <name>`, `--title <title>`, `--scope <scope>`, `--local`, `--accept-field <field>` (repeatable) | Import a Markdown note after a credential scan. `--scan` only reports findings. |

### `config`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry config set <key> <value>` | `--scope <global\|tag:<name>\|project\|profile:<name>\|local>` | Set `workflow.*`, `agent.*` or `env.<NAME>` at one scope (default `project`). With the global `--json`, a valid JSON value is stored as JSON. |
| `ctxferry config unset <key>` | `--scope <scope>` | Remove one key from one scope. |
| `ctxferry config show` | `--profile <name>`, `--explain` | Show effective values and their scopes; `--explain` adds the scopes each overrides. |

### `profile`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry profile create <name>` | — | Create a Project Profile. |
| `ctxferry profile list` | — | List Profiles and the active one. |
| `ctxferry profile select <name>` | — | Select a Profile for the current checkout. |
| `ctxferry profile clear` | — | Clear the current checkout's Profile selection. |
| `ctxferry profile env set <NAME> <template>` | `--profile <name>` | Set one env template. Without `--profile`, edits the active Profile, creating `default` when the Project has none. |
| `ctxferry profile env unset <NAME...>` | `--profile <name>` | Remove env entries. |
| `ctxferry profile branch set [pattern...]` | `--profile <name>` | Replace the branch patterns; none clears them. |

See [Profiles, Resources and exec](profiles-and-resources.md) for placeholders
and Profile resolution.

## Resources, credentials and execution

### `resource`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry resource add <name>` | `--endpoint <uri>` (repeatable), `--parent <name>`, `--purpose <text>`, `--tag <tag>` (repeatable), `--requires-tag <tag>` (repeatable), `--attr <key=value>` (repeatable), `--local` | Create or update a Resource. |
| `ctxferry resource list` | `--tag <tag>` | List the Project's Resources. |
| `ctxferry resource inspect <name>` | — | Show the Resource, its parent, merged attributes, this device's route and probe history, without connecting. |
| `ctxferry resource route <name> [endpoint]` | `--proxy <host:port>`, `--clear` | Set or clear this device's endpoint and proxy. |
| `ctxferry resource check <name>` | — | Open one TCP connection to the resolved endpoint and record an Observation. |

### `provider` and `secret`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry provider add <name>` | `--provider <infisical\|bitwarden>`, `--method <method>`, `--backend-project <id>`, `--environment <name>` | Add or update a named provider (shared, non-secret settings). |
| `ctxferry provider list` | — | List named providers. |
| `ctxferry provider login <name>` | — | Authenticate a named provider on this Device. |
| `ctxferry secret bind <alias>` | `--from <reference>`, `--resource <name>`, `--purpose <text>`, `--confirm-each-run` | Bind an alias to an exact provider entry, standalone or on a Resource. |
| `ctxferry secret list` | — | List SecretBindings without contacting a provider. |
| `ctxferry secret status [alias]` | `--profile <name>` | Check the active Profile's secrets, or one alias (`<alias>` or `<resource>:<alias>`), on this Device without returning values. |
| `ctxferry secret import-env <file>` | `--from <reference-without-key>`, `--field <name>` (repeatable), `--resource <name>`, `--set-env`, `--confirm-each-run`, `--recover <field>` (repeatable), `--scan-only` | Create provider entries from env file fields and bind them. |

References are `infisical://<provider>[/<project>/<env>][/<path>]#<key>` and
`bitwarden://<provider>/<item-uuid>`. Secret values and provider sessions are
not synchronized.

### `exec` and `trust`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry exec -- <program> [args...]` | `--profile <name>`, `--use <k>=<resource>[:<binding>]` (repeatable) | Run a program in the current checkout with the Profile's environment. Arguments after `--` are an array, never a shell string. |
| `ctxferry trust preview` | `--profile <name>` | Show the reviewed definition and what changed since it was enabled on this Device. |
| `ctxferry trust enable` | `--profile <name>`, `--preview <token>` | Enable the exact previewed definition on this Device. |
| `ctxferry trust grant <token>` | `--ttl <duration>` | Approve a confirm-each-run request: one run, or identical runs for up to 1h. |

Text output streams child output; `--json` emits `start`, `stdout`, `stderr`,
and a final `result` event. Delivered values are replaced with `[REDACTED]` in
forwarded output, but the program can still read, print, encode, or exfiltrate
them. See [Credentials](credentials.md#execution-trust) before enabling trust.

## Skills and artifacts

### `skill`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry skill add` | `--local <directory>`, `--git <url-or-path>`, `--ref <commit-or-tag>`, `--subdir <path>`, `--license <identifier>`, `--depends-on <executable>` (repeatable), `--platform <os[/arch]>` (repeatable), `--share <public\|private>` | Snapshot one explicit local directory or pinned Git tree as a Skill package. |
| `ctxferry skill plan [name]` | `--group <group>`, `--target <codex\|claude-code>`, `--symlink` | Preview projected files, collisions, and requirements without writing. Plan one Skill or a named group selection. |
| `ctxferry skill apply <name>` | `--target <codex\|claude-code>`, `--symlink` | Install or resume installation of a pinned Skill at the user level. |
| `ctxferry skill update <name>` | `--ref <commit-or-tag>`, `--license <identifier>`, `--target <codex\|claude-code>`, `--confirm <token>` | Preview an explicit pin change; apply it only with the confirmation from that exact preview. |
| `ctxferry skill rollback <name>` | `--target <codex\|claude-code>`, `--confirm <token>` | Preview or confirm restoration of the previously installed Skill. |
| `ctxferry skill bootstrap install` | `--dry-run`, `--force` | Install or refresh the built-in CtxFerry Skill in `~/.agents/skills/ctxferry` and link it from `~/.claude/skills/ctxferry`. `--force` replaces a `ctxferry` Skill that bootstrap did not install. |
| `ctxferry skill bootstrap uninstall` | `--dry-run`, `--force` | Remove both bootstrap entries. `--force` also removes a `ctxferry` Skill that bootstrap did not install. |
| `ctxferry skill group set <group> [name...]` | — | Replace a `global`, `project:<project>`, or `capability:<name>` Skill selection. |

`--local` and `--git` identify alternative package sources. Git references must
be a full commit hash or `refs/tags/<release>`. The default Git subdirectory is
the repository root. See [Skills and artifacts](skills-and-artifacts.md) for
projection and confirmation examples.

### `artifact`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry artifact add <file>` | `--run <uuid>`, `--command <argv-element>` (repeatable), `--source-revision <revision>`, `--diff-id <id>`, `--dirty=<true\|false>`, `--exit-code <code>`, `--profile <name\|none>`, `--input <identity>` (repeatable), `--tool <tool-and-version>` (repeatable), `--completed <scope>` (repeatable), `--uncompleted <scope>` (repeatable), `--summary <text>`, `--sensitivity <public\|internal\|sensitive>`, `--type <media-type>` | Register one file for a new run or an existing run, including its provenance and payload metadata. |
| `ctxferry artifact list` | `--run <uuid>` | List artifacts for the Project, optionally restricted to one run. |
| `ctxferry artifact inspect <artifact-uuid>` | — | Show the artifact manifest. |
| `ctxferry artifact fetch <artifact-uuid>` | `-o <path>`, `--output <path>` | Verify the payload and copy it to a new destination file. The output flag is required. |
| `ctxferry artifact share <artifact-uuid>` | `--mode <automatic\|explicit\|metadata>`, `--preview <id>` | Preview an artifact publication, or approve the inspected preview ID. The default mode is `automatic`. |

Artifact sharing is explicit even when the containing Project is shared. Inspect
the original payload before approving publication; sensitivity labels do not
remove secrets automatically.

## Synchronization and recovery

### `sync` and `join`

Sync publishes eligible shared records in plaintext to a dedicated private Git
repository. Review [Private sync](sync.md) before the first publication.

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry sync` | — | Run one bounded foreground synchronization round. |
| `ctxferry sync enable` | `--remote <url>`, `--branch <name>` | Verify Git access, repository identity, and private GitHub visibility without uploading. The default branch is `ctxferry-v1`. |
| `ctxferry sync preview` | — | List the exact plaintext files, sizes, and hashes proposed for the first upload and return a preview ID. |
| `ctxferry sync init` | `--preview <id>` | Create the sync branch from the required current preview using an expected-absent lease; never overwrite an existing branch. |
| `ctxferry sync status` | — | Read the last observed sync state, pending records, conflicts, and confirmed head without contacting the remote. |
| `ctxferry sync check` | — | Recheck configured Git reachability and authenticated GitHub privacy without publishing. |
| `ctxferry sync conflicts <record-uuid>` | — | Show the preserved versions and details of one record conflict. |
| `ctxferry sync resolve <record-uuid>` | `--if-conflict <id>`, `--take <local\|remote>`, `--file <path>` | Resolve a conflict using the required conflict ID and either an explicit side or strict replacement JSON with an inline body. |
| `ctxferry sync serve` | — | Run the synchronization service in the foreground. |
| `ctxferry sync install-service` | — | Install background synchronization for the current user session. |
| `ctxferry join <git-remote>` | `--branch <name>`, `--subscribe <slug-or-uuid>` (repeatable), `--all-projects` | Join an existing Workspace from its sync branch with a new local Device identity. The default branch is `ctxferry-v1`; subscribe to selected Projects, all Projects, or none by default. |

### `workspace`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry workspace backup` | `--to <directory>`, `--include-local-only` | Save a plaintext catalog snapshot and confirmed Git history in a new backup directory; optionally include local-only content and Device settings. |
| `ctxferry workspace recover-local` | `--from <directory>` | Recover the saved Device into a new application data directory. |
| `ctxferry workspace restore` | `--from <directory>`, `--if-head <commit>`, `--new-epoch` | Publish an older Workspace snapshot under a new epoch at the required current published Git head. |

Backups can contain sensitive plaintext. Local recovery and shared restoration
are different operations; see [Recovery](recovery.md) before restoring shared
history.

## Diagnostics

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry doctor` | — | Report local Device capabilities, catalog and binding evidence, recorded sync state, optional dependencies, and Resource observations. |

`doctor` works offline and does not initialize or migrate a missing catalog,
probe Resources, or perform live Git or provider authentication. A successful
command does not mean every reported capability is healthy; inspect the
individual checks in [Diagnostics](diagnostics.md).
