// Shared visual vocabulary.

export const syncStyle = {
  'in-sync': { label: 'In sync', dot: 'bg-emerald-400', chip: 'bg-emerald-400/10 text-emerald-300 ring-emerald-400/20' },
  behind: { label: 'Behind', dot: 'bg-amber-400', chip: 'bg-amber-400/10 text-amber-300 ring-amber-400/20' },
  deploying: { label: 'Deploying', dot: 'bg-sky-400 animate-pulse', chip: 'bg-sky-400/10 text-sky-300 ring-sky-400/20' },
  unknown: { label: 'Unconfirmed', dot: 'bg-zinc-500', chip: 'bg-zinc-400/10 text-zinc-300 ring-zinc-400/20' },
  down: { label: 'Down', dot: 'bg-rose-500', chip: 'bg-rose-500/10 text-rose-300 ring-rose-500/25' },
};

export const runStyle = (run) => {
  if (!run) return { label: 'No runs', chip: 'bg-zinc-400/10 text-zinc-400 ring-zinc-400/20', dot: 'bg-zinc-500' };
  if (run.status !== 'completed')
    return { label: run.status === 'queued' || run.status === 'waiting' ? 'Queued' : 'Running', chip: 'bg-sky-400/10 text-sky-300 ring-sky-400/20', dot: 'bg-sky-400 animate-pulse' };
  switch (run.conclusion) {
    case 'success':
      return { label: 'Succeeded', chip: 'bg-emerald-400/10 text-emerald-300 ring-emerald-400/20', dot: 'bg-emerald-400' };
    case 'neutral':
      return { label: 'Unverified', chip: 'bg-zinc-400/10 text-zinc-300 ring-zinc-400/20', dot: 'bg-zinc-400' };
    case 'cancelled':
    case 'skipped':
      return { label: run.conclusion === 'cancelled' ? 'Cancelled' : 'Skipped', chip: 'bg-zinc-400/10 text-zinc-300 ring-zinc-400/20', dot: 'bg-zinc-400' };
    default:
      return { label: 'Failed', chip: 'bg-rose-500/10 text-rose-300 ring-rose-500/25', dot: 'bg-rose-500' };
  }
};

export const deliveryInfo = {
  git: { label: 'Git + CI', hint: 'Commits to the repo; CI validates, deploys and rolls back on failure.' },
  configmap: { label: 'ConfigMap', hint: 'Updates the ConfigMap; the app waits for every pod to reload and rolls back if one fails.' },
  local: { label: 'Local files', hint: 'Writes the files on this host; the app waits for the reload and rolls back if it fails.' },
};

export const logLevels = [
  { value: 'off', label: 'Off', hint: 'No query logging (errors plugin still logs failures)' },
  { value: 'error', label: 'Errors', hint: 'log { class error }: SERVFAIL, REFUSED, ...' },
  { value: 'denial', label: 'Errors + NXDOMAIN', hint: 'log { class denial error }' },
  { value: 'all', label: 'All queries', hint: 'log: every query (verbose)' },
];

export const rcodeColor = (rc) =>
  rc === 'NOERROR' ? 'text-emerald-300' : rc === 'NXDOMAIN' ? 'text-amber-300' : rc === 'SERVFAIL' || rc === 'REFUSED' ? 'text-rose-300' : 'text-zinc-300';
