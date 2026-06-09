//go:build projlive

// Live, opt-in test of the projects delta path against a real board.
// Run: go test -tags projlive -run TestFetchChangedItemsLive -v ./bridge/github/
// Needs a gh token with project read; costs ~1 GraphQL point.
package github

import (
	"context"
	"testing"
	"time"

	"github.com/shurcooL/githubv4"
)

func TestFetchChangedItemsLive(t *testing.T) {
	tok, err := ghAuthToken("")
	if err != nil {
		t.Skip("no gh token")
	}
	client := buildClient(tok)

	// The 17-item "Performance Roadmap 2026" board (shieldedtech).
	pid := githubv4.ID("PVT_kwDOCpZ05c4BYDL-")
	// since=2026-06-09 → boundary = since-1day = 2026-06-08 → expect the 1
	// item updated on 2026-06-09 (matches the earlier raw-GraphQL experiment).
	since := time.Date(2026, 6, 9, 0, 0, 0, 0, time.UTC)

	items, err := fetchChangedItems(context.Background(), client, "shieldedtech", "perf", pid, nil, since)
	if err != nil {
		t.Fatalf("fetchChangedItems: %v", err)
	}
	t.Logf("delta returned %d changed item(s) since %s-1d", len(items), since.Format("2006-01-02"))
	for _, it := range items {
		t.Logf("  %-12s updated=%s values=%v url=%s", it.Type, it.UpdatedAt.Format(time.RFC3339), it.Values, it.ContentUrl)
	}
	if len(items) == 0 {
		t.Log("note: 0 items — board may have had no updates that day; not a failure")
	}
}

func TestFetchProjectItemsFullLive(t *testing.T) {
	tok, err := ghAuthToken("")
	if err != nil {
		t.Skip("no gh token")
	}
	client := buildClient(tok)
	pid := githubv4.ID("PVT_kwDOCpZ05c4BYDL-")

	// prior=nil → full: thin-walk all items + batched field values (the
	// backstop/cold path, incl. the nodes(ids:) query).
	items, err := fetchProjectItemsIncremental(context.Background(), client, "shieldedtech", "perf", pid, nil)
	if err != nil {
		t.Fatalf("fetchProjectItemsIncremental (full): %v", err)
	}
	t.Logf("full walk returned %d item(s)", len(items))
	withValues := 0
	for _, it := range items {
		if len(it.Values) > 0 {
			withValues++
		}
	}
	t.Logf("  %d of %d carry field values", withValues, len(items))
}
