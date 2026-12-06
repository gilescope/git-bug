package http

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/release"
)

// ReleasesHandler serves mirrored releases from the repo's git-bug
// cache. Two URL shapes (kept consistent with MetricsHandler):
//
//   GET /releases/{repo}                          list of releases (light)
//   GET /releases/{repo}?id=<prefix>              one release with assets
//
// The list endpoint returns excerpt data only (no full body, no asset
// list) so a typical project's release page loads in one round trip
// without dragging a release's worth of markdown over the wire.
type ReleasesHandler struct {
	mrc *cache.MultiRepoCache
}

func NewReleasesHandler(mrc *cache.MultiRepoCache) *ReleasesHandler {
	return &ReleasesHandler{mrc: mrc}
}

func (h *ReleasesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	vars := mux.Vars(r)
	repoName := vars["repo"]
	repo, err := h.mrc.ResolveRepo(repoName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	q := r.URL.Query()
	if id := strings.TrimSpace(firstQuery(q, "id")); id != "" {
		h.serveOne(w, repo, id)
		return
	}
	h.serveList(w, repo, q)
}

type releaseListEntry struct {
	Id              string `json:"id"`
	RepoURL         string `json:"repoUrl"`
	RepoShort       string `json:"repoShort"`
	Tag             string `json:"tag"`
	Name            string `json:"name,omitempty"`
	URL             string `json:"url,omitempty"`
	TargetCommitish string `json:"target,omitempty"`
	BodyPreview     string `json:"bodyPreview,omitempty"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	IsDraft         bool   `json:"isDraft,omitempty"`
	IsPrerelease    bool   `json:"isPrerelease,omitempty"`
	AssetCount      int    `json:"assetCount"`
}

type releaseListResponse struct {
	Releases []releaseListEntry `json:"releases"`
}

func (h *ReleasesHandler) serveList(w http.ResponseWriter, repo *cache.RepoCache, q map[string][]string) {
	match := firstQuery(q, "match")
	repoFilter := firstQuery(q, "repo")
	includeDrafts := firstQuery(q, "drafts") != "0"
	includePre := firstQuery(q, "pre") != "0"

	ids := repo.Releases().AllIds()
	out := make([]releaseListEntry, 0, len(ids))
	for _, id := range ids {
		ex, err := repo.Releases().ResolveExcerpt(id)
		if err != nil {
			continue
		}
		if !includeDrafts && ex.IsDraft {
			continue
		}
		if !includePre && ex.IsPrerelease {
			continue
		}
		if repoFilter != "" && !strings.Contains(ex.RepoURL, repoFilter) {
			continue
		}
		if match != "" &&
			!strings.Contains(ex.Tag, match) &&
			!strings.Contains(ex.Name, match) &&
			!strings.Contains(ex.RepoURL, match) {
			continue
		}
		out = append(out, excerptToReleaseEntry(ex))
	}
	// Newest first; drafts without a publication date sink.
	sort.Slice(out, func(i, j int) bool { return out[i].PublishedAt > out[j].PublishedAt })

	writeJSON(w, releaseListResponse{Releases: out})
}

func excerptToReleaseEntry(ex *cache.ReleaseExcerpt) releaseListEntry {
	pub := ""
	if ex.PublishedUnixTime > 0 {
		pub = time.Unix(ex.PublishedUnixTime, 0).UTC().Format(time.RFC3339)
	}
	return releaseListEntry{
		Id:              ex.Id().String(),
		RepoURL:         ex.RepoURL,
		RepoShort:       shortRepo(ex.RepoURL),
		Tag:             ex.Tag,
		Name:            ex.Name,
		URL:             ex.URL,
		TargetCommitish: ex.TargetCommitish,
		BodyPreview:     ex.BodyPreview,
		PublishedAt:     pub,
		IsDraft:         ex.IsDraft,
		IsPrerelease:    ex.IsPrerelease,
		AssetCount:      ex.AssetCount,
	}
}

// shortRepo trims a github.com URL down to "owner/name" for compact
// display. Non-github URLs pass through unchanged.
func shortRepo(u string) string {
	const githubPrefix = "https://github.com/"
	if strings.HasPrefix(u, githubPrefix) {
		return strings.TrimSuffix(u[len(githubPrefix):], "/")
	}
	return u
}

type releaseAssetJSON struct {
	Name          string `json:"name"`
	ContentType   string `json:"contentType,omitempty"`
	Size          int64  `json:"size,omitempty"`
	DownloadURL   string `json:"downloadUrl"`
	DownloadCount int64  `json:"downloadCount,omitempty"`
	CreatedAt     string `json:"createdAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

type releaseDetailResponse struct {
	Id              string             `json:"id"`
	RepoURL         string             `json:"repoUrl"`
	RepoShort       string             `json:"repoShort"`
	Tag             string             `json:"tag"`
	Name            string             `json:"name,omitempty"`
	Body            string             `json:"body,omitempty"`
	URL             string             `json:"url,omitempty"`
	TargetCommitish string             `json:"target,omitempty"`
	PublishedAt     string             `json:"publishedAt,omitempty"`
	CreatedAt       string             `json:"createdAt,omitempty"`
	IsDraft         bool               `json:"isDraft,omitempty"`
	IsPrerelease    bool               `json:"isPrerelease,omitempty"`
	Assets          []releaseAssetJSON `json:"assets"`
}

func (h *ReleasesHandler) serveOne(w http.ResponseWriter, repo *cache.RepoCache, idPrefix string) {
	c, err := repo.Releases().ResolvePrefix(idPrefix)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	snap := c.Snapshot()

	assets := make([]releaseAssetJSON, 0, len(snap.Assets))
	for _, a := range snap.Assets {
		assets = append(assets, assetToJSON(a))
	}

	writeJSON(w, releaseDetailResponse{
		Id:              c.Id().String(),
		RepoURL:         snap.RepoURL,
		RepoShort:       shortRepo(snap.RepoURL),
		Tag:             snap.Tag,
		Name:            snap.Name,
		Body:            snap.Body,
		URL:             snap.URL,
		TargetCommitish: snap.TargetCommitish,
		PublishedAt:     timeJSON(snap.PublishedAt),
		CreatedAt:       timeJSON(snap.CreatedAt),
		IsDraft:         snap.IsDraft,
		IsPrerelease:    snap.IsPrerelease,
		Assets:          assets,
	})
}

func assetToJSON(a release.Asset) releaseAssetJSON {
	return releaseAssetJSON{
		Name:          a.Name,
		ContentType:   a.ContentType,
		Size:          a.Size,
		DownloadURL:   a.DownloadURL,
		DownloadCount: a.DownloadCount,
		CreatedAt:     timeJSON(a.CreatedAt),
		UpdatedAt:     timeJSON(a.UpdatedAt),
	}
}

func timeJSON(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
