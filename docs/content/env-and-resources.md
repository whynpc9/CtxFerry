---
title: Profiles, Resources and exec
---

English · [简体中文](zh-CN/profiles-and-resources.md)

A Resource describes a service the Project uses: its endpoints, tags and
non-secret attributes. A Profile is a named execution environment: the
branches it applies to and env templates that combine Resource routes,
attributes and [credential references](credentials.md). `ctxferry exec` runs
any command with the effective Profile's environment. Reading a Resource or a
Profile never fetches a credential or opens a connection.

Run the commands from a [bound checkout](getting-started.md), or pass
`--project <slug-or-uuid>`.

## Register Resources

```sh
ctxferry resource add pg --purpose "Development PostgreSQL server" \
  --endpoint tcp://db.internal:5432 --requires-tag corp-vpn --tag dev
ctxferry resource add app-db --parent pg --attr database=app \
  --purpose "Application database"
ctxferry resource list
ctxferry resource inspect app-db --json
```

Resources are addressed by name. `resource add` creates the Resource or
updates the one with that name. Endpoints are typed URIs:

| Endpoint | Use |
| --- | --- |
| `tcp://host:port` | A service reachable from other devices. A bare `host:port` means the same. |
| `local-tcp://127.0.0.1:port` | A per-device loopback default, such as a local container. |
| `https://host/path`, `http://…` | A credential-free URL, such as a package feed. |
| `unix:///path` | A local socket. |
| `file://relative/path` | A file inside the checkout, such as a SQLite fixture. |
| `file:///absolute/path` | A file on this device, in a device-local Resource or route. On Windows write `file:///C:/data/db.sqlite`. |

Endpoints and attributes must not contain usernames, passwords or tokens; bind
those as [SecretBindings](credentials.md). Resources sync to the Project's
other devices unless you add them with `--local`. A Resource with synced
children or SecretBindings stays synced.

A child Resource (`--parent`, one level deep) without its own endpoints or
required tags inherits its parent's, together with this device's route for the
parent. Attributes merge, the child's winning. One route on a database server
therefore serves every database on it.

## Route a Resource on this device

Shared endpoints must make sense on every device. When this device reaches a
service differently, for example through an SSH tunnel, give it a local route:

```sh
ctxferry resource route pg tcp://127.0.0.1:15432
ctxferry resource route pg --proxy 127.0.0.1:1080
ctxferry resource route pg --clear
```

Routes stay on this device and never overwrite the shared endpoint. `inspect`
reports the effective route with its `status` and `source`.

`--requires-tag` limits a Resource to devices that have every listed tag.
Devices carry implicit OS and architecture tags (`linux`, `darwin`,
`windows/amd64`, …); add others with `ctxferry device tag add corp-vpn`. On a
device without the tags, the route reports `device-tag-missing`. Other route
states are `route-missing` (no endpoint) and `route-ambiguous` (several
endpoints and no route).

## Check reachability

Only `resource check` opens a connection:

```sh
ctxferry resource check app-db --json
```

It opens one TCP connection to the resolved endpoint (or to the proxy), records
an Observation on this device, and reports `reachable` or `unreachable`. It
does not speak the service protocol or use credentials, and `exec` never waits
for it: a stale or failed check does not block a command.

## Define a Profile

```sh
ctxferry profile create dev
ctxferry profile branch set main "feature/*" --profile dev
ctxferry profile env set DATABASE_URL \
  'postgres://app:{{secret.app-db:password}}@{{res.app-db.endpoint}}/{{res.app-db.attr.database}}' \
  --profile dev
ctxferry profile env set ASPNETCORE_ENVIRONMENT Development --profile dev
ctxferry profile list
```

Placeholders resolve exactly once:

| Placeholder | Value |
| --- | --- |
| `{{res.<name>.endpoint}}` | The routed address (`host:port`, or the socket or file path). |
| `{{res.<name>.host}}`, `.port`, `.url` | One part of the routed endpoint. |
| `{{res.<name>.attr.<key>}}` | A merged attribute. |
| `{{secret.<alias>}}` | A standalone SecretBinding. |
| `{{secret.<resource>:<alias>}}` | A SecretBinding on a Resource, inherited from its parent if absent. |
| `{{use.<k>.…}}` | A Resource attached at run time with `--use`. |

Templates are validated when you set them: an unknown placeholder fails with
`invalid-template`, and literal text that looks like a credential fails with
`secret-detected`. Resolved values are never parsed again, never pass through a
shell and never read your environment.

Plain `env.<NAME>` [configuration](context.md#configuration) values reach
`exec` too; a Profile env entry with the same name wins. On Windows, names that
differ only in case are the same variable: the higher scope wins, and two such
names in one scope fail with `ambiguous-config`. Profile env names must differ
by more than case on every platform.

## Choose the Profile

The effective Profile is the first of:

1. `--profile <name>` on the command;
2. this checkout's selection, set with `ctxferry profile select <name>` and
   removed with `ctxferry profile clear`;
3. the one Profile whose branch pattern matches the current Git branch
   (several matches fail with `ambiguous-profile`);
4. the Profile named `default`.

`context show` reports the active Profile and where it came from.

## Run a command

```sh
ctxferry exec -- dotnet test
ctxferry exec --profile staging -- ./scripts/smoke.sh --fast
ctxferry exec --json -- go test ./...
```

`exec` resolves the checkout from the working directory, renders the Profile,
and runs the program with a neutral base environment (`PATH`, `HOME`,
temporary directories, locale and terminal variables) plus the effective
`env.*` values and the rendered Profile env. The program is an absolute path, a
path relative to the working directory or a name on `PATH`; arguments are an
array, never a shell string. The working directory is the current directory
when it is inside the checkout, otherwise the Project root.

Attach another Resource for one run with `--use`:

```sh
ctxferry exec --use src=mysql-fixture:app --use dst=app-db:password -- ./migrate
```

Each `--use k=<resource>[:<binding>]` exports `CTXFERRY_USE_<K>_ENDPOINT`,
`_HOST`, `_PORT`, `_URL`, `_ATTR_<KEY>` and, with a binding, `_SECRET`, and
fills `{{use.<k>.…}}` placeholders. `<KEY>` is the attribute name in upper
case with `-` as `_`. If two exports would share a name, for example the
attributes `max-conns` and `max_conns`, `exec` fails with `usage` before it
starts the program.

With `--json`, `exec` writes JSONL: a `start` event, `stdout` and `stderr`
events (base64 when a chunk is not UTF-8), and a final `result` with the exit
code. Each event is at most 8 KiB and the stream 64 KiB, after which output is
marked `truncated`. A failure before the program starts is a `result` with
`origin: "control-plane"` and an error code.

Every secret value, and every rendered variable that contains one, is replaced
with `[REDACTED]` in the output CtxFerry forwards. The program itself can
still read, print or send what it receives; redaction is not isolation.
Delivering secrets also needs [execution trust](credentials.md#execution-trust).
