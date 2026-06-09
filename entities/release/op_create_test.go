package release

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository"
)

func TestCreateSerialize(t *testing.T) {
	dag.SerializeRoundTripTest(t,
		operationUnmarshaler,
		func(author identity.Interface, unixTime int64) (*CreateOperation, entity.Resolvers) {
			op := NewCreateOp(author, unixTime,
				"https://github.com/example/proj",
				"v1.2.3",
				"v1.2.3 — security fix",
				"## Fixes\n\n- nasty bug\n",
				"https://github.com/example/proj/releases/tag/v1.2.3",
				"deadbeefcafebabe",
				time.Unix(1700000000, 0).UTC(),
				time.Unix(1699999000, 0).UTC(),
				false, false,
				[]Asset{
					{
						Name:        "proj-linux-amd64.tar.gz",
						ContentType: "application/gzip",
						Size:        12345678,
						DownloadURL: "https://github.com/example/proj/releases/download/v1.2.3/proj-linux-amd64.tar.gz",
						CreatedAt:   time.Unix(1700000010, 0).UTC(),
						UpdatedAt:   time.Unix(1700000010, 0).UTC(),
					},
				},
			)
			return op, nil
		},
	)
}

func TestEditSerialize(t *testing.T) {
	dag.SerializeRoundTripTest(t,
		operationUnmarshaler,
		func(author identity.Interface, unixTime int64) (*EditOperation, entity.Resolvers) {
			name := "renamed"
			body := "new body"
			isDraft := false
			return NewEditOp(author, unixTime, &name, &body, nil, &isDraft, nil), nil
		},
	)
}

func TestAddAssetSerialize(t *testing.T) {
	dag.SerializeRoundTripTest(t,
		operationUnmarshaler,
		func(author identity.Interface, unixTime int64) (*AddAssetOperation, entity.Resolvers) {
			return NewAddAssetOp(author, unixTime, Asset{
				Name:        "proj-darwin-arm64.tar.gz",
				ContentType: "application/gzip",
				Size:        7654321,
				DownloadURL: "https://example/dl",
			}), nil
		},
	)
}

func TestRemoveAssetSerialize(t *testing.T) {
	dag.SerializeRoundTripTest(t,
		operationUnmarshaler,
		func(author identity.Interface, unixTime int64) (*RemoveAssetOperation, entity.Resolvers) {
			return NewRemoveAssetOp(author, unixTime, "old-asset.zip"), nil
		},
	)
}

func TestCreateValidate(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "Rene", "rene@example")
	require.NoError(t, err)

	// Happy path.
	op := NewCreateOp(rene, time.Now().Unix(),
		"https://github.com/example/proj", "v1.2.3", "", "", "", "",
		time.Time{}, time.Time{}, false, false, nil)
	require.NoError(t, op.Validate())

	// Empty tag rejected.
	op = NewCreateOp(rene, time.Now().Unix(),
		"https://github.com/example/proj", "", "", "", "", "",
		time.Time{}, time.Time{}, false, false, nil)
	require.Error(t, op.Validate())

	// Whitespace in tag rejected.
	op = NewCreateOp(rene, time.Now().Unix(),
		"https://github.com/example/proj", "v 1.2.3", "", "", "", "",
		time.Time{}, time.Time{}, false, false, nil)
	require.Error(t, op.Validate())

	// Empty repo_url rejected.
	op = NewCreateOp(rene, time.Now().Unix(),
		"", "v1", "", "", "", "",
		time.Time{}, time.Time{}, false, false, nil)
	require.Error(t, op.Validate())

	// Duplicate asset names rejected.
	op = NewCreateOp(rene, time.Now().Unix(),
		"https://github.com/example/proj", "v1", "", "", "", "",
		time.Time{}, time.Time{}, false, false, []Asset{
			{Name: "a", DownloadURL: "u1"},
			{Name: "a", DownloadURL: "u2"},
		})
	require.Error(t, op.Validate())
}

func TestSnapshotAssetChurn(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "Rene", "rene@example")
	require.NoError(t, err)

	r, _, err := Create(rene, time.Now().Unix(),
		"https://github.com/example/proj", "v1", "", "", "", "",
		time.Time{}, time.Time{}, false, false,
		[]Asset{{Name: "a", DownloadURL: "u1"}},
		nil)
	require.NoError(t, err)

	_, err = AddAsset(r, rene, time.Now().Unix(), Asset{Name: "b", DownloadURL: "u2"}, nil)
	require.NoError(t, err)

	// Re-AddAsset with same name should overwrite, not duplicate.
	_, err = AddAsset(r, rene, time.Now().Unix(), Asset{Name: "a", DownloadURL: "u1-v2", Size: 99}, nil)
	require.NoError(t, err)

	_, err = RemoveAsset(r, rene, time.Now().Unix(), "b", nil)
	require.NoError(t, err)

	snap := r.Snapshot()
	require.Len(t, snap.Assets, 1)
	require.Equal(t, "a", snap.Assets[0].Name)
	require.Equal(t, "u1-v2", snap.Assets[0].DownloadURL)
	require.Equal(t, int64(99), snap.Assets[0].Size)
}

func TestEditAppliesAllFields(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "Rene", "rene@example")
	require.NoError(t, err)

	r, _, err := Create(rene, time.Now().Unix(),
		"https://github.com/example/proj", "v1", "old name", "old body", "u", "",
		time.Time{}, time.Time{}, true, true, nil, nil)
	require.NoError(t, err)

	newName := "new name"
	newBody := "new body"
	notDraft := false
	notPre := false
	_, err = Edit(r, rene, time.Now().Unix(), &newName, &newBody, nil, &notDraft, &notPre, nil)
	require.NoError(t, err)

	snap := r.Snapshot()
	require.Equal(t, "new name", snap.Name)
	require.Equal(t, "new body", snap.Body)
	require.False(t, snap.IsDraft)
	require.False(t, snap.IsPrerelease)
	require.Equal(t, "u", snap.URL) // unchanged

	require.NoError(t, r.Validate())
}

// Belt-and-braces: hand-rolled JSON shape sanity check so a careless
// rename of a tag breaks tests instead of silently invalidating every
// already-stored release.
func TestCreateJSONStability(t *testing.T) {
	repo := repository.NewMockRepo()
	rene, err := identity.NewIdentity(repo, "Rene", "rene@example")
	require.NoError(t, err)
	op := NewCreateOp(rene, 1700000000,
		"https://github.com/example/proj", "v1", "n", "b", "u", "c",
		time.Unix(1700000000, 0).UTC(), time.Unix(1700000000, 0).UTC(),
		true, true, nil)
	data, err := json.Marshal(op)
	require.NoError(t, err)
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &m))
	for _, k := range []string{"type", "timestamp", "nonce", "repo_url", "tag", "name", "body", "url", "target_commitish", "published_at", "created_at", "is_draft", "is_prerelease"} {
		_, ok := m[k]
		require.True(t, ok, "missing json key %q", k)
	}
}
