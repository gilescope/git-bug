package github

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestParseClosedIssues(t *testing.T) {
	cases := []struct {
		msg  string
		want []int
	}{
		{"Fixes #123", []int{123}},
		{"fix #1", []int{1}},
		{"Closes: #45", []int{45}},
		{"CLOSED #8.", []int{8}},
		{"Resolves #9 and closes #10", []int{9, 10}},
		{"Fix #1, fixes #2, fixed #3", []int{1, 2, 3}},
		{"multi\nline\nFixes #77\nmore", []int{77}},
		// negatives:
		{"This fixes the bug", nil},
		{"prefix #5", nil},           // not a keyword
		{"Refixes #5", nil},          // keyword mid-word
		{"affix #5", nil},            // keyword mid-word
		{"See owner/repo#99", nil},   // cross-repo, no keyword
		{"Fixes owner/repo#99", nil}, // cross-repo WITH keyword → still excluded
		{"fixes#5", nil},             // no separator
		{"Fixes #0", nil},            // zero is not a valid issue
		{"just some text", nil},
	}
	for _, c := range cases {
		got := parseClosedIssues(c.msg)
		sort.Ints(got)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseClosedIssues(%q) = %v, want %v", c.msg, got, c.want)
		}
	}
}

func TestDefaultBranchAndClosedIssueNumbers(t *testing.T) {
	dir := t.TempDir()
	hermeticGit(t, dir, nil, "init", "-q", "-b", "trunk")
	hermeticGit(t, dir, nil, "config", "user.email", "t@example.com")
	hermeticGit(t, dir, nil, "config", "user.name", "Test")

	commit := func(file, msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
		hermeticGit(t, dir, nil, "add", file)
		hermeticGit(t, dir, nil, "commit", "-q", "-m", msg)
	}

	commit("a.txt", "base")
	commit("b.txt", "Add thing\n\nFixes #11")
	commit("c.txt", "Closes #22")
	commit("d.txt", "unrelated, mentions owner/repo#33 cross-repo")

	// Point origin/trunk and origin/HEAD at our history, the shape a clone has.
	hermeticGit(t, dir, nil, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	hermeticGit(t, dir, nil, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")

	ctx := context.Background()

	if got := defaultBranchName(ctx, dir); got != "trunk" {
		t.Fatalf("defaultBranchName = %q, want \"trunk\"", got)
	}

	closed := closedIssueNumbers(ctx, dir, "trunk")
	if !closed[11] || !closed[22] {
		t.Errorf("expected #11 and #22 closed, got %v", closed)
	}
	if closed[33] {
		t.Errorf("cross-repo #33 must NOT be treated as closed, got %v", closed)
	}
}
