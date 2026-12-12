<script>
  import { onMount } from 'svelte';
  import { session, loadMe } from './lib/state.svelte.js';
  import { route, navigate, match } from './lib/router.svelte.js';
  import TopBar from './components/TopBar.svelte';
  import Toasts from './components/Toasts.svelte';
  import Login from './pages/Login.svelte';
  import Dashboard from './pages/Dashboard.svelte';
  import Source from './pages/Source.svelte';
  import Instance from './pages/Instance.svelte';
  import Audit from './pages/Audit.svelte';
  import Users from './pages/Users.svelte';
  import Account from './pages/Account.svelte';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  onMount(loadMe);

  // client-side navigation for internal links
  function onclick(e) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = e.target.closest?.('a[href]');
    if (!a || a.target || a.hasAttribute('download') || a.hasAttribute('data-external')) return;
    const href = a.getAttribute('href');
    if (!href.startsWith('/') || href.startsWith('//') || href.startsWith('/api/')) return;
    e.preventDefault();
    navigate(href);
  }

  $effect(() => {
    if (session.loaded && !session.me && route.path !== '/login') {
      navigate('/login?next=' + encodeURIComponent(route.path + (route.query.toString() ? '?' + route.query : '')), { replace: true });
    }
    if (session.loaded && session.me && route.path === '/login') navigate('/', { replace: true });
  });

  let page = $derived.by(() => {
    const p = route.path;
    let m;
    if (p === '/login') return { c: Login };
    if (p === '/') return { c: Dashboard };
    if ((m = match('/sources/:id', p))) return { c: Source, props: m };
    if ((m = match('/instances/:id', p))) return { c: Instance, props: m };
    if (p === '/audit') return { c: Audit };
    if (p === '/users') return { c: Users };
    if (p === '/account') return { c: Account };
    return { c: null };
  });
</script>

<svelte:document {onclick} />

{#if !session.loaded}
  <div class="flex min-h-screen items-center justify-center"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else if route.path === '/login' || !session.me}
  <Login />
{:else}
  <TopBar />
  <main class="mx-auto max-w-[1400px] px-4 py-6 sm:px-6">
    {#if page.c}
      {#key route.path}
        <page.c {...page.props || {}} />
      {/key}
    {:else}
      <div class="py-24 text-center text-zinc-500">Page not found. <a class="text-emerald-300 hover:underline" href="/">Go to the dashboard</a></div>
    {/if}
  </main>
{/if}
<Toasts />
