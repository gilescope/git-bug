package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/git-bug/git-bug/cache"
)

// The activity pre-check moved off GraphQL onto REST so it draws on the
// separate core rate-limit pool, leaving GraphQL for actual content imports.
// The real win is conditional requests: a `GET /repos/{o}/{r}` carrying the
// stored ETag returns 304 Not Modified when nothing changed — and a 304 costs
// ZERO rate-limit budget. So polling a quiet fleet every cycle is effectively
// free, and GraphQL spend tracks new content rather than fleet size.
//
// Semantics are unchanged from the old batched GraphQL check: compare the
// repo's updated_at against lastImportTime. Only the transport differs.
const (
	confActivityETag      = "git-bug.bridge.github.activity.etag"
	confActivityUpdatedAt = "git-bug.bridge.github.activity.updatedAt"
)

// githubRESTBase is overridable in tests to point at an httptest server.
var githubRESTBase = "https://api.github.com"

// activityResult is the outcome of one conditional repo GET.
type activityResult struct {
	updatedAt   time.Time
	etag        string
	notModified bool
}

// fetchActivity does a single conditional `GET /repos/{owner}/{project}`. With
// priorETag set, an unchanged repo returns notModified=true (a free 304). On a
// 200 it returns the fresh updated_at and the new ETag. Pure HTTP — no config
// I/O — so it's unit-testable against an httptest server.
func fetchActivity(ctx context.Context, client *http.Client, base, token, owner, project, priorETag string) (activityResult, error) {
	url := fmt.Sprintf("%s/repos/%s/%s", base, owner, project)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return activityResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	if priorETag != "" {
		req.Header.Set("If-None-Match", priorETag)
	}

	resp, err := client.Do(req)
	if err != nil {
		return activityResult{}, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotModified:
		return activityResult{notModified: true}, nil
	case http.StatusOK:
		var body struct {
			UpdatedAt time.Time `json:"updated_at"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			return activityResult{}, err
		}
		return activityResult{updatedAt: body.UpdatedAt, etag: resp.Header.Get("ETag")}, nil
	default:
		return activityResult{}, fmt.Errorf("github rest activity check %s/%s: HTTP %d", owner, project, resp.StatusCode)
	}
}

// restActivityCheck returns the repo's upstream updated_at using a conditional
// REST GET, persisting the ETag so the next cycle's poll can come back free
// (304). On 304 it reuses the stored updated_at — which still correctly
// reflects the last-known activity time, so a repo that changed earlier but was
// never imported (failed import) is still re-included by the caller's
// updated_at > lastImportTime test.
func restActivityCheck(ctx context.Context, token string, repo *cache.RepoCache, owner, project string) (time.Time, error) {
	cfg := repo.LocalConfig()
	priorETag, _ := cfg.ReadString(confActivityETag)

	res, err := fetchActivity(ctx, http.DefaultClient, githubRESTBase, token, owner, project, priorETag)
	if err != nil {
		return time.Time{}, err
	}
	if res.notModified {
		ua, _ := cfg.ReadTimestamp(confActivityUpdatedAt)
		return ua, nil
	}
	if res.etag != "" {
		_ = cfg.StoreString(confActivityETag, res.etag)
	}
	_ = cfg.StoreTimestamp(confActivityUpdatedAt, res.updatedAt)
	return res.updatedAt, nil
}
