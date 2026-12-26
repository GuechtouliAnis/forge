// internal/report/reportChecks.go

package report

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/config"
	"github.com/GuechtouliAnis/forge/internal/env"
	gitAdd "github.com/GuechtouliAnis/forge/internal/git/add"
	gitClean "github.com/GuechtouliAnis/forge/internal/git/clean"
)

// ——— env ———

// checkEnv summarizes `forge env check` and `forge env scan`. On a fresh clone
// or in CI there is no .env, so the scan falls back to the example file.
func (r *Result) checkEnv(ctx context.Context, dir string, cfg config.EnvConfig) {
	envPath := resolve(dir, cfg.DefaultFile)
	examplePath := resolve(dir, cfg.ExampleFile)
	scanAgainst, scanName, scanHint := envPath, cfg.DefaultFile, "forge env scan"

	switch {
	case exists(envPath):
		issues, err := env.CheckEnv(envPath, examplePath, envLevel(cfg.Check.CheckLevel), cfg.Check)
		if err != nil {
			r.add("env", Error, err.Error(), "")
			break
		}
		errs, warns := 0, 0
		for _, i := range issues {
			if i.Severity == env.LevelError {
				errs++
			} else {
				warns++
			}
		}
		if errs+warns == 0 {
			r.add("env", OK, cfg.DefaultFile+" is valid", "")
		} else {
			r.addCounts("env", cfg.DefaultFile, errs, warns, "forge env check")
		}
	case exists(examplePath):
		scanAgainst, scanName = examplePath, cfg.ExampleFile
		scanHint = "forge env scan -f " + cfg.ExampleFile
		r.add("env", OK, fmt.Sprintf("no %s here, comparing code with %s", cfg.DefaultFile, cfg.ExampleFile), "")
	default:
		r.add("env", Skip, fmt.Sprintf("no %s or %s", cfg.DefaultFile, cfg.ExampleFile), "")
		return
	}

	res, err := env.ScanEnv(ctx, env.ScanOptions{
		Root: dir, EnvPath: scanAgainst, ExamplePath: examplePath,
		Level: envLevel(cfg.Scan.CheckLevel), Cfg: cfg.Scan,
	})
	if err != nil {
		r.add("env", Error, err.Error(), "")
		return
	}

	counts := map[string]int{}
	worst := OK
	for _, i := range res.Issues {
		counts[i.Code]++
		if i.Severity == env.LevelError {
			worst = Error
		} else if worst == OK {
			worst = Warn
		}
	}
	if len(res.Issues) == 0 {
		r.add("env", OK, fmt.Sprintf("%s used in code, no issues", plural(res.KeysUsed, "key")), "")
		return
	}

	var parts []string
	for _, c := range []struct{ code, text string }{
		{env.ScanMissingKey, "missing from " + scanName},
		{env.ScanCommentedKey, "commented out in " + scanName},
		{env.ScanMissingExample, "missing from " + cfg.ExampleFile},
		{env.ScanUnusedKey, "unused"},
	} {
		if n := counts[c.code]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, c.text))
		}
	}
	r.add("env", worst, "keys: "+strings.Join(parts, ", "), scanHint)
}

func envLevel(s string) int {
	if s == "error" {
		return env.LevelError
	}
	return env.LevelWarn
}

func resolve(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// ——— files ———

// knownFiles holds the accepted names and the generating command for the
// standard files. Keys and names are lowercase.
var knownFiles = map[string]struct {
	hint     string
	accepted []string
}{
	"readme":     {"forge template README.md", []string{"readme"}},
	"license":    {"forge template LICENSE", []string{"license", "licence", "copying", "unlicense"}},
	"changelog":  {"forge template CHANGELOG.md", []string{"changelog", "changes", "history"}},
	".gitignore": {"forge template .gitignore", []string{".gitignore"}},
}

// checkFiles looks for report.required_files at the root. Matching is
// case-insensitive. A name without an extension accepts any (LICENSE,
// license.md); a name with one must match fully (PLAN.md). An entry
// containing a slash is a path relative to the root (docs/PLAN.md).
func (r *Result) checkFiles(root string, required []string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		r.add("files", Error, err.Error(), "")
		return
	}
	found := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		found[name] = true
		if stem := strings.TrimSuffix(name, filepath.Ext(name)); stem != "" {
			found[stem] = true
		}
	}

	var present []string
	missing := 0
	for _, name := range required {
		if strings.TrimSpace(name) == "" {
			continue
		}
		lower := strings.ToLower(name)
		known, isKnown := knownFiles[lower]

		ok := found[lower]
		for _, a := range known.accepted {
			ok = ok || found[a]
		}
		if strings.Contains(name, "/") {
			ok = exists(filepath.Join(root, filepath.FromSlash(name)))
		}
		if ok {
			present = append(present, name)
			continue
		}
		missing++
		hint := ""
		if isKnown {
			hint = known.hint
		}
		r.add("files", Warn, "no "+name, hint)
	}

	switch {
	case missing > 0:
	case len(present) == 0:
		r.add("files", Skip, "no required files configured", "")
	default:
		r.add("files", OK, strings.Join(present, ", ")+" present", "")
	}
}

// ——— git ———

func (r *Result) checkGit(ctx context.Context, root string, cfg config.GitClean) {
	if out, err := gitOut(ctx, root, "status", "--porcelain"); err != nil {
		r.add("git", Error, "could not read git status", "")
	} else if out == "" {
		r.add("git", OK, "working tree is clean", "")
	} else {
		r.add("git", Warn, plural(strings.Count(out, "\n")+1, "uncommitted change"), "git status")
	}

	if _, err := gitOut(ctx, root, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		r.add("git", Skip, "no commits yet", "")
		return
	}

	r.checkUpstream(ctx, root)

	stale, err := gitClean.StaleBranches(ctx, cfg)
	switch {
	case err != nil:
		r.add("git", Error, "could not evaluate branches", "forge git clean")
	case len(stale) == 0:
		r.add("git", OK, "no stale branches", "")
	default:
		names := make([]string, len(stale))
		for i, b := range stale {
			names[i] = b.Name
		}
		r.add("git", Warn, fmt.Sprintf("%s: %s", plural(len(stale), "stale branch"), listSome(names)), "forge git clean")
	}
}

// checkUpstream compares the current branch with its upstream, as of the last fetch.
func (r *Result) checkUpstream(ctx context.Context, root string) {
	branch, _ := gitOut(ctx, root, "branch", "--show-current")
	if branch == "" {
		return // detached HEAD, normal in CI
	}
	out, err := gitOut(ctx, root, "rev-list", "--left-right", "--count", "@{upstream}...HEAD")
	if err != nil {
		if remotes, _ := gitOut(ctx, root, "remote"); remotes != "" {
			r.add("git", Warn, fmt.Sprintf("%s has no upstream branch", branch), "git push -u")
		}
		return
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return
	}
	behind, _ := strconv.Atoi(fields[0])
	ahead, _ := strconv.Atoi(fields[1])
	if ahead > 0 {
		r.add("git", Warn, fmt.Sprintf("%s has %s", branch, plural(ahead, "unpushed commit")), "git push")
	}
	if behind > 0 {
		r.add("git", Warn, fmt.Sprintf("%s is %s behind its upstream", branch, plural(behind, "commit")), "git pull")
	}
	if ahead == 0 && behind == 0 {
		r.add("git", OK, branch+" matches its upstream as of the last fetch", "")
	}
}

// ——— safety ———

// checkSafety looks for tracked files that `forge git add` would have refused,
// plus private keys, which matter even when no blocklist is configured.
func (r *Result) checkSafety(ctx context.Context, root, configDir string, cfg *config.Config) {
	out, err := gitOut(ctx, root, "ls-files", "-z")
	if err != nil {
		r.add("safety", Error, "could not list tracked files", "")
		return
	}

	var envFiles, envVariants, keys, blocked, large []string
	for _, f := range strings.Split(out, "\x00") {
		if f == "" {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(f))
		switch {
		case gitAdd.IsHardcodedBlock(f, cfg.Env.DefaultFile):
			envFiles = append(envFiles, f)
		case isPrivateKey(path):
			keys = append(keys, f)
		case isEnvVariant(f, cfg.Env.ExampleFile):
			envVariants = append(envVariants, f)
		default:
			if ok, _ := gitAdd.MatchesBlocklist(f, cfg.Git.Add.BlocklistPatterns); ok {
				blocked = append(blocked, f)
			}
		}
		if limit := cfg.Git.Add.MaxFileSize; limit >= 0 {
			if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() &&
				info.Size() > int64(limit)*1024*1024 {
				large = append(large, f)
			}
		}
	}

	before := len(r.Findings)
	report := func(s Status, files []string, what, hint string) {
		if len(files) > 0 {
			r.add("safety", s, what+": "+listSome(files), hint)
		}
	}
	report(Error, envFiles, "env file tracked by git", "git rm --cached, then rotate its secrets")
	report(Error, keys, "private key tracked by git", "git rm --cached, then replace the key")
	report(Warn, envVariants, "env variant tracked by git", "check that it holds no secrets")
	report(Warn, blocked, "tracked but matches blocklist_patterns", "")
	report(Warn, large, fmt.Sprintf("tracked files over %d MB", cfg.Git.Add.MaxFileSize), "")

	// An existing .env that is neither tracked nor ignored is one
	// `git add .` away from being committed.
	if len(envFiles) == 0 && exists(resolve(configDir, cfg.Env.DefaultFile)) {
		// run from configDir: a symlinked path is not always seen as inside root
		if _, err := gitOut(ctx, configDir, "check-ignore", "-q", cfg.Env.DefaultFile); err != nil {
			r.add("safety", Warn, cfg.Env.DefaultFile+" is not in .gitignore", "")
		}
	}

	if len(r.Findings) == before {
		r.add("safety", OK, "no secrets or blocked files tracked", "")
	}
}

// isEnvVariant matches .env.prod, .env.local and similar, but not templates.
func isEnvVariant(path, exampleFile string) bool {
	base := strings.ToLower(filepath.Base(path))
	if !strings.HasPrefix(base, ".env.") || base == strings.ToLower(filepath.Base(exampleFile)) {
		return false
	}
	for _, s := range []string{"example", "sample", "template", "dist"} {
		if strings.Contains(base, s) {
			return false
		}
	}
	return true
}

// isPrivateKey checks the content of files that are named like keys, so
// public certificates and unrelated .key files are not reported.
func isPrivateKey(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	switch filepath.Ext(base) {
	case ".pem", ".key", ".ppk":
	default:
		switch base {
		case "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa":
		default:
			return false
		}
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head, _ := io.ReadAll(io.LimitReader(f, 64*1024))
	return bytes.Contains(head, []byte("PRIVATE KEY-----")) || bytes.HasPrefix(head, []byte("PuTTY-User-Key-File"))
}
