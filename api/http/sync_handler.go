package http

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/git-bug/git-bug/bridge"
	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/bridge/github"
	"github.com/git-bug/git-bug/cache"
)

// SyncHandler exposes a two-method endpoint (GET/POST) that runs
// `git-bug bridge pull` across registered repositories.
//
//	POST /sync                — start a bulk sync of every repo. 409 if
//	                              one is already running.
//	POST /sync?repo=<name>    — start an ad-hoc sync of just <name>. Runs
//	                              independently of any in-flight bulk run
//	                              and returns 409 only if THAT specific
//	                              repo is already being synced.
//	GET  /sync                — return the current status as JSON.
//
// Sync runs are background goroutines; the HTTP response returns
// immediately. The UI polls GET.
const (
	// projectsSyncInterval gates the owner-scoped GitHub Projects V2 pull.
	// Projects change infrequently; 4h is plenty for planning use-cases.
	projectsSyncInterval = 4 * time.Hour
	// minSyncInterval is the shortest gap allowed between two successive bulk
	// syncs. Prevents back-to-back runs when a sync itself takes longer than
	// the ticker period.
	minSyncInterval = 20 * time.Minute
	// budgetReserve is the GraphQL rate-limit floor the sync keeps free for the
	// user. The bridge shares the user's `gh` token (one 5000/hr pool), so a
	// runaway sync would starve interactive `gh`. Enforced two ways: a bulk
	// cycle won't START below it, and a running cycle STOPS importing once the
	// remaining budget drops to it — so ~budgetReserve points always survive for
	// the human. Zero-quota work (git fetch/infer) keeps running regardless.
	budgetReserve = 500
)

type SyncHandler struct {
	mrc *cache.MultiRepoCache
	// repoPath is (name → filesystem path). Bridge syncs read/write
	// <parent-of-repo>/.git-bug-projects.json after a successful import;
	// we need the working-tree path to find that parent directory.
	repoPath map[string]string

	mu         sync.Mutex
	bulk       SyncStatus
	bulkCancel context.CancelFunc
	// Ad-hoc single-repo syncs currently in flight, keyed by repo name.
	// They run concurrently with any bulk sync and with each other, since
	// each repo is self-contained. The only hard rule is that the same
	// repo can't be synced twice at once.
	adhoc map[string]context.CancelFunc
}

// SyncStatus is the shape returned by GET /sync. It is intentionally flat
// and JSON-friendly; the server merges bulk and ad-hoc state into a single
// view for the UI.
type SyncStatus struct {
	// Running is true if anything is syncing (bulk or ad-hoc).
	Running bool `json:"running"`
	// BulkRunning is true only for the all-repos run. The UI uses this to
	// gate the "Sync all" button without blocking "Sync this".
	BulkRunning bool      `json:"bulkRunning"`
	StartedAt   time.Time `json:"startedAt,omitempty"`
	FinishedAt  time.Time `json:"finishedAt,omitempty"`
	// Active is the union of repos currently being synced by the bulk pool
	// plus any ad-hoc syncs. The UI uses membership to disable "Sync this"
	// for the repo in question.
	Active []string          `json:"active"`
	Done   int               `json:"done"`
	Total  int               `json:"total"`
	Errors map[string]string `json:"errors,omitempty"`
	// Cumulative counters. Bulk counters reset at each bulk start; ad-hoc
	// counters add into the same fields so the UI sees progress from both.
	ImportedBugs       int `json:"importedBugs"`
	ImportedIdentities int `json:"importedIdentities"`
	// Classification of the bulk run: "initial" have no lastImportTime
	// recorded and will pull everything, "catchup" pull only since the last
	// successful import, "noBridge" have no bridge configured and will
	// no-op. Set at bulk-run start and left stable.
	InitialSyncs  int `json:"initialSyncs"`
	CatchupSyncs  int `json:"catchupSyncs"`
	NoBridgeRepos int `json:"noBridgeRepos"`
	// Activity-tier breakdown of catchup repos, set during the zero-quota
	// local pass. SkippedByTier counts warm/cold repos not yet due for a
	// GraphQL import this cycle (they synced their PR status locally only).
	HotRepos      int `json:"hotRepos"`
	WarmRepos     int `json:"warmRepos"`
	ColdRepos     int `json:"coldRepos"`
	SkippedByTier int `json:"skippedByTier"`
	// Last observed GitHub GraphQL rate-limit state (populated by the
	// github bridge whenever it issues a top-level query). Useful for the
	// UI to warn before clicking "Sync all" when the budget is low.
	RateLimit *RateLimitInfo `json:"rateLimit,omitempty"`
}

type RateLimitInfo struct {
	Remaining int       `json:"remaining"`
	Limit     int       `json:"limit"`
	ResetAt   time.Time `json:"resetAt,omitempty"`
}

// Parallelism is split by sync kind. Catchup pulls are cheap (often a single
// GraphQL point if nothing is new) so we fan out, but stay under GitHub's
// undocumented ~20-concurrent-requests secondary rate limit per token.
// Initial pulls fetch every issue/PR/comment and torch the 5000/hr budget
// in minutes, so we keep those serialized more tightly. Two independent
// pools run side by side — a slow initial doesn't block the catchup queue.
const (
	catchupConcurrency = 20
	initialConcurrency = 2
)

func NewSyncHandler(mrc *cache.MultiRepoCache, repoPath map[string]string) *SyncHandler {
	return &SyncHandler{
		mrc:      mrc,
		repoPath: repoPath,
		bulk:     SyncStatus{Active: []string{}, Errors: map[string]string{}},
		adhoc:    map[string]context.CancelFunc{},
	}
}

func (h *SyncHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.writeStatus(w)
	case http.MethodPost:
		h.start(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// snapshot builds a defensive copy of the wire-format status, merging bulk
// state with the ad-hoc repo set. Caller must not hold h.mu.
func (h *SyncHandler) snapshot() SyncStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	snap := h.bulk
	errs := make(map[string]string, len(h.bulk.Errors))
	for k, v := range h.bulk.Errors {
		errs[k] = v
	}
	snap.Errors = errs
	active := make([]string, 0, len(h.bulk.Active)+len(h.adhoc))
	active = append(active, h.bulk.Active...)
	for name := range h.adhoc {
		active = append(active, name)
	}
	snap.Active = active
	snap.BulkRunning = h.bulk.Running
	snap.Running = h.bulk.Running || len(h.adhoc) > 0
	if _, remaining, limit, resetAt := github.LastRateLimit(); limit > 0 {
		snap.RateLimit = &RateLimitInfo{
			Remaining: remaining,
			Limit:     limit,
			ResetAt:   resetAt,
		}
	}
	return snap
}

func (h *SyncHandler) writeStatus(w http.ResponseWriter) {
	snap := h.snapshot()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snap)
}

func (h *SyncHandler) start(w http.ResponseWriter, r *http.Request) {
	repoName := r.URL.Query().Get("repo")
	// ?backfillDays=N runs a backfill instead of an incremental sync.
	// Implies a single-repo target: backfilling every repo at once would
	// burn an enormous amount of API budget for little user benefit.
	backfillDays := 0
	if v := r.URL.Query().Get("backfillDays"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			backfillDays = n
		}
	}
	if repoName == "" {
		if backfillDays > 0 {
			http.Error(w, "?backfillDays requires ?repo=<name>", http.StatusBadRequest)
			return
		}
		h.startBulk(w)
		return
	}
	if backfillDays > 0 {
		h.startBackfill(w, repoName, backfillDays)
		return
	}
	h.startAdhoc(w, repoName)
}

// startBackfill triggers a one-shot CI metrics backfill for a single
// repo over the last `days` days. Doesn't run any of the bug import
// machinery — that's what the regular sync path is for. Backfill is
// metrics-only by design: the user explicitly asked for history, and
// the bug import is already idempotent on every sync anyway.
func (h *SyncHandler) startBackfill(w http.ResponseWriter, repoName string, days int) {
	rc, err := h.mrc.ResolveRepo(repoName)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	h.mu.Lock()
	if _, already := h.adhoc[repoName]; already {
		h.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "this repo is already being synced"})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.adhoc[repoName] = cancel
	h.mu.Unlock()

	go func() {
		since := time.Now().AddDate(0, 0, -days)
		err := github.BackfillWorkflowMetrics(ctx, rc, since)
		h.mu.Lock()
		delete(h.adhoc, repoName)
		if err != nil {
			h.bulk.Errors[repoName] = "backfill: " + err.Error()
		} else {
			delete(h.bulk.Errors, repoName)
		}
		h.mu.Unlock()
	}()

	w.WriteHeader(http.StatusAccepted)
	h.writeStatus(w)
}

// tryStartBulk attempts to kick off a bulk sync. Returns false without
// starting if:
//   - a bulk sync is already running
//   - the GitHub rate-limit budget is critically low (< minBudgetThreshold)
//   - the last sync finished less than minSyncInterval ago
//
// Callers that need a cancellable run (e.g. the auto-sync loop) should pass
// a derived context; HTTP callers pass context.Background() so the bulk run
// outlives any individual request.
func (h *SyncHandler) tryStartBulk(ctx context.Context) bool {
	// Rate-limit gate: skip when budget is near-empty to prevent a storm of
	// failing GraphQL calls that would burn retries against an empty quota.
	// Check resetAt: once the hourly window has rolled over, the stale
	// in-memory budget no longer reflects reality — allow the sync through so
	// the first live query refreshes LastRateLimit with the new window.
	// Authoritative read from the exempt /rate_limit endpoint — the piggybacked
	// LastRateLimit goes stale when a cycle is dominated by REST/zero-quota work,
	// which previously let a cycle start into an empty budget and error-storm.
	if remaining, limit := github.FetchGraphQLBudget(ctx); limit > 0 && remaining < budgetReserve {
		log.Printf("sync: rate-limit gate — %d/%d GraphQL points remaining (< reserve %d); skipping cycle",
			remaining, limit, budgetReserve)
		return false
	}

	repos := h.mrc.AllRepos()

	h.mu.Lock()
	if h.bulk.Running {
		h.mu.Unlock()
		return false
	}
	// Minimum-interval guard: avoid back-to-back syncs when a run takes
	// longer than the ticker period (e.g. a slow initial sync on many repos).
	if !h.bulk.FinishedAt.IsZero() && time.Since(h.bulk.FinishedAt) < minSyncInterval {
		h.mu.Unlock()
		return false
	}
	initial, catchup, noBridge := classifySyncs(repos)
	syncCtx, cancel := context.WithCancel(ctx)
	h.bulkCancel = cancel
	h.bulk = SyncStatus{
		Running:       true,
		StartedAt:     time.Now(),
		Total:         len(repos),
		Active:        []string{},
		Errors:        map[string]string{},
		InitialSyncs:  initial,
		CatchupSyncs:  catchup,
		NoBridgeRepos: noBridge,
	}
	h.mu.Unlock()
	go h.run(syncCtx, repos)
	return true
}

// StartAutoSync starts a background goroutine that triggers a bulk catchup
// sync every interval. A 30-second initial delay lets startup I/O settle.
// If a sync is already running when the ticker fires, that tick is skipped.
// The goroutine exits when ctx is cancelled (i.e. when the server shuts down).
func (h *SyncHandler) StartAutoSync(ctx context.Context, interval time.Duration) {
	go func() {
		select {
		case <-time.After(30 * time.Second):
		case <-ctx.Done():
			return
		}
		h.tryStartBulk(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				h.tryStartBulk(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (h *SyncHandler) startBulk(w http.ResponseWriter) {
	if !h.tryStartBulk(context.Background()) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "bulk sync already running"})
		return
	}
	w.WriteHeader(http.StatusAccepted)
	h.writeStatus(w)
}

func (h *SyncHandler) startAdhoc(w http.ResponseWriter, repoName string) {
	rc, err := h.mrc.ResolveRepo(repoName)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	h.mu.Lock()
	if _, already := h.adhoc[repoName]; already {
		h.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "this repo is already being synced"})
		return
	}
	for _, n := range h.bulk.Active {
		if n == repoName {
			h.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "this repo is currently being synced by the bulk run"})
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.adhoc[repoName] = cancel
	h.mu.Unlock()

	go func() {
		bugs, ids, err := syncOneRepo(ctx, rc, h.repoPath[repoName], true)
		h.mu.Lock()
		delete(h.adhoc, repoName)
		h.bulk.ImportedBugs += bugs
		h.bulk.ImportedIdentities += ids
		if err != nil {
			h.bulk.Errors[repoName] = err.Error()
		} else {
			// Clear any stale error from a previous failed run on this repo
			// — the new success supersedes it.
			delete(h.bulk.Errors, repoName)
		}
		h.mu.Unlock()
	}()

	w.WriteHeader(http.StatusAccepted)
	h.writeStatus(w)
}

func (h *SyncHandler) run(ctx context.Context, repos []*cache.RepoCache) {
	// Authoritative GraphQL budget at cycle start (exempt /rate_limit call) so
	// the meter reports true spend even on cycles that barely touch GraphQL.
	startBudget, _ := github.FetchGraphQLBudget(ctx)
	cycleStart := time.Now()

	// Order least-recently-checked first (never-checked sorts first), tie-broken
	// by name for determinism. This rotates the fleet: if the rate-limit budget
	// runs out partway through a cycle, the next cycle resumes with the repos we
	// didn't reach rather than always restarting at the alphabetical front.
	sort.Slice(repos, func(i, j int) bool {
		return github.LessByCheckThenName(
			github.LastCheckedAt(repos[i]), github.LastCheckedAt(repos[j]),
			repos[i].Name(), repos[j].Name())
	})

	// Partition up-front so the two pools don't need to classify on the
	// hot path. noBridge repos are trivial no-ops — count them as Done
	// immediately and skip worker dispatch entirely.
	var catchup, initial []*cache.RepoCache
	for _, r := range repos {
		switch classifyRepo(r) {
		case syncCatchup:
			catchup = append(catchup, r)
		case syncInitial:
			initial = append(initial, r)
		default:
			h.mu.Lock()
			h.bulk.Done++
			h.mu.Unlock()
		}
	}

	// Tier gate (zero GitHub quota). Refresh refs over the git protocol, infer
	// closed/merged PRs from local branch state, and classify each catchup repo
	// by the newest of its branch commits and stored issue/PR edits. Only repos
	// *due* for their tier's import period proceed to the quota-costing GraphQL
	// path; the rest still got their free local PR-status update above and will
	// sync on a later cycle. Active repos thus get the lion's share of budget.
	if len(catchup) > 0 {
		due, stats := github.SelectActiveRepos(ctx, catchup, h.repoPath, time.Now())
		h.mu.Lock()
		h.bulk.Done += len(catchup) - len(due)
		h.bulk.HotRepos, h.bulk.WarmRepos, h.bulk.ColdRepos = stats.Hot, stats.Warm, stats.Cold
		h.bulk.SkippedByTier = stats.SkippedByTier
		h.mu.Unlock()
		catchup = due
	}

	// Batch-check the remaining (due) catchup repos for upstream activity
	// before spinning up per-repo workers. A single aliased GraphQL request
	// covers up to 20 repos; repos with updatedAt ≤ lastImportTime are skipped,
	// saving ~2–3 API calls each. On error the full list is used.
	if len(catchup) > 0 {
		active := github.FilterByActivity(ctx, catchup)
		skipped := len(catchup) - len(active)
		if skipped > 0 {
			h.mu.Lock()
			h.bulk.Done += skipped
			h.mu.Unlock()
		}
		catchup = active
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); h.runPool(ctx, catchup, catchupConcurrency) }()
	go func() { defer wg.Done(); h.runPool(ctx, initial, initialConcurrency) }()
	wg.Wait()
	h.refreshStaleLiveState(ctx)
	endBudget, _ := github.FetchGraphQLBudget(ctx)
	h.logCycle(startBudget, endBudget, cycleStart)
	h.finish()
}

// refreshStaleLiveState refreshes the live PR state of every repo with open
// PRs whose cache is missing or stale, including repos the tiering skipped:
// review requests and CI results change without the activity it looks for.
// One query per 40 open PRs; stops at the budget reserve.
func (h *SyncHandler) refreshStaleLiveState(ctx context.Context) {
	refreshed := 0
	for _, repo := range h.mrc.AllRepos() {
		if ctx.Err() != nil || belowReserve(ctx) {
			break
		}
		if !github.LiveStateDue(repo, time.Now()) {
			continue
		}
		if err := github.SyncPrLiveState(ctx, repo); err != nil {
			log.Printf("sync %s: PR live state not refreshed, serving the cached copy: %v", repo.Name(), err)
			continue
		}
		refreshed++
	}
	if refreshed > 0 {
		log.Printf("sync: refreshed stale PR live state in %d repos", refreshed)
	}
}

// belowReserve reports whether the GraphQL budget has fallen to the reserve.
// Reads the authoritative (cached) /rate_limit budget, not the piggybacked
// LastRateLimit — the latter reads stale (limit=0) during REST/zero-quota-heavy
// cycles, which silently disabled this floor and let the sub-syncs drain past
// the reserve.
func belowReserve(ctx context.Context) bool {
	remaining, limit := github.CachedGraphQLBudget(ctx)
	return limit > 0 && remaining <= budgetReserve
}

// logCycle emits a one-line meter of the cycle: repos covered, what was
// imported, the activity-tier split, error count, and the GraphQL points spent
// (start budget − end budget). A negative delta means the hourly window reset
// mid-cycle, so the spend can't be computed — reported as such rather than as a
// bogus number. This turns "budget should be fine" into an observable trend.
func (h *SyncHandler) logCycle(startBudget, endBudget int, cycleStart time.Time) {
	h.mu.Lock()
	b := h.bulk
	errCount := len(b.Errors)
	h.mu.Unlock()

	spent := strconv.Itoa(startBudget - endBudget)
	switch {
	case startBudget == 0:
		// LastRateLimit hadn't been populated when the cycle began (e.g. first
		// cycle after restart) — no valid baseline to diff against.
		spent = "n/a (no baseline at cycle start)"
	case endBudget > startBudget:
		spent = "n/a (budget reset mid-cycle)"
	}
	log.Printf("sync cycle done in %s: %d/%d repos · imported %d bugs/%d ids · "+
		"tiers hot=%d warm=%d cold=%d skipped=%d · errors=%d · graphql %d→%d (spent ~%s)",
		time.Since(cycleStart).Round(time.Second), b.Done, b.Total,
		b.ImportedBugs, b.ImportedIdentities,
		b.HotRepos, b.WarmRepos, b.ColdRepos, b.SkippedByTier,
		errCount, startBudget, endBudget, spent)
}

// runPool drains `repos` through `workers` parallel workers. Caller is
// responsible for overall finish() — runPool only handles its slice.
func (h *SyncHandler) runPool(ctx context.Context, repos []*cache.RepoCache, workers int) {
	if len(repos) == 0 {
		return
	}
	jobs := make(chan *cache.RepoCache)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for repo := range jobs {
				if ctx.Err() != nil {
					return
				}
				// Reserve floor: once the shared budget nears budgetReserve, stop
				// spending so the user's interactive `gh` keeps a working margin.
				// Skipped repos keep their old lastCheckedAt, so the rotation
				// processes them first next window.
				if belowReserve(ctx) {
					h.mu.Lock()
					h.bulk.Done++
					h.mu.Unlock()
					continue
				}
				h.markActive(repo.Name(), true)
				bugs, ids, err := syncOneRepo(ctx, repo, h.repoPath[repo.Name()], false)
				h.markActive(repo.Name(), false)

				h.mu.Lock()
				if err != nil {
					h.bulk.Errors[repo.Name()] = err.Error()
				}
				h.bulk.Done++
				h.bulk.ImportedBugs += bugs
				h.bulk.ImportedIdentities += ids
				h.mu.Unlock()
			}
		}()
	}

	for _, repo := range repos {
		select {
		case jobs <- repo:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return
		}
	}
	close(jobs)
	wg.Wait()
}

func (h *SyncHandler) markActive(name string, entering bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if entering {
		h.bulk.Active = append(h.bulk.Active, name)
		return
	}
	out := h.bulk.Active[:0]
	for _, n := range h.bulk.Active {
		if n != name {
			out = append(out, n)
		}
	}
	h.bulk.Active = out
}

func (h *SyncHandler) finish() {
	h.mu.Lock()
	h.bulk.Running = false
	h.bulk.FinishedAt = time.Now()
	h.bulk.Active = []string{}
	h.mu.Unlock()
}

// classifySyncs buckets each repo by what its sync will actually do:
//   - initial: bridge configured but no lastImportTime → full pull
//   - catchup: bridge configured with lastImportTime → incremental
//   - noBridge: no bridge configured → syncOneRepo no-ops
func classifySyncs(repos []*cache.RepoCache) (initial, catchup, noBridge int) {
	for _, repo := range repos {
		switch classifyRepo(repo) {
		case syncInitial:
			initial++
		case syncCatchup:
			catchup++
		default:
			noBridge++
		}
	}
	return
}

type syncKind int

const (
	syncNoBridge syncKind = iota
	syncInitial
	syncCatchup
)

func classifyRepo(repo *cache.RepoCache) syncKind {
	keys, err := repo.LocalConfig().ReadAll("git-bug.bridge.")
	if err != nil || len(keys) == 0 {
		return syncNoBridge
	}
	for k := range keys {
		if strings.HasSuffix(k, ".lastImportTime") {
			return syncCatchup
		}
	}
	return syncInitial
}

// syncOneRepo runs the equivalent of `git-bug bridge pull` on a single repo.
// Repos without any bridge configured are treated as no-ops, not errors.
//
// Projects and metrics syncs are gated to avoid burning API budget on every
// cycle. Projects: reads snapshot FetchedAt (projectsSyncInterval = 4h).
// Metrics: reads persisted config key (MetricsMinInterval = 2h), survives
// process restarts.
func syncOneRepo(ctx context.Context, repo *cache.RepoCache, repoPath string, inferPRs bool) (int, int, error) {
	// Git-local inference: close PRs whose remote branch has been deleted.
	// Zero API quota — uses git fetch over the git protocol. Runs before the
	// API import so search results update even when quota is exhausted. The
	// bulk path skips this (inferPRs=false): SelectActiveRepos already fetched
	// and inferred for every repo in its zero-quota local pass.
	if inferPRs && repoPath != "" {
		github.InferClosedPRs(ctx, repo, repoPath)
	}

	b, err := bridge.DefaultBridge(repo)
	if err != nil {
		return 0, 0, nil
	}

	events, err := b.ImportAll(ctx)
	if err != nil {
		return 0, 0, err
	}

	bugs := 0
	ids := 0
	var importErr error
	for result := range events {
		switch result.Event {
		case core.ImportEventBug:
			bugs++
		case core.ImportEventIdentity:
			ids++
		case core.ImportEventError:
			if result.Err != context.Canceled && importErr == nil {
				importErr = result.Err
			}
		}
	}

	// Record the GitHub API contact for tier scheduling and least-recently-
	// checked rotation — even on a partial failure, since we did reach GitHub.
	// Distinct from lastImportTime, the success-only data cursor written by the
	// bridge. We drain the whole event stream (rather than returning on the
	// first error) so this always runs and the producer goroutine never blocks
	// on an unread channel.
	github.MarkChecked(repo)

	if importErr != nil {
		return bugs, ids, importErr
	}

	// Reserve floor for the sub-syncs. Projects/metrics/releases also spend API
	// budget (and were previously unguarded — the confirmed drain past the
	// reserve after the import). Skip them all once we're at the floor; they run
	// on a later cycle. The import above already produced bugs/ids.
	if belowReserve(ctx) {
		return bugs, ids, nil
	}

	// Projects sync: owner-scoped, best-effort, gated by snapshot FetchedAt.
	if repoPath != "" && shouldSyncProjects(repoPath) {
		if _, perr := github.SyncProjects(ctx, repo, repoPath); perr != nil {
			return bugs, ids, nil
		}
	}

	// CI metrics ingestion: gated by MetricsMinInterval (2h) persisted in
	// local config. Survives restarts unlike in-memory gating.
	if github.ShouldSyncMetrics(repo) {
		if merr := github.SyncWorkflowMetrics(ctx, repo, workflowRunsPerSync); merr == nil {
			_ = github.WriteMetricsSyncTime(repo, time.Now())
		}
	}

	// Releases: lifted out of ImportAll (like Projects/Metrics), gated on the
	// zero-quota tag diff — sync only when ls-remote shows a tag we haven't
	// imported, or once per backstop to catch release-body edits.
	if repoPath != "" && github.ShouldSyncReleases(ctx, repo, repoPath) {
		if rerr := github.SyncReleases(ctx, repo); rerr == nil {
			github.WriteReleaseSyncTime(repo)
		}
	}

	// PR live state: fetch review requests, CI check status, draft flag and
	// merge state for every open PR and cache them in
	// .git/git-bug/pr-live-state.json. Best-effort: a failure keeps the old
	// cache and doesn't block the import result, but is logged.
	if lerr := github.SyncPrLiveState(ctx, repo); lerr != nil {
		log.Printf("sync %s: PR live state not refreshed, serving the cached copy: %v", repo.Name(), lerr)
	}

	return bugs, ids, nil
}

// shouldSyncProjects returns true if the existing snapshot is absent
// or older than projectsSyncInterval. Cheap: just stat + JSON decode,
// no network calls.
func shouldSyncProjects(repoPath string) bool {
	snap, err := github.ReadProjectsSnapshot(repoPath)
	if err != nil || snap == nil {
		return true
	}
	return time.Since(snap.FetchedAt) >= projectsSyncInterval
}

// workflowRunsPerSync caps how many workflow runs we pull per call.
// 20 is generous enough that a CI-heavy trunk branch stays caught up
// between syncs (typical rate: ~10 runs/hr at peak), and small enough
// that one sync doesn't burn through the API budget. Tracked runs
// live in local config as the highest-seen run id, so increasing this
// only affects the first sync after a long gap.
const workflowRunsPerSync = 20
