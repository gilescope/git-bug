package release

import (
	"fmt"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository"
)

var _ ReadOnly = &Release{}
var _ ReadWrite = &Release{}
var _ entity.Interface = &Release{}

// formatVersion bumps when the on-disk operation schema changes
// incompatibly. 1 = original (Create/Edit/AddAsset/RemoveAsset/SetMetadata).
const formatVersion = 1

const Typename = "release"
const Namespace = "releases"

var def = dag.Definition{
	Typename:             Typename,
	Namespace:            Namespace,
	OperationUnmarshaler: operationUnmarshaler,
	FormatVersion:        formatVersion,
}

var ClockLoader = dag.ClockLoader(def)

type ReadOnly dag.ReadOnly[*Snapshot, Operation]
type ReadWrite dag.ReadWrite[*Snapshot, Operation]

// Release is a single upstream release (GitHub release, GitLab release, …)
// mirrored into the local store. The (repo, tag) identity is sealed by
// the CreateOperation; subsequent edits / asset churn are applied as
// further ops on the same entity.
type Release struct {
	*dag.Entity
}

func NewRelease() *Release { return &Release{Entity: dag.New(def)} }

func wrapper(e *dag.Entity) *Release { return &Release{Entity: e} }

func simpleResolvers(repo repository.ClockedRepo) entity.Resolvers {
	return entity.Resolvers{
		&identity.Identity{}: identity.NewSimpleResolver(repo),
	}
}

func Read(repo repository.ClockedRepo, id entity.Id) (*Release, error) {
	return ReadWithResolver(repo, simpleResolvers(repo), id)
}

func ReadWithResolver(repo repository.ClockedRepo, resolvers entity.Resolvers, id entity.Id) (*Release, error) {
	return dag.Read(def, wrapper, repo, resolvers, id)
}

func ReadAll(repo repository.ClockedRepo) <-chan entity.StreamedEntity[*Release] {
	return dag.ReadAll(def, wrapper, repo, simpleResolvers(repo))
}

func ReadAllWithResolver(repo repository.ClockedRepo, resolvers entity.Resolvers) <-chan entity.StreamedEntity[*Release] {
	return dag.ReadAll(def, wrapper, repo, resolvers)
}

// Validate mirrors metric/bug/board: first op must be Create, no further
// Create ops allowed.
func (r *Release) Validate() error {
	if err := r.Entity.Validate(); err != nil {
		return err
	}
	first := r.FirstOp()
	if first == nil || first.Type() != CreateOp {
		return fmt.Errorf("first operation should be Create")
	}
	for i, op := range r.Entity.Operations() {
		if i == 0 {
			continue
		}
		if op.Type() == CreateOp {
			return fmt.Errorf("only one Create op allowed")
		}
	}
	return nil
}

func (r *Release) Append(op Operation) { r.Entity.Append(op) }

func (r *Release) Operations() []Operation {
	src := r.Entity.Operations()
	out := make([]Operation, len(src))
	for i, op := range src {
		out[i] = op.(Operation)
	}
	return out
}

func (r *Release) Snapshot() *Snapshot {
	snap := &Snapshot{id: r.Id()}
	for _, op := range r.Operations() {
		op.Apply(snap)
		snap.Operations = append(snap.Operations, op)
	}
	return snap
}

func (r *Release) FirstOp() Operation {
	if fo := r.Entity.FirstOp(); fo != nil {
		return fo.(Operation)
	}
	return nil
}

func (r *Release) LastOp() Operation {
	if lo := r.Entity.LastOp(); lo != nil {
		return lo.(Operation)
	}
	return nil
}
