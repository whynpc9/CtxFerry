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
| `--json` | Machine-readable output: one JSON envelope, or a JSONL event stream for `exec` and `trust watch`. |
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
message also goes to standard error. `exec --json` and `trust watch --json` write
events instead of this envelope.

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

## Context and env

### `context`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry context put <name>` | `--body <markdown>`, `--file <path\|->`, `--title <title>`, `--summary <text>`, `--scope <project\|tag:<name>\|global\|device>`, `--overlay`, `--if-revision <revision>` | Create or replace a named document. Use exactly one of `--body` or `--file`. A replacement keeps the title, summary and overlay setting unless passed again. Device-scoped documents stay local. `--overlay` makes a document part of the private AGENTS.md overlay. |
| `ctxferry context inject` | `--auto-sync`, `--format <markdown\|gemini-cli\|copilot-cli\|cursor>`, `--dir <path>` | Print the private AGENTS.md overlay, active plugins and live facts for the current directory as Markdown, for a session hook or agent instructions. `--format` prints the JSON that agent expects from its hook, for the workspace the agent names. Offline by default. With auto-sync enabled, the flag requests a refresh and waits up to three seconds. |
| `ctxferry context show` | `--variant <name>`, `--cursor <cursor>`, `--sync` | The agent landing page within 8 KiB: Project, environment, topology, execution, devices, and Resource and document indexes. |
| `ctxferry context get <name>` | `--scope <scope>`, `--sync` | Read a document in device, Project, tag, then global scope, or in the explicitly selected scope. |
| `ctxferry context search <keywords>` | `--cursor <cursor>`, `--sync` | Search documents with literal keywords, at most 100 results per page. |
| `ctxferry context delete <name>` | `--scope <scope>`, `--if-revision <revision>` | Delete a document. |
| `ctxferry context restore <document-uuid>` | `--from-commit <sha>`, `--if-revision <revision>` | Restore a synchronized deletion from the required ancestor commit. |
| `ctxferry context import <file>` | `--scan`, `--name <name>`, `--title <title>`, `--scope <project\|tag:<name>\|global\|device>`, `--accept-field <field>` (repeatable) | Import a Markdown note after a credential scan. `--scan` only reports findings. |

### `env`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry env set <NAME> <template>` | `--variant <name>`, `--branch <glob>` (repeatable) | Set one entry of the Project's env, or of a variant. `--branch` replaces the variant's branch patterns, and with `--variant` it may be given without a name and template. |
| `ctxferry env unset <NAME...>` | `--variant <name>` | Remove entries. With `--variant` and no names, remove the variant. |
| `ctxferry env list` | `--variant <name>` | Show the base env, each variant, the variant that applies here, the effective env and the auto-exec rules. |
| `ctxferry env auto add <program> [args...]` | | Add an auto-exec rule: with shims enabled, invocations starting with these words get the Project's env without `ctxferry exec`. Put `--` before words that start with `-`. Rules are reviewed by trust. |
| `ctxferry env auto remove <program> [args...]` | | Remove an auto-exec rule. |

See [Env, Resources and exec](env-and-resources.md) for placeholders
and variant resolution.

## Resources, credentials and execution

### `resource`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry resource add <name>` | `--endpoint <uri>`, `--parent <name>`, `--purpose <text>`, `--attr <key=value>` (repeatable), `--local` | Create or update a Resource with one credential-free service URI, or a path under its parent's. |
| `ctxferry resource list` | — | List the Project's Resources. |
| `ctxferry resource inspect <name>` | — | Show the Resource, its parent, merged attributes and its effective endpoint on this device, without connecting. |
| `ctxferry resource override <name> [endpoint]` | `--clear` | Set or clear this device's endpoint for the Resource. |

### `provider` and `secret`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry provider add <name>` | `--provider <infisical\|bitwarden>`, `--method <method>`, `--backend-project <id>`, `--environment <name>` | Add or update a named provider (shared, non-secret settings). |
| `ctxferry provider list` | — | List named providers. |
| `ctxferry provider login <name>` | — | Authenticate a named provider on this Device. |
| `ctxferry secret bind <alias>` | `--from <reference>`, `--resource <name>`, `--purpose <text>`, `--confirm-each-run` | Bind an alias to an exact provider entry, standalone or on a Resource. |
| `ctxferry secret list` | — | List SecretBindings without contacting a provider. |
| `ctxferry secret status [alias]` | `--variant <name>` | Check the secrets the env delivers here, or one alias (`<alias>` or `<resource>:<alias>`), on this Device without returning values. |
| `ctxferry secret import-env <file>` | `--from <reference-without-key>`, `--field <name>` (repeatable), `--resource <name>`, `--set-env`, `--variant <name>`, `--confirm-each-run`, `--recover <field>` (repeatable), `--scan-only` | Create provider entries from env file fields and bind them. |

References are `infisical://<provider>[/<project>/<env>][/<path>]#<key>` and
`bitwarden://<provider>/<item-uuid>`. Secret values and provider sessions are
not synchronized.

### `exec` and `trust`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry exec [--] <program> [args...]` | `--variant <name>`, `--use <k>=<resource>[:<binding>]` (repeatable), `--run`, `--label <name>`, `--capture-output`, `--collect <glob>` (repeatable), `--artifact <k>=<ref>` (repeatable) | Run a program in the current checkout with the Project's env and the variant that applies. Put CtxFerry flags before the program. All arguments after the program go to the child. `--run` records the run; `--capture-output` and `--collect` store its redacted output and matching files as artifacts; `--artifact` exports a pulled artifact's directory as `CTXFERRY_ARTIFACT_<K>`. |
| `ctxferry trust preview` | `--variant <name>` | Show the reviewed definition and what changed since it was enabled on this Device. |
| `ctxferry trust enable` | `--variant <name>`, `--preview <token>` | Enable the exact previewed definition on this Device. Refused inside a coding agent's session. |
| `ctxferry trust pending` | — | List the last day's unanswered commands and trust reviews on this device without granting access. |
| `ctxferry trust grant [token]` | `--ttl <duration>`, `--request <id>` | Human approval for one exact command and directory. A TTL covers any command using the bindings for up to 1h. Omit the token to select and confirm on a terminal. `--request` accepts only the request with that `requestId`. |
| `ctxferry trust deny <token\|preview>` | `--request <id>` | Refuse a pending command or trust review. The same command fails with `approval-denied` for two minutes. |
| `ctxferry trust watch` | `--on-request <command>` | Answer requests with one key as they arrive. While it runs, `exec` and shims wait up to 60 seconds for the answer. With `--json`, stream the requests to another tool. |
| `ctxferry trust log` | — | List this device's approval decisions of the last 30 days and where each came from. |
| `ctxferry mcp` | — | An MCP server that Claude Code or Codex starts, so that the agent can ask for approval of one command in its own interface. See [Credentials](credentials.md#answer-in-claude-code-or-codex) for the setup. |
| `ctxferry shim enable` | `--profile <file>`, `--dry-run` | Create a shim for each program an auto-exec rule names and show the PATH line; `--profile` writes it to a shell profile between markers. |
| `ctxferry shim disable` | `--profile <file>`, `--dry-run` | Remove the shims, and the PATH line from `--profile`. |
| `ctxferry shim status` | | Show the shim directory, whether PATH routes each program through its shim, and the rules it serves. |

Text output streams child output; `--json` emits `start`, `stdout`, `stderr`,
and a final `result` event, which carries `runId`, `artifacts` and `warnings`
with `--run`. Delivered values are replaced with `[REDACTED]` in
forwarded output, but the program can still read, print, encode, or exfiltrate
them. See [Credentials](credentials.md#execution-trust) before enabling trust.

A shim runs the real program found on PATH after the shim directory. When a
rule of the Project bound at the working directory matches, it runs like
`exec`, in the same directory and with the caller's environment minus
credential variables. Otherwise, and inside `exec`, the program runs unchanged.
A failure after a match prints `ctxferry: <code>: <message>` and exits 1;
it never runs the program without its env. See
[ADR 0004](https://github.com/whynpc9/CtxFerry/blob/main/docs/adr/0004-auto-exec-rules-and-shims.md).

## Skills and artifacts

### `skill`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry skill add` | `--local <directory>`, `--git <url-or-path>`, `--ref <commit-or-tag>`, `--subdir <path>`, `--license <identifier>`, `--depends-on <executable>` (repeatable), `--platform <os[/arch]>` (repeatable), `--share <public\|private>` | Snapshot one explicit local directory or pinned Git tree as a Skill package. |
| `ctxferry skill plan [name]` | `--group <group>`, `--target <agents\|claude-code>`, `--symlink` | Preview projected files, collisions, and requirements without writing. Plan one Skill or a named group selection. |
| `ctxferry skill apply <name>` | `--target <agents\|claude-code>`, `--symlink` | Install or resume installation of a pinned Skill at the user level. |
| `ctxferry skill update <name>` | `--ref <commit-or-tag>`, `--license <identifier>`, `--target <agents\|claude-code>`, `--confirm <token>` | Preview an explicit pin change; apply it only with the confirmation from that exact preview. |
| `ctxferry skill rollback <name>` | `--target <agents\|claude-code>`, `--confirm <token>` | Preview or confirm restoration of the previously installed Skill. |
| `ctxferry skill bootstrap install` | `--dry-run`, `--force`, `--instructions`, `--hook`, `--agent <name>` (repeatable) | Install or refresh the built-in CtxFerry Skill in `~/.agents/skills/ctxferry` and link it from `~/.claude/skills/ctxferry`, and print the managed instruction block. `--instructions` writes the block into the agents' user-level instruction files; `--hook` registers their session hooks. Both cover Claude Code, Codex and the other supported agents found here, or the ones `--agent` names. `--force` replaces a `ctxferry` Skill that bootstrap did not install. |
| `ctxferry skill bootstrap uninstall` | `--dry-run`, `--force` | Remove the Skill entries, the managed instruction blocks and the hooks. `--force` also removes a `ctxferry` Skill that bootstrap did not install. |
| `ctxferry hook install\|uninstall <agent>` | `--dry-run` | Add or remove what runs `ctxferry context inject --auto-sync` at session start for `claude-code`, `codex`, `pi`, `opencode`, `gemini-cli`, `copilot-cli` or `cursor`. Codex runs the hook only after you trust it in `/hooks`. |
| `ctxferry skill group set <group> [name...]` | — | Replace a `global`, `project:<project>`, or `capability:<name>` Skill selection. |

`--local` and `--git` identify alternative package sources. Git references must
be a full commit hash or `refs/tags/<release>`. The default Git subdirectory is
the repository root. See [Skills and artifacts](skills-and-artifacts.md) for
projection and confirmation examples.

### `plugin`

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry plugin add <git-url\|directory>` | `--subdir <path>`, `--ref <tag-or-commit>`, `--confirm <token>` | Preview a plugin; store it only with the token from that exact preview. Adding does not enable it. |
| `ctxferry plugin update <name>` | `--ref <tag-or-commit>`, `--confirm <token>` | Preview what a new version changes, or store the previewed one. |
| `ctxferry plugin enable\|disable <name>` | `--project <project>`, `--tag <tag>` | Turn a plugin on or off everywhere, or for one Project or Project tag. Applies to all devices if the plugin is shared. |
| `ctxferry plugin mute\|unmute <name>` | — | Turn a plugin off on this device only, or undo that. |
| `ctxferry plugin set <name> <key>=<value>...` | — | Set a plugin's settings on this device. An empty value clears one. |
| `ctxferry plugin list` | — | List plugins, whether each is active here, and its characters. |
| `ctxferry plugin show <name>` | — | Show a plugin and the text it injects here. |
| `ctxferry plugin read <name>/<guide>` | — | Print a plugin's guide. Works outside a Project. |
| `ctxferry plugin share <name>` | `--confirm <token>` | Preview, then start syncing a plugin and where it is enabled. Update CtxFerry on every device first; a workspace's first share is refused inside an agent's session. |
| `ctxferry plugin remove <name>` | — | Delete a plugin and its settings from this device, and from your other devices if it is shared. |

See [Plugins](plugins.md) for the package format and limits.

### `artifact` and `run`

A `<ref>` is a name (its newest version), `<name>@<id-prefix>` or a full ID.

| Command | Command-specific flags | Purpose |
| --- | --- | --- |
| `ctxferry artifact store set` | `--account <id>`, `--bucket <name>`, `--access-key-id-from <source>`, `--secret-access-key-from <source>`, `--site-bucket <name>`, `--site-url <https-url>`, `--encryption-recipient <age1…>`, `--encryption-identity-from <source>`, `--encrypt-by-default` | Replace the Workspace's Cloudflare R2 store configuration. Sources take the same form as `secret bind --from`. |
| `ctxferry artifact store show` · `check` | — | Show the configuration; probe the bucket and confirm the site refuses anonymous requests. |
| `ctxferry artifact add <path>...` | `--kind <report\|result\|trace\|fixture>`, `--name <name>`, `--summary <text>`, `--run <id>`, `--local`, `--no-wait`, `--encrypt`, `--no-encrypt`, `--include-hidden`, `--accept-file <path>` (repeatable), `--yes` | Capture files and directories as one bundle and upload it; a report is published to the site. Hidden files inside a directory are left out, and credential-like content stops the capture. |
| `ctxferry artifact list` | `--kind`, `--name`, `--run <id>`, `--latest` | List the Project's artifacts, newest first. |
| `ctxferry artifact inspect <ref>` | — | Show an artifact, its run and its files. |
| `ctxferry artifact pull <ref>` | `--to <directory>` | Download, verify and write the bundle into a new directory. |
| `ctxferry artifact open <ref>` | `--local` | Print the report's URL, or render a local copy and print its path. |
| `ctxferry artifact push [<ref>...]` | `--all-local` | Upload queued artifacts now, or the named local ones. |
| `ctxferry artifact delete <ref>` | — | Delete one version and its site pages. |
| `ctxferry artifact prune` | `--kind <kind>` (default `trace`), `--older-than <age>` (default `30d`), `--preview <token>` | Preview, then delete exactly the previewed set. |
| `ctxferry artifact gc` | `--dry-run` | Sync, then delete unreferenced blobs older than 7 days and stale site pages. |
| `ctxferry run list` · `run inspect <id>` | — | List runs recorded by `exec --run`; show one with its artifacts. |
| `ctxferry run note <id>` | `--summary <text>` | Record a run's conclusion. |

Artifact bytes are stored as written: do not add files that contain secrets.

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
| `ctxferry sync auto [on\|off\|status]` | — | Set or inspect automatic sync on this device, service state, last sync and pending count. |
| `ctxferry sync serve` | — | Run the synchronization service in the foreground. |
| `ctxferry sync install-service` | — | Install background synchronization for the current user session. |
| `ctxferry sync uninstall-service` | — | Remove this data directory’s sync service for the current user. |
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
| `ctxferry doctor` | — | Report local Device capabilities, catalog and binding evidence, recorded sync state, optional dependencies, each Resource's endpoint on this device, the agent Skill, instructions and hooks, and active plugins. |

`doctor` works offline and does not initialize or migrate a missing catalog,
probe Resources, or perform live Git or provider authentication. A successful
command does not mean every reported capability is healthy; inspect the
individual checks in [Diagnostics](diagnostics.md).
