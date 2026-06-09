package github

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/cache"
)

const (
	// releaseSyncBackstop bounds how long we go without a full release walk when
	// the tag diff shows nothing new — it catches edits to existing releases
	// (body/assets) that don't change the tag, which the tag diff can't see.
	releaseSyncBackstop = 24 * time.Hour
	// bridgeReleasesSyncKey persists the last successful release sync time.
	bridgeReleasesSyncKey = "git-bug.bridge.github.releases.lastSyncAt"
)

// parseTags turns `git ls-remote --tags` output into a sorted, de-duplicated
// list of tag names. Peeled "^{}" entries (annotated tags) collapse onto their
// tag name; malformed lines are skipped — the input is GitHub-controlled.
func parseTags(lsRemoteOut string) []string {
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(lsRemoteOut), "\n") {
		_, ref, ok := strings.Cut(line, "\t")
		if !ok || !strings.HasPrefix(ref, "refs/tags/") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(ref, "refs/tags/"), "^{}")
		if name != "" {
			seen[name] = true
		}
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// remoteTags lists upstream tags via `git ls-remote --tags origin`. Zero GitHub
// API quota — git protocol only. Returns nil on any error.
func remoteTags(ctx context.Context, repoPath string) []string {
	if repoPath == "" {
		return nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath, "ls-remote", "--tags", "origin").Output()
	if err != nil {
		return nil
	}
	return parseTags(string(out))
}

// hasUnknownReleaseTags reports whether any upstream tag is absent from the
// local release store — i.e. a release we haven't imported yet. Zero API quota.
func hasUnknownReleaseTags(ctx context.Context, repo *cache.RepoCache, repoPath, repoURL string) bool {
	for _, tag := range remoteTags(ctx, repoPath) {
		if _, err := repo.Releases().FindByRepoTag(repoURL, tag); err != nil {
			return true // not found (or unreadable) → treat as new, sync
		}
	}
	return false
}

// ShouldSyncReleases gates the quota-costing release walk on a zero-quota tag
// diff: sync when ls-remote shows a tag we haven't imported, or once per
// backstop to catch edits to existing releases that don't change the tag.
// Returns false for repos without a github bridge.
func ShouldSyncReleases(ctx context.Context, repo *cache.RepoCache, repoPath string) bool {
	cfg, err := readGithubConfig(repo)
	if err != nil || cfg == nil {
		return false
	}
	repoURL := fmt.Sprintf("https://github.com/%s/%s", cfg.owner, cfg.project)
	if hasUnknownReleaseTags(ctx, repo, repoPath, repoURL) {
		return true
	}
	last, _ := repo.LocalConfig().ReadTimestamp(bridgeReleasesSyncKey)
	return last.IsZero() || time.Since(last) >= releaseSyncBackstop
}

// WriteReleaseSyncTime records now as the last successful release sync, used by
// the backstop in ShouldSyncReleases.
func WriteReleaseSyncTime(repo *cache.RepoCache) {
	_ = repo.LocalConfig().StoreTimestamp(bridgeReleasesSyncKey, time.Now())
}

// SyncReleases imports the repository's GitHub releases into the local store.
// Lifted out of ImportAll (like SyncProjects / SyncWorkflowMetrics) so it can
// be gated independently — release import no longer runs on every issue/PR
// sync. No-op for repos without a github bridge configured. Reuses the importer
// in releasesOnly mode so the full import pipeline (ensureRelease, asset
// pagination, ghost-author fallback) is shared, not duplicated.
func SyncReleases(ctx context.Context, repo *cache.RepoCache) error {
	cfg, err := readGithubConfig(repo)
	if err != nil || cfg == nil {
		return nil
	}
	tok, err := ghAuthToken(cfg.login)
	if err != nil {
		return err
	}
	gi := &githubImporter{
		conf: core.Configuration{
			confKeyOwner:        cfg.owner,
			confKeyProject:      cfg.project,
			confKeyDefaultLogin: cfg.login,
		},
		client:       buildClient(tok),
		releasesOnly: true,
	}
	events, err := gi.ImportAll(ctx, repo, time.Time{})
	if err != nil {
		return err
	}
	for ev := range events {
		if ev.Event == core.ImportEventError && ev.Err != context.Canceled {
			return ev.Err
		}
	}
	return nil
}
