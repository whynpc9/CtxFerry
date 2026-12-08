# ADR 0005 desktop implementation review

## Tested revisions

All captures were taken from base commit `0cbb06b` plus the uncommitted ADR 0005 working tree, before the implementation was committed:

- **Initial capture and independent review:** the first complete implementation of the Artifacts page.
- **Recheck:** after the five initial findings were fixed.
- **Final capture:** after the three recheck findings were fixed. It is stored in [screenshots/adr-0005](screenshots/adr-0005), and its [manifest](screenshots/adr-0005/manifest.json) records the data state and each image's SHA-256.

The captures come from running MyGo native windows through `desktop_smoke` automation at 1280×800 and 1024×680. `capture_redesign.py` builds the CLI and the desktop and creates an isolated synthetic Workspace on two devices, using only real CLI operations. ADR 0005 added the following to the fixture:

- **Store:** an artifact store backed by the in-memory R2 fake (`internal/objectstore/objecttest/objectserver`). Its edge redirects anonymous requests to a login, as Cloudflare Access does. The R2 key is read through the synthetic `bw` fixture, scoped to the capturing device, and `artifact store check` reports the site as `protected`.
- **Artifacts:**
  - `deploy`: a trace kept with `--local`, on this device only;
  - `latency-bench-results`: files collected by `exec --run --label latency-bench --collect 'bench/**/*.json'`, whose command exited 1, with a run note;
  - `latency-review`: a two-page Markdown report, stored and published with a hosted URL.

No real provider, Cloudflare account or user Workspace was accessed.

## Independent review

The K3.1 Pro reviewer (max thinking) inspected every frame at native resolution against ADR 0005. It judged visuals against `plans/desktop-design/frames/17-run-artifacts.png` and `12-catalog.png`, which predate ADR 0005, and checked its claims against the code.

| Dimension | Initial | Recheck |
| --- | ---: | ---: |
| Typography | 8.3 | 8.6 |
| Hierarchy | 7.8 | 8.7 |
| Spacing and density | 7.4 | 8.3 |
| Color and contrast | 8.8 | 8.9 |
| Iconography | 8.3 | 7.7 |
| Consistency and polish | 8.4 | 8.4 |
| Clarity | 7.2 | 8.1 |
| Mean | 8.0 | 8.4 |

The recheck's lower Iconography score came from its third finding below, the conflict glyph on a failed run, which was fixed before the final capture.

## Findings and outcomes

| # | Finding | Outcome |
| --- | --- | --- |
| 1 | Push warnings, such as "stored but not published", were discarded, and a stored report or result without a hosted page had no explanation. The local action was labelled only **Open** | Resolved in the recheck. Warnings appear in a banner, the inspector explains why a page is missing (encrypted, local, queued, or no site confirmed private), and the action is always **Open local copy** (`12`, `12b`) |
| 2 | A failed OS launch after **Open local copy** still showed a success receipt | Resolved in the recheck. The receipt appears only when the launch succeeds |
| 3 | A failed run was visually subordinate to the green **In the store** badge | Resolved in the recheck. **Run failed · exit 1** appears in the inspector and the Run card (`12b`) |
| 4 | Retrieval actions fell below the first viewport at 1280×800 | Resolved in the recheck. Actions precede the details, which use a compact grid (`12`, `12b`, `12c`) |
| 5 | Run provenance omitted the start time | Resolved in the recheck. The card shows **Started**, and **Finished** includes the duration (`12b`) |
| 6 | Recheck: every push warning was titled **Stored, not published**, but the core also warns when publishing succeeded and only the listing refresh failed | Fixed after the recheck. The banner reads **Uploaded with a warning** and shows the core's message |
| 7 | Recheck: a queued report promised publication once uploaded, although the core publishes only to a site that exists and passes the privacy check | Fixed after the recheck. The note says the report is published afterwards only if the store has a site confirmed private |
| 8 | Recheck: a failed run used the conflict tone and its merge glyph | Fixed after the recheck. A failed run uses the blocked tone (`12b`) |

The push-warning path and the OS-launch failure path are covered by code review and `artifacts_page_test.go`. The captures do not exercise them.

## Verification

- `go vet ./...` and `go test ./...` passed from the repository root and from `cmd/ctxferry-desktop`, including a vet with the `desktop_smoke,ctxferry_test` tags and the `ctxferry_test` conflict smoke test.
- Native tests cover:
  - navigating to Artifacts with a run filter;
  - the local-only state and its upload action;
  - the `artifact-store-missing` message when no store is configured;
  - the missing-page explanations;
  - the run outcome and duration.

Reproduce the capture into a new `/tmp` directory:

```sh
python3 cmd/ctxferry-desktop/capture_redesign.py /tmp/ctxferry-capture
```
