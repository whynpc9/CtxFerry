---
title: 'Tutorial: coding agents on two machines'
---

English · [简体中文](zh-CN/tutorial.md)

You use Pi, Claude Code, Codex, OpenCode, Gemini CLI, Copilot CLI or Cursor on
two machines against the same source project. Private environment notes and
personal agent instructions do not belong in source Git, and an API credential
should not be pasted into agent chat. CtxFerry delivers that context at session
start, runs commands with an env whose secrets come from your vault, and lets
you opt into automatic sync while keeping publication, provider login and
execution trust under human control.

In this walkthrough, a human creates a private overlay rule, a shared reference
note and one standalone API credential reference on device A. An agent then
follows the rule automatically and runs a command that uses the token without
handling it. Private sync carries the context, env and credential reference to
device B, where the human establishes local login and trust before the agent
repeats the workflow. Examples highlight **Pi** (which adds native in-session
approval dialogs), and call out the terminal flow used by other harnesses.

![Two device-local CtxFerry workspaces synchronize approved plaintext records through a private Git repository. Checkout paths, provider sessions, and execution trust stay local; credential values come directly from the external provider on each device.](assets/tutorial-flow.png)

CtxFerry synchronizes **development context and credential references**, not
credential values, provider sessions, checkout paths or execution trust. Shared
Context is plaintext in the dedicated private sync repository and its history.

## What you need

- Two macOS or Linux devices, each with Go 1.27.4 or a later compatible
  version, Git, Python 3 and a POSIX shell. The shell examples use `python3`.
- A CtxFerry source checkout to install the CLI, and an installed coding agent
  (Pi, Claude Code, Codex, OpenCode, Gemini CLI, Copilot CLI or Cursor).
  Bootstrap installs CtxFerry's Skill and session hook, not the agent itself.
- A disposable Git source project named `atlas-api`, with one checkout on each
  device. You will add the safe Python fixture below and distribute it through
  the project's ordinary source Git workflow. That source repository is
  separate from CtxFerry's sync repository.
- An Infisical US Cloud project with a `dev` environment and an entry named
  `DEMO_API_TOKEN` at path `/`. Give it a nonempty, URL-safe **disposable test
  value**, not a production credential. The loopback fixture accepts any such
  value. Install the official `infisical` CLI on both devices for the quickest
  personal login path (or prepare a Universal Auth machine identity for headless
  hosts and `secret import-env`).
- An accessible operating-system credential store on each device (macOS
  Keychain, or an unlocked Secret Service such as `gnome-keyring` on
  Linux/WSL2). Run `ctxferry doctor` early to verify `Secure credential
  storage: available`; on headless Linux/WSL2 without a Secret Service, see
  [Infisical US Cloud](credentials.md#infisical-us-cloud).
- An empty, dedicated **private GitHub repository** named `atlas-context`, plus
  working Git and GitHub metadata authentication on both devices. See
  [Private sync](sync.md#enable-and-verify-a-private-destination) for the
  authentication details.
- TCP port `18080` free on both devices for the loopback fixture.

Steps 1–2 and the local registration steps need no provider login. Provider
authentication, first publication and joining device B require network access.
Replace every `<angle-bracket>` value with your own output or service metadata.
Human commands use the default output. Most print text, while `sync` and
`join` print indented JSON. Agents request `--json` for structured results.

## 1. Initialize device A and connect your coding agent

**Human:** from the CtxFerry source checkout, install the CLI. Then initialize
one local Workspace and bind the source checkout:

```sh
go install ./cmd/ctxferry
ctxferry init
cd /path/to/atlas-api
ctxferry project bind --slug atlas-api --summary "Atlas public API"
```

If `ctxferry` is not on `PATH`, see [Install and bind your first
checkout](getting-started.md). The binding and absolute checkout path stay on
device A; every worktree of this clone resolves to the same Project.

Next, install the built-in CtxFerry Skill and session hook. Add `--dry-run`
first if you want to see the planned writes (pass `--agent pi` to target only
Pi):

```sh
ctxferry skill bootstrap install --hook
ctxferry doctor
```

This puts the Skill in `~/.agents/skills/ctxferry` (read by Pi, Codex,
OpenCode, Gemini CLI, Copilot CLI, Cursor and others), links
`~/.claude/skills/ctxferry` for Claude Code, and installs session hooks for the
supported agents detected on this device:

- **Pi:** writes `~/.pi/agent/extensions/ctxferry.ts`, which injects
  `ctxferry context inject --auto-sync` into the system prompt on session start
  and after compaction, and displays native approval dialogs inside Pi when a
  command needs `trust grant` or `trust enable`.
- **Other harnesses:** registers their native session-start hook or plugin
  (Codex still requires trusting the new hook once with `/hooks`; Cursor needs
  `--agent cursor` or `ctxferry hook install cursor`). Prefer `--instructions`
  instead of `--hook` if you want managed instruction blocks without hooks. See
  [Deliver the overlay to agents](context.md#deliver-the-overlay-to-agents).

Check `ctxferry doctor`: `Agent delivery` should be `available`, and `Secure
credential storage` should be `available` before step 3. Start a new agent
session (or run `/reload` in an open Pi session) so the hook and Skill take
effect.

## 2. Add a private overlay and reference note

A public build command belongs in source Git. CtxFerry separates two kinds of
private context:

- **`--overlay` documents** are loaded automatically at session start, like a
  private `AGENTS.md` that stays out of source Git.
- **Reference documents** appear in the injected index by name and summary, and
  agents fetch their body on demand with `ctxferry context get <name>`.

**Human:** from the bound checkout, write one short overlay rule and one
reference note:

```sh
ctxferry context put atlas-rules --overlay \
  --body 'Run python3 tools/demo_api.py check through ctxferry exec for credentialed checks.
Never print, encode, save or copy DEMO_API_TOKEN.'

ctxferry context put atlas-handoff \
  --title 'Atlas agent handoff' \
  --summary 'Loopback demo endpoint and check instructions' \
  --body '# Atlas agent handoff

The disposable API fixture listens only on 127.0.0.1:18080.
Run python3 tools/demo_api.py check through ctxferry exec to verify Bearer token delivery and redaction.'
```

Both documents sync once you enable sync, and everything in them is
agent-visible. Keep content that must not enter any Git history on this device
with `--local`. See [Context](context.md).

**Agent:** start a new session in the `atlas-api` checkout and ask—without
even naming CtxFerry:

```text
What are my local rules for API checks here, and what does the atlas-handoff note say?
```

Because the session hook already loaded `ctxferry context inject` (which
includes `atlas-rules`, Project metadata, effective credential-free Resource
endpoints, standalone secret aliases and the reference document index), the
agent already knows your rule and retrieves only the note body on demand:

```sh
ctxferry context get atlas-handoff --json
```

It does not need to re-run `context inject` or `context show` just to
rediscover what the hook already injected.

## 3. Let the agent use an API credential without exposing it

The example uses a standalone credential: an API token needs no CtxFerry
Resource. It also uses a local fixture rather than a real third-party API, so
the walkthrough cannot modify production data.

### Create the safe test fixture

**Human:** add `tools/demo_api.py` to the disposable source checkout and commit
it through your normal source Git workflow:

```python
import json
import os
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.request import Request, urlopen

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        authorization = self.headers.get("Authorization", "")
        body = json.dumps({"authorization": authorization}).encode()
        self.send_response(200 if authorization.startswith("Bearer ") and authorization[7:] else 401)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

if sys.argv[1:] == ["serve"]:
    HTTPServer(("127.0.0.1", 18080), Handler).serve_forever()
elif sys.argv[1:] == ["check"]:
    request = Request(
        "http://127.0.0.1:18080/check",
        headers={"Authorization": "Bearer " + os.environ["DEMO_API_TOKEN"]},
    )
    with urlopen(request) as response:
        print(response.read().decode())
else:
    raise SystemExit("usage: demo_api.py serve|check")
```

The file contains no token. The server listens only on loopback, accepts any
nonempty Bearer token and deliberately echoes the authorization header so you
can verify output redaction. Do not point the fixture at an external service.

Start its server in a separate terminal on device A and leave it running:

```sh
cd /path/to/atlas-api
python3 tools/demo_api.py serve
```

### Bind the credential and deliver it through the env

**Human:** in the original terminal, sign in with Infisical, register the
provider once, bind the token entry and map it into the Project's env:

```sh
infisical login
ctxferry provider add default --provider infisical --method personal \
  --backend-project <infisical-project-id> --environment dev
ctxferry provider login default

ctxferry secret bind demo-token --from 'infisical://default#DEMO_API_TOKEN'
ctxferry env set DEMO_API_TOKEN '{{secret.demo-token}}'
ctxferry secret status
```

Naming the personal provider `default` adopts the currently active `infisical`
CLI profile automatically. For headless hosts, CI or `secret import-env`, add a
`--method universal-auth` provider instead and supply `INFISICAL_CLIENT_ID` and
`INFISICAL_CLIENT_SECRET` through your protected launcher; see
[Infisical US Cloud](credentials.md#infisical-us-cloud).

`infisical://default#DEMO_API_TOKEN` names the key `DEMO_API_TOKEN` at path `/`
in the provider's default backend project and environment. `secret status`
should report `authenticated` and a retrievable entry without revealing the
value. Login stores the session in device A's OS credential store and never
synchronizes it.

Before the first run that delivers the token, review and enable execution trust
for this checkout on device A:

```sh
ctxferry trust preview
ctxferry trust enable --preview <trust-preview-token>
```

Check the env template, the binding and its provider locator. Execution trust
and grants are deliberately human decisions: running `trust enable` or `trust
grant` from inside an agent's shell is refused with `human-required`.

**Agent:** start a new session (so the injected context includes
`DEMO_API_TOKEN`), and with the fixture server running, ask:

```text
Run the Atlas demo API check and report whether the loopback API accepted the request.
```

The agent follows `atlas-rules` and runs the check through `exec`:

```sh
ctxferry exec --json -- python3 tools/demo_api.py check
```

The fixture echoes its request header, and the forwarded child output contains:

```text
{"authorization": "Bearer [REDACTED]"}
```

CtxFerry resolves the provider entry itself and delivers `DEMO_API_TOKEN` only
to the child process's environment. CtxFerry replaces delivered values in
forwarded stdout and stderr with `[REDACTED]`.

Redaction is not an operating-system security boundary: the child can read,
transform, print or transmit what it receives. Run only code you trust, and do
not ask the agent to demonstrate the raw value with `env`, `printenv` or a
custom script.

### Optional: try per-run approval (`--confirm-each-run`)

For high-privilege credentials such as database admin passwords, mark a binding
with `--confirm-each-run`:

```sh
ctxferry secret bind demo-token --from 'infisical://default#DEMO_API_TOKEN' --confirm-each-run
```

Ask the agent to run the demo API check again. `ctxferry exec` stops with
`approval-required` before touching the vault:

- **In interactive Pi (with `--hook` installed):** the CtxFerry extension
  verifies the pending request from `ctxferry trust pending --json` and opens a
  native Pi selector showing the Project, repo, directory, secret locator and
  exact `argv`. Choose **Approve this command once** (bound strictly to that
  directory and `argv`), **15 min**, **1 hour**, or **Deny**; Pi grants the
  lease and the agent retries in the same turn without switching terminals. You
  can also run `/ctxferry-approve` in Pi at any time.
- **In other harnesses:** run `ctxferry trust grant` (or `ctxferry trust grant
  --ttl 15m`) in your own terminal to review recent pending requests
  interactively and confirm with `y`—no need to copy the 24-character token.
  Or keep `ctxferry trust watch` open next to the agent: press `1` when the
  request appears, and the waiting command continues by itself.
  Claude Code and Codex can also ask in their own interface; see
  [Answer in Claude Code or Codex](credentials.md#answer-in-claude-code-or-codex).

Re-bind `demo-token` without `--confirm-each-run` and re-enable trust if you
prefer persistent delivery for the rest of the tutorial:

```sh
ctxferry secret bind demo-token --from 'infisical://default#DEMO_API_TOKEN'
ctxferry trust preview
ctxferry trust enable --preview <trust-preview-token>
```

## 4. Sync privately and establish device B locally

**Human on device A:** prepare Git and GitHub metadata authentication, then
verify the dedicated private destination. `sync enable` uploads nothing:

```sh
ctxferry sync enable --remote git@github.com:<owner>/atlas-context.git
```

Continue only when the response shows `state: "enabled"`,
`check.gitReachable: true` and `check.privacy: "private"`. Review the shared
source material and the export listed by `sync preview`. Copy its `previewId`
into the approval command:

```sh
ctxferry sync preview
ctxferry sync init --preview <sync-preview-id>
ctxferry sync status
```

Confirm `state: "synced"` and a `head` in the result. If you want future shared
edits on device A to push automatically in the background (and session hooks to
refresh on start), opt in on this device:

```sh
ctxferry sync auto on
```

`sync auto` stays `off` by default and applies only to the device where you
enable it. See [Opt in on one device](sync.md#opt-in-on-one-device).

The export includes the shared Context bodies (`atlas-rules` and
`atlas-handoff`), the Project with its env, the provider settings and the
SecretBinding locator. It excludes the token value, provider session, checkout
binding and path, and execution trust. Published Context is plaintext and
remains in repository history even after later deletion.

**Human on device B:** install the same CLI and make its own source checkout
available. Start with a fresh CtxFerry data root: do not copy device A's SQLite
catalog, WAL, locks, managed Git repository or credential store, and do not run
`init` first. Join the existing Workspace and subscribe to the Project:

```sh
ctxferry join git@github.com:<owner>/atlas-context.git --subscribe atlas-api
cd /path/to/device-b/atlas-api
ctxferry project bind --project atlas-api
ctxferry project list
ctxferry project inspect
```

A successful `join` also shows `state: "synced"`. `--project atlas-api`
attaches this checkout to the synchronized Project instead of creating a
duplicate.

Install the Skill and session hook on device B, check `doctor` (confirming
`Secure credential storage: available`), optionally opt into auto-sync, and
authenticate this device's own Infisical session:

```sh
ctxferry skill bootstrap install --hook
ctxferry doctor
ctxferry sync auto on   # optional
infisical login
ctxferry provider login default
ctxferry secret status
```

Execution trust begins as `not-enabled` on device B even though device A
enabled the same env. Login and trust never synchronize; every device approves
secret delivery locally, once per repository clone. You have two choices here:

- **Approve in terminal now (works for every harness):**
  ```sh
  ctxferry trust preview
  ctxferry trust enable --preview <device-b-trust-preview-token>
  ```
- **Or approve in Pi during step 5:** if you are using interactive Pi with
  `--hook`, you can skip `trust enable` here; when Pi hits `trust-required` in
  step 5, the extension pops up the full reviewed definition inside Pi so you
  can enable it in one selection.

## 5. Repeat the workflow on device B and verify automatic sync

**Human:** make sure `tools/demo_api.py` from step 3 is present in device B's
source checkout, then start its loopback server in a separate terminal:

```sh
cd /path/to/device-b/atlas-api
python3 tools/demo_api.py serve
```

**Agent:** open a new session in device B's checkout and ask:

```text
Read the atlas-handoff note and run the demo API check it describes.
```

The agent retrieves the synchronized note and runs the check through `exec`:

```sh
ctxferry context get atlas-handoff --json
ctxferry exec --json -- python3 tools/demo_api.py check
```

If you skipped `trust enable` on device B with Pi, Pi opens an approval dialog
showing the env template and Infisical locator; selecting **Enable on this
device (persistent)** enables trust and lets the agent retry immediately. You
should see the same `Bearer [REDACTED]` response.

### Verify ongoing sync between devices

Update `atlas-handoff` on device A:

```sh
ctxferry context put atlas-handoff \
  --title 'Atlas agent handoff' \
  --summary 'Loopback demo endpoint and check instructions (updated)' \
  --body '# Atlas agent handoff

The disposable API fixture listens only on 127.0.0.1:18080.
Run python3 tools/demo_api.py check through ctxferry exec.
Synced edit verified from device A.'
```

- **With `ctxferry sync auto on` on both devices:** device A pushes the edit in
  a detached background driver within a few seconds, and the next agent session
  on device B refreshes automatically via `context inject --auto-sync` (bounded
  to 3 seconds; if offline, local reads still succeed with a staleness note).
- **With auto-sync off:** run `ctxferry sync` on device A and then on device B.

Continue with [Context](context.md), [Credentials and execution
trust](credentials.md), [Env, Resources and exec](env-and-resources.md),
[Private sync](sync.md) and the [CLI reference](cli-reference.md) for scopes,
variants, Resource overrides, JSON automation and recovery procedures.
