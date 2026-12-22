// internal/env/check_test.go

package env

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/GuechtouliAnis/forge/internal/config"
)

func checkText(t *testing.T, text string, level int, cfg config.EnvCheck) []CheckIssue {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.MaxConsBlanks = -1
	issues, err := CheckEnv(path, filepath.Join(dir, ".env.example"), level, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return issues
}

func TestCheckUnquotedSpaces(t *testing.T) {
	const line = "SS_DB_DRIVER={ODBC Driver 18 for SQL Server}\n"

	got := checkText(t, line, LevelWarn, config.EnvCheck{})
	if len(got) != 1 || got[0].Severity != LevelWarn {
		t.Errorf("want one warning, got %+v", got)
	}
	if got := checkText(t, line, LevelError, config.EnvCheck{}); len(got) != 0 {
		t.Errorf("errors only: want nothing, got %+v", got)
	}
	if got := checkText(t, line, LevelWarn, config.EnvCheck{IgnoreCodes: []string{"unquoted_spaces"}}); len(got) != 0 {
		t.Errorf("ignored code: want nothing, got %+v", got)
	}
	if got := checkText(t, "A=\"has spaces\"\nB=plain # a comment\n", LevelWarn, config.EnvCheck{}); len(got) != 0 {
		t.Errorf("quoted or commented: want nothing, got %+v", got)
	}
}

func TestCheckUnclosedQuoteIsStillAnError(t *testing.T) {
	got := checkText(t, "A=\"oops\n", LevelError, config.EnvCheck{})
	if len(got) != 1 || got[0].Severity != LevelError {
		t.Errorf("want one error, got %+v", got)
	}
}
