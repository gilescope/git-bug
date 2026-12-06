import Chip from '@mui/material/Chip';
import TextField from '@mui/material/TextField';
import makeStyles from '@mui/styles/makeStyles';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useParams } from 'react-router';

// ReleasesPage lists releases mirrored locally by the GitHub bridge.
// Each row shows the tag, short repo, publish date, asset count and a
// body preview. Click to expand: the full markdown body and a table of
// download links (pointing back to upstream — we don't mirror binaries
// in v1).

type ListEntry = {
  id: string;
  repoUrl: string;
  repoShort: string;
  tag: string;
  name?: string;
  url?: string;
  target?: string;
  bodyPreview?: string;
  publishedAt?: string;
  isDraft?: boolean;
  isPrerelease?: boolean;
  assetCount: number;
};

type Asset = {
  name: string;
  contentType?: string;
  size?: number;
  downloadUrl: string;
  downloadCount?: number;
  createdAt?: string;
  updatedAt?: string;
};

type Detail = {
  id: string;
  repoUrl: string;
  repoShort: string;
  tag: string;
  name?: string;
  body?: string;
  url?: string;
  target?: string;
  publishedAt?: string;
  createdAt?: string;
  isDraft?: boolean;
  isPrerelease?: boolean;
  assets: Asset[];
};

type ListResponse = { releases: ListEntry[] };

const useStyles = makeStyles((theme) => ({
  main: {
    maxWidth: 1100,
    margin: 'auto',
    padding: theme.spacing(2),
  },
  toolbar: {
    display: 'flex',
    gap: theme.spacing(2),
    alignItems: 'center',
    marginBottom: theme.spacing(2),
    flexWrap: 'wrap',
  },
  empty: {
    color: theme.palette.text.secondary,
    padding: theme.spacing(4),
    textAlign: 'center',
  },
  error: {
    color: theme.palette.error.main,
    padding: theme.spacing(2),
  },
  row: {
    border: `1px solid ${theme.palette.divider}`,
    borderRadius: 6,
    marginBottom: theme.spacing(1.5),
    background: theme.palette.background.paper,
    overflow: 'hidden',
  },
  rowHead: {
    padding: theme.spacing(1.5),
    cursor: 'pointer',
    display: 'flex',
    alignItems: 'baseline',
    gap: theme.spacing(2),
    flexWrap: 'wrap',
    '&:hover': { background: theme.palette.action.hover },
  },
  repo: {
    color: theme.palette.text.secondary,
    fontSize: '0.85rem',
  },
  tag: {
    fontFamily: 'JuliaMono, monospace',
    fontWeight: 600,
    fontSize: '1rem',
  },
  name: {
    color: theme.palette.text.primary,
    fontSize: '0.95rem',
  },
  meta: {
    marginLeft: 'auto',
    color: theme.palette.text.secondary,
    fontSize: '0.85rem',
    display: 'flex',
    gap: theme.spacing(1.5),
    alignItems: 'center',
  },
  preview: {
    padding: theme.spacing(0, 1.5, 1.5),
    color: theme.palette.text.secondary,
    fontSize: '0.85rem',
    whiteSpace: 'pre-wrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
  },
  detail: {
    borderTop: `1px solid ${theme.palette.divider}`,
    padding: theme.spacing(2),
    background: theme.palette.background.default,
  },
  body: {
    whiteSpace: 'pre-wrap',
    fontFamily: 'inherit',
    background: theme.palette.background.paper,
    border: `1px solid ${theme.palette.divider}`,
    borderRadius: 4,
    padding: theme.spacing(1.5),
    margin: 0,
    maxHeight: 600,
    overflow: 'auto',
    fontSize: '0.9rem',
  },
  assetsTable: {
    width: '100%',
    borderCollapse: 'collapse',
    marginTop: theme.spacing(2),
    fontSize: '0.85rem',
    '& th, & td': {
      textAlign: 'left',
      padding: theme.spacing(0.75, 1),
      borderBottom: `1px solid ${theme.palette.divider}`,
    },
    '& th': { color: theme.palette.text.secondary, fontWeight: 500 },
    '& a': { color: theme.palette.primary.main, wordBreak: 'break-all' },
  },
  linkUpstream: {
    color: theme.palette.primary.main,
    fontSize: '0.85rem',
  },
}));

function fmtBytes(n?: number): string {
  if (n == null || n <= 0) return '';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v >= 100 || i === 0 ? 0 : 1)} ${units[i]}`;
}

function fmtDate(s?: string): string {
  if (!s) return '';
  // Trust the server's RFC3339; just trim the TZ suffix for compactness.
  return s.replace(/T/, ' ').replace(/:\d\d(Z|[+-]\d\d:?\d\d)$/, '');
}

export default function ReleasesPage() {
  const { repoName } = useParams<{ repoName: string }>();
  const repo = repoName ?? '';
  const classes = useStyles();

  const [entries, setEntries] = useState<ListEntry[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [match, setMatch] = useState('');
  const [expanded, setExpanded] = useState<string | null>(null);
  const [details, setDetails] = useState<Record<string, Detail>>({});
  const [detailErr, setDetailErr] = useState<Record<string, string>>({});

  useEffect(() => {
    let cancelled = false;
    setError(null);
    setEntries(null);
    fetch(`/releases/${encodeURIComponent(repo)}`)
      .then(async (r) => {
        if (!r.ok) throw new Error(await r.text());
        return r.json() as Promise<ListResponse>;
      })
      .then((j) => {
        if (!cancelled) setEntries(j.releases ?? []);
      })
      .catch((e: Error) => {
        if (!cancelled) setError(e.message || 'request failed');
      });
    return () => {
      cancelled = true;
    };
  }, [repo]);

  const filtered = useMemo(() => {
    if (!entries) return [];
    const q = match.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter(
      (e) =>
        e.tag.toLowerCase().includes(q) ||
        (e.name ?? '').toLowerCase().includes(q) ||
        e.repoShort.toLowerCase().includes(q),
    );
  }, [entries, match]);

  const toggle = useCallback(
    (id: string) => {
      const next = expanded === id ? null : id;
      setExpanded(next);
      if (next && !details[next]) {
        fetch(
          `/releases/${encodeURIComponent(repo)}?id=${encodeURIComponent(next)}`,
        )
          .then(async (r) => {
            if (!r.ok) throw new Error(await r.text());
            return r.json() as Promise<Detail>;
          })
          .then((d) => setDetails((prev) => ({ ...prev, [next]: d })))
          .catch((e: Error) =>
            setDetailErr((prev) => ({
              ...prev,
              [next]: e.message || 'request failed',
            })),
          );
      }
    },
    [expanded, details, repo],
  );

  if (error) return <div className={classes.error}>⚠ {error}</div>;
  if (!entries) return <div className={classes.empty}>Loading releases…</div>;

  return (
    <main className={classes.main}>
      <div className={classes.toolbar}>
        <TextField
          size="small"
          label="Filter by tag, name, or repo"
          value={match}
          onChange={(e) => setMatch(e.target.value)}
          style={{ minWidth: 320 }}
        />
        <span className={classes.repo}>
          {filtered.length} release{filtered.length === 1 ? '' : 's'}
        </span>
      </div>

      {filtered.length === 0 && (
        <div className={classes.empty}>
          No releases mirrored yet. Configure a GitHub bridge and run{' '}
          <code>git bug bridge pull</code>.
        </div>
      )}

      {filtered.map((r) => {
        const isOpen = expanded === r.id;
        const detail = details[r.id];
        const dErr = detailErr[r.id];
        return (
          <div key={r.id} className={classes.row}>
            <div
              className={classes.rowHead}
              onClick={() => toggle(r.id)}
              role="button"
              tabIndex={0}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  toggle(r.id);
                }
              }}
            >
              <span className={classes.repo}>{r.repoShort}</span>
              <span className={classes.tag}>{r.tag}</span>
              {r.name && r.name !== r.tag && (
                <span className={classes.name}>{r.name}</span>
              )}
              <span className={classes.meta}>
                {r.isDraft && <Chip size="small" label="draft" />}
                {r.isPrerelease && <Chip size="small" label="pre" />}
                <span>
                  {r.assetCount} asset{r.assetCount === 1 ? '' : 's'}
                </span>
                {r.publishedAt && <span>{fmtDate(r.publishedAt)}</span>}
              </span>
            </div>
            {r.bodyPreview && !isOpen && (
              <div className={classes.preview}>{r.bodyPreview}…</div>
            )}
            {isOpen && (
              <div className={classes.detail}>
                {dErr && <div className={classes.error}>⚠ {dErr}</div>}
                {!detail && !dErr && <div>Loading…</div>}
                {detail && (
                  <>
                    {detail.url && (
                      <div style={{ marginBottom: 8 }}>
                        <a
                          className={classes.linkUpstream}
                          href={detail.url}
                          target="_blank"
                          rel="noreferrer noopener"
                        >
                          ↗ on github.com
                        </a>
                        {detail.target && (
                          <span className={classes.repo}>
                            {'  target '}
                            <code>{detail.target.slice(0, 12)}</code>
                          </span>
                        )}
                      </div>
                    )}
                    {detail.body && (
                      <pre className={classes.body}>{detail.body}</pre>
                    )}
                    {detail.assets.length > 0 && (
                      <table className={classes.assetsTable}>
                        <thead>
                          <tr>
                            <th>asset</th>
                            <th>type</th>
                            <th>size</th>
                            <th>downloads</th>
                          </tr>
                        </thead>
                        <tbody>
                          {detail.assets.map((a) => (
                            <tr key={a.name}>
                              <td>
                                <a
                                  href={a.downloadUrl}
                                  target="_blank"
                                  rel="noreferrer noopener"
                                  download={a.name}
                                >
                                  {a.name}
                                </a>
                              </td>
                              <td>{a.contentType ?? ''}</td>
                              <td>{fmtBytes(a.size)}</td>
                              <td>{a.downloadCount ?? 0}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    )}
                    {detail.assets.length === 0 && (
                      <div className={classes.empty}>No assets.</div>
                    )}
                  </>
                )}
              </div>
            )}
          </div>
        );
      })}
    </main>
  );
}
