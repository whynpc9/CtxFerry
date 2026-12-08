package app

import (
	"bytes"
	"context"
	"database/sql"
	"strconv"
	"strings"
)

const (
	routinePublicationBudget = 5 << 20
	historyWarningBytes      = 100 << 20
	// legacyObjectLimit is the largest object a snapshot published before
	// ADR 0005 may still hold: an artifact payload, which the next
	// publication prunes.
	legacyObjectLimit = 5 << 20
	// legacyObjectBudget bounds those objects in one snapshot.
	legacyObjectBudget = 320 << 20
)

type SyncHistory struct {
	RawBytes int64  `json:"rawBytes"`
	Warning  string `json:"warning,omitempty"`
}

func syncHistory(size int64) *SyncHistory {
	h := &SyncHistory{RawBytes: size}
	if size >= historyWarningBytes {
		h.Warning = "Git history is about 100 MiB or more. Published plaintext remains in history."
	}
	return h
}

// Raw sizes of distinct reachable Git objects are independent of the local
// repository's packing and exclude unrelated, rejected or abandoned candidates.
func measureSyncHistory(ctx context.Context, dir, head string) (int64, error) {
	ids, err := syncGitRaw(ctx, dir, nil, "rev-list", "--objects", "--no-object-names", head, "--")
	if err != nil {
		return 0, err
	}
	sizes, err := syncGit(ctx, dir, []byte(ids), "cat-file", "--batch-check=%(objectsize)")
	if err != nil {
		return 0, err
	}
	var total int64
	for _, line := range strings.Split(sizes, "\n") {
		size, err := strconv.ParseInt(line, 10, 64)
		if err != nil || size < 0 || total+size < total {
			return 0, Fail("incomplete", "could not measure confirmed Git history")
		}
		total += size
	}
	return syncHistorySize(total), nil
}

func saveSyncHistory(ctx context.Context, c *sql.Conn, size int64) error {
	_, err := c.ExecContext(ctx, "UPDATE sync_state SET history_bytes=?", size)
	return err
}

const publicationBudgetReason = "publication-budget"

// Budget complete dependency units. A single indivisible unit can exceed the
// target, so large related edits can still make progress.
func limitPublicationUnits(remote, local map[string][]byte, ops []operation, edges map[string][]string, blocked map[string]string) error {
	eligible := map[string]operation{}
	objects := map[string][]string{}
	owners := map[string]string{}
	for _, o := range ops {
		if blocked[o.id] != "" {
			continue
		}
		eligible[o.id] = o
		for _, b := range [][]byte{o.proposed, o.base} {
			if len(b) == 0 {
				continue
			}
			r, err := decodeRecord(b)
			if err != nil {
				return err
			}
			if bytes.Equal(b, o.proposed) {
				objects[o.id] = r.publishedObjectPaths()
			}
			for _, key := range uniquenessKeys(r) {
				if other := owners[key]; other != "" && other != o.id {
					edges[o.id] = append(edges[o.id], other)
					edges[other] = append(edges[other], o.id)
				}
				owners[key] = o.id
			}
		}
	}
	seen := map[string]bool{}
	reused := map[string]bool{}
	var added int
	for _, o := range ops {
		if _, ok := eligible[o.id]; !ok || seen[o.id] {
			continue
		}
		group := []string{o.id}
		seen[o.id] = true
		paths := map[string]bool{}
		var size int
		for i := 0; i < len(group); i++ {
			id := group[i]
			pending := eligible[id]
			if !bytes.Equal(remote[recordPath(id)], pending.proposed) {
				size += len(pending.proposed)
			}
			for _, path := range objects[id] {
				if _, exists := remote[path]; !exists && !reused[path] && !paths[path] {
					size += len(local[path])
					paths[path] = true
				}
			}
			for _, dependency := range edges[id] {
				if !seen[dependency] {
					seen[dependency] = true
					group = append(group, dependency)
				}
			}
		}
		if added > 0 && added+size > routinePublicationBudget {
			for _, id := range group {
				blocked[id] = publicationBudgetReason
			}
			continue
		}
		added += size
		for path := range paths {
			reused[path] = true
		}
	}
	return nil
}

// Drop objects no record references, such as a replaced document body or a
// payload published before ADR 0005, so they stop counting toward the
// current tree. Published history keeps them for an explicit restore from an
// earlier commit.
func pruneUnreferencedObjects(files map[string][]byte) error {
	used := map[string]bool{}
	for path, b := range files {
		if !strings.HasPrefix(path, "records/") {
			continue
		}
		r, err := decodeRecord(b)
		if err != nil {
			return err
		}
		for _, object := range r.publishedObjectPaths() {
			used[object] = true
		}
	}
	for path := range files {
		if strings.HasPrefix(path, "objects/") && !used[path] {
			delete(files, path)
		}
	}
	return nil
}
