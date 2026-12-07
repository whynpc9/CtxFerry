package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// ResourceSpec is the synced description of one Resource. A child Resource
// (ParentID set) inherits empty Endpoints and RequiresTags, the parent's
// device-local route and, shallowly, its Attributes.
type ResourceSpec struct {
	Identity     string            `json:"identity"`
	ParentID     string            `json:"parentId,omitempty"`
	Purpose      string            `json:"purpose"`
	Endpoints    []string          `json:"endpoints"`
	RequiresTags []string          `json:"requiresTags,omitempty"`
	Tags         []string          `json:"tags"`
	Attributes   map[string]string `json:"attributes"`
}

type Resource struct {
	ResourceSpec
	ID        string `json:"id"`
	Scope     Scope  `json:"scope"`
	Policy    Policy `json:"policy"`
	Revision  string `json:"revision"`
	UpdatedAt string `json:"updatedAt"`
}

// ResourceEntry is the bounded index entry context show lists.
type ResourceEntry struct {
	Identity    string   `json:"identity"`
	Parent      string   `json:"parent,omitempty"`
	Tags        []string `json:"tags"`
	RouteStatus string   `json:"routeStatus"`
	Purpose     string   `json:"purpose"`
}

type ResourceList struct {
	Project   Project    `json:"project"`
	Resources []Resource `json:"resources"`
}

// ResourceRoute is the effective endpoint of a Resource on this device.
type ResourceRoute struct {
	Status      string   `json:"status"`
	Source      string   `json:"source,omitempty"`
	Endpoint    string   `json:"endpoint,omitempty"`
	Proxy       string   `json:"proxy,omitempty"`
	MissingTags []string `json:"missingTags,omitempty"`
}

type ResourceDetail struct {
	Resource     Resource          `json:"resource"`
	Parent       *Resource         `json:"parent,omitempty"`
	Attributes   map[string]string `json:"attributes"`
	Environment  Environment       `json:"environment"`
	Route        ResourceRoute     `json:"route"`
	Observations []Observation     `json:"observations"`
}

type ObservationScope struct {
	Kind             string `json:"kind"`
	Target           string `json:"target"`
	OS               string `json:"os"`
	Arch             string `json:"arch"`
	ResourceRevision string `json:"resourceRevision"`
}

type Observation struct {
	ID              string           `json:"id"`
	ResourceID      string           `json:"resourceId"`
	DeviceID        string           `json:"deviceId"`
	Tool            string           `json:"tool"`
	ObservedAt      string           `json:"observedAt"`
	Scope           ObservationScope `json:"scope"`
	Status          string           `json:"status"`
	ServiceVerified bool             `json:"serviceVerified"`
	EnvironmentKind string           `json:"environmentKind,omitempty"`
}

var resourceToken = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// resourceName is a Resource identity or SecretBinding alias. It has no dots,
// so a template placeholder splits unambiguously.
var resourceName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

var attributeKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)
var hostLabel = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

// Endpoint is a parsed typed URI.
type Endpoint struct {
	Scheme string
	Host   string
	Port   string
	// Path is the file or socket path of file:// and unix:// endpoints.
	Path string
	URL  string
}

// Address is host:port, empty for path endpoints.
func (e Endpoint) Address() string {
	if e.Host == "" {
		return ""
	}
	return net.JoinHostPort(e.Host, e.Port)
}

func endpointFail(message string) error { return Fail("invalid-endpoint", message) }

func validPort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n != 0 && strconv.FormatUint(n, 10) == port
}

// hostKind classifies an endpoint host: loopback, device-local (link-local,
// single-label, .local, .localhost) or routable. It rejects invalid hosts.
func hostKind(host string) (string, error) {
	if host == "" {
		return "", endpointFail("endpoint host is required")
	}
	if addr, err := netip.ParseAddr(strings.TrimSuffix(host, ".")); err == nil {
		addr = addr.Unmap()
		switch {
		case addr.IsUnspecified() || addr.IsMulticast():
			return "", endpointFail("endpoint must identify one host")
		case addr.IsLoopback():
			return "loopback", nil
		case addr.IsLinkLocalUnicast() || addr.Zone() != "":
			return "device-local", nil
		}
		return "routable", nil
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if len(name) > 253 {
		return "", endpointFail("endpoint host is invalid")
	}
	for _, label := range strings.Split(name, ".") {
		if !hostLabel.MatchString(label) {
			return "", endpointFail("endpoint host is invalid")
		}
	}
	switch {
	case name == "localhost" || strings.HasSuffix(name, ".localhost"):
		return "loopback", nil
	case !strings.Contains(name, ".") || strings.HasSuffix(name, ".local"):
		return "device-local", nil
	}
	return "routable", nil
}

// normalizeEndpoint parses a typed endpoint URI. A bare host:port is a TCP
// endpoint. Shared endpoints must work across devices: loopback is allowed
// only as local-tcp:// and file:// paths must be checkout-relative.
func normalizeEndpoint(raw string, shared bool) (string, error) {
	e, err := parseEndpoint(raw, shared)
	return e.URL, err
}

func parseEndpoint(raw string, shared bool) (Endpoint, error) {
	if raw == "" || len(raw) > 2048 || !plainText(raw, 2048) {
		return Endpoint{}, endpointFail("endpoint must be a URI of at most 2048 bytes")
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		scheme, rest = "tcp", raw
	}
	scheme = strings.ToLower(scheme)
	switch scheme {
	case "tcp", "local-tcp":
		host, port, err := net.SplitHostPort(rest)
		if err != nil || !validPort(port) {
			return Endpoint{}, endpointFail("use tcp://host:port, such as tcp://db.example.com:5432")
		}
		kind, err := hostKind(host)
		if err != nil {
			return Endpoint{}, err
		}
		if scheme == "local-tcp" && kind != "loopback" {
			return Endpoint{}, endpointFail("local-tcp:// requires a loopback host such as 127.0.0.1, [::1] or localhost")
		}
		if scheme == "tcp" && shared && kind != "routable" {
			return Endpoint{}, endpointFail("shared tcp:// endpoints need a cross-device hostname or IP; use local-tcp:// for a per-device loopback default or a device-local resource route")
		}
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		return Endpoint{Scheme: scheme, Host: host, Port: port, URL: scheme + "://" + net.JoinHostPort(host, port)}, nil
	case "http", "https":
		u, err := url.Parse(raw)
		if err != nil || u.Opaque != "" || u.Host == "" {
			return Endpoint{}, endpointFail("use an absolute http:// or https:// URL")
		}
		if u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") {
			return Endpoint{}, endpointFail("URL endpoints must not contain credentials or a fragment")
		}
		host, port := u.Hostname(), u.Port()
		kind, err := hostKind(host)
		if err != nil {
			return Endpoint{}, err
		}
		if shared && kind != "routable" {
			return Endpoint{}, endpointFail("shared URL endpoints need a cross-device hostname or IP; use a device-local resource route")
		}
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[scheme]
		} else if !validPort(port) {
			return Endpoint{}, endpointFail("URL port is invalid")
		}
		u.Scheme, u.Host = scheme, strings.ToLower(u.Host)
		return Endpoint{Scheme: scheme, Host: strings.ToLower(host), Port: port, URL: u.String()}, nil
	case "file", "unix":
		p := rest
		if p == "" || strings.ContainsAny(p, "?#\\") {
			return Endpoint{}, endpointFail(scheme + ":// requires a slash-separated path")
		}
		if strings.HasPrefix(p, "/") {
			// file:///abs/path and unix:///abs/path name device paths.
			if shared && scheme == "file" {
				return Endpoint{}, endpointFail("shared file:// endpoints must be checkout-relative; use a device-local resource route for an absolute path")
			}
			p = path.Clean(p)
		} else if p = path.Clean(p); !portablePath(p) || p == "." {
			return Endpoint{}, endpointFail(scheme + ":// path must be relative to the checkout without . or .. segments")
		}
		return Endpoint{Scheme: scheme, Path: p, URL: scheme + "://" + p}, nil
	}
	return Endpoint{}, endpointFail("endpoint scheme must be tcp, local-tcp, http, https, file or unix")
}

// resolvePath anchors a relative file or socket endpoint at the checkout root
// and gives an absolute one this platform's form. The URL keeps the URI.
func (e Endpoint) resolvePath(root string) Endpoint {
	if e.Path == "" {
		return e
	}
	if strings.HasPrefix(e.Path, "/") {
		e.Path = nativeAbsolutePath(e.Path)
		return e
	}
	if root == "" {
		return e
	}
	e.Path = filepath.Join(root, filepath.FromSlash(e.Path))
	e.URL = e.Scheme + "://" + filepath.ToSlash(e.Path)
	if !strings.HasPrefix(filepath.ToSlash(e.Path), "/") {
		e.URL = e.Scheme + ":///" + filepath.ToSlash(e.Path)
	}
	return e
}

// windowsPaths reports whether native paths are Windows paths.
var windowsPaths = runtime.GOOS == "windows"

// nativeAbsolutePath turns the path of an absolute file:// or unix:// URI
// into a native path: on Windows /C:/data/db.sqlite is C:\data\db.sqlite.
func nativeAbsolutePath(p string) string {
	if !windowsPaths {
		return p
	}
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' && ('A' <= p[1] && p[1] <= 'Z' || 'a' <= p[1] && p[1] <= 'z') {
		p = p[1:]
	}
	return strings.ReplaceAll(p, "/", `\`)
}

func validAttributes(attrs map[string]string) bool {
	if len(attrs) > 64 {
		return false
	}
	for k, v := range attrs {
		if !attributeKey.MatchString(k) || !plainText(v, 1024) {
			return false
		}
	}
	return true
}

func validateResourceSpec(spec ResourceSpec, shared bool) error {
	if !resourceName.MatchString(spec.Identity) {
		return Fail("invalid-resource", "Resource name must be a lowercase slug of at most 63 characters without dots")
	}
	if spec.ParentID != "" && !validUUID(spec.ParentID) {
		return Fail("invalid-resource", "parent must be a Resource UUID")
	}
	if !plainText(spec.Purpose, 1024) {
		return Fail("invalid-resource", "purpose must be plain text of at most 1024 bytes")
	}
	if spec.Endpoints == nil || spec.Tags == nil || spec.Attributes == nil {
		return Fail("invalid-resource", "endpoints, tags and attributes are required")
	}
	if len(spec.Endpoints) > 32 {
		return Fail("invalid-resource", "set at most 32 endpoints")
	}
	seen := map[string]bool{}
	for _, endpoint := range spec.Endpoints {
		normalized, err := normalizeEndpoint(endpoint, shared)
		if err != nil {
			return err
		}
		if normalized != endpoint || seen[endpoint] {
			return Fail("invalid-resource", "endpoints must be distinct normalized URIs")
		}
		seen[endpoint] = true
	}
	if !validCapabilityTags(spec.Tags) || !validCapabilityTags(spec.RequiresTags) {
		return Fail("invalid-resource", "tags must be at most 32 distinct lowercase slugs")
	}
	if !validAttributes(spec.Attributes) {
		return Fail("invalid-resource", "attributes need at most 64 keys of letters, digits, _ and - with plain-text values of at most 1024 bytes")
	}
	if shared {
		for _, v := range spec.Attributes {
			if secretLike(v) {
				return Fail("secret-detected", "an attribute value looks like a secret; store it with secret bind")
			}
		}
	}
	return nil
}

func resourceFromRecord(r remoteRecord) Resource {
	return Resource{ResourceSpec: r.Resource, ID: r.ID, Scope: r.Scope, Policy: r.Policy, Revision: r.Revision, UpdatedAt: r.Provenance.UpdatedAt}
}

func resourceRecord(raw []byte) (remoteRecord, error) {
	r, err := decodeRecord(raw)
	if err != nil {
		return r, err
	}
	if r.Kind != "resource" || r.Scope.Kind != "project" || !validPolicy(r.Policy) || r.Policy.AgentDisclosure != "full" {
		return r, Fail("invalid-resource", "invalid Resource record scope or policy")
	}
	return r, validateResourceSpec(r.Resource, r.Policy.Storage == "shared")
}

// ResourceInput is resource add: an upsert by name within the Project.
type ResourceInput struct {
	Name         string
	Parent       string
	Purpose      string
	Endpoints    []string
	Tags         []string
	RequiresTags []string
	Attributes   map[string]string
	Local        bool
}

type ResourceReceipt struct {
	Resource Resource `json:"resource"`
	Created  bool     `json:"created"`
}

func (a App) AddResource(ctx context.Context, selector, cwd string, in ResourceInput) (ResourceReceipt, error) {
	var out ResourceReceipt
	storage := "shared"
	if in.Local {
		storage = "local-only"
	}
	spec := ResourceSpec{Identity: in.Name, Purpose: in.Purpose, Endpoints: []string{}, Tags: sortedSet(in.Tags),
		RequiresTags: sortedSet(in.RequiresTags), Attributes: map[string]string{}}
	if len(spec.RequiresTags) == 0 {
		spec.RequiresTags = nil
	}
	maps.Copy(spec.Attributes, in.Attributes)
	for _, raw := range in.Endpoints {
		endpoint, err := normalizeEndpoint(raw, !in.Local)
		if err != nil {
			return out, err
		}
		if !slices.Contains(spec.Endpoints, endpoint) {
			spec.Endpoints = append(spec.Endpoints, endpoint)
		}
	}
	if err := validateResourceSpec(spec, !in.Local); err != nil {
		return out, err
	}
	if !in.Local {
		release, err := a.syncOwner(ctx)
		if err != nil {
			return out, err
		}
		defer release()
	}
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		resources, err := projectResources(ctx, c, project.ID)
		if err != nil {
			return false, err
		}
		if in.Parent != "" {
			parent, err := findResource(resources, in.Parent)
			if err != nil {
				return false, err
			}
			if parent.ParentID != "" {
				return false, Fail("invalid-resource", "a parent Resource cannot itself have a parent")
			}
			if !in.Local && parent.Policy.Storage != "shared" {
				return false, Fail("invalid-resource", "a synced Resource cannot have a device-local parent")
			}
			if parent.Identity == in.Name {
				return false, Fail("invalid-resource", "a Resource cannot be its own parent")
			}
			spec.ParentID = parent.ID
		}
		env := publishedEnvelope{SchemaVersion: 1, Kind: "resource", Scope: Scope{"project", project.ID}, Policy: Policy{storage, "full"}, Payload: spec}
		wasShared := false
		existing, err := findResource(resources, in.Name)
		switch {
		case err == nil:
			if err := requireNoConflict(ctx, c, existing.ID); err != nil {
				return false, err
			}
			for _, r := range resources {
				if r.ParentID == existing.ID && spec.ParentID != "" {
					return false, Fail("invalid-resource", "a Resource with children cannot have a parent")
				}
				if r.ParentID == existing.ID && in.Local && r.Policy.Storage == "shared" {
					return false, Fail("invalid-resource", "a Resource with synced children must stay synced")
				}
			}
			if in.Local && existing.Policy.Storage == "shared" {
				// SecretBindings always sync, so their Resource must too.
				bindings, err := projectBindings(ctx, c, project.ID)
				if err != nil {
					return false, err
				}
				if slices.ContainsFunc(bindings, func(b SecretBinding) bool { return b.ResourceID == existing.ID }) {
					return false, Fail("invalid-resource", "a Resource with SecretBindings must stay synced; unbind them first")
				}
			}
			if reflectEqualSpec(existing.ResourceSpec, spec) && existing.Policy.Storage == storage {
				out.Resource = existing
				return false, nil
			}
			env.ID, env.PreviousRevision = existing.ID, existing.Revision
			wasShared = existing.Policy.Storage == "shared"
		case Classify(err).Code == "resource-not-found":
			env.ID = uuid.NewString()
			out.Created = true
		default:
			return false, err
		}
		env.Revision, env.OperationID = uuid.NewString(), uuid.NewString()
		env.Provenance.UpdatedAt = now()
		if err := c.QueryRowContext(ctx, "SELECT workspace.id, device.id FROM workspace CROSS JOIN device").Scan(&env.WorkspaceID, &env.Provenance.DeviceID); err != nil {
			return false, err
		}
		raw, err := json.Marshal(env)
		if err != nil {
			return false, err
		}
		// Each field can pass validation while JSON escaping (< as \u003c)
		// grows the envelope past what a published record may hold.
		if len(raw) > MetadataLimit {
			return false, Fail("size-limit", "the Resource record exceeds 256 KiB once encoded; shorten its attributes or purpose")
		}
		if _, err = c.ExecContext(ctx, "INSERT INTO records VALUES(?,?,'resource',?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata", env.ID, project.ID, string(raw)); err != nil {
			return false, err
		}
		out.Resource = resourceFromRecord(remoteRecord{publishedEnvelope: env, Resource: spec})
		return !in.Local || wasShared, nil
	})
	return out, err
}

func reflectEqualSpec(a, b ResourceSpec) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func sortedSet(values []string) []string {
	out := slices.Clone(values)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

const liveResources = ` FROM records WHERE kind='resource' AND project_id=? AND coalesce(json_extract(metadata,'$.deleted'),0)=0`

// projectResources lists the Project's live Resources ordered by name.
func projectResources(ctx context.Context, db projectReader, projectID string) ([]Resource, error) {
	rows, err := db.QueryContext(ctx, "SELECT metadata"+liveResources+" AND "+live("records.id"), projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Resource{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		r, err := resourceRecord(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, resourceFromRecord(r))
	}
	slices.SortFunc(out, func(a, b Resource) int { return strings.Compare(a.Identity+"\x00"+a.ID, b.Identity+"\x00"+b.ID) })
	return out, rows.Err()
}

// findResource resolves a Resource name or UUID among a Project's Resources.
func findResource(resources []Resource, ref string) (Resource, error) {
	for _, r := range resources {
		if r.ID == ref {
			return r, nil
		}
	}
	var found []Resource
	for _, r := range resources {
		if r.Identity == ref {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return Resource{}, &Error{Code: "resource-not-found", Message: "Resource " + ref + " was not found in this Project"}
	case 1:
		return found[0], nil
	}
	return Resource{}, Fail("ambiguous-resource", "several Resources are named "+ref+"; use the UUID from resource list")
}

func (a App) ListResources(ctx context.Context, selector, cwd, tag string) (ResourceList, error) {
	out := ResourceList{Resources: []Resource{}}
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	out.Project = project
	resources, err := projectResources(ctx, db, project.ID)
	for _, r := range resources {
		if tag == "" || slices.Contains(r.Tags, tag) {
			out.Resources = append(out.Resources, r)
		}
	}
	return out, err
}

type resourceReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// localRoute is this device's override for one Resource.
type localRoute struct{ endpoint, proxy string }

func readLocalRoute(ctx context.Context, q rowQuerier, device, id string) (*localRoute, error) {
	var r localRoute
	err := q.QueryRowContext(ctx, "SELECT endpoint,proxy FROM resource_routes WHERE resource_id=? AND device_id=?", id, device).Scan(&r.endpoint, &r.proxy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// resourceView is a Resource resolved for this device: its parent, merged
// attributes and effective route.
type resourceView struct {
	resource   Resource
	parent     *Resource
	attributes map[string]string
	route      ResourceRoute
}

// effectiveRequires returns the tags a Resource requires after inheritance.
func effectiveRequires(r Resource, parent *Resource) []string {
	if len(r.RequiresTags) == 0 && parent != nil {
		return parent.RequiresTags
	}
	return r.RequiresTags
}

// viewResource resolves inheritance and the route of one Resource.
func viewResource(ctx context.Context, q rowQuerier, device string, deviceTags []string, resources []Resource, r Resource) (resourceView, error) {
	v := resourceView{resource: r, attributes: map[string]string{}}
	if r.ParentID != "" {
		i := slices.IndexFunc(resources, func(p Resource) bool { return p.ID == r.ParentID })
		if i < 0 {
			return v, Fail("binding-missing", "the parent of Resource "+r.Identity+" is unavailable")
		}
		parent := resources[i]
		v.parent = &parent
		maps.Copy(v.attributes, parent.Attributes)
	}
	maps.Copy(v.attributes, r.Attributes)
	var missing []string
	for _, tag := range effectiveRequires(r, v.parent) {
		if !slices.Contains(deviceTags, tag) {
			missing = append(missing, tag)
		}
	}
	if len(missing) > 0 {
		v.route = ResourceRoute{Status: "device-tag-missing", MissingTags: missing}
		return v, nil
	}
	own, err := readLocalRoute(ctx, q, device, r.ID)
	if err != nil {
		return v, err
	}
	var inherited *localRoute
	if v.parent != nil && len(r.Endpoints) == 0 {
		if inherited, err = readLocalRoute(ctx, q, device, v.parent.ID); err != nil {
			return v, err
		}
	}
	endpoints, source := r.Endpoints, "resource"
	if len(endpoints) == 0 && v.parent != nil {
		endpoints, source = v.parent.Endpoints, "parent"
	}
	route := ResourceRoute{}
	switch {
	case own != nil && own.endpoint != "":
		route.Endpoint, route.Source = own.endpoint, "device-local"
	case inherited != nil && inherited.endpoint != "":
		route.Endpoint, route.Source = inherited.endpoint, "parent-device-local"
	case len(endpoints) == 1:
		route.Endpoint, route.Source = endpoints[0], source
	case len(endpoints) == 0:
		route.Status = "route-missing"
	default:
		route.Status = "route-ambiguous"
	}
	if own != nil && own.proxy != "" {
		route.Proxy = own.proxy
	} else if inherited != nil && inherited.proxy != "" {
		route.Proxy = inherited.proxy
	}
	if route.Status == "" {
		route.Status = "resolved"
	}
	v.route = route
	return v, nil
}

// endpoint parses the resolved route, anchoring relative paths at root.
func (v resourceView) endpoint(root string) (Endpoint, error) {
	if v.route.Status != "resolved" {
		return Endpoint{}, routeFailure(v.resource.Identity, v.route)
	}
	e, err := parseEndpoint(v.route.Endpoint, false)
	if err != nil {
		return e, err
	}
	return e.resolvePath(root), nil
}

func routeFailure(name string, route ResourceRoute) error {
	message := map[string]string{
		"device-tag-missing": "this device lacks tags Resource " + name + " requires: " + strings.Join(route.MissingTags, ", ") + "; add them with ctxferry device tag add",
		"route-missing":      "Resource " + name + " has no endpoint; add one or set a device-local route with ctxferry resource route",
		"route-ambiguous":    "Resource " + name + " has several endpoints; choose one with ctxferry resource route",
	}[route.Status]
	return &Error{Code: route.Status, Message: message, Details: map[string]any{"resource": name, "route": route}}
}

func (a App) SetResourceRoute(ctx context.Context, selector, cwd, ref, endpoint, proxy string, clearRoute bool) (ResourceDetail, error) {
	var out ResourceDetail
	if clearRoute && (endpoint != "" || proxy != "") {
		return out, Fail("usage", "--clear takes no endpoint or proxy")
	}
	if !clearRoute && endpoint == "" && proxy == "" {
		return out, Fail("usage", "give an endpoint, --proxy, or --clear")
	}
	var err error
	if endpoint != "" {
		if endpoint, err = normalizeEndpoint(endpoint, false); err != nil {
			return out, err
		}
	}
	if proxy != "" {
		if proxy, err = normalizeEndpoint(proxy, false); err != nil {
			return out, err
		}
	}
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	var id string
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		resources, err := projectResources(ctx, c, project.ID)
		if err != nil {
			return err
		}
		r, err := findResource(resources, ref)
		if err != nil {
			return err
		}
		id = r.ID
		if clearRoute {
			_, err := c.ExecContext(ctx, "DELETE FROM resource_routes WHERE resource_id=? AND device_id=(SELECT id FROM device)", id)
			return err
		}
		_, err = c.ExecContext(ctx, `INSERT INTO resource_routes(resource_id,device_id,endpoint,proxy) SELECT ?,id,?,? FROM device WHERE true
			ON CONFLICT(resource_id,device_id) DO UPDATE SET endpoint=excluded.endpoint,proxy=excluded.proxy`, id, endpoint, proxy)
		return err
	})
	if err != nil {
		return out, err
	}
	return resourceDetail(ctx, db, project.ID, cwd, id)
}

func resourceDetail(ctx context.Context, db resourceReader, projectID, cwd, ref string) (ResourceDetail, error) {
	out := ResourceDetail{Environment: Environment{OS: runtime.GOOS, Arch: runtime.GOARCH, CWD: cwd}, Observations: []Observation{}}
	device, err := readDevice(ctx, db)
	if err != nil {
		return out, err
	}
	out.Environment.DeviceID, out.Environment.Tags = device.ID, currentDeviceTags(device)
	resources, err := projectResources(ctx, db, projectID)
	if err != nil {
		return out, err
	}
	r, err := findResource(resources, ref)
	if err != nil {
		return out, err
	}
	v, err := viewResource(ctx, db, device.ID, out.Environment.Tags, resources, r)
	if err != nil {
		return out, err
	}
	out.Resource, out.Parent, out.Attributes, out.Route = r, v.parent, v.attributes, v.route
	return out, nil
}

func (a App) InspectResource(ctx context.Context, selector, cwd, ref string) (ResourceDetail, error) {
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return ResourceDetail{}, err
	}
	defer db.Close()
	out, err := resourceDetail(ctx, db, project.ID, cwd, ref)
	if err != nil {
		return out, err
	}
	rows, err := db.QueryContext(ctx, `SELECT data FROM resource_observations WHERE resource_id=? AND device_id=? ORDER BY seq DESC LIMIT 20`, out.Resource.ID, out.Environment.DeviceID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return out, err
		}
		var o Observation
		if json.Unmarshal(raw, &o) == nil {
			out.Observations = append(out.Observations, o)
		}
	}
	return out, rows.Err()
}

const resourceCheckTimeout = 2 * time.Second

// CheckResource probes the resolved route once. It is a diagnostic only:
// exec never requires a probe.
func (a App) CheckResource(ctx context.Context, selector, cwd, ref string) (Observation, error) {
	return a.checkResource(ctx, selector, cwd, ref, nil)
}

func (a App) checkResource(ctx context.Context, selector, cwd, ref string, expected *DesktopResourceProbe) (Observation, error) {
	var out Observation
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	detail, err := resourceDetail(ctx, db, project.ID, cwd, ref)
	if err != nil {
		return out, err
	}
	if detail.Route.Status != "resolved" {
		return out, routeFailure(detail.Resource.Identity, detail.Route)
	}
	root := probeRoot(ctx, db, project, cwd, selector != "")
	scope, network, target, err := resourceProbeScope(detail, root)
	if err != nil {
		return out, err
	}
	if expected != nil && (detail.Environment.DeviceID != expected.DeviceID || scope != expected.Scope) {
		return out, Fail("selection-changed", "the target or execution environment changed; review the new route")
	}
	status := "unreachable"
	if network == "file" {
		if _, err := os.Stat(target); err == nil {
			status = "reachable"
		}
	} else {
		dialer := net.Dialer{Timeout: resourceCheckTimeout}
		if conn, err := dialer.DialContext(ctx, network, target); err == nil {
			conn.Close()
			status = "reachable"
		}
	}
	out = Observation{ID: uuid.NewString(), ResourceID: detail.Resource.ID, DeviceID: detail.Environment.DeviceID, Tool: network + "-connect",
		ObservedAt: now(), Scope: scope, Status: status, EnvironmentKind: localDesktopEnvironment()}
	if network == "file" {
		out.Tool = "file-stat"
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err = db.ExecContext(recordCtx, "INSERT INTO resource_observations(resource_id,device_id,data) VALUES(?,?,?)", out.ResourceID, out.DeviceID, string(raw))
	return out, err
}

// probeRoot is the Project directory a check resolves checkout-relative
// endpoints against: the caller's checkout or, for an explicitly selected
// Project, its single bound checkout. It is empty when none resolves.
func probeRoot(ctx context.Context, q projectReader, project Project, cwd string, explicit bool) string {
	if loc, err := resolveCheckout(ctx, q, project, cwd, explicit); err == nil {
		return loc.Root
	}
	return ""
}

// resourceProbeScope chooses what a check probes: the proxy when set, else the
// endpoint's address, socket or file. A checkout-relative path needs a root,
// or the probe would resolve it against the process's working directory.
func resourceProbeScope(detail ResourceDetail, root string) (ObservationScope, string, string, error) {
	scope := ObservationScope{Kind: "service-endpoint", OS: detail.Environment.OS, Arch: detail.Environment.Arch, ResourceRevision: detail.Resource.Revision}
	raw := detail.Route.Endpoint
	if detail.Route.Proxy != "" {
		scope.Kind, raw = "proxy-endpoint", detail.Route.Proxy
	}
	e, err := parseEndpoint(raw, false)
	if err != nil {
		return scope, "", "", err
	}
	if (e.Scheme == "unix" || e.Scheme == "file") && e.Path != "" && !strings.HasPrefix(e.Path, "/") && root == "" {
		return scope, "", "", Fail("checkout-not-found", "a checkout-relative endpoint needs a bound checkout of the Project on this device; run from inside one")
	}
	e = e.resolvePath(root)
	network, target := "tcp", e.Address()
	switch e.Scheme {
	case "unix", "file":
		network, target = e.Scheme, e.Path
	}
	scope.Target = target
	return scope, network, target, nil
}

// latestObservation is this device's latest check of exactly what a check
// would probe now: the Resource revision, the resolved endpoint or proxy (from
// a device-local, shared or inherited route) and the platform. It is nil when
// none matches.
func latestObservation(ctx context.Context, q resourceReader, detail ResourceDetail, root string) (*Observation, error) {
	if detail.Route.Status != "resolved" {
		return nil, nil
	}
	scope, _, _, err := resourceProbeScope(detail, root)
	if err != nil {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT data FROM resource_observations WHERE resource_id=? AND device_id=? ORDER BY seq DESC LIMIT 20",
		detail.Resource.ID, detail.Environment.DeviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var o Observation
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &o) == nil && o.Scope == scope &&
			(o.Status == "reachable" || o.Status == "unreachable") {
			return &o, nil
		}
	}
	return nil, rows.Err()
}
