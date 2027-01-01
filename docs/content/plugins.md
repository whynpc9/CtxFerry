---
title: Plugins
---

English · [简体中文](zh-CN/plugins.md)

A plugin adds third-party instructions to what your agents receive from
[`context inject`](context.md#the-private-agentsmd-overlay): a few lines at the
start of every session, and guides an agent reads only when it needs one. You
choose where it is on. While it is off, the context is exactly what it was
before. The [desktop](desktop.md#plugins) does the same on its Plugins page.

A plugin holds text only. CtxFerry does not store or run its scripts, hooks or
MCP servers, and writes nothing into an agent's own directories. For a procedure
with scripts, use a [Skill](skills-and-artifacts.md).

## Add a plugin

Preview it first. The preview prints all the text, including parts that do not
apply to this device, and the most it can add to a session:

```sh
ctxferry plugin add https://github.com/whynpc9/CtxFerry --subdir plugins/t3os
```

Repeat the command with the token from the preview to store exactly that text:

```sh
ctxferry plugin add https://github.com/whynpc9/CtxFerry --subdir plugins/t3os --confirm <token>
```

The source is a Git URL or a local directory. Git sources are pinned to a
commit: the default branch's current one, or the tag or full commit hash you
pass with `--ref`.

## Turn it on and off

Adding does not enable. Choose where the plugin is on:

```sh
ctxferry plugin enable t3os                       # everywhere
ctxferry plugin enable t3os --project my-project
ctxferry plugin enable t3os --tag web             # Projects with this tag
ctxferry plugin disable t3os                      # nowhere
ctxferry plugin mute t3os                         # off on this device; unmute undoes it
```

Scopes only add. To keep a plugin out of one Project, enable it for the others
by Project or tag instead of everywhere; `plugin disable` with `--project` or
`--tag` refuses when a wider scope would keep the plugin on there. A change
applies to new sessions, and enabling warns when the whole context here passes
10,000 characters.

Some plugins have settings, which stay on this device. They go into agents'
context, so values that look like credentials are refused. An empty value
clears a setting:

```sh
ctxferry plugin set t3os hosts="my-box, my-other-box"
ctxferry plugin set t3os hosts=
```

## See what it costs

```sh
ctxferry plugin list              # state here and characters
ctxferry plugin show t3os         # the exact text it injects here
ctxferry plugin read t3os/handoff # read one guide directly (works outside a Project)
```

One plugin can add at most 1,500 characters, and all of them together 4,096. A
plugin that does not fit is left out whole; the context, `plugin list` and
`doctor` say so.

## Update or remove

`plugin update` shows what changed and, like `add`, needs the token of that
preview. A plugin you pinned with `--ref` needs a new `--ref`. Updates never
happen by themselves.

```sh
ctxferry plugin update t3os
ctxferry plugin remove t3os
```

## Share with your other devices

A plugin stays on this device until you share it. Sharing uses your private
[sync](sync.md) repository, so the other devices never contact the plugin's
source.

**Update CtxFerry, including the desktop app, on every device first.** Once a
workspace has shared a plugin, a version without `plugin share` stops syncing
with `unsupported-schema` until you update it. It keeps its local work.

```sh
ctxferry plugin share t3os                      # preview
ctxferry plugin share t3os --confirm <token>
ctxferry sync
```

Run the first share of a workspace yourself, in your own terminal: an agent's
session refuses it. After that an agent may share a plugin too.

From then on:

- The plugin's text and where it is enabled are the same on every device.
  `enable`, `disable`, `update` and `remove` apply to all of them after a sync.
- Settings and `mute` stay on each device. Set `hosts` again on each one.
- A device that already had the plugin switches to the shared text and scopes,
  and keeps its settings and mute.
- Other devices inject the text without another review. You reviewed it when you
  added or updated it.
- A plugin from a local directory or an SSH address can be updated only on the
  device that knows the source, which is not shared.
- You can remove a shared plugin, but not unshare it.

If two devices update the plugin to different versions, or one updates it while
another removes it, sync reports a [conflict](recovery.md#resolve-a-record-conflict)
and shows both texts. Removing a shared plugin supersedes enabling it on another
device at the same time. If this workspace is not synced yet, nothing leaves
this device until you run `ctxferry sync enable`.

## Use T3OS machines from every agent

[T3OS](https://github.com/pingdotgg/t3os) turns a spare x86-64 PC into a
headless Ubuntu machine for agents. With the `t3os` plugin, agents on your other
machines use it like a shared printer: they send code over SSH, run a build or
test there, and bring the result back. The T3OS machine needs no CtxFerry and no
GitHub login.

On each machine whose agents should use it, check that `ssh <name>` works
without a password prompt. Then add the plugin as above, and run:

```sh
ctxferry plugin set t3os hosts=<name>
ctxferry plugin enable t3os
```

If you [share the plugin](#share-with-your-other-devices), the other machines need
only the SSH check and `plugin set`.

With several T3OS machines, list them all. A short note helps agents choose, and
they skip a machine that does not answer:

```sh
ctxferry plugin set t3os hosts="t3os-1 (32 GB RAM), t3os-2 (GPU)"
```

## Write a plugin

```text
plugin.json              the manifest
context/<name>.md        text for every session
skills/<name>/SKILL.md   a guide: one Markdown file with name and description in its front matter
```

`plugin.json` follows the portable [Agent Plugins](https://agent-plugins.org)
format. CtxFerry's part is under `extensions`:

```json
{
  "$schema": "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json",
  "name": "my-plugin",
  "version": "1.0.0",
  "description": "What it is for",
  "extensions": {
    "io.github.whynpc9.ctxferry": {
      "settings": { "host": { "description": "SSH name of the machine" } },
      "context": [
        { "file": "context/use.md", "when": { "settings": ["host"] } },
        { "file": "context/mac.md", "when": { "deviceTags": ["darwin"] } }
      ]
    }
  }
}
```

- CtxFerry refuses unknown members in `extensions["io.github.whynpc9.ctxferry"]`
  and ignores other clients' extensions.
- A file in `context/` is used only if the manifest lists it. Every condition in
  `when` must hold: `deviceTags` are tags of the device, including `<os>` and
  `<os>/<arch>`, and `settings` must have a value.
- `{{host}}` inserts a setting (one line of visible text, at most 200 bytes).
  The fragment must require it in `when`. Each use counts as 200 characters,
  the longest a setting can be, toward the 1,500.
- A guide must be complete in its one file, and its `name` must match its
  directory. Agents decide from the description whether to read it with
  `ctxferry plugin read <plugin>/<guide>`.
- The stored text may have 256 KiB. Hidden characters are refused.

## Next steps

- [Deliver the context to agents](context.md#deliver-the-overlay-to-agents)
- [CLI reference](cli-reference.md#plugin)
