// internal/env/scanPatterns.go

package env

import (
	"bufio"
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
)

// Lang identifies how a source file is scanned for env var usages.
type Lang int

const (
	LangNone Lang = iota
	LangPython
	LangGo
	LangJS
	LangCompose
)

// Usage is a single reference to an environment variable found in source code.
type Usage struct {
	Key        string
	File       string
	Line       int
	HasDefault bool // a fallback is provided at the call site (getenv("X", "d"), X || "d", ${X:-d}, LookupEnv)
}

// DetectLang maps a file path to the scanner used for it. LangNone means skip.
func DetectLang(path string) Lang {
	base := strings.ToLower(filepath.Base(path))
	switch filepath.Ext(base) {
	case ".py":
		return LangPython
	case ".go":
		return LangGo
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts", ".vue", ".svelte":
		return LangJS
	case ".yml", ".yaml":
		// only compose files: docker compose reads .env natively, other YAML is noise
		if strings.HasPrefix(base, "docker-compose") || strings.HasPrefix(base, "compose") {
			return LangCompose
		}
	}
	return LangNone
}

// key is the identifier shape accepted inside every pattern.
const key = `([A-Za-z_][A-Za-z0-9_]*)`

// pattern pairs a regex with how a fallback value is detected for that match.
// Group 1 is always the key.
type pattern struct {
	re *regexp.Regexp
	// defaultGroup > 0: the match has a default if that group is non-empty.
	defaultGroup int
	// jsFallback: a default exists if the match is followed by `||` or `??`.
	jsFallback bool
	// alwaysDefault: the API itself handles absence (e.g. os.LookupEnv).
	alwaysDefault bool
	// skipKeys: framework built-ins exposed through this accessor.
	skipKeys map[string]bool
}

var (
	pyPatterns = []pattern{
		{re: regexp.MustCompile(`\b(?:os\.)?getenv\(\s*["']` + key + `["']\s*(,)?`), defaultGroup: 2},
		{re: regexp.MustCompile(`\b(?:os\.)?environ\.get\(\s*["']` + key + `["']\s*(,)?`), defaultGroup: 2},
		{re: regexp.MustCompile(`\b(?:os\.)?environ\[\s*["']` + key + `["']\s*\]`)},
	}

	goPatterns = []pattern{
		{re: regexp.MustCompile(`\bos\.Getenv\(\s*"` + key + `"\s*\)`)},
		{re: regexp.MustCompile(`\bos\.LookupEnv\(\s*"` + key + `"\s*\)`), alwaysDefault: true},
	}

	viteBuiltins = map[string]bool{"MODE": true, "BASE_URL": true, "PROD": true, "DEV": true, "SSR": true}

	jsPatterns = []pattern{
		{re: regexp.MustCompile(`\bprocess\.env\.` + key + `\b`), jsFallback: true},
		{re: regexp.MustCompile("\\bprocess\\.env\\[\\s*[\"'`]" + key + "[\"'`]\\s*\\]"), jsFallback: true},
		{re: regexp.MustCompile(`\bimport\.meta\.env\.` + key + `\b`), jsFallback: true, skipKeys: viteBuiltins},
		{re: regexp.MustCompile(`\bBun\.env\.` + key + `\b`), jsFallback: true},
		{re: regexp.MustCompile(`\bDeno\.env\.get\(\s*["']` + key + `["']\s*\)`), jsFallback: true},
	}

	// const { A, B: alias, C = "x" } = process.env
	jsDestructure = regexp.MustCompile(`\{([^{}]*)\}\s*=\s*(?:process\.env|import\.meta\.env|Bun\.env)\b`)
	jsFallbackRe  = regexp.MustCompile(`^\s*(\|\||\?\?)`)
	identRe       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	// ${KEY}, ${KEY:-def}, ${KEY-def}, ${KEY:?err}, ${KEY?err}
	composePattern = regexp.MustCompile(`\$\{` + key + `(:?[-?+=])?`)
)

// commentPrefix returns the line-comment marker for a language.
func commentPrefix(l Lang) string {
	switch l {
	case LangGo, LangJS:
		return "//"
	default:
		return "#"
	}
}

// ExtractUsages returns every env var reference found in content.
// Lines that are entirely comments are skipped, so commented-out code
// doesn't count as usage. Pure function — no I/O.
func ExtractUsages(l Lang, file string, content []byte) []Usage {
	if l == LangNone {
		return nil
	}

	var out []Usage
	prefix := commentPrefix(l)

	scanner := bufio.NewScanner(bytes.NewReader(content))
	scanner.Buffer(make([]byte, 64*1024), 1024*1024) // tolerate long minified lines
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, prefix) {
			continue
		}

		switch l {
		case LangPython:
			out = append(out, matchPatterns(pyPatterns, line, file, lineNum)...)
		case LangGo:
			out = append(out, matchPatterns(goPatterns, line, file, lineNum)...)
		case LangJS:
			out = append(out, matchPatterns(jsPatterns, line, file, lineNum)...)
			out = append(out, matchDestructure(line, file, lineNum)...)
		case LangCompose:
			out = append(out, matchCompose(line, file, lineNum)...)
		}
	}
	return out
}

func matchPatterns(patterns []pattern, line, file string, lineNum int) []Usage {
	var out []Usage
	for _, p := range patterns {
		for _, m := range p.re.FindAllStringSubmatchIndex(line, -1) {
			k := line[m[2]:m[3]]
			if p.skipKeys[k] {
				continue
			}
			hasDefault := p.alwaysDefault
			if p.defaultGroup > 0 && m[2*p.defaultGroup] >= 0 {
				hasDefault = true
			}
			if p.jsFallback && jsFallbackRe.MatchString(line[m[1]:]) {
				hasDefault = true
			}
			out = append(out, Usage{Key: k, File: file, Line: lineNum, HasDefault: hasDefault})
		}
	}
	return out
}

func matchDestructure(line, file string, lineNum int) []Usage {
	var out []Usage
	for _, m := range jsDestructure.FindAllStringSubmatch(line, -1) {
		for _, part := range strings.Split(m[1], ",") {
			part = strings.TrimSpace(part)
			if part == "" || strings.HasPrefix(part, "...") {
				continue
			}
			name, _, hasDefault := strings.Cut(part, "=")
			name, _, _ = strings.Cut(name, ":") // drop alias
			name = strings.TrimSpace(name)
			if !identRe.MatchString(name) || viteBuiltins[name] {
				continue
			}
			out = append(out, Usage{Key: name, File: file, Line: lineNum, HasDefault: hasDefault})
		}
	}
	return out
}

func matchCompose(line, file string, lineNum int) []Usage {
	var out []Usage
	for _, m := range composePattern.FindAllStringSubmatchIndex(line, -1) {
		// $${X} is an escaped literal, not interpolation
		if m[0] > 0 && line[m[0]-1] == '$' {
			continue
		}
		hasDefault := false
		if m[4] >= 0 {
			op := line[m[4]:m[5]]
			hasDefault = strings.HasSuffix(op, "-") || strings.HasSuffix(op, "=")
		}
		out = append(out, Usage{Key: line[m[2]:m[3]], File: file, Line: lineNum, HasDefault: hasDefault})
	}
	return out
}
