package github

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestClassifyTier(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		name     string
		activity time.Time
		want     ActivityTier
	}{
		{"zero → cold", time.Time{}, TierCold},
		{"just now → hot", now, TierHot},
		{"2d ago → hot", now.Add(-2 * 24 * time.Hour), TierHot},
		{"hot boundary (3d) → hot", now.Add(-hotWindow), TierHot},
		{"just past hot (3d+1s) → warm", now.Add(-hotWindow - time.Second), TierWarm},
		{"10d ago → warm", now.Add(-10 * 24 * time.Hour), TierWarm},
		{"warm boundary (21d) → warm", now.Add(-warmWindow), TierWarm},
		{"just past warm (21d+1s) → cold", now.Add(-warmWindow - time.Second), TierCold},
		{"90d ago → cold", now.Add(-90 * 24 * time.Hour), TierCold},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyTier(c.activity, now); got != c.want {
				t.Fatalf("classifyTier(%v) = %v, want %v", c.activity, got, c.want)
			}
		})
	}
}

func TestDueForImport(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		name       string
		tier       ActivityTier
		lastImport time.Time
		want       bool
	}{
		{"never imported → due", TierCold, time.Time{}, true},
		{"hot is always due", TierHot, now.Add(-time.Minute), true},
		{"hot due even right after import", TierHot, now, true},
		{"warm within period → not due", TierWarm, now.Add(-time.Hour), false},
		{"warm at period boundary → due", TierWarm, now.Add(-warmImportPeriod), true},
		{"warm past period → due", TierWarm, now.Add(-3 * time.Hour), true},
		{"cold within period → not due", TierCold, now.Add(-12 * time.Hour), false},
		{"cold past period → due", TierCold, now.Add(-25 * time.Hour), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := dueForImport(c.tier, c.lastImport, now); got != c.want {
				t.Fatalf("dueForImport(%v, last=%v) = %v, want %v", c.tier, c.lastImport, got, c.want)
			}
		})
	}
}

func TestLessByCheckThenName(t *testing.T) {
	zero := time.Time{}
	early := time.Unix(1_000, 0)
	late := time.Unix(2_000, 0)
	cases := []struct {
		name   string
		ci, cj time.Time
		ni, nj string
		want   bool
	}{
		{"never-checked sorts before checked", zero, late, "z", "a", true},
		{"checked sorts after never-checked", late, zero, "a", "z", false},
		{"older check sorts first", early, late, "z", "a", true},
		{"newer check sorts last", late, early, "a", "z", false},
		{"equal time → name tiebreak a<z", early, early, "a", "z", true},
		{"equal time → name tiebreak z>a", early, early, "z", "a", false},
		{"both never-checked → name tiebreak", zero, zero, "a", "z", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := LessByCheckThenName(c.ci, c.cj, c.ni, c.nj); got != c.want {
				t.Fatalf("LessByCheckThenName(%v,%v,%q,%q) = %v, want %v",
					c.ci, c.cj, c.ni, c.nj, got, c.want)
			}
		})
	}
}

// hermeticGit runs a git command in dir with global/system config and signing
// disabled, so the host's hooks/gpg don't interfere with the test.
func hermeticGit(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
	)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestNewestBranchActivity(t *testing.T) {
	dir := t.TempDir()
	hermeticGit(t, dir, nil, "init", "-q", "-b", "main")
	hermeticGit(t, dir, nil, "config", "user.email", "t@example.com")
	hermeticGit(t, dir, nil, "config", "user.name", "Test")

	commitAt := func(unix int64, file string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
		hermeticGit(t, dir, nil, "add", file)
		date := fmt.Sprintf("@%d +0000", unix)
		env := []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}
		hermeticGit(t, dir, env, "commit", "-q", "-m", file)
		return trimSHA(hermeticGit(t, dir, nil, "rev-parse", "HEAD"))
	}

	const tOld, tNew = int64(1_600_000_000), int64(1_650_000_000)
	shaOld := commitAt(tOld, "a.txt")
	shaNew := commitAt(tNew, "b.txt")

	// Synthesize remote-tracking refs pointing at each commit, the same shape
	// a real `git fetch` produces. newestBranchActivity reads refs/remotes/origin.
	hermeticGit(t, dir, nil, "update-ref", "refs/remotes/origin/stale", shaOld)
	hermeticGit(t, dir, nil, "update-ref", "refs/remotes/origin/active", shaNew)

	got := newestBranchActivity(context.Background(), dir)
	if got.Unix() != tNew {
		t.Fatalf("newestBranchActivity = %d (%v), want %d", got.Unix(), got, tNew)
	}

	// No remote refs / not a repo → zero time, no panic.
	if z := newestBranchActivity(context.Background(), t.TempDir()); !z.IsZero() {
		t.Fatalf("expected zero time for non-repo dir, got %v", z)
	}
	if z := newestBranchActivity(context.Background(), ""); !z.IsZero() {
		t.Fatalf("expected zero time for empty path, got %v", z)
	}
}

func trimSHA(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}
