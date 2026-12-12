<script>
  import { onDestroy } from 'svelte';
  import { api, ago, fmtTime, short } from '../../lib/state.svelte.js';
  import { runStyle } from '../../components/ui.js';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import CircleX from '@lucide/svelte/icons/circle-x';
  import Circle from '@lucide/svelte/icons/circle';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let { detail } = $props();
  let runs = $state(null);
  let err = $state('');
  let expanded = $state({}); // id -> detail
  let openId = $state(null);

  async function load() {
    try {
      runs = await api(`/api/sources/${detail.id}/runs`);
      err = '';
      // expand the newest run by default, keep the expanded one fresh
      if (openId === null && runs.length) openId = runs[0].id;
      if (openId !== null) expanded[openId] = await api(`/api/sources/${detail.id}/runs/${openId}`);
    } catch (e) {
      err = e.message;
    }
  }
  load();
  const t = setInterval(() => {
    if (runs?.some((r) => r.status !== 'completed') || (openId && expanded[openId]?.status !== 'completed')) load();
  }, 3000);
  const slow = setInterval(load, 20000);
  onDestroy(() => (clearInterval(t), clearInterval(slow)));

  async function toggle(r) {
    openId = openId === r.id ? null : r.id;
    if (openId) expanded[r.id] = await api(`/api/sources/${detail.id}/runs/${r.id}`);
  }

  const stepIcon = (s) => (s.status !== 'completed' ? (s.status === 'in_progress' ? 'run' : 'wait') : s.conclusion === 'success' ? 'ok' : s.conclusion === 'skipped' ? 'skip' : 'fail');
  const dur = (a, b) => {
    if (!a || !b || a.startsWith('0001')) return '';
    const s = Math.round((new Date(b) - new Date(a)) / 1000);
    return s >= 0 ? (s >= 60 ? `${Math.floor(s / 60)}m ${s % 60}s` : `${s}s`) : '';
  };
</script>

<p class="mb-3 text-xs text-zinc-500">
  {#if detail.delivery === 'git'}
    CI runs of the repository: validation in a real CoreDNS, then deployment node by node with automatic rollback on failure.
  {:else}
    Verification of changes applied by this app: it waits until every instance reports the new configuration, and restores the previous files if a reload fails.
  {/if}
</p>

{#if err}
  <div class="card p-4 text-sm text-rose-200">{err}</div>
{:else if !runs}
  <div class="flex justify-center py-16"><LoaderCircle class="animate-spin text-zinc-600" /></div>
{:else}
  <div class="card divide-y divide-white/[0.05]">
    {#each runs as r (r.id)}
      {@const rs = runStyle(r)}
      {@const d = expanded[r.id]}
      <div>
        <button class="flex w-full items-center gap-3 px-4 py-3 text-left transition hover:bg-white/[0.02]" onclick={() => toggle(r)}>
          <ChevronRight size={14} class="shrink-0 text-zinc-500 transition {openId === r.id ? 'rotate-90' : ''}" />
          <span class="h-2 w-2 shrink-0 rounded-full {rs.dot}"></span>
          <div class="min-w-0 flex-1">
            <div class="truncate text-sm text-zinc-100">{r.title}</div>
            <div class="mt-0.5 text-xs text-zinc-500">
              <span class="mono">{short(r.commit)}</span>{#if r.event} · {r.event}{/if} · <span title={fmtTime(r.started)}>{ago(r.started)}</span>
              {#if r.commit === detail.rev}<span class="ml-1 text-emerald-400">· current revision</span>{/if}
            </div>
          </div>
          <span class="chip {rs.chip}">{rs.label}</span>
        </button>
        {#if openId === r.id}
          <div class="animate-fade-in px-4 pb-4 pl-11">
            {#if !d}
              <LoaderCircle size={16} class="animate-spin text-zinc-500" />
            {:else}
              <div class="grid gap-3 md:grid-cols-2">
                {#each d.jobs || [] as j}
                  {@const js = runStyle({ status: j.status, conclusion: j.conclusion })}
                  <div class="rounded-lg border border-white/[0.06] bg-zinc-950/40 p-3">
                    <div class="mb-2 flex items-center gap-2 text-sm">
                      <span class="h-1.5 w-1.5 rounded-full {js.dot}"></span>
                      <span class="font-medium text-zinc-100">{j.name}</span>
                      <span class="ml-auto text-xs text-zinc-500">{dur(j.started, j.completed)}</span>
                    </div>
                    <ol class="space-y-1">
                      {#each j.steps || [] as s}
                        {@const k = stepIcon(s)}
                        <li class="flex items-start gap-2 text-xs">
                          {#if k === 'ok'}<CircleCheck size={13} class="mt-px shrink-0 text-emerald-400" />
                          {:else if k === 'fail'}<CircleX size={13} class="mt-px shrink-0 text-rose-400" />
                          {:else if k === 'run'}<LoaderCircle size={13} class="mt-px shrink-0 animate-spin text-sky-400" />
                          {:else}<Circle size={13} class="mt-px shrink-0 text-zinc-600" />{/if}
                          <span class="{k === 'fail' ? 'text-rose-200' : k === 'skip' || k === 'wait' ? 'text-zinc-500' : 'text-zinc-300'}">{s.name}</span>
                        </li>
                      {/each}
                    </ol>
                  </div>
                {/each}
              </div>
              {#if r.url}
                <a class="btn-ghost mt-3 -ml-3 text-xs" href={r.url} target="_blank" rel="noreferrer"><ExternalLink size={13} /> Logs in Gitea</a>
              {/if}
            {/if}
          </div>
        {/if}
      </div>
    {:else}
      <div class="p-6 text-center text-sm text-zinc-500">No deployments yet.</div>
    {/each}
  </div>
{/if}
