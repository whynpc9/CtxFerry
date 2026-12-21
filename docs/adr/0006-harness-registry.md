# 0006: One registry for agent harnesses

- Status: accepted
- Date: 2026-12-21
- Builds on: [ADR 0003](0003-private-agents-overlay-and-minimal-execution.md) (harness delivery)

## Context

Claude Code and Codex were named separately in hook installation, bootstrap, `doctor`, the desktop, Skill targets and the approval gate. In Pi, OpenCode, Gemini CLI and Copilot CLI the CtxFerry Skill was found, but the managed instruction block went to files most of them do not read, and no hook could be installed. `doctor` still reported delivery as available.

A second hook entry is not enough, because these harnesses differ in kind:

- **Mechanism.** Pi loads TypeScript extensions and OpenCode loads plugins. The others run a command.
- **Output.** Gemini CLI, Copilot CLI and Cursor each parse a different JSON object from the hook.
- **Working directory.** Cursor runs user hooks in `~/.cursor`, so the process directory says nothing about the Project.
- **Size.** Claude Code replaces hook output over 10,000 characters with a preview. Shell tools keep one end of long output.

## Decision

- `internal/app/harness_registry.go` holds one entry per harness: configuration directory, instruction files, session hook, output limit and environment markers. Everything else iterates it.
- A hook is either an entry in a shared JSON file or a whole file CtxFerry owns. An owned file carries a marker; one without it is never replaced or removed (`hook-file-collision`).
- `context inject --format <harness>` prints the harness's JSON. It takes the directory from the harness's environment or from the event on stdin, and then falls back to the process directory. `--dir` overrides both.
- The managed block goes in the file the harness reads now. For OpenCode without its own `AGENTS.md`, that is `~/.claude/CLAUDE.md`: creating an `AGENTS.md` would hide the user's `CLAUDE.md` from it.
- Bootstrap serves Claude Code, Codex and every harness whose configuration directory exists. `--agent` selects harnesses instead. Cursor's hook needs `--agent cursor` or `hook install cursor`, because some versions drop the returned context.
- A context over 10,000 characters is bracketed by notices, so an agent that received a part can tell and read the rest. `doctor` warns when a registered hook would cut it.
- `exec` sets `CTXFERRY_AGENT` in its child when an agent runs it. The neutral environment otherwise hid the agent, and `ctxferry exec -- ctxferry trust grant` passed as a person.

## Consequences

- The JSON of `doctor`, `skill bootstrap` and `hook` changes: `agentDelivery.harnesses` replaces `instructions`, `hook` and `codexHook`, and bootstrap returns a `hooks` list.
- `skill bootstrap install --hook` registers more than Claude Code's hook when other harnesses are present.
- `--target agents` names `~/.agents/skills`. `codex` and the other harness names remain accepted.
- The Pi extension and OpenCode plugin run inside those programs and depend on their plugin APIs. They were checked with Pi 1.10.0, OpenCode 1.19.6 and 2.6.6, and the Gemini hook with Gemini CLI 0.74.1. The Copilot CLI and Cursor hooks follow the vendors' documentation and were not run.
