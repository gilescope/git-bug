package github

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/shurcooL/githubv4"

	"github.com/git-bug/git-bug/cache"
)

// ProjectsFileName is the filename git-bug writes project snapshots to,
// placed next to the repo checkout (i.e. in its parent directory — the
// org dir when the layout is <root>/<org>/<repo>/).
//
// The leading dot keeps it out of casual `ls` listings but still lets
// every sibling repo sharing the same owner read the same file — the
// natural scope for GitHub Projects V2, which are owned per user/org
// rather than per repo.
const ProjectsFileName = ".git-bug-projects.json"

// ProjectsSnapshot is the on-disk shape. Wire compatibility matters
// here — the webui reads this format directly — so additions go at the
// end and json tags are stable.
type ProjectsSnapshot struct {
	Owner     string    `json:"owner"`
	FetchedAt time.Time `json:"fetchedAt"`
	// FullSyncAt is when the items were last fully enumerated (vs an
	// updated:>-filtered delta). The delta path can't see deletions, so a full
	// resync runs once per projectsFullResyncInterval to reconcile them.
	FullSyncAt time.Time       `json:"fullSyncAt,omitempty"`
	Source     string          `json:"source"` // "github.com"
	Projects   []ProjectRecord `json:"projects"`
}

// projectsFullResyncInterval bounds how long the incremental delta path runs
// before a full item enumeration reconciles deletions and any drift.
const projectsFullResyncInterval = 24 * time.Hour

type ProjectRecord struct {
	Id          string    `json:"id"`
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Url         string    `json:"url"`
	Closed      bool      `json:"closed,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`

	Fields []ProjectField `json:"fields,omitempty"`
	Items  []ProjectItem  `json:"items,omitempty"`
}

type ProjectField struct {
	Id      string   `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"type"` // e.g. "ProjectV2SingleSelectField"
	Options []string `json:"options,omitempty"`
}

type ProjectItem struct {
	Id        string    `json:"id"`
	Type      string    `json:"type"` // "ISSUE" | "PULL_REQUEST" | "DRAFT_ISSUE" | "REDACTED"
	Archived  bool      `json:"archived,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`

	// Content — one of these is set based on Type.
	ContentUrl   string `json:"contentUrl,omitempty"`
	ContentTitle string `json:"contentTitle,omitempty"`
	ContentState string `json:"contentState,omitempty"`
	ContentRepo  string `json:"contentRepo,omitempty"` // "owner/repo" for issue/PR
	ContentBody  string `json:"contentBody,omitempty"` // draft only

	// Field assignments, keyed by field name. For single-select fields
	// the value is the option name; for text fields, the raw text.
	// Flat map (rather than a slice of structs) keeps UI lookups O(1).
	Values map[string]string `json:"values,omitempty"`
}

// SyncProjects fetches every GitHub Projects V2 owned by the repo's
// configured bridge owner and writes the result to
// <parent-of-repo>/.git-bug-projects.json.
//
// This is scoped to a single repo for lifecycle reasons (same token,
// same config), but the output lives one directory up so it's shared
// across every repo checkout under that owner. Callers that sync
// multiple repos owned by the same owner in one pass are expected to
// dedupe — see projectsSyncCoordinator in import.go.
//
// Returns a non-nil snapshot on success even when the project list is
// empty, so the UI can distinguish "no projects" from "never synced".
// Returns (nil, nil) when the repo has no github bridge — caller
// treats that as a skip.
func SyncProjects(ctx context.Context, repo *cache.RepoCache, repoPath string) (*ProjectsSnapshot, error) {
	cfg, err := readGithubConfig(repo)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, nil
	}

	tok, err := lookupToken(repo, cfg.login)
	if err != nil {
		return nil, err
	}

	client := buildClient(tok)

	// Load the prior snapshot so the item sync fetches field values only for
	// items whose updatedAt advanced (incremental). Best-effort: nil on first
	// sync → full fetch.
	prior, _ := ReadProjectsSnapshot(repoPath)

	snap, err := fetchProjectsForOwner(ctx, client, cfg.owner, cfg.project, prior)
	if err != nil {
		return nil, err
	}

	if err := writeProjectsSnapshot(repoPath, snap); err != nil {
		return nil, fmt.Errorf("write projects file: %w", err)
	}
	return snap, nil
}

// fetchProjectsForOwner walks the owner's projectsV2 connection, then
// per-project tops up any items that overflowed the initial page. The
// second pass uses node(id:) so we don't repeat the expensive
// fields/items join on already-fetched projects.
func fetchProjectsForOwner(ctx context.Context, client *rateLimitHandlerClient, owner, sourceProject string, prior *ProjectsSnapshot) (*ProjectsSnapshot, error) {
	snap := &ProjectsSnapshot{
		Owner:     owner,
		FetchedAt: time.Now(),
		Source:    "github.com",
	}

	// Decide full-vs-delta once for the whole owner. Full (cold or past the
	// backstop) enumerates every item — catching deletions. Delta fetches only
	// items updated since the last sync via the server-side `updated:>` filter.
	full := prior == nil || time.Since(prior.FullSyncAt) >= projectsFullResyncInterval
	var since time.Time
	priorItemsByProject := map[string][]ProjectItem{}
	if prior != nil {
		since = prior.FetchedAt
		for _, p := range prior.Projects {
			priorItemsByProject[p.Id] = p.Items
		}
	}
	if full {
		snap.FullSyncAt = snap.FetchedAt
	} else {
		snap.FullSyncAt = prior.FullSyncAt
	}

	var projectCursor githubv4.String
	for {
		var q projectsPage
		vars := map[string]interface{}{
			"owner":         githubv4.String(owner),
			"projectCursor": githubv4.NewString(projectCursor),
		}
		if err := client.sc.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("github projectsV2 query: %w", err)
		}
		noteRateLimit("projectsV2", owner, sourceProject, q.RateLimit)

		// RepositoryOwner is an interface; only one of the two inline
		// fragments is populated for any given query. Pick whichever has
		// nodes — if both are empty the owner just has no projects.
		conn := q.RepositoryOwner.User.ProjectsV2
		if len(conn.Nodes) == 0 && len(q.RepositoryOwner.Organization.ProjectsV2.Nodes) > 0 {
			conn = q.RepositoryOwner.Organization.ProjectsV2
		}

		for _, p := range conn.Nodes {
			rec, err := buildProjectRecord(ctx, client, owner, sourceProject, &p, priorItemsByProject[string(p.Id)], since, full)
			if err != nil {
				return nil, err
			}
			snap.Projects = append(snap.Projects, rec)
		}

		if !bool(conn.PageInfo.HasNextPage) {
			break
		}
		projectCursor = conn.PageInfo.EndCursor
	}
	return snap, nil
}

// buildProjectRecord converts one lightweight projectV2 header into
// the on-disk ProjectRecord, then fetches fields and items in
// separate paginated follow-up queries. Splitting the work avoids
// the "stream error: CANCEL received from peer" failure that GitHub
// triggers on oversized responses when everything is fetched in one
// query.
func buildProjectRecord(ctx context.Context, client *rateLimitHandlerClient, owner, sourceProject string, p *projectV2, priorItems []ProjectItem, since time.Time, full bool) (ProjectRecord, error) {
	rec := ProjectRecord{
		Id:          string(p.Id),
		Number:      int(p.Number),
		Title:       string(p.Title),
		Description: string(p.ShortDescription),
		Url:         string(p.Url),
		Closed:      bool(p.Closed),
		UpdatedAt:   p.UpdatedAt.Time,
	}

	// node(id:) expects GraphQL ID! — pass via githubv4.ID so the
	// generated query's variable declaration is $projectId: ID! not
	// $projectId: String!. Stringifying `p.Id` first because it comes
	// back from GitHub typed as githubv4.String (every id scalar does).
	projectId := githubv4.ID(string(p.Id))

	fields, err := fetchProjectFields(ctx, client, owner, sourceProject, projectId)
	if err != nil {
		return rec, err
	}
	rec.Fields = fields

	var items []ProjectItem
	if full || len(priorItems) == 0 {
		// Full enumeration: thin-walk every item (catches deletions) and fetch
		// field values only for the changed ones.
		priorMap := make(map[string]ProjectItem, len(priorItems))
		for _, it := range priorItems {
			priorMap[it.Id] = it
		}
		items, err = fetchProjectItemsIncremental(ctx, client, owner, sourceProject, projectId, priorMap)
	} else {
		// Delta: fetch only items updated since the last sync via the
		// server-side filter, then merge into the prior item list.
		items, err = fetchChangedItems(ctx, client, owner, sourceProject, projectId, priorItems, since)
	}
	if err != nil {
		return rec, err
	}
	rec.Items = items
	return rec, nil
}

// fetchProjectFields walks `node(id:).fields` with pagination. Almost
// every project has <20 fields, but we still paginate so unusual
// projects don't silently truncate.
func fetchProjectFields(ctx context.Context, client *rateLimitHandlerClient, owner, sourceProject string, projectId githubv4.ID) ([]ProjectField, error) {
	var out []ProjectField
	var cursor githubv4.String
	for {
		var q projectFieldsPage
		vars := map[string]interface{}{
			"projectId":   projectId,
			"fieldCursor": githubv4.NewString(cursor),
		}
		if err := client.sc.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("github projectsV2 fields page: %w", err)
		}
		noteRateLimit("projectsV2Fields", owner, sourceProject, q.RateLimit)
		for _, f := range q.Node.ProjectV2.Fields.Nodes {
			out = append(out, toProjectField(f))
		}
		if !bool(q.Node.ProjectV2.Fields.PageInfo.HasNextPage) {
			break
		}
		cursor = q.Node.ProjectV2.Fields.PageInfo.EndCursor
	}
	return out, nil
}

// fetchProjectItemsIncremental walks a project's items in two passes:
//
//	Pass 1 — a thin scan (id + updatedAt + content, no field values), paged
//	         100-at-a-time since field values are what bloat the response.
//	Pass 2 — field values fetched (batched, 100 ids/request) ONLY for items
//	         whose updatedAt advanced past the prior snapshot; unchanged items
//	         reuse their prior field values.
//
// On the first sync (prior empty) every item is "changed" → full fetch, but
// still cheaper than the old single-pass (bigger pages, batched values). On
// steady-state syncs only the handful of moved items cost anything.
func fetchProjectItemsIncremental(ctx context.Context, client *rateLimitHandlerClient, owner, sourceProject string, projectId githubv4.ID, prior map[string]ProjectItem) ([]ProjectItem, error) {
	var items []ProjectItem
	var changedIdx []int
	var changedIds []githubv4.ID

	var cursor githubv4.String
	for {
		var q projectItemsThinPage
		vars := map[string]interface{}{
			"projectId":  projectId,
			"itemCursor": githubv4.NewString(cursor),
		}
		if err := client.sc.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("github projectsV2 items thin page: %w", err)
		}
		noteRateLimit("projectsV2ItemsThin", owner, sourceProject, q.RateLimit)
		for _, t := range q.Node.ProjectV2.Items.Nodes {
			it := toProjectItemThin(t)
			if itemNeedsValues(it.Id, it.UpdatedAt, prior) {
				changedIdx = append(changedIdx, len(items))
				changedIds = append(changedIds, githubv4.ID(it.Id))
			} else {
				it.Values = prior[it.Id].Values
			}
			items = append(items, it)
		}
		if !bool(q.Node.ProjectV2.Items.PageInfo.HasNextPage) {
			break
		}
		cursor = q.Node.ProjectV2.Items.PageInfo.EndCursor
	}

	if len(changedIds) > 0 {
		valuesById, err := fetchItemFieldValues(ctx, client, owner, sourceProject, changedIds)
		if err != nil {
			return nil, err
		}
		for _, idx := range changedIdx {
			items[idx].Values = valuesById[items[idx].Id]
		}
	}
	return items, nil
}

// itemNeedsValues reports whether an item's field values must be (re)fetched:
// it's new, or its updatedAt advanced past the prior snapshot's.
func itemNeedsValues(id string, updatedAt time.Time, prior map[string]ProjectItem) bool {
	p, ok := prior[id]
	return !ok || updatedAt.After(p.UpdatedAt)
}

// fetchItemFieldValues fetches field values for the given item ids, batched
// 100 per request via nodes(ids:). Returns itemId → (field-name → value).
func fetchItemFieldValues(ctx context.Context, client *rateLimitHandlerClient, owner, sourceProject string, ids []githubv4.ID) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string, len(ids))
	const batch = 100
	for start := 0; start < len(ids); start += batch {
		end := start + batch
		if end > len(ids) {
			end = len(ids)
		}
		var q projectItemValuesQuery
		vars := map[string]interface{}{"ids": ids[start:end]}
		if err := client.sc.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("github projectsV2 item values: %w", err)
		}
		noteRateLimit("projectsV2ItemValues", owner, sourceProject, q.RateLimit)
		for _, n := range q.Nodes {
			if string(n.Typename) != "ProjectV2Item" {
				continue
			}
			out[string(n.ProjectV2Item.Id)] = fieldValuesToMap(n.ProjectV2Item.FieldValues)
		}
	}
	return out, nil
}

func toProjectField(f projectV2Field) ProjectField {
	// id+name come from the ProjectV2FieldCommon interface fragment —
	// it's implemented by every concrete field type, so no per-type
	// branching needed here. We only branch to pull options out of the
	// single-select variant.
	out := ProjectField{
		Type: string(f.Typename),
		Id:   string(f.Common.Id),
		Name: string(f.Common.Name),
	}
	if string(f.Typename) == "ProjectV2SingleSelectField" {
		for _, o := range f.SingleSelectField.Options {
			out.Options = append(out.Options, string(o.Name))
		}
	}
	return out
}

// fetchChangedItems fetches only items updated since `since`, using the
// server-side `updated:>` filter, and merges them into the prior item list.
// Typically one cost-1 call for a quiet board. Deletions are NOT detected here
// — the periodic full resync (projectsFullResyncInterval) reconciles them.
//
// The filter is date-granular (timestamps are unsupported) and `>` is strict,
// so we subtract a day from `since`: an item updated *on* the day of the last
// sync would otherwise be missed. The resulting small over-fetch is idempotent.
func fetchChangedItems(ctx context.Context, client *rateLimitHandlerClient, owner, sourceProject string, projectId githubv4.ID, prior []ProjectItem, since time.Time) ([]ProjectItem, error) {
	boundary := since.AddDate(0, 0, -1).UTC().Format("2006-01-02")
	filter := githubv4.String("updated:>" + boundary)

	changed := map[string]ProjectItem{}
	var cursor githubv4.String
	for {
		var q projectItemsFilteredPage
		vars := map[string]interface{}{
			"projectId":  projectId,
			"itemCursor": githubv4.NewString(cursor),
			"itemFilter": filter,
		}
		if err := client.sc.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("github projectsV2 changed items: %w", err)
		}
		noteRateLimit("projectsV2ItemsDelta", owner, sourceProject, q.RateLimit)
		for _, it := range q.Node.ProjectV2.Items.Nodes {
			ni := toProjectItemFull(it)
			changed[ni.Id] = ni
		}
		if !bool(q.Node.ProjectV2.Items.PageInfo.HasNextPage) {
			break
		}
		cursor = q.Node.ProjectV2.Items.PageInfo.EndCursor
	}

	// Merge: keep prior order, replace changed items in place, append new ones.
	out := make([]ProjectItem, 0, len(prior)+len(changed))
	for _, it := range prior {
		if c, ok := changed[it.Id]; ok {
			out = append(out, c)
			delete(changed, it.Id)
		} else {
			out = append(out, it)
		}
	}
	if len(changed) > 0 {
		newOnes := make([]ProjectItem, 0, len(changed))
		for _, it := range changed {
			newOnes = append(newOnes, it)
		}
		sort.Slice(newOnes, func(i, j int) bool { return newOnes[i].Id < newOnes[j].Id })
		out = append(out, newOnes...)
	}
	return out, nil
}

// toProjectItemFull maps an item that carries content AND field values inline
// (the delta path) into a ProjectItem.
func toProjectItemFull(it projectV2Item) ProjectItem {
	out := ProjectItem{
		Id:        string(it.Id),
		Type:      string(it.Type),
		Archived:  bool(it.IsArchived),
		UpdatedAt: it.UpdatedAt.Time,
	}
	applyContent(&out, it.Content)
	out.Values = fieldValuesToMap(it.FieldValues)
	return out
}

func toProjectItemThin(t projectV2ItemThin) ProjectItem {
	out := ProjectItem{
		Id:        string(t.Id),
		Type:      string(t.Type),
		Archived:  bool(t.IsArchived),
		UpdatedAt: t.UpdatedAt.Time,
	}
	applyContent(&out, t.Content)
	return out
}

// applyContent fills the content fields from a project item's content union:
// url/title/state/repo for issues & PRs, title/body for drafts.
func applyContent(out *ProjectItem, content projectV2ItemContent) {
	switch string(content.Typename) {
	case "Issue":
		c := content.Issue
		out.ContentUrl = string(c.Url)
		out.ContentTitle = string(c.Title)
		out.ContentState = string(c.State)
		out.ContentRepo = string(c.Repository.NameWithOwner)
	case "PullRequest":
		c := content.PullRequest
		out.ContentUrl = string(c.Url)
		out.ContentTitle = string(c.Title)
		out.ContentState = string(c.State)
		out.ContentRepo = string(c.Repository.NameWithOwner)
	case "DraftIssue":
		c := content.DraftIssue
		out.ContentTitle = string(c.Title)
		out.ContentBody = string(c.Body)
	}
}

// fieldValuesToMap flattens a project item's field values into a name→value
// map (single-select option name, or text value). Other field types are
// ignored — only what the UI renders.
func fieldValuesToMap(conn projectV2FieldValueConnection) map[string]string {
	var m map[string]string
	for _, v := range conn.Nodes {
		switch string(v.Typename) {
		case "ProjectV2ItemFieldSingleSelectValue":
			name := string(v.SingleSelectValue.Field.SingleSelect.Name)
			if name == "" {
				continue
			}
			if m == nil {
				m = map[string]string{}
			}
			m[name] = string(v.SingleSelectValue.Name)
		case "ProjectV2ItemFieldTextValue":
			name := string(v.TextValue.Field.Common.Name)
			if name == "" {
				continue
			}
			if m == nil {
				m = map[string]string{}
			}
			m[name] = string(v.TextValue.Text)
		}
	}
	return m
}

// writeProjectsSnapshot writes atomically (temp file + rename) so
// reads by the webui never see a partial file. Placed in the parent
// directory of the repo — so two sibling repos under the same owner
// share one file, matching GitHub's owner-scoped project model.
//
// repoPath is the filesystem path to the repo checkout; we resolve
// `filepath.Dir(repoPath)` as the target directory.
func writeProjectsSnapshot(repoPath string, snap *ProjectsSnapshot) error {
	dir := filepath.Dir(repoPath)
	if dir == "" || dir == "." {
		return fmt.Errorf("cannot resolve parent dir for %q", repoPath)
	}
	target := filepath.Join(dir, ProjectsFileName)

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".git-bug-projects-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, target)
}

// ReadProjectsSnapshot reads the snapshot written by SyncProjects.
// Used by the HTTP handler to serve /projects/<repo>. Returns nil,nil
// when the file doesn't exist — the caller renders "never synced"
// instead of a 500.
func ReadProjectsSnapshot(repoPath string) (*ProjectsSnapshot, error) {
	dir := filepath.Dir(repoPath)
	target := filepath.Join(dir, ProjectsFileName)
	data, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var snap ProjectsSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("parse %s: %w", target, err)
	}
	return &snap, nil
}
