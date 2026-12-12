<script>
  import { pending, stage, isEditing } from '../../lib/state.svelte.js';
  import { route, setQuery } from '../../lib/router.svelte.js';
  import Search from '@lucide/svelte/icons/search';
  import Plus from '@lucide/svelte/icons/plus';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash from '@lucide/svelte/icons/trash';
  import Check from '@lucide/svelte/icons/check';
  import X from '@lucide/svelte/icons/x';
  import Undo2 from '@lucide/svelte/icons/undo-2';

  let { detail, writable } = $props();

  let q = $state(route.query.get('q') || '');
  $effect(() => setQuery('q', q));

  let editable = $derived(writable && isEditing());
  const key = (ip, names) => ip + ' ' + names.join(' ');

  // hosts blocks across Corefile(s)
  let blocks = $derived(
    Object.entries(detail.model || {}).flatMap(([file, m]) => (m.hosts || []).map((h) => ({ ...h, file })))
  );

  // overlay staged ops so the table shows the result
  let staged = $derived(pending[detail.id]?.ops || []);
  function overlay(hb) {
    const ops = staged.filter((o) => o.path === hb.file && o.block === hb.block && o.op?.startsWith('hosts.'));
    const deleted = new Set(ops.filter((o) => o.op === 'hosts.delete').map((o) => key(o.ip, o.names)));
    const updated = new Map(ops.filter((o) => o.op === 'hosts.update').map((o) => [key(o.oldIp, o.oldNames), o]));
    const rows = hb.entries.map((e) => {
      const k = key(e.ip, e.names);
      if (deleted.has(k)) return { ...e, state: 'deleted', k };
      const u = updated.get(k);
      if (u) return { ...e, ip: u.ip, names: u.names, was: e, state: 'updated', k };
      return { ...e, state: '', k };
    });
    for (const o of ops.filter((o) => o.op === 'hosts.add'))
      rows.push({ ip: o.ip, names: o.names, section: o.section, state: 'added', k: key(o.ip, o.names) });
    return rows;
  }

  function filtered(rows) {
    const s = q.trim().toLowerCase();
    if (!s) return rows;
    return rows.filter((r) => (r.ip + ' ' + r.names.join(' ') + ' ' + (r.section || '')).toLowerCase().includes(s));
  }

  function grouped(rows, sections) {
    const order = ['', ...sections];
    const g = new Map(order.map((s) => [s, []]));
    for (const r of rows) {
      if (!g.has(r.section || '')) g.set(r.section || '', []);
      g.get(r.section || '').push(r);
    }
    return [...g.entries()].filter(([, rs]) => rs.length);
  }

  // inline edit / add
  let editing = $state(null); // row key
  let form = $state({ ip: '', names: '', section: '' });
  let adding = $state(null); // block label
  let formErr = $state('');

  const ipOk = (ip) => /^(\d{1,3}\.){3}\d{1,3}$/.test(ip) && ip.split('.').every((n) => +n <= 255) || /^[0-9a-f:]+:[0-9a-f:]*$/i.test(ip);
  const parseNames = (s) => s.split(/[\s,]+/).filter(Boolean);

  function startEdit(r) {
    editing = r.k;
    adding = null;
    form = { ip: r.ip, names: r.names.join(' '), section: r.section || '' };
    formErr = '';
  }
  function startAdd(hb, section = '') {
    adding = hb.block;
    editing = null;
    form = { ip: '', names: '', section: section || hb.sections.at(-1) || '' };
    formErr = '';
  }
  function validate() {
    if (!ipOk(form.ip.trim())) return (formErr = 'Enter a valid IPv4/IPv6 address'), false;
    if (!parseNames(form.names).length) return (formErr = 'Enter at least one name'), false;
    return true;
  }
  function saveEdit(hb, r) {
    if (!validate()) return;
    const ip = form.ip.trim(), names = parseNames(form.names);
    if (ip === r.ip && names.join(' ') === r.names.join(' ')) return (editing = null);
    const orig = r.was || r;
    stage(detail.id, detail.rev, { op: 'hosts.update', path: hb.file, block: hb.block, oldIp: orig.ip, oldNames: orig.names, ip, names }, `${hb.block}: ${names.join(' ')} → ${ip}`);
    editing = null;
  }
  function saveAdd(hb) {
    if (!validate()) return;
    const ip = form.ip.trim(), names = parseNames(form.names);
    stage(detail.id, detail.rev, { op: 'hosts.add', path: hb.file, block: hb.block, section: form.section, ip, names }, `${hb.block}: add ${names.join(' ')}`);
    adding = null;
  }
  function del(hb, r) {
    stage(detail.id, detail.rev, { op: 'hosts.delete', path: hb.file, block: hb.block, ip: r.ip, names: r.names }, `${hb.block}: remove ${r.names.join(' ')}`);
  }
  function undo(r, hb) {
    const ops = pending[detail.id].ops;
    const i = ops.findIndex(
      (o) =>
        o.path === hb.file && o.block === hb.block &&
        ((o.op === 'hosts.delete' && key(o.ip, o.names) === r.k) ||
          (o.op === 'hosts.update' && key(o.oldIp, o.oldNames) === r.k) ||
          (o.op === 'hosts.add' && key(o.ip, o.names) === r.k))
    );
    if (i >= 0) ops.splice(i, 1);
    if (!ops.length) delete pending[detail.id];
  }
</script>

<div class="mb-4 flex flex-wrap items-center gap-3">
  <div class="relative w-full max-w-sm">
    <Search size={14} class="absolute top-1/2 left-3 -translate-y-1/2 text-zinc-500" />
    <input class="input pl-8" placeholder="Filter by name, IP or section…" bind:value={q} />
  </div>
  {#if writable && !isEditing()}
    <span class="text-xs text-zinc-500">Switch to <span class="text-amber-300">Edit</span> mode to add or change entries.</span>
  {/if}
</div>

{#each blocks as hb (hb.file + hb.block)}
  {@const rows = filtered(overlay(hb))}
  <section class="card mb-5 overflow-hidden">
    <div class="flex items-center gap-3 border-b border-white/[0.06] px-4 py-3">
      <h3 class="mono font-semibold text-emerald-300">{hb.block}</h3>
      <span class="text-xs text-zinc-500">{hb.entries.length} entries · {hb.file}:{hb.line}</span>
      {#if hb.options.length}<span class="mono text-xs text-zinc-500">{hb.options.join(' · ')}</span>{/if}
      {#if editable}
        <button class="btn-outline ml-auto py-1 text-xs" onclick={() => startAdd(hb)}><Plus size={13} /> Add host</button>
      {/if}
    </div>

    {#if adding === hb.block}
      <div class="grid animate-fade-in gap-2 border-b border-white/[0.06] bg-emerald-400/[0.03] px-4 py-3 sm:grid-cols-[10rem_1fr_12rem_auto]">
        <input class="input mono" placeholder="10.0.0.10" bind:value={form.ip} />
        <input class="input mono" placeholder="host.example.lab [alias …]" bind:value={form.names} onkeydown={(e) => e.key === 'Enter' && saveAdd(hb)} />
        <select class="input" bind:value={form.section}>
          <option value="">(no section)</option>
          {#each hb.sections as s}<option value={s}>{s}</option>{/each}
        </select>
        <div class="flex gap-1">
          <button class="btn-primary" onclick={() => saveAdd(hb)}><Check size={14} /> Stage</button>
          <button class="btn-ghost" onclick={() => (adding = null)}><X size={14} /></button>
        </div>
        {#if formErr}<div class="text-xs text-rose-300 sm:col-span-4">{formErr}</div>{/if}
      </div>
    {/if}

    {#if rows.length === 0}
      <div class="px-4 py-6 text-center text-sm text-zinc-500">{q ? 'No entries match the filter.' : 'No entries.'}</div>
    {/if}
    {#each grouped(rows, hb.sections) as [section, rs]}
      {#if section}
        <div class="flex items-center gap-2 bg-white/[0.02] px-4 py-1.5 text-[11px] font-semibold tracking-wide text-zinc-400 uppercase">
          {section}
          <span class="font-normal text-zinc-600">{rs.length}</span>
          {#if editable}
            <button class="ml-auto text-zinc-500 normal-case hover:text-emerald-300" onclick={() => startAdd(hb, section)}><Plus size={12} class="inline" /> add</button>
          {/if}
        </div>
      {/if}
      {#each rs as r (r.k + r.state)}
        {#if editing === r.k}
          <div class="grid gap-2 bg-sky-400/[0.04] px-4 py-2 sm:grid-cols-[10rem_1fr_auto]">
            <input class="input mono" bind:value={form.ip} />
            <input class="input mono" bind:value={form.names} onkeydown={(e) => e.key === 'Enter' && saveEdit(hb, r)} />
            <div class="flex gap-1">
              <button class="btn-primary" onclick={() => saveEdit(hb, r)}><Check size={14} /> Stage</button>
              <button class="btn-ghost" onclick={() => (editing = null)}><X size={14} /></button>
            </div>
            {#if formErr}<div class="text-xs text-rose-300 sm:col-span-3">{formErr}</div>{/if}
          </div>
        {:else}
          <div
            class="group grid grid-cols-[9rem_1fr_auto] items-center gap-3 border-t border-white/[0.03] px-4 py-1.5 text-sm first:border-t-0 hover:bg-white/[0.02]
              {r.state === 'deleted' ? 'bg-rose-500/[0.05]' : r.state === 'added' ? 'bg-emerald-400/[0.05]' : r.state === 'updated' ? 'bg-sky-400/[0.05]' : ''}"
          >
            <span class="mono tabular-nums {r.state === 'deleted' ? 'text-zinc-600 line-through' : 'text-amber-200/90'}">
              {r.ip}{#if r.was && r.was.ip !== r.ip}<span class="ml-1 text-zinc-600 line-through">{r.was.ip}</span>{/if}
            </span>
            <span class="mono truncate {r.state === 'deleted' ? 'text-zinc-600 line-through' : 'text-zinc-100'}">
              {r.names[0]}{#if r.names.length > 1}<span class="text-zinc-500"> {r.names.slice(1).join(' ')}</span>{/if}
            </span>
            <span class="flex items-center gap-1">
              {#if r.state}
                <span class="chip {r.state === 'deleted' ? 'bg-rose-500/10 text-rose-300 ring-rose-500/25' : r.state === 'added' ? 'bg-emerald-400/10 text-emerald-300 ring-emerald-400/20' : 'bg-sky-400/10 text-sky-300 ring-sky-400/20'}">{r.state}</span>
                <button class="btn-ghost p-1" title="Undo" onclick={() => undo(r, hb)}><Undo2 size={13} /></button>
              {:else if editable}
                <button class="btn-ghost p-1 opacity-0 group-hover:opacity-100" title="Edit" onclick={() => startEdit(r)}><Pencil size={13} /></button>
                <button class="btn-ghost p-1 opacity-0 group-hover:opacity-100 hover:text-rose-300" title="Remove" onclick={() => del(hb, r)}><Trash size={13} /></button>
              {/if}
            </span>
          </div>
        {/if}
      {/each}
    {/each}
  </section>
{:else}
  <div class="card p-8 text-center text-sm text-zinc-500">This configuration has no inline <span class="mono">hosts</span> blocks.</div>
{/each}
