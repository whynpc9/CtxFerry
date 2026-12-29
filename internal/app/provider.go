package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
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

func providerFailure(err error, message string) *Error {
	var unreachable *provider.ErrProviderUnreachable
	if errors.As(err, &unreachable) {
		return &Error{Code: "secret-unavailable", Message: message + " (" + unreachable.Error() + "; retrying may succeed)",
			Details: map[string]any{"cause": unreachable.Cause, "attempts": unreachable.Attempts, "retryable": true}}
	}
	return &Error{Code: "secret-unavailable", Message: message + "; check the provider configuration and access permissions"}
}

func providerAuthentication(ctx context.Context, adapter provider.Adapter, p provider.Profile, session []byte) (provider.Authentication, error) {
	auth, err := adapter.Authentication(ctx, p, session)
	if errors.Is(err, provider.ErrAuthenticationRequired) {
		return provider.Authentication{State: provider.SignedOut}, nil
	}
	if err != nil {
		return provider.Authentication{}, providerFailure(err, "could not verify the session with "+p.Provider)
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

// NamedProvider is one configured vault connection. Its non-secret settings
// are a workspace-scoped provider record (ADR 0003); sessions stay on the
// device.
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

// providerRecord is the published payload of a provider record.
type providerRecord struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	NamedProvider
}

// providerID is deterministic, so two devices adding one name write one record.
func providerID(workspace, name string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("ctxferry/provider/"+workspace+"/"+name)).String()
}

func validateNamedProvider(name string, p NamedProvider) error {
	if !resourceName.MatchString(name) || !resourceToken.MatchString(p.Provider) || !resourceToken.MatchString(p.Method) ||
		p.ProjectID != "" && !fieldText(p.ProjectID) || p.Environment != "" && !fieldText(p.Environment) || (p.ProjectID == "") != (p.Environment == "") {
		return Fail("invalid-provider", "a provider needs a lowercase name, a provider type, a method, and either both or neither of --backend-project and --environment")
	}
	return nil
}

func validProviderRecord(workspace, id string, p providerRecord) bool {
	return p.ID == id && id == providerID(workspace, p.Name) && validateNamedProvider(p.Name, p.NamedProvider) == nil
}

func saveProvider(ctx context.Context, c *sql.Conn, p providerRecord) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, `INSERT INTO providers VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,payload=excluded.payload`, p.ID, p.Name, string(raw))
	return err
}

func readProviders(ctx context.Context, q projectReader) ([]providerRecord, error) {
	rows, err := q.QueryContext(ctx, "SELECT id,payload FROM providers WHERE "+live("providers.id")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []providerRecord{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var p providerRecord
		if err := strictJSON([]byte(raw), &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// namedProviders reads every named provider by name.
func namedProviders(ctx context.Context, q projectReader) (map[string]NamedProvider, error) {
	list, err := readProviders(ctx, q)
	if err != nil {
		return nil, err
	}
	out := map[string]NamedProvider{}
	for _, p := range list {
		out[p.Name] = p.NamedProvider
	}
	return out, nil
}

// AddProvider creates or updates a named provider in the workspace.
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
	release, err := a.syncOwner(ctx)
	if err != nil {
		return out, err
	}
	defer release()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		var workspace string
		if err := c.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
			return false, err
		}
		record := providerRecord{ID: providerID(workspace, name), Name: name, NamedProvider: p}
		if err := requireNoConflict(ctx, c, record.ID); err != nil {
			return false, err
		}
		// The ID derives from the name, so a provider deleted by a workspace
		// restore keeps its tombstone; a new row would stay hidden behind it.
		var deleted bool
		if err := c.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sync_tombstones WHERE id=?)", record.ID).Scan(&deleted); err != nil {
			return false, err
		}
		if deleted {
			return false, Fail("provider-deleted", "provider "+name+" was deleted from this Workspace, for example by a workspace restore, and its name cannot be reused; add it under another name")
		}
		var current string
		err := c.QueryRowContext(ctx, "SELECT payload FROM providers WHERE id=?", record.ID).Scan(&current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		raw, _ := json.Marshal(record)
		if current == string(raw) {
			return false, nil
		}
		return true, saveProvider(ctx, c, record)
	})
	return out, err
}

func (a App) ListProviders(ctx context.Context) (ProviderList, error) {
	out := ProviderList{Providers: []ProviderEntry{}}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	providers, err := readProviders(ctx, db)
	for _, p := range providers {
		out.Providers = append(out.Providers, ProviderEntry{p.Name, p.NamedProvider})
	}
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
