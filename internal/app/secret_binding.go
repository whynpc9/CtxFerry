package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/bitwarden"
	"github.com/whynpc9/CtxFerry/internal/store"
)

const secretBindingKind = "secret-binding"

const (
	trustPersistent     = "persistent"
	trustConfirmEachRun = "confirm-each-run"
)

// SecretBindingSpec references one provider entry. ResourceID is empty for a
// standalone credential. Alias is unique per (Project, Resource).
type SecretBindingSpec struct {
	Alias           string           `json:"alias"`
	ResourceID      string           `json:"resourceId"`
	Purpose         string           `json:"purpose"`
	TrustMode       string           `json:"trustMode"`
	ProviderProfile provider.Profile `json:"providerProfile"`
	Locator         provider.Locator `json:"locator"`
}

type SecretBinding struct {
	SecretBindingSpec
	ID        string `json:"id"`
	Resource  string `json:"resource,omitempty"`
	Scope     Scope  `json:"scope"`
	Revision  string `json:"revision"`
	UpdatedAt string `json:"updatedAt"`
}

// Ref is how templates and --use name the binding: alias or resource:alias.
func (b SecretBinding) Ref() string {
	if b.Resource != "" {
		return b.Resource + ":" + b.Alias
	}
	return b.Alias
}

func validProviderProfile(p provider.Profile) bool {
	return resourceToken.MatchString(p.Provider) && resourceToken.MatchString(p.Name) && resourceToken.MatchString(p.Method)
}

func validLocator(l provider.Locator) bool {
	if l.EntryID != "" {
		return fieldText(l.EntryID) && l == (provider.Locator{EntryID: l.EntryID})
	}
	path := strings.TrimPrefix(l.Path, "/")
	return fieldText(l.ProjectID) && fieldText(l.Environment) && fieldText(l.Key) &&
		strings.HasPrefix(l.Path, "/") && (l.Path == "/" || path != "." && portablePath(path))
}

func validateSecretBinding(s SecretBindingSpec) error {
	if !resourceName.MatchString(s.Alias) || s.ResourceID != "" && !validUUID(s.ResourceID) || !plainText(s.Purpose, 1024) ||
		s.TrustMode != trustPersistent && s.TrustMode != trustConfirmEachRun || !validProviderProfile(s.ProviderProfile) || !validLocator(s.Locator) {
		return Fail("invalid-secret-binding", "a binding requires an alias, an optional Resource, a trust mode, a provider and one exact locator")
	}
	return nil
}

func secretBindingFromRecord(r remoteRecord) SecretBinding {
	return SecretBinding{SecretBindingSpec: r.SecretBinding, ID: r.ID, Scope: r.Scope, Revision: r.Revision, UpdatedAt: r.Provenance.UpdatedAt}
}

var liveSecretBindings = ` FROM records WHERE kind='secret-binding' AND coalesce(json_extract(metadata,'$.deleted'),0)=0
	AND ` + live("records.id", "records.project_id")

func secretBindingRecord(raw []byte) (remoteRecord, error) {
	r, err := decodeRecord(raw)
	if err != nil {
		return r, err
	}
	if r.Kind != secretBindingKind || r.Scope.Kind != "project" || r.Policy != (Policy{"shared", "reference"}) {
		return r, Fail("invalid-secret-binding", "invalid SecretBinding scope or policy")
	}
	return r, validateSecretBinding(r.SecretBinding)
}

// projectBindings lists the Project's live SecretBindings ordered by ID.
func projectBindings(ctx context.Context, q projectReader, projectID string) ([]SecretBinding, error) {
	rows, err := q.QueryContext(ctx, "SELECT metadata"+liveSecretBindings+" AND project_id=? ORDER BY id", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SecretBinding{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		r, err := secretBindingRecord(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, secretBindingFromRecord(r))
	}
	return out, rows.Err()
}

// findBinding finds alias on a Resource, inheriting from its parent when the
// Resource has no binding of that alias. resourceID "" finds a standalone one.
func findBinding(bindings []SecretBinding, resources []Resource, resourceID, alias string) (SecretBinding, error) {
	// Two records can share an alias only when devices bound it concurrently
	// before ADR 0002 held such bindings; neither is chosen silently.
	ambiguous := false
	find := func(id string) (SecretBinding, bool) {
		var found []SecretBinding
		for _, b := range bindings {
			if b.ResourceID == id && b.Alias == alias {
				found = append(found, b)
			}
		}
		ambiguous = len(found) > 1
		if len(found) != 1 {
			return SecretBinding{}, false
		}
		return found[0], true
	}
	conflict := &Error{Code: "binding-conflict", Message: "several SecretBindings share the alias " + alias + "; rebind one under another alias with ctxferry secret bind"}
	if b, ok := find(resourceID); ok {
		return withResourceName(b, resources), nil
	}
	if ambiguous {
		return SecretBinding{}, conflict
	}
	if resourceID != "" {
		if i := slices.IndexFunc(resources, func(r Resource) bool { return r.ID == resourceID }); i >= 0 && resources[i].ParentID != "" {
			if b, ok := find(resources[i].ParentID); ok {
				return withResourceName(b, resources), nil
			}
			if ambiguous {
				return SecretBinding{}, conflict
			}
		}
	}
	return SecretBinding{}, &Error{Code: "binding-missing", Message: "no SecretBinding " + alias + " is bound here; add one with ctxferry secret bind"}
}

func withResourceName(b SecretBinding, resources []Resource) SecretBinding {
	if i := slices.IndexFunc(resources, func(r Resource) bool { return r.ID == b.ResourceID }); i >= 0 {
		b.Resource = resources[i].Identity
	}
	return b
}

func requireNoBindingConflict(ctx context.Context, q rowQuerier, ids ...string) error {
	for _, id := range ids {
		if err := requireNoConflict(ctx, q, id); err != nil {
			if Classify(err).Code == "conflict-unresolved" {
				return Fail("binding-conflict", "resolve the catalog conflict before using this binding")
			}
			return err
		}
	}
	return nil
}

// SecretBindInput is secret bind: an upsert of one alias on a Resource or,
// without Resource, a standalone credential.
type SecretBindInput struct {
	Alias          string
	From           string
	Resource       string
	Purpose        string
	ConfirmEachRun bool
}

type SecretBindResult struct {
	Binding SecretBinding `json:"binding"`
	Created bool          `json:"created"`
	Changed bool          `json:"changed"`
}

func (a App) BindSecret(ctx context.Context, selector, cwd string, in SecretBindInput) (SecretBindResult, error) {
	var out SecretBindResult
	if !resourceName.MatchString(in.Alias) {
		return out, Fail("invalid-secret-binding", "alias must be a lowercase slug of at most 63 characters without dots")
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
		providers, err := namedProviders(ctx, c)
		if err != nil {
			return false, err
		}
		profile, locator, err := parseSecretSource(in.From, providers)
		if err != nil {
			return false, err
		}
		spec := SecretBindingSpec{Alias: in.Alias, Purpose: in.Purpose, TrustMode: trustPersistent, ProviderProfile: profile, Locator: locator}
		if in.ConfirmEachRun {
			spec.TrustMode = trustConfirmEachRun
		}
		resources, err := projectResources(ctx, c, project.ID)
		if err != nil {
			return false, err
		}
		resourceName := ""
		if in.Resource != "" {
			r, err := findResource(resources, in.Resource)
			if err != nil {
				return false, err
			}
			if r.Policy.Storage != "shared" {
				return false, Fail("incompatible", "SecretBindings are synced, so they need a synced Resource")
			}
			if err := requireNoBindingConflict(ctx, c, r.ID); err != nil {
				return false, err
			}
			spec.ResourceID, resourceName = r.ID, r.Identity
		}
		if err := validateSecretBinding(spec); err != nil {
			return false, err
		}
		bindings, err := projectBindings(ctx, c, project.ID)
		if err != nil {
			return false, err
		}
		env := publishedEnvelope{SchemaVersion: 1, Kind: secretBindingKind, Scope: Scope{"project", project.ID},
			Policy: Policy{"shared", "reference"}, Payload: spec}
		i := slices.IndexFunc(bindings, func(b SecretBinding) bool { return b.ResourceID == spec.ResourceID && b.Alias == spec.Alias })
		if i >= 0 {
			current := bindings[i]
			if err := requireNoBindingConflict(ctx, c, current.ID); err != nil {
				return false, err
			}
			if current.SecretBindingSpec == spec {
				out.Binding = current
				out.Binding.Resource = resourceName
				return false, nil
			}
			env.ID, env.PreviousRevision = current.ID, current.Revision
		} else {
			env.ID, out.Created = uuid.NewString(), true
		}
		env.Revision, env.OperationID = uuid.NewString(), uuid.NewString()
		if err := c.QueryRowContext(ctx, "SELECT workspace.id, device.id FROM workspace CROSS JOIN device").Scan(&env.WorkspaceID, &env.Provenance.DeviceID); err != nil {
			return false, err
		}
		env.Provenance.UpdatedAt = now()
		raw, err := json.Marshal(env)
		if err != nil {
			return false, err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO records VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata",
			env.ID, project.ID, env.Kind, string(raw)); err != nil {
			return false, err
		}
		out.Binding = secretBindingFromRecord(remoteRecord{publishedEnvelope: env, SecretBinding: spec})
		out.Binding.Resource, out.Changed = resourceName, true
		return true, nil
	})
	return out, err
}

// parseSecretSource reads a compact --from reference against named providers:
//
//	infisical://<provider>[/<project>/<env>][/<path>]#<key>
//	bitwarden://<provider>/<entry-id>
//
// When the named provider has no default project and environment, the first
// two path segments are the project and environment.
func parseSecretSource(raw string, providers map[string]NamedProvider) (provider.Profile, provider.Locator, error) {
	var loc provider.Locator
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Host == "" {
		return provider.Profile{}, loc, Fail("invalid-secret-source", "use --from <provider-type>://<provider-name>/...; see ctxferry secret bind --help")
	}
	name := u.Host
	named, ok := providers[name]
	if !ok {
		return provider.Profile{}, loc, &Error{Code: "provider-not-found", Message: "no provider named " + name + "; add it with ctxferry provider add " + name}
	}
	if named.Provider != u.Scheme {
		return provider.Profile{}, loc, Fail("invalid-secret-source", "provider "+name+" is a "+named.Provider+" provider, not "+u.Scheme)
	}
	profile := provider.Profile{Provider: named.Provider, Name: name, Method: named.Method}
	segments := []string{}
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s != "" {
			segments = append(segments, s)
		}
	}
	if named.Provider == bitwarden.Name {
		if len(segments) != 1 || u.Fragment != "" {
			return profile, loc, Fail("invalid-secret-source", "use bitwarden://<provider>/<entry-id>")
		}
		loc.EntryID = segments[0]
		if !bitwarden.ValidLocator(loc) {
			return profile, loc, Fail("invalid-secret-source", "Bitwarden requires an exact item UUID")
		}
		return profile, loc, nil
	}
	if u.Fragment == "" {
		return profile, loc, Fail("invalid-secret-source", "name the key after #, such as infisical://team/app#DB_PASSWORD")
	}
	loc.ProjectID, loc.Environment, loc.Key = named.ProjectID, named.Environment, u.Fragment
	if loc.ProjectID == "" || loc.Environment == "" {
		if len(segments) < 2 {
			return profile, loc, Fail("invalid-secret-source", "provider "+name+" has no default project and environment; use infisical://"+name+"/<project>/<env>/<path>#<key>")
		}
		loc.ProjectID, loc.Environment, segments = segments[0], segments[1], segments[2:]
	}
	loc.Path = "/" + strings.Join(segments, "/")
	return profile, loc, nil
}

// FormatSecretSource writes a provider entry as the source URI that
// parseSecretSource reads back, for commands the desktop hands off. A
// project and environment the named provider supplies by default are left
// out, as parsing would take them from the provider. Path and key are
// escaped. ok is true only when the URI parses back to this provider entry:
// not when the provider is unknown or of another type, or its defaults
// differ from loc's project or environment, which a URI cannot override.
func FormatSecretSource(profile provider.Profile, loc provider.Locator, providers map[string]NamedProvider) (uri string, ok bool) {
	u := url.URL{Scheme: profile.Provider, Host: profile.Name}
	if loc.EntryID != "" {
		u.Path = "/" + loc.EntryID
	} else {
		named := providers[profile.Name]
		path := strings.Trim(loc.Path, "/")
		if named.ProjectID == "" || named.Environment == "" {
			path = strings.Trim(loc.ProjectID+"/"+loc.Environment+"/"+path, "/")
		}
		if path != "" {
			u.Path = "/" + path
		}
		u.Fragment = loc.Key
	}
	uri = u.String()
	again, back, err := parseSecretSource(uri, providers)
	return uri, err == nil && back == loc && again.Provider == profile.Provider && again.Name == profile.Name
}

type SecretList struct {
	Project  Project         `json:"project"`
	Bindings []SecretBinding `json:"bindings"`
}

func (a App) ListSecrets(ctx context.Context, selector, cwd string) (SecretList, error) {
	out := SecretList{Bindings: []SecretBinding{}}
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	return listProjectSecrets(ctx, db, project)
}

func listProjectSecrets(ctx context.Context, db projectReader, project Project) (SecretList, error) {
	out := SecretList{Project: project, Bindings: []SecretBinding{}}
	bindings, err := projectBindings(ctx, db, project.ID)
	if err != nil {
		return out, err
	}
	resources, err := projectResources(ctx, db, project.ID)
	if err != nil {
		return out, err
	}
	for _, b := range bindings {
		out.Bindings = append(out.Bindings, withResourceName(b, resources))
	}
	slices.SortFunc(out.Bindings, func(a, b SecretBinding) int { return strings.Compare(a.Ref(), b.Ref()) })
	return out, nil
}

func exactSecretFields(raw []byte, allowed ...string) error {
	fields, err := objectFields(raw)
	if err != nil {
		if Classify(err).Code == "ambiguous-config" {
			return Fail("binding-conflict", "duplicate fields in credential metadata")
		}
		return Fail("invalid-secret-binding", "credential metadata must be a JSON object")
	}
	for field := range fields {
		if !slices.Contains(allowed, field) {
			return Fail("unsupported-schema", "unknown credential metadata field")
		}
	}
	return nil
}

// decodeSecretBinding reads a binding payload. A payload published before
// ADR 0002 carries a type and no trust mode; it reads as a persistent binding.
func decodeSecretBinding(id string, raw []byte, spec *SecretBindingSpec) error {
	if err := exactSecretFields(raw, "alias", "resourceId", "purpose", "type", "trustMode", "providerProfile", "locator"); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := strictJSON(raw, &fields); err != nil {
		return err
	}
	if err := exactSecretFields(fields["providerProfile"], "provider", "name", "method"); err != nil {
		return err
	}
	if err := exactSecretFields(fields["locator"], "entryId", "projectId", "environment", "path", "key"); err != nil {
		return err
	}
	delete(fields, "type")
	clean, _ := json.Marshal(fields)
	if err := strictJSON(clean, spec); err != nil {
		return err
	}
	if fields["trustMode"] == nil {
		// Only a legacy payload has no trust mode. Its alias converts like
		// the local migration does, with legacyAlias.
		spec.TrustMode = trustPersistent
		spec.Alias = legacyAlias(spec.Alias, id)
	}
	return nil
}

// openStore opens the catalog for a command that resolves a Project itself.
func (a App) openStore(ctx context.Context) (*sql.DB, error) {
	return store.Open(ctx, a.DataDir, false)
}
