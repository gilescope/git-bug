package github

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/git-bug/git-bug/cache"
)

// ActivityTier ranks a repo by how recently anything was pushed to any of its
// remote branches — the newest commit across refs/remotes/origin/*, read from
// the local clone after a free `git fetch`. Zero GitHub API quota. The tier
// throttles the expensive GraphQL import: hot repos sync every cycle, warm a
// few times a day, cold roughly daily. The cheap local pass (fetch + closed-PR
// inference) still runs on every repo every cycle regardless of tier.
//
// Push recency is the only zero-quota liveness signal. Issue/comment-only
// activity with no push isn't visible locally (importing it is the very thing
// we're rationing), so it can't promote a repo here — it's instead caught by
// the cold tier's periodic GitHub updatedAt check (≤24h latency). We do NOT
// use the git-bug store's edit times: those reflect only activity we've
// already pulled, so they're a lagging, circular signal that can never reveal
// new upstream activity.
type ActivityTier int

const (
	TierCold ActivityTier = iota // no activity within warmWindow (or none at all)
	TierWarm                     // activity within warmWindow but not hotWindow
	TierHot                      // activity within hotWindow
)

func (t ActivityTier) String() string {
	switch t {
	case TierHot:
		return "hot"
	case TierWarm:
		return "warm"
	default:
		return "cold"
	}
}

// Activity windows: how recent the newest activity must be to earn a tier.
const (
	hotWindow  = 3 * 24 * time.Hour
	warmWindow = 21 * 24 * time.Hour
)

// Import periods: minimum gap between successive GraphQL imports per tier.
// Hot is unthrottled — the auto-sync ticker period is the real floor.
const (
	hotImportPeriod  = 0
	warmImportPeriod = 2 * time.Hour
	coldImportPeriod = 24 * time.Hour
)

// classifyFetchConcurrency bounds the parallel git fetches in the local pass.
// Matches the catchup pool — fetch is cheap (git protocol) and I/O bound.
const classifyFetchConcurrency = 20

func classifyTier(lastActivity, now time.Time) ActivityTier {
	if lastActivity.IsZero() {
		return TierCold
	}
	switch age := now.Sub(lastActivity); {
	case age <= hotWindow:
		return TierHot
	case age <= warmWindow:
		return TierWarm
	default:
		return TierCold
	}
}

func tierImportPeriod(t ActivityTier) time.Duration {
	switch t {
	case TierHot:
		return hotImportPeriod
	case TierWarm:
		return warmImportPeriod
	default:
		return coldImportPeriod
	}
}

// dueForImport reports whether enough time has elapsed since the last GitHub
// API contact (lastChecked) for this tier to warrant another. A zero lastChecked
// (never contacted) is always due.
func dueForImport(t ActivityTier, lastChecked, now time.Time) bool {
	if lastChecked.IsZero() {
		return true
	}
	return now.Sub(lastChecked) >= tierImportPeriod(t)
}

// bridgeLastCheckedKey records the last time we made GitHub API contact about a
// repo — a confirmed-quiet activity check, or an import attempt (success or
// failure). Distinct from bridgeLastImportKey, which is the success-only data
// cursor (the import `since`). lastCheckedAt drives two things:
//
//   - the tier-due gate, so a back-burner repo skips even the cheap activity
//     check until its tier period elapses; and
//   - the bulk-run ordering (least-recently-checked first), so a budget
//     shortfall mid-cycle advances through the fleet instead of restarting at
//     the same alphabetical front every time.
const bridgeLastCheckedKey = "git-bug.bridge.github.lastCheckedAt"

// LastCheckedAt returns the repo's last GitHub API-contact time, or the zero
// time if never contacted (which sorts first and always counts as due).
func LastCheckedAt(repo *cache.RepoCache) time.Time {
	t, _ := repo.LocalConfig().ReadTimestamp(bridgeLastCheckedKey)
	return t
}

// MarkChecked records now as the repo's last GitHub API-contact time.
// Best-effort: a write failure only costs a redundant check next cycle.
func MarkChecked(repo *cache.RepoCache) {
	_ = repo.LocalConfig().StoreTimestamp(bridgeLastCheckedKey, time.Now())
}

// LessByCheckThenName orders repos least-recently-checked first (zero =
// never-checked = first), tie-broken by name for deterministic ordering.
func LessByCheckThenName(ci, cj time.Time, ni, nj string) bool {
	if !ci.Equal(cj) {
		return ci.Before(cj)
	}
	return ni < nj
}

// newestBranchActivity returns the committer time of the most recent commit
// across all remote-tracking branches (refs/remotes/origin/*). Zero if the
// repo has no such refs or isn't a readable git repo. Git plumbing only — no
// GitHub API quota. Caller should FetchPrune first for freshness.
func newestBranchActivity(ctx context.Context, repoPath string) time.Time {
	if repoPath == "" {
		return time.Time{}
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repoPath,
		"for-each-ref", "--sort=-committerdate", "--count=1",
		"--format=%(committerdate:unix)", "refs/remotes/origin")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return time.Time{}
	}
	secs, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(secs, 0)
}

// ClassifyActivity returns the repo's activity tier from the newest commit on
// any remote branch — local, zero-quota. Call FetchPrune beforehand for fresh
// refs.
func ClassifyActivity(ctx context.Context, repoPath string, now time.Time) (ActivityTier, time.Time) {
	last := newestBranchActivity(ctx, repoPath)
	return classifyTier(last, now), last
}

// FetchPrune refreshes refs/remotes/origin/* over the git protocol, pruning
// deleted branches. Zero GitHub API quota. Best-effort: returns the git error,
// but callers typically ignore it (offline / non-git → fall back to stale refs).
func FetchPrune(ctx context.Context, repoPath string) error {
	if repoPath == "" {
		return nil
	}
	return exec.CommandContext(ctx, "git", "-C", repoPath, "fetch", "--prune", "origin", "-q").Run()
}

// TierStats summarises an activity-classification pass for status reporting.
type TierStats struct {
	Hot, Warm, Cold int
	// SkippedByTier is the number of repos classified but not due for an API
	// import this cycle (warm/cold within their period).
	SkippedByTier int
}

// SelectActiveRepos runs the zero-quota local pass over every catchup repo —
// fetch refs, infer closed/merged PRs from branch state, classify activity —
// then returns only the repos *due* for a GraphQL import this cycle, in input
// order. The skipped repos still got their free local PR-status update and will
// sync on a later cycle per their tier's period.
//
// repoPath maps repo name → working-tree path. A repo with no path can't be
// fetched or read, so it classifies as cold and syncs on the slow cadence.
func SelectActiveRepos(ctx context.Context, repos []*cache.RepoCache, repoPath map[string]string, now time.Time) ([]*cache.RepoCache, TierStats) {
	tiers := make([]ActivityTier, len(repos))

	sem := make(chan struct{}, classifyFetchConcurrency)
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func(i int, r *cache.RepoCache) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			path := repoPath[r.Name()]
			_ = FetchPrune(ctx, path)
			// Free PR/issue-status updates for every repo, due or not: close
			// PRs whose branch is gone, and issues a default-branch commit
			// declares it closes ("Fixes #N"). Both zero-quota, idempotent.
			inferClosedPRs(ctx, r, path)
			inferClosedIssues(ctx, r, path)
			tier, _ := ClassifyActivity(ctx, path, now)
			// Pull-ref wake-up: an unseen PR or a moved open-PR head (incl.
			// fork PRs, which branch recency misses) promotes to hot. Skip the
			// extra ls-remote round-trip when branch recency already says hot.
			if tier != TierHot && pullRefActivity(ctx, r, path) {
				tier = TierHot
			}
			tiers[i] = tier
		}(i, r)
	}
	wg.Wait()

	var due []*cache.RepoCache
	var stats TierStats
	for i, r := range repos {
		switch tiers[i] {
		case TierHot:
			stats.Hot++
		case TierWarm:
			stats.Warm++
		default:
			stats.Cold++
		}
		if dueForImport(tiers[i], LastCheckedAt(r), now) {
			due = append(due, r)
		} else {
			stats.SkippedByTier++
		}
	}
	return due, stats
}
