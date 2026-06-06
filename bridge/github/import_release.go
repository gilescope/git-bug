package github

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shurcooL/githubv4"

	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/release"
	"github.com/git-bug/git-bug/entity"
)

// ensureRelease mirrors one GitHub release into the local store.
// Idempotent: a re-import with no upstream changes is a cache lookup
// and no writes. When upstream has changed, we emit minimal deltas
// (an EditOperation for header drift; AddAsset / RemoveAsset for the
// asset diff) so the op log stays a faithful change history.
func (gi *githubImporter) ensureRelease(ctx context.Context, repo *cache.RepoCache, node *releaseNode) error {
	id := parseId(node.Id)

	// Author may be nil (e.g. release created by a deleted user) — fall
	// back to the ghost identity like the issue importer does.
	author, err := gi.ensurePerson(ctx, repo, node.Author.toActor())
	if err != nil {
		return err
	}

	tag := strings.TrimSpace(string(node.TagName))
	if tag == "" {
		// A release without a tag is malformed at our end (tag is the
		// identity field) — skip with a warning so the rest of the
		// import doesn't fail.
		gi.out <- core.NewImportWarning(fmt.Errorf("release %s has empty tag, skipping", id), "")
		return nil
	}

	// Pull the rest of the assets if the inline page was truncated.
	assets, err := gi.collectAssets(ctx, node)
	if err != nil {
		return err
	}

	repoURL := gi.repoURL()
	name := strOr(node.Name, "")
	body := strOr(node.Description, "")
	url := node.Url.String()
	target := ""
	if node.TagCommit != nil {
		target = string(node.TagCommit.Oid)
	}
	var published time.Time
	if node.PublishedAt != nil {
		published = node.PublishedAt.Time
	}
	created := node.CreatedAt.Time

	// Dedup primary key: GitHub node id stored in CreateMetadata.
	existing, err := repo.Releases().FindByGithubID(id)
	if err != nil && !entity.IsErrNotFound(err) {
		return err
	}

	if err != nil && entity.IsErrNotFound(err) {
		// First sight — create.
		c, _, createErr := repo.Releases().NewRaw(
			author,
			node.CreatedAt.Time.Unix(),
			repoURL,
			tag,
			name,
			body,
			url,
			target,
			published,
			created,
			bool(node.IsDraft),
			bool(node.IsPrerelease),
			assets,
			map[string]string{
				core.MetaKeyOrigin: target,
				metaKeyGithubId:    id,
				metaKeyGithubUrl:   url,
			},
		)
		if createErr != nil {
			return fmt.Errorf("release create %s: %w", tag, createErr)
		}
		gi.out <- core.NewImportRelease(c.Id(), fmt.Sprintf("created %s", tag))
		return nil
	}

	// Already mirrored — diff against current snapshot and emit deltas.
	snap := existing.Snapshot()
	changes := 0

	var newName, newBody, newURL *string
	if snap.Name != name {
		v := name
		newName = &v
	}
	if snap.Body != body {
		v := body
		newBody = &v
	}
	if snap.URL != url {
		v := url
		newURL = &v
	}
	var newDraft, newPre *bool
	if snap.IsDraft != bool(node.IsDraft) {
		v := bool(node.IsDraft)
		newDraft = &v
	}
	if snap.IsPrerelease != bool(node.IsPrerelease) {
		v := bool(node.IsPrerelease)
		newPre = &v
	}
	if newName != nil || newBody != nil || newURL != nil || newDraft != nil || newPre != nil {
		_, err := existing.EditRaw(
			author,
			node.UpdatedAt.Time.Unix(),
			newName, newBody, newURL, newDraft, newPre,
			nil,
		)
		if err != nil {
			return fmt.Errorf("release edit %s: %w", tag, err)
		}
		changes++
	}

	// Asset diff. Stable by name. Ignore download_count drift (changes
	// every sync and isn't worth a new op). Compare name + size +
	// content_type + download_url.
	toAdd, toRemove := diffAssets(snap.Assets, assets)
	for _, name := range toRemove {
		if _, err := existing.RemoveAssetRaw(author, node.UpdatedAt.Time.Unix(), name, nil); err != nil {
			return fmt.Errorf("release remove asset %s: %w", name, err)
		}
		changes++
	}
	for _, a := range toAdd {
		if _, err := existing.AddAssetRaw(author, node.UpdatedAt.Time.Unix(), a, nil); err != nil {
			return fmt.Errorf("release add asset %s: %w", a.Name, err)
		}
		changes++
	}

	if changes > 0 {
		gi.out <- core.NewImportRelease(existing.Id(), fmt.Sprintf("updated %s (%d changes)", tag, changes))
	}
	return nil
}

// collectAssets returns the full asset list for a release, paginating
// past the inline page if necessary.
func (gi *githubImporter) collectAssets(ctx context.Context, node *releaseNode) ([]release.Asset, error) {
	out := make([]release.Asset, 0, len(node.ReleaseAssets.Nodes))
	for _, n := range node.ReleaseAssets.Nodes {
		out = append(out, releaseAssetFromNode(n))
	}
	if !node.ReleaseAssets.PageInfo.HasNextPage {
		return out, nil
	}
	cursor := node.ReleaseAssets.PageInfo.EndCursor
	for {
		more, next, hasNext := gi.mediator.QueryReleaseAssets(ctx, node.Id, cursor)
		for _, n := range more {
			out = append(out, releaseAssetFromNode(n))
		}
		if !hasNext {
			break
		}
		cursor = next
	}
	if err := gi.mediator.Error(); err != nil {
		return nil, err
	}
	return out, nil
}

func releaseAssetFromNode(n releaseAssetNode) release.Asset {
	return release.Asset{
		Name:          string(n.Name),
		ContentType:   string(n.ContentType),
		Size:          int64(n.Size),
		DownloadURL:   n.DownloadUrl.String(),
		DownloadCount: int64(n.DownloadCount),
		CreatedAt:     n.CreatedAt.Time,
		UpdatedAt:     n.UpdatedAt.Time,
	}
}

// diffAssets compares the current snapshot list against an authoritative
// upstream list. Returns (toAdd, toRemoveByName). Add covers both new
// assets and changed-in-place assets (an AddAsset on an existing name
// overwrites). Asset identity is the Name; download_count drift is
// ignored to avoid emitting an op on every sync.
func diffAssets(have, want []release.Asset) (toAdd []release.Asset, toRemove []string) {
	haveByName := make(map[string]release.Asset, len(have))
	for _, a := range have {
		haveByName[a.Name] = a
	}
	wantByName := make(map[string]release.Asset, len(want))
	for _, a := range want {
		wantByName[a.Name] = a
		existing, ok := haveByName[a.Name]
		if !ok {
			toAdd = append(toAdd, a)
			continue
		}
		if assetMeaningfullyDiffers(existing, a) {
			toAdd = append(toAdd, a)
		}
	}
	for name := range haveByName {
		if _, ok := wantByName[name]; !ok {
			toRemove = append(toRemove, name)
		}
	}
	// Stable order so re-runs produce identical op streams.
	sort.Strings(toRemove)
	sort.Slice(toAdd, func(i, j int) bool { return toAdd[i].Name < toAdd[j].Name })
	return toAdd, toRemove
}

func assetMeaningfullyDiffers(a, b release.Asset) bool {
	return a.Size != b.Size ||
		a.ContentType != b.ContentType ||
		a.DownloadURL != b.DownloadURL
}

// repoURL returns the canonical https URL of the configured upstream
// repo, used as the RepoURL on every release entity.
func (gi *githubImporter) repoURL() string {
	return fmt.Sprintf("https://github.com/%s/%s", gi.conf[confKeyOwner], gi.conf[confKeyProject])
}

func strOr(s *githubv4.String, dflt string) string {
	if s == nil {
		return dflt
	}
	return string(*s)
}
