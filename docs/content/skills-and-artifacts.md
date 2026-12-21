---
title: Skills and Artifacts
---

English · [简体中文](zh-CN/skills-and-artifacts.md)

Skills are pinned packages projected into an agent's user-level directory.
Artifacts are immutable bundles of files (reports, results, traces and
fixtures) kept in your own Cloudflare R2 bucket, outside Git. Both require
explicit selection; neither one watches a source directory.

## Import and preview a Skill

After `ctxferry init`, choose one local directory containing `SKILL.md`. Its
YAML frontmatter must declare a valid lowercase `name`, which becomes the
install directory name:

```yaml
---
name: example
license: MIT
---
```

Import the directory and preview the installation:

```sh
ctxferry skill add --local ./skills/example --json
ctxferry skill plan example --target agents --json
```

The add result records the source, content digest, license, file manifest, and
platform or executable requirements. The local snapshot remains independent of
later edits to the source directory. Import and installation do not execute
Skill scripts or post-install hooks.

The plan shows the exact target path, copy or symlink mode, intended writes, and
blocking issues without changing the target or local package state. A blocked
plan is still a successful query with `status: "blocked"`; inspect `issues` for
name collisions, external edits, missing dependencies, platform mismatches, or
recovery conflicts.

Apply only a plan you have reviewed:

```sh
ctxferry skill apply example --target agents --json
```

A successful result reports `status: "installed"`. Repeating apply is
idempotent. CtxFerry refuses unowned targets and externally edited installs,
and records ownership and content digests per device. If apply is interrupted,
run the same command again to resume the verified staged installation.

Copy is the default. Add `--symlink` to both plan and apply to link to the
verified local package; the operating system must permit link creation.
Targets are:

- `agents`: `~/.agents/skills`, which Codex, Pi, OpenCode, Gemini CLI, Copilot
  CLI and Cursor read. Each of those names, such as `codex`, works too.
- `claude-code`: `~/.claude/skills`, or `$CLAUDE_CONFIG_DIR/skills` when set to an
  absolute path.

Use `--target claude-code` in place of `agents` for Claude Code.

## Pin a Git source and manage changes

Git imports require a full commit hash or a tag under `refs/tags/`; a moving
branch is not accepted:

```sh
ctxferry skill add --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example --json
ctxferry skill plan another-example --target claude-code --symlink --json
ctxferry skill apply another-example --target claude-code --symlink --json
```

A tag records both its name and resolved commit. Use `--license` to override
frontmatter; an absent license becomes `NOASSERTION`. Repeat `--platform` and
`--depends-on <executable>` to declare compatibility requirements.

Preview an update or rollback before writing. Repeat the same target, mode, and
Git ref with the returned confirmation token:

```sh
ctxferry skill update example --target agents --json
ctxferry skill update example --target agents --confirm <confirmation> --json
ctxferry skill rollback example --target agents --json
ctxferry skill rollback example --target agents --confirm <confirmation> --json
```

The confirmation covers the exact pins and file additions, removals, digests,
and executable bits. If the source changes, preview again. The previous complete
version remains available locally for rollback. Updates and rollbacks preserve
copy or symlink mode and leave externally edited or unowned files in place.

### Share pins and selections

Sharing is a separate approval. Public Skills use a credential-free HTTPS Git
source and exact commit; private Skills package up to 1 MiB of selected files
for the private sync store:

```sh
ctxferry skill add --share public --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example
ctxferry skill add --share private --local ./skills/private-example
ctxferry skill group set global another-example
ctxferry skill group set project:my-project private-example
ctxferry skill group set capability:review another-example private-example
```

`group set` replaces that group's selection; pass no Skill names to clear it.
Groups can contain only shared pins. Publish or retrieve them through
[Private sync](sync.md), then preview a group on the receiving device:

```sh
ctxferry skill plan --group capability:review --target agents --json
```

Review and apply each desired Skill separately. Installation directories,
links, receipts, and update recovery remain device-local. A changed shared pin
does not rewrite an existing installation until you preview and confirm an
update. Pin conflicts require an explicit choice through
[Recovery](recovery.md#resolve-a-record-conflict).

### Add the global CtxFerry agent entry

The built-in bootstrap installs the `ctxferry` Skill at user level with the
layout `npx skills add -g` uses:

```sh
ctxferry skill bootstrap install --dry-run --json
ctxferry skill bootstrap install --json
```

| Path | Read by |
| --- | --- |
| `~/.agents/skills/ctxferry/SKILL.md` | Codex, Cursor, Pi, Gemini CLI, OpenCode, Copilot CLI and other agents that read `~/.agents/skills` |
| `~/.claude/skills/ctxferry` or `$CLAUDE_CONFIG_DIR/skills/ctxferry` | Claude Code; a relative symlink to the directory above, or a copy where symlinks are unavailable |

Open a new agent session after installing. Bootstrap writes
instruction files only with `--instructions`; see
[how agents receive the overlay](context.md#deliver-the-overlay-to-agents). Rerun install to refresh the Skill after upgrading CtxFerry, and use
`skill bootstrap uninstall` to remove both entries. Bootstrap replaces or
removes only Skills it installed; another `ctxferry` Skill at either path stops
it with `skill-name-collision` unless you pass `--force`. `npx skills list -g`
lists the installed Skill.

For another agent with shell access that reads repository instructions, add a
project `AGENTS.md` line telling it to run `ctxferry context show --json`
from the current checkout when it needs project context. The CLI workflow needs
no MCP configuration.

## Artifacts

An artifact is an immutable bundle of one or more files in a Project:

| Kind | For | In the browser |
| --- | --- | --- |
| `report` | Markdown or HTML written by you or an agent | rendered and hosted |
| `result` | evidence from a check: `*.trx`, JUnit XML, screenshots | a file index |
| `trace` | logs, traces, experiment output | no |
| `fixture` | samples and datasets other runs use as inputs | no |

The bytes go to an R2 bucket you own; [Private sync](sync.md) carries only a
small record (name, kind, size, run, device). Another device sees the record
after sync and downloads the bytes when you pull them. Reports are published
as static pages on a custom domain behind Cloudflare Access, so you can read
them in a browser on any device without keeping a machine online. See
[ADR 0005](https://github.com/whynpc9/CtxFerry/blob/main/docs/adr/0005-artifact-store-and-hosted-reports.md)
for the design.

### Set up Cloudflare

You need a Cloudflare account and a domain on Cloudflare. CtxFerry does not
create any of the following; do it once in the Cloudflare dashboard.

1. **Create two R2 buckets**, for example `ctx-blobs` for the bytes and
   `ctx-site` for the report pages. Keep them separate: the site's hostname
   must never serve raw blobs.
2. **Create an R2 API token** with *Object Read & Write* on both buckets. Save
   its access key ID and secret access key in your secret provider (Bitwarden
   or Infisical), as you would a database password.
3. **Connect `ctx-site` to a custom domain**, such as `reports.example.com`, in
   the bucket's *Settings → Custom Domains*, and leave its `r2.dev` public URL
   disabled.
4. **Protect the domain with Cloudflare Access.** In *Zero Trust → Access →
   Applications*, add a self-hosted application for `reports.example.com` with a
   policy that allows only you.
5. **Add a Response Header Transform Rule** for that hostname (*Rules →
   Transform Rules → Modify Response Header*) that sets:

   ```text
   Content-Security-Policy: sandbox allow-scripts allow-popups allow-forms
   X-Content-Type-Options: nosniff
   Referrer-Policy: no-referrer
   ```

   The sandbox gives every report its own opaque origin, so a page an agent
   wrote cannot read your other reports or your Access session.

Then configure the Workspace's store once, from any device. Each device reads
the token through its own provider login:

```sh
ctxferry artifact store set --account <32-hex-account-id> --bucket ctx-blobs \
  --access-key-id-from bitwarden://team/<item-id> \
  --secret-access-key-from bitwarden://team/<other-item-id> \
  --site-bucket ctx-site --site-url https://reports.example.com/
ctxferry artifact store check
```

`check` writes, reads and deletes a probe object in the blob bucket, then
requests a canary file from the site without credentials. The site counts as
`protected` only when it refuses the request or redirects to a login on another
host. A `public` or `unverified` site is never published to: reports are still
stored and can be pulled or opened locally. CtxFerry repeats the site check
before publishing when the last passing check on this device is more than a
day old.

The site bucket and URL are optional. Without them, artifacts sync between
devices but have no browser URLs.

### Publish a report

```sh
ctxferry artifact add docs/reports/architecture-review.md --summary "Module depth review"
```

The command uploads the file and prints its URL, such as
`https://reports.example.com/r/<id>/architecture-review.html`. A directory works
too: its Markdown files are rendered, other files (images, CSS, an `index.html`)
are copied, and links between `.md` files point to the rendered pages. Mermaid
diagrams render in the browser.

Every version keeps its own URL. These pages always point to the newest:

- `https://reports.example.com/p/<project>/latest/<name>.html`: the newest version of a name.
- `https://reports.example.com/p/<project>/index.html`: the Project's published reports and results.
- `https://reports.example.com/index.html`: all Projects.

`--kind` defaults to `report` for one `.md` or `.html` page (or a directory
with one) and to `result` for anything else. `--name` sets the series name,
which defaults to the first path without its extension.

Artifacts are stored as written, so `artifact add` checks what it captures:

- Hidden files and directories inside a directory, such as `.env`, are left out
  and listed in the result. `--include-hidden` stores them, except `.git`; a
  hidden path you name yourself is always taken.
- A private key or an API token in a text file, or a credential-like field in
  an env file, stops the capture with `secret-detected`. Remove it, or pass
  `--accept-file <path>` with the file's path in the bundle once you have
  checked it. Credential-like fields elsewhere are only listed.

The check recognizes common formats and does not read binary files, archives or
UTF-16 text. It does not replace reviewing what you publish.

### Record runs from `exec`

Wrap a command with `--run` to record it, with its exit code, variant, Git
revision, branch, uncommitted changes and device:

```sh
ctxferry exec --run --label ofd-regression --capture-output \
  --collect 'TestResults/**/*.trx' -- dotnet test
```

- `--collect <glob>` (repeatable, relative to the Project root; `**` matches
  any directories) bundles matching files into a `result` artifact named
  `<label>-results`, even when the command fails. Wildcards do not match hidden
  names; write the dot, as in `.out/*.json`.
- `--capture-output` keeps the output `exec` forwarded, with delivered secrets
  already replaced by `[REDACTED]`, as a `trace` artifact named
  `<label>-output`.
- The child receives `CTXFERRY_RUN_ID`, so `ctxferry artifact add` inside it
  attaches to the run.
- A capture with credential-like content is kept on this device with a warning
  instead of being uploaded. After checking it, run
  `ctxferry artifact push <ref>`.

With `--json`, the final `result` event carries `runId`, the stored
`artifacts` and any `warnings`. Capture never changes the command's exit code.
Browse runs with `ctxferry run list`, `run inspect <id>`, and record a
conclusion with `run note <id> --summary "…"`.

### Use fixtures on another device

```sh
ctxferry artifact add ./samples --kind fixture --name ofd-samples
# on any device, after sync:
ctxferry exec --artifact samples=ofd-samples -- dotnet test
```

`--artifact <k>=<ref>` downloads and verifies the newest version of the name
into a temporary directory, exports its path as `CTXFERRY_ARTIFACT_<K>`, records
it among the run's inputs, and removes the directory when the command ends.

### Find and retrieve artifacts

```sh
ctxferry artifact list --latest            # newest version of each name
ctxferry artifact list --kind trace --name ofd-regression-output
ctxferry artifact inspect ofd-regression-results
ctxferry artifact pull ofd-regression-results --to ./results
ctxferry artifact open architecture-review
```

A reference is a name (its newest version), `<name>@<id-prefix>` or a full ID.
`pull` downloads into the local cache, verifies every SHA-256, and writes the
bundle into a new directory; it never overwrites. `open` prints the hosted URL,
or with `--local` (and for unpublished reports) renders a local copy and prints
its path.

`ctxferry context inject` lists the newest five artifact names in its
`## CtxFerry` block, so an agent on another device knows where to continue.

### Uploads, offline work and local artifacts

`artifact add` and `exec --run` upload immediately. If the store is
unreachable or not configured yet, they still succeed: the artifact stays in
the local cache as `queued`, and the command prints a warning. `ctxferry sync`
and `sync serve` upload queued artifacts before each round; `artifact push`
does it now. The record reaches other devices only after its bytes are stored.

`--no-wait` queues without trying. `--local` keeps an artifact on this device
only; `artifact push <ref>` uploads it later.

The local cache holds up to 5 GiB and evicts the least recently used files;
set `CTXFERRY_ARTIFACT_CACHE_BYTES` to change that. Artifacts that have not
reached the store are never evicted.

### Encrypt artifacts

To keep artifacts unreadable to Cloudflare, generate an age key pair
(`age-keygen`), save the `AGE-SECRET-KEY-1…` identity in your secret provider,
and add it to the store configuration (`set` replaces the whole configuration,
so repeat the other flags):

```sh
ctxferry artifact store set … \
  --encryption-recipient age1… --encryption-identity-from bitwarden://team/<item-id> \
  --encrypt-by-default
ctxferry artifact add traces/ --kind trace            # encrypted by default
ctxferry artifact add report.md --no-encrypt          # published to the site
```

Without `--encrypt-by-default`, pass `--encrypt` per artifact. Each file and
the file list are encrypted before upload. The synced record still shows the
artifact's name, kind, file count and total size. Encrypted reports are never
published to the site; read them with `artifact open --local` or `pull`. If the
identity is lost, its artifacts cannot be decrypted.

### Delete and reclaim storage

```sh
ctxferry artifact delete ofd-regression-output@3f2a91c0
ctxferry artifact prune --kind trace --older-than 30d               # preview
ctxferry artifact prune --kind trace --older-than 30d --preview <token>
ctxferry artifact gc --dry-run
ctxferry artifact gc
```

`delete` removes one version and its pages. `prune` deletes exactly the set its
preview showed. Deleted artifacts' bytes stay in R2 until `gc`, which removes
blobs that no artifact references and that are older than 7 days, since
another device may have uploaded them for an artifact it has not published yet.
`gc` syncs first, so it knows every artifact other devices published, and stops
if that sync fails.

### Upgrade from earlier versions

Before this design, artifact bytes were stored in the sync Git repository. The
upgrade turns each registration on this device into a local artifact with its
run; nothing is uploaded until you configure a store and run:

```sh
ctxferry artifact push --all-local
```

Old-format artifact records leave the current sync snapshot after the first
sync on an upgraded device, but **Git history keeps their bytes**. Upgrade
every device: an older CtxFerry cannot read the new records.
