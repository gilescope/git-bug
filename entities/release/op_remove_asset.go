package release

import (
	"fmt"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ Operation = &RemoveAssetOperation{}

// RemoveAssetOperation drops a single asset from the snapshot. Keyed
// by asset name — the same within-release identity AddAsset uses.
// Removing a non-existent name is a silent no-op so replaying a
// partial op log is idempotent.
type RemoveAssetOperation struct {
	dag.OpBase
	Name string `json:"name"`
}

func (op *RemoveAssetOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *RemoveAssetOperation) Validate() error {
	if err := op.OpBase.Validate(op, RemoveAssetOp); err != nil {
		return err
	}
	if op.Name == "" {
		return fmt.Errorf("remove_asset: name is empty")
	}
	if len(op.Name) > 512 {
		return fmt.Errorf("remove_asset: name too long (>512)")
	}
	return nil
}

func (op *RemoveAssetOperation) Apply(snap *Snapshot) {
	for i, a := range snap.Assets {
		if a.Name == op.Name {
			snap.Assets = append(snap.Assets[:i], snap.Assets[i+1:]...)
			break
		}
	}
	snap.addActor(op.Author())
	snap.addParticipant(op.Author())
}

func NewRemoveAssetOp(author identity.Interface, unixTime int64, name string) *RemoveAssetOperation {
	return &RemoveAssetOperation{
		OpBase: dag.NewOpBase(RemoveAssetOp, author, unixTime),
		Name:   name,
	}
}

func RemoveAsset(r ReadWrite, author identity.Interface, unixTime int64, name string, metadata map[string]string) (*RemoveAssetOperation, error) {
	op := NewRemoveAssetOp(author, unixTime, name)
	for k, v := range metadata {
		op.SetMetadata(k, v)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}
	r.Append(op)
	return op, nil
}
