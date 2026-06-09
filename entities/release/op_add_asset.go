package release

import (
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ Operation = &AddAssetOperation{}

// AddAssetOperation appends a single asset. The asset name is the
// within-release key; a re-Add with the same name overwrites the
// existing entry (in practice the bridge emits Remove+Add when an
// asset is replaced upstream).
type AddAssetOperation struct {
	dag.OpBase
	Asset Asset `json:"asset"`
}

func (op *AddAssetOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *AddAssetOperation) Validate() error {
	if err := op.OpBase.Validate(op, AddAssetOp); err != nil {
		return err
	}
	return validateAsset(op.Asset)
}

func (op *AddAssetOperation) Apply(snap *Snapshot) {
	for i, a := range snap.Assets {
		if a.Name == op.Asset.Name {
			snap.Assets[i] = op.Asset
			snap.addActor(op.Author())
			snap.addParticipant(op.Author())
			return
		}
	}
	snap.Assets = append(snap.Assets, op.Asset)
	snap.addActor(op.Author())
	snap.addParticipant(op.Author())
}

func NewAddAssetOp(author identity.Interface, unixTime int64, asset Asset) *AddAssetOperation {
	return &AddAssetOperation{
		OpBase: dag.NewOpBase(AddAssetOp, author, unixTime),
		Asset:  asset,
	}
}

func AddAsset(r ReadWrite, author identity.Interface, unixTime int64, asset Asset, metadata map[string]string) (*AddAssetOperation, error) {
	op := NewAddAssetOp(author, unixTime, asset)
	for k, v := range metadata {
		op.SetMetadata(k, v)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}
	r.Append(op)
	return op, nil
}
