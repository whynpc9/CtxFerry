package app

import (
	"context"
	"database/sql"
	"encoding/json"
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
	Profile string
	Uses    []string
	Program string
	Argv    []string
}

// ExecConfirmation is what an interactive confirm-each-run prompt shows.
type ExecConfirmation struct {
	Command  []string          `json:"command"`
	Dir      string            `json:"dir"`
	Profile  string            `json:"profile,omitempty"`
	Bindings []ReviewedBinding `json:"bindings"`
}

// ExecPlan is a prepared execution. The exported fields describe it without
// values; the private snapshot is the only input to authorization and launch.
type ExecPlan struct {
	Project  Project          `json:"project"`
	Checkout checkoutLocation `json:"checkout"`
	Profile  *SelectedProfile `json:"profile"`
	Dir      string           `json:"dir"`
	Env      []string         `json:"env"`
	Uses     []string         `json:"uses"`
	Secrets  []string         `json:"secrets"`

	request      ExecRequest
	location     execLocation
	device       string
	workspace    string
	env          map[string][]templatePart
	resources    map[string]resourceView
	bindings     map[string]SecretBinding // by ID
	uses         []execUse
	reviewed     ReviewedDefinition
	trustApplies bool // the Project or Profile can deliver secrets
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

// PrepareExec resolves the Project, checkout, Profile, templates and --use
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
	device, err := readDevice(ctx, q)
	if err != nil {
		return plan, err
	}
	plan.Project, plan.device = project, device.ID
	loc := configurationLocation{project: project, device: device, checkout: &l.checkout, branch: l.branch}
	if err := q.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&loc.workspace); err != nil {
		return plan, err
	}
	plan.workspace = loc.workspace
	if plan.Profile, err = resolveProfile(ctx, q, loc, req.Profile); err != nil {
		return plan, err
	}
	layers, err := configurationLayers(ctx, q, loc, plan.Profile)
	if err != nil {
		return plan, err
	}
	values, err := effectiveValues(execLayers(layers, plan.Profile), false)
	if err != nil {
		return plan, err
	}
	var profileEnv map[string]string
	if plan.Profile != nil {
		for _, l := range layers {
			if l.origin.ID == plan.Profile.ID {
				profileEnv = l.value.Env
			}
		}
	}
	templates, literal, err := mergeEnv(values, profileEnv)
	if err != nil {
		return plan, err
	}
	for name, template := range templates {
		if literal[name] {
			// Configuration env values are literal text, never templates.
			plan.env[name] = []templatePart{{literal: template}}
			continue
		}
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
	deviceTags := currentDeviceTags(device)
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
		v, err := viewResource(ctx, q, device.ID, deviceTags, resources, r)
		if err != nil {
			return v, err
		}
		// A trust review (no program) covers the definition, not this
		// device's routes, so only an execution needs a resolved route.
		if v.route.Status != "resolved" && req.Program != "" {
			return v, routeFailure(r.Identity, v.route)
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
		names := []string{"ENDPOINT", "HOST", "PORT", "URL", "SECRET"}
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
	plan.reviewed = ReviewedDefinition{Format: trustFormat, RepoScope: l.checkout.repoScope(), Subdir: project.Subdir, Env: templates,
		Literal: slices.Sorted(maps.Keys(literal)), Bindings: []ReviewedBinding{}}
	if plan.reviewed.Literal == nil {
		plan.reviewed.Literal = []string{}
	}
	if plan.Profile != nil {
		plan.reviewed.ProfileID, plan.reviewed.Profile = plan.Profile.ID, plan.Profile.Name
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

// execLayers keeps only the env.* values exec delivers and drops those the
// Profile's own env replaces, so an ambiguity elsewhere, or one the Profile
// resolves, does not stop the execution.
func execLayers(layers []configLayer, profile *SelectedProfile) []configLayer {
	overridden := map[string]bool{}
	if profile != nil {
		for _, l := range layers {
			if l.origin.ID == profile.ID {
				for name := range l.value.Env {
					overridden[envFold(name)] = true
				}
			}
		}
	}
	out := make([]configLayer, 0, len(layers))
	for _, l := range layers {
		v := l.value
		v.Values = map[string]json.RawMessage{}
		for key, raw := range l.value.Values {
			if name, ok := strings.CutPrefix(key, "env."); ok && !overridden[envFold(name)] {
				v.Values[key] = raw
			}
		}
		out = append(out, configLayer{l.origin, v})
	}
	return out
}

// mergeEnv combines configuration env values with the selected Profile's env
// templates into what exec delivers, by name under envFold. A higher scope's
// entry replaces a lower one, and the Profile replaces configuration. Two
// entries of one scope that fold together are ambiguous. literal marks the
// configuration values, which are text rather than templates.
func mergeEnv(values map[string]EffectiveValue, profileEnv map[string]string) (map[string]string, map[string]bool, error) {
	rank := func(o ConfigOrigin) int {
		kind, _, _ := strings.Cut(o.Scope, ":")
		return slices.Index([]string{scopeGlobal, scopeTag, scopeProject, scopeProfile, scopeLocal}, kind)
	}
	chosen := map[string]EffectiveValue{}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		v := values[key]
		name, ok := strings.CutPrefix(key, "env.")
		if !ok {
			continue
		}
		prior, seen := chosen[envFold(name)]
		switch {
		case !seen || rank(v.Origin) > rank(prior.Origin):
			chosen[envFold(name)] = v
		case rank(v.Origin) == rank(prior.Origin):
			return nil, nil, &Error{Code: "ambiguous-config", Message: prior.Key + " and " + key + " name one environment variable on this platform",
				Details: map[string]any{"keys": []string{prior.Key, key}}}
		}
	}
	templates, literal := map[string]string{}, map[string]bool{}
	for _, v := range chosen {
		var s string
		if json.Unmarshal(v.Value, &s) == nil {
			name := strings.TrimPrefix(v.Key, "env.")
			templates[name], literal[name] = s, true
		}
	}
	profileNames := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(profileEnv)) {
		if other, ok := profileNames[envFold(name)]; ok {
			return nil, nil, &Error{Code: "invalid-config", Message: "Profile env names " + other + " and " + name + " name one environment variable on this platform",
				Details: map[string]any{"names": []string{other, name}}}
		}
		profileNames[envFold(name)] = name
		for existing := range templates {
			if envFold(existing) == envFold(name) {
				delete(templates, existing)
				delete(literal, existing)
			}
		}
		templates[name] = profileEnv[name]
	}
	return templates, literal, nil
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
	r := LeaseRequest{Profile: p.reviewed.Profile, RepoScope: p.reviewed.RepoScope, Command: append([]string{p.request.Program}, p.request.Argv...), Bindings: []ReviewedBinding{}}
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
	return &ExecConfirmation{Command: r.Command, Dir: p.Dir, Profile: r.Profile, Bindings: r.Bindings}
}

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
		var err error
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
	env := childEnvironment(delivered)
	launch := taskLaunch{program: plan.request.Program, argv: plan.request.Argv, dir: plan.Dir, custom: true}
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
	// Without trust applying, every delivered binding is a confirm-each-run
	// --use attachment, approved per run below.
	if plan.trustApplies {
		if err := requireTrust(ctx, db, plan); err != nil {
			return err
		}
	}
	if len(plan.confirm) == 0 {
		return nil
	}
	if confirm != nil {
		if !confirm(*plan.Confirmation()) {
			return Fail("approval-denied", "the confirm-each-run execution was not approved")
		}
		return nil
	}
	// Commit the recorded request even when it still awaits approval, so a
	// human can grant its token.
	var pending error
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		err := consumeLease(ctx, c, plan)
		if e, ok := err.(*Error); ok && e.Code == "approval-required" {
			pending = err
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	return pending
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
			if session, err = a.deviceSession(ctx, adapter, key); err != nil {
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
			return fail(Fail("secret-unavailable", "provider could not retrieve the referenced entry"), b)
		}
		if !deliverableValue(value) {
			clear(value)
			return fail(Fail("secret-unavailable", "provider entry cannot be delivered as an environment variable"), b)
		}
		values[id] = value
	}
	return values, nil
}

func (a App) deviceSession(ctx context.Context, adapter provider.Adapter, key provider.SessionKey) ([]byte, error) {
	session, loadErr := a.loadProviderSession(ctx, key)
	auth, err := sessionAuthentication(ctx, adapter, key.Profile, session, loadErr)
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
		e, err := v.endpoint(p.Checkout.Root)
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
		e, err := u.view.endpoint(p.Checkout.Root)
		if err != nil {
			return nil, secret, err
		}
		for _, field := range []string{"endpoint", "host", "port", "url"} {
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
	custom  bool
}

func runChild(ctx context.Context, launch taskLaunch, env []string, stdin io.Reader, stdout, stderr io.Writer, started func()) (int, error) {
	program := launchProgram(launch)
	cmd := exec.CommandContext(ctx, program, launch.argv...)
	if cmd.Err == nil && !filepath.IsAbs(cmd.Path) {
		return 0, Fail("launch-failed", "program must resolve to an absolute executable path")
	}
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
