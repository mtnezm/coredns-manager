<script>
  import { api, toast, ago, fmtTime, short, isEditing } from '../../lib/state.svelte.js';
  import Modal from '../../components/Modal.svelte';
  import DiffView from '../../components/DiffView.svelte';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import Undo2 from '@lucide/svelte/icons/undo-2';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import GitCommit from '@lucide/svelte/icons/git-commit-horizontal';

  let { detail, writable, onchanged } = $props();
  let revs = $state(null);
  let err = $state('');
  let open = $state(false);
  let sel = $state(null);
  let plan = $state(null);
  let busy = $state(false);

  async function load() {
    try {
      revs = await api(`/api/sources/${detail.id}/history`);
    } catch (e) {
      err = e.message;
    }
  }
  load();

  async function show(r) {
    sel = r;
    plan = null;
    open = true;
    try {
      plan = await api(`/api/sources/${detail.id}/history/${r.rev}`);
    } catch (e) {
      plan = { error: e.message };
    }
  }

  async function rollback() {
    busy = true;
    try {
      const r = await api(`/api/sources/${detail.id}/rollback`, { method: 'POST', body: { base: detail.rev, rev: sel.rev } });
      toast(`Rolled back to ${short(sel.rev)} (new revision ${short(r.rev)})`, 'ok');
      open = false;
      onchanged?.();
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy = false;
    }
  }
</script>

{#if err}
  <div class="card p-4 text-sm text-rose-200">{err}</div>
{:else if !revs}
  <div class="flex justify-center py-16"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else}
  {#if detail.delivery !== 'git'}
    <p class="mb-3 text-xs text-zinc-500">History of changes made through this app (and the state found before each one). Hand edits made between them appear as "state before change".</p>
  {/if}
  <div class="card divide-y divide-white/[0.05]">
    {#each revs as r, i}
      <button class="flex w-full items-start gap-3 px-4 py-3 text-left transition hover:bg-white/[0.02]" onclick={() => show(r)}>
        <GitCommit size={16} class="mt-0.5 shrink-0 {i === 0 ? 'text-emerald-300' : 'text-zinc-600'}" />
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm text-zinc-100">{r.message.split('\n')[0]}</div>
          <div class="mt-0.5 text-xs text-zinc-500">
            <span class="mono">{r.short}</span>{#if r.author} · {r.author}{/if} · <span title={fmtTime(r.time)}>{ago(r.time)}</span>
          </div>
        </div>
        {#if i === 0 && (r.rev === detail.rev || detail.delivery === 'git')}<span class="chip bg-emerald-400/10 text-emerald-300 ring-emerald-400/20">current</span>{/if}
      </button>
    {:else}
      <div class="p-6 text-center text-sm text-zinc-500">No history yet.</div>
    {/each}
  </div>
{/if}

<Modal bind:open title={sel ? `${short(sel.rev)} · ${sel.message.split('\n')[0]}` : ''} size="max-w-4xl">
  {#if !plan}
    <div class="flex justify-center py-10"><LoaderCircle class="animate-spin text-zinc-500" /></div>
  {:else if plan.error}
    <div class="text-sm text-rose-200">{plan.error}</div>
  {:else}
    {#if sel.message.includes('\n')}<pre class="mono mb-4 whitespace-pre-wrap text-zinc-400">{sel.message}</pre>{/if}
    {#if plan.changes.length === 0}
      <p class="text-sm text-zinc-400">This revision is identical to the current configuration.</p>
    {:else}
      <p class="mb-3 text-sm text-zinc-400">Rolling back to this revision would make these changes to the current configuration:</p>
      {#each plan.changes as ch}
        <div class="mb-3">
          <div class="mono mb-1.5 text-sm text-zinc-200">{ch.path}</div>
          <DiffView diff={ch.diff} />
        </div>
      {/each}
      {#each plan.notes as n}<p class="text-xs text-sky-300">{n}</p>{/each}
    {/if}
  {/if}
  {#snippet footer()}
    {#if sel?.url}<a class="btn-ghost mr-auto" href={sel.url} target="_blank" rel="noreferrer"><ExternalLink size={14} /> Open in Gitea</a>{/if}
    <button class="btn-ghost" onclick={() => (open = false)}>Close</button>
    {#if writable}
      <button class="btn-warn" disabled={!plan || plan.error || !plan.changes?.length || !isEditing() || busy} title={isEditing() ? '' : 'Switch to Edit mode first'} onclick={rollback}>
        {#if busy}<LoaderCircle size={14} class="animate-spin" />{:else}<Undo2 size={14} />{/if} Roll back to this
      </button>
    {/if}
  {/snippet}
</Modal>
