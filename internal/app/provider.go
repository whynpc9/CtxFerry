package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

type ProviderLoginResult struct {
	Profile        provider.Profile              `json:"profile"`
	Authentication provider.Authentication       `json:"authentication"`
	Capabilities   []provider.MethodCapabilities `json:"capabilities"`
}

func (a App) providerAdapter(p provider.Profile) (provider.Adapter, []provider.MethodCapabilities, error) {
	adapter := a.Providers.Adapters[p.Provider]
	if adapter == nil {
		return nil, nil, Fail("provider-unsupported", "no adapter is configured for the selected provider")
	}
	capabilities := adapter.Capabilities()
	seen := map[string]bool{}
	for _, method := range capabilities {
		if !resourceToken.MatchString(method.Method) || seen[method.Method] {
			return nil, nil, Fail("provider-unsupported", "provider did not report distinct authentication methods")
		}
		seen[method.Method] = true
	}
	if !seen[p.Method] {
		return nil, capabilities, Fail("provider-unsupported", "provider does not support the selected authentication method")
	}
	return adapter, capabilities, nil
}

func (a App) secureCredentials(ctx context.Context) (provider.CredentialStore, error) {
	credentials := a.Providers.Credentials
	if credentials == nil || credentials.Available(ctx) != nil {
		return nil, Fail("credential-storage-unavailable", "secure device credential storage is unavailable")
	}
	return credentials, nil
}

// loadProviderSession loads the exact device profile's runtime or stored session.
func (a App) loadProviderSession(ctx context.Context, key provider.SessionKey) ([]byte, error) {
	if a.Providers.InjectedSession != nil {
		if session := a.Providers.InjectedSession(key); len(session) != 0 {
			return session, nil
		}
	}
	credentials, err := a.secureCredentials(ctx)
	if err != nil {
		return nil, Fail("authentication-required", "secure device credential storage is unavailable")
	}
	session, err := credentials.Load(ctx, key)
	if err != nil {
		clear(session)
		if !errors.Is(err, provider.ErrNoSession) {
			return nil, Fail("authentication-required", "could not read the secure device session")
		}
		return nil, err
	}
	return session, nil
}

func providerAuthentication(ctx context.Context, adapter provider.Adapter, p provider.Profile, session []byte) (provider.Authentication, error) {
	auth, err := adapter.Authentication(ctx, p, session)
	if errors.Is(err, provider.ErrAuthenticationRequired) {
		return provider.Authentication{State: provider.SignedOut}, nil
	}
	if err != nil {
		return provider.Authentication{}, Fail("secret-unavailable", "provider authentication state could not be checked")
	}
	switch auth.State {
	case provider.Authenticated:
		if auth.ExpiresAt != nil && !auth.ExpiresAt.After(time.Now()) {
			auth.State = provider.Expired
		}
	case provider.SignedOut, provider.Locked, provider.Expired:
	default:
		return provider.Authentication{}, Fail("secret-unavailable", "provider returned an unknown authentication state")
	}
	if auth.ExpiresAt != nil {
		stamp := auth.ExpiresAt.UTC()
		if stamp.Year() < 1 || stamp.Year() > 9999 {
			return provider.Authentication{}, Fail("secret-unavailable", "provider returned an invalid session expiry")
		}
		auth.ExpiresAt = &stamp
	}
	return auth, nil
}

func sessionAuthentication(ctx context.Context, adapter provider.Adapter, p provider.Profile, session []byte, loadErr error) (provider.Authentication, error) {
	auth, err := providerAuthentication(ctx, adapter, p, session)
	if loadErr != nil && !errors.Is(loadErr, provider.ErrNoSession) && auth.LoggedIn == nil {
		return auth, loadErr
	}
	if err == nil && len(session) == 0 && auth.State == provider.Authenticated {
		return provider.Authentication{}, Fail("authentication-required", "log in to the provider on this device")
	}
	return auth, err
}

func authenticationFailure(auth provider.Authentication) *Error {
	message := "provider session requires login or unlock"
	if auth.LoggedIn != nil && *auth.LoggedIn {
		message = "unlock the provider on this device and supply a current session. Headless hosts need an externally provisioned unlock session"
	} else if auth.State == provider.SignedOut {
		message = "log in to the provider on this device"
	}
	return &Error{Code: "authentication-required", Message: message}
}

func providerLoginAuthenticationFailure(out ProviderLoginResult) error {
	failure := authenticationFailure(out.Authentication)
	if out.Authentication.LoggedIn != nil {
		failure.Details = out
	}
	return failure
}

func (a App) LoginProvider(ctx context.Context, p provider.Profile) (ProviderLoginResult, error) {
	out := ProviderLoginResult{Profile: p}
	if !validProviderProfile(p) {
		return out, Fail("usage", "specify a provider, profile and authentication method")
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	key := provider.SessionKey{Profile: p}
	if err := db.QueryRowContext(ctx, "SELECT workspace.id, device.id FROM workspace CROSS JOIN device").Scan(&key.WorkspaceID, &key.DeviceID); err != nil {
		return out, err
	}
	return a.loginProvider(ctx, key)
}

func (a App) loginProvider(ctx context.Context, key provider.SessionKey) (ProviderLoginResult, error) {
	p := key.Profile
	out := ProviderLoginResult{Profile: p}
	credentials, err := a.secureCredentials(ctx)
	if err != nil {
		return out, err
	}
	adapter, capabilities, err := a.providerAdapter(p)
	if err != nil {
		return out, err
	}
	out.Capabilities = capabilities
	session, err := adapter.Login(ctx, p)
	defer clear(session)
	if errors.Is(err, provider.ErrNoSession) {
		out.Authentication, err = providerAuthentication(ctx, adapter, p, nil)
		if err != nil {
			return out, err
		}
		return out, providerLoginAuthenticationFailure(out)
	}
	if err != nil || len(session) == 0 {
		return out, Fail("authentication-required", "provider login did not establish a session")
	}
	out.Authentication, err = providerAuthentication(ctx, adapter, key.Profile, session)
	if err != nil {
		return out, err
	}
	if out.Authentication.State != provider.Authenticated {
		return out, providerLoginAuthenticationFailure(out)
	}
	if credentials.Save(ctx, key, session) != nil {
		return out, Fail("credential-storage-unavailable", "could not save the session in secure device credential storage")
	}
	return out, nil
}

// NamedProvider is one configured vault connection. Its non-secret defaults
// are global configuration (provider.<name>); sessions stay on the device.
type NamedProvider struct {
	Provider    string `json:"provider"`
	Method      string `json:"method"`
	ProjectID   string `json:"projectId,omitempty"`
	Environment string `json:"environment,omitempty"`
}

type ProviderEntry struct {
	Name string `json:"name"`
	NamedProvider
}

type ProviderList struct {
	Providers []ProviderEntry `json:"providers"`
}

func validateNamedProvider(name string, p NamedProvider) error {
	if !resourceName.MatchString(name) || !resourceToken.MatchString(p.Provider) || !resourceToken.MatchString(p.Method) ||
		p.ProjectID != "" && !fieldText(p.ProjectID) || p.Environment != "" && !fieldText(p.Environment) || (p.ProjectID == "") != (p.Environment == "") {
		return Fail("invalid-provider", "a provider needs a lowercase name, a provider type, a method, and either both or neither of --backend-project and --environment")
	}
	return nil
}

// namedProviders reads every provider.<name> from global configuration.
func namedProviders(ctx context.Context, q rowQuerier) (map[string]NamedProvider, error) {
	var workspace string
	if err := q.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		return nil, err
	}
	v, _, err := loadConfiguration(ctx, q, configID(workspace, Scope{"workspace", workspace}, ""))
	if err != nil {
		return nil, err
	}
	out := map[string]NamedProvider{}
	for key, raw := range v.Values {
		name, ok := strings.CutPrefix(key, "provider.")
		if !ok {
			continue
		}
		var p NamedProvider
		if err := strictJSON(raw, &p); err != nil {
			return nil, err
		}
		out[name] = p
	}
	return out, nil
}

func (a App) AddProvider(ctx context.Context, name string, p NamedProvider) (ProviderEntry, error) {
	out := ProviderEntry{Name: name, NamedProvider: p}
	if err := validateNamedProvider(name, p); err != nil {
		return out, err
	}
	if a.Providers.Adapters != nil {
		if _, _, err := a.providerAdapter(provider.Profile{Provider: p.Provider, Name: name, Method: p.Method}); err != nil {
			return out, err
		}
	}
	raw, _ := json.Marshal(p)
	_, err := a.ChangeConfiguration(ctx, "", "", ConfigurationChange{Scope: ConfigScope{Kind: scopeGlobal}, Key: "provider." + name, Value: raw})
	return out, err
}

func (a App) ListProviders(ctx context.Context) (ProviderList, error) {
	out := ProviderList{Providers: []ProviderEntry{}}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	providers, err := namedProviders(ctx, db)
	for name, p := range providers {
		out.Providers = append(out.Providers, ProviderEntry{name, p})
	}
	slices.SortFunc(out.Providers, func(a, b ProviderEntry) int { return strings.Compare(a.Name, b.Name) })
	return out, err
}

// LoginNamedProvider establishes this device's session for a named provider.
func (a App) LoginNamedProvider(ctx context.Context, name string) (ProviderLoginResult, error) {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return ProviderLoginResult{}, err
	}
	providers, err := namedProviders(ctx, db)
	db.Close()
	if err != nil {
		return ProviderLoginResult{}, err
	}
	p, ok := providers[name]
	if !ok {
		return ProviderLoginResult{}, &Error{Code: "provider-not-found", Message: "no provider named " + name + "; add it with ctxferry provider add " + name}
	}
	return a.LoginProvider(ctx, provider.Profile{Provider: p.Provider, Name: name, Method: p.Method})
}
