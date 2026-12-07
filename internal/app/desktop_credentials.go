package app

import (
	"context"
	"net/url"

	"github.com/whynpc9/CtxFerry/internal/provider"
)

// DesktopSecrets is one Project's credential view: its SecretBindings, the
// Resources they may attach to, the named providers and the Profiles whose
// env references them. Reading it consults no provider or secure storage.
type DesktopSecrets struct {
	Bindings  []SecretBinding
	Resources []Resource
	Providers []ProviderEntry
	Profiles  []Profile
	// Routes is each Resource's route on this device, by name.
	Routes map[string]ResourceRoute
}

func (a App) DesktopSecrets(ctx context.Context, project string) (DesktopSecrets, error) {
	var out DesktopSecrets
	db, p, err := a.openProjectReadOnly(ctx, project)
	if err != nil {
		return out, err
	}
	defer db.Close()
	list, err := listProjectSecrets(ctx, db, p)
	if err != nil {
		return out, err
	}
	out.Bindings = list.Bindings
	if out.Resources, err = projectResources(ctx, db, p.ID); err != nil {
		return out, err
	}
	device, err := readDevice(ctx, db)
	if err != nil {
		return out, err
	}
	out.Routes = map[string]ResourceRoute{}
	tags := currentDeviceTags(device)
	for _, r := range out.Resources {
		v, err := viewResource(ctx, db, device.ID, tags, out.Resources, r)
		if err != nil {
			return out, err
		}
		out.Routes[r.Identity] = v.route
	}
	var workspace string
	if err := db.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		return out, err
	}
	if out.Profiles, err = projectProfiles(ctx, db, workspace, p.ID); err != nil {
		return out, err
	}
	providers, err := namedProviders(ctx, db)
	if err != nil {
		return out, err
	}
	for name, np := range providers {
		out.Providers = append(out.Providers, ProviderEntry{name, np})
	}
	return out, nil
}

// SecretManagementURL is the provider's management page for a binding.
func (a App) SecretManagementURL(ctx context.Context, b SecretBinding) (string, error) {
	manager, ok := a.Providers.Adapters[b.ProviderProfile.Provider].(provider.EntryManager)
	if !ok {
		return "", Fail("provider-link-unavailable", "this provider does not supply a management link")
	}
	target, err := manager.ManagementURL(ctx, b.ProviderProfile, b.Locator)
	parsed, parseErr := url.Parse(target)
	if err != nil || parseErr != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return "", Fail("provider-link-unavailable", "the provider management link could not be verified")
	}
	return target, nil
}
