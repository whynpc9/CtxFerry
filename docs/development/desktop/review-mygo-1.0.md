# MyGo 1.0 port: implementation review (PR #92)

The desktop moved from MyGo v0.10.0 (immediate mode) to v1.0.0-beta.13 (retained, signal-based). The port is meant to change no visible design.

## Tested revisions

| Pass | Revision | Reviewer |
| --- | --- | --- |
| Initial capture and review | `47aae14` | K3.1 Pro |
| Fixes, like-for-like recapture and recheck | `5e01e5e` | K3.1 Pro (new session) |

The final capture is in [screenshots/mygo-1.0-5e01e5e](screenshots/mygo-1.0-5e01e5e). Its [manifest](screenshots/mygo-1.0-5e01e5e/manifest.json) records:

- each image's data state and SHA-256;
- the share of pixels that differ from the v0.10.0 render of the same state.

The later commit `89bf4c2` changes event handlers only. No captured state looks different.

## Capture

`cmd/ctxferry-desktop/capture_redesign.py` built the isolated data root and HOME through real CLI operations. These are the same fixture recipe as the reform review.

MyGo 1.0 on Linux needs GTK 4.14. `libgtk-4-1` was not installed on the capture host, so the native window could not open. A temporary harness, not committed, rendered the desktop's own view offscreen with `ui.Tester` instead:

- **Sizes:** 1280×800 and 1024×680.
- **Driving:** clicks, scrolling and typing.
- **Async reads:** applied through the desktop's `update` hook.

The same harness, data and renderer then ran on v0.10.0 at the PR base `e32c0eb`. That gave a like-for-like baseline. Pixel deltas of about 0.05% are the read timestamp.

- The two base images that differ visibly are kept in [v0.10-e32c0eb](screenshots/mygo-1.0-5e01e5e/v0.10-e32c0eb).
- The v0.10.0 harness could not open the Project in compact mode, so C2 was compared with the native [reform capture](screenshots/reform-1063465/C2-compact-rule-review.png) instead.

The reviewer also had these references:

- the older native capture in [reform-1063465](screenshots/reform-1063465), which predates ten desktop commits and uses short fixture paths;
- the round 5 design frames.

## Independent review

| Dimension | `47aae14` (vs native reform capture) | `5e01e5e` (vs v0.10.0, same renderer) |
| --- | ---: | ---: |
| Typography | 8.8 | 10.0 |
| Hierarchy | 8.4 | 10.0 |
| Spacing and density | 7.6 | 10.0 |
| Color and contrast | 8.3 | 9.6 |
| Iconography | 9.0 | 10.0 |
| Consistency and polish | 7.5 | 9.9 |
| Clarity | 7.4 | 9.7 |
| Unrounded mean | 57.0/7 = 8.142… | 69.2/7 = 9.885… |

The first pass compared the offscreen render with the older native capture. It reported nine regressions. The recheck compared like with like and found that the port introduced only finding 6.

### Findings

| # | Severity | Finding | Outcome |
| --- | --- | --- | --- |
| F-01 | High | 12, 13: Resources and Credentials stay on "Reading subscribed Projects…". | Harness artifact: those reads left the render thread only with a native window. `5e01e5e` runs them wherever a result can be applied (window or update hook), as the snapshot read does. Resolved. |
| F-02 | High | 33: the backup review state is not reached. | Harness artifact: no destination had been typed. Recaptured with the destination typed. Resolved. |
| F-03 | High | 05, 07, 10, 14, C2: the Checkout path overflows the scope bar and pushes Branch and Variant off-screen. | Not a port regression: identical on v0.10.0 with the same long fixture path. |
| F-04 | Medium | 15, C3: "Download to a new folder…" is disabled. | Not a port regression: it needs a native window for the folder dialog, and is identical on v0.10.0. |
| F-05 | Medium | 30: "Not checked in this window". | Not a port regression: the harness did not press Check remote, and v0.10.0 shows the same. |
| F-06 | Medium | 31, 12: the chosen row of an unfocused table is grey, not teal. | Accepted framework change. MyGo 1.0 lists and tables show the accent while they hold the keyboard and gray otherwise, as AppKit lists do, with no override. Focus is kept as the content is made anew (`TestTableKeepsTheFocusAcrossARemake`). |
| F-07 | Medium | 15: Library cells wrap. | Not a port regression: identical on v0.10.0. Main changed the cells after the reform capture. |
| F-08 | Medium | 28, C4: long paths wrap. | Not a port regression: identical on v0.10.0, caused by the long fixture paths. |
| F-09 | Low | 05: the scope area is taller. | Not a port regression: identical on v0.10.0, caused by the long path. |

The recheck found no new differences.
