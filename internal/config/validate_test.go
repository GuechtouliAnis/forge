// internal/config/validate_test.go

package config

import (
	"os"
	"strings"
	"testing"
)

func findIssue(issues []ValidationIssue, key, contains string) *ValidationIssue {
	for i := range issues {
		if issues[i].Key == key && strings.Contains(issues[i].Message, contains) {
			return &issues[i]
		}
	}
	return nil
}

func TestValidateShippedFilesAreClean(t *testing.T) {
	for _, p := range []string{"templates/.forge.toml.template", "../../.forge.toml"} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range ValidateBytes(data) {
			if i.Severity == SevError {
				t.Errorf("%s: unexpected error: %s: %s", p, i.Key, i.Message)
			}
		}
	}
}

func TestValidateUnknownKeySuggestion(t *testing.T) {
	src := "[git.add]\nmax_file_sise_mb = 5\n"
	issues := ValidateBytes([]byte(src))
	i := findIssue(issues, "git.add.max_file_sise_mb", "did you mean \"git.add.max_file_size_mb\"")
	if i == nil {
		t.Fatalf("missing typo suggestion: %+v", issues)
	}
	if i.Line != 2 {
		t.Errorf("line = %d, want 2", i.Line)
	}
}

func TestValidateUnknownTable(t *testing.T) {
	issues := ValidateBytes([]byte("[git.comit]\nformat = \"x\"\n"))
	if findIssue(issues, "git.comit", "unknown key") == nil && findIssue(issues, "git.comit.format", "unknown key") == nil {
		t.Fatalf("unknown table not reported: %+v", issues)
	}
}

func TestValidateValues(t *testing.T) {
	src := `
[env]
default_file = ".env"
example_file = ".env"

[env.check]
check_level = "warning"
ignore_codes = ["empty_valu"]
ignore_keys = ["DB_URL"]
required_keys = ["DB_URL", "1BAD"]

[env.scan]
exclude = ["[bad"]

[git.add]
max_file_size_mb = -5
on_file_size_violation = "wran"
blocklist_patterns = ["secrets/*.pem"]

[git.clean]
stale_days = 0
commits_behind = 0

[git.commit]
format = "[{domain}] {msg}"
domain = [""]
staged_ignored_files_mode = "prompt"
`
	issues := ValidateBytes([]byte(src))
	want := []struct{ key, contains string }{
		{"env.example_file", "same file"},
		{"env.check.check_level", "invalid value"},
		{"env.check.ignore_codes", `did you mean "empty_value"`},
		{"env.check.required_keys", "always be reported missing"},
		{"env.check.required_keys", "not a valid env key"},
		{"env.scan.exclude", "invalid glob"},
		{"git.add.max_file_size_mb", "must be -1"},
		{"git.add.on_file_size_violation", "invalid value"},
		{"git.add.blocklist_patterns", "base names only"},
		{"git.clean.stale_days", "never flag"},
		{"git.commit.format", "unknown placeholder {msg}"},
		{"git.commit.format", "no {message}"},
		{"git.commit.domain", "every commit will be rejected"},
		{"git.commit.staged_ignored_files_mode", "invalid value"},
	}
	for _, w := range want {
		if findIssue(issues, w.key, w.contains) == nil {
			t.Errorf("missing issue %s ~ %q", w.key, w.contains)
		}
	}
	if i := findIssue(issues, "git.add.on_file_size_violation", ""); i == nil || i.Line != 17 {
		t.Errorf("line mapping wrong: %+v", i)
	}
}

func TestValidateTypeAndSyntaxErrors(t *testing.T) {
	if issues := ValidateBytes([]byte("[git.add]\nmax_file_size_mb = \"ten\"\n")); len(issues) == 0 || issues[0].Severity != SevError {
		t.Errorf("type mismatch not reported: %+v", issues)
	}
	issues := ValidateBytes([]byte("[git.add\nx = 1\n"))
	if len(issues) == 0 || !strings.Contains(issues[0].Message, "syntax error") {
		t.Errorf("syntax error not reported: %+v", issues)
	}
}

func TestValidateReport(t *testing.T) {
	issues := ValidateBytes([]byte("[report]\ncheck_level = \"all\"\nskip = [\"fils\"]\n"))
	if findIssue(issues, "report.check_level", "invalid value") == nil {
		t.Errorf("bad check_level not reported: %+v", issues)
	}
	if findIssue(issues, "report.skip", `unknown section "fils" — did you mean "files"`) == nil {
		t.Errorf("unknown section not reported: %+v", issues)
	}
}

func TestValidateEmptyFileIsClean(t *testing.T) {
	if issues := ValidateBytes(nil); len(issues) != 0 {
		t.Errorf("empty config should be valid (defaults): %+v", issues)
	}
}

// Every setting must appear in the file `forge config new` creates.
func TestTemplateListsEverySetting(t *testing.T) {
	data, err := os.ReadFile("templates/.forge.toml.template")
	if err != nil {
		t.Fatal(err)
	}
	shown := keyLines(data)
	for _, k := range knownKeys() {
		if _, ok := shown[k]; !ok {
			t.Errorf("%s is missing from .forge.toml.template", k)
		}
	}
}
