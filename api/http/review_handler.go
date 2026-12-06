package http

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
)

// prPathRe matches exactly /owner/repo/pull/<number> with safe identifier chars.
var prPathRe = regexp.MustCompile(`^/([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+)/pull/([0-9]+)$`)

// safeRefRe matches git branch/tag names that are safe to embed in a shell word.
var safeRefRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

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

// parseGithubPRURL parses u, enforces https://github.com/<owner>/<repo>/pull/<n>,
// and returns a canonical URL reconstructed from the parsed components (not the
// raw input) so it is safe to embed in argv or shell strings. Returns "", false
// on any mismatch.
func parseGithubPRURL(raw string) (canonical string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" {
		return "", false
	}
	if !prPathRe.MatchString(u.Path) {
		return "", false
	}
	// Reconstruct from parsed components — never echo the raw input back.
	return "https://github.com" + u.Path, true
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
	canonical, ok := parseGithubPRURL(req.URL)
	if !ok {
		http.Error(w, "url must be https://github.com/<owner>/<repo>/pull/<n>", http.StatusBadRequest)
		return
	}
	if req.State == "" {
		req.State = "approve"
	}

	args := []string{"pr", "review", canonical}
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
	canonical, ok := parseGithubPRURL(req.URL)
	if !ok {
		http.Error(w, "url must be https://github.com/<owner>/<repo>/pull/<n>", http.StatusBadRequest)
		return
	}

	args := []string{"pr", "update-branch", canonical}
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
	canonical, ok := parseGithubPRURL(req.URL)
	if !ok {
		http.Error(w, "url must be https://github.com/<owner>/<repo>/pull/<n>", http.StatusBadRequest)
		return
	}

	// Extract owner/repo slug from the validated path.
	// canonical is "https://github.com/<owner>/<repo>/pull/<n>" — path is "/<owner>/<repo>/pull/<n>".
	m := prPathRe.FindStringSubmatch(strings.TrimPrefix(canonical, "https://github.com"))
	if m == nil {
		http.Error(w, "internal: path parse failed", http.StatusInternalServerError)
		return
	}
	slug := m[1] + "/" + m[2]

	// Use gh to get the base branch name so the merge command is precise.
	baseOut, _ := exec.CommandContext(r.Context(), "gh", "pr", "view", canonical, "--json", "baseRefName", "-q", ".baseRefName").Output()
	base := strings.TrimSpace(string(baseOut))
	if base == "" || !safeRefRe.MatchString(base) {
		base = "main"
	}

	localPath, found := h.repoPath[slug]
	var cmd string
	if found {
		// Shell-safe: localPath is from our own map (not request-derived);
		// canonical and base are validated above.
		cmd = "cd " + localPath + " && gh pr checkout " + canonical + " && git merge origin/" + base + " && claude /merge-conflict"
	} else {
		// Repo not mirrored locally; give a self-contained command.
		cmd = "gh pr checkout " + canonical + " && git merge origin/" + base + " && claude /merge-conflict"
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"localPath": localPath,
		"base":      base,
		"command":   cmd,
	})
}
