package models

import "testing"

func TestLoginFallsBackToTheGithubLoginMetadata(t *testing.T) {
	// The local user identity (`git-bug user new`) has no login, but the GitHub
	// bridge adopts it through its github-login metadata: that is its login.
	if got := loginOf("", map[string]string{"github-login": "gilescope"}); got != "gilescope" {
		t.Fatalf("got %q, want gilescope", got)
	}
	if got := loginOf("set", map[string]string{"github-login": "other"}); got != "set" {
		t.Fatalf("a login that is set wins; got %q", got)
	}
	if got := loginOf("", nil); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
