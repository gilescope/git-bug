package github

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
)

// InferClosedPRs uses local git state to mark open PRs as closed when their
// remote branch has been deleted. This requires zero GitHub API quota — it
// runs git commands against the local clone.
//
// Call this after a git fetch --prune so refs/remotes/origin/* is current.
// The bridge's normal import will later add the authoritative SetStatusOp
// (with correct author/timestamp from GitHub's ClosedEvent); these inferred
// ops are a best-effort early update that unblocks search results while API
// quota is unavailable.
//
// Returns the number of PRs closed/merged by inference.
func InferClosedPRs(ctx context.Context, repo *cache.RepoCache, repoPath string) int {
	if repoPath == "" {
		return 0
	}
	// Refresh remote refs and prune deleted branches. Uses git protocol —
	// no GitHub GraphQL quota consumed.
	if err := FetchPrune(ctx, repoPath); err != nil {
		return 0 // non-fatal: no network, or not a git remote — skip inference
	}
	return inferClosedPRs(ctx, repo, repoPath)
}

// inferClosedPRs is the quota-free inference body without the fetch. Callers
// that have already run FetchPrune (e.g. SelectActiveRepos' local pass) use
// this to avoid a redundant second fetch.
func inferClosedPRs(ctx context.Context, repo *cache.RepoCache, repoPath string) int {
	if repoPath == "" {
		return 0
	}
	author, err := repo.GetUserIdentity()
	if err != nil {
		return 0 // can't create ops without an author
	}

	count := 0
	for _, id := range repo.Bugs().AllIds() {
		if ctx.Err() != nil {
			break
		}
		ex, err := repo.Bugs().ResolveExcerpt(id)
		if err != nil {
			continue
		}
		// Only open PRs with a known remote branch are candidates.
		if ex.Kind != common.PRKind || ex.Status != common.OpenStatus || ex.HeadRef == "" {
			continue
		}

		// Strip "refs/heads/" prefix to get the plain branch name.
		branch := strings.TrimPrefix(ex.HeadRef, "refs/heads/")
		remoteRef := "refs/remotes/origin/" + branch

		// Check whether the remote branch still exists.
		checkCmd := exec.CommandContext(ctx, "git", "-C", repoPath, "rev-parse", "--verify", "--quiet", remoteRef)
		if checkCmd.Run() == nil {
			continue // branch alive → PR still open
		}

		// Branch is gone. Load the full bug to get HeadCommit and BaseRef.
		b, err := repo.Bugs().Resolve(id)
		if err != nil {
			continue
		}
		snap := b.Snapshot()
		headCommit := snap.HeadCommit
		baseRef := strings.TrimPrefix(snap.BaseRef, "refs/heads/")

		// Determine whether it was merged (commit reachable from base) or closed.
		status := common.ClosedStatus
		mergeCommit := ""
		if headCommit != "" && baseRef != "" {
			remoteBase := "refs/remotes/origin/" + baseRef
			isAncCmd := exec.CommandContext(ctx, "git", "-C", repoPath,
				"merge-base", "--is-ancestor", headCommit, remoteBase)
			if isAncCmd.Run() == nil {
				// Commit is reachable: regular merge. Find the merge commit.
				if mc := findMergeCommit(ctx, repoPath, headCommit, remoteBase); mc != "" {
					status = common.MergedStatus
					mergeCommit = mc
				}
				// If no merge commit found (can happen with linear merges), treat as closed.
			}
		}

		// Squash/rebase merges leave the PR's head commit unreachable from the
		// base, so the ancestor check above misses them. GitHub's default squash
		// commit subject ends with "(#N)"; if such a commit exists on the base
		// branch, the PR was merged, not closed. N comes from the stored
		// github-url. The git-infer marker keeps it idempotent — the API import
		// corrects merge-commit/author/timestamp later.
		if status == common.ClosedStatus && baseRef != "" {
			if prNum := numberFromGithubURL(ex.CreateMetadata[metaKeyGithubUrl]); prNum > 0 {
				if mc := findSquashMergeCommit(ctx, repoPath, baseRef, prNum); mc != "" {
					status = common.MergedStatus
					mergeCommit = mc
				}
			}
		}

		// Apply the inferred status. These ops have no github-id metadata, so
		// the real bridge import will add a second SetStatusOp with the correct
		// author/timestamp — both ops set the same status, so the result is
		// idempotent.
		now := time.Now().Unix()
		switch status {
		case common.MergedStatus:
			_, err = b.MergeRaw(author, now, mergeCommit, map[string]string{"git-infer": "true"})
		default:
			_, err = b.CloseRaw(author, now, map[string]string{"git-infer": "true"})
		}
		if err == nil {
			count++
		}
	}
	return count
}

// findSquashMergeCommit looks for a commit on the base branch whose subject
// ends with "(#N)" — GitHub's default squash-merge subject for PR N. Returns
// the commit SHA, or "" if none. Only the subject is matched (not the body), so
// a commit that merely references the PR doesn't count as its merge.
func findSquashMergeCommit(ctx context.Context, repoPath, baseRef string, prNum int) string {
	marker := fmt.Sprintf("(#%d)", prNum)
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath, "log",
		"refs/remotes/origin/"+baseRef, "--grep", marker, "--fixed-strings",
		"--format=%H %s").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		sha, subject, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if strings.HasSuffix(strings.TrimSpace(subject), marker) {
			return sha
		}
	}
	return ""
}

// findMergeCommit finds the merge commit on remoteBase whose parent list
// includes headCommit. Returns the merge commit SHA or "".
func findMergeCommit(ctx context.Context, repoPath, headCommit, remoteBase string) string {
	// Walk ancestry-path commits from headCommit to remoteBase, looking for
	// a merge commit that has headCommit as a direct parent.
	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "log",
		"--ancestry-path", "--merges", "--format=%H %P",
		headCommit+".."+remoteBase)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		for _, p := range parts[1:] {
			if strings.HasPrefix(p, headCommit[:7]) || p == headCommit {
				return parts[0]
			}
		}
	}
	return ""
}
