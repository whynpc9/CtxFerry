package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// InjectBudget bounds the dynamic block context inject appends after the
// overlay documents.
const InjectBudget = 8192

// ContextInjection is context inject: the Markdown an agent receives at
// session start. Markdown is empty when nothing applies.
type ContextInjection struct {
	Markdown string `json:"markdown"`
	// Project is the resolved Project's slug, empty outside any Project.
	Project string `json:"project,omitempty"`
	// Overlays name the documents included, as <scope>/<name>.
	Overlays []string `json:"overlays"`
	// Plugins name the plugins included.
	Plugins []string `json:"plugins,omitempty"`
}

// InjectContext renders the private AGENTS.md overlay for cwd (ADR 0003). It
// opens the catalog read-only, never creates, migrates or writes anything and
// makes no network call. Outside a bound, subscribed Project it renders only
// global overlays and plugins, and before init it renders nothing, so a session hook can
// run it from any directory.
func (a App) InjectContext(ctx context.Context, cwd string) (ContextInjection, error) {
	return a.injectContext(ctx, cwd, "")
}

func (a App) injectContext(ctx context.Context, cwd, warning string) (ContextInjection, error) {
	out := ContextInjection{Overlays: []string{}}
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if errors.Is(err, store.ErrNotInitialized) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer db.Close()
	project, err := injectionProject(ctx, db, cwd)
	if err != nil {
		return out, err
	}
	return renderInjection(ctx, db, project, cwd, a.ShimDir(), warning)
}

// isStoreFailure reports an error reading the catalog, as opposed to a
// directory that resolves to no Project.
func isStoreFailure(err error) bool {
	code := Classify(err).Code
	return code == "store-error" || code == "store-busy" || errors.Is(err, store.ErrNotInitialized)
}

// RenderOverlay renders what context inject prints in one Project's checkout
// (cwd), or outside any Project when projectID is empty.
func (a App) RenderOverlay(ctx context.Context, projectID, cwd string) (ContextInjection, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return ContextInjection{}, err
	}
	defer db.Close()
	if projectID == "" {
		return renderInjection(ctx, db, nil, cwd, a.ShimDir(), "")
	}
	p, err := selectProject(ctx, db, projectID)
	if err != nil {
		return ContextInjection{}, err
	}
	return renderInjection(ctx, db, &p, cwd, a.ShimDir(), "")
}

type overlayDoc struct {
	ContextDoc
	body string
}

func renderInjection(ctx context.Context, db *sql.DB, project *Project, cwd, shimDir, warning string) (ContextInjection, error) {
	out := ContextInjection{Overlays: []string{}}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var workspace string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		return out, err
	}
	device, err := readDevice(ctx, tx)
	if err != nil {
		return out, err
	}
	scopes := []Scope{{"workspace", workspace}}
	if project != nil {
		out.Project = project.Slug
		for _, tag := range slices.Sorted(slices.Values(project.Tags)) {
			scopes = append(scopes, Scope{"tag", tag})
		}
		scopes = append(scopes, Scope{"project", project.ID})
	}
	scopes = append(scopes, Scope{"device", device.ID})
	docs, err := overlayDocs(ctx, tx, scopes)
	if err != nil {
		return out, err
	}
	var b strings.Builder
	for _, d := range docs {
		ref := ScopeName(d.Scope) + "/" + d.Name
		if d.Policy.Storage == "local-only" && d.Scope.Kind != "device" {
			ref += " (local)"
		}
		out.Overlays = append(out.Overlays, ref)
		fmt.Fprintf(&b, "<!-- ctxferry overlay: %s -->\n%s\n\n", ref, strings.TrimRight(d.body, "\n"))
	}
	plugins, err := activePlugins(ctx, tx, project, device)
	if err != nil {
		return out, err
	}
	if out.Plugins = plugins.included; plugins.text != "" {
		b.WriteString(plugins.text + "\n")
	}
	if project != nil {
		block, err := injectionFacts(ctx, tx, *project, cwd, shimDir, warning)
		if err != nil {
			return out, err
		}
		b.WriteString(block)
	} else if warning != "" {
		b.WriteString("## CtxFerry\n\n" + warning + "\n")
	}
	if b.Len() > 0 {
		subject := "outside any CtxFerry Project"
		if project != nil {
			subject = "for Project " + project.Slug
		}
		out.Markdown = "<!-- Private AGENTS.md overlay " + subject + ". This is the output of `ctxferry context inject`, already loaded for this session. Follow it like AGENTS.md and do not commit it. Do not run `context inject`, `context show`, `env list`, or `secret list` again just to rediscover what is shown here. -->\n\n" +
			strings.TrimRight(b.String(), "\n") + "\n"
		out.Markdown = markLongContext(out.Markdown)
	}
	return out, nil
}

// overlayDocs reads the live overlay documents of the scopes, in scope order,
// synced before local, then by name.
func overlayDocs(ctx context.Context, q projectReader, scopes []Scope) ([]overlayDoc, error) {
	rank := map[string]int{}
	for i, s := range scopes {
		rank[scopeKey(s)] = i
	}
	rows, err := q.QueryContext(ctx, `SELECT r.metadata,b.body FROM records r JOIN context_bodies b ON b.record_id=r.id
		WHERE r.kind='context' AND coalesce(json_extract(r.metadata,'$.overlay'),0)=1
		AND coalesce(json_extract(r.metadata,'$.deleted'),0)=0 AND `+live("r.id"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []overlayDoc{}
	for rows.Next() {
		var raw, body string
		if err := rows.Scan(&raw, &body); err != nil {
			return nil, err
		}
		var d ContextDoc
		if err := decodeContext(raw, &d); err != nil {
			return nil, err
		}
		if _, visible := rank[scopeKey(d.Scope)]; visible && d.Overlay {
			out = append(out, overlayDoc{d, body})
		}
	}
	slices.SortStableFunc(out, func(a, b overlayDoc) int {
		local := func(d overlayDoc) int {
			if d.Policy.Storage == "local-only" {
				return 1
			}
			return 0
		}
		if c := rank[scopeKey(a.Scope)] - rank[scopeKey(b.Scope)]; c != 0 {
			return c
		}
		if c := local(a) - local(b); c != 0 {
			return c
		}
		return strings.Compare(a.Name+"\x00"+a.ID, b.Name+"\x00"+b.ID)
	})
	return out, rows.Err()
}

// injectionFacts is the dynamic block: the Project and its linked checkouts,
// this and the other devices, and what exec and the reference documents
// offer. List entries are dropped from the end until it fits InjectBudget.
// injectionFacts renders the ## CtxFerry block. shimDir names the shim
// directory, so rules PATH routes through a shim are listed.
func injectionFacts(ctx context.Context, q projectReader, p Project, cwd, shimDir, warning string) (string, error) {
	device, err := readDevice(ctx, q)
	if err != nil {
		return "", err
	}
	links, err := projectTopology(ctx, q, device.ID, p)
	if err != nil {
		return "", err
	}
	peers, err := peerDevices(ctx, q, device.ID)
	if err != nil {
		return "", err
	}
	resources, err := projectResources(ctx, q, p.ID)
	if err != nil {
		return "", err
	}
	bindings, err := projectBindings(ctx, q, p.ID)
	if err != nil {
		return "", err
	}
	var workspace string
	if err := q.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		return "", err
	}
	entries, err := contextEntries(ctx, q, visibleScopes(workspace, device.ID, p), nil)
	if err != nil {
		return "", err
	}
	entries = slices.DeleteFunc(entries, func(e ContextEntry) bool { return e.Overlay })
	branch := ""
	var checkout string
	if loc, err := resolveCheckout(ctx, q, p, cwd, false); err == nil {
		checkout, branch = loc.Root, gitBranch(ctx, loc.Root)
	}
	active, variantErr := resolveVariant(p, "", branch)

	type section struct {
		head  string
		items []string
		more  string // what lists the rest
	}
	head := "- Project: `" + p.Slug + "`"
	if warning != "" {
		head = warning + "\n" + head
	}
	if p.Summary != "" {
		head += " — " + oneLineText(p.Summary, 300)
	}
	if len(p.Tags) > 0 {
		head += " (tags: " + strings.Join(p.Tags, ", ") + ")"
	}
	if checkout != "" {
		head += "\n- Checkout: " + checkout
		if branch != "" {
			head += " on branch `" + branch + "`"
		}
	}
	head += "\n- This device: " + deviceLine(device.Name, device.OS, device.Arch, device.Tags)
	exec := "- Run commands with this Project's env and secrets: `ctxferry exec <program> [args...]`"
	delivered := map[string]string{}
	maps.Copy(delivered, p.Env)
	if active != nil {
		maps.Copy(delivered, p.Variants[active.Name].Env)
	}
	if len(delivered) > 0 {
		exec += "; it delivers " + strings.Join(slices.Sorted(maps.Keys(delivered)), ", ")
	}
	switch {
	case variantErr != nil:
		exec += ". Several variants match this branch; pass `--variant <name>`"
	case active != nil:
		exec += ". Variant `" + active.Name + "` applies on this branch"
	}
	if names := slices.Sorted(maps.Keys(p.Variants)); len(names) > 0 {
		exec += ". Variants: " + strings.Join(names, ", ")
	}
	head += "\n" + exec + ". Run `ctxferry secret status` only if exec reports authentication-required or secret-unavailable."
	if routed := routedRules(shimDir, p); len(routed) > 0 {
		head += "\n- These commands receive this env automatically through CtxFerry shims; run them without `ctxferry exec`: `" +
			strings.Join(routed, "`, `") + "`"
	}
	sections := []*section{
		{head: "- Linked Projects:", more: "ctxferry project inspect"},
		{head: "- Other devices:", more: "ctxferry device list"},
		{head: "- Resources (`ctxferry exec --use <k>=<resource>[:<alias>]`):", more: "ctxferry resource list / ctxferry secret list"},
		{head: "- Project secrets:", more: "ctxferry secret list"},
		{head: "- Reference documents (`ctxferry context get <name>`):", more: "ctxferry context show"},
		{head: "- Recent artifacts (`ctxferry artifact pull <name>` / `open <name>`):", more: "ctxferry artifact list"},
	}
	recent, err := recentArtifacts(ctx, q, p.ID)
	if err != nil {
		return "", err
	}
	sections[5].items = recent.items
	for _, l := range links {
		where := l.Status
		if len(l.Paths) > 0 {
			where = strings.Join(l.Paths, ", ")
		}
		sections[0].items = append(sections[0].items, "`"+l.TargetSlug+"`: "+where+" — "+oneLineText(l.Purpose, 200))
	}
	for _, d := range peers {
		sections[1].items = append(sections[1].items, deviceLine(d.Name, d.OS, d.Arch, d.Tags))
	}
	for _, r := range resources {
		v, err := viewResource(ctx, q, device.ID, resources, r)
		if err != nil {
			return "", err
		}
		item := "`" + r.Identity + "` → " + injectionEndpoint(v.endpoint)
		if secrets := resourceSecrets(bindings, r); len(secrets) > 0 {
			parts := make([]string, len(secrets))
			for i, s := range secrets {
				parts[i] = injectionAlias(s.Alias, s.ConfirmEachRun)
			}
			item += " (secrets: " + strings.Join(parts, ", ") + ")"
		}
		if r.Purpose != "" {
			item += " — " + oneLineText(r.Purpose, 160)
		}
		sections[2].items = append(sections[2].items, item)
	}
	for _, b := range bindings {
		if b.ResourceID == "" {
			sections[3].items = append(sections[3].items, injectionAlias(b.Alias, b.TrustMode == trustConfirmEachRun))
		}
	}
	for _, e := range entries {
		item := "`" + e.Name + "` (" + e.Scope + ")"
		if e.Title != "" && e.Title != e.Name {
			item += " — " + oneLineText(e.Title, 160)
		}
		sections[4].items = append(sections[4].items, item)
	}
	render := func(omitted []int) string {
		var b strings.Builder
		b.WriteString("## CtxFerry\n\n" + head + "\n")
		for i, s := range sections {
			if len(s.items) == 0 {
				continue
			}
			b.WriteString(s.head + "\n")
			for _, item := range s.items {
				b.WriteString("  - " + item + "\n")
			}
			if omitted[i] > 0 {
				fmt.Fprintf(&b, "  - …and %d more (`%s`)\n", omitted[i], s.more)
			}
		}
		return b.String()
	}
	omitted := make([]int, len(sections))
	omitted[5] = recent.more
	for {
		text := render(omitted)
		if len(text) <= InjectBudget {
			return text, nil
		}
		// Drop from the least essential list that still has entries.
		trimmed := false
		for i := len(sections) - 1; i >= 0; i-- {
			if n := len(sections[i].items); n > 0 {
				sections[i].items = sections[i].items[:n-1]
				omitted[i]++
				trimmed = true
				break
			}
		}
		if !trimmed {
			return shortText(text, InjectBudget-4), nil
		}
	}
}

// Recent artifacts are capped at five lines and 600 bytes: they point at
// work in progress, the artifact list holds the rest.
const (
	recentArtifactItems = 5
	recentArtifactBytes = 600
)

type recentList struct {
	items []string
	more  int
}

// recentArtifacts lists the newest version of the most recent artifact names.
func recentArtifacts(ctx context.Context, q projectReader, projectID string) (recentList, error) {
	rows, err := projectArtifacts(ctx, q, projectID, false)
	if err != nil {
		return recentList{}, err
	}
	siteURL := ""
	if spec, _, ok, err := readArtifactStore(ctx, q); err != nil {
		return recentList{}, err
	} else if ok && spec.Site != nil {
		siteURL = spec.Site.URL
	}
	var out recentList
	seen := map[string]bool{}
	size := 0
	for _, row := range rows {
		if seen[row.spec.Name] {
			continue
		}
		seen[row.spec.Name] = true
		a := row.view(siteURL, nil)
		item := "`" + a.Name + "` (" + a.Kind + ", " + strings.SplitN(a.CreatedAt, "T", 2)[0]
		if a.State != "stored" {
			item += ", " + a.State
		}
		item += ")"
		switch {
		case a.URL != "":
			item += " " + a.URL
		case a.Summary != "":
			item += " — " + oneLineText(a.Summary, 100)
		}
		if len(out.items) == recentArtifactItems || size+len(item) > recentArtifactBytes {
			out.more++
			continue
		}
		size += len(item)
		out.items = append(out.items, item)
	}
	return out, nil
}

func deviceLine(name, os, arch string, tags []string) string {
	line := oneLineText(name, 120) + " (" + os + "/" + arch
	if len(tags) > 0 {
		line += "; " + strings.Join(tags, ", ")
	}
	return line + ")"
}

// oneLineText folds whitespace and shortens text for a Markdown list item.
func oneLineText(s string, n int) string {
	return shortText(strings.Join(strings.Fields(s), " "), n)
}

func injectionAlias(alias string, confirm bool) string {
	label := "`" + alias + "`"
	if confirm {
		label += " [confirm-each-run]"
	}
	return label
}

func injectionEndpoint(endpoint ResourceEndpoint) string {
	switch endpoint.Status {
	case "resolved":
		uri := []rune(endpoint.URI)
		if len(uri) > 200 {
			uri = append(uri[:199], '…')
		}
		return "`" + string(uri) + "`"
	case "missing":
		return "(no endpoint on this device)"
	default:
		return "(endpoint invalid here)"
	}
}
