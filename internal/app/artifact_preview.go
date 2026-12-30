package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

const artifactPreviewMaxBytes = 16 << 10

// ArtifactCachedFile describes one file recorded in a bundle's cached tree.
type ArtifactCachedFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Type   string `json:"type"`
	Cached bool   `json:"cached"`
}

// ArtifactCachedContents holds the file list and optional text preview read
// strictly from this device's local artifact cache (never contacting R2).
type ArtifactCachedContents struct {
	Cached           bool                 `json:"cached"`
	Files            []ArtifactCachedFile `json:"files,omitempty"`
	PreviewPath      string               `json:"previewPath,omitempty"`
	PreviewText      string               `json:"previewText,omitempty"`
	PreviewTruncated bool                 `json:"previewTruncated,omitempty"`
}

// ReadCachedArtifactContents inspects this device's local blob cache for the
// bundle's tree manifest and a bounded text preview of its entry or first
// text file. It never fetches over the network or reads provider secrets.
func (a App) ReadCachedArtifactContents(item Artifact) ArtifactCachedContents {
	if item.Tree.SHA256 == "" {
		return ArtifactCachedContents{}
	}
	manifest, err := a.cachedBlob(item.Tree.SHA256)
	if err != nil {
		return ArtifactCachedContents{}
	}
	encrypted := item.Encrypted && item.Tree.Object != ""
	tree, err := decodeTree(manifest, item.Tree, encrypted)
	if err != nil {
		// Unuploaded local encrypted bundles keep a plaintext manifest without Object keys.
		tree, err = decodeTree(manifest, item.Tree, false)
		if err != nil {
			return ArtifactCachedContents{}
		}
	}
	out := ArtifactCachedContents{
		Cached: true,
		Files:  make([]ArtifactCachedFile, 0, len(tree.Files)),
	}
	var previewCandidate *artifactFile
	for i := range tree.Files {
		f := &tree.Files[i]
		cached := a.blobCached(f.SHA256, f.Size)
		out.Files = append(out.Files, ArtifactCachedFile{
			Path:   f.Path,
			Size:   f.Size,
			Type:   f.Type,
			Cached: cached,
		})
		if !cached || !isPreviewableText(f.Path, f.Type) {
			continue
		}
		if item.Entry != "" && f.Path == item.Entry {
			previewCandidate = f
		} else if previewCandidate == nil {
			previewCandidate = f
		}
	}
	if previewCandidate != nil {
		if text, truncated, ok := a.readCachedTextPreview(previewCandidate.SHA256, previewCandidate.Size); ok {
			out.PreviewPath = previewCandidate.Path
			out.PreviewText = text
			out.PreviewTruncated = truncated
		}
	}
	return out
}

func (a App) blobCached(hash string, size int64) bool {
	if !validArtifactHash(hash) {
		return false
	}
	info, err := os.Stat(a.cachePath(hash))
	return err == nil && !info.IsDir() && info.Size() == size
}

func isPreviewableText(filePath, mediaType string) bool {
	mt := strings.ToLower(strings.TrimSpace(strings.Split(mediaType, ";")[0]))
	if strings.HasPrefix(mt, "text/") ||
		mt == "application/json" ||
		mt == "application/xml" ||
		mt == "application/yaml" ||
		mt == "application/x-yaml" ||
		mt == "application/toml" {
		return true
	}
	switch strings.ToLower(path.Ext(filePath)) {
	case ".md", ".markdown", ".txt", ".log", ".json", ".jsonl", ".yaml", ".yml", ".toml", ".xml", ".trx", ".csv", ".tsv", ".html", ".htm", ".css", ".js", ".ts", ".go", ".py", ".sh", ".sql", ".diff", ".patch":
		return true
	}
	return false
}

func (a App) readCachedTextPreview(hash string, size int64) (string, bool, bool) {
	f, err := a.openCached(hash, size)
	if err != nil {
		return "", false, false
	}
	defer f.Close()
	limit := int64(artifactPreviewMaxBytes)
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return "", false, false
	}
	truncated := int64(len(raw)) > limit
	if truncated {
		raw = raw[:limit]
		// Trim trailing incomplete UTF-8 rune bytes caused by byte truncation.
		for len(raw) > 0 && !utf8.Valid(raw) {
			raw = raw[:len(raw)-1]
		}
	}
	if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return "", false, false
	}
	return string(raw), truncated, true
}

// ---------- Device-local artifact pins ----------

var artifactPinsMu sync.Mutex

type artifactPinsFile struct {
	Version int      `json:"version"`
	IDs     []string `json:"ids"`
}

func (a App) artifactPinsPath() string {
	return filepath.Join(a.artifactRoot(), "pinned.json")
}

// ReadPinnedArtifacts returns the set of artifact IDs pinned on this device.
// Pins are strictly device-local UI preferences and never sync.
func (a App) ReadPinnedArtifacts() map[string]bool {
	artifactPinsMu.Lock()
	defer artifactPinsMu.Unlock()
	return a.readPinnedArtifactsLocked()
}

func (a App) readPinnedArtifactsLocked() map[string]bool {
	out := map[string]bool{}
	raw, err := os.ReadFile(a.artifactPinsPath())
	if err != nil {
		return out
	}
	var doc artifactPinsFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return out
	}
	for _, id := range doc.IDs {
		if id != "" {
			out[id] = true
		}
	}
	return out
}

// SetArtifactPinned updates one artifact's device-local pin state and returns
// the resulting set of pinned artifact IDs.
func (a App) SetArtifactPinned(id string, pinned bool) (map[string]bool, error) {
	artifactPinsMu.Lock()
	defer artifactPinsMu.Unlock()
	pins := a.readPinnedArtifactsLocked()
	if id == "" {
		return pins, nil
	}
	if pinned {
		pins[id] = true
	} else {
		delete(pins, id)
	}
	return a.writePinnedArtifactsLocked(pins)
}

// SavePinnedArtifacts atomically persists the full set of pinned artifact IDs
// on this device. Callers pass the desired snapshot so concurrent toggles stay
// serialized without losing updates.
func (a App) SavePinnedArtifacts(desired map[string]bool) (map[string]bool, error) {
	artifactPinsMu.Lock()
	defer artifactPinsMu.Unlock()
	clean := make(map[string]bool, len(desired))
	for id, on := range desired {
		if on && id != "" {
			clean[id] = true
		}
	}
	return a.writePinnedArtifactsLocked(clean)
}

func (a App) writePinnedArtifactsLocked(pins map[string]bool) (map[string]bool, error) {
	ids := make([]string, 0, len(pins))
	for k := range pins {
		ids = append(ids, k)
	}
	slices.Sort(ids)
	data, err := json.MarshalIndent(artifactPinsFile{Version: 1, IDs: ids}, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	dir := a.artifactRoot()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(dir, ".pinned-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return nil, err
	}
	if err := tmp.Chmod(0600); err != nil && !errors.Is(err, os.ErrNotExist) {
		tmp.Close()
		os.Remove(tmpName)
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return nil, err
	}
	if err := os.Rename(tmpName, a.artifactPinsPath()); err != nil {
		os.Remove(tmpName)
		return nil, err
	}
	return pins, nil
}
