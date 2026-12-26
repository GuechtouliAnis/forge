// internal/template/apply.go

package template

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/GuechtouliAnis/forge/internal/global"
)

// stdin is shared by every prompt, so buffered input is never lost between two.
var stdin = bufio.NewReader(os.Stdin)

// ask prints a question and returns the trimmed answer, "" when there is none.
func ask(question string) string {
	fmt.Print(question)
	line, err := stdin.ReadString('\n')
	if err != nil {
		fmt.Println() // no terminal: keep the next message on its own line
	}
	return strings.TrimSpace(line)
}

// confirm asks a yes/no question. Anything but y or yes means no.
func confirm(question string) bool {
	switch strings.ToLower(ask(question + " [y/N]: ")) {
	case "y", "yes":
		return true
	}
	return false
}

// ApplyOptions controls how a template is copied.
type ApplyOptions struct {
	Dir     string // target folder, "" for the current one
	Project string // value of {project-name}, "" to work it out
	Yes     bool   // overwrite without asking
}

// Apply copies a template into a folder, filling in its placeholders. Returns
// false if the file existed and the user chose to keep it.
func Apply(r Ref, opts ApplyOptions) (bool, error) {
	content, mode, err := load(r)
	if err != nil {
		return false, err
	}
	dir, err := filepath.Abs(opts.Dir)
	if err != nil {
		return false, err
	}
	if info, err := os.Stat(dir); err != nil {
		return false, err
	} else if !info.IsDir() {
		return false, fmt.Errorf("%s is not a folder", dir)
	}

	existing, err := existingFiles(dir, r)
	if err != nil {
		return false, err
	}
	if len(existing) > 0 && !opts.Yes &&
		!confirm(fmt.Sprintf("%s already exists. Overwrite?", strings.Join(existing, " and "))) {
		fmt.Printf("Kept %s\n", strings.Join(existing, " and "))
		return false, nil
	}

	text, err := fill(string(content), dir, opts.Project)
	if err != nil {
		return false, err
	}
	if err := writeFile(filepath.Join(dir, r.Name), []byte(text), mode); err != nil {
		return false, err
	}
	// Written first, removed second: a failed write never costs the old file.
	for _, name := range existing {
		if !sameFile(filepath.Join(dir, name), filepath.Join(dir, r.Name)) {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return true, err
			}
		}
	}
	return true, nil
}

// existingFiles finds files that the template would replace, in any casing,
// including equivalents such as LICENSE.md for LICENSE.
func existingFiles(dir string, r Ref) ([]string, error) {
	names := []string{r.Name}
	if b := findBuiltin(r.Name); b != nil {
		names = b.replaces
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		for _, n := range names {
			if !strings.EqualFold(e.Name(), n) {
				continue
			}
			if e.IsDir() && !strings.EqualFold(n, r.Name) {
				break // e.g. a changelog/ folder is no reason to stop
			}
			if e.IsDir() {
				return nil, fmt.Errorf("%s is a folder", filepath.Join(dir, e.Name()))
			}
			out = append(out, e.Name())
			break
		}
	}
	return out, nil
}

// sameFile reports whether two paths are one file, which differently cased
// names are on Windows and macOS.
func sameFile(a, b string) bool {
	ia, errA := os.Lstat(a)
	ib, errB := os.Lstat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// fill replaces the known placeholders in one pass. Anything else in braces is
// left alone, so templates can contain code. The author is only looked up when
// the template uses it.
func fill(text, dir, project string) (string, error) {
	now := time.Now()
	var pairs []string
	for _, p := range []string{"project-name", "author", "author-link", "date", "year"} {
		pairs = append(pairs, "{{"+p+"}}", "{{"+p+"}}") // belongs to another template language
	}
	pairs = append(pairs, "{date}", now.Format("2006-01-02"), "{year}", strconv.Itoa(now.Year()))

	if strings.Contains(text, "{project-name}") {
		if project == "" {
			project = projectName(dir)
		}
		pairs = append(pairs, "{project-name}", project)
	}
	if strings.Contains(text, "{author}") || strings.Contains(text, "{author-link}") {
		cfg, err := global.Load()
		if err != nil {
			return "", err
		}
		name, err := author(cfg, dir)
		if err != nil {
			return "", err
		}
		pairs = append(pairs, "{author}", name, "{author-link}", authorLink(name, cfg.User.GitHub))
	}
	return strings.NewReplacer(pairs...).Replace(text), nil
}

// projectName is the name of the enclosing repository, or of the folder.
func projectName(dir string) string {
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output(); err == nil {
		if root := strings.TrimSpace(string(out)); root != "" {
			return filepath.Base(filepath.FromSlash(root))
		}
	}
	return filepath.Base(dir)
}

// author returns the personal config's author, then git's, then asks.
func author(cfg *global.Config, dir string) (string, error) {
	if name := strings.TrimSpace(cfg.User.Author); name != "" {
		return name, nil
	}
	if out, err := exec.Command("git", "-C", dir, "config", "user.name").Output(); err == nil {
		if name := strings.TrimSpace(string(out)); name != "" {
			return name, nil
		}
	}
	if name := ask("Author name: "); name != "" {
		return name, nil
	}
	return "", errors.New("no author name: set it with `forge config global` or `git config --global user.name`")
}

// authorLink links to the author's GitHub profile. Without a configured
// username, the name is used if it could be one.
func authorLink(name, github string) string {
	if github == "" && !strings.ContainsAny(name, " \t") {
		github = name
	}
	if github == "" {
		return name
	}
	return fmt.Sprintf("[%s](https://github.com/%s)", name, github)
}
