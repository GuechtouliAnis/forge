// cmd/config/global.go

package cmdconfig

import (
	"fmt"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/global"
	"github.com/GuechtouliAnis/forge/internal/template"
	"github.com/spf13/cobra"
)

var (
	configGlobalPath   bool
	configGlobalEditor string
)

// configGlobalCmd opens the personal config, creating it on first use, and
// checks it once the editor is closed.
var configGlobalCmd = &cobra.Command{
	Use:   "global",
	Short: "Edit your personal settings: name, default license, editor, templates for new repos",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		path, err := global.ConfigPath()
		if err != nil {
			return fmt.Errorf("[config global]: %w", err)
		}
		if configGlobalPath {
			fmt.Println(path)
			return nil
		}

		created, err := global.Ensure()
		if err != nil {
			return fmt.Errorf("[config global]: %w", err)
		}
		if created {
			fmt.Printf("[config global]: created %s\n", path)
		}
		if err := template.OpenEditor(path, configGlobalEditor); err != nil {
			return fmt.Errorf("[config global]: %w", err)
		}
		if err := checkGlobal(); err != nil {
			return fmt.Errorf("[config global]: %w", err)
		}
		fmt.Printf("[config global]: %s is valid\n", path)
		return nil
	},
}

// checkGlobal reports syntax errors, unknown keys and missing templates.
func checkGlobal() error {
	cfg, err := global.Load()
	if err != nil {
		return err
	}
	unknown, err := global.Unknown()
	if err != nil {
		return err
	}
	if len(unknown) > 0 {
		return fmt.Errorf("unknown key: %s", strings.Join(unknown, ", "))
	}
	for _, name := range append([]string{"LICENSE"}, cfg.Repo.Init.Templates...) {
		ref, err := template.ParseRef(name, "")
		if err == nil {
			err = template.Check(ref)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func init() {
	configGlobalCmd.Flags().BoolVarP(&configGlobalPath, "path", "p", false, "print where the file is instead of opening it")
	configGlobalCmd.Flags().StringVarP(&configGlobalEditor, "editor", "e", "", "editor to use this time, e.g. nano (default: your settings, or your code editor)")
	configCmd.AddCommand(configGlobalCmd)
}
