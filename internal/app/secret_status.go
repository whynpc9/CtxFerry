package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// SecretStatus is the readiness of one SecretBinding on this device. It never
// contains the value.
type SecretStatus struct {
	Ref              string                        `json:"ref"`
	Binding          *SecretBinding                `json:"binding"`
	RouteStatus      string                        `json:"routeStatus,omitempty"`
	Authenticated    *bool                         `json:"authenticated"`
	EntryRetrievable *bool                         `json:"entryRetrievable"`
	Authentication   *provider.Authentication      `json:"authentication"`
	Capabilities     []provider.MethodCapabilities `json:"capabilities"`
	Error            *Error                        `json:"error,omitempty"`
}

type SecretStatusReport struct {
	Project  Project          `json:"project"`
	Profile  *SelectedProfile `json:"profile"`
	DeviceID string           `json:"deviceId"`
	Secrets  []SecretStatus   `json:"secrets"`
	Ready    bool             `json:"ready"`
}

// StatusSecret checks one binding (alias or resource:alias), or every binding
// the effective Profile's env references.
func (a App) StatusSecret(ctx context.Context, selector, cwd, profile, ref string) (SecretStatusReport, error) {
	out := SecretStatusReport{Secrets: []SecretStatus{}}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	loc, err := configLocation(ctx, db, selector, cwd)
	if err != nil {
		db.Close()
		return out, err
	}
	out.Project, out.DeviceID = loc.project, loc.device.ID
	statuses, err := readSecretStatuses(ctx, db, loc, profile, ref, &out)
	db.Close()
	if err != nil {
		return out, err
	}
	out.Ready = true
	for _, s := range statuses {
		if s.Error == nil {
			key := provider.SessionKey{WorkspaceID: loc.workspace, DeviceID: loc.device.ID, Profile: s.Binding.ProviderProfile}
			if err := a.checkSecretAvailability(ctx, key, &s); err != nil {
				s.Error = Classify(err)
			}
		}
		out.Ready = out.Ready && s.Error == nil
		out.Secrets = append(out.Secrets, s)
	}
	if ref != "" && len(out.Secrets) == 1 && out.Secrets[0].Error != nil {
		failure := *out.Secrets[0].Error
		failure.Message += " for secret " + out.Secrets[0].Ref
		failure.Details = out
		return out, &failure
	}
	return out, nil
}

func readSecretStatuses(ctx context.Context, db projectReader, loc configurationLocation, profile, ref string, out *SecretStatusReport) ([]SecretStatus, error) {
	var err error
	if out.Profile, err = resolveProfile(ctx, db, loc, profile); err != nil {
		return nil, err
	}
	resources, err := projectResources(ctx, db, loc.project.ID)
	if err != nil {
		return nil, err
	}
	bindings, err := projectBindings(ctx, db, loc.project.ID)
	if err != nil {
		return nil, err
	}
	refs := []string{}
	if ref != "" {
		refs = append(refs, ref)
	} else if out.Profile != nil {
		profiles, err := projectProfiles(ctx, db, loc.workspace, loc.project.ID)
		if err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(profiles, func(p Profile) bool { return p.ID == out.Profile.ID }); i >= 0 {
			refs = profiles[i].Secrets
		}
	}
	deviceTags := currentDeviceTags(loc.device)
	statuses := []SecretStatus{}
	for _, r := range refs {
		s := SecretStatus{Ref: r, Capabilities: []provider.MethodCapabilities{}}
		resource, alias, scoped := cutRef(r)
		id := ""
		if scoped {
			res, err := findResource(resources, resource)
			if err != nil {
				s.Error = Classify(err)
				statuses = append(statuses, s)
				continue
			}
			id = res.ID
			if v, err := viewResource(ctx, db, loc.device.ID, deviceTags, resources, res); err == nil {
				s.RouteStatus = v.route.Status
			}
		}
		b, err := findBinding(bindings, resources, id, alias)
		if err == nil {
			err = requireNoBindingConflict(ctx, db, b.ID)
		}
		if err != nil {
			s.Error = Classify(err)
		} else {
			s.Binding = &b
		}
		statuses = append(statuses, s)
	}
	return statuses, nil
}

// cutRef splits resource:alias; a bare alias names a standalone binding.
func cutRef(ref string) (resource, alias string, scoped bool) {
	resource, alias, scoped = strings.Cut(ref, ":")
	if !scoped {
		return "", ref, false
	}
	return resource, alias, true
}

func (a App) checkSecretAuthentication(ctx context.Context, key provider.SessionKey, out *SecretStatus) (provider.Adapter, []byte, error) {
	adapter, capabilities, err := a.providerAdapter(key.Profile)
	if capabilities != nil {
		out.Capabilities = capabilities
	}
	if err != nil {
		return nil, nil, Fail("secret-unavailable", Classify(err).Message)
	}
	session, loadErr := a.loadProviderSession(ctx, key)
	auth, err := sessionAuthentication(ctx, adapter, key.Profile, session, loadErr)
	if err != nil {
		clear(session)
		return nil, nil, err
	}
	authenticated := auth.State == provider.Authenticated
	out.Authentication, out.Authenticated = &auth, &authenticated
	if !authenticated {
		clear(session)
		return nil, nil, authenticationFailure(auth)
	}
	return adapter, session, nil
}

func (a App) checkSecretAvailability(ctx context.Context, key provider.SessionKey, out *SecretStatus) error {
	adapter, session, err := a.checkSecretAuthentication(ctx, key, out)
	if err != nil {
		return err
	}
	defer clear(session)
	value, err := adapter.Resolve(ctx, key.Profile, session, out.Binding.Locator)
	clear(value)
	if errors.Is(err, provider.ErrAuthenticationRequired) {
		*out.Authenticated = false
		current, checkErr := providerAuthentication(ctx, adapter, key.Profile, session)
		if checkErr == nil && current.State != provider.Authenticated {
			out.Authentication = &current
			return authenticationFailure(current)
		}
		out.Authentication = nil
		return Fail("authentication-required", "provider session is no longer usable")
	}
	retrievable := err == nil
	out.EntryRetrievable = &retrievable
	if !retrievable {
		return Fail("secret-unavailable", "provider could not retrieve the referenced entry")
	}
	return nil
}
