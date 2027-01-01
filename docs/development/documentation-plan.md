# User documentation plan

The product landing page links to the guide at `/CtxFerry/docs/`. The guide
serves a developer connecting coding agents to a private AGENTS.md overlay,
project context and Project env on one or more devices. Human-facing examples use readable
output; the installed Skill uses JSON for agent tool calls.

| Navigation group | Page under `docs/content/` | What the reader should be able to do |
| --- | --- | --- |
| Start here | [index.md](../content/index.md) | Choose the next guide from a goal. |
| Start here | [getting-started.md](../content/getting-started.md) | Install the CLI from source, bind a checkout and inspect the result offline. |
| Start here | [tutorial.md](../content/tutorial.md) | Connect coding agents on two devices to private Context and run a command with a vault secret. |
| Start here | [desktop.md](../content/desktop.md) | Open Home, review an env change, find Catalog tools and trace the sync queue. |
| Work in a project | [context.md](../content/context.md) | Write and retrieve named documents, and deliver the private AGENTS.md overlay to agents. |
| Work in a project | [env-and-resources.md](../content/env-and-resources.md) | Describe Resources as service URIs, set the env and its variants, and run commands with `exec`. |
| Work in a project | [credentials.md](../content/credentials.md) | Add a provider, bind a vault entry, inspect provider state and review execution trust. |
| Work in a project | [skills-and-artifacts.md](../content/skills-and-artifacts.md) | Preview a Skill installation and register or retrieve an artifact. |
| Work in a project | [plugins.md](../content/plugins.md) | Add, enable, share, update, remove and write text-only plugins, including the built-in T3OS plugin. |
| Work across devices | [sync.md](../content/sync.md) | Review plaintext scope, publish to a private repository and join from a second device. |
| Work across devices | [recovery.md](../content/recovery.md) | Inspect a conflict, choose a resolution and distinguish local recovery from shared restore. |
| Reference | [cli-reference.md](../content/cli-reference.md) | Look up global flags, output contracts, command syntax and command-specific options. |
| Troubleshooting | [diagnostics.md](../content/diagnostics.md) | Interpret doctor and sync status, then choose a specific next check. |

Keep prerequisites next to the first command that needs them. Give examples an
observable result and link to the next task. Keep one home for each procedure.
Retain the existing English documentation language and verbatim desktop labels.

Use issues #1–32 for user intent, the README and existing guides for workflow
details, and the CLI, application code and tests for implemented behavior. Use
the desktop design frames to interpret the intended experience. Publish walkthroughs
of controls present in the documented revision and caption implementation
screenshots with their scenario. Record the revision and relevant issues in
this maintainer plan so the desktop guide can be revisited as features land.

The [v1 specification](https://github.com/whynpc9/CtxFerry/issues/1)
describes the intended audience. The [context read workflow](https://github.com/whynpc9/CtxFerry/issues/4),
[second-device workflow](https://github.com/whynpc9/CtxFerry/issues/8),
[execution trust](https://github.com/whynpc9/CtxFerry/issues/16),
[Skill installation](https://github.com/whynpc9/CtxFerry/issues/19) and
[artifact sharing](https://github.com/whynpc9/CtxFerry/issues/24) explain
why the guides call out plaintext publication, local trust and explicit
publication. [ADR 0002](../adr/0002-profile-environments-and-topology.md)
replaced Tasks, disclosure modes and layered configuration with Profiles,
named documents and scopes. [ADR 0003](../adr/0003-private-agents-overlay-and-minimal-execution.md)
replaced configuration and Profiles with overlay documents and Project env,
and Resource routing with service URIs and endpoint overrides.
[ADR 0008](../adr/0008-plugins.md) adds text-only plugins that render into
`context inject` and sync after explicit sharing.

The illustrated desktop guide follows the redesign merged in `2b43bdd`. Its
Home and Queue images are exact copies of frames 01 and 14 from the
[isolated native capture](desktop/screenshots/native-redesign-93bc2d0/manifest.json);
see the [implementation review](desktop/review-native-redesign.md). The
environment preview and Catalog images are frames 05 and 09 of the
[ADR 0003 capture](desktop/review-adr-0003.md). The Plugins page image is from
the [plugins capture](desktop/screenshots/plugins-58f8b7f/manifest.json); see
the [plugins page review](desktop/review-plugins.md).

## Mounting the guide in Nimbus

Mount these Markdown files under the collection's `docs/` directory and set
Astro's base to `/CtxFerry`. Then `index.md` becomes `/CtxFerry/docs/` and
`sync.md` becomes `/CtxFerry/docs/sync/`. Keep the product landing page at
the collection root. Register the five groups in the table above in sidebar order.

Use relative Markdown filenames in authored links so they open in a repository
checkout. In the site build, map links between sibling guide pages to their
published routes, including `index.md` to the guide root, and preserve fragments.
For example, `recovery.md#recover-one-devices-local-state` should keep its
fragment when it becomes a directory URL. Nimbus 0.19.2 leaves these filenames
in the rendered article by default. Its Markdown `hastPlugins` option supports
rewriting anchor destinations. Keep local image references relative to the
source page so Astro can bundle the images. Verify the links, fragments and
image sources in the generated HTML under the project base before publishing.
