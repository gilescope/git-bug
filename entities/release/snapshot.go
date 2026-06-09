package release

import (
	"time"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ dag.Snapshot = &Snapshot{}

// Snapshot is the compiled view of a release. Header fields reflect
// the latest applied Edit; Assets is the current set after all
// AddAsset / RemoveAsset ops have been replayed.
type Snapshot struct {
	id entity.Id

	// Identity fields, set by Create, never changed afterwards.
	RepoURL         string
	Tag             string
	TargetCommitish string
	CreatedAt       time.Time
	PublishedAt     time.Time

	// Mutable header fields.
	Name         string
	Body         string
	URL          string
	IsDraft      bool
	IsPrerelease bool

	// Assets is the current set of artifacts on the release, in the
	// order AddAsset ops were applied. Order is stable across reads
	// because the op log is ordered.
	Assets []Asset

	CreateTime time.Time

	Author       identity.Interface
	Actors       []identity.Interface
	Participants []identity.Interface

	Operations []dag.Operation
}

func (snap *Snapshot) Id() entity.Id {
	if snap.id == "" {
		panic("no id")
	}
	return snap.id
}

func (snap *Snapshot) AllOperations() []dag.Operation { return snap.Operations }

func (snap *Snapshot) AppendOperation(op dag.Operation) {
	snap.Operations = append(snap.Operations, op)
}

// EditTime is the timestamp of the latest operation; mirrors the
// metric / bug convention, used by caches that sort by recency.
func (snap *Snapshot) EditTime() time.Time {
	if len(snap.Operations) == 0 {
		return time.Unix(0, 0)
	}
	return snap.Operations[len(snap.Operations)-1].Time()
}

func (snap *Snapshot) addActor(actor identity.Interface) {
	for _, a := range snap.Actors {
		if actor.Id() == a.Id() {
			return
		}
	}
	snap.Actors = append(snap.Actors, actor)
}

func (snap *Snapshot) addParticipant(p identity.Interface) {
	for _, a := range snap.Participants {
		if p.Id() == a.Id() {
			return
		}
	}
	snap.Participants = append(snap.Participants, p)
}
