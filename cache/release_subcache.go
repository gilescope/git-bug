package cache

import (
	"time"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entities/release"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

type RepoCacheRelease struct {
	*SubCache[*release.Release, *ReleaseExcerpt, *ReleaseCache]
}

func NewRepoCacheRelease(repo repository.ClockedRepo,
	resolvers func() entity.Resolvers,
	getUserIdentity getUserIdentityFunc) *RepoCacheRelease {

	makeCached := func(r *release.Release, entityUpdated func(id entity.Id) error) *ReleaseCache {
		return NewReleaseCache(r, repo, getUserIdentity, entityUpdated)
	}

	// indexData feeds bleve. We index tag, name, body, repo URL, asset
	// names — those are the strings a user is likely to type into the
	// search bar looking for a release.
	makeIndexData := func(c *ReleaseCache) []string {
		snap := c.Snapshot()
		out := []string{snap.Tag, snap.Name, snap.Body, snap.RepoURL, snap.TargetCommitish}
		for _, a := range snap.Assets {
			out = append(out, a.Name)
		}
		return out
	}

	actions := Actions[*release.Release]{
		ReadWithResolver:    release.ReadWithResolver,
		ReadAllWithResolver: release.ReadAllWithResolver,
		Remove:              release.Remove,
		RemoveAll:           release.RemoveAll,
		MergeAll:            release.MergeAll,
	}

	sc := NewSubCache[*release.Release, *ReleaseExcerpt, *ReleaseCache](
		repo, resolvers, getUserIdentity,
		makeCached, NewReleaseExcerpt, makeIndexData, actions,
		release.Typename, release.Namespace,
		formatVersion, defaultMaxLoadedBugs,
	)

	return &RepoCacheRelease{SubCache: sc}
}

// New creates a fresh release locally. The typical caller is the
// GitHub bridge — `git-bug release create` isn't exposed as a user
// command in v1 (releases are mirrored, not authored locally).
func (c *RepoCacheRelease) New(repoURL, tag, name, body, url, targetCommitish string, publishedAt, createdAt time.Time, isDraft, isPrerelease bool, assets []release.Asset) (*ReleaseCache, *release.CreateOperation, error) {
	author, err := c.getUserIdentity()
	if err != nil {
		return nil, nil, err
	}
	return c.NewRaw(author, time.Now().Unix(), repoURL, tag, name, body, url, targetCommitish, publishedAt, createdAt, isDraft, isPrerelease, assets, nil)
}

func (c *RepoCacheRelease) NewRaw(author identity.Interface, unixTime int64, repoURL, tag, name, body, url, targetCommitish string, publishedAt, createdAt time.Time, isDraft, isPrerelease bool, assets []release.Asset, metadata map[string]string) (*ReleaseCache, *release.CreateOperation, error) {
	r, op, err := release.Create(author, unixTime, repoURL, tag, name, body, url, targetCommitish, publishedAt, createdAt, isDraft, isPrerelease, assets, metadata)
	if err != nil {
		return nil, nil, err
	}
	if err := r.Commit(c.repo); err != nil {
		return nil, nil, err
	}
	cached, err := c.add(r)
	if err != nil {
		return nil, nil, err
	}
	return cached, op, nil
}

// FindByRepoTag looks up a release by (repo URL, tag). Used by the
// bridge importer as the dedup primary key — re-importing the same
// release shouldn't create a duplicate entity.
func (c *RepoCacheRelease) FindByRepoTag(repoURL, tag string) (*ReleaseCache, error) {
	excerpt, err := c.ResolveExcerptMatcher(func(e *ReleaseExcerpt) bool {
		return e.RepoURL == repoURL && e.Tag == tag
	})
	if err != nil {
		return nil, err
	}
	return c.Resolve(excerpt.Id())
}

// FindByGithubID looks up a release by its upstream GitHub node ID
// (stored in CreateMetadata at import time). This is the bridge's
// preferred dedup key — survives tag rename / repo move better than
// (repo, tag).
func (c *RepoCacheRelease) FindByGithubID(githubID string) (*ReleaseCache, error) {
	excerpt, err := c.ResolveExcerptMatcher(func(e *ReleaseExcerpt) bool {
		return e.CreateMetadata["github-id"] == githubID
	})
	if err != nil {
		return nil, err
	}
	return c.Resolve(excerpt.Id())
}
