# Setup checklist on Home: implementation review (issue #89)

Home shows **Finish setting up this device** above Attention while binding a Project directory or agent delivery is incomplete. The contract is in [desktop-information-architecture.md](../../../plans/desktop-information-architecture.md), under "Setup checklist".

## Tested revisions

| Pass | Revision | Reviewer |
| --- | --- | --- |
| Initial capture and review | `7be1c92` | K3.1 Pro |
| Fixes, recapture and recheck | `407c326` | K3.1 Pro (same session) |
| Final label fix, recapture and recheck | `f61e897` | K3.1 Pro (same session) |

The final capture is in [screenshots/issue-89-f61e897](screenshots/issue-89-f61e897). Its [manifest](screenshots/issue-89-f61e897/manifest.json) records each image's data state and SHA-256.

## Capture

`cmd/ctxferry-desktop/capture_setup.py` builds the CLI and a `desktop_smoke` desktop. It gives them a fresh data root and a fresh HOME, and drives the running MyGo window at 1280×800 and 1024×680. Each state comes from a real CLI write followed by Refresh in the window:

| Image | State |
| --- | --- |
| S1 | Fresh Workspace: no binding, no Skill, no delivery; both steps open |
| S2 | S1 with step 2's commands unfolded, each preview first |
| S3 | After `project bind .`: step 1 done, step 2 open, no delivery item in Attention |
| S4 | After `skill bootstrap install --instructions`: the card is gone |
| S5 | The Skill directory removed, instructions kept: the card returns with step 1 done |
| S6 | This device · Agent delivery offers a plain Skill reinstall beside the instructions |
| S7 | Delivery uninstalled and `~/.claude/settings.json` corrupt: step 2 unreadable, never done |
| S8 | 1024×680, step 2 open: Recent reports stays on screen |

The reference frames given to the reviewer were round 5's `02-home-attention`, `03-home-all-clear` and `C1-compact-home`. The card is new, so they show the Home layout it has to fit.

## Independent review

| Dimension | `7be1c92` | `407c326` | `f61e897` |
| --- | ---: | ---: | ---: |
| Typography | 8.4 | 8.6 | 8.6 |
| Hierarchy | 8.2 | 8.6 | 8.7 |
| Spacing and density | 7.8 | 8.3 | 8.3 |
| Color and contrast | 8.5 | 8.6 | 8.6 |
| Iconography | 8.8 | 8.8 | 8.8 |
| Consistency and polish | 7.6 | 8.7 | 8.9 |
| Clarity | 7.8 | 8.5 | 8.9 |
| Unrounded mean | 57.1/7 = 8.157… | 60.1/7 = 8.585… | 60.8/7 = 8.685… |

The reviewer found every acceptance criterion in the issue visibly met at `7be1c92`.

### Findings and fixes

| # | Severity | Finding | Fix | Status at `f61e897` |
| --- | --- | --- | --- | --- |
| F-01 | High | S7: the step says "unreadable" while the This device summary says "Agent delivery: none", deriving a mode from evidence that could not be read. | The summary shows "Agent delivery: unreadable" in the unknown tone whenever the step is unreadable. | Resolved (`407c326`) |
| F-02 | Medium | S2 → S3: after Hide commands and Refresh, the view stays scrolled past the card header and its progress count. | Hide commands scrolls the card header into view. | Resolved (`407c326`). The Home title can remain above the viewport. |
| F-03 | Low | S2, S6: an install and its preview share one label ("Either: …"), so the install reads like another alternative. | Each step names its preview and its change ("Preview instruction delivery" / "Install instruction delivery: …"; removals "Preview removing …" / "Remove …"). The unfolded step adds "Choose one delivery; run its preview first." | Partly resolved at `407c326`, resolved at `f61e897` |
| F-04 | Low | S7, S5, S8: full paths and parser detail make the step reasons dense, more than one line. | Unreadable steps read "`~/…` could not be read · `<code>`. Fix the file, then Refresh."; paths under HOME are shortened to `~`. The full text is in a tooltip. | Resolved (`407c326`) |

No new findings at `407c326` or `f61e897`.
