<script>
  import { api, loadMe, session } from '../lib/state.svelte.js';
  import { navigate, route } from '../lib/router.svelte.js';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let providers = $state(null);
  let username = $state('');
  let password = $state('');
  let busy = $state(false);
  // the server redirects with fixed codes; never display text taken from the URL
  const errorCodes = {
    sso_failed: 'Single sign-on failed. Try again, or ask an administrator to check the server log.',
    sso_no_role: 'Your account is not in any group allowed to use this app.',
  };
  let error = $state(errorCodes[route.query.get('error')] || (route.query.get('error') ? errorCodes.sso_failed : ''));

  $effect(() => {
    api('/api/auth/providers').then((p) => (providers = p)).catch((e) => (error = e.message));
  });

  async function submit(e) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      await api('/api/auth/login', { method: 'POST', body: { username, password } });
      await loadMe();
      const next = route.query.get('next');
      navigate(next && next.startsWith('/') && !next.startsWith('//') ? next : '/', { replace: true });
    } catch (err) {
      error = err.message;
    } finally {
      busy = false;
    }
  }
</script>

<div class="flex min-h-screen items-center justify-center p-4">
  <div class="w-full max-w-sm animate-slide-up">
    <div class="mb-8 flex flex-col items-center text-center">
      <img src="/favicon.svg" alt="" class="mb-4 h-12 w-12 drop-shadow-[0_0_24px_rgba(52,211,153,0.35)]" />
      <h1 class="text-xl font-semibold tracking-tight text-zinc-50">CoreDNS Manager</h1>
      <p class="mt-1 text-sm text-zinc-400">Sign in to manage your DNS servers</p>
    </div>
    <div class="card p-6">
      {#if error}
        <div class="mb-4 rounded-lg border border-rose-500/25 bg-rose-500/10 px-3 py-2 text-sm text-rose-200">{error}</div>
      {/if}
      {#if providers?.oidc}
        <a href="/api/auth/oidc/start" class="btn-primary w-full py-2" data-external>
          <ShieldCheck size={16} /> Continue with {providers.oidcName}
        </a>
        {#if providers.local}
          <div class="my-5 flex items-center gap-3 text-xs text-zinc-500">
            <div class="h-px flex-1 bg-white/[0.07]"></div>
            or with a local account
            <div class="h-px flex-1 bg-white/[0.07]"></div>
          </div>
        {/if}
      {/if}
      {#if providers?.local}
        <form class="space-y-3" onsubmit={submit}>
          <div>
            <label class="label" for="u">Username</label>
            <input id="u" class="input" bind:value={username} autocomplete="username" required />
          </div>
          <div>
            <label class="label" for="p">Password</label>
            <input id="p" class="input" type="password" bind:value={password} autocomplete="current-password" required />
          </div>
          <button class="{providers.oidc ? 'btn-outline' : 'btn-primary'} w-full py-2" disabled={busy}>
            {#if busy}<LoaderCircle size={16} class="animate-spin" />{/if} Sign in
          </button>
        </form>
      {/if}
      {#if !providers && !error}
        <div class="flex justify-center py-6"><LoaderCircle class="animate-spin text-zinc-500" /></div>
      {/if}
    </div>
  </div>
</div>
