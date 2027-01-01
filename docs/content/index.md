---
title: CtxFerry user guide
---

English · [简体中文](zh-CN/index.md)

CtxFerry gives coding agents on each machine your private `AGENTS.md`
overlay, project context and an environment for every command they run, without putting private notes or
secret values in source Git or agent command lines. A private Git repository
synchronizes shared context and credential references between machines; each
device keeps its own provider login and execution-trust decisions.

## Choose your goal

### Start here

- [Install and bind a checkout](getting-started.md): build the CLI from source,
  initialize a local workspace, and inspect a Project without network access.
- [Follow the coding-agent tutorial](tutorial.md): connect an agent on two
  machines, discover private Context and run a command with a vault secret.
- [Open the native desktop](desktop.md) to follow a conflict from Home to the
  queue, edit a Project’s env, rules and trust, manage plugins, or browse artifacts across Projects.

### Work in a project

- [Write and retrieve Context](context.md): write named documents at a scope,
  search them, and deliver your private AGENTS.md overlay to agents.
- [Run commands with env and Resources](env-and-resources.md): register
  services as URIs, set the env and its branch variants, and run commands with
  `exec`.
- [Use credential references](credentials.md): add providers, bind vault
  entries, inspect provider state, and approve execution on this device.
- [Install Skills and keep Artifacts](skills-and-artifacts.md): preview a Skill
  projection, publish reports to your own site, and record runs, results,
  traces and fixtures in Cloudflare R2.
- [Add plugins](plugins.md): give agents third-party instructions, such as how
  to use your T3OS machines, and turn them on only where they help.

### Work across devices

- [Publish and join private sync](sync.md): review plaintext scope, initialize a
  dedicated repository, join a second device, and choose foreground or
  background synchronization.
- [Resolve conflicts and recover data](recovery.md): compare record versions,
  restore one document, recover a local device, or restore shared history under
  a new epoch.

### Reference

- [CLI reference](cli-reference.md): look up global flags, output contracts,
  command syntax, and command-specific options.

### Troubleshooting

- [Diagnose local and sync state](diagnostics.md): interpret `doctor`, sync
  status, authentication evidence, and Resource endpoints without treating
  unknown state as success.

## Know the storage boundary

CtxFerry has three separate sources of truth:

- The **local catalog** holds device paths, unpublished work, cached data, and
  local-only records. It remains readable offline.
- The **private sync repository** holds explicitly shared records and eligible
  objects in plaintext. Repository access covers the whole workspace; a Project
  subscription is not an access-control boundary.
- The **external credential provider** remains the source of credential values.
  CtxFerry synchronizes references, not provider sessions or secret values.

Everything in a shared document, Resource or env template is published in
full. Review shared source material before publication, and keep anything
that must not enter private Git history on this device with `--local` or a
`resource override`.
