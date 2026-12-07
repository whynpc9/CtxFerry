---
name: ctxferry
description: Use the CtxFerry CLI to find project context kept outside Git (documents, Profiles, Resources, preferences, related Projects) and to run commands that need service endpoints or credentials without seeing secret values. Use when asked about CtxFerry, a project handoff, or a command that needs a database, API key or other credential.
metadata:
  installed-by: ctxferry-bootstrap
---

# CtxFerry

CtxFerry carries project context and credential references kept outside Git. Run it from inside the current checkout. Pass `--json` for machine-readable output: read `data` on success, and `error.code`, `error.message` and any `error.details` on failure. With `exec`, `--json` produces a JSONL stream, as described below.

## Find context

1. Run `ctxferry context show --json` first. It returns the landing page:
   - the Project's summary and tags;
   - this device's tags, the current branch and the active Profile;
   - local checkouts and linked Projects;
   - effective `workflow.*` and `agent.*` preferences;
   - the Profiles you can pass to `--profile`;
   - indexes of Resources and documents.

   If `data.truncated` is true, continue with `--cursor <data.nextCursor>`. Add `--explain` to see which scope sets each preference.
2. `ctxferry context search "<query>" --json` searches the visible documents by keyword.
3. `ctxferry context get <name> --json` reads one document by name. Names resolve against the Project first, then its tags, then the global scope.

Retrieve only what the work needs. Add `--sync` to a query when the context may have just changed on another machine.

## Run commands with endpoints and credentials

- `ctxferry exec --json -- <program> [args...]` runs your command in the current checkout. The command gets the active Profile's environment: config `env.*` values plus the Profile's env templates. The templates are rendered with this device's Resource routes and secrets.
  - Add `--profile <name>` to use a different Profile from `context show`.
  - Add `--use db=<resource>` to receive `CTXFERRY_USE_DB_URL`, `_HOST`, `_PORT` and similar variables for a Resource. Use `--use db=<resource>:<alias>` to also receive `CTXFERRY_USE_DB_SECRET`.
  - In the final `result` event, read `exitCode` when `origin` is `child`. When `origin` is `control-plane`, read `error.code` and `error.message` instead.
- `ctxferry secret status --json` checks every secret the active Profile delivers on this device without revealing it. Pass an alias to check a single secret.
  - Read `binding` (null when unbound), `authenticated` and `entryRetrievable` separately for each entry in `secrets`; `ready` summarizes them.
  - Secret availability and device trust are separate checks: a ready secret can still need `trust enable`.

Secret values are delivered only to the child process, and CtxFerry replaces them with `[REDACTED]` in the output it forwards. Never print, echo, encode, write to files, or copy secret values into your context, and never pass them as command arguments.

## When a human must act

Stop on a handoff error. Report its code and message, and the Profile when known. Ask the human to take the action below, and leave approval and configuration changes to them. Profiles, Resources and SecretBindings belong to the Project. Provider logins, routes, device tags, trust and grants are local to the device.

| `error.code` | Ask the human to |
| --- | --- |
| `project-unbound` | bind this checkout with `ctxferry project bind`. On a device that joined a synced workspace, use `ctxferry project bind --project <slug>` to attach the checkout to the existing Project instead of creating a duplicate |
| `ambiguous-checkout`, `checkout-not-found` | run from inside the Project's checkout, or bind this one with `ctxferry project bind --project <slug>` |
| `ambiguous-profile`, `profile-not-found` | choose a Profile with `ctxferry profile select <name>`, or pass `--profile <name>` with one listed by `context show` |
| `authentication-required` | sign in to the provider: `ctxferry provider login <name>` |
| `trust-required`, `execution-definition-changed` | review and enable secret delivery on this device: `ctxferry trust preview`, then `ctxferry trust enable --preview <token>` |
| `approval-required` | approve this run: `ctxferry trust grant <token>` with `error.details.token`, then retry the same command once |
| `approval-denied` | nothing; the human declined this run |
| `device-tag-missing` | the Resource requires device tags this device lacks (`error.details.route.missingTags`); use a device that has them, or add them with `ctxferry device tag add <tag>` if this device qualifies |
| `route-missing`, `route-ambiguous` | set this device's endpoint: `ctxferry resource route <name> <endpoint>` |
| `binding-missing` | bind the secret the Profile references: `ctxferry secret bind <alias> --from <uri>` |
| `secret-unavailable` | check the provider entry and the account's access to it, then rerun `ctxferry secret status --json` |
| `credential-storage-unavailable` | restore access to this device's secure credential store |

For anything else unexpected, run `ctxferry doctor --json` and include its failing checks in your report.
