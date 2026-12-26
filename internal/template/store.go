// internal/template/store.go

// Package template manages scaffold files: the ones built into forge and the
// user's own, which take priority over a built-in one of the same name.
package template

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/global"
	"github.com/GuechtouliAnis/forge/internal/repo/templates"
)

// maxSize keeps generated or binary files from being saved by mistake.
const maxSize = 1024 * 1024

// Reserved names are subcommands of `forge template`.
var Reserved = []string{"new", "ls", "list", "edit", "reset", "rm", "path", "help"}

// builtin describes a scaffold file shipped with forge.
type builtin struct {
	name     string
	fallback string            // version used when none is given
	order    []string          // versions in display order
	files    map[string]string // version -> path in templates.FS
	aliases  map[string]string // other spellings of a version
	names    []string          // other spellings of the name, lowercase
	replaces []string          // existing files that count as this one
}

var builtins = []builtin{
	{
		name: "README.md", order: []string{""},
		files:    map[string]string{"": "readme/template.readme"},
		names:    []string{"readme"},
		replaces: []string{"README.md", "README"},
	},
	{
		name: "CHANGELOG.md", order: []string{""},
		files:    map[string]string{"": "changelog/template.changelog"},
		names:    []string{"changelog"},
		replaces: []string{"CHANGELOG.md", "CHANGELOG"},
	},
	{
		name: "LICENSE", fallback: "mit", order: []string{"mit", "apache", "gpl", "agpl", "bsd"},
		files: map[string]string{
			"mit": "licenses/mit.license", "apache": "licenses/apache.license", "gpl": "licenses/gpl.license",
			"agpl": "licenses/agpl.license", "bsd": "licenses/bsd.license",
		},
		names:    []string{"license.md"},
		replaces: []string{"LICENSE", "LICENSE.md"},
	},
	{
		name: ".gitignore", fallback: "generic", order: []string{"generic", "go", "python"},
		files: map[string]string{
			"generic": "gitignore/generic.gitignore", "go": "gitignore/go.gitignore", "python": "gitignore/python.gitignore",
		},
		aliases:  map[string]string{"py": "python", "golang": "go"},
		names:    []string{"gitignore"},
		replaces: []string{".gitignore"},
	},
}

// findBuiltin returns the built-in template with the given name, or nil.
func findBuiltin(name string) *builtin {
	for i, b := range builtins {
		if strings.EqualFold(b.name, name) || slices.Contains(b.names, strings.ToLower(name)) {
			return &builtins[i]
		}
	}
	return nil
}

// Ref identifies one version of one template.
type Ref struct {
	Name    string
	Version string // "" when the template has a single version
}

// String renders a Ref for messages: "PLAN.md" or "LICENSE (mit)".
func (r Ref) String() string {
	if r.Version == "" {
		return r.Name
	}
	return fmt.Sprintf("%s (%s)", r.Name, r.Version)
}

// fileName is how a Ref is stored in the templates folder.
func (r Ref) fileName() string {
	if r.Version == "" {
		return r.Name
	}
	return r.Name + "@" + r.Version
}

// builtinPath returns where the Ref lives in templates.FS, if it is built in.
func (r Ref) builtinPath() (string, bool) {
	b := findBuiltin(r.Name)
	if b == nil {
		return "", false
	}
	p, ok := b.files[r.Version]
	return p, ok
}

// IsBuiltin reports whether forge ships this exact template version.
func (r Ref) IsBuiltin() bool {
	_, ok := r.builtinPath()
	return ok
}

var (
	versionRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	badCharsRe = regexp.MustCompile(`[<>:"/\\|?*@{}\x00-\x1f]`)
	deviceRe   = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)
)

// checkName rejects names that are subcommands or that some system could not
// store, so a templates folder can be shared between machines.
func checkName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("a file name is required")
	case slices.Contains(Reserved, strings.ToLower(name)):
		return fmt.Errorf("%q is a `forge template` command and cannot be a template name", name)
	case strings.ContainsAny(name, `/\`):
		return fmt.Errorf("%q must be a file name, not a path", name)
	case strings.HasPrefix(name, "-"), badCharsRe.MatchString(name), deviceRe.MatchString(name),
		strings.HasSuffix(name, "."), strings.TrimSpace(name) != name:
		return fmt.Errorf("%q is not a valid file name on every system", name)
	}
	return nil
}

// ParseRef turns user input into a Ref. Names match case-insensitively, and
// "NAME@version" is accepted as an alternative to a separate version. Without
// a version, a built-in template uses its default one (for LICENSE, the
// license set in the personal config).
func ParseRef(name, version string) (Ref, error) {
	if n, v, ok := strings.Cut(name, "@"); ok && version == "" && v != "" {
		name, version = n, v
	}
	if err := checkName(name); err != nil {
		return Ref{}, err
	}
	version = strings.ToLower(version)
	if version != "" && !versionRe.MatchString(version) {
		return Ref{}, fmt.Errorf("%q is not a valid version name: use letters, digits, '.', '_' and '-'", version)
	}

	b := findBuiltin(name)
	if b == nil {
		for _, r := range userRefs() { // keep the casing it was saved with
			if strings.EqualFold(r.Name, name) {
				name = r.Name
				break
			}
		}
		return Ref{name, version}, nil
	}

	if version == "" && b.name == "LICENSE" {
		cfg, err := global.Load()
		if err != nil {
			return Ref{}, err
		}
		version = strings.ToLower(cfg.User.License)
		if version != "" && !versionRe.MatchString(version) {
			return Ref{}, fmt.Errorf("user.license %q in your personal config is not a valid license name", version)
		}
	}
	if version == "" {
		version = b.fallback
	}
	if a, ok := b.aliases[version]; ok {
		version = a
	}
	return Ref{b.name, version}, nil
}

// userRefs lists the templates in the user's folder. Files whose name could
// not have been created by forge, such as .git or editor backups, are ignored.
func userRefs() []Ref {
	dir, err := global.TemplatesDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var refs []Ref
	for _, e := range entries {
		// Stat follows symlinks, which dotfile managers use
		if info, err := os.Stat(filepath.Join(dir, e.Name())); err != nil || !info.Mode().IsRegular() {
			continue
		}
		name, version, _ := strings.Cut(e.Name(), "@")
		if checkName(name) != nil || (version != "" && !versionRe.MatchString(version)) ||
			strings.HasSuffix(e.Name(), "~") || strings.HasSuffix(e.Name(), tmpSuffix) {
			continue
		}
		refs = append(refs, Ref{name, version})
	}
	return refs
}

// userPath returns where the user's copy of a Ref is or would be stored.
func userPath(r Ref) (string, error) {
	dir, err := global.TemplatesDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, r.fileName()), nil
}

// HasUserCopy reports whether the user saved their own version of a Ref.
func HasUserCopy(r Ref) bool {
	p, err := userPath(r)
	if err != nil {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// load returns the content of a template, the user's copy first, and the
// permissions a copy should get.
func load(r Ref) ([]byte, fs.FileMode, error) {
	if p, err := userPath(r); err == nil {
		data, err := os.ReadFile(p)
		if err == nil {
			mode := fs.FileMode(0o644)
			if info, err := os.Stat(p); err == nil && info.Mode()&0o111 != 0 {
				mode = 0o755
			}
			return data, mode, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, 0, err
		}
	}
	if p, ok := r.builtinPath(); ok {
		data, err := templates.FS.ReadFile(p)
		return data, 0o644, err
	}
	return nil, 0, notFound(r)
}

// notFound explains what is available instead of a missing template.
func notFound(r Ref) error {
	for _, e := range List() {
		if !strings.EqualFold(e.Name, r.Name) {
			continue
		}
		var have []string
		for _, v := range e.Versions {
			if v.Version != "" {
				have = append(have, v.Version)
			}
		}
		switch {
		case r.Version == "":
			return fmt.Errorf("%s needs a version: %s", r.Name, strings.Join(have, ", "))
		case len(have) == 0:
			return fmt.Errorf("%s has no %q version", r.Name, r.Version)
		default:
			return fmt.Errorf("%s has no %q version, available: %s", r.Name, r.Version, strings.Join(have, ", "))
		}
	}
	return fmt.Errorf("no template named %q, see `forge template ls`", r.Name)
}

// Check returns an error if the template does not exist.
func Check(r Ref) error {
	_, _, err := load(r)
	return err
}

// save stores content as the user's copy, creating the settings on first use.
func save(r Ref, content []byte, mode fs.FileMode) error {
	if len(content) > maxSize {
		return fmt.Errorf("%s is larger than 1 MB, too large for a template", r)
	}
	created, err := global.Ensure()
	if err != nil {
		return err
	}
	if created {
		if p, err := global.ConfigPath(); err == nil {
			fmt.Printf("[template]: created your personal config at %s\n", p)
		}
	}
	p, err := userPath(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return writeFile(p, content, mode)
}

// remove deletes the user's copy of a template.
func remove(r Ref) error {
	p, err := userPath(r)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

const tmpSuffix = ".forge-tmp"

// writeFile replaces path in one step, so a failure never leaves half a file.
func writeFile(path string, content []byte, mode fs.FileMode) error {
	tmp := path + tmpSuffix
	_ = os.Remove(tmp) // left over from an interrupted run
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// VersionInfo is one version of a listed template.
type VersionInfo struct {
	Version string
	Builtin bool
	Yours   bool
}

// Entry is one template in the list.
type Entry struct {
	Name     string
	Versions []VersionInfo
}

// List returns every template: the built-in ones, then the user's own.
func List() []Entry {
	var out []Entry
	index := map[string]int{}
	for _, b := range builtins {
		e := Entry{Name: b.name}
		for _, v := range b.order {
			e.Versions = append(e.Versions, VersionInfo{Version: v, Builtin: true})
		}
		index[strings.ToLower(b.name)] = len(out)
		out = append(out, e)
	}

	refs := userRefs()
	sort.Slice(refs, func(i, j int) bool {
		if a, b := strings.ToLower(refs[i].Name), strings.ToLower(refs[j].Name); a != b {
			return a < b
		}
		return refs[i].Version < refs[j].Version
	})
	for _, r := range refs {
		key := strings.ToLower(r.Name)
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key] = i
			out = append(out, Entry{Name: r.Name})
		}
		if j := slices.IndexFunc(out[i].Versions, func(v VersionInfo) bool { return v.Version == r.Version }); j >= 0 {
			out[i].Versions[j].Yours = true
		} else {
			out[i].Versions = append(out[i].Versions, VersionInfo{Version: r.Version, Yours: true})
		}
	}
	return out
}

// FormatList renders the list as aligned columns.
func FormatList(entries []Entry) string {
	width := 0
	for _, e := range entries {
		width = max(width, len(e.Name))
	}
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "%-*s  %s\n", width, e.Name, describe(e))
	}
	return b.String()
}

// describe summarizes where a template and its versions come from.
func describe(e Entry) string {
	if len(e.Versions) == 1 && e.Versions[0].Version == "" {
		switch v := e.Versions[0]; {
		case v.Builtin && v.Yours:
			return "yours (replaces built-in)"
		case v.Builtin:
			return "built-in"
		default:
			return "yours"
		}
	}
	var parts []string
	for _, v := range e.Versions {
		name := v.Version
		if name == "" {
			name = "default"
		}
		if v.Yours {
			name += " (yours)"
		}
		parts = append(parts, name)
	}
	source := "yours"
	if e.Versions[0].Builtin {
		source = "built-in"
	}
	return fmt.Sprintf("%s: %s", source, strings.Join(parts, ", "))
}
