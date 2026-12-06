package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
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

// fetchRateLimit reads GitHub's /rate_limit endpoint (exempt — it never counts
// against any limit) and returns the GraphQL remaining/limit. Pure HTTP, so
// it's unit-testable against an httptest server.
func fetchRateLimit(ctx context.Context, client *http.Client, base, token string) (remaining, limit int, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/rate_limit", nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("rate_limit: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Resources struct {
			GraphQL struct {
				Remaining int `json:"remaining"`
				Limit     int `json:"limit"`
			} `json:"graphql"`
		} `json:"resources"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, 0, err
	}
	return body.Resources.GraphQL.Remaining, body.Resources.GraphQL.Limit, nil
}

// FetchGraphQLBudget returns the current GraphQL remaining/limit, read
// authoritatively from the exempt /rate_limit endpoint. Unlike the piggybacked
// LastRateLimit (which goes stale exactly when we succeed at NOT querying
// GraphQL — e.g. REST-poll cycles), this is always current and costs nothing.
// Returns 0,0 on error.
func FetchGraphQLBudget(ctx context.Context) (remaining, limit int) {
	tok, err := ghAuthToken("")
	if err != nil {
		return 0, 0
	}
	remaining, limit, err = fetchRateLimit(ctx, http.DefaultClient, githubRESTBase, tok.Value)
	if err != nil {
		return 0, 0
	}
	return remaining, limit
}

// budgetCache memoises the authoritative GraphQL budget briefly, so the
// in-cycle reserve floor can be both reliable AND called per-repo without
// spamming /rate_limit. The TTL is short so overshoot (spend within one TTL by
// concurrent workers) stays small.
var (
	budgetCacheMu   sync.Mutex
	budgetCacheRem  int
	budgetCacheLim  int
	budgetCacheTime time.Time
)

const budgetCacheTTL = 5 * time.Second

// CachedGraphQLBudget returns the GraphQL remaining/limit, refreshed from the
// exempt /rate_limit endpoint at most once per budgetCacheTTL. Reliable —
// unlike the piggybacked LastRateLimit, which reads 0/limit=0 (stale) exactly
// when a cycle is dominated by REST/zero-quota work, silently disabling any
// floor built on it. Returns 0,0 only if a fetch has never succeeded.
func CachedGraphQLBudget(ctx context.Context) (remaining, limit int) {
	budgetCacheMu.Lock()
	defer budgetCacheMu.Unlock()
	if budgetCacheLim > 0 && time.Since(budgetCacheTime) < budgetCacheTTL {
		return budgetCacheRem, budgetCacheLim
	}
	r, l := FetchGraphQLBudget(ctx)
	if l > 0 {
		budgetCacheRem, budgetCacheLim, budgetCacheTime = r, l, time.Now()
	}
	return r, l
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
