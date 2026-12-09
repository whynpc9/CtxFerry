# Desktop reform council

The design for the desktop reform after ADR 0004 and 0005, against [the functional specification](../desktop-information-architecture.md).

**Round 5 is the selected design.** The 5-round limit was reached and no round reached the 9.0 threshold on both seats. Round 5 has the highest minimum reviewer mean of all five rounds.

| Round | GPT-6.2 Astra · High | K3.1 Pro | Minimum | Average |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 8.4714 | 8.5714 | 8.4714 | 8.5214 |
| 2 | 8.7857 | 8.5714 | 8.5714 | 8.6786 |
| 3 | 8.7000 | 8.9714 | 8.7000 | 8.8357 |
| 4 | 8.7000 | 9.0429 | 8.7000 | 8.8714 |
| 5 | 8.8143 | 8.8429 | **8.8143** | 8.8286 |

## How the run worked

- **Designer and reviewers.** An Opus 5.5 design sub-agent rendered every round natively with MyGo v0.10.0, from a fixture in that round's directory. The reviewers were GPT-6.2 Astra (`codex exec -s read-only`, high reasoning) and K3.1 Pro (`kimi -p`). Each received the same blind brief: the proposal, the specification, the frame manifest and the rubric. Thresholds, earlier scores and the other seat's views were not included.
- **Frames.** Every reviewer inspected every frame in every round: 42 in round 1, 44 in rounds 2–5.
- **Freezing.** Each round was frozen before review. Its archive and specification hashes are recorded in [council-run.json](council-run.json). The current tree includes 1× previews of the selected round. The original 2× frames and checksums are in the [frozen Round 05 commit](https://github.com/whynpc9/CtxFerry/tree/2d442767d88cb3d5271c5aa25cb5158c0c36fbc9/plans/desktop-reform/round-05). Rounds 1–4 were archived separately.
- **Gates.** Before freezing, every round passed `-check`, `-audit` and `-contrast` at both window sizes. Rounds 4 and 5 also passed `-margin`, which was added in round 4.
- **Scoring.** `.agents/skills/council/scripts/score.py` expects a Gemini seat. With two seats it never reports a fully scored round, so pass or fail was judged from the two means it prints.

## Specification changes made during the run

- **Journey 3.** Removing a synced rule restores the enabled definition, so trust reads `enabled` again without a new enable (`review` in `internal/app/trust.go`).
- **Home.** The site-check item appears when the store has a site and no check has run on this device.

## Outstanding findings on round 5

The implementation addresses these.

### Astra

- **02, 15, C3.** "Hosted page live" and "Readable by … people the Access policy admits" imply current knowledge. Say "Page published", and show the last privacy-check state beside the readership claim.
- **25b.** `artifact gc --dry-run` reports totals, not per-object eligibility. Describe the totals it returns, and keep this version's page status unconfirmed.
- **27, C4.** Put the `npm` PATH correction, relaunch and `shim status` directly under the `npm` row. Make "Turn shims off…" a secondary disclosure.

### K3.1 Pro

- **18.** Uploads lacks the Project filter, so "Upload all queued" is unscoped. Add the selector and scope the counts and the bulk action to it.
- **C1.** Compact Recent reports drop each report's Project. Keep the Project as secondary metadata.
- **23, 33.** Disabled "Preview prune" and "Write backup" labels are too faint. Darken the disabled text and keep the fill.

## Known gaps in the design

These are listed in [round-05/README.md](round-05/README.md):

- **Not drawn:** the edit and remove reviews on 06; the version-history list; Device Skills; and acceptance states that appear only as text (newer schema, refresh failure, a site check that `failed`, a stale prune).
- **Core reads that do not exist yet** but that frames assume: agent-delivery status, Workspace-wide artifact and upload listing, per-Checkout trust for Home, the last site check, and cache usage.
- **Required core change:** shims must be refreshed to the `ctxferry` CLI, not to the desktop executable.

[Selected proposal](round-05/README.md) · [Run record](council-run.json)
