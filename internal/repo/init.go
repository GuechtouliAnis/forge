// internal/repo/init.go

package repo

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/global"
	"github.com/GuechtouliAnis/forge/internal/template"
)

// CreateRepo initializes a new git repository at the given path with forge scaffolding.
// If path is empty, it initializes the current directory.
// If path is given, it fails if the directory already exists to prevent accidental overwrites.
// Templates listed in repo.init.templates of the personal config are added too.
func CreateRepo(path string, lang string, license string) error {
	// resolve every template first, so a typo stops before anything is created
	files, err := initTemplates(lang, license)
	if err != nil {
		return err
	}

	// default to current directory if no path provided
	if path == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		path = cwd
	} else {
		// refuse to init into an existing directory — prevents accidental overwrites
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("directory already exists: %s", path)
		}
		if err := os.MkdirAll(path, 0755); err != nil {
			return err
		}
	}

	// git init — sets up the .git directory at the target path
	cmd := exec.Command("git", "init", path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git init failed: %w", err)
	}

	// .gitignore comes first — must exist before git add to prevent secret leaks
	for _, ref := range files {
		if err := apply(ref, path); err != nil {
			return err
		}
	}

	// stage all scaffolded files
	gc := exec.Command("git", "-C", path, "add", ".")
	gc.Stdout = os.Stdout
	gc.Stderr = os.Stderr
	if err := gc.Run(); err != nil {
		return fmt.Errorf("git add failed: %w", err)
	}

	// safety check — abort if .env is staged, meaning gitignore didn't catch it
	out, err := exec.Command("git", "-C", path, "ls-files", "--cached", ".env").Output()
	if err == nil && strings.TrimSpace(string(out)) != "" {
		// unstage everything and bail
		_ = exec.Command("git", "-C", path, "reset", "HEAD", ".").Run()
		return fmt.Errorf("aborting: .env is staged — check your .gitignore")
	}

	fmt.Printf("Initialized and staged repo in %s\n", path)
	return nil
}

// initTemplates returns what a new repository gets: .gitignore first, the
// other standard files, then the user's extra templates.
func initTemplates(lang, license string) ([]template.Ref, error) {
	cfg, err := global.Load()
	if err != nil {
		return nil, err
	}

	var refs []template.Ref
	add := func(name, version string) error {
		ref, err := template.ParseRef(name, version)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(refs, func(r template.Ref) bool { return strings.EqualFold(r.Name, ref.Name) }) {
			return nil // already covered
		}
		refs = append(refs, ref)
		return template.Check(ref)
	}

	standard := [][2]string{{".gitignore", lang}, {"README.md", ""}, {"LICENSE", license}, {"CHANGELOG.md", ""}}
	for _, f := range standard {
		if err := add(f[0], f[1]); err != nil {
			return nil, err
		}
	}
	for _, name := range cfg.Repo.Init.Templates {
		if err := add(name, ""); err != nil {
			return nil, fmt.Errorf("repo.init.templates in your personal config: %w", err)
		}
	}
	return refs, nil
}
