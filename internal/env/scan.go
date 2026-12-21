// internal/env/scan.go

package env

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"sync"

	"github.com/GuechtouliAnis/forge/internal/config"
)

// Scan issue codes — usable in [env.scan] ignore_codes.
const (
	ScanMissingKey     = "missing_key"     // used in code, absent from .env
	ScanCommentedKey   = "commented_key"   // used in code, commented out in .env
	ScanMissingExample = "missing_example" // used in code, absent from .env.example
	ScanUnusedKey      = "unused_key"      // defined in .env, never referenced in code
)

// builtinIgnoredKeys are set by the OS, shell, or CI — never expected in .env.
var builtinIgnoredKeys = []string{
	"PATH", "HOME", "USER", "USERNAME", "SHELL", "PWD", "OLDPWD", "TERM", "LANG", "LC_*",
	"TZ", "TMPDIR", "TMP", "TEMP", "HOSTNAME", "EDITOR", "PAGER", "CI", "DEBUG",
	"NODE_ENV", "GITHUB_*", "RUNNER_*", "GITLAB_*", "XDG_*",
	"VIRTUAL_ENV", "PYTHONPATH", "GOPATH", "GOROOT", "GOOS", "GOARCH",
}

// ScanOptions configures a scan run.
type ScanOptions struct {
	Root        string // directory to scan
	EnvPath     string // .env to compare against
	ExamplePath string // .env.example to compare against ("" disables)
	Level       int    // LevelWarn or LevelError
	Cfg         config.EnvScan
}

// ScanIssue is one finding, grouped per key.
type ScanIssue struct {
	Code     string
	Severity int
	Key      string
	Message  string
	File     string  // location shown first (code file or env file)
	Line     int     // line in File, 0 if none
	Usages   []Usage // all code references for the key
}

// ScanResult is the output of ScanEnv.
type ScanResult struct {
	Issues       []ScanIssue
	FilesScanned int
	KeysUsed     int
}

// ScanEnv scans source files for env var references and cross-checks them
// against the .env and .env.example files.
func ScanEnv(ctx context.Context, opts ScanOptions) (*ScanResult, error) {
	files, err := DiscoverFiles(ctx, opts.Root, opts.Cfg.Exclude)
	if err != nil {
		return nil, fmt.Errorf("could not list files in %s: %w", opts.Root, err)
	}

	envKeys, err := ParseEnvKeys(opts.EnvPath)
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %w", opts.EnvPath, err)
	}
	if !envKeys.Exists {
		return nil, fmt.Errorf("%s not found — use -f to point at another env file (e.g. -f .env.example in CI)", opts.EnvPath)
	}

	exampleKeys := EnvKeys{}
	checkExample := opts.ExamplePath != "" && filepath.Clean(opts.ExamplePath) != filepath.Clean(opts.EnvPath)
	if checkExample {
		if exampleKeys, err = ParseEnvKeys(opts.ExamplePath); err != nil {
			return nil, fmt.Errorf("could not read %s: %w", opts.ExamplePath, err)
		}
		checkExample = exampleKeys.Exists
	}

	usages := collectUsages(opts.Root, files)

	ignore := append(append([]string{}, builtinIgnoredKeys...), opts.Cfg.IgnoreKeys...)
	byKey := map[string][]Usage{}
	for _, u := range usages {
		if !MatchesAny(u.Key, ignore) {
			byKey[u.Key] = append(byKey[u.Key], u)
		}
	}

	res := &ScanResult{FilesScanned: len(files), KeysUsed: len(byKey)}
	add := func(issue ScanIssue) {
		if issue.Severity >= opts.Level && !contains(opts.Cfg.IgnoreCodes, issue.Code) {
			res.Issues = append(res.Issues, issue)
		}
	}

	for k, us := range byKey {
		first := us[0]
		allDefault := true
		for _, u := range us {
			if !u.HasDefault {
				allDefault = false
				break
			}
		}
		sev := LevelError
		suffix := ""
		if allDefault {
			sev = LevelWarn
			suffix = " (falls back to a default in code)"
		}

		if _, ok := envKeys.Active[k]; !ok {
			if line, commented := envKeys.Commented[k]; commented {
				add(ScanIssue{
					Code: ScanCommentedKey, Severity: sev, Key: k, Usages: us,
					File: opts.EnvPath, Line: line,
					Message: fmt.Sprintf("%q is commented out but used in %s:%d%s", k, first.File, first.Line, suffix),
				})
			} else {
				add(ScanIssue{
					Code: ScanMissingKey, Severity: sev, Key: k, Usages: us,
					File: first.File, Line: first.Line,
					Message: fmt.Sprintf("%q is used but not defined in %s%s", k, opts.EnvPath, suffix),
				})
			}
		}

		if checkExample {
			if _, ok := exampleKeys.Active[k]; !ok {
				add(ScanIssue{
					Code: ScanMissingExample, Severity: LevelWarn, Key: k, Usages: us,
					File: first.File, Line: first.Line,
					Message: fmt.Sprintf("%q is used but missing from %s", k, opts.ExamplePath),
				})
			}
		}
	}

	for k, line := range envKeys.Active {
		if _, used := byKey[k]; used || MatchesAny(k, opts.Cfg.IgnoreKeys) {
			continue
		}
		add(ScanIssue{
			Code: ScanUnusedKey, Severity: LevelWarn, Key: k,
			File: opts.EnvPath, Line: line,
			Message: fmt.Sprintf("%q is defined but not referenced in scanned code (a library may still read it)", k),
		})
	}

	sort.Slice(res.Issues, func(i, j int) bool {
		a, b := res.Issues[i], res.Issues[j]
		if a.Severity != b.Severity {
			return a.Severity > b.Severity
		}
		if a.Code != b.Code {
			return codeOrder[a.Code] < codeOrder[b.Code]
		}
		return a.Key < b.Key
	})
	return res, nil
}

var codeOrder = map[string]int{ScanMissingKey: 0, ScanCommentedKey: 1, ScanMissingExample: 2, ScanUnusedKey: 3}

// collectUsages reads and scans files concurrently. Output is sorted by
// file then line, so results are deterministic regardless of scheduling.
func collectUsages(root string, files []string) []Usage {
	workers := runtime.NumCPU() * 2
	if workers > 16 {
		workers = 16
	}

	jobs := make(chan string)
	results := make(chan []Usage)
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for rel := range jobs {
				data, ok := readSource(filepath.Join(root, rel))
				if !ok {
					continue
				}
				display := filepath.Join(root, rel)
				if u := ExtractUsages(DetectLang(rel), display, data); len(u) > 0 {
					results <- u
				}
			}
		}()
	}

	go func() {
		for _, f := range files {
			jobs <- f
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	var all []Usage
	for u := range results {
		all = append(all, u...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].File != all[j].File {
			return all[i].File < all[j].File
		}
		return all[i].Line < all[j].Line
	})
	return all
}

// MatchesAny reports whether key matches any glob pattern (e.g. "AWS_*").
func MatchesAny(key string, patterns []string) bool {
	for _, p := range patterns {
		if p == key {
			return true
		}
		if ok, _ := filepath.Match(p, key); ok {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
