// internal/repo/scaffold.go

package repo

import (
	"fmt"
	"path/filepath"

	"github.com/GuechtouliAnis/forge/internal/template"
)

// CreateReadme writes a README.md to the given path, "" for the current one.
func CreateReadme(path string) error {
	return scaffold("README.md", "", path)
}

// CreateChangelog writes a CHANGELOG.md to the given path.
func CreateChangelog(path string) error {
	return scaffold("CHANGELOG.md", "", path)
}

// CreateLicense writes a LICENSE to the given path. Without a license, the one
// from the personal config is used, or MIT.
func CreateLicense(license, path string) error {
	return scaffold("LICENSE", license, path)
}

// CreateGitignore writes a .gitignore to the given path. Without a language,
// the generic version is used.
func CreateGitignore(lang, path string) error {
	return scaffold(".gitignore", lang, path)
}

// scaffold copies one template, naming the project after the target folder.
func scaffold(name, version, path string) error {
	ref, err := template.ParseRef(name, version)
	if err != nil {
		return err
	}
	return apply(ref, path)
}

// apply copies a template and reports it.
func apply(ref template.Ref, path string) error {
	dir, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	done, err := template.Apply(ref, template.ApplyOptions{Dir: dir, Project: filepath.Base(dir)})
	if err != nil {
		return err
	}
	if done {
		fmt.Printf("Generated %s\n", ref)
	}
	return nil
}
