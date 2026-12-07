package app

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// EnvImport is secret import-env: each selected field of an env file becomes
// a provider entry (key = field name under the --from location) and a
// SecretBinding whose alias is the field name as a slug.
type EnvImport struct {
	From           string
	Resource       string
	Fields         []string
	Recover        []string
	ConfirmEachRun bool
	// SetEnv also maps each field in Project.env, or in Variant's env.
	SetEnv   bool
	Variant  string
	ScanOnly bool
}

type EnvImportItem struct {
	Field     string        `json:"field"`
	Binding   SecretBinding `json:"binding"`
	Recovered bool          `json:"recovered,omitempty"`
}

type EnvImportReceipt struct {
	Fields  []string        `json:"fields"`
	Imports []EnvImportItem `json:"imports"`
	Variant string          `json:"variant,omitempty"`
}

func (a App) ImportEnv(ctx context.Context, selector, cwd, path string, in EnvImport) (EnvImportReceipt, error) {
	out := EnvImportReceipt{Fields: []string{}, Imports: []EnvImportItem{}}
	file, err := readEnvFile(path)
	if err != nil {
		return out, err
	}
	defer clear(file.body)
	out.Fields = file.names
	if in.ScanOnly {
		return out, nil
	}
	if in.From == "" || strings.Contains(in.From, "#") {
		return out, Fail("usage", "import-env requires --from <provider-uri> without a #key; each field name becomes the key")
	}
	fields := in.Fields
	if len(fields) == 0 {
		fields = file.names
	}
	for _, field := range append(slices.Clone(fields), in.Recover...) {
		if _, ok := file.values[field]; !ok {
			return out, Fail("env-field-missing", "the field "+field+" is absent from the env file")
		}
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	loc, err := locateProject(ctx, db, selector, cwd)
	if err != nil {
		db.Close()
		return out, err
	}
	providers, err := namedProviders(ctx, db)
	db.Close()
	if err != nil {
		return out, err
	}
	type item struct {
		field   string
		alias   string
		locator provider.Locator
		recover bool
	}
	var items []item
	var profile provider.Profile
	aliases := map[string]string{}
	for _, field := range fields {
		p, locator, err := parseSecretSource(in.From+"#"+field, providers)
		if err != nil {
			return out, err
		}
		profile = p
		alias := envAlias(field)
		if other, ok := aliases[alias]; ok {
			// Checked before any provider entry is created.
			return out, &Error{Code: "usage", Message: "fields " + other + " and " + field + " would share the alias " + alias + "; import them separately with --field and bind one under another alias",
				Details: map[string]any{"alias": alias, "fields": []string{other, field}}}
		}
		aliases[alias] = field
		items = append(items, item{field, alias, locator, slices.Contains(in.Recover, field)})
	}
	adapter, methods, err := a.providerAdapter(profile)
	if err != nil {
		return out, err
	}
	importer, ok := adapter.(provider.Importer)
	if !ok || !slices.ContainsFunc(methods, func(m provider.MethodCapabilities) bool { return m.Method == profile.Method && m.CreateImport }) {
		return out, Fail("import-unsupported", "the provider method does not support create-only import")
	}
	var created []string
	for _, it := range items {
		if err := a.transferEnvValue(ctx, loc, adapter, importer, profile, it.locator, it.recover, file.values[it.field]); err != nil {
			return out, partialEnvImport(err, it.field, created)
		}
		if !it.recover {
			created = append(created, it.field)
		}
	}
	env := map[string]string{}
	for _, it := range items {
		result, err := a.BindSecret(ctx, selector, cwd, SecretBindInput{Alias: it.alias, From: in.From + "#" + it.field,
			Resource: in.Resource, ConfirmEachRun: in.ConfirmEachRun, Purpose: "Imported from " + it.field})
		if err != nil {
			return out, partialEnvImport(err, it.field, created)
		}
		out.Imports = append(out.Imports, EnvImportItem{Field: it.field, Binding: result.Binding, Recovered: it.recover})
		env[it.field] = "{{secret." + result.Binding.Ref() + "}}"
	}
	if in.SetEnv && len(env) > 0 {
		if _, err := a.ChangeEnv(ctx, selector, cwd, EnvChange{Variant: in.Variant, Set: env}); err != nil {
			return out, err
		}
		out.Variant = in.Variant
	}
	return out, nil
}

// envAlias is the binding alias for an env field: the lowercased name when
// that is a valid alias, so A_B and A__B stay distinct.
func envAlias(field string) string {
	if alias := strings.ToLower(field); resourceName.MatchString(alias) {
		return alias
	}
	return legacySlug(field)
}

// partialEnvImport names the field that failed and the fields whose provider
// entries an earlier step already created, so they are bound with --recover.
func partialEnvImport(err error, field string, created []string) error {
	failure := *Classify(err)
	details := map[string]any{"field": field}
	if len(created) > 0 {
		details["created"] = created
		failure.Message += "; provider entries were already created for " + strings.Join(created, ", ") +
			": run again with --recover <field> for each"
	}
	failure.Details = details
	return &failure
}

func (a App) transferEnvValue(ctx context.Context, loc projectLocation, adapter provider.Adapter, importer provider.Importer,
	profile provider.Profile, locator provider.Locator, recover bool, value []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	key := provider.SessionKey{WorkspaceID: loc.workspace, DeviceID: loc.device.ID, Profile: profile}
	session, err := a.loadProviderSession(ctx, key)
	defer clear(session)
	if err != nil || len(session) == 0 {
		return Fail("authentication-required", "sign in with ctxferry provider login "+profile.Name)
	}
	if recover {
		existing, err := adapter.Resolve(ctx, profile, session, locator)
		defer clear(existing)
		switch {
		case errors.Is(err, provider.ErrAuthenticationRequired):
			return Fail("authentication-required", "sign in with ctxferry provider login "+profile.Name)
		case err != nil:
			return Fail("env-recovery-unavailable", "could not read the exact provider entry; check its availability and read permission")
		case !bytes.Equal(value, existing):
			return Fail("env-recovery-mismatch", "provider entry differs from the source field")
		}
		return nil
	}
	err = importer.Import(ctx, profile, session, locator, value)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, provider.ErrAuthenticationRequired):
		return Fail("authentication-required", "sign in with ctxferry provider login "+profile.Name)
	case errors.Is(err, provider.ErrImportCollision):
		return Fail("env-provider-collision", "provider entry already exists; choose another location or pass --recover to verify it against the source field")
	case errors.Is(err, provider.ErrImportPending):
		return Fail("env-provider-approval-pending", "provider approval is pending; after approval use --recover to verify and bind the entry")
	case errors.Is(err, provider.ErrImportRejected):
		return Fail("env-provider-rejected", "provider rejected creation; check permissions, target and the provider's value restrictions")
	default:
		return Fail("env-provider-outcome-unknown", "provider creation could not be confirmed; verify the target with --recover before retrying")
	}
}
