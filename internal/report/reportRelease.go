// internal/report/reportRelease.go

package report

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/repo"
)

// changelogVersionRe matches "## [1.2.3] - date", "## v1.2.3" and "## [Unreleased]".
var changelogVersionRe = regexp.MustCompile(`(?i)^##\s+\[?(unreleased|v?\d+\.\d+[^\]\s]*)\]?`)

// changelogInfo is what the release check needs from a changelog.
type changelogInfo struct {
	Latest     string // newest released version, without a leading "v"
	Unreleased int    // number of entries under [Unreleased]
}

// parseChangelog reads a Keep a Changelog style document. Pure function.
func parseChangelog(text string) changelogInfo {
	var info changelogInfo
	inUnreleased := false
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if m := changelogVersionRe.FindStringSubmatch(line); m != nil {
			if strings.EqualFold(m[1], "unreleased") {
				inUnreleased = true
				continue
			}
			info.Latest = strings.TrimPrefix(strings.ToLower(m[1]), "v")
			break // everything below is older
		}
		// top-level bullets only; a bare "-" is an unfilled placeholder
		if inUnreleased && (strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ")) &&
			strings.TrimSpace(line[2:]) != "" {
			info.Unreleased++
		}
	}
	return info
}

// checkRelease compares the latest reachable tag with the commits after it
// and with the changelog.
func (r *Result) checkRelease(ctx context.Context, root string) {
	tag, err := gitOut(ctx, root, "describe", "--tags", "--abbrev=0")
	if err != nil || tag == "" {
		r.add("release", Skip, "no tags found", "")
		return
	}
	out, _ := gitOut(ctx, root, "rev-list", "--count", tag+"..HEAD")
	commits, _ := strconv.Atoi(out)
	since := fmt.Sprintf("%s since %s", plural(commits, "commit"), tag)

	name, err := repo.ResolveCaseInsensitive(root, "CHANGELOG.md")
	if err != nil || name == "" {
		r.add("release", OK, since, "")
		return
	}
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		r.add("release", Error, err.Error(), "")
		return
	}
	info := parseChangelog(string(data))

	if version := strings.TrimPrefix(strings.ToLower(tag), "v"); info.Latest != "" && info.Latest != version {
		r.add("release", Warn, fmt.Sprintf("latest changelog version is %s but latest tag is %s", info.Latest, tag), "")
		return
	}
	if commits > 0 && info.Unreleased == 0 {
		r.add("release", Warn, since+", but [Unreleased] is empty in "+name, "")
		return
	}
	r.add("release", OK, fmt.Sprintf("%s, %s", since, plural(info.Unreleased, "unreleased changelog entry")), "")
}
