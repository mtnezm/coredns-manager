// Minimal history-API router. Internal <a href="/..."> clicks are intercepted in App.svelte.

export const route = $state({ path: location.pathname, query: new URLSearchParams(location.search) });

export function navigate(to, { replace = false } = {}) {
  const url = new URL(to, location.origin);
  if (url.pathname + url.search === location.pathname + location.search) return;
  history[replace ? 'replaceState' : 'pushState']({}, '', url.pathname + url.search);
  route.path = url.pathname;
  route.query = url.searchParams;
  window.scrollTo({ top: 0 });
}

/** Set one query parameter without a new history entry. */
export function setQuery(key, value) {
  const q = new URLSearchParams(location.search);
  if (value === null || value === undefined || value === '') q.delete(key);
  else q.set(key, value);
  const s = q.toString();
  history.replaceState({}, '', location.pathname + (s ? '?' + s : ''));
  route.query = q;
}

addEventListener('popstate', () => {
  route.path = location.pathname;
  route.query = new URLSearchParams(location.search);
});

/** match('/sources/:id', '/sources/lan') -> { id: 'lan' } | null */
export function match(pattern, path) {
  const p = pattern.split('/').filter(Boolean);
  const s = path.split('/').filter(Boolean);
  if (p.length !== s.length) return null;
  const params = {};
  for (let i = 0; i < p.length; i++) {
    if (p[i].startsWith(':')) params[p[i].slice(1)] = decodeURIComponent(s[i]);
    else if (p[i] !== s[i]) return null;
  }
  return params;
}
