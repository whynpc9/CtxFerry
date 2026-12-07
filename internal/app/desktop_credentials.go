package app

import (
	"context"
	"maps"
	"net/url"
	"slices"

	"github.com/whynpc9/CtxFerry/internal/provider"
)

// DesktopSecrets is one Project's credential view: its SecretBindings, the
// Resources they may attach to, the named providers and the Project whose env
// and variants reference them. Reading it consults no provider or secure
// storage.
type DesktopSecrets struct {
	Bindings  []SecretBinding
	Resources []Resource
	Providers []ProviderEntry
	Project   Project
	// Endpoints is each Resource's effective endpoint on this device, by name.
	Endpoints map[string]ResourceEndpoint
}

// BindingUsers names where a Project's env references a binding: "Project
// env" and "variant <name>".
func BindingUsers(p Project, b SecretBinding) []string {
	uses := func(env map[string]string) bool {
		_, secrets := envReferences(env)
		return slices.Contains(secrets, b.Ref())
	}
	var out []string
	if uses(p.Env) {
		out = append(out, "Project env")
	}
	for _, name := range slices.Sorted(maps.Keys(p.Variants)) {
		if uses(p.Variants[name].Env) {
			out = append(out, "variant "+name)
		}
	}
	return out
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
	out.Endpoints = map[string]ResourceEndpoint{}
	for _, r := range out.Resources {
		v, err := viewResource(ctx, db, device.ID, out.Resources, r)
		if err != nil {
			return out, err
		}
		out.Endpoints[r.Identity] = v.endpoint
	}
	out.Project = p
	providers, err := readProviders(ctx, db)
	if err != nil {
		return out, err
	}
	for _, np := range providers {
		out.Providers = append(out.Providers, ProviderEntry{np.Name, np.NamedProvider})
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
