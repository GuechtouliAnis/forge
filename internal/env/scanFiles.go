// internal/env/scanFiles.go

package env

import (
	"bufio"
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// maxScanFileSize skips generated bundles, fixtures and other huge files.
const maxScanFileSize = 2 * 1024 * 1024

// skipDirs are never walked when the scan root is not a git repository.
// Inside a repo, .gitignore already handles this via `git ls-files`.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, ".venv": true, "venv": true, "env": true,
	"__pycache__": true, "vendor": true, "dist": true, "build": true, ".next": true,
	".nuxt": true, ".svelte-kit": true, "target": true, ".tox": true, ".mypy_cache": true,
	".pytest_cache": true, ".forge": true,
}

// DiscoverFiles lists scannable source files under root, relative to root.
// In a git repo it uses tracked + untracked-but-not-ignored files, so
// .gitignore is respected. Otherwise it walks the tree, skipping skipDirs.
func DiscoverFiles(ctx context.Context, root string, exclude []string) ([]string, error) {
	files, err := gitListFiles(ctx, root)
	if err != nil {
		files, err = walkFiles(root)
		if err != nil {
			return nil, err
		}
	}

	var out []string
	for _, f := range files {
		if DetectLang(f) == LangNone || IsExcluded(f, exclude) {
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

func gitListFiles(ctx context.Context, root string) ([]string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, err
	}
	if err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--is-inside-work-tree").Run(); err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, "git", "-C", root, "ls-files", "-z", "-co", "--exclude-standard").Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			files = append(files, filepath.FromSlash(string(f)))
		}
	}
	return files, nil
}

func walkFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry — skip, don't abort the scan
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // skip symlinks, sockets, devices
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	return files, err
}

// IsExcluded reports whether a relative path matches any exclude pattern.
// A pattern matches the full relative path, the base name, or a leading
// directory prefix. "tests", "tests/", "tests/*" and "tests/**" all exclude
// everything under tests/, at any depth.
func IsExcluded(rel string, patterns []string) bool {
	slash := filepath.ToSlash(rel)
	base := filepath.Base(rel)
	for _, p := range patterns {
		p = strings.TrimPrefix(filepath.ToSlash(p), "./")
		p = strings.TrimSuffix(p, "/**")
		p = strings.TrimSuffix(p, "/*")
		p = strings.TrimSuffix(p, "/")
		if p == "" {
			continue
		}
		if ok, _ := path.Match(p, slash); ok {
			return true
		}
		if ok, _ := filepath.Match(p, base); ok {
			return true
		}
		if strings.HasPrefix(slash, p+"/") {
			return true
		}
	}
	return false
}

// readSource reads a file for scanning, skipping oversized and binary files.
func readSource(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxScanFileSize {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	head := data
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, false // binary
	}
	return data, true
}

// EnvKeys holds the keys declared in a .env-style file, with line numbers.
type EnvKeys struct {
	Exists    bool
	Active    map[string]int // KEY=value
	Commented map[string]int // # KEY=value
}

// ParseEnvKeys reads active and commented-out keys from a .env-style file.
// A missing file is not an error — Exists is false and both maps are empty.
func ParseEnvKeys(path string) (EnvKeys, error) {
	keys := EnvKeys{Active: map[string]int{}, Commented: map[string]int{}}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return keys, nil
		}
		return keys, err
	}
	keys.Exists = true

	scanner := bufio.NewScanner(bytes.NewReader(data))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		commented := false
		if strings.HasPrefix(line, "#") {
			commented = true
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
		line = strings.TrimPrefix(line, "export ")

		k, _, found := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !found || k == "" {
			continue
		}
		if vk := ValidateKey(k); vk == KeyInvalidChars || vk == KeyStartsWithDigit {
			continue // prose in a comment, not a key
		}

		if commented {
			if _, ok := keys.Commented[k]; !ok {
				keys.Commented[k] = lineNum
			}
		} else if _, ok := keys.Active[k]; !ok {
			keys.Active[k] = lineNum
		}
	}
	return keys, nil
}
