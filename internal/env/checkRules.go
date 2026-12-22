// internal/env/checkRules.go

package env

import (
	"fmt"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/config"
)

func CheckTrailingWhitespace(line string, lineNum int) *CheckIssue {
	if line != strings.TrimRight(line, " \t") {
		return &CheckIssue{Line: lineNum, Severity: LevelWarn,
			Message: "trailing whitespace"}
	}
	return nil
}

func CommentedHasValue(strippedLine string, lineNum int) *CheckIssue {
	if key, value, found := strings.Cut(strippedLine, "="); found {
		if key == "" {
			return nil
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if hashIdx := strings.Index(value, "#"); hashIdx >= 0 {
			value = strings.TrimSpace(value[:hashIdx])
		}
		if value != "" {
			return &CheckIssue{Line: lineNum, Severity: LevelWarn,
				Message: fmt.Sprintf("commented key %q has a value", key)}
		}
	}
	return nil
}

func EmptyValue(key string, value string, lineNum int) *CheckIssue {
	checkEmpty := strings.TrimSpace(value)
	if hashIdx := strings.Index(checkEmpty, "#"); hashIdx >= 0 {
		checkEmpty = strings.TrimSpace(checkEmpty[:hashIdx])
	}
	if checkEmpty == "" {
		return &CheckIssue{Line: lineNum, Severity: LevelWarn,
			Message: fmt.Sprintf("empty value for key: %q", key)}
	}
	return nil
}

func EmptyKey(key string, lineNum int) *CheckIssue {
	if key == "" {
		return &CheckIssue{Line: lineNum, Severity: LevelError,
			Message: "malformed line, empty key"}
	}
	return nil
}

// ValidateValue reports quoted values whose closing quote is missing.
func ValidateValue(key string, value string, lineNum int) *CheckIssue {
	if !isQuoted(value) {
		return nil
	}
	if strings.IndexByte(value[1:], value[0]) < 0 {
		return &CheckIssue{Line: lineNum, Severity: LevelError,
			Message: fmt.Sprintf("unclosed quote for key: %q", key)}
	}
	return nil
}

// UnquotedSpaces reports unquoted values containing whitespace. A warning, not
// an error: dotenv libraries read them correctly, but `source .env` does not.
func UnquotedSpaces(key string, value string, lineNum int) *CheckIssue {
	if isQuoted(value) {
		return nil
	}
	if hashIdx := strings.Index(value, "#"); hashIdx >= 0 {
		value = strings.TrimSpace(value[:hashIdx])
	}
	if strings.ContainsAny(value, " \t") {
		return &CheckIssue{Line: lineNum, Severity: LevelWarn,
			Message: fmt.Sprintf("unquoted value contains spaces for key: %q (dotenv libraries accept it, 'source .env' does not)", key)}
	}
	return nil
}

func isQuoted(value string) bool {
	return len(value) > 0 && (value[0] == '"' || value[0] == '\'')
}

func LowercaseKey(key string, lineNum int, allowed []string) *CheckIssue {
	for _, k := range allowed {
		if k == key {
			return nil
		}
	}
	return &CheckIssue{Line: lineNum, Severity: LevelWarn,
		Message: fmt.Sprintf("key contains lowercase: %q", key)}
}

func IssuesByLine(issues []CheckIssue) func(i, j int) bool {
	return func(i, j int) bool {
		if issues[i].Line == 0 {
			return false
		}
		if issues[j].Line == 0 {
			return true
		}
		return issues[i].Line < issues[j].Line
	}
}

func IsIgnored(cfg config.EnvCheck, code string) bool {
	for _, c := range cfg.IgnoreCodes {
		if c == code {
			return true
		}
	}
	return false
}

func ShouldAdd(issue *CheckIssue, level int, cfg config.EnvCheck, code string) bool {
	return issue != nil && issue.Severity >= level && !IsIgnored(cfg, code)
}
