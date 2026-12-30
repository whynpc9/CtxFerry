# Desktop approvals and sync

The desktop reads pending requests from the local catalog and loads past decisions only when a user opens the log. Reviewing a request, changing the duration, copying a command or closing the window leaves the request pending. A user runs the command in a separate terminal. See [ADR 0007](../../adr/0007-approval-requests-and-surfaces.md) and the [desktop specification](../../../plans/desktop-information-architecture.md).

## Evidence

The reviewed implementation is Git tree `2583270c8b8c4d0886cc4fb2be57785bc6a4f715` for `cmd/ctxferry-desktop` on repository base `da97a640ed646cee69125bce68dd145462dbfe65`. Each review used the exact desktop directory tree from a temporary index. After committing the same files, verify the directory with `git rev-parse HEAD:cmd/ctxferry-desktop`.

[The capture scenario](../../../cmd/ctxferry-desktop/capture_approvals.py) drove running MyGo windows on macOS arm64 with Go 1.27.4 and MyGo 1.0.0-beta.13. The validation agent used `gpt-6.1-terra` with high reasoning. Each run created a fresh HOME, data root, synthetic Project, loopback metadata server and local bare Git remote. The test CLI initialized a publication, enabled the base definition and denied an earlier command. A new base command and a staging definition remained pending before and after every desktop interaction. The CLI log still contained exactly the two original decisions. The synthetic Infisical provider `team` supplied backend project `atlas` and environment `dev`. The CLI reference `infisical://team/db#API_TOKEN` selected that project and environment, path `/db` and key `API_TOKEN`.

The [manifest](screenshots/approvals-2583270c/manifest.json) records each original PNG's dimensions, state and SHA-256, the 18 retained copies at logical pixel size, and the hashes of nine round 05 [design frames](../../../plans/desktop-reform/round-05/frames). The 1280×800 and 1024×680 windows produced 2560×1536 and 2048×1296 content images at 2× scale. Both app logs were empty. The guide and this review share four images.

| Flow | Native captures | Matching design |
| --- | --- | --- |
| Home | [Two pending requests](../../content/assets/desktop-home-attention.png) | 02 and C1 |
| Command | [Once](../../content/assets/desktop-approvals.png), [15 minutes](screenshots/approvals-2583270c/03-timed.png), [Deny](screenshots/approvals-2583270c/03b-deny.png) | 31 list and inspector, 09 terminal handoff |
| Persistent trust and history | [Definition](screenshots/approvals-2583270c/04-review.png), [two steps](screenshots/approvals-2583270c/05-preview.png), [log](screenshots/approvals-2583270c/06-log.png) | 09 and 31 |
| Agent configuration | [Ways to approve](../../content/assets/desktop-approval-methods.png), [per-agent files](screenshots/approvals-2583270c/08-delivery.png) | 28 |
| Sync | [Triggers on](../../content/assets/desktop-auto-sync.png), [off after CLI change and Refresh](screenshots/approvals-2583270c/10-sync-off.png) | 30 |
| Project entry points | [Environment](screenshots/approvals-2583270c/11-trust.png), [filtered requests](screenshots/approvals-2583270c/12-project.png), [Credentials](screenshots/approvals-2583270c/13-credentials.png) | 06, 09, 31 and 13 |
| Compact | [Once](screenshots/approvals-2583270c/C1-command.png), [one hour, scrolled](screenshots/approvals-2583270c/C2-timed.png), [Sync](screenshots/approvals-2583270c/C3-sync.png), [delivery](screenshots/approvals-2583270c/C4-delivery.png) | C1 and C4 |

Round 05 predates Approvals. The review used its list, inspector and terminal handoff patterns for the new page.

## Independent reviews

Each pass used a new read-only task configured for Kimi K3.1 Pro (`kimi-code/k3.1-pro`, maximum thinking). The provider reported the requested model and settings and returned each review with `executedModel=null`. The actual model ID could not be independently verified. No score threshold was specified.

| Dimension | Pass 1 | Pass 2 | Pass 3 | Pass 4 | Pass 5 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Typography | 8.4 | 9.0 | 9.1 | 8.7 | 9.1 |
| Hierarchy | 8.8 | 9.2 | 9.2 | 8.9 | 9.3 |
| Spacing & density | 8.2 | 8.9 | 8.9 | 8.6 | 9.0 |
| Color & contrast | 8.7 | 8.7 | 9.1 | 8.4 | 8.9 |
| Iconography | 8.8 | 9.2 | 9.0 | 8.8 | 9.1 |
| Consistency & polish | 8.8 | 9.1 | 8.2 | 8.9 | 9.3 |
| Clarity | 8.7 | 9.3 | 8.6 | 8.7 | 9.4 |
| **Equal-weight mean** | **8.6286** | **9.0571** | **8.8714** | **8.7143** | **9.1571** |

### Pass 1 · `818e758d598b937f33f20103bade45901f6ba75c`

**Request identity and project filter.** In captures 04 and C1 the first command or the request ID fell below the visible area. In 12 the project name sat beside an ambiguous “All Projects ×”. The next revision separated the request ID or digest from the command, numbered the preview and enable steps, put each copy button beside its step and paired the current project with “Show all Projects”.

The reviewer inspected 17 native captures and nine design frames. Task ID `node:delegated-task:command%3Amcp%3A6ac00576-2415-4c93-abaa-8aa81785b6e0%3Adelegate-task%3Aec53dd96-80ab-454e-b5e5-f068de598401`.

### Pass 2 · `72accb4d20315ed9385ecf33aca81b30de318232`

**Selection contrast.** The reviewer confirmed both fixes. In 03, 04 and C2 the white selected option still blended into the gray control. The next revision added an accent outline and tint for grants and preview, and a red outline and tint for Deny. All options reserve the border width to keep their positions stable. Capture 03b shows the denial state.

The reviewer inspected 17 native captures and nine design frames. Task ID `node:delegated-task:command%3Amcp%3A6ac00576-2415-4c93-abaa-8aa81785b6e0%3Adelegate-task%3Ae72f04ae-4a20-48fb-a8c5-4b18cfa1d3a2`.

### Pass 3 · `59e68c88b8de6acd0fbbc42862f2b1b95b1ef1f6`

**Provider entry.** The reviewer verified the new selection states and flagged a mismatch in 13 versus 02, 04 and 06. Credentials hid the Infisical defaults in its short CLI reference. The other views inserted them into a URI, which the CLI would interpret as a different path under those defaults. The next revision shows the provider, backend project, environment, path and key in the same format in every view. Credentials separately offers a `--from` value only when the core can parse it back to that entry. The app preserves the recorded locator in older decisions.

The reviewer inspected 18 native captures and nine design frames. Task ID `node:delegated-task:command%3Amcp%3A6ac00576-2415-4c93-abaa-8aa81785b6e0%3Adelegate-task%3Ae306dafa-55b8-4536-aa31-7dff50b5c45c`.

### Pass 4 · `b375c58e4046b24784f7314976472bbb5e978d9d`

**Selected request and hook path.** The reviewer confirmed that the provider entry could be compared across views and found no blocking issue. The ID or digest below the list could appear to describe the last row, and the compact Pi hook row elided the filename. The next revision labels the fields “Selected request ID” and “Selected preview digest”. Paths now wrap, support text selection and keep the full path in a tooltip.

The reviewer inspected 18 native captures and nine design frames. Task ID `node:delegated-task:command%3Amcp%3A6ac00576-2415-4c93-abaa-8aa81785b6e0%3Adelegate-task%3A85889db1-0737-4a6f-8d3f-3ebe9782df29`.

### Pass 5 · `2583270c8b8c4d0886cc4fb2be57785bc6a4f715`

**Final review.** The reviewer confirmed that the selected request ID and preview digest matched the commands, and that the Pi hook filename was visible in both layouts. The reviewer also checked the provider entry against the CLI reference, the scope and duration of each decision, the project filter, agent configuration and both sync settings. No material issues or blockers remained.

The reviewer inspected 18 native captures and nine design frames. Task ID `node:delegated-task:command%3Amcp%3A6ac00576-2415-4c93-abaa-8aa81785b6e0%3Adelegate-task%3Ad8596d11-29e1-484e-b4d3-bd8ca94d4bca`.

## Verification boundaries

- The macOS desktop module passed 51 top-level tests, 52 with `ctxferry_test`, and 51 under the race detector. A separate shuffled race run passed all 27 executions of nine affected tests over three repetitions. With the CI setting `CGO_ENABLED=0`, all 51 regular macOS tests and the tagged queue-to-shared-revision test passed locally. The regular and tagged Linux arm64 suites passed 51 and 52 in a local Debian container with Pango. Linux UI tests used MyGo Tester offscreen. The Windows amd64 desktop and tests cross-compiled.
- The main module passed 311 top-level tests on macOS. The two Linux-only service cases skipped there both passed in a network-isolated Ubuntu arm64 container using the matching prebuilt test CLI and the repository's simulated service manager. No system service was installed on the host.
- A separate local test passed the rendered terminal commands to the test CLI in synthetic directories containing spaces and apostrophes. It checked the preview and enable sequence, all four command choices, agent-session refusal, stale replays and decision log readback.
- An offscreen run used a private copy of MyGo with an in-memory clipboard writer. All 12 clicks for preview, enable and the four approval choices copied the displayed command and left requests and decisions unchanged. Four more clicks covered auto-sync off and on, a stale Codex hook preview and an update in a disposable home. Only running the commands changed the settings. The hook preview preserved the file, Refresh showed the updated hook, and the publication stayed fixed.
- The production CLI and the test CLI independently read the same synthetic catalog. The binding, command request, trust review and logged denial matched on binding ID, provider profile, trust mode and stored entry. The CLI reported two pending requests and two prior decisions.
- An additional offscreen check at both window sizes traversed 100 pending requests with the mouse and keyboard. Changing rows cleared the timed selection, each command followed the selected ID, and replacing the last request removed the old denial command.
- Production builds, Go vet and the bilingual documentation build passed. Checks covered all 15 image references in both guides and their built HTML, including the four refreshed PNGs and generated WebP files. The ten inline CLI examples matched across languages.
- Native validation covered the macOS windows. It did not modify the system clipboard, access live provider accounts, exercise external MCP dialogs or run a production sync.
