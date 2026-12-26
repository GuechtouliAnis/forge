// internal/global/global.go

// Package global manages forge's personal settings and the folder that holds
// them. It must not import other forge packages, since most of them use it.
package global

import (
	"bytes"
	_ "embed" // required for go:embed directives
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// EnvDir overrides the settings folder, e.g. for tests or a synced folder.
const EnvDir = "FORGE_CONFIG_DIR"

//go:embed config.toml.template
var scaffold []byte

// Config is the content of the personal config.toml.
type Config struct {
	User struct {
		Author  string `toml:"author"`
		GitHub  string `toml:"github"`
		License string `toml:"license"`
		Editor  string `toml:"editor"`
	} `toml:"user"`
	Repo struct {
		Init struct {
			Templates []string `toml:"templates"`
		} `toml:"init"`
	} `toml:"repo"`
}

// Dir returns the settings folder: ~/.config/forge on Linux, %AppData%\forge
// on Windows, ~/Library/Application Support/forge on macOS.
func Dir() (string, error) {
	if dir := os.Getenv(EnvDir); dir != "" {
		return filepath.Abs(dir)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("could not find your config folder: %w (set %s to choose one)", err, EnvDir)
	}
	return filepath.Join(base, "forge"), nil
}

// ConfigPath returns the path of the personal config.toml.
func ConfigPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// TemplatesDir returns the folder that holds the user's own templates.
func TemplatesDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "templates"), nil
}

// Ensure creates the settings folder and a commented config.toml on first use.
// An existing file is never touched. Returns whether the file was created.
func Ensure() (bool, error) {
	path, err := ConfigPath()
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = f.Write(scaffold)
	return true, errors.Join(err, f.Close())
}

// Load reads the personal settings. A missing file, or a system without a
// config folder (some CI containers), simply means no settings.
func Load() (*Config, error) {
	cfg, _, err := read()
	return cfg, err
}

// Unknown returns the keys in config.toml that forge does not know (typos).
func Unknown() ([]string, error) {
	_, unknown, err := read()
	return unknown, err
}

// read decodes config.toml, collecting unknown keys instead of failing on them.
func read() (*Config, []string, error) {
	cfg := &Config{}
	path, err := ConfigPath()
	if err != nil {
		return cfg, nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}

	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err = dec.Decode(cfg)

	var strict *toml.StrictMissingError
	if errors.As(err, &strict) {
		var unknown []string
		for _, e := range strict.Errors {
			unknown = append(unknown, strings.Join(e.Key(), "."))
		}
		return cfg, unknown, nil
	}
	var decErr *toml.DecodeError
	if errors.As(err, &decErr) {
		row, _ := decErr.Position()
		return nil, nil, fmt.Errorf("%s:%d: %w", path, row, err)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil, nil
}
