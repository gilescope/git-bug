package cache

import (
	"time"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entities/release"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

// ReleaseCache wraps a release.Release with caching + locking + change
// notifications, mirroring BugCache / MetricCache.
type ReleaseCache struct {
	CachedEntityBase[*release.Snapshot, release.Operation]
}

func NewReleaseCache(r *release.Release, repo repository.ClockedRepo, getUserIdentity getUserIdentityFunc, entityUpdated func(id entity.Id) error) *ReleaseCache {
	return &ReleaseCache{
		CachedEntityBase: CachedEntityBase[*release.Snapshot, release.Operation]{
			repo:            repo,
			entityUpdated:   entityUpdated,
			getUserIdentity: getUserIdentity,
			entity:          newWithSnapshot[*release.Snapshot, release.Operation](r),
		},
	}
}

// Edit patches the mutable header fields of a release. Pointer args:
// nil = leave alone; non-nil = overwrite (even if zero).
func (c *ReleaseCache) Edit(name, body, url *string, isDraft, isPrerelease *bool) (*release.EditOperation, error) {
	author, err := c.getUserIdentity()
	if err != nil {
		return nil, err
	}
	return c.EditRaw(author, time.Now().Unix(), name, body, url, isDraft, isPrerelease, nil)
}

func (c *ReleaseCache) EditRaw(author identity.Interface, unixTime int64, name, body, url *string, isDraft, isPrerelease *bool, metadata map[string]string) (*release.EditOperation, error) {
	c.mu.Lock()
	op, err := release.Edit(c.entity, author, unixTime, name, body, url, isDraft, isPrerelease, metadata)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if err := c.entity.CommitAsNeeded(c.repo); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.mu.Unlock()
	return op, c.notifyUpdated()
}

// AddAsset appends or overwrites an asset entry (by Name).
func (c *ReleaseCache) AddAsset(asset release.Asset) (*release.AddAssetOperation, error) {
	author, err := c.getUserIdentity()
	if err != nil {
		return nil, err
	}
	return c.AddAssetRaw(author, time.Now().Unix(), asset, nil)
}

func (c *ReleaseCache) AddAssetRaw(author identity.Interface, unixTime int64, asset release.Asset, metadata map[string]string) (*release.AddAssetOperation, error) {
	c.mu.Lock()
	op, err := release.AddAsset(c.entity, author, unixTime, asset, metadata)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if err := c.entity.CommitAsNeeded(c.repo); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.mu.Unlock()
	return op, c.notifyUpdated()
}

// RemoveAsset drops an asset by Name. Non-existent name is a no-op.
func (c *ReleaseCache) RemoveAsset(name string) (*release.RemoveAssetOperation, error) {
	author, err := c.getUserIdentity()
	if err != nil {
		return nil, err
	}
	return c.RemoveAssetRaw(author, time.Now().Unix(), name, nil)
}

func (c *ReleaseCache) RemoveAssetRaw(author identity.Interface, unixTime int64, name string, metadata map[string]string) (*release.RemoveAssetOperation, error) {
	c.mu.Lock()
	op, err := release.RemoveAsset(c.entity, author, unixTime, name, metadata)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if err := c.entity.CommitAsNeeded(c.repo); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.mu.Unlock()
	return op, c.notifyUpdated()
}
