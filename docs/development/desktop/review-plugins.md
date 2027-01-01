# Plugins page

The desktop manages plugins as `ctxferry plugin` does, except for writing one. See [ADR 0008](../../adr/0008-plugins.md), the [plan](../../../plans/plugins.md) and the [desktop specification](../../../plans/desktop-information-architecture.md).

## Design council

Two seats reviewed each frozen round blind: GPT-6.3 Astra (high reasoning) and Kimi K3.1 Pro (maximum thinking). Both got the same brief, without the threshold, earlier scores or the other seat's view. A round passes when the mean of each seat is at least 9.0, within five rounds. **Round 4 is the selected design.** It is the first round that passed.

| Round | Revision | Astra | Kimi | Minimum |
| ---: | --- | ---: | ---: | ---: |
| 1 | `f882cf2` | 8.9286 | 8.2143 | 8.2143 |
| 2 | `65a7a4f` | 9.0286 | 8.8571 | 8.8571 |
| 3 | `9f4c9cc` | 8.9571 | 8.5714 | 8.5714 |
| 4 | `6171d48` | 9.1429 | 9.0143 | **9.0143** |

Scores of round 4:

| Dimension | Astra | Kimi |
| --- | ---: | ---: |
| Typography | 9.2 | 9.0 |
| Hierarchy | 9.3 | 9.2 |
| Spacing & density | 9.1 | 8.7 |
| Color & contrast | 9.0 | 9.1 |
| Iconography | 9.2 | 8.8 |
| Consistency & polish | 9.2 | 9.3 |
| Clarity | 9.0 | 9.0 |

The rounds were native captures, so the design and its implementation are the same code. Each snapshot held the frames, a proposal and a hash list. Both seats inspected all 21 frames of round 4. SHA-256 of its hash list: `38cc17da15d592e99c527b2af09d1da979dd98c864be2f3b211234783c0da0d4`.

### Findings and changes

- **Round 1.** A setting without a value was easy to miss, a plugin with no room did not say which one to turn off, and a share could not be read first. The list, the field and the previews now name the setting and the text that waits for it. The page names the plugins that would make room. The share preview opens every file.
- **Round 2.** Previews scrolled inside the page, an update showed only its diff, and lines ran long. A preview is now one scroll with its confirm held at the bottom, an update can show all of its new text, and text has a reading width. The plugins that would make room became links.
- **Round 3.** A receipt could appear below the window, a share did not say what applies to every device afterwards, and a Project covered by Everywhere looked off. Receipts take the place of the card's subtitle, the share preview has “From now on”, and the row says “On through Everywhere”.
- **Round 4, applied after the selection.** “On through Everywhere” is neutral while agents do not get the plugin. “This device only” or “All devices” stays beside “Where it is on”. Removing a shared plugin repeats that an older CtxFerry still needs the update. The list names the unit of a plugin's size, and placeholders start with “e.g.”.

Left as it is: a section heading can pass under the top bar while the page scrolls, as on every other page.

## Evidence

Implementation revision: `58f8b7fcb58197086c468247e17546746fb3ec3f`. [capture_plugins.py](../../../cmd/ctxferry-desktop/capture_plugins.py) drove running MyGo windows on Linux (WSLg) at 1280×800 and 1024×680, with a fresh HOME and data root, a synthetic Workspace from real CLI operations, the T3OS plugin of this repository, three synthetic plugins and a local bare Git remote. The [manifest](screenshots/plugins-58f8b7f/manifest.json) records the state, size and SHA-256 of every capture.

| Flow | Captures |
| --- | --- |
| Add | [Empty](screenshots/plugins-58f8b7f/01-empty.png), [failed read](screenshots/plugins-58f8b7f/02-add-failed.png), [preview](screenshots/plugins-58f8b7f/03-add-preview.png), [its end](screenshots/plugins-58f8b7f/04-add-preview-end.png), [added](screenshots/plugins-58f8b7f/05-added.png) |
| States | [Active](screenshots/plugins-58f8b7f/06-active.png), [its text](screenshots/plugins-58f8b7f/07-active-text.png), [on elsewhere](../../content/assets/desktop-plugins.png), [muted](screenshots/plugins-58f8b7f/09-muted.png) |
| No room | [Home](screenshots/plugins-58f8b7f/10-home.png), [left out](screenshots/plugins-58f8b7f/11-left-out.png), [a plugin that would make room](screenshots/plugins-58f8b7f/11b-make-room.png) |
| Share | [Preview](screenshots/plugins-58f8b7f/12-share.png), [its end](screenshots/plugins-58f8b7f/12b-share-end.png), [shared](screenshots/plugins-58f8b7f/13-shared.png) |
| Update and remove | [Update](screenshots/plugins-58f8b7f/14-update.png), [its end](screenshots/plugins-58f8b7f/14b-update-end.png), [remove](screenshots/plugins-58f8b7f/15-remove.png) |
| Project | [Context](screenshots/plugins-58f8b7f/16-context.png) |
| Compact | [A plugin](screenshots/plugins-58f8b7f/C1-plugin.png), [add preview](screenshots/plugins-58f8b7f/C2-add-preview.png) |

## Independent screenshot review

A new read-only task for Kimi K3.1 Pro (`kimi-code/k3.1-pro`, maximum thinking) compared all 21 captures of `58f8b7f` with the frames of round 4 and checked both manifests. The provider returned `executedModel=null`, so the model ID could not be verified independently.

| Dimension | Score |
| --- | ---: |
| Typography | 9.4 |
| Hierarchy | 9.5 |
| Spacing & density | 9.3 |
| Color & contrast | 9.2 |
| Iconography | 9.4 |
| Consistency & polish | 9.4 |
| Clarity | 9.5 |
| **Mean** | **9.3857** |

It had no material findings and found every announced difference from the design in place. It had two minor points:

- **C1.** The subtitle of “Where it is on” wrapped beside the new chip and moved the first switch below the window. The text is shorter after `58f8b7f`, and a later capture confirmed that it fits on one line. The evidence above shows the longer text.
- **The unit “characters” on every size in the list.** Intended, for one way of writing sizes.
