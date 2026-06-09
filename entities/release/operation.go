package release

import (
	"encoding/json"
	"fmt"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

// OperationType numbers are persisted in git; reorder and you break
// every repo that already mirrored a release. Appending new variants
// is fine; renumbering existing ones is not.
type OperationType dag.OperationType

const (
	_ dag.OperationType = iota
	CreateOp
	EditOp
	AddAssetOp
	RemoveAssetOp
	SetMetadataOp
)

// Operation is the dag.Operation subtype for releases. Snapshot is the
// thing the dag framework compiles all ops into.
type Operation interface {
	dag.Operation
	Apply(snapshot *Snapshot)
}

// operationUnmarshaler is called by the dag framework when loading ops
// from git. Every OperationType listed above needs a branch here or
// loading panics on first encounter.
func operationUnmarshaler(raw json.RawMessage, _ entity.Resolvers) (dag.Operation, error) {
	var t struct {
		OperationType dag.OperationType `json:"type"`
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, err
	}

	var op dag.Operation
	switch t.OperationType {
	case CreateOp:
		op = &CreateOperation{}
	case EditOp:
		op = &EditOperation{}
	case AddAssetOp:
		op = &AddAssetOperation{}
	case RemoveAssetOp:
		op = &RemoveAssetOperation{}
	case SetMetadataOp:
		op = &dag.SetMetadataOperation[*Snapshot]{}
	default:
		return nil, fmt.Errorf("unknown release op type %v", t.OperationType)
	}

	if err := json.Unmarshal(raw, &op); err != nil {
		return nil, err
	}
	return op, nil
}
