<script>
  import { onDestroy } from 'svelte';
  import { overview, refreshOverview, short, ago } from '../lib/state.svelte.js';
  import InstanceCard from '../components/InstanceCard.svelte';
  import { runStyle, deliveryInfo } from '../components/ui.js';
  import GitBranch from '@lucide/svelte/icons/git-branch';
  import Boxes from '@lucide/svelte/icons/boxes';
  import HardDrive from '@lucide/svelte/icons/hard-drive';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  refreshOverview();
  const t = setInterval(refreshOverview, 5000);
  onDestroy(() => clearInterval(t));

  const icons = { git: GitBranch, configmap: Boxes, local: HardDrive };

  let groups = $derived.by(() => {
    const d = overview.data;
    if (!d) return [];
    const gs = d.sources.map((s) => ({ source: s, instances: d.instances.filter((i) => i.source === s.id) }));
    const orphan = d.instances.filter((i) => !d.sources.some((s) => s.id === i.source));
    if (orphan.length) gs.push({ source: null, instances: orphan });
    return gs;
  });

  let totals = $derived.by(() => {
    const ins = overview.data?.instances || [];
    const members = ins.flatMap((i) => i.members || []);
    const syncs = ins.flatMap((i) => Object.values(i.sync || {}));
    return {
      qps: members.reduce((a, m) => a + (m.qps || 0), 0),
      up: members.filter((m) => m.up).length,
      total: members.length,
      issues: syncs.filter((s) => s.state === 'down' || s.state === 'behind').length,
    };
  });
</script>

<div class="mb-6 flex flex-wrap items-end justify-between gap-4">
  <div>
    <h1 class="text-2xl font-semibold tracking-tight text-zinc-50">Overview</h1>
    <p class="mt-1 text-sm text-zinc-400">Configuration sources and the CoreDNS instances running them.</p>
  </div>
  {#if overview.data}
    <div class="flex gap-2">
      <div class="card px-4 py-2.5">
        <div class="text-[11px] tracking-wide text-zinc-500 uppercase">Total queries/s</div>
        <div class="text-lg font-semibold tabular-nums text-zinc-50">{totals.qps.toFixed(1)}</div>
      </div>
      <div class="card px-4 py-2.5">
        <div class="text-[11px] tracking-wide text-zinc-500 uppercase">Servers up</div>
        <div class="text-lg font-semibold tabular-nums {totals.up === totals.total ? 'text-emerald-300' : 'text-amber-300'}">{totals.up}/{totals.total}</div>
      </div>
      <div class="card px-4 py-2.5">
        <div class="text-[11px] tracking-wide text-zinc-500 uppercase">Attention</div>
        <div class="text-lg font-semibold tabular-nums {totals.issues ? 'text-amber-300' : 'text-zinc-50'}">{totals.issues}</div>
      </div>
    </div>
  {/if}
</div>

{#if overview.error && !overview.data}
  <div class="card border-rose-500/25 p-4 text-sm text-rose-200">{overview.error}</div>
{:else if !overview.data}
  <div class="flex justify-center py-24"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else}
  <div class="space-y-6">
    {#each groups as g}
      <section class="animate-fade-in">
        {#if g.source}
          {@const s = g.source}
          {@const Icon = icons[s.delivery] || HardDrive}
          {@const rs = runStyle(s.latestRun)}
          <a href="/sources/{s.id}" class="group mb-3 flex flex-wrap items-center gap-x-3 gap-y-1">
            <Icon size={16} class="text-zinc-400" />
            <h2 class="font-semibold text-zinc-100 group-hover:text-white">{s.name}</h2>
            <span class="chip bg-white/[0.03] text-zinc-400 ring-white/10" title={deliveryInfo[s.delivery]?.hint}>{deliveryInfo[s.delivery]?.label}</span>
            {#if s.readOnly}<span class="chip bg-white/[0.03] text-zinc-400 ring-white/10">read-only</span>{/if}
            <span class="mono truncate text-zinc-500">{s.location}</span>
            {#if s.rev}<span class="mono text-zinc-500">@ {short(s.rev)}</span>{/if}
            {#if s.latestRun}
              <span class="chip {rs.chip}" title={s.latestRun.title}><span class="h-1.5 w-1.5 rounded-full {rs.dot}"></span>{rs.label} · {ago(s.latestRun.updated || s.latestRun.started)}</span>
            {/if}
            <ChevronRight size={14} class="text-zinc-600 transition group-hover:translate-x-0.5 group-hover:text-zinc-400" />
          </a>
          {#if s.error}
            <div class="mb-3 flex items-center gap-2 rounded-lg border border-rose-500/20 bg-rose-500/[0.06] px-3 py-2 text-sm text-rose-200">
              <AlertTriangle size={14} /> {s.error}
            </div>
          {/if}
        {:else}
          <h2 class="mb-3 font-semibold text-zinc-300">Other instances</h2>
        {/if}
        <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {#each g.instances as inst (inst.id)}
            <InstanceCard {inst} />
          {:else}
            <div class="card p-4 text-sm text-zinc-500">No instances configured for this source.</div>
          {/each}
        </div>
      </section>
    {/each}
  </div>
{/if}
