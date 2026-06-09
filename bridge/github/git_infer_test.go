package github

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFindSquashMergeCommit(t *testing.T) {
	dir := t.TempDir()
	hermeticGit(t, dir, nil, "init", "-q", "-b", "main")
	hermeticGit(t, dir, nil, "config", "user.email", "t@example.com")
	hermeticGit(t, dir, nil, "config", "user.name", "Test")

	commit := func(file, subject string, body ...string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
		hermeticGit(t, dir, nil, "add", file)
		args := []string{"commit", "-q", "-m", subject}
		for _, b := range body {
			args = append(args, "-m", b)
		}
		hermeticGit(t, dir, nil, args...)
		return trimSHA(hermeticGit(t, dir, nil, "rev-parse", "HEAD"))
	}

	commit("base.txt", "base commit")
	wantSquash := commit("feat.txt", "Add the feature (#42)")
	// A later commit that merely *mentions* #42 in its body must NOT match —
	// only a subject ending in "(#42)" counts as the squash-merge commit.
	commit("other.txt", "Unrelated change", "see also (#42) for context")

	hermeticGit(t, dir, nil, "update-ref", "refs/remotes/origin/main", "HEAD")

	ctx := context.Background()
	if got := findSquashMergeCommit(ctx, dir, "main", 42); got != wantSquash {
		t.Fatalf("findSquashMergeCommit(#42) = %q, want %q", got, wantSquash)
	}
	// No squash commit for an unrelated PR number → empty.
	if got := findSquashMergeCommit(ctx, dir, "main", 999); got != "" {
		t.Fatalf("findSquashMergeCommit(#999) = %q, want \"\"", got)
	}
}
