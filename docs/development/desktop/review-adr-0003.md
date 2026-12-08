# ADR 0003 desktop implementation review

## Tested revisions

- Initial capture and independent review: `0afcd5b`
- Findings fixed and independently rechecked: `5b9dd28f78c501bcbd31f2c5f96fc074be0da0c3`

The rechecked capture is in [screenshots/adr-0003-5b9dd28](screenshots/adr-0003-5b9dd28). Its [manifest](screenshots/adr-0003-5b9dd28/manifest.json) records the data state and each image's SHA-256.

The captures came from running MyGo native windows through `desktop_smoke` automation at 1280×800 and 1024×680. `capture_redesign.py` built the CLI and desktop and created an isolated synthetic Workspace on two devices, using only real CLI operations. The data state:

- **Project:** `atlas-api` with tags `dotnet` and `backend`, a remote, and a link to `atlas-web`. `atlas-web` is subscribed on the capturing device but not checked out there. The capturing device's Checkout is on branch `staging/preview`.
- **Env:** a base env (`LOG_LEVEL=info` and a `DATABASE_URL` template), and a `staging` variant with branch pattern `staging/*` that sets `LOG_LEVEL=debug` and a `PGPASSWORD` secret template. The branch makes `staging` the active variant.
- **Overlay:** the Project-scope overlay document `house-rules`, beside a reference runbook.
- **Resources and credentials:** the Resource `postgres-primary` with the shared service URI `postgres://atlas@db.example.com:5432/atlas`, an `engine` attribute, and a device-local endpoint override to `127.0.0.1:15432`. The SecretBinding `postgres-primary:password` comes from a synthetic Infisical provider.
- **Sync:** one Context conflict on a named document, one pending record, and confirmed private Git history.
- **Skills and artifacts:** a Skill with local drift and a newer approved pin, and two local artifacts from a run on the `staging` variant.

No real provider or user Workspace was accessed.

## Independent review

The K3.1 Pro reviewer inspected every frame at native resolution against ADR 0003 and the matching frames in `plans/desktop-design/frames`, and checked claims against the code. The design frames predate ADR 0003, so the reviewer judged content against the ADR and visuals against the frames.

| Dimension | Initial (`0afcd5b`) | Recheck (`5b9dd28`) |
| --- | ---: | ---: |
| Typography | 8.4 | 8.5 |
| Hierarchy | 8.4 | 8.5 |
| Spacing and density | 8.0 | 8.2 |
| Color and contrast | 8.7 | 8.7 |
| Iconography | 8.5 | 8.5 |
| Consistency and polish | 7.9 | 8.4 |
| Clarity | 7.7 | 8.4 |
| Mean | 8.2 | 8.5 |

The initial review found the main ADR 0003 workflows represented correctly. `staging/*` matches `staging/preview`, and removing the variant's `LOG_LEVEL` shows the base value that would apply. Shared service URIs are distinguished from device-local overrides, and no secret value appears. Resources show no route, probe, reachability or tag-gating UI.

## Findings and outcomes

| # | Finding (initial review) | Outcome at `5b9dd28` |
| --- | --- | --- |
| 1 | Artifact provenance still said **Profile**, and new runs took `--profile` | Resolved: `artifact add --variant` records the env variant (`none` for the base env), with `--profile` kept as a deprecated alias. Provenance shows **Variant · staging** or **Base env** (`12`) |
| 2 | The overlay had no native editor; the Environment card read **Read-only** | Resolved: the overlay card lists each document with **Edit…** and **New overlay document…**. The editor sets the name, scope and device-only storage, and its review names the line change, who receives it, sync exposure and the revision it confirms against (`04`, `05b`; the review is covered by a native test) |
| 3 | Context copy stated override semantics for all documents, and overlays looked like reference documents | Resolved: the copy limits override to reference lookup and says overlays from every scope are printed together. Overlay documents carry an **Overlay** badge (`06`) |
| 4 | The template guide omitted `.endpoint` and `.attr.<key>` | Resolved: the guide lists both, with a `.attr.engine` example and a note on endpoint versus URL (`07`) |
| 5 | The sync inspector clipped the local revision UUID | Resolved: the revision uses the wrapping monospace key-value row (`14`) |

The recheck confirmed all five findings resolved and agreed with keeping the run record's JSON field named `profile`, so existing synced runs stay readable. It found no visual regression and three low-severity copy issues, fixed after `5b9dd28` in the commit that records this review:

- The env entry editor's template help omitted `.endpoint` and `.attr.<key>`. It now lists the same fields as the Resource inspector, from one shared list.
- A global overlay's recipients read **Every Project in this Workspace**, but `context inject` also prints global overlays outside any bound Project. It now reads **Every Project, and directories outside a bound Project**.
- Actions capitalized the scope mid-sentence, as in **Remove from Variant staging**. They now read **Remove from variant staging** and **Save to base env** (`05`, `19`).

## Verification

- `go vet ./...` and `go test ./...` passed from the repository root and from `cmd/ctxferry-desktop`. In the desktop module, the `ctxferry_test` conflict smoke test and a vet with the `desktop_smoke,ctxferry_test` tags also passed.
- Native tests cover:
  - env removal through review, cancel and apply, with the base value shown;
  - editing an overlay document through review and save;
  - the Credential bindings page, including the Resource endpoint and the env entries that use a binding.
- The documentation site builds with `npm run build` in `docs/site`.

Reproduce the capture into a new `/tmp` directory:

```sh
python3 cmd/ctxferry-desktop/capture_redesign.py /tmp/ctxferry-capture
```

## PR 83 and PR 85 merge verification

The macOS build used merge revision `fea1527ebc3c8b37d9cb870a4eb7ce0b9c12da6b` with desktop changes to the Context lookup explanation, overlay editor and Backup scope. The [capture manifest](screenshots/pr-83-85-fea1527/manifest.json) records the desktop diff SHA-256, fixture and hashes of the original captures and published PNGs. The running MyGo app produced 26 frames in windows sized 1280×800 and 1024×680 using an isolated Workspace and a synthetic Git remote. The two desktop guides share nine 1280×768 PNGs, totaling 423 KiB.

Keep Retina captures in the local evidence archive. For publication, resize 2× captures to 1× at their original aspect ratio and export an indexed PNG. Wide captures here are 1280×768 and the compact capture is 1024×648. Check labels and controls at the exported size before publishing.

```sh
magick capture.png -filter Box -resize 50% -dither None -colors 256 -strip \
  -define png:compression-level=9 PNG8:published.png
```

| Flow | Evidence |
| --- | --- |
| Project Environment | The `staging/preview` Checkout matched `staging/*` and selected `staging`. The removal review showed that `LOG_LEVEL` falls back to the base value `info`. Cancel left the variant intact. [Environment review](../../content/assets/desktop-environment-preview.png) |
| Device overlay | The native editor created `device/workstation-rules`. Review showed local-only storage, and Context displayed the saved body, device scope and revision. The compact review was cancelled after checking both actions. [Save review](../../content/assets/desktop-device-overlay-review.png) · [Readback](screenshots/pr-83-85-fea1527/06b-device-context.png) · [Compact review](screenshots/pr-83-85-fea1527/22-compact-device-review.png) |
| Injection and publication | The native preview contained the new overlay, the active env names `DATABASE_URL`, `LOG_LEVEL` and `PGPASSWORD`, and the `postgres-primary` binding alias `password`. CLI readback found the overlay outside a bound Checkout on the saving device. The pending count stayed at one. After both synthetic devices synced, the overlay was absent from the peer and the remote Git tree. |
| Resources and credentials | The Resource inspector showed the shared service URI and the device's endpoint override. Credential bindings showed the staging use of `postgres-primary:password` with provider authentication and readability still unknown. [Resource](../../content/assets/desktop-resource-endpoints.png) · [Credential binding](../../content/assets/desktop-credential-bindings.png) |
| Backup | The native shared-only backup omitted the device overlay. A second backup made with `--include-local-only` contained its `device` scope and `local-only` storage, verified by reading both backup catalogs. |

The capture used no real credential provider. Repository integration tests separately exercised inherited and confirm-each-run binding discovery, `exec` with and without the `--` separator, and preservation of legacy local-only storage on edit.

The initial repository-wide test run found that the checkout-relative SQLite assertion used the temporary directory's symlink spelling on macOS. The test now resolves the fixture's Checkout path before comparing the exported path. The isolated regression test passed with the default temporary directory.

The recheck passed the root packages and ran all 131 top-level integration tests in four batches. 129 passed and two Linux systemd cases skipped on macOS. Desktop tests, tagged desktop tests, vet and the production desktop build passed. The docs site built 26 HTML pages, and both locales resolved the same nine guide images in HTML and Markdown.

### Independent visual review

Kimi K3.1 Pro inspected all nine guide images and the supporting captures at the implementation revision in the manifest. It compared them with the corresponding desktop design frames and approved the guide images for their captions. All reviewed images were readable.

| Typography | Hierarchy | Spacing and density | Color and contrast | Iconography | Consistency and polish | Clarity | Mean |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 8.6 | 8.4 | 8.1 | 8.7 | 8.5 | 8.1 | 8.2 | 8.4 |

- The original captures showed the saved overlay in Context and the injection check used the native preview's accessibility text. After review, three additional captures from the same build show the injected Markdown in the Project Environment tab. The unbound-directory case was verified with the CLI. [Device overlay](screenshots/pr-83-85-fea1527/injected-device-overlay.png) · [Active env](screenshots/pr-83-85-fea1527/injected-variant-env.png) · [Resource alias](screenshots/pr-83-85-fea1527/injected-resource-alias.png)
- The Project overview shows the selected variant and topology. The branch appears in the Environment review. The Resource image shows the effective endpoint and its source, with template details below the fold. The backup image shows the destination, data scope, exclusions and acknowledgement after scrolling past preflight. The capture descriptions now name the visible evidence.
- The compact overlay review keeps its actions in the card, while the compact env review pins them at the bottom. Both overlay actions were visible and usable at 1024×680.
