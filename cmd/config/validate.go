// cmd/config/validate.go

package cmdconfig

import (
	"fmt"
	"os"

	"github.com/GuechtouliAnis/forge/internal/config"
	"github.com/spf13/cobra"
)

var configValidateError bool

// configValidateCmd checks .forge.toml for syntax errors, unknown keys,
// wrong types, and invalid values. Read-only. Exits 1 on issues (CI-friendly).
var configValidateCmd = &cobra.Command{
	Use:   "validate [path]",
	Short: "Check .forge.toml for typos, wrong types, and invalid values",
	Long: `Validates .forge.toml — found with the same upward lookup every command uses,
or the file given as [path]. Reports syntax errors, unknown keys (with
"did you mean" suggestions), wrong types, invalid enum values, out-of-range
numbers, bad glob patterns, and contradictory settings.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("[config validate]: could not determine working directory: %w", err)
		}

		explicit := ""
		if len(args) > 0 {
			explicit = args[0]
		}

		res, err := config.Validate(cwd, explicit)
		if err != nil {
			return fmt.Errorf("[config validate]: %w", err)
		}
		if res.Path == "" {
			fmt.Println("[config validate]: no .forge.toml found — defaults are in use, nothing to validate")
			return nil
		}

		shown := 0
		for _, issue := range res.Issues {
			if configValidateError && issue.Severity != config.SevError {
				continue
			}
			fmt.Fprintln(os.Stderr, config.FormatValidationIssue(res.Path, issue))
			shown++
		}

		if shown == 0 {
			fmt.Printf("[config validate]: %s is valid\n", res.Path)
			return nil
		}
		fmt.Printf("[config validate]: %d issue(s) in %s\n", shown, res.Path)
		os.Exit(1)
		return nil
	},
}

func init() {
	configValidateCmd.Flags().BoolVarP(&configValidateError, "error", "e", false, "show errors only")
	configCmd.AddCommand(configValidateCmd)
}
