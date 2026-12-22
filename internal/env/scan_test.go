// internal/env/scan_test.go

package env

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/GuechtouliAnis/forge/internal/config"
)

func keysOf(us []Usage) map[string]bool {
	m := map[string]bool{}
	for _, u := range us {
		m[u.Key] = u.HasDefault
	}
	return m
}

func TestExtractUsagesPython(t *testing.T) {
	src := `import os
from os import getenv, environ
DB = os.getenv("DATABASE_URL")
PORT = os.getenv('PORT', "8000")
KEY = os.environ["SECRET_KEY"]
MODE = os.environ.get("APP_MODE", "dev")
TOK = getenv("HF_TOKEN")
# OLD = os.getenv("LEGACY_KEY")
`
	got := keysOf(ExtractUsages(LangPython, "a.py", []byte(src)))
	want := map[string]bool{"DATABASE_URL": false, "PORT": true, "SECRET_KEY": false, "APP_MODE": true, "HF_TOKEN": false}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, d := range want {
		if gd, ok := got[k]; !ok || gd != d {
			t.Errorf("%s: got (default=%v, found=%v), want default=%v", k, gd, ok, d)
		}
	}
}

func TestExtractUsagesGo(t *testing.T) {
	src := `package main
var a = os.Getenv("API_URL")
v, ok := os.LookupEnv("OPTIONAL")
// x := os.Getenv("DEAD")
`
	got := keysOf(ExtractUsages(LangGo, "a.go", []byte(src)))
	if d, ok := got["API_URL"]; !ok || d {
		t.Errorf("API_URL: want found without default")
	}
	if d, ok := got["OPTIONAL"]; !ok || !d {
		t.Errorf("OPTIONAL: LookupEnv should count as default")
	}
	if _, ok := got["DEAD"]; ok {
		t.Errorf("commented-out usage should be skipped")
	}
}

func TestExtractUsagesJS(t *testing.T) {
	src := "const a = process.env.API_KEY;\n" +
		"const b = process.env.PORT || 3000;\n" +
		"const c = process.env['REGION'] ?? 'eu';\n" +
		"const d = import.meta.env.VITE_URL;\n" +
		"if (import.meta.env.DEV) {}\n" +
		"const { DB_HOST, DB_USER: user, DB_PASS = 'x', ...rest } = process.env;\n"
	got := keysOf(ExtractUsages(LangJS, "a.ts", []byte(src)))
	want := map[string]bool{"API_KEY": false, "PORT": true, "REGION": true, "VITE_URL": false,
		"DB_HOST": false, "DB_USER": false, "DB_PASS": true}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, d := range want {
		if gd, ok := got[k]; !ok || gd != d {
			t.Errorf("%s: got (default=%v, found=%v), want default=%v", k, gd, ok, d)
		}
	}
}

func TestExtractUsagesCompose(t *testing.T) {
	src := `services:
  db:
    image: postgres:${PG_VERSION:-16}
    environment:
      POSTGRES_PASSWORD: ${PG_PASSWORD:?required}
      LITERAL: $${NOT_A_VAR}
      USER: ${PG_USER}
`
	got := keysOf(ExtractUsages(LangCompose, "compose.yml", []byte(src)))
	want := map[string]bool{"PG_VERSION": true, "PG_PASSWORD": false, "PG_USER": false}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, d := range want {
		if got[k] != d {
			t.Errorf("%s: default=%v, want %v", k, got[k], d)
		}
	}
}

func TestDetectLang(t *testing.T) {
	cases := map[string]Lang{
		"app/main.py": LangPython, "cmd/x.go": LangGo, "src/a.tsx": LangJS,
		"docker-compose.prod.yml": LangCompose, "compose.yaml": LangCompose,
		".github/workflows/ci.yml": LangNone, "README.md": LangNone,
	}
	for path, want := range cases {
		if got := DetectLang(path); got != want {
			t.Errorf("%s: got %v, want %v", path, got, want)
		}
	}
}

func TestIsExcluded(t *testing.T) {
	pats := []string{"tests", "*_test.go", "scripts/*.py"}
	cases := map[string]bool{
		"tests/test_db.py": true, "internal/env/scan_test.go": true,
		"scripts/seed.py": true, "app/main.py": false, "scripts/sub/x.py": false,
	}
	for path, want := range cases {
		if got := IsExcluded(path, pats); got != want {
			t.Errorf("%s: got %v, want %v", path, got, want)
		}
	}
}

func TestIsExcludedDirectoryForms(t *testing.T) {
	for _, p := range []string{"tests", "tests/", "tests/*", "tests/**", "./tests"} {
		for path, want := range map[string]bool{
			"tests/a.py": true, "tests/unit/deep/b.py": true, "app/main.py": false, "tests_util.py": false,
		} {
			if got := IsExcluded(path, []string{p}); got != want {
				t.Errorf("pattern %q, path %s: got %v, want %v", p, path, got, want)
			}
		}
	}
}

func TestMatchesAny(t *testing.T) {
	if !MatchesAny("AWS_REGION", []string{"AWS_*"}) || MatchesAny("DB_URL", []string{"AWS_*"}) {
		t.Error("glob matching broken")
	}
}

func TestScanEnvEndToEnd(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("app/main.py", "import os\nA = os.getenv('DATABASE_URL')\nB = os.getenv('REDIS_URL')\nC = os.getenv('LOG_LEVEL', 'info')\nH = os.getenv('HOME')\n")
	write("node_modules/lib/x.js", "process.env.SHOULD_BE_SKIPPED\n")
	write(".env", "DATABASE_URL=postgres://x\n# REDIS_URL=redis://x\nOLD_KEY=1\n")
	write(".env.example", "DATABASE_URL=\n")

	res, err := ScanEnv(context.Background(), ScanOptions{
		Root: dir, EnvPath: filepath.Join(dir, ".env"), ExamplePath: filepath.Join(dir, ".env.example"),
		Level: LevelWarn, Cfg: config.EnvScan{},
	})
	if err != nil {
		t.Fatal(err)
	}

	type key struct{ code, k string }
	got := map[key]int{}
	for _, i := range res.Issues {
		got[key{i.Code, i.Key}] = i.Severity
	}
	want := map[key]int{
		{ScanCommentedKey, "REDIS_URL"}:   LevelError,
		{ScanMissingKey, "LOG_LEVEL"}:     LevelWarn, // has default
		{ScanMissingExample, "REDIS_URL"}: LevelWarn,
		{ScanMissingExample, "LOG_LEVEL"}: LevelWarn,
		{ScanUnusedKey, "OLD_KEY"}:        LevelWarn,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	for k, sev := range want {
		if got[k] != sev {
			t.Errorf("%v: severity %d, want %d", k, got[k], sev)
		}
	}
	if res.Issues[0].Severity != LevelError {
		t.Error("errors should sort first")
	}
}
