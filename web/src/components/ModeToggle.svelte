<script>
  import { session, setEditMode, canEdit } from '../lib/state.svelte.js';
  import Lock from '@lucide/svelte/icons/lock';
  import LockOpen from '@lucide/svelte/icons/lock-open';
  import { onDestroy } from 'svelte';

  let now = $state(Date.now());
  const t = setInterval(() => (now = Date.now()), 1000);
  onDestroy(() => clearInterval(t));

  let editing = $derived(!!session.me?.editing && new Date(session.me.editUntil).getTime() > now);
  let left = $derived(editing ? Math.max(0, Math.floor((new Date(session.me.editUntil).getTime() - now) / 1000)) : 0);
  let mmss = $derived(`${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`);

  // expire locally when the server-side window runs out
  $effect(() => {
    if (session.me?.editing && left === 0 && new Date(session.me.editUntil).getTime() <= now) session.me.editing = false;
  });
</script>

{#if canEdit()}
  <div
    class="flex items-center rounded-lg border p-0.5 text-xs font-medium transition {editing
      ? 'border-amber-400/40 bg-amber-400/10'
      : 'border-white/10 bg-white/[0.03]'}"
    title={editing ? 'Edit mode ends after inactivity' : 'Switch to Edit to change configurations'}
  >
    <button
      class="flex items-center gap-1.5 rounded-md px-2.5 py-1 transition {!editing ? 'bg-white/10 text-zinc-50' : 'text-zinc-400 hover:text-zinc-200'}"
      onclick={() => editing && setEditMode(false)}
    >
      <Lock size={13} /> Read-only
    </button>
    <button
      class="flex items-center gap-1.5 rounded-md px-2.5 py-1 transition {editing ? 'bg-amber-400 text-zinc-950' : 'text-zinc-400 hover:text-zinc-200'}"
      onclick={() => !editing && setEditMode(true)}
    >
      <LockOpen size={13} /> Edit
      {#if editing}<span class="tabular-nums opacity-70">{mmss}</span>{/if}
    </button>
  </div>
{:else}
  <span class="chip bg-white/[0.04] text-zinc-400 ring-white/10"><Lock size={12} /> Read-only role</span>
{/if}
