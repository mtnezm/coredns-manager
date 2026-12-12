<script>
  import { api, overview, refreshOverview, isAdmin, canEdit } from '../lib/state.svelte.js';
  import { navigate } from '../lib/router.svelte.js';
  import Search from '@lucide/svelte/icons/search';
  import Server from '@lucide/svelte/icons/server';
  import FileCode from '@lucide/svelte/icons/file-code';
  import Globe from '@lucide/svelte/icons/globe';
  import ScrollText from '@lucide/svelte/icons/scroll-text';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';

  let { open = $bindable(false) } = $props();
  let q = $state('');
  let sel = $state(0);
  let hosts = $state([]); // [{source, block, ip, names}]
  let input = $state();

  async function loadHosts() {
    if (!overview.data) await refreshOverview();
    const all = [];
    await Promise.all(
      (overview.data?.sources || []).map(async (s) => {
        try {
          const d = await api('/api/sources/' + s.id);
          for (const [file, m] of Object.entries(d.model || {}))
            for (const hb of m.hosts || [])
              for (const e of hb.entries) all.push({ source: s.id, sourceName: s.name, file, block: hb.block, ...e });
        } catch {}
      })
    );
    hosts = all;
  }

  $effect(() => {
    if (open) {
      q = '';
      sel = 0;
      loadHosts();
      setTimeout(() => input?.focus(), 10);
    }
  });

  let items = $derived.by(() => {
    const s = q.trim().toLowerCase();
    const out = [];
    const pages = [
      { label: 'Dashboard', to: '/', icon: ArrowRight, kind: 'Page' },
      ...(canEdit() ? [{ label: 'Audit log', to: '/audit', icon: ScrollText, kind: 'Page' }] : []),
      ...(isAdmin() ? [{ label: 'Users', to: '/users', icon: ArrowRight, kind: 'Page' }] : []),
      { label: 'Account', to: '/account', icon: ArrowRight, kind: 'Page' },
    ];
    for (const p of pages) if (!s || p.label.toLowerCase().includes(s)) out.push(p);
    for (const src of overview.data?.sources || [])
      if (!s || (src.name + ' ' + src.id).toLowerCase().includes(s))
        out.push({ label: src.name, sub: src.location, to: '/sources/' + src.id, icon: FileCode, kind: 'Config' });
    for (const i of overview.data?.instances || [])
      if (!s || (i.name + ' ' + i.id).toLowerCase().includes(s))
        out.push({ label: i.name, sub: i.role, to: '/instances/' + i.id, icon: Server, kind: 'Instance' });
    if (s.length >= 2)
      for (const h of hosts) {
        if ((h.ip + ' ' + h.names.join(' ')).toLowerCase().includes(s))
          out.push({
            label: h.names.join(' '),
            sub: `${h.ip} · ${h.block} · ${h.sourceName}`,
            to: `/sources/${h.source}?tab=hosts&q=${encodeURIComponent(h.names[0])}`,
            icon: Globe,
            kind: 'Host',
          });
        if (out.length > 60) break;
      }
    return out;
  });

  function go(item) {
    open = false;
    navigate(item.to);
  }

  function onkey(e) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      open = !open;
      return;
    }
    if (!open) return;
    if (e.key === 'Escape') open = false;
    else if (e.key === 'ArrowDown') {
      e.preventDefault();
      sel = Math.min(sel + 1, items.length - 1);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      sel = Math.max(sel - 1, 0);
    } else if (e.key === 'Enter' && items[sel]) go(items[sel]);
  }
  $effect(() => {
    q;
    sel = 0;
  });
</script>

<svelte:window onkeydown={onkey} />

{#if open}
  <div class="fixed inset-0 z-50 flex items-start justify-center p-4 pt-[12vh]">
    <button class="fixed inset-0 animate-fade-in bg-black/60 backdrop-blur-sm" aria-label="Close" onclick={() => (open = false)}></button>
    <div class="card relative w-full max-w-xl animate-slide-up overflow-hidden border-white/10 bg-zinc-900/95">
      <div class="flex items-center gap-2.5 border-b border-white/[0.06] px-4">
        <Search size={16} class="text-zinc-500" />
        <input
          bind:this={input}
          bind:value={q}
          class="w-full bg-transparent py-3.5 text-sm text-zinc-100 placeholder-zinc-500 outline-none"
          placeholder="Jump to a config, instance, or search hosts by name or IP…"
        />
        <span class="kbd">esc</span>
      </div>
      <div class="max-h-[50vh] overflow-y-auto p-1.5">
        {#each items as item, i}
          <button
            class="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm {i === sel ? 'bg-white/[0.07]' : ''}"
            onmouseenter={() => (sel = i)}
            onclick={() => go(item)}
          >
            <item.icon size={15} class="shrink-0 text-zinc-500" />
            <span class="truncate text-zinc-100">{item.label}</span>
            {#if item.sub}<span class="truncate text-xs text-zinc-500">{item.sub}</span>{/if}
            <span class="ml-auto shrink-0 text-[11px] text-zinc-500">{item.kind}</span>
          </button>
        {:else}
          <div class="px-3 py-6 text-center text-sm text-zinc-500">No matches</div>
        {/each}
      </div>
    </div>
  </div>
{/if}
