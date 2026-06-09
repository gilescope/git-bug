package release

import (
	"fmt"
	"regexp"
	"time"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ Operation = &CreateOperation{}

// Asset is a single downloadable artifact attached to a release. We
// store only metadata + the upstream download URL; the bytes are not
// mirrored locally (a release's binaries can be hundreds of MB; if a
// user wants offline binaries that's a separate opt-in feature).
//
// Name is the within-release identity — GitHub disallows duplicates,
// and our Edit / RemoveAsset ops key off it.
type Asset struct {
	Name          string    `json:"name"`
	ContentType   string    `json:"content_type,omitempty"`
	Size          int64     `json:"size,omitempty"`
	DownloadURL   string    `json:"download_url"`
	DownloadCount int64     `json:"download_count,omitempty"`
	CreatedAt     time.Time `json:"created_at,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

// CreateOperation seals the (repo, tag) identity of a release plus the
// state at first sight: name, body, draft/prerelease flags, target
// commitish, and the initial asset list. Anything mutable downstream
// goes through Edit / AddAsset / RemoveAsset.
//
// RepoURL is the canonical https URL of the upstream repo (e.g.
// "https://github.com/foo/bar") — used by the UI to group releases
// per repo without re-parsing the release URL.
type CreateOperation struct {
	dag.OpBase
	RepoURL         string    `json:"repo_url"`
	Tag             string    `json:"tag"`
	Name            string    `json:"name,omitempty"`
	Body            string    `json:"body,omitempty"`
	URL             string    `json:"url,omitempty"`
	TargetCommitish string    `json:"target_commitish,omitempty"`
	PublishedAt     time.Time `json:"published_at,omitempty"`
	CreatedAt       time.Time `json:"created_at,omitempty"`
	IsDraft         bool      `json:"is_draft,omitempty"`
	IsPrerelease    bool      `json:"is_prerelease,omitempty"`
	Assets          []Asset   `json:"assets,omitempty"`
}

// tagRe is lax: any printable, non-whitespace sequence under 256 bytes.
// Real-world tags include "v1.2.3", "release-2024-01", "1.0.0-rc1+build.42"
// and the odd "@scope/pkg@1.2.3" from monorepos. We refuse only the
// truly broken: empty, whitespace, > 256 chars.
var tagRe = regexp.MustCompile(`^\S+$`)

func (op *CreateOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *CreateOperation) Validate() error {
	if err := op.OpBase.Validate(op, CreateOp); err != nil {
		return err
	}
	if op.Tag == "" {
		return fmt.Errorf("release tag is empty")
	}
	if !tagRe.MatchString(op.Tag) {
		return fmt.Errorf("release tag %q: must be non-empty and contain no whitespace", op.Tag)
	}
	if len(op.Tag) > 256 {
		return fmt.Errorf("release tag too long (>256)")
	}
	if op.RepoURL == "" {
		return fmt.Errorf("release repo_url is empty")
	}
	if len(op.RepoURL) > 512 {
		return fmt.Errorf("repo_url too long (>512)")
	}
	if len(op.Name) > 1024 {
		return fmt.Errorf("release name too long (>1024)")
	}
	// Release bodies (markdown changelogs) routinely run a few KB but
	// should not be megabytes. Cap at 256KB which is well above any
	// reasonable release-notes use.
	if len(op.Body) > 256*1024 {
		return fmt.Errorf("release body too long (>256KB)")
	}
	if len(op.URL) > 1024 {
		return fmt.Errorf("release url too long (>1024)")
	}
	if len(op.TargetCommitish) > 256 {
		return fmt.Errorf("target_commitish too long (>256)")
	}
	seen := make(map[string]struct{}, len(op.Assets))
	for _, a := range op.Assets {
		if err := validateAsset(a); err != nil {
			return err
		}
		if _, dup := seen[a.Name]; dup {
			return fmt.Errorf("duplicate asset name %q", a.Name)
		}
		seen[a.Name] = struct{}{}
	}
	return nil
}

func validateAsset(a Asset) error {
	if a.Name == "" {
		return fmt.Errorf("asset name is empty")
	}
	if len(a.Name) > 512 {
		return fmt.Errorf("asset name %q too long (>512)", a.Name)
	}
	if a.DownloadURL == "" {
		return fmt.Errorf("asset %q: download_url is empty", a.Name)
	}
	if len(a.DownloadURL) > 2048 {
		return fmt.Errorf("asset %q: download_url too long (>2048)", a.Name)
	}
	if len(a.ContentType) > 256 {
		return fmt.Errorf("asset %q: content_type too long (>256)", a.Name)
	}
	if a.Size < 0 {
		return fmt.Errorf("asset %q: size negative", a.Name)
	}
	if a.DownloadCount < 0 {
		return fmt.Errorf("asset %q: download_count negative", a.Name)
	}
	return nil
}

func (op *CreateOperation) Apply(snap *Snapshot) {
	if snap.id != "" && snap.id != entity.UnsetId && snap.id != op.Id() {
		return
	}
	snap.id = op.Id()
	snap.RepoURL = op.RepoURL
	snap.Tag = op.Tag
	snap.Name = op.Name
	snap.Body = op.Body
	snap.URL = op.URL
	snap.TargetCommitish = op.TargetCommitish
	snap.PublishedAt = op.PublishedAt
	snap.CreatedAt = op.CreatedAt
	snap.IsDraft = op.IsDraft
	snap.IsPrerelease = op.IsPrerelease
	snap.Assets = copyAssets(op.Assets)
	snap.Author = op.Author()
	snap.CreateTime = op.Time()
	snap.addActor(op.Author())
	snap.addParticipant(op.Author())
}

func NewCreateOp(author identity.Interface, unixTime int64, repoURL, tag, name, body, url, targetCommitish string, publishedAt, createdAt time.Time, isDraft, isPrerelease bool, assets []Asset) *CreateOperation {
	return &CreateOperation{
		OpBase:          dag.NewOpBase(CreateOp, author, unixTime),
		RepoURL:         repoURL,
		Tag:             tag,
		Name:            name,
		Body:            body,
		URL:             url,
		TargetCommitish: targetCommitish,
		PublishedAt:     publishedAt,
		CreatedAt:       createdAt,
		IsDraft:         isDraft,
		IsPrerelease:    isPrerelease,
		Assets:          copyAssets(assets),
	}
}

// Create is a convenience wrapper: build the entity, append a Create
// op, validate. Same shape as bug.Create / metric.Create.
func Create(author identity.Interface, unixTime int64, repoURL, tag, name, body, url, targetCommitish string, publishedAt, createdAt time.Time, isDraft, isPrerelease bool, assets []Asset, metadata map[string]string) (*Release, *CreateOperation, error) {
	r := NewRelease()
	op := NewCreateOp(author, unixTime, repoURL, tag, name, body, url, targetCommitish, publishedAt, createdAt, isDraft, isPrerelease, assets)
	for k, v := range metadata {
		op.SetMetadata(k, v)
	}
	if err := op.Validate(); err != nil {
		return nil, op, err
	}
	r.Append(op)
	return r, op, nil
}

// copyAssets returns a defensive copy so ops never share state with
// the caller. The snapshot compiler re-applies ops on every read.
func copyAssets(in []Asset) []Asset {
	if len(in) == 0 {
		return nil
	}
	out := make([]Asset, len(in))
	copy(out, in)
	return out
}
