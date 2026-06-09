package cache

import (
	"encoding/gob"
	"time"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/util/lamport"
)

func init() {
	gob.Register(ReleaseExcerpt{})
}

var _ Excerpt = &ReleaseExcerpt{}

// ReleaseExcerpt is the gob-serialized summary used to list releases
// without loading the full body / asset list off disk. Body is sliced
// to a short preview so the excerpt cache stays small even for
// projects with multi-KB release-note dumps.
type ReleaseExcerpt struct {
	id entity.Id

	CreateLamportTime lamport.Time
	EditLamportTime   lamport.Time
	CreateUnixTime    int64
	EditUnixTime      int64

	RepoURL         string
	Tag             string
	Name            string
	URL             string
	TargetCommitish string
	// BodyPreview is the first ~200 bytes of the body — enough for a
	// list-page snippet; full body comes from the detail endpoint.
	BodyPreview string

	PublishedUnixTime int64
	IsDraft           bool
	IsPrerelease      bool

	AssetCount int

	Actors []entity.Id

	CreateMetadata map[string]string
}

const bodyPreviewMax = 200

func NewReleaseExcerpt(c *ReleaseCache) *ReleaseExcerpt {
	snap := c.Snapshot()

	actors := make([]entity.Id, 0, len(snap.Actors))
	for _, a := range snap.Actors {
		actors = append(actors, a.Id())
	}

	preview := snap.Body
	if len(preview) > bodyPreviewMax {
		preview = preview[:bodyPreviewMax]
	}

	return &ReleaseExcerpt{
		id:                c.Id(),
		CreateLamportTime: c.CreateLamportTime(),
		EditLamportTime:   c.EditLamportTime(),
		CreateUnixTime:    c.FirstOp().Time().Unix(),
		EditUnixTime:      snap.EditTime().Unix(),
		RepoURL:           snap.RepoURL,
		Tag:               snap.Tag,
		Name:              snap.Name,
		URL:               snap.URL,
		TargetCommitish:   snap.TargetCommitish,
		BodyPreview:       preview,
		PublishedUnixTime: snap.PublishedAt.Unix(),
		IsDraft:           snap.IsDraft,
		IsPrerelease:      snap.IsPrerelease,
		AssetCount:        len(snap.Assets),
		Actors:            actors,
		CreateMetadata:    c.FirstOp().AllMetadata(),
	}
}

func (r *ReleaseExcerpt) Id() entity.Id       { return r.id }
func (r *ReleaseExcerpt) setId(id entity.Id)  { r.id = id }
func (r *ReleaseExcerpt) CreateTime() time.Time { return time.Unix(r.CreateUnixTime, 0) }
func (r *ReleaseExcerpt) EditTime() time.Time   { return time.Unix(r.EditUnixTime, 0) }
