package app

import (
	"context"
	"database/sql"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// RunInput is what exec knows about a finished execution.
type RunInput struct {
	ID         string
	ProjectID  string
	Label      string
	Command    []string
	ExitCode   *int
	Variant    string
	Uses       []string
	Inputs     []string
	StartedAt  time.Time
	FinishedAt time.Time
	// Dir is the checkout whose revision the run used.
	Dir string
	// Source is the checkout's state when the run started; without it,
	// RecordRun reads Dir's current state.
	Source *RunSource
}

// RunSource is a checkout's Git state.
type RunSource struct {
	Revision, Branch string
	Dirty            bool
}

// SnapshotRunSource reads a checkout's Git state before a run changes it.
func SnapshotRunSource(ctx context.Context, dir string) *RunSource {
	revision, branch, dirty := gitState(ctx, dir)
	return &RunSource{revision, branch, dirty}
}

// gitState reads the revision, branch and dirty state of a checkout without
// contacting a remote. Outside Git it reports nothing.
func gitState(ctx context.Context, dir string) (revision, branch string, dirty bool) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := discoveryGit(ctx, dir, "rev-parse", "--verify", "HEAD").Output()
	if err != nil {
		return "", "", false
	}
	revision = strings.TrimSpace(string(out))
	if !commitHash.MatchString(revision) {
		return "", "", false
	}
	status, err := discoveryGit(ctx, dir, "status", "--porcelain", "--untracked-files=no").Output()
	dirty = err == nil && len(strings.TrimSpace(string(status))) > 0
	return revision, gitBranch(ctx, dir), dirty
}

// RecordRun publishes the provenance of a finished execution.
func (a App) RecordRun(ctx context.Context, in RunInput) (Run, error) {
	db, err := a.openStore(ctx)
	if err != nil {
		return Run{}, err
	}
	defer db.Close()
	source := in.Source
	if source == nil {
		source = SnapshotRunSource(ctx, in.Dir)
	}
	spec := RunSpec{Label: in.Label, Command: in.Command, ExitCode: in.ExitCode, Variant: in.Variant, Uses: in.Uses, Inputs: in.Inputs,
		Revision: source.Revision, Branch: source.Branch, Dirty: source.Dirty, StartedAt: in.StartedAt.UTC().Format(time.RFC3339Nano), FinishedAt: in.FinishedAt.UTC().Format(time.RFC3339Nano),
		OS: runtime.GOOS, Arch: runtime.GOARCH}
	var out Run
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		device, err := readDevice(ctx, c)
		if err != nil {
			return false, err
		}
		spec.DeviceID = device.ID
		if !validRunSpec(spec) || !validUUID(in.ID) {
			return false, Fail("invalid-run", "the run's provenance is not valid")
		}
		env := publishedEnvelope{ID: in.ID, Kind: runKind, Scope: Scope{"project", in.ProjectID}, Policy: Policy{"shared", "full"}, Payload: spec}
		if err := newRevision(ctx, c, &env); err != nil {
			return false, err
		}
		if err := saveEnvelope(ctx, c, env); err != nil {
			return false, err
		}
		out = Run{ID: in.ID, RunSpec: spec, ProjectID: in.ProjectID, Device: device.Name}
		return true, nil
	})
	return out, err
}

type RunList struct {
	Runs []Run `json:"runs"`
}

func (a App) ListRuns(ctx context.Context, selector, cwd string) (RunList, error) {
	out := RunList{Runs: []Run{}}
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	runs, err := projectRuns(ctx, db, resolution.Project.ID)
	if err != nil {
		return out, err
	}
	for _, r := range runs {
		out.Runs = append(out.Runs, r)
	}
	slices.SortFunc(out.Runs, func(x, y Run) int { return strings.Compare(y.FinishedAt, x.FinishedAt) })
	return out, nil
}

// RunDetail is one run and the artifacts it produced.
type RunDetail struct {
	Run       Run        `json:"run"`
	Artifacts []Artifact `json:"artifacts"`
}

func (a App) InspectRun(ctx context.Context, selector, cwd, id string) (RunDetail, error) {
	out := RunDetail{Artifacts: []Artifact{}}
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	runs, err := projectRuns(ctx, db, resolution.Project.ID)
	if err != nil {
		return out, err
	}
	run, ok := runs[id]
	if !ok {
		return out, Fail("run-not-found", "run "+id+" was not found in this Project")
	}
	out.Run = run
	list, err := a.listArtifacts(ctx, db, resolution.Project.ID, ArtifactFilter{Run: id})
	out.Artifacts = list.Artifacts
	return out, err
}

// NoteRun replaces a run's summary, such as an agent's conclusion.
func (a App) NoteRun(ctx context.Context, selector, cwd, id, summary string) (Run, error) {
	if !plainText(summary, 4096) {
		return Run{}, Fail("usage", "a run summary is at most 4096 bytes of text")
	}
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return Run{}, err
	}
	defer db.Close()
	var out Run
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		var raw []byte
		err := c.QueryRowContext(ctx, "SELECT metadata FROM records WHERE id=? AND kind=? AND project_id=?", id, runKind, resolution.Project.ID).Scan(&raw)
		if err == sql.ErrNoRows {
			return false, Fail("run-not-found", "run "+id+" was not found in this Project")
		}
		if err != nil {
			return false, err
		}
		if err := requireNoConflict(ctx, c, id); err != nil {
			return false, err
		}
		r, err := decodeRecord(raw)
		if err != nil {
			return false, err
		}
		spec := r.Run
		spec.Summary = summary
		env := r.publishedEnvelope
		env.Payload = spec
		if err := newRevision(ctx, c, &env); err != nil {
			return false, err
		}
		if err := saveEnvelope(ctx, c, env); err != nil {
			return false, err
		}
		out = Run{ID: id, RunSpec: spec, ProjectID: resolution.Project.ID}
		return true, nil
	})
	return out, err
}

// ArtifactFilter narrows artifact list.
type ArtifactFilter struct {
	Kind, Name, Run string
	Latest          bool
}

type ArtifactList struct {
	Artifacts []Artifact `json:"artifacts"`
}

func (a App) ListArtifacts(ctx context.Context, selector, cwd string, f ArtifactFilter) (ArtifactList, error) {
	if f.Kind != "" && !slices.Contains(artifactKinds, f.Kind) {
		return ArtifactList{}, Fail("usage", "--kind must be report, result, trace or fixture")
	}
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return ArtifactList{}, err
	}
	defer db.Close()
	return a.listArtifacts(ctx, db, resolution.Project.ID, f)
}

func (a App) listArtifacts(ctx context.Context, q projectReader, projectID string, f ArtifactFilter) (ArtifactList, error) {
	out := ArtifactList{Artifacts: []Artifact{}}
	rows, err := projectArtifacts(ctx, q, projectID, false)
	if err != nil {
		return out, err
	}
	runs, err := projectRuns(ctx, q, projectID)
	if err != nil {
		return out, err
	}
	site := ""
	if spec, _, found, err := readArtifactStore(ctx, q); err != nil {
		return out, err
	} else if found && spec.Site != nil {
		site = spec.Site.URL
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if f.Kind != "" && row.spec.Kind != f.Kind || f.Name != "" && row.spec.Name != f.Name || f.Run != "" && row.spec.RunID != f.Run {
			continue
		}
		if f.Latest && seen[row.spec.Name] {
			continue
		}
		seen[row.spec.Name] = true
		out.Artifacts = append(out.Artifacts, row.view(site, runs))
	}
	return out, nil
}

// ArtifactDetail is one artifact with its file list when it is available.
type ArtifactDetail struct {
	Artifact Artifact       `json:"artifact"`
	Files    []artifactFile `json:"files,omitempty"`
	// FilesUnavailable explains a missing file list.
	FilesUnavailable string `json:"filesUnavailable,omitempty"`
}

func (a App) InspectArtifact(ctx context.Context, selector, cwd, ref string) (ArtifactDetail, error) {
	var out ArtifactDetail
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	rows, err := projectArtifacts(ctx, db, resolution.Project.ID, false)
	if err != nil {
		return out, err
	}
	row, err := resolveArtifactRef(rows, ref)
	if err != nil {
		return out, err
	}
	if out.Artifact, err = a.readArtifact(ctx, db, resolution.Project.ID, row.env.ID); err != nil {
		return out, err
	}
	tree, err := (&fetcher{app: a, db: db}).tree(ctx, row)
	if err != nil {
		out.FilesUnavailable = Classify(err).Message
		return out, nil
	}
	for i := range tree.Files {
		tree.Files[i].Object = ""
	}
	out.Files = tree.Files
	return out, nil
}

// collectFiles expands --collect globs relative to root. "**" matches any
// number of directories; other segments use path.Match. As in a shell, a
// wildcard does not match a hidden name. The first few files that only this
// rule excludes are returned as omitted, or the hidden directory holding them.
func collectFiles(root string, patterns []string) (out []bundleFile, omitted []string, err error) {
	for _, p := range patterns {
		if p == "" || path.IsAbs(p) || strings.Contains(p, "..") || strings.Contains(p, "\\") {
			return nil, nil, Fail("usage", "--collect takes a relative glob such as 'TestResults/**/*.trx'")
		}
		if _, err := path.Match(strings.ReplaceAll(p, "**", "x"), ""); err != nil {
			return nil, nil, Fail("usage", "invalid --collect glob "+p)
		}
	}
	matches := func(rel string, hidden bool) bool {
		return slices.ContainsFunc(patterns, func(p string) bool {
			return globMatch(strings.Split(p, "/"), strings.Split(rel, "/"), hidden)
		})
	}
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // Unreadable directories hold nothing to collect.
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if file == root || !d.IsDir() && !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			entered := !strings.HasPrefix(d.Name(), ".") || slices.ContainsFunc(patterns, func(p string) bool {
				return globEnters(strings.Split(p, "/"), strings.Split(rel, "/"))
			})
			if entered {
				return nil
			}
			if len(omitted) < maxOmitted && holdsFile(file, rel, func(rel string) bool { return matches(rel, true) }) {
				omitted = append(omitted, rel+"/")
			}
			return filepath.SkipDir
		}
		if matches(rel, false) {
			out = append(out, bundleFile{rel, file})
		} else if len(omitted) < maxOmitted && matches(rel, true) {
			omitted = append(omitted, rel)
		}
		if len(out) > 100000 {
			return Fail("size-limit", "--collect matched more than 100000 files")
		}
		return nil
	})
	return out, omitted, err
}

// maxOmitted is one more than someOf names, so it can still say "and more".
const maxOmitted = 4

// holdsFile reports whether a regular file below dir, whose path is rel,
// matches. It stops at the first.
func holdsFile(dir, rel string, match func(rel string) bool) bool {
	found := false
	_ = filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // Unreadable directories hold nothing to collect.
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		below, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		if found = match(path.Join(rel, filepath.ToSlash(below))); found {
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// globEnters reports whether pattern can match a path below dir without a
// wildcard matching one of dir's hidden names.
func globEnters(pattern, dir []string) bool {
	if len(pattern) == 0 {
		return false
	}
	if len(dir) == 0 {
		return true
	}
	hidden := strings.HasPrefix(dir[0], ".")
	if pattern[0] == "**" {
		return globEnters(pattern[1:], dir) || !hidden && globEnters(pattern, dir[1:])
	}
	if hidden && !strings.HasPrefix(pattern[0], ".") {
		return false
	}
	ok, _ := path.Match(pattern[0], dir[0])
	return ok && globEnters(pattern[1:], dir[1:])
}

// globMatch matches path segments. Unless hidden is set, a segment that
// starts with a dot needs a pattern segment that does too.
func globMatch(pattern, name []string, hidden bool) bool {
	if len(pattern) == 0 {
		return len(name) == 0
	}
	if pattern[0] == "**" {
		for i := 0; i <= len(name); i++ {
			if globMatch(pattern[1:], name[i:], hidden) {
				return true
			}
			if i < len(name) && !hidden && strings.HasPrefix(name[i], ".") {
				return false
			}
		}
		return false
	}
	if len(name) == 0 {
		return false
	}
	if !hidden && strings.HasPrefix(name[0], ".") && !strings.HasPrefix(pattern[0], ".") {
		return false
	}
	ok, _ := path.Match(pattern[0], name[0])
	return ok && globMatch(pattern[1:], name[1:], hidden)
}

// RunCapture is what exec stores after a run.
type RunCapture struct {
	Run      Run
	Root     string
	Name     string
	Output   string // a captured output log, or ""
	Collect  []string
	Warnings []string
	NoWait   bool
}

// CaptureRun stores a run's output and collected files as artifacts of the run.
func (a App) CaptureRun(ctx context.Context, c RunCapture) ([]Artifact, []string, error) {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	var out []Artifact
	var warnings []string
	add := func(files []bundleFile, kind, name string) error {
		res, err := a.addBundle(ctx, db, c.Run.ProjectID, files, name, ArtifactAddInput{Kind: kind, RunID: c.Run.ID, NoWait: c.NoWait, Yes: true, KeepFlagged: true})
		if err != nil {
			return err
		}
		if res.Warning != "" {
			warnings = append(warnings, name+": "+res.Warning)
		}
		out = append(out, res.Artifact)
		return nil
	}
	if c.Output != "" {
		if err := add([]bundleFile{{"output.log", c.Output}}, ArtifactTrace, suffixedName(c.Name, "-output")); err != nil {
			return out, warnings, err
		}
	}
	if len(c.Collect) > 0 {
		files, omitted, err := collectFiles(c.Root, c.Collect)
		if err != nil {
			return out, warnings, err
		}
		if len(omitted) > 0 {
			warnings = append(warnings, "--collect left out hidden files ("+someOf(omitted)+"); name the dot in the glob to include them")
		}
		if len(files) == 0 {
			warnings = append(warnings, "--collect matched no files")
		} else if err := add(files, ArtifactResult, suffixedName(c.Name, "-results")); err != nil {
			return out, warnings, err
		}
	}
	return out, warnings, nil
}

// suffixedName shortens name so that name+suffix is still an artifact name.
func suffixedName(name, suffix string) string {
	if max := 63 - len(suffix); len(name) > max {
		name = strings.TrimRight(name[:max], "-._")
	}
	if name == "" {
		name = "run"
	}
	return name + suffix
}

// ExecArtifact materializes a fixture for one exec run.
func (a App) ExecArtifact(ctx context.Context, projectID, ref, dest string) (Artifact, error) {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return Artifact{}, err
	}
	defer db.Close()
	rows, err := projectArtifacts(ctx, db, projectID, false)
	if err != nil {
		return Artifact{}, err
	}
	row, err := resolveArtifactRef(rows, ref)
	if err != nil {
		return Artifact{}, err
	}
	if _, err := a.materialize(ctx, &fetcher{app: a, db: db}, row, dest); err != nil {
		return Artifact{}, err
	}
	return a.readArtifact(ctx, db, projectID, row.env.ID)
}
