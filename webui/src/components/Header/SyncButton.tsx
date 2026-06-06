import { useApolloClient } from '@apollo/client';
import SyncIcon from '@mui/icons-material/Sync';
import { Button, CircularProgress, Tooltip } from '@mui/material';
import { alpha } from '@mui/material/styles';
import makeStyles from '@mui/styles/makeStyles';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useLocation } from 'react-router';

interface SyncStatus {
  // running is true if anything is syncing (bulk or any ad-hoc single-repo).
  running: boolean;
  // bulkRunning is true only for the all-repos run. The UI uses this to
  // gate the "Sync all" button without blocking "Sync this".
  bulkRunning: boolean;
  startedAt?: string;
  finishedAt?: string;
  // Union of repos currently being synced (bulk + ad-hoc).
  active: string[];
  done: number;
  total: number;
  importedBugs: number;
  importedIdentities: number;
  // Breakdown of the last bulk run.
  initialSyncs: number;
  catchupSyncs: number;
  noBridgeRepos: number;
  errors?: Record<string, string>;
  // Most recent GitHub GraphQL rate-limit snapshot, if we've ever observed
  // one during this server's lifetime. Absent on a freshly-started backend.
  rateLimit?: { remaining: number; limit: number; resetAt?: string };
}

const useStyles = makeStyles((theme) => ({
  button: {
    color: theme.palette.primary.contrastText,
    textTransform: 'none',
    marginLeft: theme.spacing(1),
    minWidth: 110,
    '&:hover': { backgroundColor: alpha(theme.palette.common.white, 0.1) },
    '&.Mui-disabled': { color: alpha(theme.palette.primary.contrastText, 0.55) },
  },
  thisButton: {
    border: `1px solid ${alpha(theme.palette.primary.contrastText, 0.4)}`,
    '&.Mui-disabled': { borderColor: alpha(theme.palette.primary.contrastText, 0.25) },
  },
  errorButton: {
    backgroundColor: alpha(theme.palette.warning.main, 0.55),
    '&:hover': { backgroundColor: alpha(theme.palette.warning.main, 0.75) },
  },
}));

// Header sits above the :repoName route — useParams() is empty here, but
// useLocation() works and re-renders on every navigation. Extract the repo
// name from /r/<urlencoded-name>/... ourselves.
function repoNameFromPath(pathname: string): string | null {
  const m = pathname.match(/^\/r\/([^/]+)/);
  if (!m) return null;
  try {
    return decodeURIComponent(m[1]);
  } catch {
    return null;
  }
}

/** SyncButton polls GET /sync every second and resets the Apollo cache when
 *  a run completes (so auto-synced data appears without a hard refresh).
 *
 *  Only "Sync this" is exposed — bulk sync runs automatically every 15 min.
 *  "Sync this" is shown only on /r/<repo>/* pages and lets the user force
 *  an immediate catchup for the repo they're looking at. */
export default function SyncButton() {
  const classes = useStyles();
  const apollo = useApolloClient();
  const location = useLocation();
  const [status, setStatus] = useState<SyncStatus | null>(null);
  const wasRunning = useRef(false);

  const fetchStatus = useCallback(async () => {
    try {
      const r = await fetch('/sync', { method: 'GET' });
      if (!r.ok) return;
      const s = (await r.json()) as SyncStatus;
      setStatus(s);
      if (wasRunning.current && !s.running) {
        apollo.resetStore().catch(() => {});
      }
      wasRunning.current = s.running;
    } catch {
      // transient network hiccup — next tick will retry.
    }
  }, [apollo]);

  useEffect(() => {
    fetchStatus();
    const id = setInterval(fetchStatus, 1000);
    return () => clearInterval(id);
  }, [fetchStatus]);

  const kickRepo = async (repo: string) => {
    const r = await fetch(`/sync?repo=${encodeURIComponent(repo)}`, { method: 'POST' });
    if (r.status === 409) return;
    if (!r.ok) return;
    const s = (await r.json()) as SyncStatus;
    setStatus(s);
    wasRunning.current = s.running;
  };

  const repoName = repoNameFromPath(location.pathname);
  if (!repoName) return null;

  const active = status?.active ?? [];
  const errors = status?.errors ?? {};
  const thisRepoActive = active.includes(repoName);
  const repoError = errors[repoName];
  const rl = status?.rateLimit;
  const budgetLine = rl
    ? `\nGitHub quota: ${rl.remaining}/${rl.limit}${
        rl.resetAt && rl.remaining < rl.limit * 0.2
          ? ` — resets ${new Date(rl.resetAt).toLocaleTimeString()}`
          : ''
      }`
    : '';
  const tooltipBase = thisRepoActive
    ? `${repoName} is syncing…`
    : repoError
    ? `⚠ ${repoError}\n\nClick to retry`
    : status?.finishedAt && new Date(status.finishedAt).getTime() > 0
    ? `Last sync: ${new Date(status.finishedAt).toLocaleTimeString()}`
    : `Re-sync ${repoName} from its bridge`;

  return (
    <Tooltip title={tooltipBase + budgetLine}>
      <span>
        <Button
          className={`${classes.button} ${classes.thisButton} ${
            repoError ? classes.errorButton : ''
          }`}
          onClick={() => kickRepo(repoName)}
          disabled={thisRepoActive}
          startIcon={
            thisRepoActive ? (
              <CircularProgress size={16} thickness={5} sx={{ color: 'inherit' }} />
            ) : (
              <SyncIcon />
            )
          }
        >
          Sync this
        </Button>
      </span>
    </Tooltip>
  );
}
