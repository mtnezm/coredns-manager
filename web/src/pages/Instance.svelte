<script>
  import { onDestroy } from 'svelte';
  import { api, fmtNum, ago, fmtTime, overview, refreshOverview } from '../lib/state.svelte.js';
  import { route, setQuery } from '../lib/router.svelte.js';
  import { syncStyle, rcodeColor } from '../components/ui.js';
  import Sparkline from '../components/Sparkline.svelte';
  import LogViewer from '../components/LogViewer.svelte';
  import Server from '@lucide/svelte/icons/server';
  import Boxes from '@lucide/svelte/icons/boxes';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';

  let { id } = $props();
  let inst = $state(null);
  let err = $state('');
  let tab = $state(route.query.get('tab') || 'status');
  $effect(() => setQuery('tab', tab === 'status' ? null : tab));

  async function load() {
    try {
      inst = await api('/api/instances/' + id);
      err = '';
    } catch (e) {
      err = e.message;
    }
  }
  load();
  if (!overview.data) refreshOverview();
  const t = setInterval(load, 5000);
  onDestroy(() => clearInterval(t));

  let sourceName = $derived(overview.data?.sources?.find((s) => s.id === inst?.source)?.name || inst?.source);
  const pct = (v) => (v == null ? '–' : Math.round(v * 100) + '%');
  const sortObj = (o) => Object.entries(o || {}).sort((a, b) => b[1] - a[1]);
</script>

{#if err && !inst}
  <div class="card border-rose-500/25 p-4 text-sm text-rose-200">{err}</div>
{:else if !inst}
  <div class="flex justify-center py-24"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else}
  <a href={inst.source ? `/sources/${inst.source}` : '/'} class="mb-3 inline-flex items-center gap-1 text-xs text-zinc-500 hover:text-zinc-300"><ArrowLeft size={12} /> {sourceName || 'Dashboard'}</a>
  <div class="mb-5 flex items-center gap-4">
    <div class="flex h-11 w-11 items-center justify-center rounded-xl bg-white/[0.04] ring-1 ring-white/[0.07]">
      {#if inst.kind === 'kubernetes'}<Boxes size={20} class="text-sky-300" />{:else}<Server size={20} class="text-emerald-300" />{/if}
    </div>
    <div>
      <h1 class="text-xl font-semibold tracking-tight text-zinc-50">{inst.name}</h1>
      <div class="text-sm text-zinc-500">{inst.role || 'instance'} · {inst.members.length} {inst.kind === 'kubernetes' ? 'pods' : 'server'} · logs via {inst.logs}</div>
    </div>
  </div>

  <div class="mb-5 flex gap-1 border-b border-white/[0.06]">
    <button class="tab {tab === 'status' ? 'tab-active' : ''}" onclick={() => (tab = 'status')}>Status</button>
    <button class="tab {tab === 'logs' ? 'tab-active' : ''}" onclick={() => (tab = 'logs')}>Logs</button>
  </div>

  {#if inst.error}<div class="card mb-4 border-rose-500/25 p-3 text-sm text-rose-200">{inst.error}</div>{/if}

  {#if tab === 'logs'}
    {#if inst.logs === 'none'}
      <div class="card p-8 text-center text-sm text-zinc-400">No log source is configured for this instance (<span class="mono">logs:</span> in the app config: docker, kubernetes or loki).</div>
    {:else}
      <LogViewer instanceId={inst.id} members={inst.members.map((m) => m.name)} />
    {/if}
  {:else}
    <div class="space-y-4">
      {#each inst.members as m (m.name)}
        {@const s = inst.sync[m.name] || { state: 'unknown' }}
        {@const st = syncStyle[s.state]}
        <section class="card p-4">
          <div class="flex flex-wrap items-center gap-2">
            <span class="h-2 w-2 rounded-full {m.up ? 'bg-emerald-400' : 'bg-rose-500'}"></span>
            <span class="mono font-medium text-zinc-100">{m.name}</span>
            <span class="mono text-xs text-zinc-500">{m.address}{m.node ? ' · node ' + m.node : ''}</span>
            {#if m.version}<span class="chip bg-white/[0.03] text-zinc-400 ring-white/10">CoreDNS {m.version}</span>{/if}
            {#if m.ready !== undefined && m.ready !== null}<span class="chip {m.ready ? 'bg-emerald-400/10 text-emerald-300 ring-emerald-400/20' : 'bg-rose-500/10 text-rose-300 ring-rose-500/25'}">{m.ready ? 'ready' : 'not ready'}</span>{/if}
            <span class="chip {st.chip} ml-auto"><span class="h-1.5 w-1.5 rounded-full {st.dot}"></span>{st.label}</span>
          </div>
          <p class="mt-1.5 text-xs text-zinc-500">{s.detail}</p>
          {#if m.error}<p class="mt-1 text-xs text-rose-300">{m.error}</p>{/if}

          <div class="mt-4 grid gap-4 lg:grid-cols-[1fr_1fr_1fr]">
            <div>
              <div class="grid grid-cols-3 gap-2 text-xs">
                <div><div class="text-zinc-500">Queries/s</div><div class="text-lg font-semibold tabular-nums text-zinc-50">{fmtNum(m.qps)}</div></div>
                <div><div class="text-zinc-500">Cache hits</div><div class="text-lg font-semibold tabular-nums text-zinc-50">{pct(m.cacheHitRate)}</div></div>
                <div><div class="text-zinc-500">Avg latency</div><div class="text-lg font-semibold tabular-nums text-zinc-50">{m.avgLatencyMs == null ? '–' : fmtNum(m.avgLatencyMs) + 'ms'}</div></div>
              </div>
              <Sparkline points={m.history} height={56} class="mt-2" />
              <div class="mt-1 text-[11px] text-zinc-600">last {Math.round(((m.history?.length || 0) * 5) / 60) || '<1'} min</div>
            </div>
            <div class="text-xs">
              <div class="mb-1.5 text-zinc-500">Responses /s</div>
              {#each sortObj(m.rcodes) as [rc, v]}
                <div class="flex justify-between py-0.5"><span class="mono {rcodeColor(rc)}">{rc}</span><span class="tabular-nums text-zinc-300">{fmtNum(v, 2)}</span></div>
              {:else}<div class="text-zinc-600">–</div>{/each}
              <div class="mt-3 mb-1.5 text-zinc-500">Query types /s</div>
              {#each sortObj(m.types).slice(0, 6) as [ty, v]}
                <div class="flex justify-between py-0.5"><span class="mono text-zinc-300">{ty}</span><span class="tabular-nums text-zinc-300">{fmtNum(v, 2)}</span></div>
              {:else}<div class="text-zinc-600">–</div>{/each}
            </div>
            <div class="text-xs">
              <div class="mb-1.5 text-zinc-500">Upstreams /s</div>
              {#each m.upstreams as u}
                <div class="flex justify-between gap-2 py-0.5">
                  <span class="mono truncate text-zinc-300">{u.to}</span>
                  <span class="tabular-nums text-zinc-300">{fmtNum(u.qps, 2)}{#if u.errQps > 0}<span class="ml-1 text-rose-300">({fmtNum(u.errQps, 2)} err)</span>{/if}</span>
                </div>
              {:else}<div class="text-zinc-600">–</div>{/each}
              {#if Object.keys(m.serials || {}).length}
                <div class="mt-3 mb-1.5 text-zinc-500">Zone serials (SOA)</div>
                {#each Object.entries(m.serials) as [z, sv]}
                  <div class="flex justify-between py-0.5"><span class="mono text-zinc-300">{z}</span><span class="mono tabular-nums text-zinc-300">{sv}</span></div>
                {/each}
              {/if}
              {#each Object.entries(m.serialErrors || {}) as [z, e]}
                <div class="flex justify-between py-0.5"><span class="mono text-zinc-300">{z}</span><span class="text-rose-300">{e}</span></div>
              {/each}
              <div class="mt-3 space-y-0.5 text-zinc-500">
                {#if m.started}<div>Started {ago(m.started)} <span class="text-zinc-600">({fmtTime(m.started)})</span></div>{/if}
                {#if m.configHash}<div>Config hash <span class="mono text-zinc-400">{m.configHash.slice(0, 16)}…</span></div>{/if}
                <div>Reload failures {m.reloadFailed}{#if m.panics} · <span class="text-rose-300">panics {m.panics}</span>{/if}</div>
              </div>
            </div>
          </div>
        </section>
      {:else}
        <div class="card p-6 text-center text-sm text-zinc-500">No members found.</div>
      {/each}
    </div>
  {/if}
{/if}
