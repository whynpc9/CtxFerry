# Desktop rendering performance: implementation review (issue #93)

Narrowed reactive update scopes across the MyGo 1.0 desktop shell and project views, eliminated eager/redundant background reads, cached directory probes off the render thread, and virtualized Environment and other large lists through `ui.List` with `MadeWhileShown`. Intended to introduce no visual design changes.

## Tested revision

| Pass | Revision | Reviewer | Outcome |
| --- | --- | --- | --- |
| Native 32-screen visual review | `5437ad5` | Kimi K3.1 Pro | **PASS** (mean 9.2/10, 0 regressions) |
| Native app & perf verification | `5437ad5` | GPT-6.1 Terra + native 50/100-entry check | **PASS** (0 remake warnings, bounded rows, all tests pass) |

## Capture and native checks

`cmd/ctxferry-desktop/capture_redesign.py` ran the real macOS native desktop binary (`desktop_smoke` build tag, macOS arm64, Go 1.27.4, MyGo v1.0.0-beta.13) in an isolated workspace at revision `5437ad5`:

- **Sizes:** 1280×800 (2× Retina: 2560×1536) and 1024×680 (2048×1296).
- **Screens captured:** 32 screens covering Home, Projects, Project Overview, Environment, Rule review, Context, Overlay review, Resources, Credentials, Runs & artifacts, Library, Uploads, Store, Retention, This device (all sections), Sync, Conflict resolution, Backup review, and Compact C1–C4.
- **Native stderr/stdout logs:** `readiness.log` = 0 bytes, `wide.log` = 0 bytes, `compact.log` = 0 bytes (zero MyGo remake warnings, untracked reads, owned writes, or panics).
- **Native 50- and 100-entry Environment checks (1280×800):**
  - 50 entries: `totalAccessNodes=136`, `createdEnvRows=15`, `visibleEnvRows=8`, desktop log = 0 bytes.
  - 100 entries: `totalAccessNodes=136`, `createdEnvRows=15`, `visibleEnvRows=8`, desktop log = 0 bytes.
  - Native Artifacts Library search (`Filter by name` with real artifacts): filtered `2 versions` → `1 version` with zero warnings.

## Before / after performance comparison (Apple M4 Max)

Measured against PR #92 (`7723d63`) at 1280×800 without suppressing or raising MyGo's remake diagnostic threshold:

| Scenario | Before (`7723d63`) | After (`5437ad5`) |
| --- | --- | --- |
| Open Project (large root replacements >100 nodes) | 3 (134 → 134 → 134; 402 nodes made) | **0** (95 nodes made; 0 remakes on env readback) |
| Save env variable (large root replacements >100 nodes) | 4 (160 → 145 → 198 → 198; 701 nodes made) | **0** (68 nodes made; 0 remakes on submit & readback) |
| Environment list — 50 entries (1280×800) | 500 nodes made (all 50 rows created) | 16 created / 8 visible rows (48 nodes delta from 10) |
| Environment list — 100 entries (1280×800) | 850 nodes made (all 100 rows created) | 16 created / 8 visible rows (**0 nodes delta** from 50) |
| `BenchmarkEnvList100Update` (1 entry update / 100) | 920.2 µs/op · 519,918 B/op · 3,736 allocs/op | **89.1–97.4 µs/op · 30,568 B/op · 148 allocs/op** (~9.5× faster, ~17× less memory) |
| `BenchmarkOpenProjectCycle` (full async open+back) | 476.0 ms/op · 116.9 MB/op · 1,395,868 allocs/op | **308.9–345.7 ms/op · 70.1 MB/op · 836,620 allocs/op** (~35% faster, ~40% fewer allocs) |

## Independent visual review (Kimi K3.1 Pro)

Compared all 32 native screenshots against the PR #92 baseline (`docs/development/desktop/screenshots/mygo-1.0-5e01e5e`) and round 5 design frames (`plans/desktop-reform/round-05/frames`).

| Dimension | Score (`5437ad5`) |
| --- | ---: |
| Typography | 9.2 |
| Hierarchy | 9.1 |
| Spacing and density | 9.1 |
| Color and contrast | 9.3 |
| Iconography | 9.2 |
| Consistency and polish | 9.3 |
| Clarity | 9.2 |
| **Unrounded mean** | **9.2** (`64.4 / 7`) |

- **New regressions:** None (0 High, 0 Medium, 0 Low).
- Sidebar, compact icon rail, breadcrumbs, top bar, Refresh controls, virtualized lists/dividers, selection highlights, review action bars, conflict selection, sync tables, and backup controls match the design frames and PR #92 baseline.
