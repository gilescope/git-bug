package release

import (
	"fmt"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
)

var _ Operation = &EditOperation{}

// EditOperation patches the mutable header fields of a release. Each
// field is a pointer so we can distinguish "no change" (nil) from
// "set to empty string / false" (non-nil pointer to zero). Asset
// churn goes through AddAsset / RemoveAsset, not here.
type EditOperation struct {
	dag.OpBase
	Name         *string `json:"name,omitempty"`
	Body         *string `json:"body,omitempty"`
	URL          *string `json:"url,omitempty"`
	IsDraft      *bool   `json:"is_draft,omitempty"`
	IsPrerelease *bool   `json:"is_prerelease,omitempty"`
}

func (op *EditOperation) Id() entity.Id {
	return dag.IdOperation(op, &op.OpBase)
}

func (op *EditOperation) Validate() error {
	if err := op.OpBase.Validate(op, EditOp); err != nil {
		return err
	}
	if op.Name == nil && op.Body == nil && op.URL == nil && op.IsDraft == nil && op.IsPrerelease == nil {
		return fmt.Errorf("edit op has no fields set")
	}
	if op.Name != nil && len(*op.Name) > 1024 {
		return fmt.Errorf("release name too long (>1024)")
	}
	if op.Body != nil && len(*op.Body) > 256*1024 {
		return fmt.Errorf("release body too long (>256KB)")
	}
	if op.URL != nil && len(*op.URL) > 1024 {
		return fmt.Errorf("release url too long (>1024)")
	}
	return nil
}

func (op *EditOperation) Apply(snap *Snapshot) {
	if op.Name != nil {
		snap.Name = *op.Name
	}
	if op.Body != nil {
		snap.Body = *op.Body
	}
	if op.URL != nil {
		snap.URL = *op.URL
	}
	if op.IsDraft != nil {
		snap.IsDraft = *op.IsDraft
	}
	if op.IsPrerelease != nil {
		snap.IsPrerelease = *op.IsPrerelease
	}
	snap.addActor(op.Author())
	snap.addParticipant(op.Author())
}

func NewEditOp(author identity.Interface, unixTime int64, name, body, url *string, isDraft, isPrerelease *bool) *EditOperation {
	return &EditOperation{
		OpBase:       dag.NewOpBase(EditOp, author, unixTime),
		Name:         name,
		Body:         body,
		URL:          url,
		IsDraft:      isDraft,
		IsPrerelease: isPrerelease,
	}
}

// Edit appends a header edit. Pass nil for fields you don't want to
// change; pass a non-nil pointer (even to the zero value) to overwrite.
func Edit(r ReadWrite, author identity.Interface, unixTime int64, name, body, url *string, isDraft, isPrerelease *bool, metadata map[string]string) (*EditOperation, error) {
	op := NewEditOp(author, unixTime, name, body, url, isDraft, isPrerelease)
	for k, v := range metadata {
		op.SetMetadata(k, v)
	}
	if err := op.Validate(); err != nil {
		return nil, err
	}
	r.Append(op)
	return op, nil
}
