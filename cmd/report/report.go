package cmdreport

import (
	"fmt"
	"os"

	"github.com/GuechtouliAnis/forge/internal/report"
	"github.com/spf13/cobra"
)

var reportError bool

// reportCmd prints a one-screen health summary of the current repository.
// Read-only and offline. Exits 1 on errors only, so warnings don't break CI.
var reportCmd = &cobra.Command{
	Use:   "report",
	Short: "Summarize the health of the current repository",
	Long: `Runs every read-only forge check on the current repository and prints one
line per result, with the command that shows the details.

Sections:
  config   .forge.toml is valid
  env      results of 'forge env check' and 'forge env scan'
  files    README, LICENSE, CHANGELOG and .gitignore exist
  git      uncommitted changes, unpushed commits, stale branches
  safety   env files, private keys, blocked or oversized files tracked by git
  release  commits since the last tag, changelog in step with tags

Nothing is fetched or modified. Exits 1 if there are errors; warnings alone
exit 0.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("[report]: could not determine working directory: %w", err)
		}

		res, err := report.Build(cmd.Context(), cwd)
		if err != nil {
			return fmt.Errorf("[report]: %w", err)
		}

		fmt.Print(report.Format(res, reportError))
		if res.Count(report.Error) > 0 {
			os.Exit(1)
		}
		return nil
	},
}

func init() {
	reportCmd.Flags().BoolVarP(&reportError, "error", "e", false, "show errors only")
}

// Register adds the report command to the root command.
func Register(root *cobra.Command) {
	root.AddCommand(reportCmd)
}
