package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderMarkdownWithMetaIncludesTopBarFilesAndRun(t *testing.T) {
	exit := 1
	tree := artifactTree{
		Format: 1,
		Files: []artifactFile{
			{Path: "index.md", Size: 120, SHA256: strings.Repeat("a", 64), Type: "text/markdown"},
			{Path: "sub/details.md", Size: 80, SHA256: strings.Repeat("b", 64), Type: "text/markdown"},
		},
	}
	spec := ArtifactSpec{
		Kind:      ArtifactReport,
		Name:      "latency-review",
		Summary:   "Why p95 regressed",
		CreatedAt: "2026-12-09T07:28:00Z",
	}
	meta := &artifactPageMeta{
		ID:          "947264d4-1111-2222-3333-444444444444",
		Name:        spec.Name,
		Kind:        spec.Kind,
		Summary:     spec.Summary,
		CreatedAt:   spec.CreatedAt,
		ProjectSlug: "atlas-api",
		CurrentPath: "sub/details.md",
		Files:       bundleFilesFor(tree, spec, "sub/details.md"),
		Run: &Run{
			RunSpec: RunSpec{
				Label:    "latency-bench",
				Command:  []string{"go", "test", "./..."},
				ExitCode: &exit,
				Revision: "039b6bc1234567890",
				Branch:   "main",
			},
			Device: "legion-pc",
		},
	}
	src := []byte("# Details\n\n## One\n\n```go\nfmt.Println(1)\n```\n\n## Two\n\n## Three\n")
	html := string(renderMarkdownWithMeta(src, spec.Name, meta))
	for _, want := range []string{
		`href="../../../index.html"`,
		`href="../../../p/atlas-api/index.html"`,
		`href="../../../p/atlas-api/latest/latency-review.html"`,
		`data-copy="latency-review@947264d4"`,
		`Files (2)`,
		`href="../index.html"`,
		`Run “latency-bench”`,
		`exit 1`,
		`code-copy`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered markdown missing %q", want)
		}
	}

	meta.Local = true
	localHTML := string(renderMarkdownWithMeta(src, spec.Name, meta))
	if !strings.Contains(localHTML, "Local copy") || strings.Contains(localHTML, "Latest version") {
		t.Errorf("local copy topbar unexpected: %s", localHTML[:min(len(localHTML), 600)])
	}
}

func TestReadCachedArtifactContentsAndPins(t *testing.T) {
	a := App{DataDir: t.TempDir()}
	content := []byte("# Report\n\nLine two\n")
	fileHash := digest(content)
	if err := os.MkdirAll(a.cacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.cacheDir(), fileHash), content, 0600); err != nil {
		t.Fatal(err)
	}
	tree := artifactTree{
		Format: 1,
		Files: []artifactFile{
			{Path: "index.md", Size: int64(len(content)), SHA256: fileHash, Type: "text/markdown"},
		},
	}
	manifest := []byte(mustJSON(tree))
	treeHash := digest(manifest)
	if err := os.WriteFile(filepath.Join(a.cacheDir(), treeHash), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	item := Artifact{
		ID: "11111111-2222-3333-4444-555555555555",
		ArtifactSpec: ArtifactSpec{
			Kind:  ArtifactReport,
			Name:  "review",
			Entry: "index.md",
			Tree:  ArtifactTreeRef{SHA256: treeHash, Files: 1, Bytes: int64(len(content))},
		},
	}
	got := a.ReadCachedArtifactContents(item)
	if !got.Cached || len(got.Files) != 1 || !got.Files[0].Cached || got.PreviewPath != "index.md" || got.PreviewText != string(content) || got.PreviewTruncated {
		t.Fatalf("cached contents: %+v", got)
	}

	pins, err := a.SetArtifactPinned(item.ID, true)
	if err != nil || !pins[item.ID] {
		t.Fatalf("pin: %v %v", pins, err)
	}
	if reread := a.ReadPinnedArtifacts(); !reread[item.ID] {
		t.Fatalf("reread pins: %v", reread)
	}
	pins, err = a.SetArtifactPinned(item.ID, false)
	if err != nil || pins[item.ID] {
		t.Fatalf("unpin: %v %v", pins, err)
	}
}


func TestReadCachedArtifactContentsPartiallyEvicted(t *testing.T) {
	a := App{DataDir: t.TempDir()}
	kept := []byte("# Kept\n")
	keptHash := digest(kept)
	evictedHash := digest([]byte("evicted payload"))
	if err := os.MkdirAll(a.cacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.cacheDir(), keptHash), kept, 0600); err != nil {
		t.Fatal(err)
	}
	tree := artifactTree{
		Format: 1,
		Files: []artifactFile{
			{Path: "index.md", Size: int64(len(kept)), SHA256: keptHash, Type: "text/markdown"},
			{Path: "evicted.log", Size: 15, SHA256: evictedHash, Type: "text/plain"},
		},
	}
	manifest := []byte(mustJSON(tree))
	treeHash := digest(manifest)
	if err := os.WriteFile(filepath.Join(a.cacheDir(), treeHash), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	item := Artifact{
		ID: "33333333-4444-5555-6666-777777777777",
		ArtifactSpec: ArtifactSpec{
			Kind:  ArtifactReport,
			Name:  "partial",
			Entry: "index.md",
			Tree:  ArtifactTreeRef{SHA256: treeHash, Files: 2, Bytes: int64(len(kept)) + 15},
		},
	}
	got := a.ReadCachedArtifactContents(item)
	if !got.Cached || len(got.Files) != 2 || !got.Files[0].Cached || got.Files[1].Cached {
		t.Fatalf("partial cache mismatch: %+v", got)
	}
}
