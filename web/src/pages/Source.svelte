<script>
  import { onDestroy } from 'svelte';
  import { api, short, ago, overview, refreshOverview } from '../lib/state.svelte.js';
  import { route, setQuery } from '../lib/router.svelte.js';
  import { deliveryInfo, runStyle, syncStyle } from '../components/ui.js';
  import ChangesBar from '../components/ChangesBar.svelte';
  import HostsTab from './source/HostsTab.svelte';
  import LoggingTab from './source/LoggingTab.svelte';
  import FilesTab from './source/FilesTab.svelte';
  import HistoryTab from './source/HistoryTab.svelte';
  import DeploymentsTab from './source/DeploymentsTab.svelte';
  import StructureTab from './source/StructureTab.svelte';
  import GitBranch from '@lucide/svelte/icons/git-branch';
  import Boxes from '@lucide/svelte/icons/boxes';
  import HardDrive from '@lucide/svelte/icons/hard-drive';
  import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import Lock from '@lucide/svelte/icons/lock';

  let { id } = $props();
  let detail = $state(null);
  let err = $state('');
  let tab = $state(route.query.get('tab') || 'hosts');
  $effect(() => setQuery('tab', tab === 'hosts' ? null : tab));

  async function load(fresh = false) {
    try {
      detail = await api(`/api/sources/${id}${fresh ? '?fresh=1' : ''}`);
      err = '';
    } catch (e) {
      err = e.message;
    }
  }
  load();
  refreshOverview();
  const poll = setInterval(refreshOverview, 5000);
  onDestroy(() => clearInterval(poll));
  let live = $derived(overview.data?.sources?.find((s) => s.id === id));

  let writable = $derived(!!detail && !detail.readOnly);
  let instances = $derived((overview.data?.instances || []).filter((i) => i.source === id));
  let hostCount = $derived(Object.values(detail?.model || {}).reduce((a, m) => a + (m.hosts || []).reduce((b, h) => b + h.entries.length, 0), 0));

  const tabs = $derived([
    { id: 'hosts', label: 'Hosts', count: hostCount },
    { id: 'logging', label: 'Logging' },
    { id: 'files', label: 'Files', count: detail?.files?.length },
    { id: 'structure', label: 'Structure' },
    { id: 'history', label: 'History' },
    { id: 'deployments', label: detail?.delivery === 'git' ? 'CI runs' : 'Deployments' },
  ]);
  const icons = { git: GitBranch, configmap: Boxes, local: HardDrive };

  function applied() {
    load(true);
    refreshOverview();
    tab = 'deployments';
  }
</script>

{#if err && !detail}
  <div class="card border-rose-500/25 p-4 text-sm text-rose-200">{err}</div>
{:else if !detail}
  <div class="flex justify-center py-24"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else}
  {@const Icon = icons[detail.delivery] || HardDrive}
  {@const latestRun = live?.latestRun ?? detail.latestRun}
  {@const rs = runStyle(latestRun)}
  <div class="mb-5 flex flex-wrap items-start gap-4">
    <div class="flex h-11 w-11 items-center justify-center rounded-xl bg-white/[0.04] ring-1 ring-white/[0.07]"><Icon size={20} class="text-zinc-300" /></div>
    <div class="min-w-0 flex-1">
      <div class="flex flex-wrap items-center gap-2">
        <h1 class="text-xl font-semibold tracking-tight text-zinc-50">{detail.name}</h1>
        <span class="chip bg-white/[0.03] text-zinc-400 ring-white/10" title={deliveryInfo[detail.delivery]?.hint}>{deliveryInfo[detail.delivery]?.label}</span>
        {#if detail.readOnly}<span class="chip bg-white/[0.03] text-zinc-400 ring-white/10"><Lock size={11} /> read-only source</span>{/if}
      </div>
      <div class="mono mt-1 truncate text-zinc-500">{detail.location} · rev {short(detail.rev)}{#if live?.rev && live.rev !== detail.rev}<button class="ml-2 text-amber-300 hover:underline" onclick={() => load(true)}>new revision {short(live.rev)}: reload</button>{/if}{#if detail.lastChange} · changed {ago(detail.lastChange)}{/if}</div>
      <div class="mt-2 flex flex-wrap items-center gap-1.5">
        {#if latestRun}
          <button class="chip {rs.chip}" onclick={() => (tab = 'deployments')}><span class="h-1.5 w-1.5 rounded-full {rs.dot}"></span>Last deployment: {rs.label}</button>
        {/if}
        {#each instances as inst}
          {#each Object.entries(inst.sync || {}) as [member, s]}
            <a href="/instances/{inst.id}" class="chip {syncStyle[s.state]?.chip}" title={s.detail}>
              <span class="h-1.5 w-1.5 rounded-full {syncStyle[s.state]?.dot}"></span>{inst.members.length > 1 ? member.split('-').at(-1) : inst.name}: {syncStyle[s.state]?.label}
            </a>
          {/each}
        {/each}
      </div>
    </div>
    <button class="btn-ghost" onclick={() => load(true)} title="Reload from source"><RefreshCw size={14} /></button>
  </div>

  {#if detail.error}
    <div class="mb-4 flex items-center gap-2 rounded-lg border border-rose-500/20 bg-rose-500/[0.06] px-3 py-2 text-sm text-rose-200"><AlertTriangle size={14} />{detail.error}</div>
  {/if}
  {#each detail.problems.filter((p) => p.severity === 'error') as p}
    <div class="mb-2 flex items-start gap-2 rounded-lg border border-rose-500/20 bg-rose-500/[0.06] px-3 py-2 text-sm text-rose-200"><AlertTriangle size={14} class="mt-0.5" />{p.msg}</div>
  {/each}

  <div class="mb-5 flex flex-wrap gap-1 border-b border-white/[0.06]">
    {#each tabs as t}
      <button class="tab {tab === t.id ? 'tab-active' : ''}" onclick={() => (tab = t.id)}>
        {t.label}{#if t.count}<span class="ml-1.5 text-xs text-zinc-500">{t.count}</span>{/if}
      </button>
    {/each}
  </div>

  {#key detail.rev}
    {#if tab === 'hosts'}<HostsTab {detail} {writable} />
    {:else if tab === 'logging'}<LoggingTab {detail} {writable} />
    {:else if tab === 'files'}<FilesTab {detail} {writable} />
    {:else if tab === 'structure'}<StructureTab {detail} />
    {:else if tab === 'history'}<HistoryTab {detail} {writable} onchanged={applied} />
    {:else if tab === 'deployments'}<DeploymentsTab {detail} />{/if}
  {/key}

  <ChangesBar source={detail} onapplied={applied} />
  <div class="h-20"></div>
{/if}
