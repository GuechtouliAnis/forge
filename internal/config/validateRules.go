// internal/config/validateRules.go

package config

import (
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
)

// Valid ignore_codes per command. Kept here (not in internal/env) because
// internal/env imports config — importing back would create a cycle.
var (
	EnvCheckCodes = []string{
		"empty_value", "trailing_whitespace", "consecutive_blank_lines",
		"commented_key_has_value", "example_conformity", "example_has_value",
		"file_ends_with_blank", "lowercase_key", "unquoted_spaces",
	}
	EnvScanCodes = []string{"missing_key", "commented_key", "missing_example", "unused_key"}

	// ReportSections are the sections `forge report` can skip.
	ReportSections = []string{"config", "env", "files", "git", "safety", "release"}
)

var (
	envKeyRe       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	placeholderRe  = regexp.MustCompile(`\{([^{}]*)\}`)
	knownPlacehold = map[string]bool{"domain": true, "message": true}
)

// checkValues validates decoded values. Line numbers are filled by the caller.
func checkValues(c *Config) []ValidationIssue {
	v := &validator{}

	// ——— env ———
	v.nonEmpty("env.default_file", c.Env.DefaultFile)
	v.nonEmpty("env.example_file", c.Env.ExampleFile)
	if c.Env.DefaultFile != "" && filepath.Clean(c.Env.DefaultFile) == filepath.Clean(c.Env.ExampleFile) {
		v.err("env.example_file", "same file as env.default_file — `forge env example` would overwrite your .env")
	}
	v.oneOf("env.add.line_ending", c.Env.Add.LineEnding, "lf", "crlf")
	v.oneOf("env.example.invalid_keys", c.Env.Example.InvalidKeys, "warn", "skip", "include")

	// env.check
	ck := c.Env.Check
	v.oneOf("env.check.check_level", ck.CheckLevel, "warn", "error")
	v.codes("env.check.ignore_codes", ck.IgnoreCodes, EnvCheckCodes)
	v.dupes("env.check.ignore_keys", ck.IgnoreKeys)
	v.dupes("env.check.required_keys", ck.RequiredKeys)
	for _, k := range ck.RequiredKeys {
		if !envKeyRe.MatchString(k) {
			v.err("env.check.required_keys", fmt.Sprintf("%q is not a valid env key name", k))
		}
		for _, ig := range ck.IgnoreKeys {
			if ig == k {
				// ignored keys are skipped before being recorded, so the
				// required check can never see them
				v.err("env.check.required_keys", fmt.Sprintf("%q is also in ignore_keys — it will always be reported missing", k))
			}
		}
	}
	if ck.MaxConsBlanks < -1 {
		v.err("env.check.max_consecutive_blanks", fmt.Sprintf("must be -1 (disabled) or >= 0, got %d", ck.MaxConsBlanks))
	}

	// env.scan
	sc := c.Env.Scan
	v.oneOf("env.scan.check_level", sc.CheckLevel, "warn", "error")
	v.codes("env.scan.ignore_codes", sc.IgnoreCodes, EnvScanCodes)
	v.globs("env.scan.ignore_keys", sc.IgnoreKeys)
	v.globs("env.scan.exclude", sc.Exclude)
	v.dupes("env.scan.ignore_keys", sc.IgnoreKeys)

	// ——— git.add ———
	ga := c.Git.Add
	switch {
	case ga.MaxFileSize < -1:
		v.err("git.add.max_file_size_mb", fmt.Sprintf("must be -1 (disabled) or > 0, got %d", ga.MaxFileSize))
	case ga.MaxFileSize == 0:
		v.warn("git.add.max_file_size_mb", "0 flags every non-empty file — use -1 to disable the check")
	}
	v.oneOf("git.add.on_file_size_violation", ga.OnFileSizeViolation, "warn", "skip", "fail")
	v.globs("git.add.blocklist_patterns", ga.BlocklistPatterns)
	for _, p := range ga.BlocklistPatterns {
		if strings.Contains(p, "/") {
			v.warn("git.add.blocklist_patterns", fmt.Sprintf("%q contains '/' but patterns match base names only — it will never match", p))
		}
	}

	// ——— git.clean ———
	gc := c.Git.Clean
	v.nonNegative("git.clean.stale_days", gc.StaleDays)
	v.nonNegative("git.clean.commits_behind", gc.CommitsBehind)
	if gc.StaleDays == 0 && gc.CommitsBehind == 0 {
		v.warn("git.clean.stale_days", "stale_days and commits_behind are both 0 — `forge git clean` will never flag a branch")
	}
	if gc.FetchTimeoutSeconds <= 0 {
		v.warn("git.clean.fetch_timeout", fmt.Sprintf("%d is ignored — falls back to 30 seconds", gc.FetchTimeoutSeconds))
	}
	v.nonNegative("git.clean.max_workers", gc.MaxWorkers)
	v.nonEmptyEntries("git.clean.protected_branches", gc.ProtectedBranches)
	v.dupes("git.clean.protected_branches", gc.ProtectedBranches)

	// ——— git.commit ———
	cm := c.Git.Commit
	if cm.Format != "" {
		if !strings.Contains(cm.Format, "{message}") {
			v.warn("git.commit.format", "has no {message} placeholder — message_max_length cannot be enforced")
		}
		for _, m := range placeholderRe.FindAllStringSubmatch(cm.Format, -1) {
			if !knownPlacehold[m[1]] {
				v.err("git.commit.format", fmt.Sprintf("unknown placeholder {%s} — valid: {domain}, {message}", m[1]))
			}
		}
		if strings.Contains(cm.Format, "{domain}") {
			valid := 0
			for _, d := range cm.Domains {
				if strings.TrimSpace(d) != "" {
					valid++
				}
			}
			if valid == 0 {
				v.err("git.commit.domain", "format contains {domain} but no domains are defined — every commit will be rejected")
			}
		}
	}
	if len(cm.Domains) > 1 {
		v.nonEmptyEntries("git.commit.domain", cm.Domains)
	}
	if cm.DomainCaseSensitive {
		v.dupes("git.commit.domain", cm.Domains)
	} else {
		lower := make([]string, len(cm.Domains))
		for i, d := range cm.Domains {
			lower[i] = strings.ToLower(d)
		}
		v.dupes("git.commit.domain", lower)
	}
	v.nonNegative("git.commit.message_max_length", cm.MessageMaxLen)
	v.oneOf("git.commit.staged_ignored_files_mode", cm.StagedIgnoredFilesMode, "warn", "block")

	// ——— report ———
	v.oneOf("report.check_level", c.Report.CheckLevel, "warn", "error")
	v.known("report.skip", "section", c.Report.Skip, ReportSections)
	v.dupes("report.skip", c.Report.Skip)
	v.nonEmptyEntries("report.required_files", c.Report.RequiredFiles)
	v.dupes("report.required_files", c.Report.RequiredFiles)

	return v.issues
}

// validator accumulates issues with small, reusable checks.
type validator struct{ issues []ValidationIssue }

func (v *validator) add(sev int, key, msg string) {
	v.issues = append(v.issues, ValidationIssue{Severity: sev, Key: key, Message: msg})
}
func (v *validator) err(key, msg string)  { v.add(SevError, key, msg) }
func (v *validator) warn(key, msg string) { v.add(SevWarn, key, msg) }

func (v *validator) oneOf(key, val string, allowed ...string) {
	for _, a := range allowed {
		if val == a {
			return
		}
	}
	v.err(key, fmt.Sprintf("invalid value %q — want %s", val, quoteJoin(allowed)))
}

func (v *validator) nonEmpty(key, val string) {
	if strings.TrimSpace(val) == "" {
		v.err(key, "must not be empty — an empty value overrides the default")
	}
}

func (v *validator) nonNegative(key string, n int) {
	if n < 0 {
		v.err(key, fmt.Sprintf("must be >= 0, got %d", n))
	}
}

func (v *validator) nonEmptyEntries(key string, list []string) {
	for _, s := range list {
		if strings.TrimSpace(s) == "" {
			v.warn(key, "contains an empty entry")
			return
		}
	}
}

func (v *validator) dupes(key string, list []string) {
	seen := map[string]bool{}
	for _, s := range list {
		if seen[s] {
			v.warn(key, fmt.Sprintf("duplicate entry %q", s))
		}
		seen[s] = true
	}
}

func (v *validator) codes(key string, list, valid []string) {
	v.known(key, "code", list, valid)
}

// known reports entries that are not in valid, suggesting the closest one.
func (v *validator) known(key, what string, list, valid []string) {
	for _, c := range list {
		ok := false
		for _, x := range valid {
			if c == x {
				ok = true
				break
			}
		}
		if !ok {
			msg := fmt.Sprintf("unknown %s %q", what, c)
			if s := closest(c, valid); s != "" {
				msg += fmt.Sprintf(" — did you mean %q?", s)
			}
			v.err(key, msg)
		}
	}
}

func (v *validator) globs(key string, list []string) {
	for _, p := range list {
		if _, err := filepath.Match(p, ""); err != nil {
			v.err(key, fmt.Sprintf("invalid glob pattern %q", p))
		}
	}
}

func quoteJoin(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(q, " | ")
}

// ——— typo suggestions ———

// knownKeys lists every valid dotted key, derived from the Config struct so
// it never drifts from what the decoder accepts.
func knownKeys() []string {
	var out []string
	var walk func(t reflect.Type, prefix string)
	walk = func(t reflect.Type, prefix string) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name := f.Tag.Get("toml")
			if name == "" {
				name = strings.ToLower(f.Name) // go-toml matches untagged fields case-insensitively
			}
			full := name
			if prefix != "" {
				full = prefix + "." + name
			}
			if f.Type.Kind() == reflect.Struct {
				walk(f.Type, full)
			} else {
				out = append(out, full)
			}
		}
	}
	walk(reflect.TypeOf(Config{}), "")
	return out
}

// suggestKey returns " — did you mean "x"?" for a likely typo, else "".
func suggestKey(unknown string) string {
	if s := closest(unknown, knownKeys()); s != "" {
		return fmt.Sprintf(" — did you mean %q?", s)
	}
	return ""
}

// closest returns the candidate within a small edit distance, or "".
func closest(s string, candidates []string) string {
	best, bestD := "", 4
	for _, c := range candidates {
		if d := levenshtein(s, c); d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
