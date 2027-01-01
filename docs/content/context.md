---
title: Context documents and the private AGENTS.md overlay
---

English · [简体中文](zh-CN/context.md)

Context documents hold notes, conventions and runbooks that do not belong in
the repository. Overlay documents are your private `AGENTS.md`: personal
working agreements that agents receive at the start of every session, without
committing them to the repository. Documents resolve by scope, read the local
catalog, and work offline without a credential provider.

## Write a document

First [initialize and bind a checkout](getting-started.md). Run these commands
from that checkout, or add `--project <slug-or-uuid>`. `put`, `get` and
`delete` can use an explicit `global`, `tag:<name>` or `device` scope without a Project.

```sh
ctxferry context put workflow --title "Development workflow" \
  --summary "Build and test conventions" --file notes.md
ctxferry context put release --body "Tag from main after CI passes."
ctxferry context put style --scope global --body "Prefer small pull requests."
ctxferry context put dotnet --scope tag:dotnet --file dotnet-conventions.md
ctxferry context put scratch --scope device --body "Only on this laptop."
```

A document is addressed by its name, a lowercase slug unique within its scope.
Its ID also addresses it, so a name cannot be a UUID:

| Scope | Applies to |
| --- | --- |
| `project` (default) | This Project |
| `tag:<name>` | Every Project with that [tag](getting-started.md#describe-the-project) |
| `global` | The Workspace, including directories outside a bound Project |
| `device` | This device, including directories outside a bound Project |

`put` creates the document or replaces its body. A replacement keeps the title
and summary unless you pass them again. `--file -` reads the body from standard
input. Bodies are valid UTF-8 Markdown of at most 1 MiB.

The `device` scope stays on this device and never syncs. The other scopes are
shared. Editing a legacy local-only document preserves its storage. Everything
in a document is agent-visible. Keep secrets in [SecretBindings](credentials.md).

## Read, search and paginate

```sh
ctxferry context show --json
ctxferry context get workflow --json
ctxferry context get style --scope global
ctxferry context search "build test" --json
```

Within a bound Project, `get` looks for the name in device scope, then the
Project, its tags and global scope. Outside a bound Project, specify
`--scope device`, `--scope global` or `--scope tag:<name>`.
`search` matches every word as a literal term
in names, titles, summaries and bodies. Input is limited to 1024 bytes and
results to 100 entries, with a cursor for more.

`show` is the agent landing page. Page 1 reports:

- `project`: ID, slug, summary and tags;
- `environment`: this device, its tags, OS and architecture, the working
  directory, the Git branch, and the env variant that applies with why;
- `topology`: this Project's local checkouts and each link with its local
  path, `not-checked-out` or `not-subscribed`;
- `execution`: the names of the base env entries, and each variant with its
  branch patterns and the Resources and secrets it references;
- `devices`: the Workspace's other devices with their tags, OS and
  architecture, for work this device cannot do;
- indexes of `resources` (name, parent, endpoint on this device, purpose and
  effective SecretBinding aliases, including inherited bindings and any
  confirm-each-run requirement) and
  `documents` (name, scope, title, summary, and whether it is an overlay).

It never includes document bodies. A page is limited to 8192 bytes, including
its envelope. When it reports `truncated: true`, continue the indexes with the
cursor:

```sh
ctxferry context show --cursor <nextCursor> --json
```

On a crowded page, long text is shortened and variants keep only their
names. If they still do not fit, `variantsOmitted` counts the variants left
off, then `envOmitted` the base env names; `ctxferry env list` shows them all.

`--variant <name>` shows another variant as active for one call. After
configuring sync, add `--sync` to `show`, `get` or `search` to wait for a
successful sync before reading.

## Replace or delete safely

```sh
ctxferry context put workflow --if-revision <revision> --file notes.md
ctxferry context delete workflow --if-revision <revision>
```

`--if-revision` is optional. With it, a concurrent change makes the command
fail with `revision-conflict` instead of overwriting the other edit; read the
current version and retry. For tombstones and restoring an earlier shared
version, see [Recovery](recovery.md#delete-or-restore-one-shared-document).

## Import a note

```sh
ctxferry context import ./private-notes.md --scan
ctxferry context import ./private-notes.md --name team-notes --title "Team notes"
```

`--scan` reports credential-like findings by field name and type without
importing. An import rescans the bytes it saves and refuses a file with
findings unless you accept each field with `--accept-field <name>`. The name
defaults to the file name.

## The private AGENTS.md overlay

Mark a document `--overlay` to have agents receive its whole body at the start
of every session, as if it were part of the repository's `AGENTS.md`:

```sh
ctxferry context put t3-workflow --overlay --scope global --file ~/notes/t3-workflow.md
ctxferry context put gitlab-review --overlay --scope tag:gitlab-internal \
  --body "No review bot here: run an independent local review before pushing."
ctxferry context put visual-verify --overlay \
  --body "Verify rendering changes on macOS with computer use."
ctxferry context put subscriptions --overlay --scope device \
  --body "This workstation has no macOS GUI; hand visual checks to the MacBook."
```

Use overlays for personal habits, model and review preferences, and Project
facts you would not commit. Keep longer material as reference documents
without `--overlay`; agents find those by name with `context get`. A
replacement keeps the overlay setting unless you pass it again;
`--overlay=false` makes a document a reference document again.

`ctxferry context inject` prints the overlay for the current directory:

1. overlay documents from global scope, then the Project's tags in sorted
   order, then Project scope and finally device scope. Within a scope, synced
   documents precede legacy local-only documents, each ordered by name.
2. a `## Plugins` block when any [plugins](plugins.md) are active here, in name
   order up to 4,096 characters: each plugin's matching fragments and one line
   per guide (`ctxferry plugin read <plugin>/<guide>`). Plugins that do not fit
   are left out whole with a note naming `ctxferry plugin list`.
3. A short `## CtxFerry` block with the Checkout and branch, devices, env
   variable names after applying the active variant, linked Projects,
   Resources with effective SecretBinding aliases, and reference document names.

Outside a bound Project it prints global and device overlays and plugins
enabled everywhere. With nothing to print its output is empty. It reads the
local catalog, makes no network calls, and fails with `migration-required` when
the catalog needs an upgrade.

The 8 KiB facts block includes credential-free endpoints with inheritance and device overrides, standalone Project aliases and confirm-each-run markers. Agents can use these facts directly.

Managed hooks pass `--auto-sync`. Only devices with `ctxferry sync auto on` request a refresh when the last success was at least 30 seconds ago. After three seconds, or when offline, paused or conflicted, the hook returns local context with a warning to check `ctxferry sync status`.

## Deliver the overlay to agents

CtxFerry never installs a hook without being asked. Choose one of two modes:

- **Instructions (default).** `ctxferry skill bootstrap install` installs the
  `ctxferry` Skill and prints a short managed block that tells agents to run
  `ctxferry context inject` at the start of work in any repository. Add
  `--instructions` to write the block into each agent's user-level instruction
  file, between `<!-- ctxferry:begin -->` and `<!-- ctxferry:end -->` markers.
  Your other text is left as it is.
- **Session hook.** `ctxferry hook install <agent>` has the agent itself run
  `ctxferry context inject --auto-sync` for every session. `--dry-run` shows the exact entry
  or file first, and `ctxferry hook uninstall <agent>` removes it. In a file
  shared with other settings, everything else keeps its value and order.
  `skill bootstrap install --hook` registers the hooks along with the Skill.

`skill bootstrap install` covers Claude Code, Codex and each other agent below
whose configuration directory exists. `--agent <name>` (repeatable) selects
agents instead.

| Agent | Instruction file | Session hook |
| --- | --- | --- |
| `claude-code` | `~/.claude/CLAUDE.md` | `SessionStart` in `~/.claude/settings.json` |
| `codex` | `~/.codex/AGENTS.md` | `SessionStart` in `~/.codex/hooks.json` |
| `pi` | `~/.pi/agent/AGENTS.md` | extension `~/.pi/agent/extensions/ctxferry.ts` |
| `opencode` | `~/.claude/CLAUDE.md`, or `~/.config/opencode/AGENTS.md` if you have one | plugin `~/.config/opencode/plugins/ctxferry.js` |
| `gemini-cli` | `~/.gemini/GEMINI.md`, or the name in `context.fileName` | `SessionStart` in `~/.gemini/settings.json` |
| `copilot-cli` | `~/.copilot/copilot-instructions.md` | `~/.copilot/hooks/ctxferry.json` |
| `cursor` | none; Cursor keeps user rules in its settings | `sessionStart` in `~/.cursor/hooks.json` |

`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `PI_CODING_AGENT_DIR`, `OPENCODE_CONFIG_DIR`,
`XDG_CONFIG_HOME`, `GEMINI_CLI_HOME` and `COPILOT_HOME` move these files. For Codex and Pi, the
block goes in `AGENTS.override.md` when that file is the one they read.

Some agents need more:

- **Codex** skips a new hook until you approve it: run `/hooks` in Codex and
  trust the entry. The entry sets `additionalContextLimit` to 0, because Codex
  otherwise shortens hook output over about 2500 tokens to a preview.
- **Claude Code** replaces hook output over 10,000 characters with a short
  preview. Keep overlays compact and move the rest to reference documents;
  `ctxferry doctor` warns when the current directory's context is too long. A
  long context also says so at both ends, so that an agent that received only a
  part knows to read the rest.
- **Gemini CLI** does not run the hook again after it compresses a session. If
  its `settings.json` has comments, CtxFerry leaves the file alone and prints
  the entry for you to add.
- **OpenCode** downloads its own plugin package the first time it finds a plugin.
- **Cursor** has versions that drop the context a hook returns, so
  `skill bootstrap install --hook` leaves it out unless you pass
  `--agent cursor`. Start a session and check that it sees the context.

Both modes use the same local renderer, so a new worktree of a bound clone gets the
overlay too, with no file written into the repository.
`ctxferry skill bootstrap uninstall` removes the Skill, the managed blocks and
the hooks. `ctxferry doctor` reports which of them this device has.

## Next steps

Continue to [Env, Resources and exec](env-and-resources.md) to run
commands with services and secrets. Use [Private sync](sync.md) when
shared Context should reach another device.
