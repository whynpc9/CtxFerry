package app

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func readGitSkill(ctx context.Context, pkg *SkillPackage, input SkillImport) (skillPayload, error) {
	var payload skillPayload
	pkg.SourceKind = "git"
	source, err := gitSource(input.Git)
	if err != nil {
		return payload, err
	}
	pkg.SourceURL = source
	if input.Subdir != "" && input.Subdir != "." {
		if !validateSkillPath(input.Subdir) {
			return payload, Fail("usage", "subdir must be a portable repository-relative path")
		}
		pkg.Subdir = input.Subdir
	}
	ref := input.Ref
	if !skillObjectID(ref) {
		tag, ok := strings.CutPrefix(ref, "refs/tags/")
		if !ok || tag == "" || strings.Contains(tag, ":") {
			return payload, Fail("usage", "ref must be a full commit hash or refs/tags/<release>")
		}
		pkg.Release = tag
	}
	err = withGitTree(ctx, source, ref, pkg.Subdir, func(tree fetchedTree) error {
		pkg.Commit = tree.commit
		for _, entry := range tree.entries {
			if entry.mode != "100644" && entry.mode != "100755" || !validateSkillPath(entry.path) {
				return Fail("invalid-skill", fmt.Sprintf("unsupported Git tree entry %q", entry.path))
			}
			if entry.size > skillMaxBytes-payload.size || len(payload.files) >= skillMaxFiles {
				return Fail("skill-too-large", "a Skill may contain at most 2048 files and 32 MiB of content")
			}
			data, err := tree.read(entry)
			if err != nil {
				return err
			}
			if err := payload.add(entry.path, entry.mode == "100755", data); err != nil {
				return err
			}
		}
		return nil
	})
	return payload, err
}

// gitSource validates a Git URL or absolute repository path and returns it as
// a URL. It never holds a password.
func gitSource(source string) (string, error) {
	if filepath.IsAbs(source) {
		return skillFileURL(filepath.Clean(source)), nil
	}
	u, err := url.Parse(source)
	if err != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path == "" {
		return "", Fail("usage", "provide a Git URL without credentials, query or fragment, or an absolute Git repository path")
	}
	switch u.Scheme {
	case "https", "ssh":
		password := false
		if u.User != nil {
			_, password = u.User.Password()
		}
		if u.Hostname() == "" || password || u.Scheme == "https" && u.User != nil ||
			u.Scheme == "ssh" && (strings.HasPrefix(u.Hostname(), "-") || u.User != nil && strings.HasPrefix(u.User.Username(), "-")) {
			return "", Fail("usage", "invalid Git URL or embedded credentials")
		}
	case "file":
		if u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") {
			return "", Fail("usage", "file Git URLs must point to an absolute local path")
		}
	default:
		return "", Fail("usage", "Git sources must use HTTPS, SSH, file URLs or absolute paths")
	}
	return u.String(), nil
}

type fetchedFile struct {
	mode, object, path string
	size               int
}

// fetchedTree is one fetched commit's tree, or a directory in it.
type fetchedTree struct {
	commit  string
	entries []fetchedFile // files, links and submodules, not directories
	read    func(fetchedFile) ([]byte, error)
}

// withGitTree fetches one commit, named by a full hash, refs/tags/<tag> or
// HEAD, into a scratch repository and passes the tree at subdir to use.
func withGitTree(ctx context.Context, source, ref, subdir string, use func(fetchedTree) error) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "ctxferry-skill-git-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) // Remove the private Git object scratch directory.
	hash := skillObjectID(ref)
	init := []string{"init", "--bare", "--template="}
	if hash && len(ref) == 64 {
		init = append(init, "--object-format=sha256")
	}
	if _, err := syncGit(ctx, dir, nil, init...); err != nil {
		return err
	}
	if strings.HasPrefix(ref, "refs/") {
		if _, err := syncGit(ctx, dir, nil, "check-ref-format", ref); err != nil {
			return Fail("usage", "ref must name a valid Git tag")
		}
	}
	if _, err := syncGit(ctx, dir, nil, "fetch", "--depth=1", "--no-tags", "--no-recurse-submodules", "--", source, ref); err != nil {
		return err
	}
	commit, err := syncGit(ctx, dir, nil, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return err
	}
	if !skillObjectID(commit) || hash && !strings.EqualFold(ref, commit) {
		return Fail("invalid-skill", "fetched Git object does not match the pinned commit")
	}
	tree := commit + "^{tree}"
	if subdir != "" && subdir != "." {
		tree = commit + ":" + subdir
	}
	listing, err := syncGitRaw(ctx, dir, nil, "ls-tree", "-rlz", tree)
	if err != nil {
		return err
	}
	out := fetchedTree{commit: commit, read: func(e fetchedFile) ([]byte, error) {
		raw, err := syncGitRaw(ctx, dir, nil, "cat-file", "blob", e.object)
		if err != nil {
			return nil, err
		}
		if len(raw) != e.size {
			return nil, Fail("invalid-skill", "Git blob does not match its tree entry")
		}
		return []byte(raw), nil
	}}
	for row := range strings.SplitSeq(strings.TrimSuffix(listing, "\x00"), "\x00") {
		if row == "" {
			continue
		}
		header, path, ok := strings.Cut(row, "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 4 || !skillObjectID(fields[2]) {
			return Fail("invalid-skill", fmt.Sprintf("unsupported Git tree entry %q", path))
		}
		entry := fetchedFile{mode: fields[0], object: fields[2], path: path}
		if fields[1] == "blob" {
			if entry.size, err = strconv.Atoi(fields[3]); err != nil || entry.size < 0 {
				return Fail("invalid-skill", fmt.Sprintf("unsupported Git tree entry %q", path))
			}
		}
		out.entries = append(out.entries, entry)
	}
	return use(out)
}

func skillObjectID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
