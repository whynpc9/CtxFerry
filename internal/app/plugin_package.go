package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// A plugin package is a plugin.json manifest (the portable Agent Plugins
// format), short context fragments and guides. CtxFerry keeps only those
// files: a plugin carries text, never anything that runs (ADR 0008).

const (
	pluginManifest = "plugin.json"
	// pluginExtension is CtxFerry's namespace under the manifest's extensions.
	pluginExtension = "io.github.whynpc9.ctxferry"
	pluginMaxBytes  = 256 << 10
	// PluginTextLimit bounds the always-on text of one plugin: every fragment,
	// whether or not its conditions match here, and the line of each guide.
	PluginTextLimit = 1500
	pluginMaxUnused = 2048
)

// PluginWhen are the conditions of a fragment. All of them must hold.
type PluginWhen struct {
	// DeviceTags must all be tags of this device, implicit ones included.
	DeviceTags []string `json:"deviceTags,omitempty"`
	// Settings must all have a value on this device.
	Settings []string `json:"settings,omitempty"`
}

type PluginFragment struct {
	File string     `json:"file"`
	When PluginWhen `json:"when"`
}

type PluginSetting struct {
	Description string `json:"description"`
}

type PluginGuide struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	File        string `json:"file"`
}

// PluginPackage is one pinned plugin.
type PluginPackage struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	// Source is a Git URL or a local directory. Ref is what the user pinned,
	// empty when they took the default branch. Commit is set for Git.
	Source string `json:"source"`
	Git    bool   `json:"git"`
	Subdir string `json:"subdir,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Commit string `json:"commit,omitempty"`
	// Digest covers the name, the description and every stored file.
	Digest   string                   `json:"digest"`
	Settings map[string]PluginSetting `json:"settings,omitempty"`
	Context  []PluginFragment         `json:"context"`
	Guides   []PluginGuide            `json:"guides"`
}

// pluginContent is a package with the text of its files.
type pluginContent struct {
	PluginPackage
	files map[string]string
	// unused are the package's other files, which CtxFerry does not keep.
	unused []string
}

var (
	pluginSettingName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	pluginPlaceholder = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	fragmentPath      = regexp.MustCompile(`^context/[A-Za-z0-9][A-Za-z0-9._-]*\.md$`)
)

func invalidPlugin(format string, args ...any) error {
	return Fail("invalid-plugin", fmt.Sprintf(format, args...))
}

// guideName returns the guide a package path holds, or "".
func guideName(file string) string {
	dir, ok := strings.CutSuffix(file, "/SKILL.md")
	if !ok || path.Dir(dir) != "skills" {
		return ""
	}
	return path.Base(dir)
}

// pluginFile reports whether a package file can be part of the plugin.
func pluginFile(file string) bool {
	return file == pluginManifest || fragmentPath.MatchString(file) || guideName(file) != ""
}

// readPlugin reads a package from a local directory or a Git repository.
func readPlugin(ctx context.Context, source, subdir, ref string) (pluginContent, error) {
	if source == "" {
		return pluginContent{}, Fail("usage", "name a Git URL or a local directory")
	}
	if subdir == "." {
		subdir = ""
	}
	if subdir != "" && !validateSkillPath(subdir) {
		return pluginContent{}, Fail("usage", "subdir must be a relative path inside the source")
	}
	raw := rawPlugin{files: map[string][]byte{}}
	pkg := PluginPackage{Subdir: subdir}
	info, err := os.Stat(source)
	if err == nil && info.IsDir() && ref == "" {
		if pkg.Source, err = canonical(source); err != nil {
			return pluginContent{}, err
		}
		err = raw.readDirectory(filepath.Join(pkg.Source, filepath.FromSlash(subdir)))
	} else if err != nil && filepath.IsAbs(source) {
		return pluginContent{}, Fail("invalid-path", "there is no folder at "+source)
	} else {
		pkg.Git, pkg.Ref = true, ref
		if err == nil && info.IsDir() {
			if source, err = canonical(source); err != nil {
				return pluginContent{}, err
			}
		}
		if pkg.Source, err = gitSource(source); err != nil {
			return pluginContent{}, err
		}
		pkg.Commit, err = raw.readGit(ctx, pkg.Source, subdir, ref)
	}
	if err != nil {
		return pluginContent{}, err
	}
	return parsePlugin(pkg, raw)
}

// rawPlugin collects the files of a package before they are parsed.
type rawPlugin struct {
	files  map[string][]byte
	unused []string
	size   int
}

func (r *rawPlugin) skip(file string) {
	if len(r.unused) < pluginMaxUnused {
		r.unused = append(r.unused, file)
	}
}

// add keeps one file, read through open, or notes it as unused.
func (r *rawPlugin) add(file string, regular bool, read func() ([]byte, error)) error {
	if !pluginFile(file) {
		r.skip(file)
		return nil
	}
	if !regular {
		return invalidPlugin("%s must be a regular file", file)
	}
	data, err := read()
	if err != nil {
		return err
	}
	if r.size += len(data); r.size > pluginMaxBytes {
		return Fail("size-limit", fmt.Sprintf("a plugin may hold at most %d KiB of text", pluginMaxBytes>>10))
	}
	r.files[file] = data
	return nil
}

func (r *rawPlugin) readDirectory(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || file == "." {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		return r.add(file, entry.Type().IsRegular(), func() ([]byte, error) {
			f, err := root.Open(filepath.FromSlash(file))
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return io.ReadAll(io.LimitReader(f, pluginMaxBytes+1))
		})
	})
}

func (r *rawPlugin) readGit(ctx context.Context, source, subdir, ref string) (string, error) {
	switch {
	case ref == "":
		ref = "HEAD"
	case !skillObjectID(ref) && !strings.HasPrefix(ref, "refs/"):
		ref = "refs/tags/" + ref
	case strings.HasPrefix(ref, "refs/") && !strings.HasPrefix(ref, "refs/tags/"):
		return "", Fail("usage", "--ref takes a tag or a full commit hash, not a branch")
	}
	var commit string
	err := withGitTree(ctx, source, ref, subdir, func(tree fetchedTree) error {
		commit = tree.commit
		for _, entry := range tree.entries {
			regular := entry.mode == "100644" || entry.mode == "100755"
			if err := r.add(entry.path, regular, func() ([]byte, error) {
				if entry.size > pluginMaxBytes {
					return nil, Fail("size-limit", fmt.Sprintf("a plugin may hold at most %d KiB of text", pluginMaxBytes>>10))
				}
				return tree.read(entry)
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return commit, err
}

// parsePlugin validates a package. It refuses what it does not understand in
// CtxFerry's own part of the manifest, and ignores other clients' parts.
func parsePlugin(pkg PluginPackage, raw rawPlugin) (pluginContent, error) {
	out := pluginContent{files: map[string]string{}}
	manifest, ok := raw.files[pluginManifest]
	if !ok {
		where := ""
		if pkg.Subdir != "" {
			where = " in " + pkg.Subdir
		}
		return out, invalidPlugin("there is no plugin.json%s; name the plugin's directory with --subdir", where)
	}
	var m struct {
		Name, Version, Description string
		Extensions                 map[string]json.RawMessage
	}
	if !distinctMembers(manifest) || json.Unmarshal(manifest, &m) != nil {
		return out, invalidPlugin("plugin.json is not valid JSON or names a member twice")
	}
	pkg.Name, pkg.Version, pkg.Description = m.Name, m.Version, m.Description
	var own struct {
		Settings map[string]PluginSetting `json:"settings"`
		Context  []PluginFragment         `json:"context"`
	}
	if ext, ok := m.Extensions[pluginExtension]; ok && strictJSON(ext, &own) != nil {
		return out, invalidPlugin("extensions.%s in plugin.json has an unknown or malformed member; this plugin may need a newer CtxFerry", pluginExtension)
	}
	if len(own.Settings) > 0 {
		pkg.Settings = own.Settings
	}
	keep := func(file string) {
		out.files[file] = strings.ReplaceAll(string(raw.files[file]), "\r\n", "\n")
	}
	pkg.Context = []PluginFragment{}
	for _, f := range own.Context {
		if _, ok := raw.files[f.File]; !ok || !fragmentPath.MatchString(f.File) {
			return out, invalidPlugin("context file %q must be an existing context/<name>.md", f.File)
		}
		keep(f.File)
		pkg.Context = append(pkg.Context, f)
	}
	pkg.Guides = []PluginGuide{}
	for _, file := range slices.Sorted(maps.Keys(raw.files)) {
		name := guideName(file)
		switch {
		case name != "":
			keep(file)
			description, err := guideFrontMatter(name, out.files[file])
			if err != nil {
				return out, err
			}
			pkg.Guides = append(pkg.Guides, PluginGuide{name, description, file})
		case file != pluginManifest && out.files[file] == "":
			raw.skip(file) // A fragment the manifest does not list.
		}
	}
	out.PluginPackage, out.unused = pkg, raw.unused
	slices.Sort(out.unused)
	out.Digest = out.digest()
	return out, out.check()
}

// check validates everything about a package but where it came from. A shared
// plugin passes it again on each device.
func (p pluginContent) check() error {
	if !validPluginName(p.Name) {
		return invalidPlugin("the name in plugin.json must be lowercase letters, digits and single hyphens, at most 64")
	}
	if p.Version != "" && (!fieldText(p.Version) || len(p.Version) > 64) || p.Description != "" && !fieldText(p.Description) ||
		strings.ContainsFunc(p.Version+p.Description, hiddenRune) {
		return invalidPlugin("the version and description in plugin.json must each be one line of text")
	}
	for name, s := range p.Settings {
		if !pluginSettingName.MatchString(name) || !fieldText(s.Description) || strings.ContainsFunc(s.Description, hiddenRune) {
			return invalidPlugin("setting %q needs a lowercase name and a one-line description", name)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(p.files)) {
		if err := pluginText(file, p.files[file]); err != nil {
			return err
		}
	}
	used := map[string]bool{}
	for _, f := range p.Context {
		if _, ok := p.files[f.File]; !ok || !fragmentPath.MatchString(f.File) {
			return invalidPlugin("context file %q must be an existing context/<name>.md", f.File)
		}
		if used[f.File] {
			return invalidPlugin("context file %q is listed twice", f.File)
		}
		used[f.File] = true
		if !validCapabilityTags(f.When.DeviceTags) {
			return invalidPlugin("%s has an invalid device tag condition", f.File)
		}
		for _, name := range f.When.Settings {
			if _, ok := p.Settings[name]; !ok {
				return invalidPlugin("%s depends on setting %q, which the plugin does not declare", f.File, name)
			}
		}
		// A value that may be missing would leave a hole in an instruction.
		for _, match := range pluginPlaceholder.FindAllStringSubmatch(p.files[f.File], -1) {
			if !slices.Contains(f.When.Settings, match[1]) {
				return invalidPlugin("%s uses {{%s}}, which must be one of its when.settings", f.File, match[1])
			}
		}
	}
	for _, g := range p.Guides {
		description, err := guideFrontMatter(g.Name, p.files[g.File])
		if err != nil {
			return err
		}
		if guideName(g.File) != g.Name || used[g.File] || description != g.Description {
			return invalidPlugin("guide %q does not match its file", g.Name)
		}
		used[g.File] = true
	}
	if len(used) == 0 {
		return invalidPlugin("the plugin has no context fragments and no guides for CtxFerry to use")
	}
	if len(used) != len(p.files) {
		return invalidPlugin("the plugin holds files that it does not use")
	}
	if size := p.mostCharacters(); size > PluginTextLimit {
		return Fail("size-limit", fmt.Sprintf("the plugin's always-on text can reach %d characters, counting %d for each setting it inserts; the limit is %d. Move some of it to a guide", size, pluginSettingLimit, PluginTextLimit))
	}
	return nil
}

// pluginText refuses text a reviewer could not see as the agent reads it.
func pluginText(file, text string) error {
	if !utf8.ValidString(text) {
		return invalidPlugin("%s must be UTF-8 text", file)
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' || hiddenRune(r) {
			return invalidPlugin("%s contains the hidden character %U", file, r)
		}
	}
	if strings.Contains(strings.ToLower(text), "<!-- ctxferry") {
		return invalidPlugin("%s imitates a CtxFerry marker", file)
	}
	if strings.TrimSpace(text) == "" {
		return invalidPlugin("%s is empty", file)
	}
	return nil
}

// hiddenRune reports a separator or format character that a reader would not
// see. The joiners of emoji and some scripts are fine.
func hiddenRune(r rune) bool {
	return r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d'
}

// guideFrontMatter reads a guide's description. Its name must be its
// directory's, as the Agent Skills format requires.
func guideFrontMatter(name, text string) (string, error) {
	invalid := invalidPlugin("skills/%s/SKILL.md must start with YAML front matter that holds `name: %s` and a description", name, name)
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok || !validSkillName(name) {
		return "", invalid
	}
	head, _, ok := strings.Cut(rest, "\n---\n")
	var meta struct{ Name, Description string }
	if !ok || yaml.Unmarshal([]byte(head), &meta) != nil || meta.Name != name || strings.TrimSpace(meta.Description) == "" {
		return "", invalid
	}
	return strings.Join(strings.Fields(meta.Description), " "), nil
}

func (p pluginContent) digest() string {
	raw, err := json.Marshal(struct {
		Name, Version, Description string
		Settings                   map[string]PluginSetting
		Context                    []PluginFragment
		Files                      map[string]string
	}{p.Name, p.Version, p.Description, p.Settings, p.Context, p.files})
	if err != nil {
		panic(err) // Plain strings, maps and slices always encode.
	}
	return digest(raw)
}

// render is the plugin's always-on text with the given fragments.
func (p pluginContent) render(fragments []PluginFragment, settings map[string]string) string {
	if len(fragments)+len(p.Guides) == 0 {
		return ""
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "### %s\n\n", p.Name)
	for _, f := range fragments {
		text := pluginPlaceholder.ReplaceAllStringFunc(p.files[f.File], func(m string) string {
			if value := settings[m[2:len(m)-2]]; value != "" {
				return value
			}
			return m
		})
		b.WriteString(strings.TrimSpace(text) + "\n\n")
	}
	for _, g := range p.Guides {
		fmt.Fprintf(&b, "- Guide, `ctxferry plugin read %s/%s`: %s\n", p.Name, g.Name, oneLineText(g.Description, 200))
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// mostCharacters is the longest the always-on text can get: every fragment,
// with the longest value in each setting. Checking this once, when the package
// is read, means no later setting or update can push a plugin over its limit.
func (p pluginContent) mostCharacters() int {
	longest := map[string]string{}
	for name := range p.Settings {
		longest[name] = strings.Repeat("x", pluginSettingLimit)
	}
	return characters(p.render(p.Context, longest))
}

// matching returns the fragments whose conditions hold on this device.
func (p pluginContent) matching(tags []string, settings map[string]string) []PluginFragment {
	out := []PluginFragment{}
	for _, f := range p.Context {
		missing := slices.ContainsFunc(f.When.DeviceTags, func(t string) bool { return !slices.Contains(tags, t) }) ||
			slices.ContainsFunc(f.When.Settings, func(s string) bool { return settings[s] == "" })
		if !missing {
			out = append(out, f)
		}
	}
	return out
}
