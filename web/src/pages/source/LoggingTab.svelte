<script>
  import { pending, stage, isEditing } from '../../lib/state.svelte.js';
  import { logLevels } from '../../components/ui.js';
  import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
  import Bug from '@lucide/svelte/icons/bug';

  let { detail, writable } = $props();
  let editable = $derived(writable && isEditing());

  let blocks = $derived(Object.entries(detail.model || {}).flatMap(([file, m]) => (m.logs || []).map((l) => ({ ...l, file }))));
  let staged = $derived(pending[detail.id]?.ops || []);

  const stagedLevel = (b) => staged.findLast((o) => o.op === 'log.set' && o.path === b.file && o.block === b.block)?.level;
  const stagedDebug = (b) => staged.findLast((o) => o.op === 'debug.set' && o.path === b.file && o.block === b.block)?.on;

  function replaceStaged(b, opName, op, label) {
    const p = pending[detail.id];
    if (p) {
      const i = p.ops.findIndex((o) => o.op === opName && o.path === b.file && o.block === b.block);
      if (i >= 0) p.ops.splice(i, 1);
      if (!p.ops.length) delete pending[detail.id];
    }
    if (op) stage(detail.id, detail.rev, op, label);
  }

  function setLevel(b, level) {
    const lbl = logLevels.find((l) => l.value === level)?.label;
    if (level === b.level) replaceStaged(b, 'log.set', null);
    else replaceStaged(b, 'log.set', { op: 'log.set', path: b.file, block: b.block, level }, `${b.block}: logging → ${lbl}`);
  }
  function setDebug(b, on) {
    if (on === b.debug) replaceStaged(b, 'debug.set', null);
    else replaceStaged(b, 'debug.set', { op: 'debug.set', path: b.file, block: b.block, on }, `${b.block}: debug ${on ? 'on' : 'off'}`);
  }

  const levelName = (v) => logLevels.find((l) => l.value === v)?.label || (v === 'custom' ? 'Custom' : v === 'suspect' ? 'Misconfigured' : v);
</script>

<div class="card mb-4 p-4 text-sm text-zinc-400">
  CoreDNS has no runtime log level: query logging is the <span class="mono text-zinc-200">log</span> plugin, filtered by response class, and is set
  per server block in the Corefile. Changing it here is a configuration change ({detail.delivery === 'git' ? 'a commit that CI deploys' : 'applied and verified by the app'}).
  Failures are always logged by the <span class="mono text-zinc-200">errors</span> plugin.
</div>

<div class="card divide-y divide-white/[0.05]">
  {#each blocks as b (b.file + b.block)}
    {@const sl = stagedLevel(b)}
    {@const sd = stagedDebug(b)}
    {@const cur = sl ?? b.level}
    <div class="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
      <div class="min-w-40">
        <div class="mono font-semibold text-emerald-300">{b.block}</div>
        <div class="text-xs text-zinc-500">
          {b.file}:{b.line}{#if b.via} · {b.via}{/if}
        </div>
      </div>
      <div class="flex rounded-lg border border-white/10 bg-white/[0.02] p-0.5">
        {#each logLevels as l}
          <button
            class="rounded-md px-2.5 py-1 text-xs transition disabled:cursor-not-allowed {cur === l.value
              ? sl
                ? 'bg-amber-400 text-zinc-950'
                : 'bg-white/10 text-zinc-50'
              : 'text-zinc-400 enabled:hover:text-zinc-100'}"
            title={l.hint}
            disabled={!editable}
            onclick={() => setLevel(b, l.value)}>{l.label}</button
          >
        {/each}
      </div>
      {#if b.level === 'custom' && !sl}
        <span class="chip bg-white/[0.04] text-zinc-300 ring-white/10" title={b.raw}>Custom: {b.raw?.split('\n')[0]}</span>
      {/if}
      <button
        class="chip transition disabled:cursor-not-allowed {(sd ?? b.debug) ? 'bg-fuchsia-400/10 text-fuchsia-300 ring-fuchsia-400/25' : 'bg-white/[0.03] text-zinc-500 ring-white/10'} {sd !== undefined ? 'outline outline-amber-400/60' : ''}"
        disabled={!editable}
        title="debug plugin: disables panic recovery and logs extra detail"
        onclick={() => setDebug(b, !(sd ?? b.debug))}
      >
        <Bug size={12} /> debug {(sd ?? b.debug) ? 'on' : 'off'}
      </button>
      {#if b.warning && !sl}
        <div class="flex w-full items-start gap-2 rounded-lg border border-amber-400/20 bg-amber-400/[0.06] px-3 py-2 text-xs text-amber-200">
          <AlertTriangle size={14} class="mt-px shrink-0" />
          <span><b>{levelName(b.level)}:</b> {b.warning}</span>
        </div>
      {/if}
    </div>
  {:else}
    <div class="p-6 text-center text-sm text-zinc-500">No server blocks.</div>
  {/each}
</div>
