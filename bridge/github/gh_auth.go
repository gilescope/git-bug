package github

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/git-bug/git-bug/bridge/core/auth"
)

// ghAuthToken calls the local `gh` CLI to obtain a live GitHub token for the
// given login. This avoids storing a separate credential in git-bug's keyring:
// gh handles refresh, rotation, and expiry automatically.
//
// Returns ErrMissingIdentityToken (so callers get a consistent error type) if
// gh is not installed, not authenticated, or the token can't be obtained.
func ghAuthToken(login string) (*auth.Token, error) {
	args := []string{"auth", "token"}
	if login != "" {
		// gh >= 2.40 supports --user to select a specific account.
		// Older versions ignore unknown flags; we try it and fall back
		// silently if the output is empty.
		args = append(args, "--user", login)
	}
	out, err := exec.Command("gh", args...).Output()
	if err != nil {
		// gh not installed or not authed
		return nil, fmt.Errorf("%w: gh auth token failed: %v", ErrMissingIdentityToken, err)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		// --user flag not supported or no token for that account; retry without it
		if login != "" {
			out2, err2 := exec.Command("gh", "auth", "token").Output()
			if err2 != nil || strings.TrimSpace(string(out2)) == "" {
				return nil, fmt.Errorf("%w: gh auth token returned empty", ErrMissingIdentityToken)
			}
			tok = strings.TrimSpace(string(out2))
		} else {
			return nil, fmt.Errorf("%w: gh auth token returned empty", ErrMissingIdentityToken)
		}
	}
	return auth.NewToken(target, tok), nil
}
