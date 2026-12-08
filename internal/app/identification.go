package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/whynpc9/CtxFerry/internal/store"
)

type GitLocation struct {
	CheckoutRoot string `json:"checkoutRoot,omitempty"`
	GitDir       string `json:"gitDir,omitempty"`
	CommonDir    string `json:"commonDir,omitempty"`
	Status       string `json:"status"`
	remotes      []string
}

// Candidate is a Project that Git evidence associates with a directory.
type Candidate struct {
	Project  Project `json:"project"`
	Evidence string  `json:"evidence"`
}

type Resolution struct {
	Project    *Project    `json:"project"`
	Source     string      `json:"source"`
	Directory  string      `json:"directory"`
	Git        GitLocation `json:"git"`
	Device     Device      `json:"device"`
	Candidates []Candidate `json:"candidates"`
}

func discoveryGit(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", path}, args...)...)
	for _, name := range []string{"PATH", "PATHEXT", "HOME", "USERPROFILE", "SystemRoot", "WINDIR", "TMPDIR", "TMP", "TEMP"} {
		if value, present := os.LookupEnv(name); present {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", ExecMarker+"=1")
	return cmd
}

// Discovery never contacts a remote, invokes a shell, or trusts inherited Git locations.
func discoverGit(ctx context.Context, path string) GitLocation {
	return discoverGitLocation(ctx, path, true)
}

// A location-only check skips remote URLs, which may contain embedded credentials.
func discoverGitLocation(ctx context.Context, path string, includeRemotes bool) GitLocation {
	g := GitLocation{Status: "unavailable"}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) {
		out, err := discoveryGit(ctx, path, args...).Output()
		return strings.TrimSpace(string(out)), err
	}
	root, err := run("rev-parse", "--show-toplevel")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && strings.Contains(string(exit.Stderr), "not a git repository") {
			g.Status = "not-git"
		}
		return g
	}
	root, err = canonical(root)
	if err != nil {
		return g
	}
	gd, err := run("rev-parse", "--absolute-git-dir")
	if err != nil {
		return g
	}
	common, err := run("rev-parse", "--git-common-dir")
	if err != nil {
		return g
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(path, common)
	}
	common, err = canonical(common)
	if err != nil {
		return g
	}
	gd, err = canonical(gd)
	if err != nil {
		return g
	}
	g = GitLocation{CheckoutRoot: root, GitDir: gd, CommonDir: common, Status: "available"}
	if !includeRemotes {
		return g
	}
	names, err := run("remote")
	if err != nil {
		g.Status = "unavailable"
		return g
	}
	for _, name := range strings.Fields(names) {
		raw, err := run("config", "--get-all", "remote."+name+".url")
		if err != nil {
			continue
		}
		for _, v := range strings.Split(raw, "\n") {
			if n, e := normalizeRemote(v); e == nil && !slices.Contains(g.remotes, n) {
				g.remotes = append(g.remotes, n)
			}
		}
	}
	slices.Sort(g.remotes)
	return g
}

// gitBranch reports the current branch of a checkout, or "" on a detached
// HEAD, outside Git, or when Git is unavailable.
func gitBranch(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := discoveryGit(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var remoteSegment = func(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > 255 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~') {
			return false
		}
	}
	return true
}

// normalizeRemote turns a credential-free Git remote URL into
// <lowercase-host>[:port]/<lowercase-path>, keeping nested group paths and the
// owner, so forks never collapse into their upstream. It accepts
// git@host:path, ssh://user@host[:port]/path and http(s)://host[:port]/path,
// and rejects embedded credentials, queries, fragments and local transports.
func normalizeRemote(raw string) (string, error) {
	invalid := func() (string, error) {
		return "", Fail("invalid-remote", "remote must be a credential-free git@host:path, ssh://, https:// or http:// Git URL")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsFunc(raw, unicode.IsSpace) || strings.ContainsFunc(raw, unicode.IsControl) {
		return invalid()
	}
	if !strings.Contains(raw, "://") {
		// scp-like syntax: user@host:path. A bare host:path without a user is
		// also accepted by Git, but is indistinguishable from a local path.
		user, rest, ok := strings.Cut(raw, "@")
		host, p, found := strings.Cut(rest, ":")
		if !ok || !found || user == "" || strings.ContainsAny(user, ":/") || strings.HasPrefix(p, "/") && strings.HasPrefix(p, "//") {
			return invalid()
		}
		raw = "ssh://" + user + "@" + host + "/" + strings.TrimPrefix(p, "/")
	}
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.Host == "" {
		return invalid()
	}
	defaultPort := ""
	switch u.Scheme {
	case "https":
		defaultPort = "443"
		if u.User != nil {
			return invalid()
		}
	case "http":
		defaultPort = "80"
		if u.User != nil {
			return invalid()
		}
	case "ssh":
		defaultPort = "22"
		if u.User != nil {
			if _, hasPassword := u.User.Password(); hasPassword || u.User.Username() == "" {
				return invalid()
			}
		}
	default:
		return invalid()
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(host, ".") {
		return invalid()
	}
	if ip := net.ParseIP(host); ip == nil {
		for _, label := range strings.Split(host, ".") {
			if !hostLabel.MatchString(label) {
				return invalid()
			}
		}
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
			return invalid()
		}
		if port != defaultPort {
			host += ":" + port
		}
	}
	p := strings.ToLower(strings.Trim(u.Path, "/"))
	p = strings.TrimSuffix(p, ".git")
	if p == "" || u.RawPath != "" && u.RawPath != u.Path {
		return invalid()
	}
	for _, segment := range strings.Split(p, "/") {
		if !remoteSegment(segment) {
			return invalid()
		}
	}
	return host + "/" + p, nil
}

// validRemote reports a remote already in normalized form. A normalized
// remote no longer records its transport, and each transport omits only its
// own default port, so it is valid when any transport reproduces it.
func validRemote(remote string) bool {
	for _, prefix := range []string{"https://", "http://", "ssh://git@"} {
		if n, err := normalizeRemote(prefix + remote); err == nil && n == remote {
			return true
		}
	}
	return false
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type projectReader interface {
	queryer
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

const projectColumns = "id,slug,summary,remotes,subdir,tags,links,env,variants,auto_exec,created_at"

type scanner interface{ Scan(...any) error }

func scanProject(row scanner) (Project, error) {
	var p Project
	var remotes, tags, links, env, variants, autoExec string
	if err := row.Scan(&p.ID, &p.Slug, &p.Summary, &remotes, &p.Subdir, &tags, &links, &env, &variants, &autoExec, &p.CreatedAt); err != nil {
		return p, err
	}
	if json.Unmarshal([]byte(remotes), &p.Remotes) != nil || json.Unmarshal([]byte(tags), &p.Tags) != nil ||
		json.Unmarshal([]byte(links), &p.Links) != nil || json.Unmarshal([]byte(env), &p.Env) != nil ||
		json.Unmarshal([]byte(variants), &p.Variants) != nil || json.Unmarshal([]byte(autoExec), &p.AutoExec) != nil {
		return p, Fail("invalid-record", "stored Project topology is invalid")
	}
	p.normalize()
	return p, nil
}

// normalize replaces absent lists with empty ones so JSON stays stable.
func (p *Project) normalize() {
	if p.Remotes == nil {
		p.Remotes = []string{}
	}
	if p.Tags == nil {
		p.Tags = []string{}
	}
	if p.Links == nil {
		p.Links = []ProjectLink{}
	}
	if p.Subdir == "" {
		p.Subdir = "."
	}
	if p.Env == nil {
		p.Env = map[string]string{}
	}
	if len(p.Variants) == 0 {
		p.Variants = nil
	}
	for name, v := range p.Variants {
		if v.Env == nil {
			v.Env = map[string]string{}
			p.Variants[name] = v
		}
	}
	if len(p.AutoExec) == 0 {
		p.AutoExec = nil
	}
}

// projectEnvelopeRoom is generous room for the envelope fields (IDs,
// revisions, provenance, policy) around a published Project payload.
const projectEnvelopeRoom = 1024

// saveEditedProject stores a Project changed on this device. Each field can
// pass validateProject while JSON escaping (< as \u003c) grows the record
// past what a published record may hold, so the encoded size is checked
// whether or not sync is configured yet.
func saveEditedProject(ctx context.Context, c *sql.Conn, p Project) error {
	p.normalize()
	if payload, _ := json.Marshal(p); len(payload)+projectEnvelopeRoom > MetadataLimit {
		return Fail("size-limit", "the Project record exceeds 256 KiB once encoded; shorten its env, links, tags or summary")
	}
	return saveProject(ctx, c, p)
}

func saveProject(ctx context.Context, c *sql.Conn, p Project) error {
	p.normalize()
	remotes, _ := json.Marshal(p.Remotes)
	tags, _ := json.Marshal(p.Tags)
	links, _ := json.Marshal(p.Links)
	env, _ := json.Marshal(p.Env)
	variants := []byte("{}")
	if p.Variants != nil {
		variants, _ = json.Marshal(p.Variants)
	}
	autoExec := []byte("[]")
	if p.AutoExec != nil {
		autoExec, _ = json.Marshal(p.AutoExec)
	}
	_, err := c.ExecContext(ctx, `INSERT INTO projects(`+projectColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET slug=excluded.slug,summary=excluded.summary,remotes=excluded.remotes,
		subdir=excluded.subdir,tags=excluded.tags,links=excluded.links,env=excluded.env,variants=excluded.variants,auto_exec=excluded.auto_exec`,
		p.ID, p.Slug, p.Summary, string(remotes), p.Subdir, string(tags), string(links), string(env), string(variants), string(autoExec), p.CreatedAt)
	return err
}

var tagToken = validSlug

func plainText(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
}

// portableSubdir reports a slash-separated relative directory without
// traversal, or "." for the repository root.
func portableSubdir(s string) bool {
	return s == "." || portablePath(s)
}

func validateProject(p Project) error {
	if !validSlug.MatchString(p.Slug) || len(p.Slug) > 63 {
		return Fail("invalid-slug", "slug must be at most 63 lowercase letters, digits or single hyphens")
	}
	if !plainText(p.Summary, 2048) {
		return Fail("invalid-project", "summary must be UTF-8 text of at most 2048 bytes")
	}
	if !portableSubdir(p.Subdir) {
		return Fail("invalid-project", "subdir must be a slash-separated relative path inside the repository")
	}
	if len(p.Remotes) > 32 || len(p.Tags) > 32 || len(p.Links) > 64 {
		return Fail("invalid-project", "a Project has at most 32 remotes, 32 tags and 64 links")
	}
	for i, remote := range p.Remotes {
		if !validRemote(remote) || slices.Contains(p.Remotes[:i], remote) {
			return Fail("invalid-remote", "Project remotes must be distinct normalized Git remotes")
		}
	}
	for i, tag := range p.Tags {
		if len(tag) > 63 || !tagToken.MatchString(tag) || slices.Contains(p.Tags[:i], tag) {
			return Fail("invalid-tag", "tags must be distinct lowercase slugs of at most 63 characters")
		}
	}
	for i, link := range p.Links {
		if !validUUID(link.TargetProjectID) || link.TargetProjectID == p.ID || !validSlug.MatchString(link.TargetSlug) ||
			strings.TrimSpace(link.Purpose) == "" || !plainText(link.Purpose, 1024) ||
			slices.ContainsFunc(p.Links[:i], func(l ProjectLink) bool { return l.TargetProjectID == link.TargetProjectID }) {
			return Fail("invalid-link", "links need a distinct other Project and a purpose of at most 1024 bytes")
		}
	}
	return validateProjectEnv(p)
}

func selectProject(ctx context.Context, q queryer, selector string) (Project, error) {
	p, e := scanProject(q.QueryRowContext(ctx, "SELECT "+projectColumns+" FROM projects WHERE (id=? OR slug=?) AND "+live("projects.id")+" ORDER BY CASE WHEN id=? THEN 0 ELSE 1 END LIMIT 1", selector, selector, selector))
	if errors.Is(e, sql.ErrNoRows) {
		return p, Fail("project-not-found", "selected Project was not found")
	}
	return p, e
}

func readDevice(ctx context.Context, q queryer) (Device, error) {
	var d Device
	var tags string
	err := q.QueryRowContext(ctx, "SELECT id,name,os,arch,tags,created_at FROM device WHERE singleton=1").Scan(&d.ID, &d.Name, &d.OS, &d.Arch, &tags, &d.CreatedAt)
	if err == nil && json.Unmarshal([]byte(tags), &d.Tags) != nil {
		err = Fail("invalid-record", "stored device tags are invalid")
	}
	if d.Tags == nil {
		d.Tags = []string{}
	}
	return d, err
}

// BindProject binds path to a Project, creating one when no Project matches.
func (a App) BindProject(ctx context.Context, path, slug string) (BindResult, error) {
	return a.BindProjectWith(ctx, path, slug, "", "")
}

// BindProjectWith binds path, optionally to an explicitly selected Project.
// Without a selector it adopts the one Project whose remote and subdir match
// the checkout, and otherwise creates a Project from the checkout's Git
// remotes and its subdirectory. A nonempty summary replaces the Project's.
func (a App) BindProjectWith(ctx context.Context, path, slug, selector, summary string) (BindResult, error) {
	release, lockErr := a.syncOwner(ctx)
	if lockErr != nil {
		return BindResult{}, lockErr
	}
	defer release()
	var r BindResult
	path, e := a.bindingPath(path)
	if e != nil {
		return r, e
	}
	if selector != "" && slug != "" {
		return r, Fail("usage", "project and slug cannot be combined")
	}
	if slug != "" && (len(slug) > 63 || !validSlug.MatchString(slug)) {
		return r, Fail("invalid-slug", "slug must be at most 63 lowercase letters, digits or single hyphens")
	}
	if !plainText(summary, 2048) {
		return r, Fail("invalid-project", "summary must be UTF-8 text of at most 2048 bytes")
	}
	git := discoverGit(ctx, path)
	db, e := store.Open(ctx, a.DataDir, false)
	if e != nil {
		return r, e
	}
	defer db.Close()
	e = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		return bindProject(ctx, c, &r, path, slug, selector, summary, git)
	})
	return r, e
}

// checkoutSubdir is path relative to its Git checkout root, or "." outside Git.
func checkoutSubdir(g GitLocation, path string) (string, error) {
	if g.Status != "available" {
		return ".", nil
	}
	rel, err := filepath.Rel(g.CheckoutRoot, path)
	if err != nil || !contains(g.CheckoutRoot, path) {
		return "", Fail("invalid-path", "binding must be inside its checkout")
	}
	return filepath.ToSlash(rel), nil
}

// bindProject saves the Project and checkout association in the caller's
// transaction. It reports whether shared Project metadata changed.
func bindProject(ctx context.Context, c *sql.Conn, r *BindResult, path, slug, selector, summary string, git GitLocation) (bool, error) {
	device, err := readDevice(ctx, c)
	if err != nil {
		return false, err
	}
	subdir, err := checkoutSubdir(git, path)
	if err != nil {
		return false, err
	}
	existing, err := scanBinding(c.QueryRowContext(ctx, `SELECT `+bindingColumns+` FROM checkout_bindings WHERE device_id=? AND path=?`, device.ID, path))
	if err == nil {
		p, err := selectProject(ctx, c, existing.ProjectID)
		if err != nil {
			return false, err
		}
		if slug != "" && slug != p.Slug || selector != "" && selector != p.ID && selector != p.Slug {
			return false, Fail("binding-conflict", "directory is already bound to a different Project")
		}
		r.Project, r.Binding = p, existing
		if _, err := c.ExecContext(ctx, "UPDATE checkout_bindings SET checkout_root=?,git_dir=?,git_common_dir=? WHERE id=?",
			nullable(git.CheckoutRoot), nullable(git.GitDir), nullable(git.CommonDir), existing.ID); err != nil {
			return false, err
		}
		r.Binding.CommonDir = git.CommonDir
		return adoptCheckout(ctx, c, &r.Project, git, subdir, summary)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	created := false
	var p Project
	switch {
	case selector != "":
		if p, err = selectProject(ctx, c, selector); err != nil {
			return false, err
		}
	default:
		matches, err := checkoutMatches(ctx, c, device.ID, git, subdir)
		if err != nil {
			return false, err
		}
		if slug != "" {
			matches = slices.DeleteFunc(matches, func(m Project) bool { return m.Slug != slug })
		}
		switch len(matches) {
		case 0:
			p, err = newProject(ctx, c, path, slug, git, subdir)
			if err != nil {
				return false, err
			}
			created = true
		case 1:
			p = matches[0]
		default:
			details := []Candidate{}
			for _, m := range matches {
				details = append(details, Candidate{Project: m, Evidence: "remote"})
			}
			return false, &Error{Code: "ambiguous-project", Message: "several Projects match this checkout; choose one with --project", Details: details}
		}
	}
	if !created && git.Status == "available" && p.Subdir != subdir {
		return false, &Error{Code: "invalid-path", Message: "Project " + p.Slug + " lives at subdir " + p.Subdir + " of its repository; bind that directory instead",
			Details: map[string]string{"project": p.Slug, "subdir": p.Subdir}}
	}
	bid, err := newID()
	if err != nil {
		return false, err
	}
	r.Binding = Binding{ID: bid, ProjectID: p.ID, DeviceID: device.ID, Path: path, CreatedAt: now(), CommonDir: git.CommonDir}
	if _, err = c.ExecContext(ctx, "INSERT INTO checkout_bindings(id,project_id,device_id,path,created_at,checkout_root,git_dir,git_common_dir) VALUES(?,?,?,?,?,?,?,?)",
		bid, p.ID, device.ID, path, r.Binding.CreatedAt, nullable(git.CheckoutRoot), nullable(git.GitDir), nullable(git.CommonDir)); err != nil {
		return false, err
	}
	r.Created = true
	r.Project = p
	changed, err := adoptCheckout(ctx, c, &r.Project, git, subdir, summary)
	return created || changed, err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// adoptCheckout records the checkout's remotes on its Project, so a fresh
// clone on another device resolves to it, and applies a new summary.
func adoptCheckout(ctx context.Context, c *sql.Conn, p *Project, git GitLocation, subdir, summary string) (bool, error) {
	changed := false
	if git.Status == "available" && p.Subdir == subdir {
		for _, remote := range git.remotes {
			if !slices.Contains(p.Remotes, remote) {
				if err := requireUniqueRemote(ctx, c, p.ID, remote, p.Subdir); err != nil {
					return false, err
				}
				p.Remotes = append(p.Remotes, remote)
				changed = true
			}
		}
		slices.Sort(p.Remotes)
	}
	if summary != "" && summary != p.Summary {
		p.Summary, changed = summary, true
	}
	if !changed {
		return false, nil
	}
	if err := validateProject(*p); err != nil {
		return false, err
	}
	if err := requireNoConflict(ctx, c, p.ID); err != nil {
		return false, err
	}
	return true, saveEditedProject(ctx, c, *p)
}

// requireUniqueRemote keeps (remote, subdir) pairs distinct across Projects,
// so a checkout always identifies at most one Project.
func requireUniqueRemote(ctx context.Context, q projectReader, projectID, remote, subdir string) error {
	var other string
	err := q.QueryRowContext(ctx, `SELECT p.slug FROM projects p, json_each(p.remotes) r WHERE r.value=? AND p.subdir=? AND p.id<>? AND `+live("p.id")+` LIMIT 1`,
		remote, subdir, projectID).Scan(&other)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &Error{Code: "remote-conflict", Message: "Project " + other + " already uses remote " + remote + " at subdir " + subdir,
		Details: map[string]string{"project": other, "remote": remote, "subdir": subdir}}
}

// checkoutMatches lists live Projects that this checkout identifies: those
// already bound to the same local clone at the same subdir, then those whose
// remotes and subdir match.
func checkoutMatches(ctx context.Context, q projectReader, device string, git GitLocation, subdir string) ([]Project, error) {
	if git.Status != "available" {
		return nil, nil
	}
	ids := map[string]bool{}
	var out []Project
	collect := func(query string, args ...any) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p, err := scanProject(rows)
			if err != nil {
				return err
			}
			if !ids[p.ID] {
				ids[p.ID] = true
				out = append(out, p)
			}
		}
		return rows.Err()
	}
	if err := collect(`SELECT `+prefixed("p", projectColumns)+` FROM projects p WHERE p.subdir=? AND `+live("p.id")+`
		AND EXISTS (SELECT 1 FROM checkout_bindings b WHERE b.project_id=p.id AND b.device_id=? AND b.git_common_dir=?) ORDER BY p.slug`,
		subdir, device, git.CommonDir); err != nil {
		return nil, err
	}
	if len(out) > 0 {
		return out, nil
	}
	for _, remote := range git.remotes {
		if err := collect(`SELECT `+prefixed("p", projectColumns)+` FROM projects p WHERE p.subdir=? AND `+live("p.id")+`
			AND EXISTS (SELECT 1 FROM json_each(p.remotes) r WHERE r.value=?) ORDER BY p.slug`, subdir, remote); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func prefixed(alias, columns string) string {
	parts := strings.Split(columns, ",")
	for i, c := range parts {
		parts[i] = alias + "." + c
	}
	return strings.Join(parts, ",")
}

func newProject(ctx context.Context, c *sql.Conn, dir, slug string, git GitLocation, subdir string) (Project, error) {
	pid, err := newID()
	if err != nil {
		return Project{}, err
	}
	explicit := slug != ""
	if !explicit {
		base := dir
		if git.Status == "available" && subdir == "." && len(git.remotes) > 0 {
			base = path.Base(git.remotes[0])
		}
		slug = defaultProjectSlug(base)
	}
	var count int
	if err = c.QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE slug=?", slug).Scan(&count); err != nil {
		return Project{}, err
	}
	if count > 0 {
		if explicit {
			return Project{}, Fail("slug-conflict", "slug is already in use")
		}
		slug = strings.TrimRight(slug[:min(54, len(slug))], "-") + "-" + pid[:8]
	}
	p := Project{ID: pid, Slug: slug, Subdir: subdir, CreatedAt: now()}
	if git.Status == "available" {
		for _, remote := range git.remotes {
			if requireUniqueRemote(ctx, c, pid, remote, subdir) == nil {
				p.Remotes = append(p.Remotes, remote)
			}
		}
	}
	p.normalize()
	if err := validateProject(p); err != nil {
		return p, err
	}
	return p, saveEditedProject(ctx, c, p)
}

const bindingColumns = "id,project_id,device_id,path,created_at,coalesce(git_common_dir,'')"

func scanBinding(row scanner) (Binding, error) {
	var b Binding
	err := row.Scan(&b.ID, &b.ProjectID, &b.DeviceID, &b.Path, &b.CreatedAt, &b.CommonDir)
	return b, err
}

func (a App) ListProjects(ctx context.Context) (ListResult, error) {
	return a.ListProjectsAll(ctx, false)
}
func (a App) ListProjectsAll(ctx context.Context, all bool) (ListResult, error) {
	r := ListResult{Projects: []Project{}}
	db, e := store.Open(ctx, a.DataDir, false)
	if e != nil {
		return r, e
	}
	defer db.Close()
	return listProjects(ctx, db, all)
}

func listProjects(ctx context.Context, db projectReader, all bool) (ListResult, error) {
	r := ListResult{Projects: []Project{}}
	query := "SELECT " + projectColumns + " FROM projects WHERE " + live("projects.id")
	if !all {
		query += " AND id NOT IN (SELECT project_id FROM project_subscriptions WHERE subscribed=0)"
	}
	rows, e := db.QueryContext(ctx, query+" ORDER BY slug,id")
	if e != nil {
		return r, e
	}
	defer rows.Close()
	for rows.Next() {
		p, e := scanProject(rows)
		if e != nil {
			return r, e
		}
		r.Projects = append(r.Projects, p)
	}
	return r, rows.Err()
}

func (a App) InspectProject(ctx context.Context, selector, cwd string) (InspectResult, error) {
	r := InspectResult{Checkouts: []Binding{}, Topology: []LinkStatus{}}
	db, e := store.Open(ctx, a.DataDir, false)
	if e != nil {
		return r, e
	}
	defer db.Close()
	resolution, err := resolveProject(ctx, db, selector, cwd)
	r.Resolution = &resolution
	if err != nil {
		return r, err
	}
	r.Project = *resolution.Project
	if r.Checkouts, e = projectCheckouts(ctx, db, resolution.Device.ID, r.Project.ID); e != nil {
		return r, e
	}
	r.Topology, e = projectTopology(ctx, db, resolution.Device.ID, r.Project)
	return r, e
}

func projectCheckouts(ctx context.Context, db projectReader, device, projectID string) ([]Binding, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+bindingColumns+" FROM checkout_bindings WHERE project_id=? AND device_id=? ORDER BY path", projectID, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Binding{}
	for rows.Next() {
		b, err := scanBinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// LinkStatus is one link of a Project resolved on this device.
type LinkStatus struct {
	ProjectLink
	// Status is bound, not-checked-out or not-subscribed.
	Status string   `json:"status"`
	Paths  []string `json:"paths,omitempty"`
}

func projectTopology(ctx context.Context, db projectReader, device string, p Project) ([]LinkStatus, error) {
	out := []LinkStatus{}
	for _, link := range p.Links {
		s := LinkStatus{ProjectLink: link, Status: "not-subscribed"}
		target, err := selectProject(ctx, db, link.TargetProjectID)
		if err == nil && requireSubscription(ctx, db, target.ID) == nil {
			s.TargetSlug = target.Slug
			checkouts, err := projectCheckouts(ctx, db, device, target.ID)
			if err != nil {
				return nil, err
			}
			s.Status = "not-checked-out"
			for _, b := range checkouts {
				s.Paths = append(s.Paths, b.Path)
			}
			if len(s.Paths) > 0 {
				s.Status = "bound"
			}
		} else if err != nil && Classify(err).Code != "project-not-found" {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func resolveProject(ctx context.Context, db *sql.DB, selector, cwd string) (Resolution, error) {
	return resolveProjectLocation(ctx, db, selector, cwd, true)
}

// resolveProjectLocation resolves explicit and directly bound Projects without
// running Git unless includeGit asks for the evidence up front.
func resolveProjectLocation(ctx context.Context, db projectReader, selector, cwd string, includeGit bool) (Resolution, error) {
	r := Resolution{Source: "unbound", Candidates: []Candidate{}}
	path, e := canonical(cwd)
	if e != nil {
		return r, e
	}
	r.Directory = path
	if includeGit {
		r.Git = discoverGit(ctx, path)
	}
	return resolveProjectAt(ctx, db, selector, r, includeGit)
}

func resolveProjectAt(ctx context.Context, db projectReader, selector string, r Resolution, gitDiscovered bool) (Resolution, error) {
	var e error
	if r.Device, e = readDevice(ctx, db); e != nil {
		return r, e
	}
	if selector != "" {
		p, e := selectProject(ctx, db, selector)
		if e != nil {
			return r, e
		}
		r.Project = &p
		r.Source = "explicit"
		return r, nil
	}
	rows, e := db.QueryContext(ctx, "SELECT project_id,path FROM checkout_bindings WHERE device_id=? AND "+live("checkout_bindings.project_id"), r.Device.ID)
	if e != nil {
		return r, e
	}
	best, id := "", ""
	for rows.Next() {
		var pid, p string
		if e = rows.Scan(&pid, &p); e != nil {
			rows.Close()
			return r, e
		}
		if contains(p, r.Directory) && len(p) > len(best) {
			best, id = p, pid
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return r, e
	}
	if id != "" {
		p, e := selectProject(ctx, db, id)
		r.Project = &p
		r.Source = "path-binding"
		return r, e
	}
	if !gitDiscovered {
		r.Git = discoverGit(ctx, r.Directory)
	}
	if r.Git.CommonDir == "" {
		return resolveCandidates(ctx, db, r, nil)
	}
	// Local common-dir evidence identifies a Project in any worktree of a
	// bound clone. Remote URLs only suggest candidates.
	rows, e = db.QueryContext(ctx, `SELECT DISTINCT `+prefixed("p", projectColumns)+` FROM checkout_bindings b JOIN projects p ON p.id=b.project_id
		WHERE b.device_id=? AND b.git_common_dir=? AND `+live("p.id"), r.Device.ID, r.Git.CommonDir)
	if e != nil {
		return r, e
	}
	common := []Candidate{}
	for rows.Next() {
		p, e := scanProject(rows)
		if e != nil {
			rows.Close()
			return r, e
		}
		common = append(common, Candidate{Project: p, Evidence: "git-common-dir"})
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return r, e
	}
	return resolveCandidates(ctx, db, r, common)
}

// subdirDepth orders monorepo subdirectories: the repository root is shallowest.
func subdirDepth(subdir string) int {
	if subdir == "." {
		return 0
	}
	return strings.Count(subdir, "/") + 1
}

func resolveCandidates(ctx context.Context, db projectReader, r Resolution, common []Candidate) (Resolution, error) {
	if len(common) > 0 {
		depth := -1
		selected := []Candidate{}
		for _, c := range common {
			scope := filepath.Join(r.Git.CheckoutRoot, filepath.FromSlash(c.Project.Subdir))
			if contains(scope, r.Directory) {
				d := subdirDepth(c.Project.Subdir)
				if d > depth {
					depth = d
					selected = nil
				}
				if d == depth {
					selected = append(selected, c)
				}
			}
		}
		if len(selected) == 1 {
			p := selected[0].Project
			r.Project = &p
			r.Source = "git-common-dir"
			r.Candidates = selected
			return r, nil
		}
		r.Candidates = common
	} else {
		seen := map[string]bool{}
		for _, remote := range r.Git.remotes {
			rows, e := db.QueryContext(ctx, `SELECT `+prefixed("p", projectColumns)+` FROM projects p WHERE `+live("p.id")+`
				AND EXISTS (SELECT 1 FROM json_each(p.remotes) x WHERE x.value=?)`, remote)
			if e != nil {
				return r, e
			}
			for rows.Next() {
				p, e := scanProject(rows)
				if e != nil {
					rows.Close()
					return r, e
				}
				if !seen[p.ID] {
					r.Candidates = append(r.Candidates, Candidate{Project: p, Evidence: "remote"})
					seen[p.ID] = true
				}
			}
			e = rows.Err()
			rows.Close()
			if e != nil {
				return r, e
			}
		}
	}
	slices.SortFunc(r.Candidates, func(a, b Candidate) int {
		if a.Project.Slug != b.Project.Slug {
			return strings.Compare(a.Project.Slug, b.Project.Slug)
		}
		return strings.Compare(a.Project.ID, b.Project.ID)
	})
	msg := "current directory has no project binding"
	for _, c := range r.Candidates {
		msg += "\nCandidate: " + c.Project.Slug + " (" + c.Project.ID + ") [" + c.Evidence + "]"
	}
	return r, &Error{Code: "project-unbound", Message: msg, Details: r}
}

// ProjectChange edits a Project's shared identity and topology.
type ProjectChange struct {
	AddRemote  string
	AddTags    []string
	RemoveTags []string
	AddLink    *ProjectLinkInput
	RemoveLink string
	Summary    *string
}

// ProjectLinkInput names a link target by slug or UUID.
type ProjectLinkInput struct {
	Target  string
	Purpose string
}

// ChangeProject applies one edit to the Project resolved from selector and cwd.
func (a App) ChangeProject(ctx context.Context, selector, cwd string, change ProjectChange) (Project, error) {
	var out Project
	remote := ""
	if change.AddRemote != "" {
		var err error
		if remote, err = normalizeRemote(change.AddRemote); err != nil {
			return out, err
		}
	}
	release, err := a.syncOwner(ctx)
	if err != nil {
		return out, err
	}
	defer release()
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		p, err := selectProject(ctx, c, project.ID)
		if err != nil {
			return false, err
		}
		if err := requireNoConflict(ctx, c, p.ID); err != nil {
			return false, err
		}
		before, _ := json.Marshal(p)
		if remote != "" && !slices.Contains(p.Remotes, remote) {
			if err := requireUniqueRemote(ctx, c, p.ID, remote, p.Subdir); err != nil {
				return false, err
			}
			p.Remotes = append(p.Remotes, remote)
			slices.Sort(p.Remotes)
		}
		for _, tag := range change.AddTags {
			if !slices.Contains(p.Tags, tag) {
				p.Tags = append(p.Tags, tag)
			}
		}
		p.Tags = slices.DeleteFunc(p.Tags, func(t string) bool { return slices.Contains(change.RemoveTags, t) })
		slices.Sort(p.Tags)
		if change.AddLink != nil {
			target, err := selectProject(ctx, c, change.AddLink.Target)
			if err != nil {
				return false, err
			}
			link := ProjectLink{TargetProjectID: target.ID, TargetSlug: target.Slug, Purpose: change.AddLink.Purpose}
			if i := slices.IndexFunc(p.Links, func(l ProjectLink) bool { return l.TargetProjectID == target.ID }); i >= 0 {
				p.Links[i] = link
			} else {
				p.Links = append(p.Links, link)
			}
		}
		if change.RemoveLink != "" {
			n := len(p.Links)
			p.Links = slices.DeleteFunc(p.Links, func(l ProjectLink) bool {
				return l.TargetProjectID == change.RemoveLink || l.TargetSlug == change.RemoveLink
			})
			if len(p.Links) == n {
				return false, Fail("link-not-found", "the Project has no link to that target")
			}
		}
		if change.Summary != nil {
			p.Summary = *change.Summary
		}
		if err := validateProject(p); err != nil {
			return false, err
		}
		out = p
		after, _ := json.Marshal(p)
		if string(before) == string(after) {
			return false, nil
		}
		return true, saveEditedProject(ctx, c, p)
	})
	return out, err
}
