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

## Gaps in the original capture

- An auto-exec rule cannot be edited in place; remove it and add the new one.
- Device context links each document to its Project's Context tab instead of editing it in place.
- The trust handoff (09), upload receipt (20), prune receipt (24) and delete review and receipt (25, 25b) are neither captured nor driven by a test.

## PR #88 macOS validation

The implementation under test was `005b2e56c0d0e8912b873c6c99151e0b21a246e8` on macOS 26.6.2 (arm64). The production build opened the native Welcome window with **Create** and **Join** in a fresh isolated data directory. The `desktop_smoke,ctxferry_test` build drove the five destinations with synthetic Workspaces, a private Git fixture and a local fake object store. MyGo captured 27 wide images at 2560×1536 and four compact images at 2048×1296, including the native backing scale.

- The device overlay saved in Context stayed local. Injection read back the saved overlay, the peer did not receive it, and the publication queue count stayed unchanged.
- A named result opened in Library from Runs even when a previously set name filter hid that result.
- With the synthetic `atlas-api` Checkout directory temporarily moved aside, Device context still listed the saved overlay, and Endpoint overrides showed both `atlas-api/postgres-primary` and `atlas-web/web-preview`. The subscribed `atlas-web` Project had no bound Checkout.
- Deleting the reviewed local-only `deploy` version produced a native receipt with the catalog record deleted, no hosted page, and blobs marked as garbage. The CLI confirmed that the two other versions remained.
- The Environment trust review opened the terminal handoff for the changed staging definition. Re-enabling trust itself remained a terminal step.
- The Shims turn-off handoff displayed the absolute synthetic `.zshrc` path. Store displayed synthetic provider references and the replacement command.

The standard and `ctxferry_test` desktop test suites passed, along with `internal/app` and `internal/cli` tests, `go vet` for both modules and a Windows desktop cross-vet. Four focused CLI integration tests verified run capture, upload retry and retention, the shim lifecycle, and device endpoint resolution. Windows PowerShell profile redirection did not run on this host.

After saving an overlay in Context, directly selecting Resources or Credentials in the Project tab bar leaves the Context **Saved locally** receipt visible. The updated guide images use fresh launches so each shows the intended inspector. The Desktop upload and prune receipts, hosted-page deletion, and integration with a real provider and store remain outside this run's coverage.

The initial English and Chinese guide update prepared these three native captures. For this revision, Resources and Credentials were taken after a fresh launch to show each inspector without a prior overlay receipt.

| Guide screenshot | Fixture state | Matching design frame |
| --- | --- | --- |
| [Resources](../../content/assets/desktop-resource-endpoints.png) | Shared URI and device endpoint override for `postgres-primary` | [12](../../../plans/desktop-reform/round-05/frames/12-resources-override.png) |
| [Credentials](../../content/assets/desktop-credential-bindings.png) | Staging uses `postgres-primary:password`; provider authentication and entry readability are unknown | [13](../../../plans/desktop-reform/round-05/frames/13-credentials-checks.png) |
| [Shims](../../content/assets/desktop-device-shims.png) | `go` is unrouted and the turn-off handoff is expanded | [27](../../../plans/desktop-reform/round-05/frames/27-device-shims.png) |

Kimi K3.1 Pro independently checked the three guide PNGs against those frames and the fixture states for `005b2e5`. It confirmed that the English and Chinese captions match the screenshots, the command and status text is readable, and all three original PNGs match the capture hashes. It found no publication blockers.

### Full macOS capture review

Kimi K3.1 Pro also inspected all 31 runtime captures and 44 Round 05 design frames for `005b2e56c0d0e8912b873c6c99151e0b21a246e8`.

| Dimension | Score |
| --- | ---: |
| Typography | 8.4 |
| Hierarchy | 8.3 |
| Spacing and density | 7.6 |
| Color and contrast | 8.8 |
| Iconography | 8.6 |
| Consistency and polish | 7.4 |
| Clarity | 7.3 |
| Overall | 8.06 |

| Severity | Frames | Finding |
| --- | --- | --- |
| Medium | 12, 13, 14 | The Context overlay receipt remains on Resources, Credentials and Runs & artifacts after a tab switch. |
| Medium | 02, 15, C1, C3 | The **Page published** label can be confused with Sync publication of the artifact record. The guides now explain where each status is shown. |
| Low | 15 | Wide Library rows truncate some artifact names and metadata. For example, `latency-bench-results` appears as `latency-benc…`. |

The reviewer advised holding macOS captures 02, 06 and 15 for guide use. The initial guide update kept the existing captures for those screens and used separately reviewed fresh-launch captures for Resources and Credentials. The 32-DIP reduction in captured height on macOS leaves some content below the fold, where the page can still scroll.

### Verification after the fixes

Implementation revision `b13b35b5811195faac027cff468354487264284f` addressed all three findings:

- Changes through the Project tab bar and cross-links now clear the previous tab's notice and environment receipt. The regression test saves a Context overlay, then verifies that the notice disappears on Resources.
- Home, Library and upload receipts refer to **Hosted page live**. Sync uses publication language for the artifact record in the shared Git history.
- Library rows wrap the full artifact name, version prefix and metadata. The date and time remain visible in the wide table.

The isolated macOS capture produced 31 images. It asserted that the save notice appears in Context and disappears after navigation to Resources, Credentials and Runs & artifacts. Wide and compact captures show the full `latency-bench-results` name and version prefix. The guides use the new Home, Environment, Resources, Credentials and Library images. The capture script scrolls Home, Environment and Library to show the documented state.

A separate native check showed a 63-character artifact name with no separators wrapping in the Library table at both widths. The inspector title can abbreviate long names. The Reference field holds the full version reference.

Kimi K3.1 Pro passed the static visual recheck of `b13b35b5811195faac027cff468354487264284f` with no publication blockers. It verified the hashes of frames 02, 06, 12–15, C1 and C3 against the native capture manifest and confirmed all three fixes in the screenshots. Frame 06 shows the staging trust change from `debug` to `trace` alongside the `go test` rule. The bottom of the compact Library inspector's Created value falls below the captured viewport and was outside this static review.

### Upload review routing follow-up

Implementation `bf2e342ec387241e6416f1284c3a99410f71651e` uses the route's version ID to select the Uploads review. The desktop test follows Library links with Uploads both empty and already loaded, switches between two local versions, and checks that a cancelled review stays closed after refresh.

The macOS capture opened `deploy@3f781542` from Library and showed the same version in the Uploads list and preview. Cancel closed the preview and left the artifact on the device with an empty upload queue. Frame 19 has SHA-256 `f8f22996584a4b65ce5674ea9af411e6d97acde790d521de32e9e6a0a49c5a86`. The run used an isolated synthetic Workspace and a fake store.

The macOS images in the desktop guides are 1280×768 exports of the 2560×1536 captures. The review manifests identify the original captures by hash.
