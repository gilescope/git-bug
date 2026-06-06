package http

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
)

// ReviewHandler exposes two endpoints for PR actions via the local `gh` CLI.
//
//	POST /review         — submit a review (approve / request_changes / comment)
//	  body: {"url":"<github-pr-url>","state":"approve","body":"<optional>"}
//
//	POST /review/update  — merge the base branch into a PR (gh pr update-branch)
//	  body: {"url":"<github-pr-url>","rebase":false}
//	  Returns 409 when GitHub reports merge conflicts (must be resolved locally).
type ReviewHandler struct{}

func NewReviewHandler() *ReviewHandler { return &ReviewHandler{} }

func (h *ReviewHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	switch r.URL.Path {
	case "/review/update":
		h.serveUpdate(w, r)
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
