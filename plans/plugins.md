# Plan: plugins for CtxFerry

Status: proposed, 2027-01-01. Reviewed by GPT-6.3 Astra and Gemini 4 Neon over three rounds (rework, approve with changes, approve). The user approved it the same day and decided to treat T3OS machines as external devices, like a printer. Phases 1 and 2 are implemented; see [ADR 0008](../docs/adr/0008-plugins.md).

## Outcome

An integration such as T3OS becomes one package that the user can add, enable, disable, update and remove, and carry to every machine and every agent CtxFerry already reaches. Off, it adds nothing to an agent's context. On, its always-on cost is a few lines, and CtxFerry shows that cost.

Version 1 plugins carry instructions only. They do not register tools, so they do not shrink the tool lists that MCP servers already add to an agent.

## What "T3OS for all my agents" means here

T3OS is an operating system for a dedicated PC. It cannot be applied to the Mac or the WSL machine. The plugin covers the rest:

| Where | What the agent gets |
|---|---|
| A machine where a box is configured | The SSH names of the boxes, which work to send there (Linux-only builds, long unattended jobs, GUI work on a private screen), and a pointer to the handoff guide. |
| The box | Nothing. It is an external device, like a printer: it does not run CtxFerry or join the workspace, and it gets code and jobs from the other machines over SSH. |
| Any machine with the plugin on | Two guide pointers: `handoff`, and `setup` (build, check or repair a box). `setup` points to the upstream playbook and says it erases a PC, so it runs only when the user asks. |

## Main design choice: a plugin writes nothing outside CtxFerry

A plugin contributes text that `context inject` renders, and guides that agents read with `ctxferry plugin read`. It puts no file in an agent's directory.

- Turning it off is complete at the next session, with nothing to clean up.
- One plugin can be on for one Project and off for the next. Installed Skills cannot: six harnesses and all Projects share `~/.agents/skills`, and CtxFerry has no general `skill uninstall`.
- It reaches every harness that receives `context inject` today, with no work per harness.

The cost: a guide is not a native Skill. There is no slash command, and the agent must follow a pointer, as it does for reference documents now. Anything that needs scripts stays a Skill.

## Package

A Git repository or local directory:

```
plugin.json              name, version, description
context/*.md             short always-on fragments
skills/<name>/SKILL.md   guides: one self-contained Markdown file, with name and description in the front matter
```

CtxFerry's part sits under one `extensions` key in `plugin.json`, the portable manifest that Codex documents. Check its schema before freezing the format.

```json
{
  "settings": { "hosts": { "description": "SSH names of your T3OS boxes" } },
  "context": [
    { "file": "context/client.md", "when": { "settings": ["hosts"] } }
  ]
}
```

- `when` has two keys, and both must match: `deviceTags` (including the implicit `<os>` and `<os>/<arch>`) and `settings` (has a value). There is no condition on the agent, because CtxFerry does not know it in every delivery mode.
- Settings are short, single-line, non-secret strings that stay on the device. A fragment uses them as `{{hosts}}`.
- Everything else in the package, such as `mcp.json`, `hooks/` and scripts, is not stored, and the preview lists it as unused.
- Limits: 256 KiB stored per plugin, and 1,500 characters always-on, counting fragments and guide lines together.

## Commands

```
ctxferry plugin add <git-url|dir> [--subdir d] [--ref tag|commit]   preview, then --confirm <token>
ctxferry plugin enable  <name> [--project p | --tag t]   no scope: everywhere
ctxferry plugin disable <name> [--project p | --tag t]   no scope: every scope
ctxferry plugin mute|unmute <name>                       this device only
ctxferry plugin set     <name> key=value                 this device only
ctxferry plugin list | show <name>                       state, why it is or is not active here, characters
ctxferry plugin read    <name>/<guide>                   works outside a Project
ctxferry plugin update  <name> [--ref r]                 diff, then --confirm <token>
ctxferry plugin remove  <name>
ctxferry plugin share   <name>                           preview, then --confirm <token>
```

- Scopes only add. A plugin is active when it is enabled everywhere, for one of the Project's tags or for the Project, and not muted on this device. There are no negative rules, so there is no precedence. Disabling one Project of a plugin that is enabled everywhere fails and says to enable it by tag or Project instead.
- Without `--ref`, `add` pins the current commit of the default branch. Branch names are refused, as for Skills.
- The `add` and `update` previews show everything stored: every fragment, including ones whose conditions do not match this device, the conditions, every guide body, the settings and the cost. The token covers that exact content.
- Adding does not enable. Updates happen only when asked.

## Rendering and budget

- Plugin text follows the user's overlays, in one block that names each plugin and states that the user's own overlays win.
- Each active plugin gives its fragments and one line per guide: description and the exact read command. This also renders outside a Project.
- The whole block gets 4,096 characters, counted like the 10,000-character notice. Plugins render in name order. One that does not fit is left out whole, and one reserved line says how many were left out and names `ctxferry plugin list`.
- Enabling warns when the injection in the current directory would pass 10,000 characters.

## Sync and trust

- Two new record kinds: `plugin` (public Git source and commit, version, file digests; a local path or private Git URL is left out; the files are objects in the private remote, so other machines never contact the third party) and `plugin-scope` (one plugin enabled in one scope). Separate records keep edits in different Projects from conflicting. Settings and mute never sync.
- The review happens once, at `add` and `update`, on the machine where the user does it. Other devices use the pinned text after their next sync, as they do with synced overlays. A second approval per device would guard little: whoever can write a plugin record can already write an overlay that every device injects.
- This holds only while plugins are text. Anything that can run, starting with MCP servers, needs approval on each device, like Skills and `trust enable`.
- A plugin cannot run code, read a secret, add an auto-exec rule or change trust.
- Sharing is a one-way workspace upgrade: a binary that does not know the new kinds stops syncing with `unsupported-schema`, and removal leaves a tombstone that has the same effect. `plugin share` says so, names the minimum version, and the first time it needs a person, as `trust enable` does. Unshared plugins never enter the snapshot.

## Delivery

1. **Local plugins.** ADR 0008, glossary, package reader (the Skill importer's low-level checks, with its own tree rules), schema v21, rendering, commands, `doctor`, docs, and the T3OS plugin in `plugins/t3os`.
2. **Sync.** The two record kinds, `share`, conflicts, and mixed-version tests that include removal.
3. **Desktop.** Toggles, cost and preview. Placement goes through the design council.
4. **MCP servers, only when a real plugin needs them.** It needs per-harness config ownership, its own approval on each device, and a way to scope by Project. First candidate: the T3OS desktop server for agents T3OS does not set up.

## Not planned

Hooks, install scripts, commands during injection, secrets in plugins, SSH or network setup, a marketplace. Bitwarden, Infisical, R2 and the harness integrations stay in the binary: they handle secrets or delivery, and add nothing to agent context until configured.

## Other plugins

Native UI verification per device (Mac tools on the Mac, a handoff line on Linux). Review workflows and tracker conventions already work as tag overlays; a plugin adds only the switch, updates and sharing.

## Done when

- Phase 1: with the T3OS plugin enabled and `hosts` set, sessions in Claude Code and Codex show the client text. Disabled, `context inject` prints exactly what it printed before.
- Phase 2: a plugin shared from WSL works on the Mac after a sync, without contacting the source. An old binary stops syncing safely and loses nothing.
- An agent asked for a Linux-only build proposes the box and reads `handoff`. A test SSH alias is enough for this. An actual handoff needs a T3OS box or its VM.
- Rendering makes no network call and writes nothing. The existing `--auto-sync` step is unchanged.

## Decided by the user

1. An agent may run `plugin add` and `update` after showing the preview.
2. A T3OS machine stays outside the private workspace and needs no CtxFerry.
