package github

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/shurcooL/githubv4"
	m "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/bridge/github/mocks"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/repository"
)

// TestReadPrLiveEntry_MissingFile returns nil when cache absent.
func TestReadPrLiveEntry_MissingFile(t *testing.T) {
	repo := repository.CreateGoGitTestRepo(t, false)
	backend, err := cache.NewRepoCacheNoEvents(repo)
	require.NoError(t, err)
	defer backend.Close()

	got, err := ReadPrLiveEntry(backend, "https://github.com/owner/repo/pull/1")
	require.NoError(t, err)
	require.Nil(t, got)
}

// TestReadWritePrLiveEntry round-trips a snapshot through the cache.
func TestReadWritePrLiveEntry(t *testing.T) {
	repo := repository.CreateGoGitTestRepo(t, false)
	backend, err := cache.NewRepoCacheNoEvents(repo)
	require.NoError(t, err)
	defer backend.Close()

	now := time.Now().UTC().Truncate(time.Second)
	approved := "APPROVED"
	success := "SUCCESS"
	mergeable := "MERGEABLE"
	snap := &prLiveSnapshot{
		FetchedAt: now,
		PRs: map[string]PrLive{
			"https://github.com/owner/repo/pull/42": {
				ReviewRequests: []string{"alice", "myorg/backend"},
				ReviewDecision: &approved,
				Checks:         &success,
				IsDraft:        false,
				Mergeable:      &mergeable,
				UpdatedAt:      now,
				FetchedAt:      now,
			},
		},
	}

	require.NoError(t, writeLiveSnapshot(backend.LocalStorage(), snap))

	got, err := ReadPrLiveEntry(backend, "https://github.com/owner/repo/pull/42")
	require.NoError(t, err)
	require.NotNil(t, got)

	require.Equal(t, []string{"alice", "myorg/backend"}, got.ReviewRequests)
	require.NotNil(t, got.ReviewDecision)
	require.Equal(t, "APPROVED", *got.ReviewDecision)
	require.NotNil(t, got.Checks)
	require.Equal(t, "SUCCESS", *got.Checks)
	require.False(t, got.IsDraft)
	require.NotNil(t, got.Mergeable)
	require.Equal(t, "MERGEABLE", *got.Mergeable)
	require.Equal(t, now, got.UpdatedAt)
}

// TestReadPrLiveEntry_UnknownURL returns nil without error for a URL not in the cache.
func TestReadPrLiveEntry_UnknownURL(t *testing.T) {
	repo := repository.CreateGoGitTestRepo(t, false)
	backend, err := cache.NewRepoCacheNoEvents(repo)
	require.NoError(t, err)
	defer backend.Close()

	snap := &prLiveSnapshot{
		FetchedAt: time.Now(),
		PRs:       map[string]PrLive{},
	}
	require.NoError(t, writeLiveSnapshot(backend.LocalStorage(), snap))

	got, err := ReadPrLiveEntry(backend, "https://github.com/owner/repo/pull/999")
	require.NoError(t, err)
	require.Nil(t, got)
}

// TestSyncPrLiveState uses a mock client and verifies the cache is populated.
func TestSyncPrLiveState(t *testing.T) {
	clientMock := &mocks.Client{}

	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	reviewed := githubv4.PullRequestReviewDecision("APPROVED")
	mergeable := githubv4.MergeableState("MERGEABLE")

	// First (and only) page: one PR, no next page.
	clientMock.On("Query", m.Anything, m.AnythingOfType("*github.openPrLiveQuery"), m.Anything).
		Run(func(args m.Arguments) {
			q := args.Get(1).(*openPrLiveQuery)
			q.Repository.PullRequests.PageInfo.HasNextPage = false
			q.RateLimit.Remaining = 4000
			q.Repository.PullRequests.Nodes = []prLiveNode{
				{
					URL:            "https://github.com/owner/repo/pull/1",
					IsDraft:        false,
					Mergeable:      mergeable,
					ReviewDecision: &reviewed,
					UpdatedAt:      githubv4.DateTime{Time: ts},
					ReviewRequests: prReviewRequestConnection{
						Nodes: []prReviewRequestNode{
							{
								RequestedReviewer: prReviewRequestedReviewer{
									Typename: "User",
									User:     struct{ Login githubv4.String }{Login: "alice"},
								},
							},
							{
								RequestedReviewer: prReviewRequestedReviewer{
									Typename: "Team",
									Team: struct {
										Org  struct{ Login githubv4.String } `graphql:"organization"`
										Slug githubv4.String
									}{
										Org:  struct{ Login githubv4.String }{Login: "myorg"},
										Slug: "backend",
									},
								},
							},
						},
					},
					Commits: prCommitConnection{
						Nodes: []prCommitNode{
							{
								Commit: struct {
									StatusCheckRollup *struct {
										State githubv4.StatusState
									}
								}{
									StatusCheckRollup: &struct {
										State githubv4.StatusState
									}{State: "SUCCESS"},
								},
							},
						},
					},
				},
			}
		}).Return(nil)

	repo := repository.CreateGoGitTestRepo(t, false)
	backend, err := cache.NewRepoCacheNoEvents(repo)
	require.NoError(t, err)
	defer backend.Close()

	// Set up bridge config so SyncPrLiveState has owner/project.
	require.NoError(t, backend.LocalConfig().StoreString("git-bug.bridge.github.owner", "owner"))
	require.NoError(t, backend.LocalConfig().StoreString("git-bug.bridge.github.project", "repo"))
	require.NoError(t, backend.LocalConfig().StoreString("git-bug.bridge.github.default-login", "user"))

	client := &rateLimitHandlerClient{sc: clientMock}
	err = syncPrLiveStateWithClient(context.Background(), backend, client)
	require.NoError(t, err)
	clientMock.AssertExpectations(t)

	// Verify cache was written.
	got, err := ReadPrLiveEntry(backend, "https://github.com/owner/repo/pull/1")
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, []string{"alice", "myorg/backend"}, got.ReviewRequests)
	require.NotNil(t, got.ReviewDecision)
	require.Equal(t, "APPROVED", *got.ReviewDecision)
	require.NotNil(t, got.Checks)
	require.Equal(t, "SUCCESS", *got.Checks)
	require.False(t, got.IsDraft)
	require.NotNil(t, got.Mergeable)
	require.Equal(t, "MERGEABLE", *got.Mergeable)
	require.Equal(t, ts, got.UpdatedAt)
}

// TestFetchViewerLogin_FromConfig returns the configured login without hitting GitHub.
func TestFetchViewerLogin_FromConfig(t *testing.T) {
	repo := repository.CreateGoGitTestRepo(t, false)
	backend, err := cache.NewRepoCacheNoEvents(repo)
	require.NoError(t, err)
	defer backend.Close()

	require.NoError(t, backend.LocalConfig().StoreString("git-bug.bridge.github.owner", "owner"))
	require.NoError(t, backend.LocalConfig().StoreString("git-bug.bridge.github.project", "repo"))
	require.NoError(t, backend.LocalConfig().StoreString("git-bug.bridge.github.default-login", "gilescope"))

	login, err := FetchViewerLogin(backend)
	require.NoError(t, err)
	require.Equal(t, "gilescope", login)
}

// TestFetchViewerLogin_NoBridge returns empty string without error.
func TestFetchViewerLogin_NoBridge(t *testing.T) {
	repo := repository.CreateGoGitTestRepo(t, false)
	backend, err := cache.NewRepoCacheNoEvents(repo)
	require.NoError(t, err)
	defer backend.Close()

	login, err := FetchViewerLogin(backend)
	require.NoError(t, err)
	require.Equal(t, "", login)
}

// TestPrLiveSnapshot_JSONRoundtrip ensures the JSON file shape is stable.
func TestPrLiveSnapshot_JSONRoundtrip(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	decision := "REVIEW_REQUIRED"
	snap := prLiveSnapshot{
		FetchedAt: now,
		PRs: map[string]PrLive{
			"https://github.com/a/b/pull/5": {
				ReviewRequests: []string{"user1"},
				ReviewDecision: &decision,
				Checks:         nil,
				IsDraft:        true,
				Mergeable:      nil,
				UpdatedAt:      now,
				FetchedAt:      now,
			},
		},
	}
	data, err := json.Marshal(snap)
	require.NoError(t, err)

	var got prLiveSnapshot
	require.NoError(t, json.Unmarshal(data, &got))
	require.Equal(t, snap.FetchedAt, got.FetchedAt)
	entry := got.PRs["https://github.com/a/b/pull/5"]
	require.Equal(t, []string{"user1"}, entry.ReviewRequests)
	require.NotNil(t, entry.ReviewDecision)
	require.Equal(t, "REVIEW_REQUIRED", *entry.ReviewDecision)
	require.Nil(t, entry.Checks)
	require.True(t, entry.IsDraft)
}

func TestLiveStateDue(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	if !liveStateDue(nil, now) {
		t.Fatal("never fetched: due")
	}
	if !liveStateDue(&prLiveSnapshot{FetchedAt: now.Add(-LiveStateMaxAge - time.Second)}, now) {
		t.Fatal("older than the max age: due")
	}
	if liveStateDue(&prLiveSnapshot{FetchedAt: now.Add(-10 * time.Minute)}, now) {
		t.Fatal("fetched ten minutes ago: not due")
	}
}
