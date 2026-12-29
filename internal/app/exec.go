package app

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// ExecRequest is ctxferry exec. Uses are k=<resource>[:<binding>].
type ExecRequest struct {
	Project string
	CWD     string
	Variant string
	Uses    []string
	Program string
	Argv    []string
	// Inherit gives the child the caller's environment without credential
	// material instead of the neutral base, as a shim does (ADR 0004).
	Inherit bool
}

// ExecConfirmation is what an interactive confirm-each-run prompt shows.
type ExecConfirmation struct {
	Command  []string          `json:"command"`
	Dir      string            `json:"dir"`
	Variant  string            `json:"variant,omitempty"`
	Bindings []ReviewedBinding `json:"bindings"`
}

// ExecPlan is a prepared execution. The exported fields describe it without
// values; the private snapshot is the only input to authorization and launch.
type ExecPlan struct {
	Project  Project          `json:"project"`
	Checkout checkoutLocation `json:"checkout"`
	Variant  *SelectedVariant `json:"variant"`
	Dir      string           `json:"dir"`
	Env      []string         `json:"env"`
	Uses     []string         `json:"uses"`
	Secrets  []string         `json:"secrets"`
	// Extra are CTXFERRY_* variables exec adds for this run, such as the run
	// ID and materialized fixtures. Project env cannot use that namespace.
	Extra []string `json:"-"`

	request      ExecRequest
	location     execLocation
	device       string
	workspace    string
	env          map[string][]templatePart
	resources    map[string]resourceView
	bindings     map[string]SecretBinding // by ID
	uses         []execUse
	reviewed     ReviewedDefinition
	trustApplies bool // the Project can deliver secrets
	delivers     bool // this execution delivers secrets
	confirm      []SecretBinding
	refs         map[string]string // "<resource>:<alias>" in a template → binding ID
}

type execUse struct {
	key     string
	view    resourceView
	binding *SecretBinding
}

// execLocation is everything Git and the filesystem told discovery, so the
// plan can be rebuilt under the store lock without running Git.
type execLocation struct {
	resolution Resolution
	checkout   checkoutLocation
	branch     string
	dir        string
}

// PrepareExec resolves the Project, checkout, variant, templates and --use
// attachments for exec. It reads no secret.
func (a App) PrepareExec(ctx context.Context, req ExecRequest) (ExecPlan, error) {
	if err := validateCommand(req.Program, req.Argv); err != nil {
		return ExecPlan{}, err
	}
	return a.prepareExec(ctx, req, nil)
}

func validateCommand(program string, argv []string) error {
	if program == "" || strings.ContainsRune(program, 0) || len(argv) > 4096 {
		return Fail("usage", "exec requires a program after --")
	}
	if !filepath.IsAbs(program) && (filepath.VolumeName(program) != "" || os.IsPathSeparator(program[0]) || program[0] == '/') {
		// Windows drive-relative (C:tool) and drive-rooted (\tool) paths depend
		// on per-process drive state; refuse them before any credential work.
		return Fail("invalid-command", "exec program must be absolute, relative to the working directory, or a name on PATH")
	}
	for _, arg := range argv {
		if strings.ContainsRune(arg, 0) {
			return Fail("usage", "exec arguments must not contain NUL")
		}
	}
	return nil
}

func (a App) prepareExec(ctx context.Context, req ExecRequest, _ any) (ExecPlan, error) {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return ExecPlan{}, err
	}
	defer db.Close()
	r, err := resolveProject(ctx, db, req.Project, req.CWD)
	if err != nil {
		return ExecPlan{}, err
	}
	if err := requireSubscription(ctx, db, r.Project.ID); err != nil {
		return ExecPlan{}, err
	}
	checkout, err := resolveCheckout(ctx, db, *r.Project, req.CWD, req.Project != "")
	if err != nil {
		return ExecPlan{}, err
	}
	loc := execLocation{resolution: r, checkout: checkout, branch: gitBranch(ctx, checkout.Root), dir: checkout.Root}
	if dir, err := canonical(req.CWD); err == nil && contains(checkout.CheckoutRoot, dir) {
		loc.dir = dir
	}
	return prepareExecAt(ctx, db, req, loc)
}

// prepareExecAt builds the plan from one catalog read.
func prepareExecAt(ctx context.Context, q projectReader, req ExecRequest, l execLocation) (ExecPlan, error) {
	plan := ExecPlan{Checkout: l.checkout, Dir: l.dir, Env: []string{}, Uses: []string{}, Secrets: []string{}, request: req, location: l,
		env: map[string][]templatePart{}, resources: map[string]resourceView{}, bindings: map[string]SecretBinding{}, refs: map[string]string{}}
	project, err := selectProject(ctx, q, l.resolution.Project.ID)
	if err != nil {
		return plan, err
	}
	// The env lives on the Project; a disputed Project could deliver either
	// side's values, so nothing runs until the conflict is resolved.
	if err := requireNoConflict(ctx, q, project.ID); err != nil {
		return plan, Fail("conflict-unresolved", "Project "+project.Slug+" has an unresolved sync conflict; resolve it with ctxferry sync resolve before running")
	}
	device, err := readDevice(ctx, q)
	if err != nil {
		return plan, err
	}
	plan.Project, plan.device = project, device.ID
	if err := q.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&plan.workspace); err != nil {
		return plan, err
	}
	if plan.Variant, err = resolveVariant(project, req.Variant, l.branch); err != nil {
		return plan, err
	}
	templates := effectiveEnv(project, plan.Variant)
	for name, template := range templates {
		if plan.env[name], err = parseTemplate(template); err != nil {
			return plan, err
		}
	}
	resources, err := projectResources(ctx, q, project.ID)
	if err != nil {
		return plan, err
	}
	bindings, err := projectBindings(ctx, q, project.ID)
	if err != nil {
		return plan, err
	}
	view := func(name string) (resourceView, error) {
		if v, ok := plan.resources[name]; ok {
			return v, nil
		}
		r, err := findResource(resources, name)
		if err != nil {
			return resourceView{}, err
		}
		// A child inherits its parent's definition, so a disputed parent is
		// as unusable as a disputed child.
		if err := requireNoBindingConflict(ctx, q, r.ID, r.ParentID); err != nil {
			return resourceView{}, err
		}
		v, err := viewResource(ctx, q, device.ID, resources, r)
		if err != nil {
			return v, err
		}
		// A trust review (no program) covers the definition, not this
		// device's overrides, so only an execution needs an endpoint.
		if v.endpoint.Status == "invalid" && req.Program != "" {
			return v, v.invalidEndpoint()
		}
		if v.endpoint.Status != "resolved" && req.Program != "" {
			return v, endpointMissing(r.Identity)
		}
		plan.resources[name] = v
		return v, nil
	}
	binding := func(resource, alias string) (SecretBinding, error) {
		id := ""
		if resource != "" {
			v, err := view(resource)
			if err != nil {
				return SecretBinding{}, err
			}
			id = v.resource.ID
		}
		b, err := findBinding(bindings, resources, id, alias)
		if err != nil {
			return b, err
		}
		if err := requireNoBindingConflict(ctx, q, b.ID); err != nil {
			return b, err
		}
		// A child's inherited binding keeps its owner's Resource name; the
		// template reference maps to it by ID.
		plan.bindings[b.ID] = b
		plan.refs[resource+":"+alias] = b.ID
		return b, nil
	}
	referenced := map[string]bool{}
	for _, raw := range req.Uses {
		key, target, ok := strings.Cut(raw, "=")
		resource, alias, withSecret := strings.Cut(target, ":")
		if !ok || !useKey.MatchString(key) || !resourceName.MatchString(resource) || withSecret && !resourceName.MatchString(alias) ||
			slices.ContainsFunc(plan.uses, func(u execUse) bool { return u.key == key }) {
			return plan, Fail("usage", "--use takes <key>=<resource>[:<binding>] with a distinct lowercase key")
		}
		v, err := view(resource)
		if err != nil {
			return plan, err
		}
		u := execUse{key: key, view: v}
		if withSecret {
			b, err := binding(resource, alias)
			if err != nil {
				return plan, err
			}
			u.binding = &b
			plan.Secrets = append(plan.Secrets, "use."+key)
		}
		plan.uses = append(plan.uses, u)
		plan.Uses = append(plan.Uses, raw)
	}
	exported := map[string]string{}
	for _, u := range plan.uses {
		names := []string{"ENDPOINT", "SCHEME", "USER", "HOST", "PORT", "PATH", "URL", "SECRET"}
		for k := range u.view.attributes {
			names = append(names, useAttrName(k))
		}
		for _, name := range names {
			name = useEnvPrefix(u.key) + name
			if prior, ok := exported[name]; ok {
				return plan, &Error{Code: "usage", Message: "--use exports " + name + " twice; rename a --use key or a Resource attribute",
					Details: map[string]any{"variable": name, "uses": []string{prior, u.key}}}
			}
			exported[name] = u.key
		}
	}
	names := slices.Sorted(maps.Keys(plan.env))
	for _, name := range names {
		plan.Env = append(plan.Env, name)
		for _, part := range plan.env[name] {
			ph := part.ph
			if ph == nil {
				continue
			}
			switch ph.kind {
			case "res":
				if _, err := view(ph.resource); err != nil {
					return plan, err
				}
			case "secret":
				b, err := binding(ph.resource, ph.alias)
				if err != nil {
					return plan, err
				}
				referenced[b.ID] = true
				plan.Secrets = append(plan.Secrets, b.Ref())
			case "use":
				if req.Program == "" {
					// A trust review covers the template; the attachment is
					// chosen per execution.
					continue
				}
				i := slices.IndexFunc(plan.uses, func(u execUse) bool { return u.key == ph.use })
				if i < 0 {
					return plan, &Error{Code: "binding-missing", Message: "env " + name + " needs --use " + ph.use + "=<resource>[:<binding>]"}
				}
				if ph.field == "secret" && plan.uses[i].binding == nil {
					return plan, &Error{Code: "binding-missing", Message: "env " + name + " needs a binding: --use " + ph.use + "=<resource>:<binding>"}
				}
			}
		}
	}
	plan.Secrets = sortedSet(plan.Secrets)
	// The reviewed definition covers what may deliver secrets here.
	plan.reviewed = ReviewedDefinition{Format: trustFormat, ProjectID: project.ID, RepoScope: l.checkout.repoScope(), Subdir: project.Subdir,
		Env: templates, AutoExec: slices.Clone(project.AutoExec), Bindings: []ReviewedBinding{}}
	if plan.Variant != nil {
		plan.reviewed.Variant = plan.Variant.Name
	}
	for _, b := range bindings {
		if b.TrustMode == trustPersistent {
			referenced[b.ID] = true
		}
	}
	for id := range referenced {
		b := plan.bindings[id]
		if b.ID == "" {
			b = withResourceName(bindings[slices.IndexFunc(bindings, func(x SecretBinding) bool { return x.ID == id })], resources)
		}
		plan.reviewed.Bindings = append(plan.reviewed.Bindings, reviewedBinding(b))
	}
	slices.SortFunc(plan.reviewed.Bindings, func(a, b ReviewedBinding) int { return strings.Compare(a.ID, b.ID) })
	plan.trustApplies = len(plan.reviewed.Bindings) > 0
	plan.delivers = len(plan.bindings) > 0
	for _, b := range plan.bindings {
		if b.TrustMode == trustConfirmEachRun {
			plan.confirm = append(plan.confirm, b)
		}
	}
	slices.SortFunc(plan.confirm, func(a, b SecretBinding) int { return strings.Compare(a.ID, b.ID) })
	return plan, nil
}

// foldEnvCase reports whether variable names match without case, as on
// Windows.
var foldEnvCase = runtime.GOOS == "windows"

// envFold is the key under which this platform's process environment
// stores a variable name: Windows matches names without case.
func envFold(name string) string {
	if foldEnvCase {
		return strings.ToUpper(name)
	}
	return name
}

func (p ExecPlan) leaseRequest() LeaseRequest {
	r := LeaseRequest{Dir: p.Dir, Variant: p.reviewed.Variant, RepoScope: p.reviewed.RepoScope, Command: append([]string{p.request.Program}, p.request.Argv...), Bindings: []ReviewedBinding{}}
	for _, b := range p.confirm {
		r.Bindings = append(r.Bindings, reviewedBinding(b))
	}
	return r
}

// Confirmation is the prompt an interactive exec shows for confirm-each-run
// bindings, nil when none is used.
func (p ExecPlan) Confirmation() *ExecConfirmation {
	if len(p.confirm) == 0 {
		return nil
	}
	r := p.leaseRequest()
	return &ExecConfirmation{Command: r.Command, Dir: p.Dir, Variant: r.Variant, Bindings: r.Bindings}
}

// Command is the program and arguments the plan runs, as a run records it.
func (p ExecPlan) Command() []string { return p.leaseRequest().Command }

// Execute runs a prepared plan. When it delivers secrets it requires this
// device's trust for the definition and, for confirm-each-run bindings, an
// interactive confirmation (confirm non-nil) or an active trust grant. The
// child receives the neutral base environment plus the rendered variables,
// and every secret and every rendered value containing one is redacted from
// its output.
func (a App) Execute(ctx context.Context, plan ExecPlan, confirm func(ExecConfirmation) bool, stdin io.Reader, stdout, stderr io.Writer, started func()) (int, error) {
	if plan.env == nil {
		return 0, Fail("usage", "prepare the execution first")
	}
	var values map[string][]byte
	wipe := func() {
		for _, v := range values {
			clear(v)
		}
	}
	defer wipe()
	if plan.delivers {
		if err := a.authorize(ctx, plan, confirm); err != nil {
			return 0, err
		}
	}
	launch := taskLaunch{program: plan.request.Program, argv: plan.request.Argv, dir: plan.Dir}
	path, err := exec.LookPath(launchProgram(launch))
	if err != nil {
		return 0, Fail("launch-failed", err.Error())
	}
	if !filepath.IsAbs(path) {
		return 0, Fail("launch-failed", "program must resolve to an absolute executable path")
	}
	launch.program = path
	if plan.delivers {
		if values, err = a.resolveSecrets(ctx, plan); err != nil {
			return 0, err
		}
	}
	delivered, secret, err := plan.render(values)
	defer func() {
		for _, v := range secret {
			clear(v)
		}
	}()
	if err != nil {
		return 0, err
	}
	delivered = append(append(delivered, plan.Extra...), ExecMarker+"=1")
	if agent := AgentSession(); agent != "" {
		// The child must not pass for a person, or an agent could approve
		// itself through exec.
		delivered = append(delivered, agentMarker+"="+agent)
	}
	env := childEnvironment(delivered)
	if plan.request.Inherit {
		env = inheritedEnvironment(delivered)
	}
	if plan.delivers && len(plan.confirm) > 0 && confirm == nil {
		if err := a.spendLease(ctx, plan); err != nil {
			return 0, err
		}
	}
	if len(secret) == 0 {
		return runChild(ctx, launch, env, stdin, stdout, stderr, started)
	}
	out := newRedactor(stdout, secret)
	defer out.wipe()
	diagnostics := out
	if !sameWriter(stdout, stderr) {
		diagnostics = newRedactor(stderr, secret)
		defer diagnostics.wipe()
	}
	code, err := runChild(ctx, launch, env, stdin, out, diagnostics, started)
	if err != nil && ctx.Err() != nil {
		err = Fail("interrupted", "execution was interrupted")
	}
	flushOut, flushDiagnostics := out.Flush(), diagnostics.Flush()
	if err == nil && (flushOut != nil || flushDiagnostics != nil) {
		err = Fail("execution-failed", "could not write command output")
	}
	return code, err
}

// authorize checks persistent trust and confirm-each-run approval.
func (a App) authorize(ctx context.Context, plan ExecPlan, confirm func(ExecConfirmation) bool) error {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	deadline := time.Now().Add(a.ApprovalWait)
	// Without trust applying, every delivered binding is a confirm-each-run
	// --use attachment, approved per run below.
	if plan.trustApplies {
		if err := requireTrust(ctx, db, plan); err != nil {
			if err = a.awaitAnswer(ctx, err, deadline, func() (bool, error) { return reviewAnswered(ctx, db, plan) }); err != nil {
				return err
			}
		}
	}
	if len(plan.confirm) == 0 {
		return nil
	}
	if confirm != nil {
		approved := confirm(*plan.Confirmation())
		if err := recordPrompt(ctx, db, plan, approved); err != nil {
			return err
		}
		if !approved {
			return Fail("approval-denied", "the confirm-each-run execution was not approved")
		}
		return nil
	}
	for {
		err := checkLease(ctx, db, plan, false)
		if err == nil {
			return nil
		}
		if err = a.awaitAnswer(ctx, err, deadline, func() (bool, error) { return leaseAnswered(ctx, db, plan) }); err != nil {
			return err
		}
	}
}

// resolveSecrets reads each delivered binding once from its provider.
func (a App) resolveSecrets(ctx context.Context, plan ExecPlan) (map[string][]byte, error) {
	values := map[string][]byte{}
	sessions := map[provider.Profile][]byte{}
	defer func() {
		for _, s := range sessions {
			clear(s)
		}
	}()
	fail := func(err error, b SecretBinding) (map[string][]byte, error) {
		for _, v := range values {
			clear(v)
		}
		var failure *Error
		if errors.As(err, &failure) && failure.Details == nil {
			out := *failure
			out.Message += " for secret " + b.Ref()
			out.Details = map[string]string{"secret": b.Ref(), "bindingId": b.ID}
			return nil, &out
		}
		return nil, err
	}
	ids := slices.Sorted(maps.Keys(plan.bindings))
	for _, id := range ids {
		b := plan.bindings[id]
		adapter, _, err := a.providerAdapter(b.ProviderProfile)
		if err != nil {
			return fail(Fail("secret-unavailable", Classify(err).Message), b)
		}
		session, ok := sessions[b.ProviderProfile]
		if !ok {
			key := provider.SessionKey{WorkspaceID: plan.workspace, DeviceID: plan.device, Profile: b.ProviderProfile}
			if session, err = a.deviceSession(ctx, adapter, key, true); err != nil {
				return fail(err, b)
			}
			sessions[b.ProviderProfile] = session
		}
		value, err := adapter.Resolve(ctx, b.ProviderProfile, session, b.Locator)
		if err != nil {
			clear(value)
			if errors.Is(err, provider.ErrAuthenticationRequired) {
				return fail(Fail("authentication-required", "provider session is no longer usable"), b)
			}
			return fail(providerFailure(err, "could not read the provider entry"), b)
		}
		if !deliverableValue(value) {
			clear(value)
			return fail(Fail("secret-unavailable", "provider entry cannot be delivered as an environment variable"), b)
		}
		values[id] = value
	}
	return values, nil
}

func (a App) deviceSession(ctx context.Context, adapter provider.Adapter, key provider.SessionKey, forExec bool) ([]byte, error) {
	session, loadErr := a.loadProviderSession(ctx, key)
	var auth provider.Authentication
	var err error
	if local, ok := adapter.(provider.LocalAuthenticator); forExec && ok {
		if loadErr != nil && !errors.Is(loadErr, provider.ErrNoSession) {
			err = loadErr
		} else {
			auth = local.LocalAuthentication(key.Profile, session)
		}
	} else {
		auth, err = sessionAuthentication(ctx, adapter, key.Profile, session, loadErr)
	}
	if err == nil && auth.State != provider.Authenticated {
		err = authenticationFailure(auth)
	}
	if err != nil {
		clear(session)
		return nil, err
	}
	return session, nil
}

// render interpolates every env template once and adds the --use variables.
// It returns NAME=value entries and the byte strings to redact: each raw
// secret and each rendered value that contains one.
func (p ExecPlan) render(values map[string][]byte) ([]string, [][]byte, error) {
	var delivered []string
	var secret [][]byte
	for _, v := range values {
		secret = append(secret, v)
	}
	fieldOf := func(name string, v resourceView, field, attr string) (string, error) {
		e, err := v.parsedEndpoint(p.Checkout.Root)
		if err != nil {
			return "", err
		}
		return endpointField(name, e, v.attributes, field, attr)
	}
	for _, name := range slices.Sorted(maps.Keys(p.env)) {
		var b []byte
		hasSecret := false
		for _, part := range p.env[name] {
			ph := part.ph
			if ph == nil {
				b = append(b, part.literal...)
				continue
			}
			switch ph.kind {
			case "res":
				s, err := fieldOf(ph.resource, p.resources[ph.resource], ph.field, ph.attr)
				if err != nil {
					return nil, secret, err
				}
				b = append(b, s...)
			case "secret":
				b = append(b, values[p.refs[ph.resource+":"+ph.alias]]...)
				hasSecret = true
			case "use":
				u := p.uses[slices.IndexFunc(p.uses, func(u execUse) bool { return u.key == ph.use })]
				if ph.field == "secret" {
					b = append(b, values[u.binding.ID]...)
					hasSecret = true
					continue
				}
				s, err := fieldOf(u.view.resource.Identity, u.view, ph.field, ph.attr)
				if err != nil {
					return nil, secret, err
				}
				b = append(b, s...)
			}
		}
		if hasSecret {
			if !deliverableValue(b) {
				return nil, secret, Fail("secret-unavailable", "env "+name+" cannot be delivered as an environment variable")
			}
			secret = append(secret, b)
		}
		delivered = append(delivered, name+"="+string(b))
	}
	for _, u := range p.uses {
		prefix := useEnvPrefix(u.key)
		e, err := u.view.parsedEndpoint(p.Checkout.Root)
		if err != nil {
			return nil, secret, err
		}
		for _, field := range []string{"endpoint", "scheme", "user", "host", "port", "path", "url"} {
			if s, err := endpointField(u.view.resource.Identity, e, nil, field, ""); err == nil {
				delivered = append(delivered, prefix+strings.ToUpper(field)+"="+s)
			}
		}
		for _, k := range slices.Sorted(maps.Keys(u.view.attributes)) {
			delivered = append(delivered, prefix+useAttrName(k)+"="+u.view.attributes[k])
		}
		if u.binding != nil {
			delivered = append(delivered, prefix+"SECRET="+string(values[u.binding.ID]))
		}
	}
	return delivered, secret, nil
}

// useEnvPrefix starts every variable exported for one --use key.
func useEnvPrefix(key string) string { return "CTXFERRY_USE_" + strings.ToUpper(key) + "_" }

// useAttrName is the exported name of one Resource attribute, which folds case
// and '-' into '_'.
func useAttrName(attr string) string {
	return "ATTR_" + strings.ToUpper(strings.ReplaceAll(attr, "-", "_"))
}

func sameWriter(a, b io.Writer) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b
}

type taskLaunch struct {
	program string
	argv    []string
	dir     string
}

func runChild(ctx context.Context, launch taskLaunch, env []string, stdin io.Reader, stdout, stderr io.Writer, started func()) (int, error) {
	cmd := exec.CommandContext(ctx, launch.program, launch.argv...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = launch.dir, stdin, stdout, stderr
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return 0, Fail("launch-failed", err.Error())
	}
	started()
	err := cmd.Wait()
	if ctx.Err() != nil {
		return 0, Fail("interrupted", "execution was interrupted")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code >= 0 {
			return code, nil
		}
		return 1, Fail("child-terminated", "process terminated without an exit code")
	}
	if err != nil {
		return 0, Fail("execution-failed", err.Error())
	}
	return 0, nil
}

// launchProgram passes the caller's path to the OS unchanged: lexical
// cleaning would resolve ".." before symlinks and could select another file.
// A relative path with a separator is relative to the working directory, and
// a bare name is looked up on PATH.
func launchProgram(launch taskLaunch) string {
	switch {
	case filepath.IsAbs(launch.program):
		return launch.program
	case strings.ContainsAny(launch.program, "/"+string(filepath.Separator)):
		sep := string(filepath.Separator)
		return strings.TrimSuffix(launch.dir, sep) + sep + launch.program
	}
	return launch.program
}
