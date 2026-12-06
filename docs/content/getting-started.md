---
title: Install and bind your first checkout
---

English · [简体中文](zh-CN/getting-started.md)

This guide creates a usable local workspace with no account, network
connection, desktop application, or credential provider. Git is optional for a
directory binding; it is needed for worktree resolution, remotes and Git
synchronization.

## Install the CLI from source

You need a CtxFerry source checkout and a Go toolchain compatible with the
version in `go.mod` (Go 1.27.4 for this source revision).

From the CtxFerry source directory, run:

```sh
go install ./cmd/ctxferry
ctxferry --help
```

`go install` places `ctxferry` in your Go binary directory. Add that directory
to `PATH` if the second command cannot find it; `go env GOBIN` and
`go env GOPATH` show the relevant Go settings. The help output confirms that
the executable is available.

## Initialize a local Workspace

Run:

```sh
ctxferry init --json
```

A successful result has `ok: true` and `data.workspace`, `data.device`, and
`data.created`. CtxFerry creates one Workspace and one Device identity in its
application data root. Repeating `init` preserves those identities and reports
`created: false`.

Initialization does not contact GitHub or a secret provider. You can continue
using every local workflow before deciding whether to configure sync.

## Bind a checkout to a Project

Change to an existing project directory, then run:

```sh
cd /path/to/your/checkout
ctxferry project bind --slug my-project --summary "What this Project is" --json
ctxferry project list
ctxferry project inspect --json
```

`project bind` binds the current directory, or the path you pass. Replace
`my-project` with a unique lowercase slug, or omit `--slug` to derive one from
the directory name. The result contains `data.project` and `data.binding`,
including the canonical local path. For a Git checkout, the Project records the
checkout's remotes and the subdirectory it occupies in the repository.

- `project list` prints the Project slug and stable UUID.
- `project inspect` prints the Project, its local checkouts, how the current
  directory resolved, Git information when available, links and this Device's
  identity.

The directory may be a Git checkout, a worktree, or a non-Git directory. Binding
writes to the CtxFerry application data root, not to the bound directory.
Repeating the same bind preserves the Project identity.

Commands resolve the Project from the working directory. A directory inside a
bound checkout selects it, and so does any worktree of the same Git clone,
without binding it again. In a monorepo with several Projects, the one with the
longest matching subdirectory wins. To bind a separate clone of the same
Project, run:

```sh
ctxferry project bind /path/to/another-clone --project my-project
```

Outside a checkout, `--project <slug-or-uuid>` selects a Project explicitly.
When it has exactly one checkout on this device, commands use that checkout;
with several, they fail with `ambiguous-checkout` and list the paths. A
directory CtxFerry cannot resolve fails with `project-unbound`, and remote
matches are reported as candidates, never bound automatically.

## Describe the Project

```sh
ctxferry project summary "Public API for the Atlas product"
ctxferry project tag add dotnet backend
ctxferry project link add atlas-web --purpose "Frontend used for end-to-end checks"
ctxferry project remote add git@gitlab.internal:platform/atlas-api.git
```

The summary leads `context show` for agents. Tags select `tag:<name>`
[documents and configuration](context.md). Links name related Projects; each
link reports its local checkout path, `not-checked-out` or `not-subscribed` on
every device. Remotes accept any credential-free Git URL, including self-hosted
servers.

## Choose and protect the data directory

By default, the application data root is:

- Linux and WSL: `$XDG_DATA_HOME/ctxferry`, or `~/.local/share/ctxferry`.
- macOS: `~/Library/Application Support/ctxferry`.
- Windows: `%LOCALAPPDATA%\ctxferry`.

Windows and WSL are separate execution environments and need separate
installations. To isolate a test installation or simulate another device, set
`CTXFERRY_DATA_DIR`:

```sh
CTXFERRY_DATA_DIR=/path/to/isolated-ctxferry ctxferry init --json
CTXFERRY_DATA_DIR=/path/to/isolated-ctxferry ctxferry project list --json
```

Keep the root on a
local filesystem and outside every bound source directory. The active catalog
is `workspaces/default/catalog.sqlite` beneath the root; it uses WAL mode and
is not a file to copy between running devices or place in a sync folder.
Queries do not create a missing store, and a damaged or newer unsupported
catalog is not replaced automatically.

## Use the machine-readable contract

Every command accepts `--json`. Standard output then contains
exactly one object, including for help and failures:

```json
{"schemaVersion":1,"ok":true,"data":{"projects":[]},"error":null}
```

Failures have `ok: false`, `data: null`, and an `error` with a stable `code` and
human-readable `message`; optional `details` add structured evidence.
The message also goes to standard error. Exit code 0 means success, 2 means a
usage error, and 1 means an application or storage error. `exec --json` writes
a JSONL stream instead; see
[Profiles, Resources and exec](profiles-and-resources.md#run-a-command).

## Next steps

- [Follow the coding-agent tutorial](tutorial.md) to connect an agent, private
  Context and a Profile environment on two devices.
- [Write a Context document](context.md) and choose its scope.
- [Check this device with doctor](diagnostics.md) when a binding or path does
  not resolve as expected.
- [Connect private sync](sync.md) only when you are ready to review and publish
  shared plaintext records.
- [Open the native desktop](desktop.md) to inspect this checkout, change its
  configuration or review records waiting to sync.
