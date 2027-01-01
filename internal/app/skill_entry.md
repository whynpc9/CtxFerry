---
name: ctxferry
description: Use the CtxFerry CLI at the start of work in any repository to load the user's private AGENTS.md overlay (personal instructions and project facts kept outside Git), and whenever a command needs a database, service endpoint, API key or other credential, a related Project, another device, or project context the repository does not hold. Also use it when asked about CtxFerry or a project handoff.
metadata:
  installed-by: ctxferry-bootstrap
---

# CtxFerry

CtxFerry carries the user's project context and credential references outside Git. Run it from inside the current checkout. Pass `--json` for machine-readable output: read `data` on success, and `error.code`, `error.message` and any `error.details` on failure. With `exec`, `--json` produces a JSONL stream, as described below.

## Start every session with the overlay

Run `ctxferry context inject` once at the start of work in a repository, unless its output is already in your context (a session hook may have added it). It prints Markdown:

- the user's private overlay documents for this Project, its tags and all Projects. Follow them as you would the repository's `AGENTS.md`;
- a `## Plugins` block, if the user enabled plugins. Run the `ctxferry plugin read <plugin>/<guide>` command it names when your task matches a guide;
- a `## CtxFerry` block with the checkout, branch, this and other devices, the env `exec` delivers, linked Projects, Resources and reference documents.

A context over 10,000 characters says so at its start and end. If you see only one of those notices, or a shortened preview, run the command again and read all of the output.

Empty output means nothing applies. The command is read-only and makes no network calls.

## Find more context

1. `ctxferry context show --json` returns the landing page: the Project, this device and branch, the active env variant, checkouts and linked Projects, other devices, and indexes of Resources and documents. If `data.truncated` is true, continue with `--cursor <data.nextCursor>`.
2. `ctxferry context search "<query>" --json` searches the visible documents by keyword.
3. `ctxferry context get <name> --json` reads one document by name. Names resolve against the Project first, then its tags, then the global scope.

Retrieve only what the work needs. Add `--sync` to a query when the context may have just changed on another machine.

## Run commands with endpoints and credentials

- `ctxferry exec --json <program> [args...]` (or `ctxferry exec --json -- <program> [args...]`) runs your command in the current checkout with the Project's env (`ctxferry env list`). Templates such as `{{res.db.url}}` and `{{secret.db:password}}` are rendered with Resource endpoints and this device's provider logins.
  - A variant overlays the env for some branches. The one matching the branch applies; add `--variant <name>` to choose another from `context show`.
  - Add `--use db=<resource>` to receive `CTXFERRY_USE_DB_URL`, `_SCHEME`, `_USER`, `_HOST`, `_PORT`, `_PATH` and similar variables for a Resource. Use `--use db=<resource>:<alias>` to also receive `CTXFERRY_USE_DB_SECRET`; available aliases on each Resource appear in `context inject` and `context show`, or run `ctxferry secret list --json`.
  - In the final `result` event, read `exitCode` when `origin` is `child`. When `origin` is `control-plane`, read `error.code` and `error.message` instead.
- When `context inject` lists commands that run through CtxFerry shims, run those commands as you would without CtxFerry: the shim delivers the env and redacts output. If such a command prints `ctxferry: <code>: <message>` on stderr, handle `<code>` as in the table below.
- `ctxferry secret list --json` lists all SecretBinding aliases (standalone and Resource-attached, with `trustMode`) without contacting a provider.
- `ctxferry secret status --json` checks every secret `exec` would deliver here on this device without revealing it. Pass an alias to check a single secret.
  - Read `binding` (null when unbound), `authenticated` and `entryRetrievable` separately for each entry in `secrets`; `ready` summarizes them.
  - Secret availability and device trust are separate checks: a ready secret can still need `trust enable`.

Secret values are delivered only to the child process, and CtxFerry replaces them with `[REDACTED]` in the output it forwards. Never print, echo, encode, write to files, or copy secret values into your context, and never pass them as command arguments.

## Keep reports, results and traces as artifacts

Artifacts hold work products that do not belong in Git: reports, validation results, traces and logs, and fixtures. They sync through the user's object store, so work can continue on another device.

- Publish a report (a `.md` or `.html` file, or a directory with one) with `ctxferry artifact add <path> --kind report --summary "<one line>" --json`. `data.artifact.url` is a browser link when the store hosts pages; give it to the user. Markdown is rendered to HTML.
- Run an experiment or a validation with `ctxferry exec --json --run --label <name> --collect 'out/**/*.json' <program> [args...]`. Repeat `--collect <glob>` for more files, and add `--capture-output` to keep the redacted output as a trace. The result event carries `runId` and the stored `artifacts`. A failing exit still records the run and collects files.
- Inside such a run, `ctxferry artifact add <path>` attaches to it through `CTXFERRY_RUN_ID`.
- Use a fixture with `--artifact k=<name>`: the child receives `CTXFERRY_ARTIFACT_K`, the path of a temporary copy.
- Find earlier work with `ctxferry artifact list --json --latest` (add `--kind <kind>` to narrow it) and `ctxferry run list --json`; read it with `ctxferry artifact pull <name> --to <dir>` or `ctxferry artifact open <name>`.
- Never put secret values in an artifact: they are stored as written. `artifact add` refuses files with credential-like content (`secret-detected`), and leaves out dotfiles inside a directory, listing them in `data.omitted`. `exec` keeps such a capture on this device with a warning instead.

When an upload fails, `artifact add` and `exec` still succeed and keep the artifact on this device; they report a warning. `ctxferry sync` retries it.

## When a human must act

Stop on a handoff error. Report its code and message, and the variant when known. Ask the human to take the action below, and leave approval and configuration changes to them. Env, variants, Resources and SecretBindings belong to the Project. Provider logins, endpoint overrides, trust and grants are local to the device.

| `error.code` | Ask the human to |
| --- | --- |
| `project-unbound` | bind this checkout with `ctxferry project bind`. On a device that joined a synced workspace, use `ctxferry project bind --project <slug>` to attach the checkout to the existing Project instead of creating a duplicate |
| `ambiguous-checkout`, `checkout-not-found` | run from inside the Project's checkout, or bind this one with `ctxferry project bind --project <slug>` |
| `ambiguous-variant`, `variant-not-found` | pass `--variant <name>` with one listed by `ctxferry env list` |
| `authentication-required` | sign in to the provider: `ctxferry provider login <name>` |
| `trust-required`, `execution-definition-changed` | review and enable secret delivery on this device: `ctxferry trust preview`, then `ctxferry trust enable --preview <token>` |
| `approval-required` | approve this run. If you have the `request_approval` tool of the `ctxferry` MCP server, call it with `error.details.token`: it asks them for you. Otherwise ask them to run `ctxferry trust grant <token>`. Once approved, retry the same command once. If they keep `ctxferry trust watch` open in another terminal, `exec` waits for them |
| `human-required` | run the command you tried in their own terminal, outside this session. Do not work around the refusal |
| `secret-detected` | check the files in `error.details.findings`. Remove a real secret; pass `--accept-file <path>` only for a file the human confirmed |
| `approval-denied` | nothing; the human declined it. Do not retry unless they ask |
| `endpoint-missing` | give the Resource an endpoint, `ctxferry resource add <name> --endpoint <uri>`, or set this device's with `ctxferry resource override <name> <uri>` |
| `binding-missing` | bind the secret the env references: `ctxferry secret bind <alias> --from <uri>` |
| `secret-unavailable` | if `details.retryable` is true, wait about 3 seconds and retry once. If it still fails or is not retryable, ask a human to check the provider entry and access permissions |
| `credential-storage-unavailable` | restore access to this device's secure credential store |
| `artifact-store-missing` | configure the object store: `ctxferry artifact store set` |
| `artifact-store-denied`, `artifact-store-unreachable` | check the store with `ctxferry artifact store check` |
| `encryption-unavailable` | make the age identity readable on this device (`ctxferry artifact store show`) |
| `migration-required` | upgrade the local catalog (`ctxferry context show` once) or, when the upgrade stops, resolve what `ctxferry doctor` reports |

For anything else unexpected, run `ctxferry doctor --json` and include its failing checks in your report.
