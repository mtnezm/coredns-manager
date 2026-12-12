<script>
  import Sparkline from './Sparkline.svelte';
  import { syncStyle } from './ui.js';
  import { fmtNum } from '../lib/state.svelte.js';
  import Boxes from '@lucide/svelte/icons/boxes';
  import Server from '@lucide/svelte/icons/server';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';

  let { inst } = $props();

  // aggregate over members (pods)
  let agg = $derived.by(() => {
    const ms = inst.members || [];
    const up = ms.filter((m) => m.up).length;
    const qps = ms.reduce((a, m) => a + (m.qps || 0), 0);
    const hits = ms.filter((m) => m.cacheHitRate != null);
    const cache = hits.length ? hits.reduce((a, m) => a + m.cacheHitRate, 0) / hits.length : null;
    const lat = ms.filter((m) => m.avgLatencyMs != null);
    const latency = lat.length ? lat.reduce((a, m) => a + m.avgLatencyMs, 0) / lat.length : null;
    // combined history: sum qps by index
    const len = Math.max(0, ...ms.map((m) => m.history?.length || 0));
    const history = Array.from({ length: len }, (_, i) => ({
      qps: ms.reduce((a, m) => a + (m.history?.[m.history.length - len + i]?.qps || 0), 0),
    }));
    const states = Object.values(inst.sync || {}).map((s) => s.state);
    const order = ['down', 'behind', 'deploying', 'unknown', 'in-sync'];
    const worst = order.find((o) => states.includes(o)) || 'unknown';
    const version = [...new Set(ms.map((m) => m.version).filter(Boolean))].join(', ');
    return { up, total: ms.length, qps, cache, latency, history, worst, version };
  });
  let sync = $derived(syncStyle[agg.worst]);
  let detail = $derived(Object.values(inst.sync || {})[0]?.detail || inst.error || '');
</script>

<a href="/instances/{inst.id}" class="card group block p-4 transition hover:border-white/15 hover:bg-zinc-900/80">
  <div class="flex items-start gap-3">
    <div class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-white/[0.04] ring-1 ring-white/[0.06]">
      {#if inst.kind === 'kubernetes'}<Boxes size={16} class="text-sky-300" />{:else}<Server size={16} class="text-emerald-300" />{/if}
    </div>
    <div class="min-w-0 flex-1">
      <div class="flex items-center gap-2">
        <span class="truncate font-medium text-zinc-50">{inst.name}</span>
        {#if inst.role}<span class="text-xs text-zinc-500">{inst.role}</span>{/if}
        <ChevronRight size={14} class="ml-auto text-zinc-600 transition group-hover:translate-x-0.5 group-hover:text-zinc-400" />
      </div>
      <div class="mt-1 flex flex-wrap items-center gap-1.5">
        <span class="chip {sync.chip}" title={detail}><span class="h-1.5 w-1.5 rounded-full {sync.dot}"></span>{sync.label}</span>
        {#if agg.total > 1}<span class="chip bg-white/[0.03] text-zinc-400 ring-white/10">{agg.up}/{agg.total} pods up</span>{/if}
        {#if agg.version}<span class="chip bg-white/[0.03] text-zinc-400 ring-white/10">v{agg.version}</span>{/if}
      </div>
    </div>
  </div>
  <div class="mt-3 grid grid-cols-3 gap-2 text-xs">
    <div><div class="text-zinc-500">Queries/s</div><div class="mt-0.5 font-medium tabular-nums text-zinc-100">{fmtNum(agg.qps)}</div></div>
    <div><div class="text-zinc-500">Cache hits</div><div class="mt-0.5 font-medium tabular-nums text-zinc-100">{agg.cache == null ? '–' : Math.round(agg.cache * 100) + '%'}</div></div>
    <div><div class="text-zinc-500">Avg latency</div><div class="mt-0.5 font-medium tabular-nums text-zinc-100">{agg.latency == null ? '–' : fmtNum(agg.latency) + ' ms'}</div></div>
  </div>
  <Sparkline points={agg.history} height={32} class="mt-2" />
  {#if agg.worst !== 'in-sync' && detail}
    <p class="mt-1 line-clamp-2 text-[11px] text-zinc-500">{detail}</p>
  {/if}
</a>
