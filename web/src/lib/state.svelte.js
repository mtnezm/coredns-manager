import { navigate } from './router.svelte.js';

// ---- session

export const session = $state({ me: null, loaded: false, providers: null });

export class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

export async function api(path, { method = 'GET', body } = {}) {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: { 'X-CDM': '1', ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}) },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  let data = null;
  try {
    data = await res.json();
  } catch {}
  if (res.status === 401 && !path.startsWith('/api/auth/')) {
    session.me = null;
    navigate('/login?next=' + encodeURIComponent(location.pathname + location.search), { replace: true });
  }
  if (!res.ok) throw new ApiError(res.status, data?.error || res.statusText);
  return data;
}

export async function loadMe() {
  try {
    session.me = await api('/api/me');
  } catch {
    session.me = null;
  } finally {
    session.loaded = true;
  }
}

export const isEditing = () => !!session.me?.editing;
export const canEdit = () => !!session.me?.canEdit;
export const isAdmin = () => session.me?.user?.role === 'admin';

export async function setEditMode(on) {
  try {
    session.me = await api('/api/me/edit', { method: 'POST', body: { on } });
    toast(on ? 'Edit mode on: changes are allowed' : 'Back to read-only', on ? 'warn' : 'info');
  } catch (e) {
    toast(e.message, 'error');
  }
}

// ---- toasts

export const toasts = $state([]);
let toastId = 0;

export function toast(message, kind = 'info', ms = 4500) {
  const id = ++toastId;
  toasts.push({ id, message, kind });
  setTimeout(() => {
    const i = toasts.findIndex((t) => t.id === id);
    if (i >= 0) toasts.splice(i, 1);
  }, ms);
}

// ---- pending changes, per source: { base, ops: [{...op, label}] }

export const pending = $state({});

export function stage(sourceId, base, op, label) {
  const p = pending[sourceId];
  if (!p || p.base !== base) pending[sourceId] = { base, ops: [] };
  pending[sourceId].ops.push({ ...op, label });
}

export function unstage(sourceId, index) {
  pending[sourceId]?.ops.splice(index, 1);
  if (pending[sourceId]?.ops.length === 0) delete pending[sourceId];
}

export function clearPending(sourceId) {
  delete pending[sourceId];
}

// ---- overview (shared, refreshed by pages that show it)

export const overview = $state({ data: null, error: null, at: 0 });

export async function refreshOverview() {
  try {
    overview.data = await api('/api/overview');
    overview.error = null;
    overview.at = Date.now();
  } catch (e) {
    overview.error = e.message;
  }
}

// ---- formatting

export function ago(t) {
  if (!t) return '';
  const d = (Date.now() - new Date(t).getTime()) / 1000;
  if (d < 0) return 'just now';
  if (d < 60) return `${Math.floor(d)}s ago`;
  if (d < 3600) return `${Math.floor(d / 60)}m ago`;
  if (d < 86400) return `${Math.floor(d / 3600)}h ago`;
  return `${Math.floor(d / 86400)}d ago`;
}

export function fmtTime(t) {
  if (!t) return '';
  return new Date(t).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

export function fmtNum(n, digits = 1) {
  if (n === null || n === undefined || Number.isNaN(n)) return '–';
  if (n >= 1000) return (n / 1000).toFixed(1) + 'k';
  if (n >= 100) return n.toFixed(0);
  return n.toFixed(digits);
}

export const short = (rev) => (rev || '').slice(0, 8);
