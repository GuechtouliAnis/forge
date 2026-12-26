// cmd/repo/repo.go

package cmdrepo

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// repoCmd is the parent command for all repo-related subcommands.
// Running `forge repo` without a subcommand prints the help message.
var repoCmd = &cobra.Command{
	Use:   "repo",
	Short: "Manage repository lifecycle",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

// moved points users of the old scaffold commands to `forge template`.
func moved(old, replacement string) {
	fmt.Fprintf(os.Stderr, "[repo %s]: this command moves to `forge template %s` and will be removed in 2.0.0\n", old, replacement)
}

// Register adds the repo command group to the root command.
func Register(root *cobra.Command) {
	root.AddCommand(repoCmd)
}
