package github

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
)

// maxIssueScanCommits bounds how far back we scan the default branch for
// closing keywords each cycle. Closures older than this were handled on a
// previous sync (or by the authoritative API import), so a recent window is
// enough and keeps the per-cycle work small.
const maxIssueScanCommits = 200

// closingKeywordRe matches a GitHub auto-close keyword immediately followed by a
// same-repo issue ref ("Closes #12", "Fixes: #3", "Resolved #9"). The keyword
// must be directly followed by "#N" (only [\s:] in between), so a cross-repo
// "Fixes owner/repo#9" does NOT match — exactly GitHub's same-repo-only rule.
var closingKeywordRe = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)[\s:]+#(\d+)`)

// parseClosedIssues returns the same-repo issue numbers a commit message
// declares it closes, per GitHub's keyword rules. Each issue needs its own
// keyword ("Fixes #1 and #2" closes only #1), matching GitHub's behaviour.
func parseClosedIssues(message string) []int {
	var out []int
	for _, m := range closingKeywordRe.FindAllStringSubmatch(message, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}

// defaultBranchName returns the upstream default branch (e.g. "trunk") from the
// origin/HEAD symref, or "" if it isn't set on the clone. Zero API quota.
func defaultBranchName(ctx context.Context, repoPath string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath,
		"symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "origin/")
}

// closedIssueNumbers scans the most recent maxIssueScanCommits commits on the
// branch for closing keywords and returns the set of same-repo issue numbers.
// Zero API quota.
func closedIssueNumbers(ctx context.Context, repoPath, branch string) map[int]bool {
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath, "log",
		"refs/remotes/origin/"+branch,
		fmt.Sprintf("-n%d", maxIssueScanCommits),
		"--format=%B%x1e"). // RS-delimit raw bodies so multi-line messages don't bleed
		Output()
	if err != nil {
		return nil
	}
	set := map[int]bool{}
	for _, msg := range strings.Split(string(out), "\x1e") {
		for _, n := range parseClosedIssues(msg) {
			set[n] = true
		}
	}
	return set
}

// inferClosedIssues closes open issues whose number is referenced by a closing
// keyword on the default branch — GitHub auto-closes these on merge to default,
// so we can mirror it with zero API quota. Best-effort and lower-confidence
// than PR inference (keyword convention, default-branch only); the git-infer
// marker keeps it idempotent so the authoritative API import corrects
// author/timestamp and overrides any wrong guess. Returns the count closed.
func inferClosedIssues(ctx context.Context, repo *cache.RepoCache, repoPath string) int {
	if repoPath == "" {
		return 0
	}
	author, err := repo.GetUserIdentity()
	if err != nil {
		return 0
	}
	branch := defaultBranchName(ctx, repoPath)
	if branch == "" {
		return 0
	}
	closed := closedIssueNumbers(ctx, repoPath, branch)
	if len(closed) == 0 {
		return 0
	}

	count := 0
	now := time.Now().Unix()
	for _, id := range repo.Bugs().AllIds() {
		if ctx.Err() != nil {
			break
		}
		ex, err := repo.Bugs().ResolveExcerpt(id)
		if err != nil || ex.Kind != common.IssueKind || ex.Status != common.OpenStatus {
			continue
		}
		n := numberFromGithubURL(ex.CreateMetadata[metaKeyGithubUrl])
		if n == 0 || !closed[n] {
			continue
		}
		b, err := repo.Bugs().Resolve(id)
		if err != nil {
			continue
		}
		if _, err := b.CloseRaw(author, now, map[string]string{"git-infer": "true"}); err == nil {
			count++
		}
	}
	return count
}
