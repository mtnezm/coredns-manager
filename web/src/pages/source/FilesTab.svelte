<script>
  import { pending, stage, isEditing } from '../../lib/state.svelte.js';
  import { route, setQuery } from '../../lib/router.svelte.js';
  import CodeEditor from '../../components/CodeEditor.svelte';
  import FileCode from '@lucide/svelte/icons/file-code';
  import Globe from '@lucide/svelte/icons/globe';
  import File from '@lucide/svelte/icons/file';
  import Check from '@lucide/svelte/icons/check';
  import Undo2 from '@lucide/svelte/icons/undo-2';

  let { detail, writable } = $props();
  let editable = $derived(writable && isEditing());

  let sel = $state(route.query.get('file') || '');
  $effect(() => {
    if (!detail.files.some((f) => f.path === sel)) sel = detail.files[0]?.path;
  });
  $effect(() => setQuery('file', sel));
  let file = $derived(detail.files.find((f) => f.path === sel));
  let zone = $derived(detail.zones?.find((z) => z.path === sel));

  // the editor buffer: staged content if any, else the file
  const stagedContent = (p) => pending[detail.id]?.ops.findLast((o) => o.op === 'file.set' && o.path === p)?.content;
  let buf = $state('');
  $effect(() => {
    buf = stagedContent(sel) ?? file?.content ?? '';
  });
  let otherOps = $derived((pending[detail.id]?.ops || []).filter((o) => o.op !== 'file.set' && o.path === sel));
  let dirty = $derived(file && buf !== (stagedContent(sel) ?? file.content));

  function stageFile() {
    const p = pending[detail.id];
    if (p) {
      const i = p.ops.findIndex((o) => o.op === 'file.set' && o.path === sel);
      if (i >= 0) p.ops.splice(i, 1);
    }
    if (buf !== file.content) stage(detail.id, detail.rev, { op: 'file.set', path: sel, content: buf }, `${sel}: edit`);
    else if (p && !p.ops.length) delete pending[detail.id];
  }
  const icon = (k) => (k === 'corefile' ? FileCode : k === 'zone' ? Globe : File);
</script>

<div class="grid gap-4 lg:grid-cols-[14rem_1fr]">
  <div class="card h-fit p-1.5">
    {#each detail.files as f}
      {@const Icon = icon(f.kind)}
      <button
        class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-sm transition {sel === f.path ? 'bg-white/[0.07] text-zinc-50' : 'text-zinc-400 hover:bg-white/[0.04] hover:text-zinc-200'}"
        onclick={() => (sel = f.path)}
      >
        <Icon size={14} class="shrink-0" />
        <span class="mono truncate">{f.path}</span>
        {#if stagedContent(f.path) !== undefined}<span class="ml-auto h-1.5 w-1.5 rounded-full bg-amber-400"></span>{/if}
      </button>
    {/each}
  </div>

  <div class="card flex min-h-[60vh] flex-col overflow-hidden">
    <div class="flex flex-wrap items-center gap-3 border-b border-white/[0.06] px-4 py-2.5 text-sm">
      <span class="mono text-zinc-100">{sel}</span>
      <span class="text-xs text-zinc-500">{file?.kind}{file ? ` · ${file.size} bytes` : ''}</span>
      {#if zone}
        {#if zone.error}<span class="chip bg-rose-500/10 text-rose-300 ring-rose-500/25">{zone.error}</span>
        {:else}<span class="chip bg-white/[0.03] text-zinc-400 ring-white/10">{zone.origin} · serial {zone.serial} · {zone.records} records</span>{/if}
      {/if}
      <div class="ml-auto flex items-center gap-2">
        {#if !editable && writable}<span class="text-xs text-zinc-500">Read-only mode</span>{/if}
        {#if editable && dirty}
          <button class="btn-ghost text-xs" onclick={() => (buf = stagedContent(sel) ?? file.content)}><Undo2 size={13} /> Revert</button>
          <button class="btn-warn py-1 text-xs" disabled={otherOps.length > 0} onclick={stageFile}><Check size={13} /> Stage edit</button>
        {/if}
      </div>
    </div>
    {#if otherOps.length && editable}
      <div class="border-b border-amber-400/20 bg-amber-400/[0.06] px-4 py-2 text-xs text-amber-200">
        This file has staged structured changes ({otherOps.length}). Apply or discard them before editing it by hand.
      </div>
    {/if}
    {#if zone && editable}
      <div class="border-b border-white/[0.06] px-4 py-1.5 text-xs text-zinc-500">The SOA serial is bumped automatically if you change records without changing it.</div>
    {/if}
    <div class="flex-1 overflow-auto">
      {#key sel}
        <CodeEditor bind:value={buf} readonly={!editable || otherOps.length > 0} kind={file?.kind} />
      {/key}
    </div>
  </div>
</div>
