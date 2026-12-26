// internal/repo/init_test.go

package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GuechtouliAnis/forge/internal/global"
)

// home prepares personal settings with one extra template, PLAN.md.
func home(t *testing.T, config string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(global.EnvDir, dir)
	files := map[string]string{"config.toml": config, "templates/PLAN.md": "# Plan for {project-name}\n"}
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCreateRepo(t *testing.T) {
	home(t, "[user]\nauthor = \"Jane Doe\"\nlicense = \"apache\"\n[repo.init]\ntemplates = [\"PLAN.md\", \"readme.md\"]\n")
	path := filepath.Join(t.TempDir(), "demo")
	if err := CreateRepo(path, "go", ""); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"README.md": "# demo", "LICENSE": "Apache", ".gitignore": "", "CHANGELOG.md": "Unreleased", "PLAN.md": "# Plan for demo",
	} {
		data, err := os.ReadFile(filepath.Join(path, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s: want %q, got %v\n%s", name, want, err, data)
		}
	}
	out, err := exec.Command("git", "-C", path, "ls-files", "--cached").Output()
	if err != nil || !strings.Contains(string(out), "README.md") {
		t.Errorf("files must be staged: %v %s", err, out)
	}
}

func TestCreateRepoStopsBeforeCreatingAnything(t *testing.T) {
	home(t, "[user]\nauthor = \"a\"\n[repo.init]\ntemplates = [\"MISSING.md\"]\n")
	path := filepath.Join(t.TempDir(), "demo")
	if err := CreateRepo(path, "", ""); err == nil {
		t.Error("a missing template must be an error")
	}
	if err := CreateRepo(path, "cobol", ""); err == nil {
		t.Error("an unknown language must be an error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("nothing must be created after an error")
	}
}
