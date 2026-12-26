// internal/template/template_test.go

package template

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GuechtouliAnis/forge/internal/global"
)

// setup isolates a test from the real settings, git identity and terminal.
// Returns the target folder.
func setup(t *testing.T, answers string) string {
	t.Helper()
	t.Setenv(global.EnvDir, filepath.Join(t.TempDir(), "forge"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", os.TempDir())
	old := stdin
	stdin = bufio.NewReader(strings.NewReader(answers))
	t.Cleanup(func() { stdin = old })
	return t.TempDir()
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func ref(t *testing.T, name, version string) Ref {
	t.Helper()
	r, err := ParseRef(name, version)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func settings(t *testing.T, body string) {
	t.Helper()
	p, err := global.ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	write(t, p, body)
}

// addTemplate saves a user template from text.
func addTemplate(t *testing.T, r Ref, body string) {
	t.Helper()
	if err := save(r, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseRef(t *testing.T) {
	setup(t, "")
	for _, c := range []struct{ name, version, want string }{
		{"readme.md", "", "README.md"}, {"README", "", "README.md"},
		{".gitignore", "", ".gitignore (generic)"}, {".gitignore", "golang", ".gitignore (go)"},
		{".gitignore", "PY", ".gitignore (python)"}, {"license", "", "LICENSE (mit)"},
		{"LICENSE@apache", "", "LICENSE (apache)"}, {"PLAN.md", "API", "PLAN.md (api)"},
	} {
		if got := ref(t, c.name, c.version).String(); got != c.want {
			t.Errorf("%s %s: got %s, want %s", c.name, c.version, got, c.want)
		}
	}
	for _, bad := range []string{"", "ls", "RESET", "../x", `a\b`, "a/b", "..", ".", "a:b", "con", "NUL.txt", "a.", " a", "-x"} {
		if _, err := ParseRef(bad, ""); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
	if _, err := ParseRef("PLAN.md", "../x"); err == nil {
		t.Error("a version must not contain a path")
	}
}

func TestEveryBuiltinLoads(t *testing.T) {
	setup(t, "")
	for _, e := range List() {
		for _, v := range e.Versions {
			if data, _, err := load(Ref{e.Name, v.Version}); err != nil || len(data) == 0 {
				t.Errorf("%s %s: %d bytes, %v", e.Name, v.Version, len(data), err)
			}
		}
	}
}

func TestApplyFillsPlaceholders(t *testing.T) {
	dir := setup(t, "")
	settings(t, "[user]\nauthor = \"Jane {year} Doe\"\ngithub = \"jane\"\n")
	r := ref(t, "main.go", "")
	addTemplate(t, r, "{project-name} {author} {author-link} {date} {year}\nfmt.Println(map[string]int{}) {unknown} {{author}}\n")
	if done, err := Apply(r, ApplyOptions{Dir: dir, Project: "demo"}); err != nil || !done {
		t.Fatal(done, err)
	}
	now := time.Now()
	want := "demo Jane {year} Doe [Jane {year} Doe](https://github.com/jane) " + now.Format("2006-01-02 2006") +
		"\nfmt.Println(map[string]int{}) {unknown} {{author}}\n"
	if got := read(t, filepath.Join(dir, "main.go")); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestAuthorFallbacks(t *testing.T) {
	dir := setup(t, "Jane Mary Doe\n")
	if _, err := Apply(ref(t, "LICENSE", ""), ApplyOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "LICENSE")); !strings.Contains(got, "Jane Mary Doe") {
		t.Errorf("the full typed name must be used:\n%s", got)
	}

	dir = setup(t, "")
	if _, err := Apply(ref(t, "LICENSE", ""), ApplyOptions{Dir: dir}); err == nil {
		t.Error("no author anywhere must be an error, not an empty name")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("a failed copy must leave nothing behind")
	}
	if got := authorLink("Jane Doe", ""); got != "Jane Doe" {
		t.Errorf("a full name is not a GitHub username: %s", got)
	}
}

func TestApplyOverwrite(t *testing.T) {
	dir := setup(t, "n\ny\n")
	settings(t, "[user]\nauthor = \"a\"\n")
	r := ref(t, "LICENSE", "mit")
	write(t, filepath.Join(dir, "license.md"), "old")

	if done, err := Apply(r, ApplyOptions{Dir: dir}); err != nil || done {
		t.Fatalf("answering no must keep the file: %v %v", done, err)
	}
	if read(t, filepath.Join(dir, "license.md")) != "old" {
		t.Error("file changed after answering no")
	}
	if done, err := Apply(r, ApplyOptions{Dir: dir}); err != nil || !done {
		t.Fatal(done, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "LICENSE" {
		t.Errorf("want only LICENSE, got %v", entries)
	}
	// no terminal: never overwrite silently
	if done, _ := Apply(r, ApplyOptions{Dir: dir}); done {
		t.Error("without an answer the file must be kept")
	}
	if done, err := Apply(r, ApplyOptions{Dir: dir, Yes: true}); err != nil || !done {
		t.Error("Yes must overwrite without asking", err)
	}
}

func TestOverrideAndReset(t *testing.T) {
	dir := setup(t, "n\n")
	r := ref(t, "README.md", "")
	original, _, _ := load(r)
	src := filepath.Join(dir, "mine.md")
	write(t, src, "mine")

	if err := New(r, src, ""); err == nil {
		t.Error("new must refuse a built-in name")
	}
	if err := Edit(r, src, ""); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := load(r); string(got) != "mine" {
		t.Errorf("the user's copy must win, got %q", got)
	}
	if err := Remove(r, true); err == nil {
		t.Error("rm must refuse a built-in template")
	}
	if err := Reset(r, false); err != nil || !HasUserCopy(r) {
		t.Error("answering no must keep the user's copy", err)
	}
	if err := Reset(r, true); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := load(r); string(got) != string(original) {
		t.Error("reset must bring back the original")
	}
	if err := Reset(r, true); err != nil {
		t.Error("resetting an untouched template is not an error", err)
	}
}

func TestResetTouchesOneVersion(t *testing.T) {
	setup(t, "")
	goRef, pyRef := ref(t, ".gitignore", "go"), ref(t, ".gitignore", "python")
	addTemplate(t, goRef, "a")
	addTemplate(t, pyRef, "b")
	if err := Reset(goRef, true); err != nil {
		t.Fatal(err)
	}
	if HasUserCopy(goRef) || !HasUserCopy(pyRef) {
		t.Error("only the go version must be reset")
	}
}

func TestOwnTemplates(t *testing.T) {
	dir := setup(t, "")
	src := filepath.Join(dir, "p.md")
	write(t, src, "plan")
	r := ref(t, "PLAN.md", "")
	if err := New(r, src, ""); err != nil {
		t.Fatal(err)
	}
	if err := New(ref(t, "plan.md", ""), src, ""); err == nil {
		t.Error("a name differing only in case must count as existing")
	}
	if err := Reset(r, true); err == nil {
		t.Error("reset must refuse the user's own template")
	}
	if err := New(ref(t, ".gitignore", "rust"), src, ""); err != nil {
		t.Error("a new version of a built-in template must be allowed", err)
	}
	list := FormatList(List())
	for _, want := range []string{"PLAN.md", "generic, go, python, rust (yours)"} {
		if !strings.Contains(list, want) {
			t.Errorf("missing %q in:\n%s", want, list)
		}
	}
	if err := Remove(r, true); err != nil || HasUserCopy(r) {
		t.Error("rm failed", err)
	}
	if err := Remove(r, true); err == nil {
		t.Error("deleting a missing template must be an error")
	}
}

func TestVersionErrors(t *testing.T) {
	setup(t, "")
	addTemplate(t, ref(t, "PLAN.md", "api"), "x")
	for _, c := range []struct{ name, version, want string }{
		{"PLAN.md", "", "needs a version: api"},
		{"PLAN.md", "web", "available: api"},
		{".gitignore", "cobol", "available: generic, go, python"},
		{"README.md", "x", `has no "x" version`},
		{"NOPE.md", "", "forge template ls"},
	} {
		if err := Check(ref(t, c.name, c.version)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: got %v, want %q", c.name, c.version, err, c.want)
		}
	}
}

func TestListIgnoresForeignFiles(t *testing.T) {
	setup(t, "")
	addTemplate(t, ref(t, "PLAN.md", ""), "x")
	dir, _ := global.TemplatesDir()
	write(t, filepath.Join(dir, ".git", "HEAD"), "x")
	write(t, filepath.Join(dir, "PLAN.md~"), "x")
	write(t, filepath.Join(dir, "PLAN.md"+tmpSuffix), "x")
	if refs := userRefs(); len(refs) != 1 {
		t.Errorf("want only PLAN.md, got %v", refs)
	}
}

func TestLicenseFromSettings(t *testing.T) {
	setup(t, "")
	settings(t, "[user]\nlicense = \"Apache\"\n")
	if got := ref(t, "LICENSE", "").Version; got != "apache" {
		t.Errorf("got %s, want apache", got)
	}
	if got := ref(t, "LICENSE", "gpl").Version; got != "gpl" {
		t.Errorf("an explicit version must win, got %s", got)
	}
}

func TestEditorCommand(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "vim -n")
	for in, want := range map[string][]string{
		"":                                  {"vim", "-n"},
		"code":                              {"code", "--wait"},
		"codium -w":                         {"codium", "-w"},
		"nano":                              {"nano"},
		`"C:\Program Files\VS\Code.exe" -n`: {`C:\Program Files\VS\Code.exe`, "-n", "--wait"},
	} {
		got, err := editorCommand(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: got %q, %v, want %q", in, got, err, want)
		}
	}
}

func TestDefaultEditor(t *testing.T) {
	old := lookPath
	t.Cleanup(func() { lookPath = old })
	for _, c := range []struct {
		name, editor, ssh, installed, want string
	}{
		{"system-wide nano", "/run/current-system/sw/bin/nano", "", "codium nano", "codium --wait"},
		{"nothing set", "", "", "code nano notepad", "code --wait"},
		{"a real choice wins", "vim", "", "codium vim", "vim"},
		{"no code editor", "nano", "", "nano", "nano"},
		{"over SSH", "nano", "1.2.3.4", "codium nano", "nano"},
	} {
		t.Setenv("VISUAL", "")
		t.Setenv("DISPLAY", ":0")
		t.Setenv("EDITOR", c.editor)
		t.Setenv("SSH_CONNECTION", c.ssh)
		lookPath = func(name string) (string, error) {
			if slices.Contains(strings.Fields(c.installed), name) {
				return name, nil
			}
			return "", os.ErrNotExist
		}
		got, err := editorCommand("")
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

func TestChooseEditor(t *testing.T) {
	old := lookPath
	t.Cleanup(func() { lookPath = old })
	lookPath = func(name string) (string, error) {
		if name == "nano" || name == "codium" {
			return name, nil
		}
		return "", os.ErrNotExist
	}
	t.Setenv("VISUAL", "nano")
	for _, c := range []struct{ name, override, configured, want string }{
		{"flag wins", "nano", "codium", "nano"},
		{"flag gets --wait too", "codium", "nano", "codium --wait"},
		{"settings", "", "codium", "codium --wait"},
		{"invalid settings are skipped", "", "codiumm", "nano"},
		{"flag rescues invalid settings", "codium", "codiumm", "codium --wait"},
	} {
		got, err := chooseEditor(c.override, c.configured)
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, c.want)
		}
	}
	if _, err := chooseEditor("typo", "codium"); err == nil {
		t.Error("an unknown --editor must be an error, not silently replaced")
	}
}
