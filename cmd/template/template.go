// cmd/template/template.go

package cmdtemplate

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/GuechtouliAnis/forge/internal/global"
	"github.com/GuechtouliAnis/forge/internal/template"
	"github.com/spf13/cobra"
)

var (
	templateTo  string
	templateYes bool
)

// templateCmd copies a template into the current folder. Its subcommands
// manage the templates themselves.
var templateCmd = &cobra.Command{
	Use:   "template <file> [version]",
	Short: "Reuse your standard files in any repository",
	Long: `Copies a template into the current folder. Your own version is used first,
forge's built-in one otherwise. .gitignore and LICENSE come in several versions.

These placeholders are filled in on copy:
  {project-name}  name of the repository, or of the folder
  {author}        your name, from your personal config or git
  {author-link}   your name, linked to your GitHub profile
  {date}          today, as 2006-01-02
  {year}          current year`,
	Example: `  forge template README.md          copy the README template here
  forge template .gitignore go      use the Go version
  forge template LICENSE apache     use the Apache license
  forge template PLAN.md --to docs  copy into docs/`,
	Args: cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return cmd.Help()
		}
		ref, err := parse(args)
		if err != nil {
			return err
		}
		if err := template.Check(ref); err != nil {
			return fail(err)
		}
		if templateTo != "" {
			if err := os.MkdirAll(templateTo, 0o755); err != nil {
				return fail(err)
			}
		}
		done, err := template.Apply(ref, template.ApplyOptions{Dir: templateTo, Yes: templateYes})
		if err != nil {
			return fail(err)
		}
		if done {
			fmt.Printf("[template]: created %s\n", created(ref))
		}
		return nil
	},
}

// editorUsage documents --editor.
const editorUsage = "editor to use this time, e.g. nano (default: your settings, or your code editor)"

// created describes the new file, with its version when there are several.
func created(r template.Ref) string {
	path := filepath.Join(templateTo, r.Name)
	if r.Version == "" {
		return path
	}
	return fmt.Sprintf("%s (%s)", path, r.Version)
}

// parse reads "<file> [version]" from the arguments.
func parse(args []string) (template.Ref, error) {
	version := ""
	if len(args) > 1 {
		version = args[1]
	}
	ref, err := template.ParseRef(args[0], version)
	if err != nil {
		return ref, fail(err)
	}
	return ref, nil
}

// fail adds the command prefix used across forge.
func fail(err error) error {
	return fmt.Errorf("[template]: %w", err)
}

// lsCmd lists the built-in templates and the user's own.
var lsCmd = &cobra.Command{
	Use:     "ls",
	Aliases: []string{"list"},
	Short:   "List forge's templates and yours",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Print(template.FormatList(template.List()))
		if dir, err := global.TemplatesDir(); err == nil {
			fmt.Printf("\nYour templates are stored in %s\n", dir)
		}
		return nil
	},
}

// pathCmd prints the templates folder, for backups and scripts.
var pathCmd = &cobra.Command{
	Use:   "path",
	Short: "Print the folder where your templates are stored",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := global.TemplatesDir()
		if err != nil {
			return fail(err)
		}
		fmt.Println(dir)
		return nil
	},
}

// manage builds a subcommand that acts on one template.
func manage(use, short string, run func(template.Ref) error) *cobra.Command {
	return &cobra.Command{
		Use:   use + " <file> [version]",
		Short: short,
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := parse(args)
			if err != nil {
				return err
			}
			if err := run(ref); err != nil {
				return fail(err)
			}
			return nil
		},
	}
}

func init() {
	templateCmd.Flags().StringVarP(&templateTo, "to", "t", "", "folder to copy into, created if missing")
	templateCmd.Flags().BoolVarP(&templateYes, "yes", "y", false, "overwrite an existing file without asking")

	var newFrom, newEditor, editFrom, editEditor string
	var resetYes, rmYes bool

	newCmd := manage("new", "Create your own template", func(r template.Ref) error {
		return template.New(r, newFrom, newEditor)
	})
	newCmd.Flags().StringVar(&newFrom, "from", "", "save an existing file instead of opening the editor")
	newCmd.Flags().StringVarP(&newEditor, "editor", "e", "", editorUsage)
	newCmd.MarkFlagsMutuallyExclusive("from", "editor")

	editCmd := manage("edit", "Change a template, or make your own version of a built-in one", func(r template.Ref) error {
		return template.Edit(r, editFrom, editEditor)
	})
	editCmd.Flags().StringVar(&editFrom, "from", "", "replace it with an existing file instead of opening the editor")
	editCmd.Flags().StringVarP(&editEditor, "editor", "e", "", editorUsage)
	editCmd.MarkFlagsMutuallyExclusive("from", "editor")

	resetCmd := manage("reset", "Bring back forge's original version of a built-in template", func(r template.Ref) error {
		return template.Reset(r, resetYes)
	})
	resetCmd.Flags().BoolVarP(&resetYes, "yes", "y", false, "do not ask for confirmation")

	rmCmd := manage("rm", "Delete one of your own templates", func(r template.Ref) error {
		return template.Remove(r, rmYes)
	})
	rmCmd.Flags().BoolVarP(&rmYes, "yes", "y", false, "do not ask for confirmation")

	templateCmd.AddCommand(lsCmd, newCmd, editCmd, resetCmd, rmCmd, pathCmd)
}

// Register adds the template command to the root command.
func Register(root *cobra.Command) {
	root.AddCommand(templateCmd)
}
