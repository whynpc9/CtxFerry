# Agent delivery for every harness: implementation review

This device › Agent delivery now lists every supported agent found on the device ([ADR 0006](../../adr/0006-harness-registry.md)). The matching design frame is `plans/desktop-reform/round-05/frames/28-device-agent-delivery.png`, drawn when only Claude Code and Codex were supported.

## Reviewed revisions

| Pass | Revision | Reviewer | Mean | Blocking |
| --- | --- | --- | --- | --- |
| 1 | `5c1bddf` | Kimi K3.1 Pro | 8.0/10 | None |
| 2 | `4ee25e9` | Kimi K3.1 Pro | 7.6/10 | None |

Pass 2 scores: typography 7, hierarchy 8, spacing 7, colour 8, icons 8, consistency 8, clarity 7.

The [screenshots](screenshots/harness-registry-4ee25e9/manifest.json) are of pass 2. They come from the running app on Linux (GTK 4 through WSLg) in an isolated workspace, so fonts and window frame differ from the macOS frames. macOS was not captured, and neither were Home and the Device Skills form, whose text also changed.

## Findings

| Finding | Pass | Result |
| --- | --- | --- |
| "Active delivery: both" reads as if every agent had both | 1 | Fixed in `4ee25e9`: "instructions and hooks" |
| "not reached yet" sounds like failed detection | 1 | Fixed in `4ee25e9`: "no delivery yet" |
| The summary is still an aggregate; a per-agent summary would be clearer | 2 | Open; the rows below it give each agent's state |
| "uninstall removes the Skill, the blocks and the hooks" is broader than the hook-only commands next to it | 2 | Open; existing wording |
| Labels, paths and commands wrap heavily in the compact window | 1, 2 | Open |
| Secondary text and paths are small and low-contrast | 2 | Open; shared styles |
| Some rows start below the fold in the compact window | 2 | Open; the page scrolls |
| "CtxFerry Skill · canonical" is unclear | 1 | Open; existing label |
