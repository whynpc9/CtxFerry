---
title: Credential references and execution trust
---

English · [简体中文](zh-CN/credentials.md)

CtxFerry stores and synchronizes credential **references**, not credential
values. A named provider describes one vault connection; a SecretBinding points
an alias at one exact entry. Each device authenticates to its providers itself,
and each device approves a Project's env in a repository before `exec`
delivers values.

## Add a provider

```sh
ctxferry provider add team --provider infisical --method universal-auth \
  --backend-project <infisical-project-id> --environment dev
ctxferry provider add vault --provider bitwarden --method personal
ctxferry provider list
```

A provider's name, type, method and optional default backend project and
environment are shared, non-secret Workspace configuration. Sessions are not:
see [Authenticate this device](#authenticate-this-device).

## Bind an entry

`secret bind <alias> --from <reference>` creates or updates a binding:

```sh
ctxferry secret bind openai --from infisical://team/agents#OPENAI_API_KEY
ctxferry secret bind password --from infisical://team/db#DB_PASSWORD \
  --resource app-db --purpose "Application login"
ctxferry secret bind admin --from infisical://team/db#DB_ADMIN \
  --resource pg --confirm-each-run
ctxferry secret bind deploy --from bitwarden://vault/<item-uuid>
ctxferry secret list
```

| Reference | Entry |
| --- | --- |
| `infisical://<provider>/<path>#<key>` | The key in that folder, in the provider's default backend project and environment. |
| `infisical://<provider>/<project>/<env>/<path>#<key>` | The same, for a provider without defaults. |
| `bitwarden://<provider>/<item-uuid>` | The password of that exact login item. |

A binding without `--resource` is a **standalone** credential, such as an API
key, referenced as `{{secret.<alias>}}`. With `--resource <name>` it belongs to
that [Resource](env-and-resources.md) and is referenced as
`{{secret.<resource>:<alias>}}`; a Resource can carry several aliases, such as
`app` and `admin`. A child Resource without a binding of an alias uses its
parent's. Bindings sync to the Project's other devices; the value never
leaves the provider.

Reference a binding from an [env template](env-and-resources.md#set-the-env)
to deliver it:

```sh
ctxferry env set OPENAI_API_KEY '{{secret.openai}}'
```

`--confirm-each-run` marks a binding that every run must approve, such as an
administrator login; see [Execution trust](#execution-trust).

## Import an env file

```sh
ctxferry secret import-env .env --scan-only
ctxferry secret import-env .env --from infisical://team/api --field DATABASE_URL \
  --field OPENAI_API_KEY --set-env
```

`--scan-only` lists the field names. An import creates one provider entry per
selected field (all fields by default), keyed by the field name under the
`--from` location, and binds it with the lowercased field name as alias
(`DATABASE_URL` becomes `database_url`). Fields whose aliases would collide
are refused before anything is created. `--resource` attaches the bindings to a Resource and `--set-env` also maps each field in the
Project's env, or in a variant's env with `--variant <name>`. Entries are created only when absent. If a batch fails
part-way, the error lists the fields already created in `error.details.created`;
run the import again with `--recover <field>` to verify an existing entry
against the file and bind it.

The parser accepts UTF-8 single-line `NAME=value` assignments, optional
`export`, comments and matching quotes, and rejects duplicate names, multiline
values and shell expansions. Import needs a provider that can create entries,
such as Infisical with Universal Auth.

## Authenticate this device

Authentication is per Workspace, Device and provider. Catalog sync does not
require provider login.

### Infisical US Cloud

For a personal session, first sign in with the official Infisical CLI using the
profile name as the provider, then let CtxFerry adopt its current access token:

```sh
infisical login
ctxferry provider add team --provider infisical --method personal
ctxferry provider login team
```

For a machine identity, supply `INFISICAL_CLIENT_ID` and
`INFISICAL_CLIENT_SECRET` through your existing protected launcher and run the
command below. If the launcher also sets `CTXFERRY_INFISICAL_PROFILE`, login
uses the client credentials only for that provider:

```sh
ctxferry provider login team
```

Both login methods require network access and store the resulting access token
in the operating system's credential store. CtxFerry reports
`credential-storage-unavailable` rather than writing a plaintext token file.
Re-run login when an Infisical token expires; server-side revocation or
restrictions can apply earlier.

On a headless host without a keyring, a protected launcher can instead supply a
current machine token as `CTXFERRY_INFISICAL_ACCESS_TOKEN` to `secret status`
and `exec`. It must also set `CTXFERRY_INFISICAL_WORKSPACE_ID`,
`CTXFERRY_INFISICAL_DEVICE_ID`, and `CTXFERRY_INFISICAL_PROFILE` to the exact
local IDs and provider name. Find the IDs with `ctxferry init --json`. The
scoped token remains under the launcher's control and is not passed to the
child.

### Bitwarden Password Manager

Install the official `bw` executable, sign in and unlock Bitwarden on this
device, and supply the resulting `BW_SESSION` through a protected environment.
Name the provider `default`, or set `CTXFERRY_BITWARDEN_PROFILE` to the
provider name. To adopt the unlock key into the OS credential store, run:

```sh
ctxferry provider add default --provider bitwarden --method personal
ctxferry provider login default
```

For headless status checks and `exec`, a protected launcher can supply `BW_SESSION`
together with `CTXFERRY_BITWARDEN_WORKSPACE_ID`,
`CTXFERRY_BITWARDEN_DEVICE_ID`, and `CTXFERRY_BITWARDEN_PROFILE`, scoped to the
exact local installation. The launcher must establish the valid unlock session
independently; API-key sign-in alone does not normally decrypt the vault.

Bitwarden reports login, unlock, and session validity separately. A valid key
can read previously synced vault items offline, but that does not prove current
server access or freshness. Infisical does not report an offline read
capability. Neither provider's authentication material enters sync or the
child environment.

## Inspect state without exposing a value

```sh
ctxferry secret status --json
ctxferry secret status app-db:password --variant staging --json
```

Without an alias, `secret status` checks every binding the env references,
with the variant that applies here (or `--variant <name>`); with one, only that binding. `secret list` reads catalog
metadata and contacts no provider. Treat the returned facts independently:

| Field | What it establishes |
| --- | --- |
| `binding` | The reference resolved to this SecretBinding |
| `endpointStatus` | Whether the binding's Resource has an endpoint on this device |
| `authenticated` | The provider authentication check succeeded; `null` means unknown |
| `entryRetrievable` | The exact entry could be read; no value is returned |
| `authentication`, `capabilities` | Method-specific login details and offline or execution capabilities |

`ready` is true when every checked secret is available. A single failing alias
returns its error with the report in `error.details`. `binding-missing`,
`binding-conflict`, `provider-not-found`, `authentication-required` and
`secret-unavailable` identify different conditions; see
[Diagnostics](diagnostics.md).

## Execution trust

`exec` delivers secrets only when this device trusts the Project's env, with
the variant that applies, in this repository. Preview the definition, inspect
it, then enable exactly that preview:

```sh
ctxferry trust preview --json
ctxferry trust enable --preview <preview>
ctxferry trust enable --variant dameng --preview <preview>
```

Trust is keyed by device, Project, variant (empty for the base env) and
repository: every worktree of one Git clone shares it, while another clone of
the same repository needs its own approval. The reviewed definition covers the
effective env templates, the Project subdirectory and every SecretBinding the
env can deliver, with its Resource, trust mode, provider and locator. The
state is `not-enabled`, `enabled`, `execution-definition-changed` or
`not-required` when the env delivers no secrets. For a changed definition,
compare `definition`, `enabled` and the named `changes`.

`enable` returns `preview-stale` if the definition changed after the preview.
After a synchronized or local change to a reviewed field, `exec` stops with
`execution-definition-changed` until this device previews and enables it again.
Upgrading to schema v16 changes the trust format, so each device enables trust
once more after the upgrade.
Trust records never sync and are not included in backups.

### Confirm each run

A binding marked `--confirm-each-run` is never covered by trust alone. On an
interactive terminal, `exec` prints the command, Resource and locator and asks
`[y/N]`. Without a terminal, as for an agent, it fails with
`approval-required`; `error.details.token` names the request and a human
approves it:

```sh
ctxferry trust pending --json
ctxferry trust grant                    # select and confirm in a terminal
ctxferry trust grant <token>             # the next identical run
ctxferry trust grant <token> --ttl 30m   # any command using these bindings for 30 min (max 1h)
ctxferry trust deny <token>              # refuse it; also takes a preview token
ctxferry trust log                       # recent decisions on this device
```

Without a token, `trust grant` requires an interactive terminal. It lists requests from the last ten minutes and always asks for confirmation, even for a single request. A one-run grant matches the directory, program and exact argument list. Missing programs, failed secret reads and rendering errors leave it unspent. A TTL permits different commands and directories within the same repository scope, variant, definition and binding set.

`trust pending` lists requests from the last day that nobody answered. A request keeps its `requestId` while the agent retries, so you can still approve the one you are reading. Scripts can pass `--request <requestId>` to `trust grant` or `trust deny`; if that request was already answered, the command fails with `approval-stale`.

After `trust deny`, the same command fails with `approval-denied` for two minutes instead of asking again. If you change your mind, `trust grant <token>` or `trust enable` still works.

`trust log` lists the decisions of the last 30 days, including the command line and where each came from: `cli`, `exec-prompt` for the prompt of `exec`, or `pi-ui` for Pi. A tool that runs these commands for you can name itself in `CTXFERRY_APPROVED_VIA`. The log stays on this device.

Install the Pi extension with `ctxferry hook install pi`. In an interactive session, Pi checks local requests from the last two minutes. Review the directory, command, bindings and locators before approving once, for 15 minutes or for an hour. For persistent trust, review the env templates and changes. Changed definitions default to **Not now**. **Deny** and **Not now** work like `trust deny`. Escape records no decision, but Pi does not prompt for that request again for two minutes. Open `/ctxferry-approve` to inspect outstanding requests at any time.

For Infisical, `exec` checks the token locally and the actual read verifies access. Transient GET failures receive up to three attempts. If `secret-unavailable` includes `details.retryable: true`, wait about three seconds and retry once. If it still fails, ask the user to check the provider and access permissions.

The agent then repeats the same command. Grants are device-local and never
sync. A declined prompt reports `approval-denied`.

`trust enable`, `trust grant` and `trust deny` are for a human. In a coding agent's session,
recognized by the variables agents set such as `CLAUDECODE` and
`CODEX_THREAD_ID`, they fail with `human-required`, and `exec` never prompts;
run them in your own terminal. This stops an agent from approving itself by
mistake, also through `ctxferry exec`. It is not a security boundary, because an agent runs as your user and
can unset those variables.

## What the child receives

`exec` resolves only the bindings the env and `--use` reference. The
child receives a neutral base environment plus the rendered variables, not
provider tokens, Git authentication or the caller's whole environment. Values
stay in memory for the invocation and are not cached. Each value, and each
rendered variable containing it, is replaced with `[REDACTED]` in the output
CtxFerry forwards.

The program can still read, encode, print or exfiltrate every value it
receives. Output replacement is not a guarantee and `exec` is not OS
isolation. See [Env, Resources and exec](env-and-resources.md).
