<script>
  import { onDestroy, tick } from 'svelte';
  import { rcodeColor } from './ui.js';
  import Pause from '@lucide/svelte/icons/pause';
  import Play from '@lucide/svelte/icons/play';
  import Eraser from '@lucide/svelte/icons/eraser';
  import ArrowDownToLine from '@lucide/svelte/icons/arrow-down-to-line';
  import Search from '@lucide/svelte/icons/search';
  import Download from '@lucide/svelte/icons/download';

  let { instanceId, members = [] } = $props();

  const MAX = 4000;
  let lines = $state.raw([]);
  let status = $state('connecting'); // connecting | live | ended | error
  let message = $state('');
  let paused = $state(false);
  let follow = $state(true);
  let q = $state('');
  let member = $state('');
  let levels = $state({ error: true, warning: true, info: true, query: true, debug: true });
  let box;
  let buffer = $state.raw([]); // lines received while paused
  let es;

  function connect() {
    es?.close();
    status = 'connecting';
    es = new EventSource(`/api/instances/${instanceId}/logs?tail=500`);
    es.addEventListener('lines', (ev) => {
      status = 'live';
      const batch = JSON.parse(ev.data);
      if (paused) {
        buffer = buffer.concat(batch);
        return;
      }
      push(batch);
    });
    es.addEventListener('end', (ev) => {
      status = 'ended';
      message = JSON.parse(ev.data).message;
      es.close();
    });
    es.onerror = () => {
      if (status !== 'ended') {
        status = 'error';
        message = 'connection lost, retrying…';
      }
    };
  }

  async function push(batch) {
    const next = lines.concat(batch);
    lines = next.length > MAX ? next.slice(next.length - MAX) : next;
    if (follow) {
      await tick();
      box?.scrollTo({ top: box.scrollHeight });
    }
  }

  function togglePause() {
    paused = !paused;
    if (!paused && buffer.length) {
      push(buffer);
      buffer = [];
    }
  }

  function onscroll() {
    follow = box.scrollTop + box.clientHeight >= box.scrollHeight - 30;
  }

  connect();
  onDestroy(() => es?.close());

  let re = $derived.by(() => {
    if (!q) return null;
    try {
      return new RegExp(q, 'i');
    } catch {
      return { test: (s) => s.toLowerCase().includes(q.toLowerCase()) };
    }
  });
  let shown = $derived(lines.filter((l) => levels[l.level] !== false && (!member || l.member === member) && (!re || re.test(l.text))));
  let counts = $derived(lines.reduce((a, l) => ((a[l.level] = (a[l.level] || 0) + 1), a), {}));

  const levelStyle = {
    error: 'text-rose-300',
    warning: 'text-amber-300',
    info: 'text-zinc-300',
    query: 'text-zinc-300',
    debug: 'text-fuchsia-300',
  };
  const chipStyle = {
    error: 'bg-rose-500/10 text-rose-300 ring-rose-500/25',
    warning: 'bg-amber-400/10 text-amber-300 ring-amber-400/20',
    info: 'bg-sky-400/10 text-sky-300 ring-sky-400/20',
    query: 'bg-emerald-400/10 text-emerald-300 ring-emerald-400/20',
    debug: 'bg-fuchsia-400/10 text-fuchsia-300 ring-fuchsia-400/20',
  };
  const time = (t) => new Date(t).toLocaleTimeString(undefined, { hour12: false }) + '.' + String(new Date(t).getMilliseconds()).padStart(3, '0');

  function download() {
    const blob = new Blob([shown.map((l) => `${l.t} ${l.member ? l.member + ' ' : ''}${l.text}`).join('\n') + '\n'], { type: 'text/plain' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `${instanceId}-logs.txt`;
    a.click();
    URL.revokeObjectURL(a.href);
  }
</script>

<div class="card relative flex h-[70vh] flex-col overflow-hidden">
  <div class="flex flex-wrap items-center gap-2 border-b border-white/[0.06] px-3 py-2">
    <span class="flex items-center gap-1.5 text-xs {status === 'live' ? 'text-emerald-300' : status === 'error' ? 'text-amber-300' : 'text-zinc-400'}">
      <span class="h-1.5 w-1.5 rounded-full {status === 'live' ? (paused ? 'bg-amber-400' : 'animate-pulse bg-emerald-400') : status === 'error' ? 'bg-amber-400' : 'bg-zinc-500'}"></span>
      {status === 'live' ? (paused ? `paused · ${buffer.length} buffered` : 'live') : status}
    </span>
    <div class="mx-1 h-4 w-px bg-white/10"></div>
    {#each Object.keys(levels) as lv}
      <button class="chip transition {levels[lv] ? chipStyle[lv] : 'bg-transparent text-zinc-600 ring-white/10 line-through'}" onclick={() => (levels[lv] = !levels[lv])}>
        {lv}<span class="opacity-60">{counts[lv] || 0}</span>
      </button>
    {/each}
    {#if members.length > 1}
      <select class="input w-auto py-1 text-xs" bind:value={member}>
        <option value="">all pods</option>
        {#each members as m}<option value={m}>{m}</option>{/each}
      </select>
    {/if}
    <div class="relative ml-auto w-56">
      <Search size={13} class="absolute top-1/2 left-2.5 -translate-y-1/2 text-zinc-500" />
      <input class="input py-1 pl-7 text-xs" placeholder="Filter (regex)…" bind:value={q} />
    </div>
    <button class="btn-ghost p-1.5" title={paused ? 'Resume' : 'Pause'} onclick={togglePause}>{#if paused}<Play size={14} />{:else}<Pause size={14} />{/if}</button>
    <button class="btn-ghost p-1.5" title="Clear" onclick={() => (lines = [])}><Eraser size={14} /></button>
    <button class="btn-ghost p-1.5" title="Download shown lines" onclick={download}><Download size={14} /></button>
  </div>
  <div bind:this={box} {onscroll} class="mono flex-1 overflow-auto bg-zinc-950/60 py-1 leading-[1.6]">
    {#each shown as l}
      <div class="flex gap-3 px-3 whitespace-pre hover:bg-white/[0.03]">
        <span class="shrink-0 text-zinc-600 tabular-nums">{time(l.t)}</span>
        {#if members.length > 1 && l.member}<span class="shrink-0 text-sky-300/60">{l.member.split('-').at(-1)}</span>{/if}
        <span class={levelStyle[l.level]}>{#if l.rcode}{l.text.slice(0, l.text.lastIndexOf(l.rcode))}<span class="{rcodeColor(l.rcode)} font-semibold">{l.rcode}</span>{l.text.slice(l.text.lastIndexOf(l.rcode) + l.rcode.length)}{:else}{l.text}{/if}</span>
      </div>
    {:else}
      <div class="flex h-full items-center justify-center px-6 text-center text-sm text-zinc-500">
        {#if status === 'ended' || status === 'error'}{message}{:else if lines.length}No lines match the filters.{:else}Waiting for log lines…{/if}
      </div>
    {/each}
  </div>
  {#if !follow}
    <button class="btn-outline absolute right-8 bottom-8 bg-zinc-900/95 text-xs" onclick={() => ((follow = true), box.scrollTo({ top: box.scrollHeight }))}><ArrowDownToLine size={13} /> Follow</button>
  {/if}
  {#if status === 'ended'}
    <div class="flex items-center gap-2 border-t border-white/[0.06] px-3 py-1.5 text-xs text-zinc-500">
      {message}<button class="ml-auto text-emerald-300 hover:underline" onclick={connect}>Reconnect</button>
    </div>
  {/if}
</div>
