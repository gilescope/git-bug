package github

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/entities/release"
)

// diffAssets is the only piece of release-import logic that doesn't
// require a live GitHub token / repo to exercise — the rest is API
// glue. Test it on its own so regressions in churn detection don't
// require a live integration run to catch.
func TestDiffAssets(t *testing.T) {
	t.Run("first sync — all want added", func(t *testing.T) {
		add, rem := diffAssets(nil, []release.Asset{
			{Name: "a", Size: 10, DownloadURL: "u1"},
			{Name: "b", Size: 20, DownloadURL: "u2"},
		})
		require.Len(t, add, 2)
		require.Empty(t, rem)
	})

	t.Run("steady state — no churn", func(t *testing.T) {
		have := []release.Asset{
			{Name: "a", Size: 10, DownloadURL: "u1"},
			{Name: "b", Size: 20, DownloadURL: "u2"},
		}
		want := []release.Asset{
			{Name: "a", Size: 10, DownloadURL: "u1"},
			{Name: "b", Size: 20, DownloadURL: "u2"},
		}
		add, rem := diffAssets(have, want)
		require.Empty(t, add)
		require.Empty(t, rem)
	})

	t.Run("download_count drift ignored", func(t *testing.T) {
		have := []release.Asset{
			{Name: "a", Size: 10, DownloadURL: "u1", DownloadCount: 5},
		}
		want := []release.Asset{
			{Name: "a", Size: 10, DownloadURL: "u1", DownloadCount: 500},
		}
		add, rem := diffAssets(have, want)
		require.Empty(t, add, "download_count drift should not emit an Add op")
		require.Empty(t, rem)
	})

	t.Run("size change → re-add", func(t *testing.T) {
		have := []release.Asset{{Name: "a", Size: 10, DownloadURL: "u1"}}
		want := []release.Asset{{Name: "a", Size: 11, DownloadURL: "u1"}}
		add, rem := diffAssets(have, want)
		require.Len(t, add, 1)
		require.Equal(t, "a", add[0].Name)
		require.Equal(t, int64(11), add[0].Size)
		require.Empty(t, rem)
	})

	t.Run("asset deleted upstream", func(t *testing.T) {
		have := []release.Asset{
			{Name: "a", Size: 10, DownloadURL: "u1"},
			{Name: "b", Size: 20, DownloadURL: "u2"},
		}
		want := []release.Asset{
			{Name: "a", Size: 10, DownloadURL: "u1"},
		}
		add, rem := diffAssets(have, want)
		require.Empty(t, add)
		require.Equal(t, []string{"b"}, rem)
	})

	t.Run("mixed churn — stable ordering", func(t *testing.T) {
		have := []release.Asset{
			{Name: "z", Size: 1, DownloadURL: "uz"},
			{Name: "y", Size: 2, DownloadURL: "uy"},
		}
		want := []release.Asset{
			{Name: "y", Size: 2, DownloadURL: "uy"},
			{Name: "b", Size: 3, DownloadURL: "ub"},
			{Name: "a", Size: 4, DownloadURL: "ua"},
		}
		add, rem := diffAssets(have, want)
		// Stable order across runs — alphabetical.
		require.True(t, sort.SliceIsSorted(add, func(i, j int) bool {
			return add[i].Name < add[j].Name
		}))
		require.True(t, sort.StringsAreSorted(rem))
		require.Equal(t, []string{"z"}, rem)
		require.Len(t, add, 2)
		require.Equal(t, "a", add[0].Name)
		require.Equal(t, "b", add[1].Name)
	})
}
