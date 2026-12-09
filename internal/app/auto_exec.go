package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// Auto-exec rules (ADR 0004) name the invocations a shim runs with the
// Project's env: a program name and the leading arguments that must follow.

const (
	autoExecRuleLimit = 32
	autoExecWordLimit = 8
)

// shimProgram is a program name a shim can stand in for: a file name, never
// a path, and never ctxferry itself.
var shimProgram = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]{0,63}$`)

// ExecMarker is set in every exec child, so a shim inside one passes through
// instead of delivering a second time.
const ExecMarker = "CTXFERRY_EXEC"

// parseAutoExecRule returns a rule's canonical words.
func parseAutoExecRule(words []string) ([]string, error) {
	invalid := Fail("invalid-auto-exec", "an auto-exec rule is a program name and at most 7 leading arguments, without whitespace or control characters")
	if len(words) == 0 || len(words) > autoExecWordLimit {
		return nil, invalid
	}
	for _, w := range words {
		if w == "" || len(w) > 255 || !plainText(w, 255) || strings.ContainsFunc(w, unicode.IsSpace) {
			return nil, invalid
		}
	}
	// The binary runs as the CLI under any name starting with ctxferry
	// (cmd/ctxferry/main.go), so a shim can never stand in for one.
	if !shimProgram.MatchString(words[0]) || strings.HasPrefix(strings.ToLower(words[0]), "ctxferry") {
		return nil, Fail("invalid-auto-exec", "an auto-exec rule starts with a program name (not a path, and not one starting with ctxferry)")
	}
	// Rules sync to every platform, so their stored form never depends on
	// this one: Windows folding applies when matching and naming shims.
	return slices.Clone(words), nil
}

// PlanAutoExec is the rule set a change would leave, checked as
// ChangeAutoExec checks it, without writing. The desktop refuses invalid
// input with the core's reason before it shows a review.
func PlanAutoExec(current, words []string, remove bool) (string, []string, error) {
	canonical, err := parseAutoExecRule(words)
	if err != nil {
		return "", nil, err
	}
	rule := strings.Join(canonical, " ")
	has := slices.Contains(current, rule)
	rules := slices.Clone(current)
	switch {
	case remove && !has:
		return rule, nil, Fail("auto-exec-not-found", "there is no auto-exec rule "+rule)
	case remove:
		rules = slices.DeleteFunc(rules, func(r string) bool { return r == rule })
	case !has:
		rules = append(rules, rule)
		slices.Sort(rules)
	}
	return rule, rules, validateAutoExec(rules)
}

func validateAutoExec(rules []string) error {
	if len(rules) > autoExecRuleLimit {
		return Fail("invalid-auto-exec", "a Project has at most 32 auto-exec rules")
	}
	for i, rule := range rules {
		words, err := parseAutoExecRule(strings.Split(rule, " "))
		if err != nil {
			return err
		}
		if strings.Join(words, " ") != rule || slices.Contains(rules[:i], rule) {
			return Fail("invalid-auto-exec", "auto-exec rules must be distinct and in canonical form")
		}
	}
	return nil
}

// programName is the name rules compare: the base name, without .exe and
// folded on Windows, where file names match without case.
func programName(program string) string {
	name := filepath.Base(program)
	if runtime.GOOS == "windows" {
		name = strings.ToLower(name)
		name = strings.TrimSuffix(name, ".exe")
	}
	return name
}

// matchAutoExec returns the first rule that matches the invocation.
func matchAutoExec(rules []string, program string, args []string) (string, bool) {
	name := programName(program)
	for _, rule := range rules {
		words := strings.Split(rule, " ")
		if programName(words[0]) != name || len(args) < len(words)-1 {
			continue
		}
		if slices.Equal(words[1:], args[:len(words)-1]) {
			return rule, true
		}
	}
	return "", false
}

// AutoExecReceipt is env auto add and env auto remove.
type AutoExecReceipt struct {
	Project  Project  `json:"project"`
	Rule     string   `json:"rule"`
	AutoExec []string `json:"autoExec"`
	Changed  bool     `json:"changed"`
	// Shims reports the refreshed shim set when shims are enabled.
	Shims *ShimStatus `json:"shims,omitempty"`
	// ShimError reports a refresh that failed after the rule was saved.
	// The rule stands either way; ctxferry shim enable repairs the shims.
	ShimError *Error `json:"shimError,omitempty"`
}

// ChangeAutoExec adds or removes one auto-exec rule of the Project. The
// rules are part of the reviewed definition, so a change needs trust enable
// again before secrets are delivered.
func (a App) ChangeAutoExec(ctx context.Context, selector, cwd string, words []string, remove bool) (AutoExecReceipt, error) {
	out := AutoExecReceipt{AutoExec: []string{}}
	canonical, err := parseAutoExecRule(words)
	if err != nil {
		return out, err
	}
	out.Rule = strings.Join(canonical, " ")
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
		has := slices.Contains(p.AutoExec, out.Rule)
		switch {
		case remove && !has:
			return false, &Error{Code: "auto-exec-not-found", Message: "Project " + p.Slug + " has no auto-exec rule " + out.Rule,
				Details: map[string]any{"autoExec": append([]string{}, p.AutoExec...)}}
		case remove:
			p.AutoExec = slices.DeleteFunc(slices.Clone(p.AutoExec), func(r string) bool { return r == out.Rule })
		case !has:
			p.AutoExec = append(slices.Clone(p.AutoExec), out.Rule)
			slices.Sort(p.AutoExec)
		}
		p.normalize()
		if err := validateProject(p); err != nil {
			return false, err
		}
		out.Project = p
		out.AutoExec = append(out.AutoExec, p.AutoExec...)
		if remove == has {
			out.Changed = true
			return true, saveEditedProject(ctx, c, p)
		}
		return false, nil
	})
	if err != nil {
		return out, err
	}
	if out.Changed && a.shimsEnabled() {
		status, err := a.refreshShims(ctx)
		if err != nil {
			out.ShimError = Classify(err)
			return out, nil
		}
		out.Shims = &status
	}
	return out, nil
}

// ShimRequest is one invocation of a shim: the name it ran under and its
// arguments, in the caller's directory. Nested is set inside an exec.
type ShimRequest struct {
	Name   string
	Args   []string
	CWD    string
	Nested bool
}

// ShimDecision is what a shim does: run Program unchanged (Deliver false),
// or execute Plan, which delivers the Project's env.
type ShimDecision struct {
	Program string
	Deliver bool
	Rule    string
	Plan    ExecPlan
}

// PrepareShim decides one shim invocation. The real program is found on
// PATH without the shim directory. Outside a bound, subscribed Project, for
// an invocation no rule matches, inside an exec, or before the catalog
// exists, the shim passes through. A match prepares the exec plan, and any
// failure from then on is the caller's to report: it never falls back to
// running the program without its env.
func (a App) PrepareShim(ctx context.Context, req ShimRequest) (ShimDecision, error) {
	var out ShimDecision
	program, err := a.realProgram(req.Name)
	if err != nil {
		return out, err
	}
	out.Program = program
	if req.Nested {
		return out, nil
	}
	rules, err := a.shimRules(ctx, req.CWD)
	if err != nil || len(rules) == 0 {
		return out, err
	}
	rule, ok := matchAutoExec(rules, req.Name, req.Args)
	if !ok {
		return out, nil
	}
	plan, err := a.PrepareExec(ctx, ExecRequest{CWD: req.CWD, Program: program, Argv: req.Args, Inherit: true})
	if err != nil {
		return out, err
	}
	out.Deliver, out.Rule, out.Plan = true, rule, plan
	return out, nil
}

// shimRules reads the auto-exec rules of the Project bound at cwd, read-only.
// No catalog, a catalog this build has not upgraded yet (which cannot hold
// rules) and a directory outside any subscribed Project all have none.
func (a App) shimRules(ctx context.Context, cwd string) ([]string, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if errors.Is(err, store.ErrNotInitialized) || errors.Is(err, store.ErrMigrationRequired) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer db.Close()
	r, err := resolveProject(ctx, db, "", cwd)
	if err != nil {
		if isStoreFailure(err) {
			return nil, err
		}
		return nil, nil
	}
	if err := requireSubscription(ctx, db, r.Project.ID); err != nil {
		if Classify(err).Code == "not-subscribed" {
			return nil, nil
		}
		return nil, err
	}
	return r.Project.AutoExec, nil
}

// ShimDir is where enabled shims live.
func (a App) ShimDir() string { return filepath.Join(a.DataDir, "shims") }

func (a App) shimsEnabled() bool {
	info, err := os.Stat(a.ShimDir())
	return err == nil && info.IsDir()
}

// realProgram finds name on PATH, skipping every CtxFerry shim directory
// (this data root's, and any other root's) and anything that is this
// executable, so a shim never runs itself or another shim.
func (a App) realProgram(name string) (string, error) {
	self, _ := os.Executable()
	selfInfo, _ := os.Stat(self)
	shims, _ := os.Stat(a.ShimDir())
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue // A relative PATH entry depends on the working directory.
		}
		if info, err := os.Stat(dir); err != nil || shims != nil && os.SameFile(info, shims) || isShimDir(dir) {
			continue
		}
		candidate, err := exec.LookPath(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && selfInfo != nil && os.SameFile(info, selfInfo) {
			continue
		}
		return candidate, nil
	}
	return "", &Error{Code: "program-not-found", Message: name + " was not found on PATH outside the CtxFerry shim directory",
		Details: map[string]any{"program": name}}
}

// isShimDir reports another data root's shim directory: one named shims
// beside a CtxFerry catalog. On Windows its shims are copies, not this
// executable, and running one would resolve back here without end.
func isShimDir(dir string) bool {
	if filepath.Base(filepath.Clean(dir)) != "shims" {
		return false
	}
	_, err := os.Stat(store.Path(filepath.Dir(filepath.Clean(dir))))
	return err == nil
}

// inheritedEnvironment is a shim child's environment: the caller's, without
// the credential material CtxFerry knows of, plus the delivered variables.
// A shim stands in for running the program bare, so it must not take away
// variables such as DOTNET_ROOT or SSH_AUTH_SOCK.
func inheritedEnvironment(delivered []string) []string {
	names := map[string]bool{}
	for _, entry := range delivered {
		name, _, _ := strings.Cut(entry, "=")
		names[environmentKey(name)] = true
	}
	env := []string{}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if credentialVariable(name) || names[environmentKey(name)] {
			continue
		}
		env = append(env, entry)
	}
	return append(env, delivered...)
}

// credentialVariable reports a variable that carries provider, Git or
// CtxFerry credential material.
func credentialVariable(name string) bool {
	upper := strings.ToUpper(name)
	if upper == "CTXFERRY_DATA_DIR" {
		return false
	}
	for _, prefix := range []string{"CTXFERRY_", "BW_", "INFISICAL_", "GIT_CONFIG_"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	switch upper {
	case "GH_TOKEN", "GITHUB_TOKEN", "GIT_ASKPASS", "GIT_CONFIG_PARAMETERS":
		return true
	}
	return false
}

// ShimEntry is one shim and the rules that route through it.
type ShimEntry struct {
	Program string   `json:"program"`
	Path    string   `json:"path"`
	Rules   []string `json:"rules"`
	// Installed reports that the shim exists; Routed that PATH resolves the
	// program to it.
	Installed bool `json:"installed"`
	Routed    bool `json:"routed"`
}

// ShimStatus is shim status, and the result of enable and disable.
type ShimStatus struct {
	Dir     string `json:"dir"`
	Enabled bool   `json:"enabled"`
	// OnPath reports that the shim directory is on PATH.
	OnPath   bool        `json:"onPath"`
	PathLine string      `json:"pathLine"`
	Shims    []ShimEntry `json:"shims"`
	// Profile is the shell profile change enable or disable made or plans.
	Profile *HarnessChange `json:"profile,omitempty"`
	DryRun  bool           `json:"dryRun,omitempty"`
}

// ruleOwners maps each program a rule names to "<project>: <rule>" entries,
// across live Projects this device subscribes to.
func ruleOwners(ctx context.Context, q projectReader) (map[string][]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT p.slug,p.auto_exec FROM projects p LEFT JOIN project_subscriptions s ON s.project_id=p.id
		WHERE coalesce(s.subscribed,1)=1 AND `+live("p.id")+` ORDER BY p.slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var slug, raw string
		if err := rows.Scan(&slug, &raw); err != nil {
			return nil, err
		}
		var rules []string
		if json.Unmarshal([]byte(raw), &rules) != nil {
			return nil, Fail("invalid-record", "stored auto-exec rules are invalid")
		}
		for _, rule := range rules {
			program, _, _ := strings.Cut(rule, " ")
			program = programName(program)
			out[program] = append(out[program], slug+": "+rule)
		}
	}
	return out, rows.Err()
}

func shimFile(dir, program string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, program+".exe")
	}
	return filepath.Join(dir, program)
}

// ShimStatus reports the shim directory and the shims the rules need.
func (a App) ShimStatus(ctx context.Context) (ShimStatus, error) {
	out := ShimStatus{Dir: a.ShimDir(), Enabled: a.shimsEnabled(), PathLine: shimPathLine(a.ShimDir(), ""), Shims: []ShimEntry{}}
	shims, _ := os.Stat(out.Dir)
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if info, err := os.Stat(dir); err == nil && shims != nil && os.SameFile(info, shims) {
			out.OnPath = true
		}
	}
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if errors.Is(err, store.ErrNotInitialized) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer db.Close()
	owners, err := ruleOwners(ctx, db)
	if err != nil {
		return out, err
	}
	for _, program := range slices.Sorted(mapsKeys(owners)) {
		e := ShimEntry{Program: program, Path: shimFile(out.Dir, program), Rules: owners[program]}
		if out.Enabled {
			_, err := os.Lstat(e.Path)
			e.Installed = err == nil
			e.Routed = e.Installed && routedThroughShim(program, out.Dir)
		}
		out.Shims = append(out.Shims, e)
	}
	return out, nil
}

func mapsKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// routedThroughShim reports that PATH resolves program to its shim.
func routedThroughShim(program, dir string) bool {
	found, err := exec.LookPath(program)
	if err != nil {
		return false
	}
	shim, err := os.Stat(shimFile(dir, program))
	if err != nil {
		return false
	}
	info, err := os.Stat(found)
	return err == nil && os.SameFile(info, shim)
}

// refreshShims makes the shim directory hold exactly one shim for each
// program a rule names: a symlink to this executable, or a copy on Windows.
func (a App) refreshShims(ctx context.Context) (ShimStatus, error) {
	dir := a.ShimDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ShimStatus{}, err
	}
	self, err := a.shimTarget()
	if err != nil {
		return ShimStatus{}, err
	}
	status, err := a.ShimStatus(ctx)
	if err != nil {
		return status, err
	}
	want := map[string]bool{}
	for _, s := range status.Shims {
		want[filepath.Base(s.Path)] = true
		if err := installShim(self, s.Path); err != nil {
			return status, err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return status, err
	}
	for _, e := range entries {
		if !want[e.Name()] {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return status, err
			}
		}
	}
	return a.ShimStatus(ctx)
}

// shimTarget is the executable shims link to: ShimTarget when set, else
// this process's executable, with symlinks resolved.
func (a App) shimTarget() (string, error) {
	self := a.ShimTarget
	if self == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		self = exe
	} else if info, err := os.Stat(self); err != nil || info.IsDir() {
		return "", Fail("shim-target-missing", "the ctxferry executable for shims was not found at "+self+"; run ctxferry shim enable in a terminal")
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	return self, nil
}

func installShim(self, path string) error {
	if runtime.GOOS != "windows" {
		if target, err := os.Readlink(path); err == nil && target == self {
			return nil
		}
		_ = os.Remove(path)
		return os.Symlink(self, path)
	}
	if info, err := os.Stat(path); err == nil {
		if selfInfo, err := os.Stat(self); err == nil && info.Size() == selfInfo.Size() && !info.ModTime().Before(selfInfo.ModTime()) {
			return nil
		}
	}
	raw, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	tmp := path + ".ctxferry-tmp"
	if err := os.WriteFile(tmp, raw, 0o755); err != nil {
		return err
	}
	_ = os.Remove(path)
	return os.Rename(tmp, path)
}

const (
	shimBlockBegin = "# ctxferry:shims:begin"
	shimBlockEnd   = "# ctxferry:shims:end"
)

// shimPathLine is the line that puts dir first on PATH, in the syntax the
// profile's file name suggests: fish, PowerShell, else POSIX sh.
func shimPathLine(dir, profile string) string {
	switch {
	case strings.HasSuffix(profile, ".fish"):
		return "fish_add_path --prepend --move " + posixQuote(dir)
	case strings.HasSuffix(strings.ToLower(profile), ".ps1") || profile == "" && runtime.GOOS == "windows":
		return `$env:PATH = '` + strings.ReplaceAll(dir, "'", "''") + `' + [IO.Path]::PathSeparator + $env:PATH`
	}
	return `export PATH=` + posixQuote(dir) + `":$PATH"`
}

func posixQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// SetShims enables or disables shims. Enabling creates the shim directory
// and the shims the rules need; disabling removes the directory. With a
// profile, the PATH line is written to (or removed from) that file between
// markers. dryRun reports without changing anything.
func (a App) SetShims(ctx context.Context, enable bool, profile string, dryRun bool) (ShimStatus, error) {
	var change *HarnessChange
	var updated []byte
	if profile != "" {
		abs, err := filepath.Abs(profile)
		if err != nil {
			return ShimStatus{}, err
		}
		block := shimBlockBegin + "\n" + shimPathLine(a.ShimDir(), abs) + "\n" + shimBlockEnd + "\n"
		data, c, err := planManagedBlock(abs, shimBlockBegin, shimBlockEnd, block, !enable)
		if err != nil {
			return ShimStatus{}, err
		}
		updated, change = data, &c
	}
	if dryRun {
		status, err := a.ShimStatus(ctx)
		if profile != "" {
			status.PathLine = shimPathLine(a.ShimDir(), profile)
		}
		status.Profile, status.DryRun = change, true
		return status, err
	}
	if change != nil && change.Action != "unchanged" {
		if err := writeUserFile(change.Path, updated); err != nil {
			return ShimStatus{}, err
		}
	}
	var status ShimStatus
	var err error
	if enable {
		status, err = a.refreshShims(ctx)
	} else {
		if err = os.RemoveAll(a.ShimDir()); err != nil {
			return status, err
		}
		status, err = a.ShimStatus(ctx)
	}
	if profile != "" {
		status.PathLine = shimPathLine(a.ShimDir(), profile)
	}
	status.Profile = change
	return status, err
}

// RefreshShims brings enabled shims up to date with the rules, as after a
// sync. It does nothing while shims are disabled.
func (a App) RefreshShims(ctx context.Context) error {
	if !a.shimsEnabled() {
		return nil
	}
	_, err := a.refreshShims(ctx)
	return err
}

// routedRules lists the Project's rules whose program PATH routes through an
// enabled shim, for context inject.
func routedRules(shimDir string, p Project) []string {
	out := []string{}
	if info, err := os.Stat(shimDir); err != nil || !info.IsDir() {
		return out
	}
	for _, rule := range p.AutoExec {
		program, _, _ := strings.Cut(rule, " ")
		if routedThroughShim(programName(program), shimDir) {
			out = append(out, rule)
		}
	}
	return out
}
