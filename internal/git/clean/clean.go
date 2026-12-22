// internal/git/clean/clean.go

package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/GuechtouliAnis/forge/internal/config"
	"github.com/GuechtouliAnis/forge/internal/git"
)

// CleanGit scans all local branches in the current repository and identifies
// which ones are "stale" — i.e. eligible for deletion — based on two
// independent, configurable criteria:
//
//  1. Age: the branch has not been committed to in cfg.StaleDays days.
//  2. Divergence: the branch is cfg.CommitsBehind (or more) commits behind
//     the repository's default branch.
//
// A branch is flagged as stale if EITHER threshold is enabled and met (see
// isStale in cleanDiagnose.go). Protected branches (main,
// master, or the detected default branch) and the currently checked-out
// branch are always exempt and reported separately.
//
// Execution modes:
//   - Dry-run (default): stale branches are listed but nothing is deleted.
//   - remove=true: after listing, the user is prompted to confirm deletion.
//   - remove=true, force=true: deletion proceeds without confirmation.
//
// Network behavior:
//   - By default (offline=false), the function attempts `git fetch` before
//     diagnosis, so remote-tracking data (merged status, ahead/behind counts)
//     reflects the server's current state.
//   - If offlineFlag is set, or cfg.FetchRemote is false, the fetch step is
//     skipped entirely and diagnosis relies solely on local refs.
//   - If a fetch is attempted but fails (e.g. no network), it degrades
//     gracefully to local-only diagnosis.
func CleanGit(cfg config.GitClean, remove bool, force bool, offlineFlag bool) error {

	// Set up a cancellable context tied to OS interrupt/termination signals.
	// This allows long-running operations below (particularly the concurrent
	// "commits behind" evaluation) to be aborted cleanly mid-flight rather
	// than leaving the terminal in an inconsistent state on Ctrl+C.
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM)

	defer stop()

	// Verify we are actually inside a git repository.
	// Fails fast with a clear error otherwise.
	if err := git.GitCheck(ctx); err != nil {
		return err
	}

	// Resolve the effective offline mode: an explicit --offline flag always
	// wins, but the config's fetch_remote=false setting has the same effect
	// if no flag was passed.
	offline := offlineFlag || !cfg.FetchRemote

	// Synchronize with the remote and remove local references to branches
	// that no longer exist on the server. This step is skipped entirely
	// when fetch_remote=false or --offline is passed. If a fetch is
	// attempted and fails, it is treated as non-fatal: we fall back to
	// local-only diagnosis using existing refs rather than erroring out.
	if !offline {
		if fallback := gitFetch(ctx, cfg); fallback {
			offline = true
		}
	} else {
		fmt.Println("[git clean]: fetch_remote is disabled — doing local diagnosis only.")
	}

	// Bail out early if the user interrupted during the fetch step.
	if ctx.Err() != nil {
		return reportInterrupted(0, 0)
	}

	// Determine the repository's default branch (e.g. main/master), used
	// both as a protected branch and as the comparison point for the
	// "commits behind" calculation.
	defaultBranch := defaultBranch(ctx)

	// If we ended up in offline mode (whether by choice or by fetch
	// failure), inform the user how stale the local remote-tracking data
	// might be, so they can judge how much to trust "merged"/"behind"
	// results below.
	if offline {
		if info, err := os.Stat(".git/FETCH_HEAD"); err == nil {
			lastFetchTime := time.Since(info.ModTime()).Round(time.Minute)

			if lastFetchTime < time.Hour {
				fmt.Printf("[git clean]: Last successful fetch: %.0fm ago.\n\n",
					lastFetchTime.Minutes())
			} else {
				fmt.Printf("[git clean]: Last successful fetch: %dh%dm ago.\n\n",
					int(lastFetchTime.Hours()),
					int(lastFetchTime.Minutes())%60)
			}
		} else {
			fmt.Println("[git clean]: No record of a prior successful fetch — remote-tracking data may be unreliable.")
			fmt.Println()
		}
	}

	// Read-only detection lives in cleanDiagnose.go so `forge repo report`
	// can reuse it without printing or deleting anything.
	stale, err := diagnose(ctx, cfg, defaultBranch)
	if err != nil {
		return err
	}

	// Zero or one branch — nothing to evaluate.
	if len(stale) <= 1 {
		fmt.Println("[git clean]: No branches to clean.")
		return nil
	}

	// If interrupted during the concurrent phase, report partial progress
	// instead of silently returning incomplete/misleading results.
	if ctx.Err() != nil {
		evaluated := 0
		for _, b := range stale {
			if !b.Interrupted {
				evaluated++
			}
		}
		return reportInterrupted(evaluated, len(stale))
	}

	// Render the report table
	fmt.Printf("\n%-30s %-10s %-10s %-10s %s\n", "BRANCH", "DAYS OLD", "BEHIND", "MERGED", "STATUS")
	fmt.Println(strings.Repeat("-", 75))

	var toDelete []BranchInfo

	for _, b := range stale {
		behindStr := strconv.Itoa(b.Behind)

		switch {
		case b.Protected:
			fmt.Printf("%-30s %-10s %-10s %-10s %s\n", b.Name, "-", "-", "-", "[PROTECTED]")
		case b.Current:
			fmt.Printf("%-30s %-10s %-10s %-10s %s\n", b.Name, "-", "-", "-", "[CURRENT — skipped]")
		case isStale(b, cfg):
			status := "[TO BE DELETED]"
			if !remove {
				status = "[STALE]"
			}
			fmt.Printf("%-30s %-10d %-10s %-10v %s\n", b.Name, b.DaysOld, behindStr, b.Merged, status)
			toDelete = append(toDelete, b)
		default:
			fmt.Printf("%-30s %-10d %-10s %-10v %s\n", b.Name, b.DaysOld, behindStr, b.Merged, "[OK]")
		}
	}

	fmt.Println()

	// exit early if nothing to do
	if len(toDelete) == 0 {
		fmt.Println("[git clean]: No stale branches found.")
		return nil
	}

	// Report findings only
	if !remove {
		fmt.Printf("[git clean]: %d stale branch(es) found. Run with --remove to delete.\n", len(toDelete))
		return nil
	}

	// confirmation gate is skipped when --force is passed
	if !force {
		fmt.Printf("[git clean]: Delete %d branch(es)? [y/N]: ", len(toDelete))
		var input string
		fmt.Scanln(&input)
		if strings.ToLower(input) != "y" && strings.ToLower(input) != "yes" {
			fmt.Println("[git clean]: Aborted.")
			return nil
		}
	}

	// Merged branches use the safe delete flag (-d), which git itself
	// refuses if the branch has unmerged commits. Unmerged branches use the
	// force flag (-D), since we already know via cfg thresholds that the
	// branch is intentionally being discarded despite being unmerged.
	for _, b := range toDelete {
		flag := "-d"

		if !b.Merged {
			if !force {
				// Safe mode: Warn the user and skip it, or let git -d fail gracefully.
				fmt.Printf("[git clean]: [SKIPPED]  %s contains unmerged commits (run with --force to delete)\n", b.Name)
				continue
			}
			// Explicitly authorized mode
			flag = "-D"
		}

		out, err := exec.CommandContext(ctx, "git", "branch", flag, b.Name).CombinedOutput()

		if err != nil {
			fmt.Printf("[git clean]: [FAILED]   %s — %s\n", b.Name, strings.TrimSpace(string(out)))
		} else {
			fmt.Printf("[git clean]: [DELETED]  %s\n", b.Name)
		}
	}

	return nil
}
