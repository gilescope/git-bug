# Git-inference plan — squeeze more zero-quota signal from the local clone

## Goal

Cut GitHub GraphQL/REST quota by inferring as much as possible from the local
git clone (git protocol = separate, generous limits; **not** the 5000/hr API
budget). Builds on the activity-tier work (`git_activity.go`) and the
closed-PR inference (`git_infer.go`).

## The hard boundary

git can give us: **code, refs, PR existence + head SHAs, merges, tags, default
branch.** git gives us **nothing** about issue/PR **bodies, comments, reviews,
labels, assignees, milestones, reactions, CI/check status** — those are
irreducibly API. So quota is never zero. Inference is about *when it's worth
spending* and *keeping PR/release state warm between spends*.

## Shared principles

- **Upstream, not fork.** PR refs live on the repo where PRs are opened. Our
  fleet clones have `origin` = upstream, so `origin` works. (A personal fork
  returns zero pull refs — verified.)
- **The store is our "last seen" state.** Each PR bug already holds its number
  and `HeadCommit`; each release its tag. Diff ls-remote against the store —
  no extra snapshot file needed unless a phase says otherwise.
- **Zero-quota promotion.** A free signal that says "something changed" promotes
  a repo to hot in the tier system, so it gets an API sync this cycle without
  spending a point to *discover* it was worth it.
- **Idempotent best-effort.** Inferred ops carry a `git-infer` metadata marker;
  the authoritative API import later adds the correct op. Both set the same
  state → idempotent (the pattern `git_infer.go` already uses).

---

## 1. PR refs via `ls-remote 'refs/pull/*/head'` ⭐

**Signal.** Every PR (open + historical) as `<head-sha> refs/pull/<N>/head`.
Verified: 1036 refs from `git-bug/git-bug` for zero quota.

**Mechanism.** `git ls-remote origin 'refs/pull/*/head'`, parse `(N, sha)`.

**Diff vs store:**

- **New PR** → `max(N)` from ls-remote `>` highest PR number in our store →
  PR(s) opened since last sync. Catches **fork PRs**, which branch-commit
  recency misses entirely.
- **PR head moved** → for each open PR in the store, ls-remote head SHA `≠`
  stored `HeadCommit` → new commits / force-push.

**Produces.** A boolean "PR activity since our state" per repo → promote tier to
hot and mark due. (We know *that* it changed, not the commit date; treat as
"now" for promotion. Title/body/author still need the API — but now we only
spend that point on a repo we *know* has news.)

**Integration.** New `pullRefActivity(ctx, repo, repoPath) bool` in the local
pass of `SelectActiveRepos` (`git_activity.go`), feeding tier promotion.

**State source.** Store. Needs the PR **number** per bug — verify the metadata
key (`github-url` `/pull/N`, or a `github-id`). *Open step.*

**Confidence.** High — refs are authoritative.

**Caveats / security.** One extra git round-trip per repo per cycle; large repos
= ~1k-line ref list (one streamed call, cheap to parse). Query `…/head` only,
not `…/merge`. Validate `N` parses as a non-negative int — drop malformed refs.

**Tests.** Parse fixture ls-remote output → `(N, sha)` map; new-PR and
head-change detection against a synthetic store snapshot.

**Effort.** ~40 lines + parse test.

---

## 2. Tags → releases

**Signal.** `git ls-remote --tags origin` → `refs/tags/<tag>` and peeled
`^{}` → commit. New tag = new release. Verified (`v0.9.0`, peeled commit).

**Mechanism.** Parse tag list; SemVer-order; diff against known releases.

**Produces.** Release detection without the releases API (which today walks all
pages every sync — no `since` filter). Feeds `entities/release/`.

**Integration.** Hook in the release sync path; gate the releases API call on
"are there tags we haven't imported?".

**State source.** Release entities store (in flight). *Depends on release
feature shape.*

**Confidence.** High for existence; tag message/date for annotated tags only
(lightweight tags have no tagger date — fall back to the commit's date).

**Caveats.** Annotated vs lightweight tags differ. Pre-releases / non-SemVer
tags need a policy. Tag → GitHub Release is not 1:1 (a tag may have no Release
object); treat a tag as a *candidate*.

**Tests.** Parse fixture tag output (annotated + lightweight + peeled); SemVer
ordering; new-tag diff.

**Effort.** ~30 lines + parse test (logic), more to wire into release entities.

---

## 3. Sharper merged-PR identification

**Signal.** Default-branch history. Merge-commit subject
`Merge pull request #N from …`; squash subject `… (#N)`.

**Mechanism.** `git log origin/<default> --merges --format=…` and subject regex
for `(#N)` on the first-parent line.

**Produces.** Exact PR number + merge commit + committer + date for merges.
Upgrades `git_infer.go`, which today **cannot** identify squash/rebase merges
(no merge commit to find) — the `(#N)` subject does.

**Integration.** Extend `findMergeCommit` / the merged-vs-closed decision in
`git_infer.go`.

**State source.** git history + store (map PR number → bug).

**Confidence.** High for `Merge pull request #N`; medium for `(#N)` squash
(convention, not guaranteed). Keep the `git-infer` marker so the API corrects.

**Caveats.** Squash subject convention is GitHub's default but editable.
Validate `N` against an actually-open PR before acting.

**Tests.** Subject-parse table (merge / squash / rebase / no-marker); against a
temp repo with crafted merge commits.

**Effort.** ~30 lines + test.

---

## 4. Issue closure from `Closes/Fixes #N` trailers

**Signal.** Commits on the default branch with closing keywords
(`close[sd]?`, `fix(e[sd])?`, `resolve[sd]?` `#N`) → GitHub auto-closes issue N
on merge to the default branch.

**Mechanism.** `git log origin/<default>` since last import, scan messages.

**Produces.** Best-effort local close of issue N — partially fills the
issue-activity blind spot (closures, not comments).

**Integration.** New inference in `git_infer.go`, mirroring the PR-close path.

**State source.** git history + store (map issue number → bug).

**Confidence.** **Lower.** Keyword set, default-branch-only, GitHub's exact
closing semantics (only the configured keywords, only on default branch,
cross-repo refs excluded). Apply with the `git-infer` marker; API corrects.

**Caveats / security.** Don't reopen on `Revert`. Don't act on issues in other
repos (`owner/repo#N`). Validate `N` maps to an open issue we own.

**Tests.** Keyword regex table (positive + negative incl. `Refixes`, mid-word,
cross-repo); temp-repo integration.

**Effort.** ~40 lines + test. Ship behind the existing idempotent marker so a
wrong guess is self-correcting.

---

## 5. Finer tiering via commit velocity (nice-to-have)

**Signal.** Commits in the last *N* days across branches, or count of branches
advanced since last cycle.

**Mechanism.** `git log --since` / `for-each-ref` count.

**Produces.** Smooths the hot/warm/cold step function into graduated cadence if
we ever want it (e.g. hot repos with 50 commits/day polled more often than hot
repos with 2).

**Integration.** Extra input to `classifyTier` / the import period.

**Confidence.** N/A (it's a tuning knob, not a correctness claim).

**Caveats.** Don't over-fit. Only worth it if real fleet data shows the 3-tier
buckets are too coarse.

**Tests.** Velocity calc against a temp repo.

**Effort.** ~20 lines. Defer until 1–4 land and we have telemetry.

---

## Rollout order

| Phase | Item | Why | Status |
| ----- | ---- | --- | ------ |
| 1 | #1 pull-refs | top leverage; closes PR blind spot | ✅ done |
| 2 | #3 merged-PR | clusters w/ git_infer; high conf | ✅ done |
| 3 | #4 issue-close | clusters w/ git_infer; marker-gated | ✅ done |
| 4 | #2 tags→release | quick win; cuts releases API | ✅ done (lift) |
| 5 | #5 velocity | polish; needs telemetry first | ⏸ deferred |

### #2 resolution — lane (b), full lift

Chosen and shipped. The mediator holds neither the cache (`FindByRepoTag`) nor a
worktree path (`ls-remote`), and `GoGitRepo` exposes no path accessor — so a
clean in-mediator gate (a) was impossible without injecting both. Lane (b)
matches the codebase: `SyncProjects`/`SyncWorkflowMetrics` are already
webui-only, gated in `syncOneRepo`; releases now join them.

- Mediator gains a `releasesOnly` mode (`fillReleaseEvents` split out); the
  normal import does issues + PRs only.
- `SyncReleases` reuses `ImportAll` in that mode — no duplicated pipeline.
- Gate: `ShouldSyncReleases` = unknown tag exists **or** 24h backstop elapsed
  (the backstop catches release-body/asset edits the tag diff can't see).

**Behavioural change:** release import is now **webui-only**, consistent with
projects/metrics. `git-bug bridge pull` (CLI) no longer imports releases via
`ImportAll`. Intended for this webui-centric fork; flag if a CLI user needs
releases (would add a `SyncReleases` call to `bridge_pull.go`).

`#2` jumps the queue if the release feature needs it sooner. Number source
resolved: parse `N` from the `github-url` create-metadata (`…/pull/N`,
`…/issues/N`); `HeadCommit` and `Kind` are already on the excerpt.

## Decisions to confirm

- PR/issue **number** source in the store (metadata key) — blocks #1, #3, #4.
- Pull-ref scan cadence: every cycle for all repos (wake-up detector) vs
  tier-throttled. Lean **every cycle** — it's the thing that detects a cold
  repo reviving.
- Release-tag policy: pre-releases, non-SemVer tags, tag-without-Release.
