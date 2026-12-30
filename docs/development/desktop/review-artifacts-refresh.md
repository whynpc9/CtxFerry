# Artifacts UI and hosted report refresh review

## Tested revisions

All captures were taken from base commit `da97a640ed646cee69125bce68dd145462dbfe65` plus the uncommitted Artifacts refresh working tree (Desktop Library/Runs UX, device-local pins, cached bundle file list & text preview, and enhanced static hosted/local HTML pages):

- **Initial capture and independent review:** first complete implementation captured into `/tmp/ctxferry-artifacts-capture`.
- **Recheck:** after resolving all three initial findings (and fixing `CONTENTS` header wrapping and compact `Local copy` button clipping), recaptured into `/tmp/ctxferry-artifacts-capture-v3`.
- **Final follow-up fix:** serialized overlapping asynchronous pin saves with a single-flight coalescing queue so rapid pin toggles always persist in click order (`TestPinToggleCoalescesOverlappingWrites`).

Captures came from running MyGo native windows via `desktop_smoke` automation at 1280×763 and 1024×643 against an isolated synthetic Workspace created by `cmd/ctxferry-desktop/capture_redesign.py` (with the in-memory R2 fake and synthetic `bw` fixture).

## Independent review

A Kimi K3.1 Pro subagent inspected the native-resolution captures (`15-library-all-projects`, `C3-compact-library`, `14-runs-artifacts`, `17-runs-provenance`, `18-uploads`, `19-upload-local-review`) against the Round 05 reference frames (`plans/desktop-reform/round-05/frames/`) and ADR 0005, and cross-checked claims against the implementation.

| Dimension | Initial | Recheck |
| --- | ---: | ---: |
| Typography | 8.4 | 8.8 |
| Hierarchy | 8.1 | 9.0 |
| Spacing and density | 7.3 | 8.9 |
| Color and contrast | 8.9 | 8.7 |
| Iconography | 8.7 | 8.8 |
| Consistency and polish | 8.0 | 8.9 |
| Clarity / ADR 0005 truthfulness | 7.6 | 8.7 |
| **Mean** | **8.1** | **8.8** |

## Findings and outcomes

| # | Finding | Outcome |
| --- | --- | --- |
| 1 | Inspector displayed every bundle file under **CACHED FILES** even when individual payload blobs had been LRU-evicted, and omitted Cloudflare from the hosted-report reader note | Resolved in recheck. Inspector counts per-file `Cached`, shows `Files (x/y cached)` and `not cached` tags for evicted files, and states `"Readable by Cloudflare and anyone the site's Access policy admits."` Covered by `TestReadCachedArtifactContentsPartiallyEvicted` and `TestInspectorPartiallyCachedFilesAndPinErrorRollback` |
| 2 | Pin persistence performed unlocked optimistic read-modify-writes with no error surfacing, and static HTML copy buttons failed silently when `navigator.clipboard` was unavailable | Resolved. `artifact_site.go` falls back to `<textarea>` + `execCommand('copy')` and displays `Copy failed` on failure; `SavePinnedArtifacts` serializes file writes under a mutex, rolls back and reports `actionErr` on error, and (after recheck) `flushArtifactPins` coalesces overlapping clicks into one ordered single-flight save (`TestPinToggleCoalescesOverlappingWrites`) |
| 3 | Compact Library pushed results down with a two-row filter bar and repeated subtitle; wide Library truncated `latency-bench-results`; Runs expanded long commands across 5 lines | Resolved in recheck. Compact mode drops the repeated subtitle and uses a single-row filter bar with a `More filters` disclosure; wide Library uses `1.72 : 1` split with wrapped `name@shortID` and compact `Local copy` + `Download…` buttons; Runs clamps long commands behind `Full command` |

## Verification

- `go vet ./...` and `go test ./internal/... ./tests -run 'TestArtifact|TestExecRecordsRuns|TestRenderMarkdown|TestReadCached'` passed at the repository root.
- `go vet ./...`, `go vet -tags 'desktop_smoke,ctxferry_test' ./...`, `go test ./...`, and `go test -tags ctxferry_test ./...` passed in `cmd/ctxferry-desktop`.
- `python3 cmd/ctxferry-desktop/capture_redesign.py /tmp/ctxferry-artifacts-capture-v3` passed all 32 wide and compact native frames.
