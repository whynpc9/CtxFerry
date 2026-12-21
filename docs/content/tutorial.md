---
title: 'Tutorial: coding agents on two machines'
---

English · [简体中文](zh-CN/tutorial.md)

You use Claude Code, Codex, Cursor or Pi on two machines against the same
source project. Some private environment notes and agent instructions do not
belong in source Git, and an API credential should not be pasted into agent
chat. CtxFerry lets each agent discover the context you write and run commands
with an env whose secrets come from your vault, while you keep
control of publication, provider login and execution trust.

In this walkthrough, a human creates one shared note and one standalone API
credential reference on device A. A coding agent then finds that note and runs
a command that uses the token without handling it. Private sync carries the
note, the env and the credential reference to device B, where the human
establishes local login and trust before the agent repeats the workflow.

![Two device-local CtxFerry workspaces synchronize approved plaintext records through a private Git repository. Checkout paths, provider sessions, and execution trust stay local; credential values come directly from the external provider on each device.](assets/tutorial-flow.png)

CtxFerry synchronizes **development context and credential references**, not
credential values, provider sessions, checkout paths or execution trust. Shared
Context is plaintext in the dedicated private sync repository and its history.

## What you need

- Two macOS or Linux devices, each with Go 1.27.4 or a later compatible
  version, Git, Python 3 and a POSIX shell. The shell examples use `python3`.
- A CtxFerry source checkout to install the CLI, and one installed coding agent
  that reads `~/.agents/skills` or `~/.claude/skills`: Codex, Claude Code,
  Cursor or Pi. Bootstrap
  installs CtxFerry's Skill, not the agent itself.
- A disposable Git source project named `atlas-api`, with one checkout on each
  device. You will add the safe Python fixture below and distribute it through
  the project's ordinary source Git workflow. That source repository is
  separate from CtxFerry's sync repository.
- An Infisical US Cloud project with a `dev` environment and an entry named
  `DEMO_API_TOKEN` at path `/`. Give it a nonempty, URL-safe **disposable test
  value**, not a production credential. The loopback fixture accepts any such
  value. A Universal Auth identity needs read access, and each device needs an
  accessible operating-system credential store.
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

Next, install the built-in CtxFerry Skill for your agents. Add `--dry-run` first
if you want to see the writes:

```sh
ctxferry skill bootstrap install
```

This puts the Skill in `~/.agents/skills/ctxferry`, which Codex, Cursor and Pi
read, and links `~/.claude/skills/ctxferry` to it for Claude Code
(`CLAUDE_CONFIG_DIR` selects a custom Claude Code directory). It is the same
layout `npx skills add -g` produces, and it leaves your instruction files
untouched: it only prints a short block you can add to them. Rerun it with
`--instructions` to write that block, or with `--hook` to load your
[private AGENTS.md overlay](context.md#the-private-agentsmd-overlay) through
session hooks. Both cover the supported agents found on the device; Cursor has
no instruction file, so it needs
[its own hook](context.md#deliver-the-overlay-to-agents). Start a new agent session after installation so it
can discover the Skill.

**Agent:** from the `atlas-api` checkout, ask:

```text
Use CtxFerry to inspect this checkout. Tell me which context documents and env entries are available.
```

The Skill directs the agent to begin with:

```sh
ctxferry context show --json
```

At this point the Project exists but has no documents or env. If the
agent cannot find `ctxferry`, fix `PATH` in its environment rather than pasting
context into chat.

## 2. Add private agent context and let the agent discover it

A public build command belongs in source Git. This example instead records
private environment notes and personal agent instructions that are suitable
for your dedicated private sync repository but not for the source project.

**Human:** from the bound checkout, write one document:

```sh
ctxferry context put atlas-handoff \
  --title 'Atlas agent handoff' \
  --summary 'Loopback demo and credential conventions' \
  --body '# Atlas agent handoff

The disposable API fixture listens only on 127.0.0.1:18080.
Run python3 tools/demo_api.py check through ctxferry exec for credentialed checks.
Never print, encode, save or copy DEMO_API_TOKEN.'
```

The document syncs once you enable sync, and everything in it is agent-visible.
Keep content that must not enter any Git history on this device with `--local`.
See [Context](context.md).

**Agent:** start a session in the checkout and ask:

```text
Read the Atlas agent handoff with CtxFerry. Summarize the local demo and the rules for credentialed checks.
```

Under the hood, the Skill tells the agent to read the index first and then
retrieve only the document it needs, by name:

```sh
ctxferry context show --json
ctxferry context get atlas-handoff --json
```

`context show` returns the Project summary and document index, not document
bodies; `context get` returns the body.

## 3. Let the agent use an API credential without exposing it

The example uses a standalone credential: an API token needs no CtxFerry
Resource or route. It also uses a local fixture rather than a real third-party
API, so the walkthrough cannot modify production data.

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

**Human:** in the original terminal, describe the provider once, bind the
token's entry, and map it into the Project's environment:

```sh
ctxferry provider add team --provider infisical --method universal-auth \
  --backend-project <infisical-project-id> --environment dev
ctxferry secret bind demo-token --from 'infisical://team#DEMO_API_TOKEN'
ctxferry env set DEMO_API_TOKEN '{{secret.demo-token}}'
```

`infisical://team#DEMO_API_TOKEN` names the key `DEMO_API_TOKEN` at path `/` in
the provider's default backend project and environment. The env belongs to the
Project, so every checkout and device uses it. These commands record references
and do not read the entry's value.

**Human:** authenticate this device and inspect state without revealing the
value. Supply `INFISICAL_CLIENT_ID` and `INFISICAL_CLIENT_SECRET` through your
protected launcher, never in agent chat or a command line:

```sh
CTXFERRY_INFISICAL_PROFILE=team ctxferry provider login team
ctxferry secret status
```

The status should report successful authentication and a retrievable entry for
`demo-token`. Login stores the provider session in device A's operating-system
credential store; it does not synchronize it.

Before the first run that delivers the token, the human reviews and enables the
Project's env on this device:

```sh
ctxferry trust preview
ctxferry trust enable --preview <trust-preview-token>
```

Check the env template, the binding and its provider locator. Use the preview
token printed by this device. Provider authentication and execution trust are
deliberately human responsibilities; the Skill tells the agent to stop and ask
for these handoffs rather than perform them itself.

**Agent:** with the fixture server still running, ask:

```text
Use CtxFerry to run the Atlas demo API check. Report whether the loopback API accepted the request. Do not inspect, print, encode, save or copy DEMO_API_TOKEN.
```

The agent runs the command through `exec`:

```sh
ctxferry exec --json -- python3 tools/demo_api.py check
```

The fixture returns its request header, and the forwarded child output contains:

```text
{"authorization": "Bearer [REDACTED]"}
```

CtxFerry resolves the provider entry itself and delivers `DEMO_API_TOKEN` only
to the child process's environment. The agent does not need to read it or put
it in a command argument. CtxFerry replaces delivered values in forwarded
stdout and stderr with `[REDACTED]`.

Redaction is not an operating-system security boundary: the child can read,
transform, print or transmit what it receives. The Skill therefore prohibits
intentional secret reads, printing, encoding, file writes, copying and passing
values as command arguments. Run only code you trust, and do not ask the agent
to demonstrate the raw value with `env`, `printenv` or a custom script.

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

Confirm `state: "synced"` and a `head` in the result. The initial
`lastSyncAt` can be `null`.

The export includes the shared Context body, the Project with its env, the
provider settings and the SecretBinding locator. It excludes the token value,
provider session, checkout binding and path, and execution trust. Published Context is plaintext and remains in repository history even
after later deletion.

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
duplicate. `project list` should show one `atlas-api`, and inspection should
show device B's local path.

Install the Skill for the agents on this device:

```sh
ctxferry skill bootstrap install
```

Then establish this device's own provider session and trust:

```sh
CTXFERRY_INFISICAL_PROFILE=team ctxferry provider login team
ctxferry secret status
ctxferry trust preview
ctxferry trust enable --preview <device-b-trust-preview-token>
```

The trust preview begins as `not-enabled` even though device A enabled the
same env. Login and trust do not synchronize; every device makes these
decisions locally, once per repository clone.

## 5. Ask the agent on device B to repeat the workflow

**Human:** make sure the fixture from step 3 is present in device B's source
checkout, then start its loopback server in a separate terminal:

```sh
cd /path/to/device-b/atlas-api
python3 tools/demo_api.py serve
```

**Agent:** open a new session in device B's checkout and ask:

```text
Use CtxFerry to read the Atlas agent handoff, then run the demo API check it describes. Report the result without inspecting or printing DEMO_API_TOKEN.
```

The agent now has the same discovery and execution path as on device A:

```sh
ctxferry context show --json
ctxferry context get atlas-handoff --json
ctxferry exec --json -- python3 tools/demo_api.py check
```

You should see the same private note and another successful response with
`Bearer [REDACTED]`. The Project, its env and the credential reference match device
A; the Device ID, checkout path, provider session and execution trust are local
to device B. If the agent receives `authentication-required`,
`execution-definition-changed` or another handoff error, it must stop and ask
the human rather than reading the token or changing trust itself.

For later shared edits, run `ctxferry sync` on the editing device and then on
the other device. Local reads still work when sync is offline.

Continue with [Context](context.md), [Credentials and execution
trust](credentials.md), [Env, Resources and exec](env-and-resources.md),
[Private sync](sync.md) and the [CLI reference](cli-reference.md) for scopes,
variants, JSON automation and recovery procedures.
