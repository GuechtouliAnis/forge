// internal/env/scanReport.go

package env

import (
	"fmt"
	"strings"
)

// FormatScanIssue renders one scan finding in the same
// `[level] - file:line - message` shape as `forge env check`.
// verbose lists every code reference under the issue.
func FormatScanIssue(issue ScanIssue, verbose bool) string {
	prefix := "[warn] "
	if issue.Severity == LevelError {
		prefix = "[error]"
	}

	loc := issue.File
	if issue.Line > 0 {
		loc = fmt.Sprintf("%s:%d", issue.File, issue.Line)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s - %s - %s", prefix, loc, issue.Message)

	extra := len(issue.Usages) - 1
	if issue.Code == ScanUnusedKey || extra <= 0 {
		return b.String()
	}

	if !verbose {
		fmt.Fprintf(&b, " (+%d more, -v to list)", extra)
		return b.String()
	}

	for _, u := range issue.Usages[1:] {
		fmt.Fprintf(&b, "\n          └ %s:%d", u.File, u.Line)
	}
	return b.String()
}

// FormatScanSummary is the closing line printed to stdout.
func FormatScanSummary(r *ScanResult) string {
	if len(r.Issues) == 0 {
		return fmt.Sprintf("[env scan]: %d files scanned, %d keys referenced — no issues found", r.FilesScanned, r.KeysUsed)
	}
	errs := 0
	for _, i := range r.Issues {
		if i.Severity == LevelError {
			errs++
		}
	}
	return fmt.Sprintf("[env scan]: %d files scanned, %d keys referenced — %d errors, %d warnings",
		r.FilesScanned, r.KeysUsed, errs, len(r.Issues)-errs)
}
