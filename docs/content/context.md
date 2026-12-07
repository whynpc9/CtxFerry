---
title: Context documents and configuration
---

English · [简体中文](zh-CN/context.md)

Context documents hold notes, conventions and runbooks that do not belong in
the repository. Configuration holds preferences and plain environment
variables. Both resolve by scope, read the local catalog, and work offline
without a credential provider.

## Write a document

First [initialize and bind a checkout](getting-started.md). Run these commands
from that checkout, or add `--project <slug-or-uuid>`. `put`, `get` and
`delete` with `--scope global` or `--scope tag:<name>` need no Project.

```sh
ctxferry context put workflow --title "Development workflow" \
  --summary "Build and test conventions" --file notes.md
ctxferry context put release --body "Tag from main after CI passes."
ctxferry context put style --scope global --body "Prefer small pull requests."
ctxferry context put dotnet --scope tag:dotnet --file dotnet-conventions.md
ctxferry context put scratch --local --body "Only on this laptop."
```

A document is addressed by its name, a lowercase slug unique within its scope.
Its ID also addresses it, so a name cannot be a UUID:

| Scope | Applies to |
| --- | --- |
| `project` (default) | This Project |
| `tag:<name>` | Every Project with that [tag](getting-started.md#describe-the-project) |
| `global` | Every Project in the Workspace |

`put` creates the document or replaces its body. A replacement keeps the title
and summary unless you pass them again. `--file -` reads the body from standard
input. Bodies are valid UTF-8 Markdown of at most 1 MiB.

Documents sync to your other devices; `--local` keeps one on this device.
Everything in a document is agent-visible: there is no hidden disclosure mode.
Keep secrets in [SecretBindings](credentials.md), never in a document.

## Read, search and paginate

```sh
ctxferry context show --json
ctxferry context get workflow --json
ctxferry context get style --scope global
ctxferry context search "build test" --json
```

`get` looks for the name in the Project scope, then the Project's tags, then
global, so a Project document overrides a tag or global document with the same
name. `--scope` reads one scope only. `search` matches every word as a literal
term in names, titles, summaries and bodies; input is limited to 1024 bytes and
results to 100 entries, with a cursor for more.

`show` is the agent landing page. Page 1 reports:

- `project`: ID, slug, summary and tags;
- `environment`: this device, its tags, OS and architecture, the working
  directory, the Git branch, and the active Profile with where it came from;
- `topology`: this Project's local checkouts and each link with its local
  path, `not-checked-out` or `not-subscribed`;
- `preferences`: effective `workflow.*` and `agent.*` values with their scope;
- `profiles`: each Profile with its branch patterns and the Resources and
  secrets it references;
- indexes of `resources` (name, tags, route status, purpose) and `documents`
  (name, scope, title, summary).

It never includes document bodies. A page is limited to 8192 bytes, including
its envelope. When it reports `truncated: true`, continue the indexes with the
cursor:

```sh
ctxferry context show --cursor <nextCursor> --json
```

On a crowded page, long text is shortened and Profiles keep only their names.
If they still do not fit, `profilesOmitted` counts the Profiles left off;
`ctxferry profile list` shows them all.

`--explain` lists every scope that sets each preference, and `--profile <name>`
shows another Profile as active for one call. After configuring sync, add
`--sync` to `show`, `get` or `search` to wait for a successful sync before
reading.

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

## Configuration

Configuration keys resolve through five scopes, a later scope overriding an
earlier one:

**`global` → `tag:<name>` → `project` → `profile:<name>` → `local`**

```sh
ctxferry config set workflow.test "go test ./..."
ctxferry config set agent.review "two reviewers" --scope global
ctxferry config set env.LOG_LEVEL debug --scope profile:dev
ctxferry config set agent.model fast --scope local
ctxferry config set workflow.limits '{"parallel":4}' --json
ctxferry config show --explain
ctxferry config unset agent.model --scope local
```

| Key | Use |
| --- | --- |
| `workflow.*`, `agent.*` | Preferences for people and agents; `context show` lists them. |
| `env.<NAME>` | A plain environment variable that `exec` delivers. |

`--scope` defaults to `project`. Values are strings; with `--json`, a value
that is valid JSON is stored as JSON. A value is at most 16 KiB and one scope's
record at most 64 KiB. Values that look like credentials fail with
`secret-detected`. When two of a Project's tags set a key differently and no
higher scope decides it, `config show` reports `ambiguous-config`.

`config show` reports each effective value with its scope; `--explain` adds the
lower scopes it overrides. Global, tag, Project and Profile configuration sync;
the `local` scope stays on this device. Profiles themselves, their branch
patterns and env templates are described in
[Profiles, Resources and exec](profiles-and-resources.md).

## Next steps

Continue to [Profiles, Resources and exec](profiles-and-resources.md) to run
commands with routed services and secrets. Use [Private sync](sync.md) when
shared Context should reach another device.
