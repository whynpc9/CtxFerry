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

## PR 82 merge verification

Implementation revision `ad8e809b32345690bdc8518583ec6b74405adfec` ([PR #82](https://github.com/whynpc9/CtxFerry/pull/82)) was built and exercised on macOS arm64. GPT-6.1 Terra (High) ran the native checks in an isolated two-device Workspace. MyGo captured 18 wide content frames at 1280×768 and four compact frames at 1024×648. The corresponding window sizes were 1280×800 and 1024×680.

The synthetic Workspace used the Atlas Projects and staging Profile described above. The queue had one pending record, the conflicting `deployment-runbook`. Resource routing used a loopback TCP listener. The privacy check used simulated repository metadata and a local bare Git repository. The Infisical binding was a synthetic reference.

- Home showed **Schema 15 · compatible**. Project Overview showed the selected Checkout and staging Profile, two tags, a remote and an `atlas-web` link marked **Not checked out**. The project tabs were Overview, Configuration, Context, Resources, Skills and Artifacts.
- In Configuration, cancelling removal kept `workflow.test` at the same Local revision with value `make test`. Confirming removal changed the effective scope to `profile:staging` with value `go test -short ./...`. Both results were checked with the CLI.
- The Credential bindings picker distinguished **Standalone credential** from the Resource named `standalone`. The native confirmation and receipt named `standalone:picker-proof`, and CLI readback matched the Resource ID.
- The capture exercised Resource and credential status, Skill drift and candidate diffs, artifact details, conflict preview and cancellation, and backup write with a receipt. The tagged desktop suite also exercised conflict resolution. The screenshot run used synthetic local integrations throughout.
- The capture command ran again on macOS after correcting the output path check to accept destinations under the resolved `/tmp` directory. The replay produced all 22 frames.

Kimi K3.1 Pro (Max) reviewed all 22 merge-revision frames against the design frames and ADR 0002. The mean was 8.43/10. The reviewer found that the Queue inspector's **Local revision** overflowed the value column and clipped the full revision. The reviewer also noted that long temporary directory names distracted from the Project and Workspace details in the guide images.

Follow-up revision `b721d91a3b9810e2a05b47da62ab2dd878481bb9` gives **Local revision** the same wrapping monospace layout as **Record ID** and **Project ID**. The screenshot fixture uses a short temporary root with `atlas-api` and `workspace` for the capturing device's Checkout and data directory.

On the follow-up revision, the native capture produced 22 Retina PNGs at 2560×1536 and 2048×1296. The full local revision is legible across two lines in the Queue inspector, with **Open comparison** visible below it. Desktop vet, the default and `ctxferry_test` suites, and the production build passed. The documentation build resolved all eight screenshots in both languages as HTML images and standalone Markdown PNGs.

Kimi K3.1 Pro (Max) rechecked the eight guide captures against their matching design frames. The reviewer confirmed the complete Queue revision and visible comparison action, the consistent Workspace and Checkout paths, and the fixture evidence shown in each guide image. All eight cleared the review for publication.

The repository-wide Go run reached its ten-minute limit in the integration package. The final six integration cases, starting with `TestWorkspaceRestoreEpochWithPendingEdits`, passed in a separate run.

The English and Chinese desktop guides share these original PNGs from the follow-up revision.

| Screen | Capture |
| --- | --- |
| Home and catalog schema | [Home](../../content/assets/desktop-workspace-overview.png) |
| Checkout, Profile and topology | [Project Overview](../../content/assets/desktop-project-topology.png) |
| Local scope removal | [Configuration review](../../content/assets/desktop-configuration-preview.png) |
| Named and scoped document | [Context](../../content/assets/desktop-context.png) |
| Project-scoped tool directory | [Catalog](../../content/assets/desktop-catalog.png) |
| Per-device observations and loopback route | [Resources & routes](../../content/assets/desktop-resource-routes.png) |
| Provider reference, trust mode and independent device checks | [Credential bindings](../../content/assets/desktop-credential-bindings.png) |
| Selected document conflict | [Publication queue](../../content/assets/desktop-publication-queue.png) |
