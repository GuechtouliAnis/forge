// internal/report/report_test.go

package report

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// testRepo is a throwaway git repository; the test's cwd is set to its root.
type testRepo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *testRepo {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	r := &testRepo{t, dir}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.name", "t")
	r.git("config", "user.email", "t@example.com")
	r.git("config", "commit.gpgsign", "false")
	r.git("config", "tag.gpgsign", "false")
	return r
}

func (r *testRepo) git(args ...string) {
	r.t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r *testRepo) write(name, body string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *testRepo) commitAll(msg string) {
	r.git("add", "-A", "-f")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
}

func (r *testRepo) build(dir string) *Result {
	r.t.Helper()
	res, err := Build(context.Background(), dir)
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

func want(t *testing.T, r *Result, section string, s Status, contains string) {
	t.Helper()
	for _, f := range r.Findings {
		if f.Section == section && f.Status == s && strings.Contains(f.Message, contains) {
			return
		}
	}
	t.Errorf("missing [%s] %s ~ %q in:\n%s", section, s, contains, Format(r, false))
}

func (r *testRepo) healthy() {
	r.write("README.md", "# x\n")
	r.write("LICENSE", "MIT\n")
	r.write(".gitignore", ".env\n")
	r.write("CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n\n## [1.0.0] - 2026-01-01\n\n### Added\n- x\n")
	r.write("main.py", "import os\nA = os.getenv('API_KEY')\n")
	r.write(".env.example", "API_KEY=\n")
	r.commitAll("init")
	r.git("tag", "v1.0.0")
}

func TestHealthyRepo(t *testing.T) {
	r := newRepo(t)
	r.healthy()
	r.write(".env", "API_KEY=abc\n")
	res := r.build(r.dir)
	if res.Count(Error)+res.Count(Warn) != 0 {
		t.Errorf("want a clean report, got:\n%s", Format(res, false))
	}
}

func TestFreshCloneUsesExample(t *testing.T) {
	r := newRepo(t)
	r.healthy()
	r.write("main.py", "import os\nA = os.getenv('NOT_DOCUMENTED')\n")
	want(t, r.build(r.dir), "env", Error, "1 missing from .env.example")
}

func TestUnhealthyRepo(t *testing.T) {
	r := newRepo(t)
	r.write(".forge.toml", "[env.check]\ncheck_levl = \"warn\"\n[git.add]\nmax_file_size_mb = 1\nblocklist_patterns = [\"*.sql\"]\n")
	r.write(".env", "A=1\n")
	r.write(".env.prod", "A=1\n")
	r.write("dump.sql", "x\n")
	r.write("big.bin", strings.Repeat("x", 2*1024*1024))
	r.write("certs/private.pem", "-----BEGIN RSA PRIVATE KEY-----\n")
	r.write("certs/public.pem", "-----BEGIN CERTIFICATE-----\n")
	r.write("main.go", "package main\nvar a = os.Getenv(\"MISSING\")\n")
	r.commitAll("init")
	r.write("new.txt", "x")

	res := r.build(r.dir)
	want(t, res, "config", Error, "1 error")
	want(t, res, "env", Error, "1 missing from .env")
	want(t, res, "files", Warn, "no LICENSE")
	want(t, res, "git", Warn, "1 uncommitted change")
	want(t, res, "safety", Error, "env file tracked by git: .env")
	want(t, res, "safety", Error, "private key tracked by git: certs/private.pem")
	want(t, res, "safety", Warn, ".env.prod")
	want(t, res, "safety", Warn, "dump.sql")
	want(t, res, "safety", Warn, "big.bin")
	want(t, res, "release", Skip, "no tags")
	if strings.Contains(Format(res, false), "public.pem") {
		t.Error("a public certificate must not be reported")
	}
}

func TestUnignoredEnv(t *testing.T) {
	r := newRepo(t)
	r.healthy()
	r.write(".gitignore", "*.log\n")
	r.write(".env", "API_KEY=abc\n")
	want(t, r.build(r.dir), "safety", Warn, "not in .gitignore")
}

func TestStaleBranchAndSubdirectory(t *testing.T) {
	r := newRepo(t)
	r.healthy()
	r.git("branch", "old-feature")
	for i := 0; i < 10; i++ {
		r.commitAll("more")
	}
	r.write("sub/.keep", "")
	r.commitAll("sub")
	t.Chdir(filepath.Join(r.dir, "sub"))
	res := r.build(filepath.Join(r.dir, "sub"))
	want(t, res, "git", Warn, "1 stale branch: old-feature")
	want(t, res, "files", OK, "README")
	want(t, res, "release", Warn, "11 commits since v1.0.0, but [Unreleased] is empty")
}

func TestUnpushed(t *testing.T) {
	r := newRepo(t)
	r.healthy()
	remote := t.TempDir()
	r.git("init", "-q", "--bare", remote)
	r.git("remote", "add", "origin", remote)
	want(t, r.build(r.dir), "git", Warn, "no upstream")
	r.git("push", "-q", "-u", "origin", "main")
	want(t, r.build(r.dir), "git", OK, "matches its upstream")
	r.commitAll("local")
	want(t, r.build(r.dir), "git", Warn, "1 unpushed commit")
}

func TestBrokenConfigStillReports(t *testing.T) {
	r := newRepo(t)
	r.healthy()
	r.write(".forge.toml", "[env\n")
	res := r.build(r.dir)
	want(t, res, "config", Error, "1 error")
	want(t, res, "files", OK, "README")
}

func TestOutsideGitAndEmptyRepo(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	res, err := Build(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	want(t, res, "git", Skip, "not a git repository")

	r := newRepo(t)
	want(t, r.build(r.dir), "git", Skip, "no commits yet")
}

func TestReportConfig(t *testing.T) {
	r := newRepo(t)
	r.healthy()
	r.write("docs/API.md", "x\n")
	r.write(".forge.toml", `[report]
check_level = "error"
skip = ["release", "git"]
required_files = ["readme", "LICENSE", "PLAN.md", "docs/API.md"]
`)
	res := r.build(r.dir)
	want(t, res, "files", Warn, "no PLAN.md")
	if res.Count(Warn) != 1 {
		t.Errorf("want only the PLAN.md warning, got %+v", res.Findings)
	}
	for _, f := range res.Findings {
		if f.Section == "release" || f.Section == "git" {
			t.Errorf("skipped section still reported: %+v", f)
		}
	}
	out := Format(res, false)
	if strings.Contains(out, "no PLAN.md") {
		t.Errorf("check_level = error must hide warnings:\n%s", out)
	}
	if !strings.Contains(out, "skipped by .forge.toml: git, release") {
		t.Errorf("skipped sections must be listed:\n%s", out)
	}
}

func TestParseChangelog(t *testing.T) {
	got := parseChangelog("# Changelog\n\n## [Unreleased]\n### Added\n- a\n  - nested\n- \n### Fixed\n* b\n\n## [1.2.0] - 2026-01-01\n- c\n\n## [1.1.0]\n")
	if got.Latest != "1.2.0" || got.Unreleased != 2 {
		t.Errorf("got %+v", got)
	}
}
