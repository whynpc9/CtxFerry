---
title: Env, Resources and exec
---

English · [简体中文](zh-CN/env-and-resources.md)

A Resource describes a service the Project uses: one credential-free service
URI, a purpose and, rarely, non-secret attributes. The Project's env is a set
of templates that combine Resource fields and
[credential references](credentials.md). `ctxferry exec` runs any command
with that env rendered. Reading a Resource or the env never fetches a
credential or opens a connection.

Run the commands from a [bound checkout](getting-started.md), or pass
`--project <slug-or-uuid>`.

## Register Resources

```sh
ctxferry resource add mysql --endpoint mysql://root@127.0.0.1:3306 \
  --purpose "Local MySQL 8"
ctxferry resource add sakila --parent mysql --endpoint /sakila \
  --purpose "Sakila migration source"
ctxferry resource list
ctxferry resource inspect sakila --json
```

Resources are addressed by name. `resource add` creates the Resource or
updates the one with that name. The endpoint is one service URI:

| Endpoint | Use |
| --- | --- |
| `mysql://root@127.0.0.1:3306/sakila`, `postgres://app@db.internal:5432/app`, `dm://SYSDBA@10.0.0.5:5236` | A database or other service, with its user, host, port and database in one URI. |
| `https://api.example.com/v1`, `http://…` | A credential-free URL, such as a package feed. |
| `tcp://host:port`, or a bare `host:port` | A service where only the address matters. `local-tcp://` means the same. |
| `unix:///path/to.sock` | A local socket. |
| `sqlite://fixtures/sample.db`, `file://relative/path` | A file inside the checkout. |
| `sqlite:///abs/path.db`, `file:///absolute/path` | A file on this device. On Windows write `file:///C:/data/db.sqlite`. |

Loopback hosts such as `127.0.0.1` and `localhost` are allowed. A URI must not
carry a password (`user:pass@`), a password or token query parameter, or a
fragment: bind the credential as a [SecretBinding](credentials.md) instead.
Resources sync to the Project's other devices unless you add them with
`--local`. A Resource with synced children or SecretBindings stays synced.

A child Resource (`--parent`, one level deep) without an endpoint uses its
parent's. A child endpoint that is only a path, such as `/sakila`, keeps the
parent's scheme, user, host and port. Attributes merge, the child's winning.
One Resource per database server therefore serves every database on it.

## Override the endpoint on this device

Shared endpoints should work on every device. When this device reaches the
service at another address, for example a forwarded port or a fixture at an
absolute path, override it here:

```sh
ctxferry resource override mysql mysql://root@127.0.0.1:13306
ctxferry resource override mysql --clear
```

Overrides stay on this device and never change the shared endpoint. Children
that inherit the parent's endpoint follow its override. `inspect` reports the
effective endpoint with its `source`: `override`, `resource` (the shared
URI), `parent` or `parent-override`. A Resource with no endpoint on this
device has `status: "missing"`, and `exec` stops with `endpoint-missing` when
a template needs it.

CtxFerry does not manage networks. VPNs, tunnels, proxies and DNS are the
operating system's concern, and CtxFerry never probes whether a service is
reachable.

## Set the env

```sh
ctxferry env set DATABASE_URL '{{res.sakila.url}}'
ctxferry env set DB_PASSWORD '{{secret.sakila:app}}'
ctxferry env set ASPNETCORE_ENVIRONMENT Development
ctxferry env list
ctxferry env unset ASPNETCORE_ENVIRONMENT
```

The env belongs to the Project and syncs with it. Each value is a template;
placeholders resolve exactly once:

| Placeholder | Value |
| --- | --- |
| `{{res.<name>.url}}` | The effective endpoint URI, without credentials. |
| `{{res.<name>.scheme}}`, `.user`, `.host`, `.port`, `.path` | One part of it. `.path` has no leading `/`, so it is the database name for a database URI. |
| `{{res.<name>.endpoint}}` | `host:port`, or the socket or file path. |
| `{{res.<name>.attr.<key>}}` | A merged attribute. |
| `{{secret.<alias>}}` | A standalone SecretBinding. |
| `{{secret.<resource>:<alias>}}` | A SecretBinding on a Resource, inherited from its parent if absent. |
| `{{use.<k>.…}}` | A Resource attached at run time with `--use`. |

Templates are validated when you set them. An unknown placeholder fails with
`invalid-template`, a Resource or SecretBinding that does not exist fails with
`binding-missing`, and literal text that looks like a credential fails with
`secret-detected`. Resolved values are never parsed again, never pass through
a shell and never read your environment.

Windows treats names that differ only in case as one variable, so `env set`
replaces an entry whose name differs only in case.

## Variants for some branches

Most Projects need only the base env. When some branches need other values
for the same names, add a variant:

```sh
ctxferry env set --variant dameng --branch dameng --branch 'dameng/*' \
  ConnectionStrings__Biz 'Server={{res.dameng-biz.host}};Port={{res.dameng-biz.port}};Database={{res.dameng-biz.path}};User Id={{res.dameng-biz.user}};Password={{secret.dameng-biz:app}}'
ctxferry env list --variant dameng
ctxferry env unset --variant dameng ConnectionStrings__Biz
ctxferry env unset --variant dameng
```

A variant's entries replace the base entries with the same name; the other
base entries still apply. `--branch` replaces the variant's branch patterns;
pass `--branch` without a name and template to change only the patterns.
`env unset --variant <name>` with no names removes the variant.

`exec`, `secret status` and `trust` choose the variant in this order:

1. `--variant <name>` on the command;
2. the one variant whose branch pattern matches the current Git branch. Several
   matches fail with `ambiguous-variant`, and a detached HEAD matches none;
3. otherwise the base env alone.

`context show` and `env list` report the variant that applies and why.

## Run a command

```sh
ctxferry exec dotnet test
ctxferry exec --variant dameng ./scripts/smoke.sh --fast
ctxferry exec --json -- go test ./...
```

`exec` resolves the checkout from the working directory, renders the env, and
runs the program with a neutral base environment (`PATH`, `HOME`, temporary
directories, locale and terminal variables) plus the rendered env. The program
is an absolute path, a path relative to the working directory or a name on
`PATH`; arguments are an array, never a shell string. The working directory is
the current directory when it is inside the checkout, otherwise the Project
root.

The `--` separator before the program is optional. Put CtxFerry flags before
the program. For example, `ctxferry exec mytool --json` passes `--json` to
`mytool`, while `ctxferry exec --json mytool` selects CtxFerry's JSONL output.

Attach another Resource for one run with `--use`:

```sh
ctxferry exec --use src=mysql-fixture:app --use dst=sakila:app -- ./migrate
```

Each `--use k=<resource>[:<binding>]` exports `CTXFERRY_USE_<K>_URL`,
`_SCHEME`, `_USER`, `_HOST`, `_PORT`, `_PATH`, `_ENDPOINT`, `_ATTR_<KEY>`
and, with a binding, `_SECRET`, and fills `{{use.<k>.…}}` placeholders. Fields
the endpoint lacks are not exported. `<KEY>` is the attribute name in upper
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
Delivering secrets also needs [execution trust](credentials.md#execution-trust),
which is enabled per device, Project and variant.

## Run go test without the exec prefix

In a bound checkout, add an **auto-exec rule** to the Project and enable
**shims** on this device. A shim is a small launcher that your shell finds
before the real program on `PATH`.

```sh
ctxferry env auto add go test
ctxferry shim enable
```

Run the printed `PATH` line in your shell. To keep it across sessions, add
it to your shell profile and restart any agents that use that profile.
Run `ctxferry shim status` in the shell that will run the tests. Look for
`go  active` and the Project's `go test` rule.

Rules sync with the Project. Each device needs its own shim setup. Adding
or removing a rule changes what you approved for every variant. Before
delivering secrets again, [review and enable execution trust](credentials.md#execution-trust)
on each device for the variants you use.

Now run `go test ./...`. The shim matches the program and leading arguments,
so `go test -run TestSession ./...` also matches. With just this rule,
`go build` and commands outside a bound checkout run unchanged.

A match uses the current branch's env, approvals and output redaction.
The shim keeps your working directory and inherits your shell environment
after filtering known credential variables. Use explicit `ctxferry exec`
when you need a neutral base environment.

To remove this Project's rule, run `ctxferry env auto remove go test`.
To turn off shims for all Projects on this device, run `ctxferry shim disable`
and remove the line you added to your shell profile.
