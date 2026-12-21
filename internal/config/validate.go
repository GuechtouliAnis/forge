// internal/config/validate.go

package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/repo"
	"github.com/pelletier/go-toml/v2"
)

// Validation severity levels — same scale as `forge env check`.
const (
	SevWarn  = 1
	SevError = 2
)

// ValidationIssue is a single problem found in a .forge.toml file.
type ValidationIssue struct {
	Severity int
	Key      string // dotted path, e.g. "git.add.max_file_size_mb"
	Line     int    // 0 when the position is unknown
	Message  string
}

// ValidationResult is the output of Validate.
type ValidationResult struct {
	Path   string // resolved .forge.toml path, "" if none found
	Issues []ValidationIssue
}

// Validate locates .forge.toml (same upward lookup as Load) and checks it for
// syntax errors, unknown keys (typos), wrong types, and invalid values.
// If explicitPath is set, that file is validated instead of searching.
func Validate(startDir, explicitPath string) (*ValidationResult, error) {
	path := explicitPath
	if path == "" {
		var err error
		if path, err = locateConfig(startDir); err != nil {
			return nil, err
		}
		if path == "" {
			return &ValidationResult{}, nil
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	res := &ValidationResult{Path: path, Issues: ValidateBytes(data)}
	return res, nil
}

// locateConfig resolves the .forge.toml path, tolerating casing variants.
func locateConfig(startDir string) (string, error) {
	dir, found, err := findConfigDir(startDir)
	if err != nil {
		return "", err
	}
	if found {
		return filepath.Join(dir, ".forge.toml"), nil
	}
	name, err := repo.ResolveCaseInsensitive(dir, ".forge.toml")
	if err != nil || name == "" {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// ValidateBytes runs every check against raw TOML. Pure — no I/O.
func ValidateBytes(data []byte) []ValidationIssue {
	lines := keyLines(data)
	var issues []ValidationIssue

	// 1. Syntax / types / unknown keys via strict decoding.
	cfg := defaults()
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err := dec.Decode(cfg)

	var strict *toml.StrictMissingError
	var decErr *toml.DecodeError
	switch {
	case err == nil:
	case errors.As(err, &strict):
		// Known keys were still decoded — value checks below remain meaningful.
		for _, e := range strict.Errors {
			row, _ := e.Position()
			k := strings.Join(e.Key(), ".")
			issues = append(issues, ValidationIssue{
				Severity: SevError, Key: k, Line: row,
				Message: "unknown key" + suggestKey(k),
			})
		}
	case errors.As(err, &decErr):
		row, _ := decErr.Position()
		return append(issues, ValidationIssue{
			Severity: SevError, Key: strings.Join(decErr.Key(), "."), Line: row,
			Message: "syntax error: " + decErr.Error(),
		})
	default:
		// Type mismatch (e.g. a string where a number is expected).
		return append(issues, ValidationIssue{Severity: SevError, Message: err.Error()})
	}

	// 2. Value checks on the decoded config.
	for _, issue := range checkValues(cfg) {
		issue.Line = lines[issue.Key]
		issues = append(issues, issue)
	}

	sort.SliceStable(issues, func(i, j int) bool {
		a, b := issues[i], issues[j]
		if a.Line == 0 || b.Line == 0 {
			return a.Line != 0 // positioned issues first
		}
		return a.Line < b.Line
	})
	return issues
}

// keyLines maps "table.key" to the line it is defined on. Best effort:
// tracks [table] headers and `key =` lines; good enough for reporting.
func keyLines(data []byte) map[string]int {
	out := map[string]int{}
	table := ""
	scanner := bufio.NewScanner(bytes.NewReader(data))
	n := 0
	for scanner.Scan() {
		n++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			end := strings.Index(line, "]")
			if end > 0 {
				table = strings.TrimSpace(strings.Trim(line[:end], "[]"))
			}
			continue
		}
		k, _, found := strings.Cut(line, "=")
		k = strings.Trim(strings.TrimSpace(k), `"'`)
		if !found || k == "" || strings.ContainsAny(k, " \t") {
			continue
		}
		full := k
		if table != "" {
			full = table + "." + k
		}
		if _, ok := out[full]; !ok {
			out[full] = n
		}
	}
	return out
}

// FormatValidationIssue renders an issue as `[level] - file:line - key: message`.
func FormatValidationIssue(path string, issue ValidationIssue) string {
	prefix := "[warn] "
	if issue.Severity == SevError {
		prefix = "[error]"
	}
	loc := path
	if issue.Line > 0 {
		loc = fmt.Sprintf("%s:%d", path, issue.Line)
	}
	if issue.Key == "" {
		return fmt.Sprintf("%s - %s - %s", prefix, loc, issue.Message)
	}
	return fmt.Sprintf("%s - %s - %s: %s", prefix, loc, issue.Key, issue.Message)
}
