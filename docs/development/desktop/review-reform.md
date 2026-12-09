# Desktop reform implementation review (ADR 0004 and 0005)

The desktop was rebuilt from the round 5 design selected in the [desktop reform council](../../../plans/desktop-reform/COUNCIL.md). It has five destinations: Home, Projects, Artifacts, This device and Sync. The specification is [desktop-information-architecture.md](../../../plans/desktop-information-architecture.md).

## Tested revisions

The working tree was not committed between rounds. Each revision is a snapshot commit of the whole working tree, with parent `2d44276`, made with a temporary index. Each built the captured binaries.

| Pass | Revision | Reviewer |
| --- | --- | --- |
| Initial capture and review | `d322541f8fdd1886e425bc87627f3c06027c3389` | K3.1 Pro |
| Fixes, recapture and recheck | `584953b04ac8718d53594f95f26a6609faa57b9f` | K3.1 Pro (same session) |
| Fixes, recapture and final recheck | `ff77920d8ce02c8a440d2745d2d91d1ae8fc02b9` | K3.1 Pro (same session) |
| Final minor fix and capture | `10634650436866cabb4116eb0c6d079f6885b254` | Not rechecked; verified in capture `10` |

The final capture is in [screenshots/reform-1063465](screenshots/reform-1063465). Its [manifest](screenshots/reform-1063465/manifest.json) records each image's data state and SHA-256, and the fixture.

## Capture

`cmd/ctxferry-desktop/capture_redesign.py` builds the CLI and a `desktop_smoke` desktop. It creates two isolated synthetic Workspaces through real CLI operations, and drives the running MyGo windows at 1280×800 and 1024×680 through native automation. The fixture includes:

- one real Context conflict;
- the auto-exec rule `go test`, with shims enabled but not on PATH;
- trust enabled for `staging`, then invalidated by a peer's synchronized `LOG_LEVEL` edit (`execution-definition-changed`);
- a device-local endpoint override;
- an R2-compatible fake store behind an Access-style login, with its keys in a synthetic Bitwarden entry;
- a published report page, a failed `exec --run` with collected results, and a trace kept on this device.

No real provider, store or user Workspace was accessed. The capture asserts that the provider session sentinel never appears in the accessibility tree.

Frames 01 (migration), 03, 08, 09, 16, 19, 20, 22, 24, 25 and 25b have no capture, because this fixture does not reach those states. Tests cover some of them: the rule receipt (08) in `TestAutoExecRuleThroughReview`, and the upload review and a refused upload (19) in `TestNavigateSkillsAndArtifacts`. The rest have no test either.

## Independent review

### Initial review (`d322541`)

| Dimension | Score |
| --- | ---: |
| Typography | 7.8 |
| Hierarchy | 7.0 |
| Spacing and density | 6.5 |
| Color and contrast | 7.9 |
| Iconography | 7.7 |
| Consistency and polish | 6.4 |
| Clarity | 6.2 |

Unrounded mean: `99/14 = 7.0714…`.

Round 5's outstanding council findings were rated as follows:

- 02/15/C3: resolved ("Page published", with the last site check beside the readership claim).
- 27/C4: resolved.
- C1: resolved.
- 25b: not demonstrated.
- 18: partly resolved.
- 23/33: partly resolved.

### Findings and fixes

| # | Severity | Finding | Fix | Status at `ff77920` |
| --- | --- | --- | --- | --- |
| 1 | Blocker | Rule review said no Checkout had trust enabled while `staging` was enabled but changed (`07`) | `trustAffected` counts every enabled record, including `execution-definition-changed`; test `TestTrustAffectedCountsChangedRecords` | Resolved |
| 2 | Major | Compact Library hid the list (`C3`) | List and detail stay side by side; Contents folds into the name line | Resolved |
| 3 | Major | Wide rule review squeezed into a narrow column, actions clipped (`07`) | Frame 07 layout: input and "Trust on *device* after saving" left, preview right | Resolved |
| 4 | Major | Compact rule review left consequences below the fold (`C2`) | The checked rule collapses to one row above the preview; pinned action bar | Resolved |
| 5 | Major | Endpoint override "replaces" showed the effective URI (`29c`) | Shows the Resource's shared URI | Resolved |
| 6 | Major | A device-scope overlay was shown as Project-bound and legacy `--local` (`11`, `29b`) | Review and list say it applies to every Project on the device; legacy chip only for legacy records | Resolved |
| 7 | Major | Queue counts, filter and origin (`02`, `30`, `31`) | Counts were correct: the single pending record is the conflicted one, and a conflict is not also counted as waiting. Home's Attention items now open as cross-links, so Queue shows **Back to Home** | Resolved |
| 8 | Major | Context rows lacked storage (`10`) | A storage chip on every row | Resolved |
| 9 | Major | Retention lacked the `gc` handoff (`23`) | A Workspace `artifact gc` handoff, `--dry-run` first, described as totals | Resolved |
| 10 | Major | Agent delivery offered only a combined install; two rows had the same label (`28`) | Instructions or hook as alternatives, each with `--dry-run` first; rows labelled canonical, Claude and Codex | Resolved |
| 11 | Major | Project list lacked attention and a bind handoff (`04`) | Per-Project attention pill and a `project bind` handoff | Resolved |
| 12 | Major | Library had no Run filter (`15`, `C3`) | **Run** picker held in the route; Run → Library and Back keep it | Resolved |
| 13 | Major | Run provenance hid empty groups (`17`) | Revision shows clean or dirty; Resources and fixture inputs say none | Resolved |
| 14 | Minor | `legion-pc` listed under Other devices (`26`) | It was the peer device with the same hostname. Rows now show device IDs | Resolved |
| 15 | Minor | History size lacked the artifact-bytes note (`30`) | Note under the Repository facts | Resolved |
| 16 | Minor | Disabled buttons faint and inconsistent (`12`, `23`, `26`, `33`) | Disabled primaries keep a pale accent fill; secondaries a sunken fill; both use muted text at full opacity | Resolved |

The first recheck (`584953b`, mean `111/14 = 7.9286…`) left finding 7 partly resolved, pending the Back control. It also found one new minor issue: storage chips crowded the Context rows. Both were resolved at `ff77920`.

### Final recheck (`ff77920`)

| Dimension | Score |
| --- | ---: |
| Typography | 8.2 |
| Hierarchy | 8.1 |
| Spacing and density | 8.0 |
| Color and contrast | 8.4 |
| Iconography | 7.8 |
| Consistency and polish | 7.8 |
| Clarity | 8.0 |

Unrounded mean: `563/70 = 8.0428…`.

The final recheck found one new minor issue: Context summaries were truncated (`10`, `11`). Summaries now wrap to two lines on their own row. This was fixed at `1063465`, and capture `10` shows the full summary. The reviewer has not rechecked it.

## Implementation notes found during the build

- The rule input's visible caption had the same accessible name as the field. Automation `setValue` reached the caption, so the field stayed empty. The caption is now hidden from accessibility, and `TestAutoExecRuleThroughReview` drives the field.
- Store handoffs passed `--account ''` for an endpoint-only store. Empty flags are now omitted, and the grammar test checks both forms.
- Notices from one Project tab no longer persist on another.

## Known gaps

- An auto-exec rule cannot be edited in place; remove it and add the new one.
- Device context links each document to its Project's Context tab instead of editing it in place.
- The trust handoff (09), upload receipt (20), prune receipt (24) and delete review and receipt (25, 25b) are neither captured nor driven by a test.
