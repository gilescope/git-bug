package github

import (
	"context"
	"sync"
	"time"

	"github.com/git-bug/git-bug/cache"
)

const (
	// key format matches bridge.go's "git-bug.bridge.%s.lastImportTime" with name "github"
	bridgeLastImportKey = "git-bug.bridge.github.lastImportTime"
	// activityCheckConcurrency bounds parallel REST activity checks. Most come
	// back as free 304s, so this just keeps wall-clock down on a large fleet.
	activityCheckConcurrency = 16
)

// batchSpec is the per-repo info needed for an activity pre-check.
type batchSpec struct {
	repo    *cache.RepoCache
	owner   string
	project string
	// since is the lastImportTime; zero means initial sync (always active).
	since time.Time
}

// FilterByActivity filters repos to those that have upstream activity since
// their lastImportTime. Repos with no GitHub bridge or with a zero
// lastImportTime (initial sync) are always returned. On any per-repo error the
// repo is included — conservative: never silently skip.
//
// The check is a conditional REST GET per repo (see rest_activity.go), so it
// draws on the core rate-limit pool, not GraphQL, and unchanged repos cost
// nothing (304). GraphQL budget is thus reserved for actual content imports.
func FilterByActivity(ctx context.Context, repos []*cache.RepoCache) []*cache.RepoCache {
	if len(repos) == 0 {
		return nil
	}

	var specs []batchSpec
	var noGithub []*cache.RepoCache
	for _, r := range repos {
		cfg, err := readGithubConfig(r)
		if err != nil || cfg == nil {
			noGithub = append(noGithub, r)
			continue
		}
		since, _ := r.LocalConfig().ReadTimestamp(bridgeLastImportKey)
		specs = append(specs, batchSpec{repo: r, owner: cfg.owner, project: cfg.project, since: since})
	}

	active := filterSpecs(ctx, specs)

	out := make([]*cache.RepoCache, 0, len(active)+len(noGithub))
	for _, s := range active {
		out = append(out, s.repo)
	}
	out = append(out, noGithub...)
	return out
}

func filterSpecs(ctx context.Context, specs []batchSpec) []batchSpec {
	// Zero-since (initial sync) are always active and need no check.
	var toCheck, active []batchSpec
	for _, s := range specs {
		if s.since.IsZero() {
			active = append(active, s)
		} else {
			toCheck = append(toCheck, s)
		}
	}
	if len(toCheck) == 0 {
		return active
	}

	tok, err := ghAuthToken("")
	if err != nil {
		// No token — include everything conservatively.
		return specs
	}

	var mu sync.Mutex
	sem := make(chan struct{}, activityCheckConcurrency)
	var wg sync.WaitGroup
	for _, s := range toCheck {
		wg.Add(1)
		go func(s batchSpec) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			updatedAt, err := restActivityCheck(ctx, tok.Value, s.repo, s.owner, s.project)
			switch {
			case err != nil || updatedAt.After(s.since):
				// Failed (include conservatively) or genuinely active.
				mu.Lock()
				active = append(active, s)
				mu.Unlock()
			default:
				// Confirmed quiet via the (free) conditional check — record the
				// contact so the tier gate can skip even this until due again.
				MarkChecked(s.repo)
			}
		}(s)
	}
	wg.Wait()
	return active
}
