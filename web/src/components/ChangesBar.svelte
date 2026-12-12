<script>
  import { api, pending, unstage, clearPending, toast, isEditing, setEditMode, canEdit } from '../lib/state.svelte.js';
  import Modal from './Modal.svelte';
  import DiffView from './DiffView.svelte';
  import { deliveryInfo } from './ui.js';
  import X from '@lucide/svelte/icons/x';
  import Rocket from '@lucide/svelte/icons/rocket';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
  import Info from '@lucide/svelte/icons/info';
  import LockOpen from '@lucide/svelte/icons/lock-open';

  let { source, onapplied } = $props();

  let p = $derived(pending[source.id]);
  let open = $state(false);
  let plan = $state(null);
  let err = $state('');
  let conflict = $state(false);
  let busy = $state(false);
  let message = $state('');

  const opsFor = () => p.ops.map(({ label, ...op }) => op);

  async function review() {
    open = true;
    plan = null;
    err = '';
    conflict = false;
    try {
      plan = await api(`/api/sources/${source.id}/preview`, { method: 'POST', body: { base: p.base, ops: opsFor() } });
      message = plan.message;
    } catch (e) {
      err = e.message;
      conflict = e.status === 409;
    }
  }

  // ops match entries by content, so they can be replayed on the latest revision
  async function rebase() {
    const fresh = await api(`/api/sources/${source.id}?fresh=1`);
    p.base = fresh.rev;
    await review();
  }

  async function applyNow() {
    busy = true;
    err = '';
    try {
      const r = await api(`/api/sources/${source.id}/apply`, { method: 'POST', body: { base: p.base, ops: opsFor(), message } });
      clearPending(source.id);
      open = false;
      toast(source.delivery === 'git' ? `Committed ${r.rev.slice(0, 8)}: CI is deploying it` : 'Applied: waiting for CoreDNS to reload', 'ok');
      onapplied?.(r);
    } catch (e) {
      err = e.message;
      conflict = e.status === 409;
    } finally {
      busy = false;
    }
  }

  let errors = $derived(plan?.problems?.filter((x) => x.severity === 'error') || []);
  let warnings = $derived(plan?.problems?.filter((x) => x.severity !== 'error') || []);
</script>

{#if p?.ops?.length}
  <div class="pointer-events-none fixed inset-x-0 bottom-5 z-30 flex justify-center px-4">
    <div class="card pointer-events-auto flex max-w-3xl animate-slide-up items-center gap-3 border-amber-400/25 bg-zinc-900/95 py-2 pr-2 pl-4 shadow-2xl shadow-black/50">
      <span class="flex h-6 min-w-6 items-center justify-center rounded-full bg-amber-400 px-1.5 text-xs font-semibold text-zinc-950">{p.ops.length}</span>
      <div class="min-w-0 text-sm">
        <div class="text-zinc-100">Staged change{p.ops.length > 1 ? 's' : ''}</div>
        <div class="truncate text-xs text-zinc-500">{p.ops.map((o) => o.label).join(' · ')}</div>
      </div>
      <button class="btn-ghost ml-2 text-xs" onclick={() => clearPending(source.id)}>Discard</button>
      <button class="btn-warn" onclick={review}>Review & apply</button>
    </div>
  </div>
{/if}

<Modal bind:open title="Review changes · {source.name}" size="max-w-4xl">
  <div class="space-y-4">
    <div>
      <div class="label">Staged</div>
      <ul class="space-y-1">
        {#each p?.ops || [] as op, i}
          <li class="flex items-center gap-2 rounded-md bg-white/[0.03] px-3 py-1.5 text-sm">
            <span class="text-zinc-200">{op.label}</span>
            <button class="btn-ghost ml-auto p-1" aria-label="Remove" onclick={() => (unstage(source.id, i), pending[source.id] ? review() : (open = false))}><X size={14} /></button>
          </li>
        {/each}
      </ul>
    </div>

    {#if err}
      <div class="rounded-lg border border-rose-500/25 bg-rose-500/10 px-3 py-2 text-sm text-rose-200">
        {err}
        {#if conflict}<button class="ml-2 underline" onclick={rebase}>Re-apply on the latest version</button>{/if}
      </div>
    {/if}

    {#if !plan && !err}
      <div class="flex justify-center py-10"><LoaderCircle class="animate-spin text-zinc-500" /></div>
    {/if}

    {#if plan}
      {#each errors as pr}
        <div class="flex gap-2 rounded-lg border border-rose-500/25 bg-rose-500/10 px-3 py-2 text-sm text-rose-200"><AlertTriangle size={15} class="mt-0.5 shrink-0" />{pr.msg}</div>
      {/each}
      {#each warnings as pr}
        <div class="flex gap-2 rounded-lg border border-amber-400/20 bg-amber-400/[0.07] px-3 py-2 text-sm text-amber-200"><AlertTriangle size={15} class="mt-0.5 shrink-0" />{pr.msg}</div>
      {/each}
      {#each plan.notes as n}
        <div class="flex gap-2 rounded-lg border border-sky-400/20 bg-sky-400/[0.06] px-3 py-2 text-sm text-sky-200"><Info size={15} class="mt-0.5 shrink-0" />{n}</div>
      {/each}
      {#each plan.changes as ch}
        <div>
          <div class="mb-1.5 flex items-center gap-2 text-sm">
            <span class="mono text-zinc-200">{ch.path}</span>
            {#if ch.new}<span class="chip bg-emerald-400/10 text-emerald-300 ring-emerald-400/20">new file</span>{/if}
          </div>
          <DiffView diff={ch.diff} />
        </div>
      {/each}
      <div>
        <label class="label" for="msg">{source.delivery === 'git' ? 'Commit message' : 'Change description'}</label>
        <textarea id="msg" class="input mono min-h-20" bind:value={message}></textarea>
      </div>
      <p class="text-xs text-zinc-500">{deliveryInfo[source.delivery]?.hint}</p>
    {/if}
  </div>
  {#snippet footer()}
    <button class="btn-ghost" onclick={() => (open = false)}>Cancel</button>
    {#if !isEditing() && canEdit()}
      <button class="btn-outline" onclick={() => setEditMode(true)}><LockOpen size={14} /> Switch to Edit mode</button>
    {/if}
    <button class="btn-warn" disabled={!plan || errors.length > 0 || busy || !isEditing() || source.readOnly} onclick={applyNow}>
      {#if busy}<LoaderCircle size={15} class="animate-spin" />{:else}<Rocket size={15} />{/if}
      {source.delivery === 'git' ? 'Commit to ' + (source.location.split(' @ ')[1] || 'main') : 'Apply'}
    </button>
  {/snippet}
</Modal>
