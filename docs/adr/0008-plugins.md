# 0008: Plugins carry text and write nothing outside the catalog

- Status: accepted
- Date: 2027-01-01
- Builds on: [ADR 0003](0003-private-agents-overlay-and-minimal-execution.md) (`context inject`), [ADR 0006](0006-harness-registry.md) (delivery)

## Context

Every integration with a third-party tool adds to what each agent reads at session start. Users want to add one, switch it on where it helps, and get rid of it completely. The first case is T3OS: agents on the user's Mac and WSL machines should use dedicated T3OS machines, which are external devices like a printer.

Overlay documents can hold such text, and Skills can hold procedures, but:

- An overlay has no source, version, update or off switch.
- An installed Skill is a file in a directory that six harnesses and every Project share. It cannot be on for one Project only, and CtxFerry has no general uninstall for it.

## Decision

- A **plugin** is a package with a portable `plugin.json`, short context fragments and guides. CtxFerry reads its own part from `extensions["io.github.whynpc9.ctxferry"]`, refuses members it does not know there, and ignores other clients' parts.
- CtxFerry keeps only that text. Scripts, hooks and MCP servers in a package are not stored, and the preview names them.
- `context inject` renders the fragments of active plugins and one line per guide, after the user's overlays. Agents read a guide with `ctxferry plugin read`. Nothing is written into an agent's directory, so a plugin that is off leaves the context exactly as it was.
- A fragment can require device tags and settings. There is no condition on the harness, because injection does not know it in every delivery mode.
- Scopes (everywhere, a Project tag, a Project) only add. `plugin disable` refuses to remove a scope that another one would keep on. `plugin mute` switches a plugin off on one device.
- `plugin add` and `plugin update` show the full text and store it only with the token of that exact preview. Git sources are pinned to a commit. An agent may run them, as it may write an overlay.
- One plugin adds at most 1,500 characters and all of them 4,096. A plugin that does not fit is left out whole, and the context says so.
- Settings are plain text for agents. Values that look like credentials are refused.

## Consequences

- A guide is not a native Skill: there is no slash command, and an agent must follow the pointer. Procedures that need scripts stay Skills.
- Plugins do not reduce what MCP servers add to a context.
- In this version plugins stay on the device and out of workspace backups (schema v21). Syncing them needs new record kinds, which older binaries refuse, so it will be a separate, explicit step.
- Anything a plugin could run, such as an MCP server, would need approval on each device first.
