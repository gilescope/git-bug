package github

import (
	"context"
	"os/exec"
	"strconv"
	"strings"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/common"
)

// pullRefHeads returns a map of PR number → head commit SHA, read from
// `git ls-remote origin refs/pull/*/head`. Zero GitHub API quota — git protocol
// only. Returns an empty map on any error (offline, not a git remote, a fork
// with no pull refs advertised).
//
// Pull refs live on the upstream repo where PRs are opened; a fork advertises
// none. Our fleet clones have origin = upstream, so origin is correct.
func pullRefHeads(ctx context.Context, repoPath string) map[int]string {
	if repoPath == "" {
		return nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath,
		"ls-remote", "origin", "refs/pull/*/head").Output()
	if err != nil {
		return nil
	}
	return parsePullRefs(string(out))
}

// parsePullRefs turns `ls-remote` output ("<sha>\trefs/pull/<N>/head" per line)
// into a PR-number → SHA map. Malformed lines and non-integer numbers are
// skipped — the input is GitHub-controlled, so never trust its shape.
func parsePullRefs(lsRemoteOut string) map[int]string {
	heads := map[int]string{}
	for _, line := range strings.Split(strings.TrimSpace(lsRemoteOut), "\n") {
		sha, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if !strings.HasPrefix(ref, "refs/pull/") || !strings.HasSuffix(ref, "/head") {
			continue
		}
		numStr := strings.TrimSuffix(strings.TrimPrefix(ref, "refs/pull/"), "/head")
		n, err := strconv.Atoi(numStr)
		if err != nil || n < 0 || sha == "" {
			continue
		}
		heads[n] = sha
	}
	return heads
}

// numberFromGithubURL extracts the trailing number N from a GitHub issue/PR URL
// (".../pull/123", ".../issues/45"). Returns 0 if absent or unparseable.
func numberFromGithubURL(url string) int {
	idx := strings.LastIndex(url, "/")
	if idx < 0 || idx+1 >= len(url) {
		return 0
	}
	n, err := strconv.Atoi(url[idx+1:])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// pullRefActivity reports whether the upstream repo has PR activity our store
// hasn't seen yet — a newly-opened PR (a number beyond our highest known), or
// new commits on an open PR (head SHA ≠ our stored HeadCommit). Zero GitHub API
// quota.
//
// This is the wake-up signal branch-commit recency can't give: it catches
// fork-based PRs (which create no branch in origin) and PRs opened with no push
// to a tracked branch. We learn only THAT something changed, not its content —
// enough to promote the repo so the next API sync spends budget where there is
// genuinely news.
func pullRefActivity(ctx context.Context, repo *cache.RepoCache, repoPath string) bool {
	heads := pullRefHeads(ctx, repoPath)
	if len(heads) == 0 {
		return false
	}

	maxRemote := 0
	for n := range heads {
		if n > maxRemote {
			maxRemote = n
		}
	}

	maxKnown := 0
	for _, id := range repo.Bugs().AllIds() {
		ex, err := repo.Bugs().ResolveExcerpt(id)
		if err != nil || ex.Kind != common.PRKind {
			continue
		}
		n := numberFromGithubURL(ex.CreateMetadata[metaKeyGithubUrl])
		if n > maxKnown {
			maxKnown = n
		}
		// Open PR whose head moved upstream → new commits or a force-push.
		if ex.Status == common.OpenStatus && n > 0 && ex.HeadCommit != "" {
			if sha, ok := heads[n]; ok && sha != ex.HeadCommit {
				return true
			}
		}
	}

	// A PR number beyond our highest known → at least one PR opened since.
	return maxRemote > maxKnown
}
