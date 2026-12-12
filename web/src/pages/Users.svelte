<script>
  import { api, toast, ago, session } from '../lib/state.svelte.js';
  import Modal from '../components/Modal.svelte';
  import Plus from '@lucide/svelte/icons/plus';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import Trash from '@lucide/svelte/icons/trash';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let users = $state(null);
  let adding = $state(false);
  let form = $state({ username: '', display: '', email: '', role: 'viewer', password: '' });
  let resetFor = $state(null);
  let resetPw = $state('');

  async function load() {
    try {
      users = await api('/api/users');
    } catch (e) {
      toast(e.message, 'error');
    }
  }
  load();

  async function create() {
    try {
      await api('/api/users', { method: 'POST', body: form });
      toast(`Created ${form.username}`, 'ok');
      adding = false;
      form = { username: '', display: '', email: '', role: 'viewer', password: '' };
      load();
    } catch (e) {
      toast(e.message, 'error');
    }
  }
  async function patch(u, body, msg) {
    try {
      await api('/api/users/' + u.id, { method: 'PATCH', body });
      if (msg) toast(msg, 'ok');
      load();
    } catch (e) {
      toast(e.message, 'error');
      load();
    }
  }
  async function remove(u) {
    if (!confirm(`Delete ${u.username}?`)) return;
    try {
      await api('/api/users/' + u.id, { method: 'DELETE' });
      load();
    } catch (e) {
      toast(e.message, 'error');
    }
  }
  let minPw = $derived(session.me?.minPasswordLength || 12);
  const roleHint = { viewer: 'Read everything, stream logs', editor: 'Can switch to Edit mode and change configs', admin: 'Editor + manage users' };
</script>

<div class="mb-5 flex items-end justify-between">
  <div>
    <h1 class="text-2xl font-semibold tracking-tight text-zinc-50">Users</h1>
    <p class="mt-1 text-sm text-zinc-400">Local accounts, plus SSO accounts created at first sign-in (their role follows Authentik groups).</p>
  </div>
  <button class="btn-primary" onclick={() => (adding = true)}><Plus size={15} /> Local user</button>
</div>

{#if !users}
  <div class="flex justify-center py-16"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else}
  <div class="card divide-y divide-white/[0.05]">
    {#each users as u (u.id)}
      <div class="flex flex-wrap items-center gap-3 px-4 py-3 text-sm {u.disabled ? 'opacity-50' : ''}">
        <div class="flex h-8 w-8 items-center justify-center rounded-full bg-white/[0.06] text-xs font-semibold text-zinc-300">{(u.display || u.username).slice(0, 1).toUpperCase()}</div>
        <div class="min-w-48">
          <div class="text-zinc-100">{u.display || u.username} {#if u.id === session.me.user.id}<span class="text-xs text-zinc-500">(you)</span>{/if}</div>
          <div class="text-xs text-zinc-500">{u.username}{u.email ? ' · ' + u.email : ''}</div>
        </div>
        {#if u.provider === 'oidc'}
          <span class="chip bg-sky-400/10 text-sky-300 ring-sky-400/20"><ShieldCheck size={11} /> SSO</span>
        {:else}
          <span class="chip bg-white/[0.03] text-zinc-400 ring-white/10">local</span>
        {/if}
        <span class="text-xs text-zinc-500">{u.lastLogin && !u.lastLogin.startsWith('0001') ? 'last sign-in ' + ago(u.lastLogin) : 'never signed in'}</span>
        <div class="ml-auto flex items-center gap-2">
          <select class="input w-auto py-1 text-xs" value={u.role} disabled={u.provider === 'oidc'} title={u.provider === 'oidc' ? 'Comes from Authentik groups' : roleHint[u.role]} onchange={(e) => patch(u, { role: e.target.value }, `${u.username} is now ${e.target.value}`)}>
            <option value="viewer">viewer</option>
            <option value="editor">editor</option>
            <option value="admin">admin</option>
          </select>
          {#if u.provider === 'local'}
            <button class="btn-ghost p-1.5" title="Reset password" onclick={() => ((resetFor = u), (resetPw = ''))}><KeyRound size={14} /></button>
          {/if}
          {#if u.id !== session.me.user.id}
            <button class="btn-ghost text-xs" onclick={() => patch(u, { disabled: !u.disabled }, u.disabled ? 'Enabled' : 'Disabled (sessions revoked)')}>{u.disabled ? 'Enable' : 'Disable'}</button>
            <button class="btn-ghost p-1.5 hover:text-rose-300" title="Delete" onclick={() => remove(u)}><Trash size={14} /></button>
          {/if}
        </div>
      </div>
    {/each}
  </div>
{/if}

<Modal bind:open={adding} title="New local user" size="max-w-md">
  <form id="nu" class="space-y-3" onsubmit={(e) => (e.preventDefault(), create())}>
    <div><label class="label" for="nu-u">Username</label><input id="nu-u" class="input" bind:value={form.username} required /></div>
    <div><label class="label" for="nu-d">Display name</label><input id="nu-d" class="input" bind:value={form.display} /></div>
    <div><label class="label" for="nu-e">Email <span class="text-zinc-600">(commit author for git sources)</span></label><input id="nu-e" class="input" type="email" bind:value={form.email} /></div>
    <div>
      <label class="label" for="nu-r">Role</label>
      <select id="nu-r" class="input" bind:value={form.role}>
        {#each Object.entries(roleHint) as [r, h]}<option value={r}>{r}: {h}</option>{/each}
      </select>
    </div>
    <div><label class="label" for="nu-p">Password <span class="text-zinc-600">({minPw}+ characters)</span></label><input id="nu-p" class="input" type="password" bind:value={form.password} minlength={minPw} required autocomplete="new-password" /></div>
  </form>
  {#snippet footer()}
    <button class="btn-ghost" onclick={() => (adding = false)}>Cancel</button>
    <button class="btn-primary" type="submit" form="nu">Create</button>
  {/snippet}
</Modal>

<Modal open={!!resetFor} onclose={() => (resetFor = null)} title="Reset password · {resetFor?.username}" size="max-w-md">
  <label class="label" for="rp">New password ({minPw}+ characters). Their sessions are revoked.</label>
  <input id="rp" class="input" type="password" bind:value={resetPw} minlength={minPw} autocomplete="new-password" />
  {#snippet footer()}
    <button class="btn-ghost" onclick={() => (resetFor = null)}>Cancel</button>
    <button class="btn-primary" disabled={resetPw.length < minPw} onclick={() => (patch(resetFor, { password: resetPw }, 'Password reset'), (resetFor = null))}>Reset</button>
  {/snippet}
</Modal>
