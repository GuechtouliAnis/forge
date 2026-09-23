package repo

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed templates/custom/template.pyproject
var pyprojectFile string

// CreatePyproject writes a pyproject.toml scaffold to the given path, along
// with an empty src/ directory as the package root.
// If path is empty, it defaults to the current directory.
// If name is empty, it falls back to the base name of the target directory.
// Prompts before overwriting an existing pyproject.toml.
func CreatePyproject(path, name string) error {
	if path == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		path = cwd
	}

	if name == "" {
		name = strings.ToLower(filepath.Base(path))
	}

	exists, err := CheckFileExists(path, "pyproject.toml")
	if err != nil {
		return err
	}
	if exists {
		fmt.Print("A pyproject.toml already exists. Overwrite? [y/N]: ")
		var input string
		fmt.Scanln(&input)
		if strings.ToLower(input) != "y" && strings.ToLower(input) != "yes" {
			fmt.Println("Aborted")
			return nil
		}
		if err := os.Remove(filepath.Join(path, "pyproject.toml")); err != nil {
			return err
		}
	}

	content := strings.ReplaceAll(pyprojectFile, "{name}", name)

	if err := os.WriteFile(filepath.Join(path, "pyproject.toml"), []byte(content), 0644); err != nil {
		return err
	}

	srcDir := filepath.Join(path, "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		return err
	}

	fmt.Println("Generated pyproject.toml and src/ directory")
	return nil
}
