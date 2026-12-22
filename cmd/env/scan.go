// cmd/env/scan.go

package cmdenv

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/GuechtouliAnis/forge/internal/config"
	"github.com/GuechtouliAnis/forge/internal/env"
	"github.com/spf13/cobra"
)

var (
	envScanError   bool
	envScanVerbose bool
	envScanFile    string
	envScanExclude []string
)

// envScanCmd scans source code for env var references and cross-checks
// them against .env and .env.example. Read-only — never modifies files.
// Exits 1 when issues are found, so it can gate CI.
var envScanCmd = &cobra.Command{
	Use:   "scan [dir]",
	Short: "Find env vars used in code but missing or commented out in .env",
	Long: `Scans Python, Go, JS/TS and docker compose files for environment variable
references (os.getenv, os.Getenv, process.env, import.meta.env, ${VAR}, ...)
and cross-checks them against your .env and .env.example.

Findings:
  missing_key      used in code, not defined in .env
  commented_key    used in code, commented out in .env
  missing_example  used in code, missing from .env.example
  unused_key       defined in .env, never referenced in scanned code

Keys whose every usage provides a fallback (getenv("X", "d"), X || "d",
${X:-d}, os.LookupEnv) are reported as warnings instead of errors.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("[env scan]: could not determine working directory: %w", err)
		}

		cfg, err := config.Load(cwd)
		if err != nil {
			return fmt.Errorf("[env scan]: could not load .forge.toml: %w", err)
		}

		root := "."
		if len(args) > 0 {
			root = args[0]
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return fmt.Errorf("[env scan]: %q is not a directory", root)
		}

		envPath := cfg.Env.DefaultFile
		if envScanFile != "" {
			envPath = envScanFile
		}

		level := env.LevelWarn
		if cfg.Env.Scan.CheckLevel == "error" || envScanError {
			level = env.LevelError
		}

		// -x adds to the config list, it does not replace it
		scanCfg := cfg.Env.Scan
		scanCfg.Exclude = append(append([]string{}, scanCfg.Exclude...), envScanExclude...)
		for _, p := range envScanExclude {
			if _, err := filepath.Match(p, ""); err != nil {
				return fmt.Errorf("[env scan]: invalid exclude pattern %q", p)
			}
		}

		res, err := env.ScanEnv(cmd.Context(), env.ScanOptions{
			Root:        root,
			EnvPath:     envPath,
			ExamplePath: cfg.Env.ExampleFile,
			Level:       level,
			Cfg:         scanCfg,
		})
		if err != nil {
			return fmt.Errorf("[env scan]: %w", err)
		}

		for _, issue := range res.Issues {
			fmt.Fprintln(os.Stderr, env.FormatScanIssue(issue, envScanVerbose))
		}
		fmt.Println(env.FormatScanSummary(res))

		if len(res.Issues) > 0 {
			os.Exit(1)
		}
		return nil
	},
}

func init() {
	envScanCmd.Flags().BoolVarP(&envScanError, "error", "e", false, "show errors only")
	envScanCmd.Flags().BoolVarP(&envScanVerbose, "verbose", "v", false, "list every code location for each key")
	envScanCmd.Flags().StringVarP(&envScanFile, "file", "f", "", "env file to compare against (default: env.default_file)")
	envScanCmd.Flags().StringSliceVarP(&envScanExclude, "exclude", "x", nil, "path, directory or quoted glob to skip, repeatable (adds to env.scan.exclude)")
	envCmd.AddCommand(envScanCmd)
}
