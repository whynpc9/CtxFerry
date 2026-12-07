# CtxFerry

[English](README.md) · [简体中文](README.zh-CN.md)

CtxFerry carries the development context that does not live in Git between your devices: Project topology, notes, preferences, service endpoints and references to secrets in your vault. It delivers that context to agents through `context show` and to programs through `exec`, which renders a Profile's environment with routed endpoints and redacted secrets. It works offline, needs no login, and never stores a secret value.

[User guides](docs/content/index.md) · [Developer documentation](docs/README.md)

```sh
go build -o ctxferry ./cmd/ctxferry
ctxferry init
ctxferry project bind . --summary "Public API service"
ctxferry context show
ctxferry exec -- go test ./...
```

## Data and output

Set `CTXFERRY_DATA_DIR` to isolate an installation. Defaults are `$XDG_DATA_HOME/ctxferry` (or `~/.local/share/ctxferry`) on Linux/WSL, `~/Library/Application Support/ctxferry` on macOS, and `%LOCALAPPDATA%\ctxferry` on Windows. Windows and WSL have separate installations. Keep the root outside bound directories and on a local filesystem: it contains an active WAL-mode SQLite database, not a shareable sync folder.

Each application root holds one Workspace and one Device at `workspaces/default/catalog.sqlite`. UUIDs are stable across restarts. Unsupported newer schemas and damaged databases fail without replacement.

Every command accepts `--json` and then emits one envelope, including for failures and help:

```json
{"schemaVersion":1,"ok":true,"data":{"projects":[]},"error":null}
```

Failures return `ok:false`, `data:null` and an error with `code` and `message`; the message also goes to stderr. Exit codes are 0 for success, 2 for usage errors and 1 for application errors. `exec --json` writes a JSONL event stream instead. Text output is for humans; JSON field names and the schema version are the scripting contract.

Run `ctxferry doctor` to inspect this device. Each check has its own status and evidence, and the report works offline.

The CLI parses and renders; `internal/app` owns operations and validation, and `internal/store` owns persistence. Run `go test -count=1 ./...` and `go vet ./...`. The `internal/testcli` harness drives the real binary with isolated data and home directories.

## Native desktop

Run the MyGo native desktop from its own Go module:

```sh
cd cmd/ctxferry-desktop
go run .
```

Home, Projects, Catalog and Sync open the same local workspace as the CLI. Projects shows a Checkout's effective Configuration by scope, its Context documents and its Profile. Catalog holds Resources and their routes, credential bindings, Skills and run artifacts. Sync shows the repository, queue and backup scope. See the [illustrated desktop guide](docs/content/desktop.md).

## Projects and topology

`project bind [path]` binds a directory (the current one by default) to a Project, creating the Project when the directory is new. A Project records a `summary`, its Git `remotes`, the `subdir` it occupies inside the repository, `tags` and `links` to related Projects. Binding a Git checkout adds its remotes. Any credential-free remote normalizes, including self-hosted GitLab and SSH remotes on non-standard ports.

```sh
ctxferry project bind . --slug api --summary "Public API service"
ctxferry project tag add dotnet gitlab-internal
ctxferry project link add web --purpose "Frontend for end-to-end checks"
ctxferry project remote add git@gitlab.internal:platform/api.git
ctxferry project inspect
```

Commands resolve the Project from the working directory: a path inside a bound checkout, or another worktree of the same clone, selects it, and in a monorepo the longest matching `subdir` wins. `--project <slug-or-uuid>` selects a Project explicitly; when that Project has exactly one checkout on this device, commands use it. Otherwise they fail with `ambiguous-checkout` and list the bound paths. Each `(remote, subdir)` pair belongs to one Project.

`project inspect` and `context show` report each link as `bound` (with its local paths), `not-checked-out` or `not-subscribed`. Links never block sync.

## Context and configuration

Context documents are Markdown addressed by name within a scope: `project` (the default), `tag:<name>` (every Project with the tag) or `global`. `context get` reads the project document first, then tag, then global. Everything in a document is agent-visible; keep secrets in SecretBindings.

```sh
ctxferry context put runbook --title "Release runbook" --file runbook.md
ctxferry context put style --scope global --body "Prefer small pull requests."
ctxferry context put scratch --local --body "Device-only note"
ctxferry context get runbook
ctxferry context search "release"
ctxferry context import ./notes.md --scan
```

`context show` is the agent landing page. Within 8 KiB it reports the Project, this device and its tags, the current branch and active Profile, topology, effective preferences, the Profiles, and paginated indexes of Resources and documents. `--explain` lists every scope that sets each preference. See the [context guide](docs/content/context.md).

Configuration resolves `global` → `tag:<name>` → `project` → `profile:<name>` → `local`; a later scope overrides an earlier one, and `local` stays on this device. Keys are `workflow.*` and `agent.*` preferences and `env.<NAME>` variables, which `exec` delivers.

```sh
ctxferry config set workflow.test "go test ./..."
ctxferry config set agent.model fast --scope local
ctxferry config set env.LOG_LEVEL debug --scope profile:dev
ctxferry config show --explain
```

Values are strings unless `--json` is set and the value is valid JSON. Values that look like credentials are refused. Two tags that set a key differently with nothing above them report `ambiguous-config`.

## Resources

A Resource is a service the Project uses. Endpoints are typed URIs: `tcp://host:port`, `local-tcp://127.0.0.1:port` for a per-device loopback default, credential-free `http(s)://` URLs, `unix://` sockets and checkout-relative `file://` paths. Attributes carry non-secret settings such as a database name. A child Resource (`--parent`) inherits its parent's endpoints, route, required tags and attributes, so one tunnel on a server serves every database on it.

```sh
ctxferry resource add pg --endpoint tcp://db.internal:5432 --requires-tag corp-vpn
ctxferry resource add app-db --parent pg --attr database=app --purpose "Application data"
ctxferry device tag add corp-vpn
ctxferry resource route pg tcp://127.0.0.1:15432
ctxferry resource inspect app-db
ctxferry resource check app-db
```

`--requires-tag` limits a Resource to devices with every listed tag. Devices carry implicit OS and architecture tags (`linux`, `darwin/arm64`, …) plus the ones you add; elsewhere the route reports `device-tag-missing`. `resource route` sets this device's endpoint or proxy and never syncs. Resources sync unless added with `--local`. Only `resource check` opens a connection; it records reachability and never gates `exec`.

## Providers and secrets

Configure each vault connection once as a named provider, then bind aliases to entries with a compact `--from` reference. A binding on a Resource (`--resource`) is referenced as `<resource>:<alias>`; one without is a standalone credential, such as an API key.

```sh
ctxferry provider add team --provider infisical --method universal-auth \
  --backend-project <infisical-project-id> --environment dev
ctxferry provider login team
ctxferry secret bind password --from infisical://team/db#DB_PASSWORD --resource app-db
ctxferry secret bind admin --from infisical://team/db#DB_ADMIN --resource pg --confirm-each-run
ctxferry secret bind openai --from infisical://team/agents#OPENAI_API_KEY
ctxferry secret bind deploy --from bitwarden://vault/<item-uuid>
ctxferry secret list
ctxferry secret status
```

An Infisical reference is `infisical://<provider>[/<project>/<env>][/<path>]#<key>`; the project and environment come from the provider when it sets them. A Bitwarden reference is `bitwarden://<provider>/<item-uuid>`. A child Resource without its own binding of an alias inherits its parent's. `secret status` checks authentication and entry retrievability for the active Profile's secrets, or one alias, without revealing values; unknown facts are `null`.

`secret import-env <file> --from <uri-without-key>` creates provider entries for the selected fields of an env file and binds each one; `--set-env` also maps the fields in the active Profile's env. `--scan-only` lists field names without importing. A failed batch lists the fields it already created; `--recover <field>` verifies an existing entry against the file and binds it.

### Infisical US Cloud

- **Personal** (`--method personal`). Sign in interactively with `infisical login` before running `ctxferry provider login <name>` for a provider added with `--method personal`. Name the provider after the Infisical CLI profile, or `default` to adopt its current profile. The adapter uses the existing CLI session to obtain an access token. Re-run CtxFerry login when the token expires.
- **Machine identity** (`--method universal-auth`). Supply `INFISICAL_CLIENT_ID` and `INFISICAL_CLIENT_SECRET` through your existing protected launcher. Set `CTXFERRY_INFISICAL_PROFILE` to the provider name, then run `ctxferry provider login <name>`. This flow needs network access and works without a browser or a terminal.

Both login methods store the access token in the OS credential store (Secret Service, Keychain or Credential Manager). Login reports `credential-storage-unavailable` if the store is inaccessible. On a headless host without a keyring, a protected launcher can instead supply a current machine token as `CTXFERRY_INFISICAL_ACCESS_TOKEN` for `secret status` and `exec`. Set `CTXFERRY_INFISICAL_WORKSPACE_ID`, `CTXFERRY_INFISICAL_DEVICE_ID` and `CTXFERRY_INFISICAL_PROFILE` to the exact local workspace, device and provider name. Find the workspace and device IDs with `ctxferry init --json`. The matching token is used for that invocation and remains under the launcher's control. Without either source, `secret status` and `exec` report `authentication-required`. These variables are never passed to the child.

Session checks and reads require a connection. Both methods report token expiry, and Infisical can revoke or restrict access before that time. Reads use the stable secret ID when specified. A named read requires the explicit Infisical project ID, environment slug, folder and exact shared key. The adapter disables imported secrets and reference expansion. The adapter reports no offline read, native execution or file delivery capability. Catalog sync works independently of provider login.

### Bitwarden Password Manager

Install the official `bw` executable on PATH. Sign in and unlock with Bitwarden
on this device, and supply the resulting `BW_SESSION` through your protected
environment. Add the provider with `--provider bitwarden --method personal` and bind
`--from bitwarden://<provider>/<item-uuid>`. The binding resolves the password of that exact login item.
Copy its UUID from Bitwarden. Missing, denied, or passwordless items return
`secret-unavailable`.
[Bitwarden CLI documentation](https://bitwarden.com/help/cli/)

Name the provider `default`, or set `CTXFERRY_BITWARDEN_PROFILE` to the
provider name you are using. If you use a separate Bitwarden CLI account
directory, set `BITWARDENCLI_APPDATA_DIR` to the same absolute path for unlock
and CtxFerry commands. To adopt the key into this device's OS credential store,
run:

```sh
ctxferry provider login default
```

For headless use, a protected launcher can supply `BW_SESSION` for
`secret status` and `exec`. It must also set
`CTXFERRY_BITWARDEN_WORKSPACE_ID`, `CTXFERRY_BITWARDEN_DEVICE_ID`, and
`CTXFERRY_BITWARDEN_PROFILE` to the exact local IDs and provider name.
Get the IDs from `ctxferry init --json`. This path works without an OS
keyring. The launcher must establish a valid unlock session independently.
Bitwarden's personal API key can sign in headlessly, while vault decryption
normally requires a separate unlock. Without a usable key, a logged-in vault
reports `authentication-required` with an unlock diagnostic.
[Bitwarden API key authentication](https://bitwarden.com/help/personal-api-key/)

`secret status` reports `loggedIn`, `unlocked`, and `sessionValidity` separately.
Validity reflects the selected local `bw` cache and scoped key. Bitwarden
invalidates keys on lock or logout. CtxFerry reports no timed expiry. A valid
key permits offline reads of previously synced items from the local vault.
Freshness, current server-side access, and availability of a particular item
remain separate. Sign-in and fetching updates require a connection.
[Bitwarden offline behavior](https://bitwarden.com/help/using-bitwarden-offline/)

## Profiles and exec

A Profile is a named execution environment: branch patterns and env templates. Templates interpolate Resource routes and attributes and SecretBindings exactly once:

```sh
ctxferry profile create dev
ctxferry profile branch set main "feature/*" --profile dev
ctxferry profile env set DATABASE_URL \
  'postgres://app:{{secret.app-db:password}}@{{res.app-db.endpoint}}/{{res.app-db.attr.database}}' --profile dev
ctxferry profile env set OPENAI_API_KEY '{{secret.openai}}' --profile dev
ctxferry profile select dev
ctxferry exec -- dotnet test
ctxferry exec --json --use src=mysql-fixture:app -- ./migrate
```

The effective Profile is `--profile`, else the checkout's selection, else the unique Profile whose branch pattern matches the current branch, else the Profile named `default`. Several matching patterns fail with `ambiguous-profile`.

Placeholders are `{{res.<name>.endpoint|host|port|url|attr.<key>}}`, `{{secret.<alias>}}`, `{{secret.<resource>:<alias>}}` and `{{use.<k>.…}}`. They are validated when written. Resolved values are never parsed again, never reach a shell and never read the caller's environment. `--use k=<resource>[:<binding>]` attaches another Resource for one invocation as `CTXFERRY_USE_<K>_ENDPOINT`, `_HOST`, `_PORT`, `_URL`, `_ATTR_<KEY>` and, with a binding, `_SECRET`.

The child receives a neutral base environment (`PATH`, `HOME`, temporary directories, locale and terminal variables), the effective `env.*` values and the rendered Profile env. Arguments are an array, never a shell string. Every secret value, and every rendered variable that contains one, is replaced with `[REDACTED]` in forwarded output and cleared from memory afterwards. The program can still read, print or exfiltrate what it receives: redaction is not isolation.

`exec` needs a resolved route for each Resource it renders (`route-missing`, `route-ambiguous` or `device-tag-missing` otherwise), a provider login on this device (`authentication-required`) and execution trust.

## Execution trust

Each device decides for itself which Profiles may deliver secrets in which repository. Trust is keyed by device, Profile and repository: every worktree of one clone shares it, and another clone needs its own approval. The reviewed definition covers the Profile's env templates, effective `env.*` values, the Project subdirectory and every SecretBinding the Profile can deliver with its provider and locator.

```sh
ctxferry trust preview --profile dev
ctxferry trust enable --profile dev --preview <token>
```

A synchronized change to any reviewed field stops secret delivery with `execution-definition-changed` until this device previews and enables it again. A binding marked `--confirm-each-run` is never covered by trust alone. On an interactive terminal `exec` shows the command, Resource and locator and asks `[y/N]`. Elsewhere it fails with `approval-required` and a token for a human:

```sh
ctxferry trust grant <token>            # one run
ctxferry trust grant <token> --ttl 30m  # identical runs for 30 minutes (at most 1h)
```

Trust records and grants stay on this device and are never synchronized or backed up.

## Sync

`sync enable --remote <private-repo>`, `sync preview` and `sync init --preview <id>` publish the Workspace to a private Git repository; `join <remote>` adds another device. Shared records, document bodies, Profiles and SecretBinding references sync in plaintext; checkouts, routes, local configuration, provider sessions and trust never leave the device. See the [private sync guide](docs/content/sync.md).

## Artifacts and Skills

### Local artifacts

Register one explicit file for a new run, or append another artifact to an
existing run using its UUID. Supply provenance from the original execution.
Use `none` for an unused Profile and `unknown` for an unavailable source
revision. Repeat `--command` in argv order, and repeat `--tool`, `--input`,
`--completed` and `--uncompleted` as needed. For dirty source, `--diff-id`
can reference a diff you already have.

```sh
ctxferry artifact add report.json --project api --type application/json \
  --sensitivity internal --source-revision "$revision" --dirty=false \
  --profile development --tool 'go@1.27.4' --command go --command test \
  --command=./... --exit-code 0 --summary 'Unit tests passed' --completed unit \
  --json
ctxferry artifact add summary.txt --project api --run <run-uuid> \
  --type text/plain --sensitivity internal
ctxferry artifact list --project api --run <run-uuid>
ctxferry artifact inspect <artifact-uuid> --project api --json
ctxferry artifact fetch <artifact-uuid> --project api --output retrieved.json
```

Each manifest and its run provenance are immutable. Payloads are stored once per
SHA-256 in the workspace's local artifact cache. Fetch verifies the cached bytes
before publishing a new file. All sensitivity classes (`public`, `internal`,
`sensitive`) are local-only in this release. The local cache admits up to 1 GiB
of unique payload bytes by default. Set `CTXFERRY_ARTIFACT_CACHE_BYTES` to a
positive byte count to adjust the limit. At capacity, new content is rejected
and existing registrations remain retrievable.

### Skills

After `ctxferry init`, import one directory with a `SKILL.md` whose YAML front
matter declares its `name`. The name becomes the install directory name.

```sh
ctxferry skill add --local ./skills/example
ctxferry skill add --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example
ctxferry skill plan example --target codex --json
ctxferry skill apply example --target codex
ctxferry skill plan another-example --target claude-code --symlink
ctxferry skill apply another-example --target claude-code --symlink
```

Git imports accept a full commit hash or a tag under `refs/tags/`. A tag records
both its name and resolved commit. Local imports capture a content digest and
retain a snapshot independent of subsequent source edits. Use `--license` to
override the front-matter license. Unknown licenses appear as `NOASSERTION`.
Use repeatable `--platform <os[/arch]>` and `--depends-on <executable>` to declare
requirements. Executable metadata is captured in the manifest and honored on
Unix. Import and install do not execute Skill scripts.

Codex uses `~/.agents/skills`. Claude Code uses `~/.claude/skills`, or
`$CLAUDE_CONFIG_DIR/skills` when configured. Copy is the default. `--symlink`
links to the verified local package and requires OS permission to create links.
The plan reports intended writes and blocking issues without changing the
target or local state. A blocked plan is a successful query and reports
`status: "blocked"`. Apply refuses unowned targets or externally edited
installs. If apply is interrupted, run the same command to resume a verified
staged install. Installed files, local package caches, receipts and recovery
records stay on their device.

To share a Skill, explicitly approve a pin and put its name in a group:

```sh
ctxferry skill add --share public --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example
ctxferry skill add --share private --local ./skills/private-example
ctxferry skill group set global another-example
ctxferry skill group set project:my-project private-example
ctxferry skill group set capability:review another-example private-example
ctxferry sync
```

`group set` replaces the named group's selection. Pass no Skill names to clear
it. A group can only contain shared pins. Project groups can be planned on
devices subscribed to their Project. Select capability groups explicitly on each
device. For example, after joining the same workspace:

```sh
ctxferry skill plan --group capability:review --target codex --json
ctxferry skill apply another-example --target codex
```

A group plan lists the local projection for each member. Review it and apply each
Skill you want to install. Public Skills fetch from the approved HTTPS source at
the recorded commit and verify the file manifest. Private Skills distribute up
to 1 MiB of selected files through the workspace's private sync store and can
be installed offline after sync. Review those files before sharing. Concurrent
pin edits require an explicit choice with `sync conflicts` and `sync resolve`.
A change to the shared pin leaves existing installations in place until you
preview and confirm a local update. For a shared install, run `skill update`
with the target to preview the approved pin. Use `skill add --share` to approve
a different shared pin.

For an installed Skill, preview an update before applying it. A local update
reads the recorded source directory. A Git update requires a full commit hash
or tag and displays the exact resolved commit.

```sh
ctxferry skill update example --target codex
ctxferry skill update example --target codex --confirm <confirmation-from-preview>
ctxferry skill rollback example --target codex
ctxferry skill rollback example --target codex --confirm <confirmation-from-preview>
```

Repeat the same flags with the confirmation. For Git updates include the same
`--ref` both times. The confirmation covers the exact pins, installed entry,
and file additions, removals, content digests and executable bits in the
preview. If the source changes in the meantime, preview again. Updates and
rollbacks retain the target's copy or symlink mode and operate on that target's
local receipt. A target with external edits or unowned files is blocked and
left intact. Neither command executes Skill scripts.

The previous complete version remains available offline for rollback. If a
replacement is interrupted, rerun `skill apply` with the target and its
installed mode to restore the last committed version. The recovery staging
directory and local version cache retain displaced data.

### Global agent entry

Install the built-in `ctxferry` Skill at user level, the same way
`npx skills add -g` installs a Skill:

```sh
ctxferry skill bootstrap install --dry-run   # show the changes
ctxferry skill bootstrap install
```

The Skill goes in `~/.agents/skills/ctxferry`, which Codex, Cursor, Pi, Gemini
CLI, OpenCode and other agents read. `~/.claude/skills/ctxferry` (or
`$CLAUDE_CONFIG_DIR/skills/ctxferry`) is a relative symlink to it for Claude
Code, or a copy where symlinks are unavailable. Bootstrap does not change
`AGENTS.md`, `CLAUDE.md` or any other instruction file, and it does not need
`ctxferry init`.

For other agents that read repository instructions, add a line to your project's
`AGENTS.md` telling the agent to run `ctxferry context show --json` from
the checkout when it needs project context. This works with shell access to the
CLI. No MCP server configuration is required.

Repeat install to refresh the Skill after upgrading CtxFerry; an up-to-date
installation reports `unchanged`. `skill bootstrap uninstall` removes both
entries. Bootstrap replaces or removes only Skills it installed. If another
`ctxferry` Skill already occupies either path, it stops with
`skill-name-collision`; move that Skill aside or pass `--force`.
