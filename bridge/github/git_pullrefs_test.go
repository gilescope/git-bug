package github

import "testing"

func TestParsePullRefs(t *testing.T) {
	in := "" +
		"f011452a2d7ed26d522896a1dab090d7ede05cf1\trefs/pull/994/head\n" +
		"3c1b8fd044be73c3c860ce68a19977b985688e30\trefs/pull/997/head\n" +
		"723b3c41470cafd240b0c2f174bc7e1762bc3680\trefs/pull/998/head\n" +
		// noise that must be skipped:
		"deadbeef\trefs/pull/998/merge\n" + // /merge, not /head
		"cafebabe\trefs/heads/trunk\n" + // a branch
		"abc123\trefs/pull/notanumber/head\n" + // non-integer
		"\trefs/pull/5/head\n" + // empty sha
		"garbage-no-tab\n" // malformed

	got := parsePullRefs(in)

	want := map[int]string{
		994: "f011452a2d7ed26d522896a1dab090d7ede05cf1",
		997: "3c1b8fd044be73c3c860ce68a19977b985688e30",
		998: "723b3c41470cafd240b0c2f174bc7e1762bc3680",
	}
	if len(got) != len(want) {
		t.Fatalf("parsePullRefs got %d entries, want %d: %v", len(got), len(want), got)
	}
	for n, sha := range want {
		if got[n] != sha {
			t.Errorf("PR %d = %q, want %q", n, got[n], sha)
		}
	}

	if r := parsePullRefs(""); len(r) != 0 {
		t.Errorf("empty input → %v, want empty map", r)
	}
}

func TestNumberFromGithubURL(t *testing.T) {
	cases := map[string]int{
		"https://github.com/git-bug/git-bug/pull/123":   123,
		"https://github.com/git-bug/git-bug/issues/45":  45,
		"https://github.com/owner/repo/pull/1":          1,
		"":                                              0,
		"https://github.com/owner/repo/pull/":           0,
		"https://github.com/owner/repo/pull/notanumber": 0,
		"no-slashes":                                    0,
	}
	for url, want := range cases {
		if got := numberFromGithubURL(url); got != want {
			t.Errorf("numberFromGithubURL(%q) = %d, want %d", url, got, want)
		}
	}
}
