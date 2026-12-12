<script>
  import { session, api, isAdmin, canEdit, toast } from '../lib/state.svelte.js';
  import { route, navigate } from '../lib/router.svelte.js';
  import ModeToggle from './ModeToggle.svelte';
  import CommandPalette from './CommandPalette.svelte';
  import Search from '@lucide/svelte/icons/search';
  import LogOut from '@lucide/svelte/icons/log-out';
  import User from '@lucide/svelte/icons/user';

  let palette = $state(false);
  let menu = $state(false);

  const links = $derived([
    { to: '/', label: 'Dashboard', active: route.path === '/' || route.path.startsWith('/sources') || route.path.startsWith('/instances') },
    ...(canEdit() ? [{ to: '/audit', label: 'Audit', active: route.path === '/audit' }] : []),
    ...(isAdmin() ? [{ to: '/users', label: 'Users', active: route.path === '/users' }] : []),
  ]);

  async function logout() {
    try {
      await api('/api/auth/logout', { method: 'POST' });
    } catch {}
    session.me = null;
    navigate('/login');
    toast('Signed out');
  }
</script>

<header class="sticky top-0 z-40 border-b border-white/[0.06] bg-zinc-950/70 backdrop-blur-xl">
  {#if session.me?.editing}
    <div class="h-0.5 bg-gradient-to-r from-amber-500 via-amber-300 to-amber-500"></div>
  {/if}
  <div class="mx-auto flex h-14 max-w-[1400px] items-center gap-4 px-4 sm:px-6">
    <a href="/" class="flex items-center gap-2.5">
      <img src="/favicon.svg" alt="" class="h-7 w-7" />
      <span class="hidden font-semibold tracking-tight text-zinc-50 sm:block">CoreDNS <span class="text-zinc-400">Manager</span></span>
    </a>
    <nav class="ml-2 flex items-center gap-0.5">
      {#each links as l}
        <a href={l.to} class="rounded-md px-2.5 py-1.5 text-sm transition {l.active ? 'bg-white/[0.07] text-zinc-50' : 'text-zinc-400 hover:text-zinc-100'}">{l.label}</a>
      {/each}
    </nav>
    <button
      class="ml-auto hidden w-72 items-center gap-2 whitespace-nowrap rounded-lg border border-white/10 bg-white/[0.03] px-3 py-1.5 text-sm text-zinc-500 transition hover:border-white/20 md:flex"
      onclick={() => (palette = true)}
    >
      <Search size={14} /> Search hosts, configs…
      <span class="kbd ml-auto">Ctrl K</span>
    </button>
    <button class="btn-ghost ml-auto p-2 md:hidden" onclick={() => (palette = true)} aria-label="Search"><Search size={16} /></button>
    <ModeToggle />
    <div class="relative">
      <button class="flex h-8 w-8 items-center justify-center rounded-full bg-gradient-to-br from-emerald-400/80 to-sky-500/80 text-xs font-semibold text-zinc-950" onclick={() => (menu = !menu)} aria-label="Account">
        {(session.me?.user?.display || session.me?.user?.username || '?').slice(0, 1).toUpperCase()}
      </button>
      {#if menu}
        <button class="fixed inset-0 z-40 cursor-default" aria-label="Close menu" onclick={() => (menu = false)}></button>
        <div class="card absolute right-0 z-50 mt-2 w-60 animate-slide-up border-white/10 bg-zinc-900/95 p-1.5 text-sm">
          <div class="px-3 py-2">
            <div class="font-medium text-zinc-100">{session.me?.user?.display || session.me?.user?.username}</div>
            <div class="text-xs text-zinc-500">{session.me?.user?.username} · {session.me?.user?.role} · {session.me?.user?.provider === 'oidc' ? 'SSO' : 'local'}</div>
          </div>
          <div class="my-1 h-px bg-white/[0.06]"></div>
          <a href="/account" class="flex items-center gap-2 rounded-md px-3 py-2 text-zinc-300 hover:bg-white/[0.06]" onclick={() => (menu = false)}><User size={14} /> Account</a>
          <button class="flex w-full items-center gap-2 rounded-md px-3 py-2 text-zinc-300 hover:bg-white/[0.06]" onclick={logout}><LogOut size={14} /> Sign out</button>
        </div>
      {/if}
    </div>
  </div>
</header>

<CommandPalette bind:open={palette} />
