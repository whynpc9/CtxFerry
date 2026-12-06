package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// Configuration scopes in increasing precedence.
const (
	scopeGlobal  = "global"
	scopeTag     = "tag"
	scopeProject = "project"
	scopeProfile = "profile"
	scopeLocal   = "local"
)

// configuration is one configuration record: the global, a tag, the Project
// or a Profile record (Profile set), or this device's local overrides.
type configuration struct {
	Profile        string                     `json:"profile,omitempty"`
	Tag            string                     `json:"tag,omitempty"`
	BranchPatterns []string                   `json:"branchPatterns,omitempty"`
	Env            map[string]string          `json:"env,omitempty"`
	Values         map[string]json.RawMessage `json:"values"`
	UpdatedAt      string                     `json:"updatedAt"`
	Revision       string                     `json:"revision"`
}

const (
	configValueLimit  = 16 * 1024
	configRecordLimit = 64 * 1024
)

var (
	preferenceKey = regexp.MustCompile(`^(workflow|agent)\.[A-Za-z0-9][A-Za-z0-9_.-]{0,126}$`)
	envName       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
)

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func configID(workspace string, scope Scope, profile string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("ctxferry/configuration/"+workspace+"/"+scope.Kind+"/"+scope.ID+"/"+profile)).String()
}

func profileName(name string) bool {
	return len(name) <= 63 && validSlug.MatchString(name)
}

// ConfigScope is a parsed --scope value.
type ConfigScope struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

func (s ConfigScope) String() string {
	if s.Name != "" {
		return s.Kind + ":" + s.Name
	}
	return s.Kind
}

func ParseConfigScope(raw string) (ConfigScope, error) {
	kind, name, named := strings.Cut(raw, ":")
	switch kind {
	case scopeGlobal, scopeProject, scopeLocal:
		if !named {
			return ConfigScope{Kind: kind}, nil
		}
	case scopeTag:
		if named && tagToken.MatchString(name) && len(name) <= 63 {
			return ConfigScope{kind, name}, nil
		}
	case scopeProfile:
		if named && profileName(name) {
			return ConfigScope{kind, name}, nil
		}
	}
	return ConfigScope{}, Fail("usage", "choose --scope global, tag:<name>, project, profile:<name> or local")
}

// configKey validates a configuration key for a scope.
func configKey(key string, scope string) error {
	switch {
	case preferenceKey.MatchString(key):
		return nil
	case strings.HasPrefix(key, "env."):
		if name := strings.TrimPrefix(key, "env."); envName.MatchString(name) && !reservedEnv(name) {
			return nil
		}
		return Fail("invalid-config", "env.<NAME> needs an environment variable name outside the CTXFERRY_ namespace")
	case strings.HasPrefix(key, "provider."):
		if !resourceName.MatchString(strings.TrimPrefix(key, "provider.")) {
			return Fail("invalid-config", "provider.<name> needs a lowercase provider name")
		}
		if scope != scopeGlobal {
			return Fail("invalid-config", "named providers are global configuration; use ctxferry provider add")
		}
		return nil
	}
	return Fail("unknown-config-field", "configuration keys are workflow.*, agent.* or env.*")
}

func reservedEnv(name string) bool { return strings.HasPrefix(strings.ToUpper(name), "CTXFERRY_") }

// configValue validates one value for its key.
func configValue(key string, raw json.RawMessage) error {
	if len(raw) > configValueLimit {
		return Fail("size-limit", "a configuration value is at most 16 KiB")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil || v == nil {
		return Fail("invalid-config", key+" requires a JSON value")
	}
	switch {
	case strings.HasPrefix(key, "env."):
		s, ok := v.(string)
		if !ok || !plainText(s, configValueLimit) || strings.ContainsRune(s, '\n') {
			return Fail("config-type-conflict", key+" requires a single-line string")
		}
	case strings.HasPrefix(key, "provider."):
		var p NamedProvider
		if strictJSON(raw, &p) != nil || validateNamedProvider(strings.TrimPrefix(key, "provider."), p) != nil {
			return Fail("invalid-config", key+" is not a valid provider definition")
		}
	}
	if secretInJSON(v) {
		return Fail("secret-detected", key+" looks like it contains a secret; store secrets with secret bind")
	}
	return nil
}

func secretInJSON(v any) bool {
	switch t := v.(type) {
	case string:
		return secretLike(t)
	case []any:
		return slices.ContainsFunc(t, secretInJSON)
	case map[string]any:
		for _, item := range t {
			if secretInJSON(item) {
				return true
			}
		}
	}
	return false
}

// legacyConfigFields were removed by ADR 0002. Records that still carry them
// are read without them and republished in the new shape.
var legacyConfigFields = []string{"resourceMappings", "secretMappings"}
var legacyConfigValues = []string{"parallelism", "timeoutSeconds", "workingDirectory"}

func decodeConfiguration(raw []byte, local bool) (configuration, error) {
	var v configuration
	fields, err := configurationFields(raw)
	if err != nil {
		return v, err
	}
	for field := range fields {
		switch {
		case slices.Contains([]string{"profile", "tag", "branchPatterns", "env", "values", "updatedAt", "revision"}, field):
		case slices.Contains(legacyConfigFields, field):
			delete(fields, field)
		default:
			return v, Fail("unsupported-schema", "unknown configuration record field")
		}
	}
	clean, err := json.Marshal(fields)
	if err != nil {
		return v, err
	}
	if err := strictJSON(clean, &v); err != nil {
		return v, err
	}
	if v.Values, err = configurationFields(fields["values"]); err != nil {
		return v, err
	}
	for _, key := range legacyConfigValues {
		delete(v.Values, key)
	}
	if !validUUID(v.Revision) || (fields["profile"] != nil && (local || !profileName(v.Profile))) ||
		(fields["tag"] != nil && (local || v.Profile != "" || !tagToken.MatchString(v.Tag))) {
		return v, Fail("invalid-config", "invalid configuration record")
	}
	if _, err := time.Parse(time.RFC3339Nano, v.UpdatedAt); err != nil {
		return v, Fail("invalid-config", "invalid configuration timestamp")
	}
	if (v.BranchPatterns != nil || v.Env != nil) && v.Profile == "" {
		return v, Fail("invalid-config", "branch patterns and env templates belong to a Profile")
	}
	if err := validateProfileShape(v); err != nil {
		return v, err
	}
	// Which shared scope may hold provider.* is checked with the record scope.
	scope := scopeGlobal
	if local {
		scope = scopeLocal
	}
	for key, value := range v.Values {
		if err := configKey(key, scope); err != nil {
			return v, err
		}
		if err := configValue(key, value); err != nil {
			return v, err
		}
	}
	return v, nil
}

func validateProfileShape(v configuration) error {
	if len(v.BranchPatterns) > 16 {
		return Fail("invalid-config", "a Profile has at most 16 branch patterns")
	}
	for i, pattern := range v.BranchPatterns {
		if _, err := path.Match(pattern, ""); err != nil || pattern == "" || !plainText(pattern, 255) || slices.Contains(v.BranchPatterns[:i], pattern) {
			return Fail("invalid-config", "branch patterns must be distinct valid glob patterns")
		}
	}
	if len(v.Env) > 128 {
		return Fail("invalid-config", "a Profile has at most 128 env entries")
	}
	for name, template := range v.Env {
		if !envName.MatchString(name) || reservedEnv(name) {
			return Fail("invalid-config", "Profile env names must be environment variable names outside the CTXFERRY_ namespace")
		}
		if len(template) > 4096 || !plainText(template, 4096) || strings.ContainsRune(template, '\n') {
			return Fail("invalid-template", "a Profile env template is a single line of at most 4096 bytes")
		}
		parts, err := parseTemplate(template)
		if err != nil {
			return err
		}
		// Scan only the literal text: a placeholder in a URL's password slot
		// is the intended way to compose a credentialed URL.
		var literal strings.Builder
		for _, p := range parts {
			literal.WriteString(p.literal)
		}
		if secretLike(literal.String()) {
			return Fail("secret-detected", "Profile env "+name+" looks like it contains a secret; use {{secret.<alias>}}")
		}
	}
	return nil
}

// Decode object members before a map can silently collapse duplicate keys.
func configurationFields(raw []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, Fail("invalid-config", "configuration requires a JSON object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, Fail("invalid-config", "malformed configuration object")
		}
		key := token.(string)
		if _, exists := fields[key]; exists {
			return nil, Fail("ambiguous-config", "multiple candidates for a configuration field")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, Fail("invalid-config", "malformed configuration value")
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, Fail("invalid-config", "malformed configuration object")
	}
	return fields, nil
}

func readConfiguration(row *sql.Row, local bool) (configuration, bool, error) {
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return configuration{Values: make(map[string]json.RawMessage)}, false, nil
		}
		return configuration{}, false, err
	}
	value, err := decodeConfiguration([]byte(raw), local)
	return value, true, err
}

func loadConfiguration(ctx context.Context, q rowQuerier, id string) (configuration, bool, error) {
	return readConfiguration(q.QueryRowContext(ctx, "SELECT payload FROM configurations WHERE id=?", id), false)
}

func loadLocalConfiguration(ctx context.Context, q rowQuerier, device string) (configuration, bool, error) {
	return readConfiguration(q.QueryRowContext(ctx, "SELECT payload FROM local_configurations WHERE device_id=?", device), true)
}

// configurationLocation is where configuration is resolved: the Project, this
// device, and the checkout and Git branch the caller is in, when any.
type configurationLocation struct {
	project   Project
	device    Device
	workspace string
	checkout  *checkoutLocation
	branch    string
}

func configLocation(ctx context.Context, db *sql.DB, selector, cwd string) (configurationLocation, error) {
	r, err := resolveProject(ctx, db, selector, cwd)
	if err != nil {
		return configurationLocation{}, err
	}
	return configurationAt(ctx, db, r, selector != "")
}

// configurationAt completes a location for a resolved Project. A missing
// checkout is not an error here; commands that need one require it.
func configurationAt(ctx context.Context, db projectReader, r Resolution, explicit bool) (configurationLocation, error) {
	loc := configurationLocation{project: *r.Project, device: r.Device}
	if err := db.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&loc.workspace); err != nil {
		return loc, err
	}
	if err := requireSubscription(ctx, db, loc.project.ID); err != nil {
		return loc, err
	}
	checkout, err := resolveCheckout(ctx, db, loc.project, r.Directory, explicit)
	if err == nil {
		loc.checkout = &checkout
		loc.branch = gitBranch(ctx, checkout.Root)
	} else if code := Classify(err).Code; code != "checkout-not-found" && code != "ambiguous-checkout" {
		return loc, err
	}
	return loc, nil
}

func requireCheckout(ctx context.Context, db projectReader, loc configurationLocation, cwd string, explicit bool) (checkoutLocation, error) {
	if loc.checkout != nil {
		return *loc.checkout, nil
	}
	return resolveCheckout(ctx, db, loc.project, cwd, explicit)
}

// ConfigOrigin says which scope and record supplied a value.
type ConfigOrigin struct {
	Scope     string `json:"scope"`
	ID        string `json:"id,omitempty"`
	Storage   string `json:"storage"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	Revision  string `json:"revision,omitempty"`
	// Value is set on an overridden origin: what that scope would supply.
	Value json.RawMessage `json:"value,omitempty"`
}

type EffectiveValue struct {
	Key    string          `json:"key"`
	Value  json.RawMessage `json:"value"`
	Origin ConfigOrigin    `json:"origin"`
	// Overridden lists lower scopes that also set the key (with --explain).
	Overridden []ConfigOrigin `json:"overridden,omitempty"`
}

type configLayer struct {
	origin ConfigOrigin
	value  configuration
}

// configurationLayers reads every configuration record that applies to the
// location, in increasing precedence. Tag layers are in tag order and share
// one precedence level.
func configurationLayers(ctx context.Context, q rowQuerier, loc configurationLocation, profile *SelectedProfile) ([]configLayer, error) {
	type ref struct {
		scope string
		id    string
	}
	refs := []ref{{scopeGlobal, configID(loc.workspace, Scope{"workspace", loc.workspace}, "")}}
	for _, tag := range loc.project.Tags {
		refs = append(refs, ref{scopeTag + ":" + tag, configID(loc.workspace, Scope{"tag", tag}, "")})
	}
	if loc.project.ID != "" {
		refs = append(refs, ref{scopeProject, configID(loc.workspace, Scope{"project", loc.project.ID}, "")})
	}
	if profile != nil {
		refs = append(refs, ref{scopeProfile + ":" + profile.Name, profile.ID})
	}
	var out []configLayer
	for _, r := range refs {
		if err := requireNoConflict(ctx, q, r.id); err != nil {
			return nil, err
		}
		v, found, err := loadConfiguration(ctx, q, r.id)
		if err != nil {
			return nil, err
		}
		if !found {
			if strings.HasPrefix(r.scope, scopeProfile) {
				return nil, Fail("profile-not-found", "Profile was not found in this Project")
			}
			continue
		}
		out = append(out, configLayer{ConfigOrigin{Scope: r.scope, ID: r.id, Storage: "shared", UpdatedAt: v.UpdatedAt, Revision: v.Revision}, v})
	}
	v, found, err := loadLocalConfiguration(ctx, q, loc.device.ID)
	if err != nil {
		return nil, err
	}
	if found {
		out = append(out, configLayer{ConfigOrigin{Scope: scopeLocal, ID: loc.device.ID, Storage: "local-only", UpdatedAt: v.UpdatedAt, Revision: v.Revision}, v})
	}
	return out, nil
}

// effectiveValues merges layers. Two tags that set a key differently, with
// nothing above them deciding, make the key ambiguous.
func effectiveValues(layers []configLayer, explain bool) (map[string]EffectiveValue, error) {
	out := map[string]EffectiveValue{}
	tagValues := map[string]EffectiveValue{}
	ambiguous := map[string][]string{}
	for _, layer := range layers {
		tag := strings.HasPrefix(layer.origin.Scope, scopeTag+":")
		keys := make([]string, 0, len(layer.value.Values))
		for key := range layer.value.Values {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			raw := layer.value.Values[key]
			if strings.HasPrefix(key, "provider.") {
				continue
			}
			value := EffectiveValue{Key: key, Value: raw, Origin: layer.origin}
			if previous, ok := out[key]; ok {
				if explain {
					origin := previous.Origin
					origin.Value = previous.Value
					value.Overridden = append(slices.Clone(previous.Overridden), origin)
				}
				if tag {
					if other, ok := tagValues[key]; ok && !jsonEqual(other.Value, raw) {
						ambiguous[key] = append(ambiguous[key], other.Origin.Scope, layer.origin.Scope)
					}
				}
			}
			if tag {
				tagValues[key] = value
			} else {
				delete(ambiguous, key)
			}
			out[key] = value
		}
	}
	if len(ambiguous) > 0 {
		keys := make([]string, 0, len(ambiguous))
		for key := range ambiguous {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		return out, &Error{Code: "ambiguous-config", Message: "Project tags set " + strings.Join(keys, ", ") +
			" differently; set the key at project, profile or local scope", Details: ambiguous}
	}
	return out, nil
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	p, _ := json.Marshal(x)
	q, _ := json.Marshal(y)
	return bytes.Equal(p, q)
}

// ConfigurationExplanation is config explain: the effective configuration
// for the current Project, checkout and Profile.
type ConfigurationExplanation struct {
	Project  Project           `json:"project"`
	DeviceID string            `json:"deviceId"`
	Checkout *checkoutLocation `json:"checkout"`
	Profile  *SelectedProfile  `json:"profile"`
	Values   []EffectiveValue  `json:"values"`
}

func (a App) ExplainConfiguration(ctx context.Context, selector, cwd, profile string, explain bool) (ConfigurationExplanation, error) {
	out := ConfigurationExplanation{Values: []EffectiveValue{}}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	loc, err := configLocation(ctx, db, selector, cwd)
	if err != nil {
		return out, err
	}
	return explainConfigurationAt(ctx, db, loc, profile, explain)
}

func explainConfigurationAt(ctx context.Context, db *sql.DB, loc configurationLocation, profile string, explain bool) (ConfigurationExplanation, error) {
	out := ConfigurationExplanation{Project: loc.project, DeviceID: loc.device.ID, Checkout: loc.checkout, Values: []EffectiveValue{}}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if out.Profile, err = resolveProfile(ctx, tx, loc, profile); err != nil {
		return out, err
	}
	layers, err := configurationLayers(ctx, tx, loc, out.Profile)
	if err != nil {
		return out, err
	}
	values, err := effectiveValues(layers, explain)
	for _, v := range values {
		out.Values = append(out.Values, v)
	}
	slices.SortFunc(out.Values, func(a, b EffectiveValue) int { return strings.Compare(a.Key, b.Key) })
	return out, err
}

// ConfigurationChange sets (Value non-nil) or unsets one key in one scope.
type ConfigurationChange struct {
	Scope ConfigScope
	Key   string
	Value json.RawMessage
	// Guarded refuses the change with revision-conflict unless the scope
	// still holds Expected for the key (nil: the key is unset there), as a
	// reviewed change was read.
	Guarded  bool
	Expected json.RawMessage
}

func (change ConfigurationChange) check(v configuration) error {
	if !change.Guarded {
		return nil
	}
	current, ok := v.Values[change.Key]
	if ok != (change.Expected != nil) || ok && !jsonEqual(current, change.Expected) {
		return Fail("revision-conflict", "the configuration changed after it was reviewed; read it again")
	}
	return nil
}

type ConfigurationReceipt struct {
	Scope   string `json:"scope"`
	Storage string `json:"storage"`
	ID      string `json:"id,omitempty"`
	Key     string `json:"key"`
	Changed bool   `json:"changed"`
}

func (a App) ChangeConfiguration(ctx context.Context, selector, cwd string, change ConfigurationChange) (ConfigurationReceipt, error) {
	out := ConfigurationReceipt{Scope: change.Scope.String(), Key: change.Key, Storage: "shared"}
	if err := configKey(change.Key, change.Scope.Kind); err != nil {
		return out, err
	}
	if change.Value != nil {
		if err := configValue(change.Key, change.Value); err != nil {
			return out, err
		}
	}
	local := change.Scope.Kind == scopeLocal
	if local {
		out.Storage = "local-only"
	} else {
		release, err := a.syncOwner(ctx)
		if err != nil {
			return out, err
		}
		defer release()
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	var projectID string
	if change.Scope.Kind == scopeProject || change.Scope.Kind == scopeProfile {
		loc, err := configLocation(ctx, db, selector, cwd)
		if err != nil {
			return out, err
		}
		projectID = loc.project.ID
	}
	apply := func(v *configuration) bool {
		if change.Value == nil {
			if _, ok := v.Values[change.Key]; !ok {
				return false
			}
			delete(v.Values, change.Key)
		} else {
			var compact bytes.Buffer
			_ = json.Compact(&compact, change.Value)
			if bytes.Equal(v.Values[change.Key], compact.Bytes()) {
				return false
			}
			v.Values[change.Key] = compact.Bytes()
		}
		v.UpdatedAt, v.Revision = now(), uuid.NewString()
		return true
	}
	if local {
		err = store.Write(ctx, db, func(c *sql.Conn) error {
			device, err := readDevice(ctx, c)
			if err != nil {
				return err
			}
			out.ID = device.ID
			v, _, err := loadLocalConfiguration(ctx, c, device.ID)
			if err != nil {
				return err
			}
			if err := change.check(v); err != nil {
				return err
			}
			if !apply(&v) {
				return nil
			}
			out.Changed = true
			if err := checkRecordSize(v); err != nil {
				return err
			}
			raw, _ := json.Marshal(v)
			_, err = c.ExecContext(ctx, `INSERT INTO local_configurations VALUES(?,?) ON CONFLICT(device_id) DO UPDATE SET payload=excluded.payload`, device.ID, string(raw))
			return err
		})
		return out, err
	}
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		var workspace string
		if err := c.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
			return false, err
		}
		var scope Scope
		profile := ""
		switch change.Scope.Kind {
		case scopeGlobal:
			scope = Scope{"workspace", workspace}
		case scopeTag:
			scope = Scope{"tag", change.Scope.Name}
		case scopeProject:
			scope = Scope{"project", projectID}
		case scopeProfile:
			scope, profile = Scope{"project", projectID}, change.Scope.Name
		}
		out.ID = configID(workspace, scope, profile)
		if err := requireNoConflict(ctx, c, out.ID); err != nil {
			return false, err
		}
		v, exists, err := loadConfiguration(ctx, c, out.ID)
		if err != nil {
			return false, err
		}
		if profile != "" && !exists {
			return false, Fail("profile-not-found", "create the Profile with ctxferry profile create "+profile+" first")
		}
		if err := change.check(v); err != nil {
			return false, err
		}
		if !exists && change.Value == nil {
			return false, nil
		}
		v.Profile = profile
		if scope.Kind == "tag" {
			v.Tag = scope.ID
		}
		if !apply(&v) {
			return false, nil
		}
		if err := checkRecordSize(v); err != nil {
			return false, err
		}
		out.Changed = true
		return true, saveConfiguration(ctx, c, out.ID, scope, v)
	})
	return out, err
}

func checkRecordSize(v configuration) error {
	raw, _ := json.Marshal(v)
	if len(raw) > configRecordLimit {
		return Fail("size-limit", "a configuration record is at most 64 KiB")
	}
	return nil
}

func saveConfiguration(ctx context.Context, c *sql.Conn, id string, scope Scope, v configuration) error {
	if v.Values == nil {
		v.Values = map[string]json.RawMessage{}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, `INSERT INTO configurations VALUES(?,?,?)
		ON CONFLICT(id) DO UPDATE SET payload=excluded.payload`, id, scopeProjectID(scope), string(raw))
	return err
}
