<script>
  import { api, toast, session } from '../lib/state.svelte.js';

  let cur = $state('');
  let next = $state('');
  let again = $state('');
  let busy = $state(false);
  let u = $derived(session.me.user);
  let minPw = $derived(session.me?.minPasswordLength || 12);

  async function change(e) {
    e.preventDefault();
    if (next !== again) return toast('The new passwords do not match', 'error');
    busy = true;
    try {
      await api('/api/me/password', { method: 'POST', body: { current: cur, new: next } });
      toast('Password changed', 'ok');
      cur = next = again = '';
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      busy = false;
    }
  }
</script>

<h1 class="mb-5 text-2xl font-semibold tracking-tight text-zinc-50">Account</h1>
<div class="grid gap-4 md:grid-cols-2">
  <div class="card p-5 text-sm">
    <dl class="grid grid-cols-[7rem_1fr] gap-y-2">
      <dt class="text-zinc-500">Username</dt><dd class="text-zinc-100">{u.username}</dd>
      <dt class="text-zinc-500">Name</dt><dd class="text-zinc-100">{u.display || '–'}</dd>
      <dt class="text-zinc-500">Email</dt><dd class="text-zinc-100">{u.email || '–'}</dd>
      <dt class="text-zinc-500">Role</dt><dd class="text-zinc-100">{u.role}</dd>
      <dt class="text-zinc-500">Sign-in</dt><dd class="text-zinc-100">{u.provider === 'oidc' ? 'SSO' : 'Local account'}</dd>
    </dl>
  </div>
  {#if u.provider === 'local'}
    <form class="card space-y-3 p-5" onsubmit={change}>
      <h2 class="font-medium text-zinc-100">Change password</h2>
      <div><label class="label" for="c">Current password</label><input id="c" class="input" type="password" bind:value={cur} autocomplete="current-password" required /></div>
      <div><label class="label" for="n">New password ({minPw}+ characters)</label><input id="n" class="input" type="password" bind:value={next} minlength={minPw} autocomplete="new-password" required /></div>
      <div><label class="label" for="a">Repeat new password</label><input id="a" class="input" type="password" bind:value={again} minlength={minPw} autocomplete="new-password" required /></div>
      <button class="btn-primary" disabled={busy}>Change password</button>
    </form>
  {/if}
</div>
