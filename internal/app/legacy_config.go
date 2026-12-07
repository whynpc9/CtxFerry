package app

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The configuration engine of ADR 0002, kept only for migrations: v15 still
// creates these records from earlier catalogs, and v16 converts them.

// configV15 is a configuration record of schema v15 (ADR 0002), which ADR
// 0003 retired. Migrations read it: the global, a tag, the Project
// or a Profile record (Profile set), or this device's local overrides.
type configV15 struct {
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

var preferenceKey = regexp.MustCompile(`^(workflow|agent)\.[A-Za-z0-9][A-Za-z0-9_.-]{0,126}$`)

func configID(workspace string, scope Scope, profile string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("ctxferry/configuration/"+workspace+"/"+scope.Kind+"/"+scope.ID+"/"+profile)).String()
}

// configKey validates a configuration key for a scope.
func configKeyV15(key string, scope string) error {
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
		if scope != "global" {
			return Fail("invalid-config", "named providers are global configuration; use ctxferry provider add")
		}
		return nil
	}
	return Fail("unknown-config-field", "configuration keys are workflow.*, agent.* or env.*")
}

// configValue validates one value for its key.
func configValueV15(key string, raw json.RawMessage) error {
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

func decodeConfigV15(raw []byte, local bool) (configV15, error) {
	var v configV15
	fields, err := objectFields(raw)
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
	if v.Values, err = objectFields(fields["values"]); err != nil {
		return v, err
	}
	for _, key := range legacyConfigValues {
		delete(v.Values, key)
	}
	if !validUUID(v.Revision) || (fields["profile"] != nil && (local || !variantName(v.Profile))) ||
		(fields["tag"] != nil && (local || v.Profile != "" || !tagToken.MatchString(v.Tag))) {
		return v, Fail("invalid-config", "invalid configuration record")
	}
	if _, err := time.Parse(time.RFC3339Nano, v.UpdatedAt); err != nil {
		return v, Fail("invalid-config", "invalid configuration timestamp")
	}
	if (v.BranchPatterns != nil || v.Env != nil) && v.Profile == "" {
		return v, Fail("invalid-config", "branch patterns and env templates belong to a Profile")
	}
	if err := validateProfileV15(v); err != nil {
		return v, err
	}
	// Which shared scope may hold provider.* is checked with the record scope.
	scope := "global"
	if local {
		scope = "local"
	}
	for key, value := range v.Values {
		if err := configKeyV15(key, scope); err != nil {
			return v, err
		}
		if err := configValueV15(key, value); err != nil {
			return v, err
		}
	}
	return v, nil
}

func validateProfileV15(v configV15) error {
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

func checkConfigSizeV15(v configV15) error {
	raw, _ := json.Marshal(v)
	if len(raw) > configRecordLimit {
		return Fail("size-limit", "a configuration record is at most 64 KiB")
	}
	return nil
}
