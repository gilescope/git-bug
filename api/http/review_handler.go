package http

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
)

// ReviewHandler exposes PR action endpoints via the local `gh` CLI.
//
//	POST /review             — submit a review (approve / request_changes / comment)
//	  body: {"url":"<github-pr-url>","state":"approve","body":"<optional>"}
//
//	POST /review/update      — merge the base branch into a PR (gh pr update-branch)
//	  body: {"url":"<github-pr-url>","rebase":false}
//	  Returns 409 when GitHub reports merge conflicts (must be resolved locally).
//
//	POST /review/resolve-hint — returns a local repo path + ready-to-paste command
//	  body: {"url":"<github-pr-url>"}
//	  for resolving conflicts interactively with `claude /merge-conflict`.
type ReviewHandler struct {
	// repoPath maps registered repo name (e.g. "midnightntwrk/example-battleship")
	// to its local filesystem path. Used to find where a GitHub PR lives locally
	// so we can construct a `claude /merge-conflict` command.
	repoPath map[string]string
}

func NewReviewHandler(repoPath map[string]string) *ReviewHandler {
	return &ReviewHandler{repoPath: repoPath}
}

func (h *ReviewHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	switch r.URL.Path {
	case "/review/update":
		h.serveUpdate(w, r)
	case "/review/resolve-hint":
		h.serveResolveHint(w, r)
	default:
		h.serveReview(w, r)
	}
}

func validateGithubPRURL(u string) bool {
	return strings.HasPrefix(u, "https://github.com/") && strings.Contains(u, "/pull/")
}

func (h *ReviewHandler) serveReview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL   string `json:"url"`
		Body  string `json:"body"`
		State string `json:"state"` // "approve" (default), "request_changes", "comment"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !validateGithubPRURL(req.URL) {
		http.Error(w, "url must be a github.com pull-request URL", http.StatusBadRequest)
		return
	}
	if req.State == "" {
		req.State = "approve"
	}

	args := []string{"pr", "review", req.URL}
	switch req.State {
	case "approve":
		args = append(args, "--approve")
	case "request_changes":
		args = append(args, "--request-changes")
	case "comment":
		args = append(args, "--comment")
	default:
		http.Error(w, "unknown state: "+req.State, http.StatusBadRequest)
		return
	}
	if req.Body != "" {
		args = append(args, "--body", req.Body)
	}

	h.runGH(w, r, args, "approved")
}

func (h *ReviewHandler) serveUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL    string `json:"url"`
		Rebase bool   `json:"rebase"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !validateGithubPRURL(req.URL) {
		http.Error(w, "url must be a github.com pull-request URL", http.StatusBadRequest)
		return
	}

	args := []string{"pr", "update-branch", req.URL}
	if req.Rebase {
		args = append(args, "--rebase")
	}

	out, err := exec.CommandContext(r.Context(), "gh", args...).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		status := http.StatusInternalServerError
		// gh exits non-zero and mentions "merge conflict" when the branch
		// can't be fast-forwarded — surface as 409 so the UI can give a
		// clearer message.
		if strings.Contains(strings.ToLower(msg), "conflict") ||
			strings.Contains(strings.ToLower(msg), "merge conflict") {
			status = http.StatusConflict
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg + ": " + err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"ok": "updated"})
}

func (h *ReviewHandler) runGH(w http.ResponseWriter, r *http.Request, args []string, okMsg string) {
	out, err := exec.CommandContext(r.Context(), "gh", args...).CombinedOutput()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": strings.TrimSpace(string(out)) + ": " + err.Error(),
		})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"ok": okMsg})
}

// serveResolveHint returns the local filesystem path for the PR's repo and
// a ready-to-paste shell command to resolve conflicts interactively with
// `claude /merge-conflict`. The user runs it in their terminal, reviews the
// AI-produced diff, then pushes manually.
func (h *ReviewHandler) serveResolveHint(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !validateGithubPRURL(req.URL) {
		http.Error(w, "url must be a github.com pull-request URL", http.StatusBadRequest)
		return
	}

	// Extract owner/repo slug from the URL: https://github.com/<owner>/<repo>/pull/<n>
	trimmed := strings.TrimPrefix(req.URL, "https://github.com/")
	parts := strings.SplitN(trimmed, "/", 3)
	if len(parts) < 2 {
		http.Error(w, "could not parse owner/repo from URL", http.StatusBadRequest)
		return
	}
	slug := parts[0] + "/" + parts[1]

	localPath, ok := h.repoPath[slug]
	if !ok {
		// Not in our known set — return the URL so the user can still
		// clone it themselves.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"command": "gh pr checkout " + req.URL + " && git merge origin/$(gh pr view " + req.URL + " --json baseRefName -q .baseRefName) && claude /merge-conflict",
		})
		return
	}

	// Use gh to get the base branch name so the merge command is precise.
	baseOut, err := exec.CommandContext(r.Context(), "gh", "pr", "view", req.URL, "--json", "baseRefName", "-q", ".baseRefName").Output()
	base := strings.TrimSpace(string(baseOut))
	if err != nil || base == "" {
		base = "main"
	}

	cmd := "cd " + localPath + " && gh pr checkout " + req.URL + " && git merge origin/" + base + " && claude /merge-conflict"
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"localPath": localPath,
		"base":      base,
		"command":   cmd,
	})
}
