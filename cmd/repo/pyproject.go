package cmdrepo

import (
	"github.com/GuechtouliAnis/forge/internal/repo"
	"github.com/spf13/cobra"
)

// pyprojectCmd generates a pyproject.toml scaffold (with a src/ layout) in
// the current or specified directory.
// Accepts an optional path arg — defaults to current directory if omitted.
var pyprojectCmd = &cobra.Command{
	Use:   "pyproject [path]",
	Short: "Generate a pyproject.toml scaffold with a src/ layout",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := ""
		if len(args) > 0 {
			path = args[0]
		}
		name, err := cmd.Flags().GetString("name")
		if err != nil {
			return err
		}
		return repo.CreatePyproject(path, name)
	},
}

// init registers the pyproject command with the repo command and defines its flags.
func init() {
	pyprojectCmd.Flags().String("name", "", "Project name (defaults to the target directory's base name)")
	repoCmd.AddCommand(pyprojectCmd)
}
