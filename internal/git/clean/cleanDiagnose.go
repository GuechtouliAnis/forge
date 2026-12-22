// internal/git/clean/cleanDiagnose.go

package git

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GuechtouliAnis/forge/internal/config"
)

// StaleBranches returns the branches `forge git clean` would flag, using
// local refs only. It never fetches, prints, or deletes.
func StaleBranches(ctx context.Context, cfg config.GitClean) ([]BranchInfo, error) {
	branches, err := diagnose(ctx, cfg, defaultBranch(ctx))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(branches) <= 1 {
		return nil, nil
	}

	var stale []BranchInfo
	for _, b := range branches {
		if !b.Protected && !b.Current && isStale(b, cfg) {
			stale = append(stale, b)
		}
	}
	return stale, nil
}

// isStale reports whether a branch meets EITHER enabled threshold. This is a
// deliberate OR: a branch that is old or far behind is worth flagging, since
// either condition independently signals abandonment. A zero or negative
// threshold disables that criterion.
func isStale(b BranchInfo, cfg config.GitClean) bool {
	return (cfg.StaleDays > 0 && b.DaysOld >= cfg.StaleDays) ||
		(cfg.CommitsBehind > 0 && b.Behind >= cfg.CommitsBehind)
}

// diagnose collects metadata for every local branch. Read-only and silent.
// If ctx is cancelled midway, the affected entries have Interrupted set.
func diagnose(ctx context.Context, cfg config.GitClean, defaultBranch string) ([]BranchInfo, error) {

	// Identify the current branch and exempt it from deletion
	currentOut, err := exec.CommandContext(ctx, "git", "branch", "--show-current").Output()
	if err != nil {
		return nil, fmt.Errorf("[git clean]: could not determine current branch: %w", err)
	}
	currentBranch := strings.TrimSpace(string(currentOut))

	// Batch-fetch all branches with their commit timestamps
	// Rather than shelling out once per branch (which would be O(n) process
	// spawns), we issue a single `git for-each-ref` call and parse its
	// output. Fields are NUL-separated (%00) since NUL is one of the few bytes
	// git-check-ref-format guarantees cannot appear inside a ref name.
	refOut, err := exec.CommandContext(ctx, "git", "for-each-ref",
		"--format=%(refname:short)%00%(committerdate:unix)", "refs/heads/").Output()

	if err != nil {
		return nil, fmt.Errorf("[git clean]: could not list branches: %w", err)
	}

	branchLines := strings.Split(strings.TrimSpace(string(refOut)), "\n")
	if len(branchLines) == 1 && branchLines[0] == "" {
		return nil, nil
	}

	// staleMap indexes BranchInfo by branch name for O(1) lookups during the
	// subsequent merged-status and behind-count passes. branchNames
	// preserves the original iteration order so final output is stable and
	// deterministic across runs.
	staleMap := make(map[string]*BranchInfo)
	var branchNames []string
	now := time.Now()

	for _, line := range branchLines {
		parts := strings.SplitN(line, "\x00", 2)
		if len(parts) != 2 {
			// Malformed line
			// Skip defensively
			continue
		}

		branchName := parts[0]
		timestampString := parts[1]

		info := &BranchInfo{Name: branchName}
		if lastCommitTimestamp, err := strconv.ParseInt(timestampString, 10, 64); err == nil {
			info.DaysOld = int(now.Sub(time.Unix(lastCommitTimestamp, 0)).Hours() / 24)
		}
		staleMap[branchName] = info
		branchNames = append(branchNames, branchName)
	}

	// A single branch has nothing to be compared against.
	if len(branchNames) <= 1 {
		return []BranchInfo{*staleMap[branchNames[0]]}, nil
	}

	// Batch-fetch merged status: which branches are already fully
	// merged into the default branch. Non-fatal on failure — if this call
	// errors, all branches simply keep their zero-value (unmerged) status,
	// and evaluation continues on age/behind criteria alone.
	mergedOut, err := exec.CommandContext(ctx, "git", "branch",
		"--format=%(refname:short)", "--merged", defaultBranch).Output()

	if err == nil {
		for _, name := range strings.Split(strings.TrimSpace(string(mergedOut)), "\n") {
			name = strings.TrimSpace(name)
			if info, exists := staleMap[name]; exists {
				info.Merged = true
			}
		}
	}

	// Classify branches, queue the rest for "behind" analysis
	// Protected and current branches are settled immediately and excluded
	// from the (more expensive) concurrent "commits behind" evaluation.
	// Everything else goes into toEvaluate.
	var toEvaluate []string

	// Create a quick lookup map for user-protected branches
	isConfigProtected := make(map[string]bool)
	for _, b := range cfg.ProtectedBranches {
		isConfigProtected[b] = true
	}

	for _, name := range branchNames {
		info := staleMap[name]

		// Changing 'switch name' to an expressionless switch lets us evaluate conditions
		switch {
		case name == "main" || name == "master" || name == defaultBranch || isConfigProtected[name]:
			info.Protected = true
		case name == currentBranch:
			info.Current = true
		default:
			toEvaluate = append(toEvaluate, name)
		}
	}

	// Concurrently compute "commits behind" for each candidate
	// This is the most expensive part of the scan (one `git rev-list` call
	// per branch), so it is parallelized across a worker pool sized by
	// computeWorkerCount. Concurrency-safety note: workers only ever write
	// to the `results` channel; staleMap is mutated exclusively by this
	// goroutine as it drains `results`, so there is no concurrent write to
	// shared state — provably race-free regardless of worker count.
	if len(toEvaluate) > 0 {
		numWorkers := computeWorkerCount(len(toEvaluate), cfg.MaxWorkers)
		jobs := make(chan string)
		results := make(chan behindResult, len(toEvaluate))
		var wg sync.WaitGroup
		wg.Add(numWorkers)

		// Worker goroutines: each pulls branch names off `jobs` until the
		// channel is closed, computes how many commits the default branch
		// is ahead of that branch, and reports the result.
		for w := 0; w < numWorkers; w++ {
			go func() {
				defer wg.Done()
				for name := range jobs {
					select {
					case <-ctx.Done():
						// Respect cancellation: report as interrupted rather
						// than spawning another subprocess.
						results <- behindResult{name: name, interrupted: true}
					default:
						// Each individual `git rev-list` call gets its own
						// 5-second timeout so a single hung subprocess can't
						// stall the entire worker pool indefinitely.
						behindCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
						behindOut, err := exec.CommandContext(behindCtx, "git", "rev-list", "--count",
							name+".."+defaultBranch).Output()
						cancel()

						n := 0
						if err == nil {
							n, _ = strconv.Atoi(strings.TrimSpace(string(behindOut)))
						}
						results <- behindResult{name: name, behind: n}
					}
				}
			}()
		}

		// Producer: feeds branch names into `jobs`, aborting early if the
		// context is cancelled mid-dispatch.
		go func() {
			defer close(jobs)
			for _, name := range toEvaluate {
				select {
				case jobs <- name:
				case <-ctx.Done():
					return
				}
			}
		}()

		// Closer: waits for all workers to finish, then closes `results` so
		// the consumer loop below terminates.
		go func() {
			wg.Wait()
			close(results)
		}()

		// Consumer: the only goroutine that writes into staleMap, draining
		// results as they arrive and merging them into the corresponding
		// BranchInfo entries.
		for r := range results {
			info := staleMap[r.name]
			info.Behind = r.behind
			info.Interrupted = r.interrupted
		}
	}

	// Rebuilt in original branchNames order so output is stable and
	// deterministic, rather than relying on Go's unordered map iteration.
	var stale []BranchInfo
	for _, name := range branchNames {
		stale = append(stale, *staleMap[name])
	}

	return stale, nil
}
