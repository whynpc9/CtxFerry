# Context storage and query contracts

[ADR 0002](../adr/0002-profile-environments-and-topology.md) replaced
UUID-addressed Project notes and agent-disclosure modes with named documents in
scopes. Disclosure policy and the Task index are gone.
[ADR 0003](../adr/0003-private-agents-overlay-and-minimal-execution.md) added
overlay documents (`overlay: true`), which `context inject` prints whole at
agent session start, global scope first, then tags, then the Project, then
device scope; synced before local within a scope, then by name.
[ADR 0008](../adr/0008-plugins.md) adds a `## Plugins` block of active plugins
after the overlay documents (up to 4,096 characters) and before the
`## CtxFerry` live facts block.

## Names and scopes

A ContextDoc has a `name`: a lowercase slug of at most 63 characters, unique among
the live documents of one scope. The scope is `project` (the resolved Project),
`tag:<name>` or `global` (the Workspace). `context put <name>` is an upsert
within one scope. A nil title or summary keeps the current value; a new
document's title defaults to its name. Every lookup also accepts the document's
UUID in place of its name, which `context restore` requires.

`get` without `--scope` searches the Project scope, then each of the Project's
tags, then global, and returns the first match. A Project document therefore
overrides a tag or global document with the same name. `search` and `show`
consider the same visible scopes.

`--local` stores the document with `local-only` storage. It never enters the
sync export. Every other document is shared and published in full. The internal
policy keeps `agentDisclosure: "full"` for schema compatibility. No CLI response
hides a body or summary.

## Writes

Each successful change creates UUID revision and operation IDs; clocks do not
determine revisions. An unchanged put returns `changed: false` and writes
nothing. `--if-revision` is optional. A stale value fails with
`revision-conflict`, with the current revision in `error.details`. A record in
conflict refuses ordinary edits until it is resolved.

Titles are one line of at most 1024 bytes and summaries plain text of at most
4096 bytes. Bodies are valid UTF-8 Markdown of at most 1048576 bytes, stored in
`context_bodies` in the same transaction as the `records` metadata, which is
limited to 262144 bytes. Oversize or invalid input fails before mutation.

## Reads

`search` takes 1 to 1024 bytes of literal AND terms, never raw MATCH syntax. It
returns at most 100 entries with a cursor. The FTS5 index is derived and covers
names, titles, summaries and bodies. Documents of unsubscribed Projects are not
indexed.

`show` is the agent landing page. It never returns bodies. Page 1 contains the
Project, environment (with the env variant that applies), topology, the
execution index (env names and variants) and the other devices, followed by
Resource and document indexes. The combined response is limited to 8192 emitted bytes,
including the JSON envelope and newline or the text rendering. Index fields are
shortened at UTF-8 boundaries. Complete index entries are then removed until
the page fits. `truncated: true` and `nextCursor` indicate more entries, and
`context show --cursor <nextCursor>` continues the indexes. Pagination is a
live view, not a snapshot across writes. Required page-1 metadata that cannot
fit fails with `size-limit`.

No source-checkout files are written.
