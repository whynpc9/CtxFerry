# 0007: Approval requests, and who may answer them

- Status: accepted
- Date: 2026-12-30
- Builds on: [ADR 0003](0003-private-agents-overlay-and-minimal-execution.md) (approvals inside agent sessions), [ADR 0006](0006-harness-registry.md)
- Issue: [#98](https://github.com/whynpc9/CtxFerry/issues/98)

## Context

`exec` in an agent's session stops with `approval-required` or `trust-required` until a person runs `trust grant` or `trust enable` somewhere else. Pi has a dialog for this. In every other harness, over SSH and in a multiplexer, the user copies a token into a second terminal, and the conversation waits.

Three problems were in the way of anything better:

- **A retry invalidated the request being read.** A grant was checked against the time of the request, and each identical `exec` rewrote that time. If the agent tried again while a person was reading, the approval failed with `approval-stale`.
- **A denial left no trace.** Only the Pi extension remembered one, in memory. The agent's next attempt asked again.
- **Nothing recorded who approved what.** Once several surfaces can answer, that matters more.

Harness dialogs also turned out to be less than they seem. Claude Code, Codex and Cursor CLI let an MCP server ask the user to fill in a form (elicitation), but the host may answer for the user. Codex 0.180.0 without approvals or sandbox accepts an empty form and declines one with a choice, and shows neither. T3 Code accepts forms on Codex's behalf in full access. An accepted form therefore does not prove that a person saw it.

## Decision

### A request has an identity

- Each confirm-each-run request has an ID, `requestId` in `trust pending`. It stays the same while the command asks again and changes once the request is granted or denied. `requestedAt` is when it was last asked.
- `trust grant <token> --request <id>` and `trust deny <token> --request <id>` answer only the request that was shown, and otherwise fail with `approval-stale`. Without `--request` the token alone decides.
- A persistent-trust request is identified by its preview token, which already covers the whole definition. A request for a newer definition replaces the older one, but not a denial of it.
- Unanswered requests are listed for a day and then dropped.

### A denial holds for two minutes

`trust deny <token|preview>` refuses a request. For two minutes the same execution fails with `approval-denied`, without a new request and without reading a secret. After that it may ask again. `trust grant` without `--request`, and `trust enable`, override the denial of what they approve.

Dismissing a dialog, or letting it time out, is not a denial and is not stored as one. Neither is an answer the host gave by itself.

### The host's permission mode decides

This replaces the constraint in #98 that an agent can never approve itself silently.

- When the user has put a host in a mode that answers for them, CtxFerry takes that answer as the approval, so the conversation keeps going. The user opts in per harness by setting up the CtxFerry MCP server there.
- Such an answer covers one run: that exact command in that directory. It never opens a time window.
- Persistent trust stays a person's decision. It outlasts the conversation, and a definition synced from another device could otherwise start receiving secrets unreviewed.

### Decisions are logged by surface

`trust log` lists this device's decisions of the last 30 days: what was decided, for which command or definition, and through which surface, such as `cli`, `watch`, `pi-ui` or `exec-prompt`. A tool that asks on CtxFerry's behalf names itself in `CTXFERRY_APPROVED_VIA`. The log names the surface and not the user, because CtxFerry cannot tell a person's answer from the host's. It holds the command line, which `trust_leases` already stored, and like all trust records it is never synced or backed up.

### A watcher answers without a retry

- `trust watch` shows one request at a time in a terminal and answers it with a key. `trust watch --json` streams the same requests to a tool that shows them itself and answers through `trust grant`, `deny` or `enable`.
- While a watcher runs, `exec` and the shims wait up to 60 seconds for the answer. Without one they fail at once, as before. The limit stays below the two minutes after which common agent shells stop a command.
- A watcher holds an exclusive lock on `trust-watch.sqlite`, which a crash releases. `exec` tests it by reading, so waiting commands do not take each other for a watcher. Several watchers can run; one holds the lock and another takes over when it ends.
- A command that waited checks again before it runs. If its definition was replaced meanwhile, it fails with `execution-definition-changed` and does not ask about the old one.
- A key counts only when it arrives alone and after the request has been on screen for a moment. Typing meant for another pane, pasted text and arrow keys do not answer. The watcher asks the terminal to mark pastes and also requires 100 ms of silence around a key, because the size of one read does not tell a paste from a key. Enabling persistent trust takes two different keys.

### A harness's dialog asks about one command

- `ctxferry mcp` is an MCP server with one tool, `request_approval`. The agent passes only a token. Everything the dialog shows comes from the catalog.
- It serves harnesses whose dialogs were tested live, which the harness registry lists. Claude Code 2.1.358 shows every form, also without permission prompts, so it offers once, 15 minutes and 1 hour. Codex 0.180.0 may accept by itself, so it gets a form without choices, for one run. Cursor CLI declined the form without showing it and is not served.
- T3 Code shows Claude's form as a card with only Approve and Decline. Approve picks the choice whose value reads like `once`, so that value must stay. Accepting without any choice also covers one run.
- The dialog cannot enable persistent trust. Claude Code shows four lines of a form, each cut at the edge of the terminal, and Codex drops lines without saying so. Nobody could review a definition there.
- For the same reason the dialog is four lines with the command last, and leaves out the middle of a command over 1000 characters, saying how much.
- `decline` and `cancel` approve nothing and are not logged, because the host may have sent them.
- When the request is answered somewhere else, the server withdraws the form. When the harness gives up on the tool call but leaves the form open, a late answer still counts.
- The server speaks the MCP versions with an `initialize` handshake, `2025-06-18` and `2025-11-25`. Clients of the later stateless version fall back to it.

### Delivery

1. The request record above (schema v20).
2. `trust watch`, and the wait in `exec`.
3. `ctxferry mcp`, for Claude Code and Codex. Other harnesses follow once their dialogs are tested.

## Alternatives rejected

- **`PreToolUse` with `permissionDecision: "ask"`.** The hook never learns the answer, so it cannot issue a grant. Codex parses `ask` and continues the call anyway.
- **Refusing answers a host gives automatically.** CtxFerry cannot detect them reliably, and it would stop the conversations users chose not to have interrupted.
- **An MCP library.** One tool over a pipe needs a few message types. The Go SDK would add dependencies to the CLI for them.
- **A daemon.** The catalog already carries requests between processes.

## Consequences

- Schema v20 adds `request_id` and `denied_at` to `trust_leases`, `denied_at` to `pending_trust_reviews`, and the `trust_decisions` table. Requests pending at the upgrade receive an ID and stay valid.
- `CTXFERRY_APPROVED_REQUESTED_AT` is gone. A Pi extension installed before this version can still grant, without pinning the request; `hook install pi` updates it.
- An agent has the user's rights. It can unset the variables that mark its session, name any surface, drive a terminal, or start `ctxferry mcp` and answer it. As in ADR 0003, approvals are a guard rail and not a security boundary. The log makes a self-approval easier to notice.
