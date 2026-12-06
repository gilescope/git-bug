import makeStyles from '@mui/styles/makeStyles';
import { useMemo, useState, useCallback, useEffect } from 'react';
import { useSearchParams, Link } from 'react-router';

import { useSearchAllQuery } from './SearchQuery.generated';

const useStyles = makeStyles((theme) => ({
  root: {
    display: 'flex',
    height: 'calc(100vh - 62px)',
    marginTop: -2,
    overflow: 'hidden',
  },
  // ── left panel ────────────────────────────────────────────────────────────
  leftWrap: {
    width: 420,
    minWidth: 280,
    flexShrink: 0,
    overflow: 'visible',
    display: 'flex',
    alignItems: 'stretch',
    paddingLeft: 22,
  },
  left: {
    flex: 1,
    display: 'flex',
    flexDirection: 'column',
    // left edge recedes, right edge (join) stays — opens like a book away-left
    transformOrigin: 'right center',
    transform: 'perspective(1100px) rotateY(22deg)',
    borderRight: `1px solid ${theme.palette.divider}`,
    overflow: 'hidden',
    background: theme.palette.background.paper,
    boxShadow: '-8px 0 48px rgba(0,0,0,0.5)',
  },
  leftHeader: {
    padding: theme.spacing(2, 2, 1),
    flexShrink: 0,
    borderBottom: `1px solid ${theme.palette.divider}`,
  },
  heading: {
    ...theme.typography.h6,
    margin: 0,
  },
  sub: {
    color: theme.palette.text.secondary,
    fontSize: '0.8rem',
    marginTop: theme.spacing(0.5),
  },
  leftScroll: {
    flex: 1,
    overflowY: 'auto',
  },
  repoBlock: {
    borderBottom: `1px solid ${theme.palette.divider}`,
    paddingBottom: theme.spacing(0.5),
  },
  repoHeader: {
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    padding: theme.spacing(1, 1.5, 0.25),
  },
  repoName: {
    fontWeight: 600,
    fontSize: '0.8rem',
    color: theme.palette.text.secondary,
    textDecoration: 'none',
    textTransform: 'uppercase',
    letterSpacing: '0.05em',
    '&:hover': { color: theme.palette.primary.main },
  },
  count: {
    color: theme.palette.text.disabled,
    fontSize: '0.75rem',
  },
  row: {
    padding: theme.spacing(0.75, 1.5),
    display: 'flex',
    alignItems: 'baseline',
    gap: theme.spacing(0.75),
    cursor: 'pointer',
    textDecoration: 'none',
    color: theme.palette.text.primary,
    borderLeft: '2px solid transparent',
    '&:hover': {
      background: theme.palette.action.hover,
      borderLeftColor: theme.palette.divider,
    },
  },
  rowSelected: {
    background: theme.palette.action.selected,
    borderLeft: `2px solid ${theme.palette.primary.main}`,
  },
  rowMeta: {
    color: theme.palette.text.secondary,
    fontSize: '0.78rem',
    marginLeft: 'auto',
    whiteSpace: 'nowrap',
  },
  kindBadge: {
    padding: '1px 5px',
    borderRadius: 6,
    fontSize: '0.65rem',
    textTransform: 'uppercase' as const,
    color: 'white',
    background: theme.palette.primary.main,
    flexShrink: 0,
  },
  ccEmoji: {
    flexShrink: 0,
    fontSize: '0.8rem',
    lineHeight: 1,
  },
  rowTitle: {
    fontSize: '0.88rem',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
    flex: 1,
  },
  empty: {
    color: theme.palette.text.secondary,
    padding: theme.spacing(3, 2),
    fontSize: '0.9rem',
  },
  // ── right panel ───────────────────────────────────────────────────────────
  rightWrap: {
    flex: 1,
    overflow: 'hidden',
    display: 'flex',
    alignItems: 'stretch',
    background: theme.palette.background.default,
  },
  rightPanel: {
    // oversized to compensate for perspective shrinkage at -180px Z:
    // apparent scale = 1100/(1100+180) ≈ 0.859, so 1/0.859 ≈ 116.4%
    width: '117%',
    flexShrink: 0,
    transformOrigin: 'left center',
    transform: 'perspective(1100px) translateZ(-180px)',
    overflow: 'hidden',
    display: 'flex',
    flexDirection: 'column',
    border: `1px solid ${theme.palette.divider}`,
    borderLeft: 'none',
    background: theme.palette.background.paper,
    boxShadow: '8px 0 48px rgba(0,0,0,0.5)',
  },
  iframe: {
    flex: 1,
    border: 'none',
    width: '100%',
  },
  noSelection: {
    flex: 1,
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    color: theme.palette.text.disabled,
    fontSize: '0.9rem',
    letterSpacing: '0.1em',
    textTransform: 'uppercase',
  },
  viewBar: {
    flexShrink: 0,
    display: 'flex',
    alignItems: 'center',
    gap: 4,
    padding: theme.spacing(0.4, 1),
    borderBottom: `1px solid ${theme.palette.divider}`,
    background: theme.palette.background.default,
  },
  viewTab: {
    padding: '2px 10px',
    borderRadius: 3,
    fontSize: '0.72rem',
    letterSpacing: '0.05em',
    fontFamily: 'inherit',
    border: `1px solid transparent`,
    color: theme.palette.text.disabled,
    background: 'transparent',
    transition: 'color 0.12s',
    '&:hover': { color: theme.palette.text.primary },
  },
  viewTabActive: {
    border: `1px solid ${theme.palette.primary.main}`,
    color: theme.palette.primary.main,
    background: 'rgba(0,170,255,0.07)',
  },
  prToolbar: {
    flexShrink: 0,
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(1),
    padding: theme.spacing(0.5, 1.5),
    borderBottom: `1px solid ${theme.palette.divider}`,
    background: theme.palette.background.paper,
  },
  approveBtn: {
    padding: '3px 10px',
    borderRadius: 4,
    fontSize: '0.78rem',
    fontFamily: 'inherit',
    cursor: 'pointer',
    border: `1px solid ${theme.palette.success.main}`,
    color: theme.palette.success.main,
    background: 'transparent',
    '&:hover': { background: 'rgba(109,255,140,0.12)' },
    '&:disabled': { opacity: 0.45, cursor: 'default' },
  },
  approveMsg: {
    fontSize: '0.78rem',
    marginLeft: theme.spacing(0.5),
  },
  resolveBlock: {
    flexShrink: 0,
    padding: theme.spacing(0.75, 1.5),
    borderBottom: `1px solid ${theme.palette.divider}`,
    background: theme.palette.background.default,
    fontSize: '0.72rem',
    color: theme.palette.text.secondary,
  },
  resolveCmd: {
    display: 'block',
    marginTop: theme.spacing(0.5),
    padding: theme.spacing(0.5, 1),
    background: '#030806',
    border: `1px solid rgba(109,255,140,0.2)`,
    color: '#6dff8c',
    fontFamily: "'JetBrains Mono', Consolas, monospace",
    fontSize: '0.7rem',
    cursor: 'text',
    userSelect: 'all' as const,
    overflowX: 'auto',
    whiteSpace: 'pre',
  },
}));

/** parseScope pulls repo:, org:, and is:archived tokens out of the raw query.
 *  Everything else is forwarded to the server. */
function parseScope(raw: string): {
  repos: string[];
  orgs: string[];
  archived: boolean | null; // null = no filter
  rest: string;
} {
  const repos: string[] = [];
  const orgs: string[] = [];
  let archived: boolean | null = null;
  const rest: string[] = [];
  const tokens = raw.match(/"[^"]*"|\S+/g) ?? [];
  for (const t of tokens) {
    const m = t.match(/^([!-]?)(\w+):(.+)$/);
    if (m && m[2] === 'repo') {
      repos.push(m[3].replace(/^"|"$/g, ''));
    } else if (m && m[2] === 'org') {
      orgs.push(m[3].replace(/^"|"$/g, ''));
    } else if (m && m[2] === 'is' && m[3] === 'archived') {
      archived = m[1] === '' ? true : false;
    } else {
      rest.push(t);
    }
  }
  return { repos, orgs, archived, rest: rest.join(' ') };
}

function matchScope(
  name: string,
  repos: string[],
  orgs: string[]
): boolean {
  if (repos.length === 0 && orgs.length === 0) return true;
  const lower = name.toLowerCase();
  const slash = lower.indexOf('/');
  const orgPart = slash >= 0 ? lower.slice(0, slash) : '';
  const basePart = slash >= 0 ? lower.slice(slash + 1) : lower;
  if (repos.some((r) => { const v = r.toLowerCase(); return v === lower || v === basePart; })) return true;
  if (orgs.some((o) => o.toLowerCase() === orgPart)) return true;
  return false;
}

const CC_EMOJI: Record<string, string> = {
  feat: '✨', feature: '✨',
  fix: '🐛', bugfix: '🐛',
  perf: '🚀',
  refactor: '♻️',
  test: '✅', tests: '✅',
  docs: '📝', doc: '📝',
  style: '💅',
  chore: '🔧',
  ci: '🤖',
  build: '🏗️',
  revert: '⏪',
  security: '🔒', sec: '🔒',
  deps: '📦', dep: '📦',
  release: '🎯',
  wip: '🚧',
};

/** Returns { emoji, rest } — emoji is '' when no conventional-commit prefix found. */
function parseCC(title: string): { emoji: string; rest: string } {
  const m = title.match(/^(\w+)(?:\([^)]*\))?!?:\s*(.*)/s);
  if (!m) return { emoji: '', rest: title };
  const emoji = CC_EMOJI[m[1].toLowerCase()] ?? '';
  return { emoji, rest: m[2] };
}

interface SelectedBug {
  repo: string;
  id: string;
  url: string;
  kind: string;
  originUrl: string;
}

export default function SearchPage() {
  const classes = useStyles();
  const [searchParams, setSearchParams] = useSearchParams();
  const raw = searchParams.get('q') ?? '';
  const [selected, setSelected] = useState<SelectedBug | null>(null);

  // Mirror mode: every selection navigates a named companion browser tab so
  // the search page and GitHub page can sit side-by-side. window.open with a
  // fixed name reuses the existing tab rather than opening a new one each time.
  const [mirrorMode, setMirrorModeState] = useState(
    () => localStorage.getItem('search.mirrorMode') === 'true'
  );
  const setMirrorMode = useCallback((on: boolean) => {
    localStorage.setItem('search.mirrorMode', String(on));
    setMirrorModeState(on);
  }, []);
  const openCompanion = useCallback((url: string) => {
    if (url) window.open(url, 'git-bug-github');
  }, []);

  const [approveState, setApproveState] = useState<'idle'|'pending'|'done'|'error'>('idle');
  const [approveMsg, setApproveMsg] = useState('');
  const [updateState, setUpdateState] = useState<'idle'|'pending'|'done'|'conflict'|'error'>('idle');
  const [updateMsg, setUpdateMsg] = useState('');
  const [resolveCmd, setResolveCmd] = useState('');

  const approve = useCallback(async () => {
    if (!selected?.originUrl) return;
    setApproveState('pending');
    try {
      const res = await fetch('/review', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ url: selected.originUrl, state: 'approve' }),
      });
      const json = await res.json();
      if (!res.ok) { setApproveState('error'); setApproveMsg(json.error ?? 'failed'); }
      else { setApproveState('done'); setApproveMsg(''); }
    } catch (e: unknown) {
      setApproveState('error');
      setApproveMsg(e instanceof Error ? e.message : String(e));
    }
  }, [selected]);

  const updateBranch = useCallback(async () => {
    if (!selected?.originUrl) return;
    setUpdateState('pending');
    setUpdateMsg('');
    try {
      const res = await fetch('/review/update', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ url: selected.originUrl }),
      });
      const json = await res.json();
      if (res.status === 409) {
        setUpdateState('conflict');
        setUpdateMsg('Merge conflicts — resolve locally');
      } else if (!res.ok) {
        setUpdateState('error');
        setUpdateMsg(json.error ?? 'failed');
      } else {
        setUpdateState('done');
        setUpdateMsg('');
      }
    } catch (e: unknown) {
      setUpdateState('error');
      setUpdateMsg(e instanceof Error ? e.message : String(e));
    }
  }, [selected]);

  const fetchResolveCmd = useCallback(async () => {
    if (!selected?.originUrl) return;
    try {
      const res = await fetch('/review/resolve-hint', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ url: selected.originUrl }),
      });
      const json = await res.json();
      setResolveCmd(json.command ?? '');
    } catch { /* ignore */ }
  }, [selected]);

  const scope = useMemo(() => parseScope(raw), [raw]);

  const { data, loading, error } = useSearchAllQuery({
    variables: { query: scope.rest || 'status:open status:draft' },
    fetchPolicy: 'cache-and-network',
  });

  const nodes = data?.repositories.nodes ?? [];
  const matched = nodes
    .filter((r) => r.name && r.name !== '__default')
    .filter((r) => matchScope(r.name!, scope.repos, scope.orgs))
    .filter((r) => scope.archived === null || r.archived === scope.archived)
    .filter((r) => r.allBugs.totalCount > 0)
    .sort((a, b) => b.allBugs.totalCount - a.allBugs.totalCount);

  const totalHits = matched.reduce((s, r) => s + r.allBugs.totalCount, 0);
  const totalRepos = matched.length;

  const serverQuery = scope.rest || 'status:open status:draft';

  // Restore selection from URL params once data arrives.
  const selectedId = searchParams.get('id');
  const selectedRepo = searchParams.get('repo');
  useEffect(() => {
    if (!selectedId || !selectedRepo || selected) return;
    for (const repo of matched) {
      if (repo.name !== selectedRepo) continue;
      for (const bug of repo.allBugs.nodes) {
        if (bug.id === selectedId) {
          setSelected({
            repo: repo.name!,
            id: bug.id,
            url: `/r/${encodeURIComponent(repo.name!)}/bug/${bug.id}`,
            kind: bug.kind,
            originUrl: bug.originUrl ?? '',
          });
          return;
        }
      }
    }
  }, [matched, selectedId, selectedRepo, selected]);

  const selectBug = useCallback((repoName: string, bugId: string, bugKind: string, bugOriginUrl: string) => {
    const bugUrl = `/r/${encodeURIComponent(repoName)}/bug/${bugId}`;
    setSelected({ repo: repoName, id: bugId, url: bugUrl, kind: bugKind, originUrl: bugOriginUrl });
    setApproveState('idle'); setApproveMsg('');
    setUpdateState('idle'); setUpdateMsg(''); setResolveCmd('');
    setSearchParams((prev) => {
      const next = new URLSearchParams(prev);
      next.set('id', bugId);
      next.set('repo', repoName);
      return next;
    }, { replace: true });
    if (mirrorMode && bugOriginUrl) openCompanion(bugOriginUrl);
  }, [setSearchParams, mirrorMode, openCompanion]);

  return (
    <div className={classes.root}>
      {/* ── LEFT: results list (tilted rightward) ── */}
      <div className={classes.leftWrap}>
      <div className={classes.left}>
        <div className={classes.leftHeader}>
          <div className={classes.heading}>Search</div>
          <div className={classes.sub}>
            <code>{raw || '(no query)'}</code>
            {' '}—{' '}
            {loading && !data ? 'loading…' : `${totalHits} result${totalHits === 1 ? '' : 's'} across ${totalRepos} repo${totalRepos === 1 ? '' : 's'}`}
          </div>
        </div>

        <div className={classes.leftScroll}>
          {error && (
            <div className={classes.empty}>Error: {error.message}</div>
          )}

          {!error && !loading && matched.length === 0 && (
            <div className={classes.empty}>No matches.</div>
          )}

          {matched.map((repo) => (
            <section key={repo.name} className={classes.repoBlock}>
              <div className={classes.repoHeader}>
                <Link
                  to={`/r/${encodeURIComponent(repo.name!)}/?q=${encodeURIComponent(serverQuery)}`}
                  className={classes.repoName}
                >
                  {repo.name}
                </Link>
                <span className={classes.count}>
                  {repo.allBugs.totalCount}
                </span>
                {repo.allBugs.totalCount > repo.allBugs.nodes.length && (
                  <Link
                    to={`/r/${encodeURIComponent(repo.name!)}/?q=${encodeURIComponent(serverQuery)}`}
                    className={classes.count}
                  >
                    (all →)
                  </Link>
                )}
              </div>
              {repo.allBugs.nodes.map((bug) => {
                const bugUrl = `/r/${encodeURIComponent(repo.name!)}/bug/${bug.id}`;
                const isSelected = selected?.id === bug.id && selected?.repo === repo.name;
                const { emoji, rest } = parseCC(bug.title);
                return (
                  <a
                    key={bug.id}
                    href={bugUrl}
                    className={`${classes.row}${isSelected ? ` ${classes.rowSelected}` : ''}`}
                    onClick={(e) => {
                      e.preventDefault();
                      selectBug(repo.name!, bug.id, bug.kind, bug.originUrl ?? '');
                    }}
                  >
                    <span className={classes.kindBadge}>{bug.kind}</span>
                    {emoji && <span className={classes.ccEmoji}>{emoji}</span>}
                    <span className={classes.rowTitle}>{rest}</span>
                  </a>
                );
              })}
            </section>
          ))}
        </div>
      </div>
      </div>

      {/* ── RIGHT: 3D detail panel ── */}
      <div className={classes.rightWrap}>
        <div className={classes.rightPanel}>
          {selected ? (
            <>
              {/* ── panel header ── */}
              <div className={classes.viewBar}>
                <span className={`${classes.viewTab} ${classes.viewTabActive}`}>▣ Details</span>
                {selected.originUrl && (
                  <a
                    href={selected.originUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className={classes.viewTab}
                    style={{ textDecoration: 'none' }}
                    onClick={(e) => { e.preventDefault(); openCompanion(selected.originUrl); }}
                  >
                    ⎆ GitHub ↗
                  </a>
                )}
                {selected.originUrl && (
                  <button
                    className={`${classes.viewTab}${mirrorMode ? ` ${classes.viewTabActive}` : ''}`}
                    title={mirrorMode ? 'Mirror mode on — selections drive the companion tab' : 'Enable mirror mode'}
                    onClick={() => setMirrorMode(!mirrorMode)}
                    style={{ cursor: 'pointer', marginLeft: 'auto' }}
                  >
                    ⇄ mirror
                  </button>
                )}
              </div>
              {selected.kind === 'PR' && selected.originUrl && (
                <div className={classes.prToolbar}>
                  <button
                    className={classes.approveBtn}
                    onClick={approve}
                    disabled={approveState === 'pending' || approveState === 'done'}
                  >
                    {approveState === 'pending' ? '…' : approveState === 'done' ? '✓ Approved' : '✓ Approve'}
                  </button>
                  {approveMsg && (
                    <span className={classes.approveMsg} style={{ color: '#ff3d3d' }}>
                      {approveMsg}
                    </span>
                  )}
                  <button
                    className={classes.approveBtn}
                    onClick={updateBranch}
                    disabled={updateState === 'pending' || updateState === 'done'}
                    style={{ borderColor: updateState === 'conflict' || updateState === 'error' ? '#ff3d3d' : undefined,
                             color: updateState === 'conflict' || updateState === 'error' ? '#ff3d3d' : undefined }}
                  >
                    {updateState === 'pending' ? '…' : updateState === 'done' ? '✓ Updated' : '⇣ Update branch'}
                  </button>
                  {updateMsg && (
                    <span className={classes.approveMsg} style={{ color: '#ff3d3d' }}>
                      {updateMsg}
                    </span>
                  )}
                  {updateState === 'conflict' && !resolveCmd && (
                    <button className={classes.approveBtn} onClick={fetchResolveCmd}
                      style={{ borderColor: '#ffb04a', color: '#ffb04a' }}>
                      Resolve with Claude ▸
                    </button>
                  )}
                </div>
              )}
              {resolveCmd && (
                <div className={classes.resolveBlock}>
                  Run in terminal — review the diff, then push:
                  <code className={classes.resolveCmd}>{resolveCmd}</code>
                </div>
              )}
              <iframe
                key={selected.id}
                src={selected.url}
                className={classes.iframe}
                title="bug detail"
              />
            </>
          ) : (
            <div className={classes.noSelection}>
              ▸ select an item
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
