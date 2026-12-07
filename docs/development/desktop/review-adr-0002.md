# ADR 0002 desktop implementation review

## Tested revisions

- Initial capture and independent review: `ef54df6cac0ef06634846eeba3b005d84cb1f27e`
- Findings fixed and independently rechecked: `afbde6279186bad6fac9f5f25ac7733ba6c74160`

The rechecked capture is in [screenshots/adr-0002-afbde62](screenshots/adr-0002-afbde62). Its [manifest](screenshots/adr-0002-afbde62/manifest.json) records the data state and each image's SHA-256.

The captures came from running MyGo native windows through `desktop_smoke` automation at 1280×800 and 1024×680. `capture_redesign.py` built the CLI and desktop and created an isolated synthetic Workspace on two devices, using only real CLI operations. The data state:

- **Project:** `atlas-api` with tags `dotnet` and `backend`, a remote, and a link to `atlas-web`. `atlas-web` is subscribed on the capturing device but not checked out there.
- **Configuration:** a `staging` Profile. `workflow.test` is set at project, `profile:staging` and local scope.
- **Resources and credentials:** the Resource `postgres-primary` with a device-local route and a real TCP probe. The SecretBinding `postgres-primary:password` comes from a synthetic Infisical provider, and a Profile env template uses it.
- **Sync:** one Context conflict on a named document, one pending record, and confirmed private Git history.
- **Skills and artifacts:** a Skill with local drift and a newer approved pin, and two local artifacts.

No real provider or user Workspace was accessed.

## Independent review

The K3.1 Pro reviewer inspected all 22 frames at native resolution against ADR 0002 and the matching frames in `plans/desktop-design/frames`. Frames that show Tasks or Device and Checkout layers predate the ADR. For those, the reviewer judged content against the ADR and visuals against the frames.

| Dimension | Initial (`ef54df6`) | Recheck (`afbde62`) |
| --- | ---: | ---: |
| Typography | 8.4 | 8.4 |
| Hierarchy | 7.7 | 8.3 |
| Spacing and density | 6.8 | 7.8 |
| Color and contrast | 8.7 | 8.7 |
| Iconography | 8.5 | 8.5 |
| Consistency and polish | 7.0 | 8.0 |
| Clarity | 6.4 | 7.8 |
| Mean | 7.64 | 8.21 |

## Findings and outcomes

| # | Finding (initial review) | Outcome at `afbde62` |
| --- | --- | --- |
| 1 | Project Overview had no topology: remotes, tags, links and their state on this device | Resolved: a Topology card shows the summary, tags, remotes and linked Projects with **Checked out**, **Not checked out** or **Not subscribed** (`03`) |
| 2 | Devices were called "execution environments"; the tool was named "Resources & environments" | Resolved: **Devices**, **Observations by device** and **Resources & routes** (`07`, `09`) |
| 3 | A persistent binding read "Persistent trust lease" | Resolved: **Trust mode · Persistent** or **Confirm each run** (`08`) |
| 4 | Overridden scopes and the post-removal value were hidden | Resolved: each scope shows its value, and a removal names the fallback value and scope (`04`, `05`, `19`) |
| 5 | The review's effect text wrapped one word per line | Resolved: review effects stack under their labels (`05`, `19`) |
| 6 | No confirmation basis on the Configuration review; Skill previews mention an undisplayed plan token | Partially resolved: the review shows **Confirms against** with the scope value it read, and the core refuses a changed value with `revision-conflict`. ADR 0002 configuration writes have no opaque token. The Skill plan token display predates ADR 0002 and is unchanged (`10`, `11`) |
| 7 | Credential bindings showed **Resource route · Unknown** while Resources showed a resolved route | Resolved: the route comes from this device's route snapshot, for example **Route resolved · tcp://127.0.0.1:… · local route** (`08`) |
| 8 | The Context list showed titles but not document names | Resolved: each row shows its name in monospace beside the title and scope (`06`) |
| 9 | Compact conflict review separates side identity from the pinned action | Not resolved: the compact conflict layout predates ADR 0002 and is out of scope for this change (`20`) |
| 10 | Singular counts used plural nouns | Resolved: **1 local Checkout**, **1 key**, **1 file has local drift**, **1 conflict** (`02`, `03`, `04`, `10`, `14`) |

The recheck found no new visual regression. It noted that Home showed a hardcoded **Schema 14**. That label now reads the store's `SchemaVersion` (15), in the commit that records this review.

## Verification

- `go vet ./...` and `go test ./...` passed from the repository root and from `cmd/ctxferry-desktop`. In the desktop module, the `ctxferry_test` conflict smoke test and a vet with the `desktop_smoke,ctxferry_test` tags also passed.
- Native tests cover:
  - Configuration removal through review, cancel and apply, with the fallback value shown;
  - the Credential bindings page, including the route snapshot and trust mode;
  - two-device conflict resolution with a replacement body.

Reproduce the capture into a new `/tmp` directory:

```sh
python3 cmd/ctxferry-desktop/capture_redesign.py /tmp/ctxferry-capture
```
