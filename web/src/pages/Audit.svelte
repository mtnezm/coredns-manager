<script>
  import { api, ago, fmtTime } from '../lib/state.svelte.js';
  import DiffView from '../components/DiffView.svelte';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';

  let entries = $state(null);
  let err = $state('');
  let more = $state(true);
  let open = $state({});

  async function load(before = 0) {
    try {
      const batch = await api('/api/audit?limit=100' + (before ? '&before=' + before : ''));
      entries = before ? [...entries, ...batch] : batch;
      more = batch.length === 100;
    } catch (e) {
      err = e.message;
    }
  }
  load();

  const resultStyle = (r) => (r === 'ok' ? 'text-emerald-300' : r === 'denied' ? 'text-amber-300' : 'text-rose-300');
</script>

<h1 class="mb-1 text-2xl font-semibold tracking-tight text-zinc-50">Audit log</h1>
<p class="mb-5 text-sm text-zinc-400">Sign-ins, mode switches, configuration changes and user management.</p>

{#if err}
  <div class="card p-4 text-sm text-rose-200">{err}</div>
{:else if !entries}
  <div class="flex justify-center py-16"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else}
  <div class="card divide-y divide-white/[0.05]">
    {#each entries as e (e.id)}
      {@const [summary, ...rest] = e.detail.split('\n\n')}
      {@const diff = rest.join('\n\n')}
      <div>
        <button class="grid w-full grid-cols-[7rem_8rem_9rem_1fr_auto] items-center gap-3 px-4 py-2 text-left text-sm hover:bg-white/[0.02]" onclick={() => diff && (open[e.id] = !open[e.id])}>
          <span class="text-xs text-zinc-500" title={fmtTime(e.time)}>{ago(e.time)}</span>
          <span class="truncate text-zinc-200">{e.user || '–'}</span>
          <span class="mono text-zinc-400">{e.action}</span>
          <span class="truncate text-zinc-300"><span class="mono text-zinc-500">{e.target}</span> {summary}</span>
          <span class="flex items-center gap-2 text-xs {resultStyle(e.result)}">{e.result}{#if diff}<ChevronRight size={13} class="text-zinc-500 transition {open[e.id] ? 'rotate-90' : ''}" />{/if}</span>
        </button>
        {#if open[e.id]}
          <div class="px-4 pb-3"><DiffView {diff} /></div>
        {/if}
      </div>
    {:else}
      <div class="p-6 text-center text-sm text-zinc-500">Nothing yet.</div>
    {/each}
  </div>
  {#if more}<button class="btn-ghost mt-3" onclick={() => load(entries.at(-1).id)}>Load more</button>{/if}
{/if}
