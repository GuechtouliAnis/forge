// internal/global/global_test.go

package global

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestEnsureAndLoad(t *testing.T) {
	t.Setenv(EnvDir, filepath.Join(t.TempDir(), "a", "forge"))

	cfg, err := Load()
	if err != nil || cfg.User.License != "" {
		t.Fatalf("a missing config means no settings, got %+v, %v", cfg, err)
	}
	if created, err := Ensure(); err != nil || !created {
		t.Fatal(created, err)
	}
	if unknown, err := Unknown(); err != nil || len(unknown) != 0 {
		t.Errorf("the shipped scaffold must be valid: %v, %v", unknown, err)
	}
	if cfg, err := Load(); err != nil || cfg.User.License != "mit" {
		t.Errorf("got %+v, %v", cfg, err)
	}

	path, _ := ConfigPath()
	if err := os.WriteFile(path, []byte("[user]\nautor = \"x\"\nlicense = \"gpl\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if created, err := Ensure(); err != nil || created {
		t.Error("an existing config must never be replaced", err)
	}
	if unknown, _ := Unknown(); len(unknown) != 1 || unknown[0] != "user.autor" {
		t.Errorf("typo not reported: %v", unknown)
	}
	if cfg, err := Load(); err != nil || cfg.User.License != "gpl" {
		t.Errorf("a typo must not disable the other settings: %+v, %v", cfg, err)
	}

	if err := os.WriteFile(path, []byte("[user\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "config.toml:1") {
		t.Errorf("a syntax error must name the file and line: %v", err)
	}
}

// Every setting must appear in the file users see, so none is ever hidden.
func TestScaffoldListsEverySetting(t *testing.T) {
	var shown map[string]any
	if err := toml.Unmarshal(scaffold, &shown); err != nil {
		t.Fatal(err)
	}
	var check func(typ reflect.Type, table map[string]any, prefix string)
	check = func(typ reflect.Type, table map[string]any, prefix string) {
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			name := f.Tag.Get("toml")
			value, ok := table[name]
			if !ok {
				t.Errorf("%s%s is missing from config.toml.template", prefix, name)
				continue
			}
			if f.Type.Kind() == reflect.Struct {
				check(f.Type, value.(map[string]any), prefix+name+".")
			}
		}
	}
	check(reflect.TypeOf(Config{}), shown, "")
}
