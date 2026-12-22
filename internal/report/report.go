// internal/report/report.go

// Package report builds the repo health report. It only summarizes: every
// rule lives in the package that owns it, and findings point at the command
// that gives the details.
package report

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/config"
)

// Status is the outcome of a single check.
type Status int

const (
	OK Status = iota
	Skip
	Warn
	Error
)

func (s Status) String() string {
	return [...]string{"ok", "skip", "warn", "error"}[s]
}

// Finding is one line of the report.
type Finding struct {
	Section string
	Status  Status
	Message string
	Hint    string // command that shows details or fixes the problem
}

// Result is the full report.
type Result struct {
	Root     string
	Findings []Finding

	ErrorsOnly bool     // report.check_level is "error"
	Skipped    []string // sections turned off by report.skip
}

// Count returns how many findings have the given status.
func (r *Result) Count(s Status) int {
	n := 0
	for _, f := range r.Findings {
		if f.Status == s {
			n++
		}
	}
	return n
}

func (r *Result) add(section string, s Status, msg, hint string) {
	r.Findings = append(r.Findings, Finding{Section: section, Status: s, Message: msg, Hint: hint})
}

// Build runs every check for the repository containing dir. Read-only and
// offline: nothing is fetched or modified. Outside a git repository, the
// git-based sections are skipped.
func Build(ctx context.Context, dir string) (*Result, error) {
	root, inGit := repoRoot(ctx, dir)
	r := &Result{Root: root}

	cfg, configDir, err := r.checkConfig(dir)
	if err != nil {
		return nil, err
	}
	if configDir == "" {
		configDir = root
	}

	r.ErrorsOnly = cfg.Report.CheckLevel == "error"
	skip := map[string]bool{}
	for _, s := range config.ReportSections { // keeps display order, drops unknown names
		if slices.Contains(cfg.Report.Skip, s) {
			skip[s] = true
			r.Skipped = append(r.Skipped, s)
		}
	}

	if skip["config"] {
		r.Findings = nil
	}
	if !skip["env"] {
		r.checkEnv(ctx, configDir, cfg.Env)
	}
	if !skip["files"] {
		r.checkFiles(root, cfg.Report.RequiredFiles)
	}

	if skip["git"] && skip["safety"] && skip["release"] {
		return r, ctx.Err()
	}
	if !inGit {
		r.add("git", Skip, "not a git repository", "")
		return r, ctx.Err()
	}

	if !skip["git"] {
		r.checkGit(ctx, root, cfg.Git.Clean)
	}
	if !skip["safety"] {
		r.checkSafety(ctx, root, configDir, cfg)
	}
	if !skip["release"] {
		r.checkRelease(ctx, root)
	}
	return r, ctx.Err()
}

// repoRoot returns the top level of the enclosing git work tree, or dir itself.
func repoRoot(ctx context.Context, dir string) (string, bool) {
	out, err := gitOut(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil || out == "" {
		return dir, false
	}
	return filepath.FromSlash(out), true
}

// gitOut runs a git command in dir and returns its output without the
// trailing newline.
func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimRight(string(out), "\n"), err
}

// checkConfig validates .forge.toml and returns the config used by the other
// checks. A file that cannot be decoded is reported, and defaults are used.
func (r *Result) checkConfig(dir string) (*config.Config, string, error) {
	res, err := config.Validate(dir, "")
	if err != nil {
		return nil, "", err
	}
	if res.Path == "" {
		r.add("config", OK, "no .forge.toml, using defaults", "")
		return config.Default(), "", nil
	}

	errs, warns := 0, 0
	for _, i := range res.Issues {
		if i.Severity == config.SevError {
			errs++
		} else {
			warns++
		}
	}
	if errs+warns == 0 {
		r.add("config", OK, ".forge.toml is valid", "")
	} else {
		r.addCounts("config", ".forge.toml", errs, warns, "forge config validate")
	}

	configDir := filepath.Dir(res.Path)
	cfg, err := config.Load(configDir)
	if err != nil {
		return config.Default(), configDir, nil // already reported above
	}
	return cfg, configDir, nil
}

// addCounts adds one finding summarizing a number of errors and warnings.
func (r *Result) addCounts(section, subject string, errs, warns int, hint string) {
	status := Warn
	if errs > 0 {
		status = Error
	}
	var parts []string
	if errs > 0 {
		parts = append(parts, plural(errs, "error"))
	}
	if warns > 0 {
		parts = append(parts, plural(warns, "warning"))
	}
	r.add(section, status, fmt.Sprintf("%s has %s", subject, strings.Join(parts, " and ")), hint)
}

// plural formats "1 error" / "2 errors", and handles "branch" and "entry".
func plural(n int, word string) string {
	switch {
	case n == 1:
	case strings.HasSuffix(word, "ch"):
		word += "es"
	case strings.HasSuffix(word, "ry"):
		word = strings.TrimSuffix(word, "y") + "ies"
	default:
		word += "s"
	}
	return fmt.Sprintf("%d %s", n, word)
}

// listSome joins up to three names, then says how many were left out.
func listSome(names []string) string {
	const limit = 3
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Format renders the report. errorsOnly hides everything below error, as does
// report.check_level = "error".
func Format(r *Result, errorsOnly bool) string {
	errorsOnly = errorsOnly || r.ErrorsOnly
	var b strings.Builder
	for _, f := range r.Findings {
		if errorsOnly && f.Status != Error {
			continue
		}
		fmt.Fprintf(&b, "%-10s %-6s %s", "["+f.Section+"]", f.Status, f.Message)
		if f.Hint != "" {
			fmt.Fprintf(&b, " (%s)", f.Hint)
		}
		b.WriteByte('\n')
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "[report]: %s, %s in %s\n",
		plural(r.Count(Error), "error"), plural(r.Count(Warn), "warning"), r.Root)
	if len(r.Skipped) > 0 {
		fmt.Fprintf(&b, "[report]: skipped by .forge.toml: %s\n", strings.Join(r.Skipped, ", "))
	}
	return b.String()
}
