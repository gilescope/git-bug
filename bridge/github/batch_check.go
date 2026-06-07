package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shurcooL/githubv4"

	"github.com/git-bug/git-bug/cache"
)

const (
	batchCheckSize   = 20
	githubGraphQLURL = "https://api.github.com/graphql"
	// key format matches bridge.go's "git-bug.bridge.%s.lastImportTime" with name "github"
	bridgeLastImportKey = "git-bug.bridge.github.lastImportTime"
)

// batchSpec is the per-repo info needed for a batch activity pre-check.
type batchSpec struct {
	repo    *cache.RepoCache
	owner   string
	project string
	// since is the lastImportTime; zero means initial sync (always active).
	since time.Time
}

// FilterByActivity filters repos to those that have upstream activity since
// their lastImportTime. Repos with no GitHub bridge or with a zero
// lastImportTime (initial sync) are always returned. On any network/auth
// error the full list is returned — conservative: never silently skip.
//
// Up to batchCheckSize repos are queried in a single GraphQL request,
// so N repos costs ⌈N/batchCheckSize⌉ requests instead of N.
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
	// Zero-since (initial sync) are always active.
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

	for start := 0; start < len(toCheck); start += batchCheckSize {
		end := start + batchCheckSize
		if end > len(toCheck) {
			end = len(toCheck)
		}
		batch := toCheck[start:end]
		updatedAts, err := queryUpdatedAt(ctx, tok.Value, batch)
		if err != nil {
			// Query failed — conservatively include the whole batch.
			active = append(active, batch...)
			continue
		}
		for i, s := range batch {
			ua, ok := updatedAts[i]
			if !ok || ua.After(s.since) {
				active = append(active, s)
			}
		}
	}
	return active
}

// queryUpdatedAt sends one aliased GraphQL query for the batch and returns
// a map of batch-index → repository.updatedAt. Also refreshes the global
// rate-limit state.
func queryUpdatedAt(ctx context.Context, token string, specs []batchSpec) (map[int]time.Time, error) {
	var sb strings.Builder
	sb.WriteString("{\n")
	for i, s := range specs {
		fmt.Fprintf(&sb, "  r%d: repository(owner: %q, name: %q) { updatedAt }\n", i, s.owner, s.project)
	}
	sb.WriteString("  rateLimit { remaining limit resetAt }\n}")

	body, err := json.Marshal(map[string]string{"query": sb.String()})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, githubGraphQLURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github graphql batch check: HTTP %d", resp.StatusCode)
	}

	var result struct {
		Data   map[string]json.RawMessage `json:"data"`
		Errors []struct{ Message string }  `json:"errors"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if len(result.Errors) > 0 {
		return nil, fmt.Errorf("github graphql batch check: %s", result.Errors[0].Message)
	}

	// Refresh global rate-limit so the auto-sync gate stays current.
	if rl, ok := result.Data["rateLimit"]; ok {
		var v struct {
			Remaining int    `json:"remaining"`
			Limit     int    `json:"limit"`
			ResetAt   string `json:"resetAt"`
		}
		if json.Unmarshal(rl, &v) == nil {
			reset, _ := time.Parse(time.RFC3339, v.ResetAt)
			noteRateLimit("batchCheck", "", "", rateLimit{
				Remaining: githubv4.Int(v.Remaining),
				Limit:     githubv4.Int(v.Limit),
				ResetAt:   githubv4.DateTime{Time: reset},
			})
		}
	}

	out := make(map[int]time.Time, len(specs))
	for i := range specs {
		key := fmt.Sprintf("r%d", i)
		rawNode, ok := result.Data[key]
		if !ok {
			continue
		}
		var node struct {
			UpdatedAt time.Time `json:"updatedAt"`
		}
		if json.Unmarshal(rawNode, &node) == nil {
			out[i] = node.UpdatedAt
		}
	}
	return out, nil
}
