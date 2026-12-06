package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/shurcooL/githubv4"

	"github.com/git-bug/git-bug/bridge/core/auth"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/query"
	"github.com/git-bug/git-bug/repository"
)

const liveStateFileName = "pr-live-state.json"

// PrLive holds the live GitHub state for an open pull-request,
// fetched during background sync and cached offline.
// Null for issues or when the cache has never been populated.
type PrLive struct {
	// ReviewRequests are the GitHub logins and "org/slug" team identifiers
	// that have been asked to review (e.g. ["alice", "myorg/backend"]).
	ReviewRequests []string `json:"reviewRequests"`
	// ReviewDecision is APPROVED | CHANGES_REQUESTED | REVIEW_REQUIRED, or nil.
	ReviewDecision *string `json:"reviewDecision,omitempty"`
	// Checks is the aggregate CI rollup state from the latest commit:
	// SUCCESS | FAILURE | PENDING | ERROR | EXPECTED, or nil when absent.
	Checks *string `json:"checks,omitempty"`
	// IsDraft is true when the PR is in draft state.
	IsDraft bool `json:"isDraft"`
	// Mergeable is MERGEABLE | CONFLICTING | UNKNOWN, or nil when GitHub has
	// not yet computed a mergeability verdict.
	Mergeable *string `json:"mergeable,omitempty"`
	// UpdatedAt is when GitHub last updated the PR.
	UpdatedAt time.Time `json:"updatedAt"`
	// FetchedAt is when this entry was last retrieved from GitHub.
	FetchedAt time.Time `json:"fetchedAt"`
}

// prLiveSnapshot is the on-disk JSON shape. Keyed by PR URL for O(1)
// lookup in the resolver. The map is written atomically via LocalStorage.
type prLiveSnapshot struct {
	FetchedAt time.Time         `json:"fetchedAt"`
	PRs       map[string]PrLive `json:"prs"`
}

// ReadPrLiveEntry returns the cached live state for a single PR URL, or nil
// when the cache file is absent or the URL is not in it. Callers should treat
// nil as "not cached yet" rather than an error.
func ReadPrLiveEntry(repo *cache.RepoCache, prURL string) (*PrLive, error) {
	snap, err := readLiveSnapshot(repo.LocalStorage())
	if err != nil || snap == nil {
		return nil, err
	}
	entry, ok := snap.PRs[prURL]
	if !ok {
		return nil, nil
	}
	return &entry, nil
}

// FetchViewerLogin returns the GitHub login configured for this repo's bridge,
// reading it from local git config (no network call). Returns "" when no
// GitHub bridge is configured.
func FetchViewerLogin(repo *cache.RepoCache) (string, error) {
	cfg, err := readGithubConfig(repo)
	if err != nil {
		return "", err
	}
	if cfg == nil {
		return "", nil
	}
	return cfg.login, nil
}

// SyncPrLiveState fetches the current open-PR live state from GitHub for the
// given repo and writes it to the per-repo cache at
// $repo/.git/git-bug/pr-live-state.json.
//
// Returns nil immediately when the repo has no GitHub bridge configured.
// Rate limiting is the caller's: the sync loop's budget gate and activity
// tiers decide whether this repo is synced at all. Cost: one query per 40
// open PRs.
func SyncPrLiveState(ctx context.Context, repo *cache.RepoCache) error {
	cfg, err := readGithubConfig(repo)
	if err != nil {
		return err
	}
	if cfg == nil {
		return nil // no bridge — skip silently
	}

	var tok *auth.Token
	if t, err := ghAuthToken(cfg.login); err == nil {
		tok = t
	} else {
		creds, err2 := auth.List(repo,
			auth.WithTarget(target),
			auth.WithKind(auth.KindToken),
			auth.WithMeta(auth.MetaKeyLogin, cfg.login),
		)
		if err2 != nil {
			return fmt.Errorf("find github token: %w", err2)
		}
		if len(creds) == 0 {
			return ErrMissingIdentityToken
		}
		tok = creds[0].(*auth.Token)
	}

	client := buildClient(tok)
	return syncPrLiveStateWithClient(ctx, repo, client)
}

// syncPrLiveStateWithClient is the testable core: accepts an injected client.
func syncPrLiveStateWithClient(ctx context.Context, repo *cache.RepoCache, client *rateLimitHandlerClient) error {
	cfg, err := readGithubConfig(repo)
	if err != nil {
		return err
	}
	if cfg == nil {
		return nil
	}

	prs := make(map[string]PrLive)
	var cursor *githubv4.String

	for {
		var q openPrLiveQuery
		vars := map[string]interface{}{
			"owner": githubv4.String(cfg.owner),
			"name":  githubv4.String(cfg.project),
			"after": cursor,
		}
		if err := client.sc.Query(ctx, &q, vars); err != nil {
			return fmt.Errorf("pr live state query: %w", err)
		}
		noteRateLimit("prLiveState", cfg.owner, cfg.project, q.RateLimit)

		fetchedAt := time.Now()
		for i := range q.Repository.PullRequests.Nodes {
			n := &q.Repository.PullRequests.Nodes[i]
			entry := PrLive{
				IsDraft:   bool(n.IsDraft),
				UpdatedAt: n.UpdatedAt.Time,
				FetchedAt: fetchedAt,
			}

			// Mergeable
			s := string(n.Mergeable)
			if s != "" {
				entry.Mergeable = &s
			}

			// ReviewDecision
			if n.ReviewDecision != nil {
				rd := string(*n.ReviewDecision)
				entry.ReviewDecision = &rd
			}

			// ReviewRequests: "login" for users, "org/slug" for teams
			for _, rr := range n.ReviewRequests.Nodes {
				switch rr.RequestedReviewer.Typename {
				case "User":
					entry.ReviewRequests = append(entry.ReviewRequests, string(rr.RequestedReviewer.User.Login))
				case "Team":
					org := string(rr.RequestedReviewer.Team.Org.Login)
					slug := string(rr.RequestedReviewer.Team.Slug)
					entry.ReviewRequests = append(entry.ReviewRequests, org+"/"+slug)
				}
			}
			if entry.ReviewRequests == nil {
				entry.ReviewRequests = []string{}
			}

			// Latest-commit CI status
			if len(n.Commits.Nodes) > 0 {
				rollup := n.Commits.Nodes[0].Commit.StatusCheckRollup
				if rollup != nil {
					cs := string(rollup.State)
					entry.Checks = &cs
				}
			}

			prs[string(n.URL)] = entry
		}

		if !q.Repository.PullRequests.PageInfo.HasNextPage {
			break
		}
		c := q.Repository.PullRequests.PageInfo.EndCursor
		cursor = &c
	}

	snap := &prLiveSnapshot{
		FetchedAt: time.Now(),
		PRs:       prs,
	}
	return writeLiveSnapshot(repo.LocalStorage(), snap)
}

// LiveStateMaxAge is how stale a repo's live PR state may get before a sync
// cycle refreshes it even though the repo showed no activity: a review request
// or a CI result is not activity the tiering sees.
const LiveStateMaxAge = time.Hour

// LiveStateDue reports whether the repo has open PRs and its live state is
// missing or older than LiveStateMaxAge. Local only: no GitHub contact.
func LiveStateDue(repo *cache.RepoCache, now time.Time) bool {
	q, err := query.Parse("kind:pr status:open status:draft")
	if err != nil {
		return false
	}
	open, err := repo.Bugs().Query(q)
	if err != nil || len(open) == 0 {
		return false
	}
	snap, err := readLiveSnapshot(repo.LocalStorage())
	return err != nil || liveStateDue(snap, now)
}

func liveStateDue(snap *prLiveSnapshot, now time.Time) bool {
	return snap == nil || now.Sub(snap.FetchedAt) > LiveStateMaxAge
}

// openPrLiveQuery is the GraphQL query shape for fetching live PR data.
// 40 a page: 100, each with review requests and a checks rollup, outruns
// GitHub's ~10 s gateway on a busy repo (a 502 on midnight-node). Paged.
type openPrLiveQuery struct {
	Repository struct {
		PullRequests struct {
			Nodes    []prLiveNode
			PageInfo struct {
				EndCursor   githubv4.String
				HasNextPage bool
			}
		} `graphql:"pullRequests(states: OPEN, first: 40, after: $after)"`
	} `graphql:"repository(owner: $owner, name: $name)"`
	RateLimit rateLimit
}

type prLiveNode struct {
	URL            githubv4.String
	IsDraft        githubv4.Boolean
	Mergeable      githubv4.MergeableState
	ReviewDecision *githubv4.PullRequestReviewDecision
	UpdatedAt      githubv4.DateTime
	ReviewRequests prReviewRequestConnection `graphql:"reviewRequests(first: 20)"`
	Commits        prCommitConnection        `graphql:"commits(last: 1)"`
}

type prReviewRequestConnection struct {
	Nodes []prReviewRequestNode
}

type prReviewRequestNode struct {
	RequestedReviewer prReviewRequestedReviewer
}

type prReviewRequestedReviewer struct {
	Typename githubv4.String `graphql:"__typename"`
	User     struct {
		Login githubv4.String
	} `graphql:"... on User"`
	Team struct {
		Org  struct{ Login githubv4.String } `graphql:"organization"`
		Slug githubv4.String
	} `graphql:"... on Team"`
}

type prCommitConnection struct {
	Nodes []prCommitNode
}

type prCommitNode struct {
	Commit struct {
		StatusCheckRollup *struct {
			State githubv4.StatusState
		}
	}
}

// readLiveSnapshot reads the cache file from LocalStorage.
// Returns (nil, nil) when the file doesn't exist.
func readLiveSnapshot(ls repository.LocalStorage) (*prLiveSnapshot, error) {
	f, err := ls.Open(liveStateFileName)
	if err != nil {
		if isNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var snap prLiveSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("parse %s: %w", liveStateFileName, err)
	}
	return &snap, nil
}

// writeLiveSnapshot writes the snapshot to LocalStorage via a temp file and a
// rename: the GraphQL resolver reads this file concurrently and must never see
// it half-written.
func writeLiveSnapshot(ls repository.LocalStorage, snap *prLiveSnapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	tmp := liveStateFileName + ".tmp"
	f, err := ls.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return ls.Rename(tmp, liveStateFileName)
}

// isNotExist is a helper that works with both os.ErrNotExist and Billy's
// "file does not exist" errors (some Billy implementations wrap differently).
func isNotExist(err error) bool {
	if err == nil {
		return false
	}
	if os.IsNotExist(err) {
		return true
	}
	msg := err.Error()
	return msg == "file does not exist" ||
		msg == "file or directory does not exist"
}
