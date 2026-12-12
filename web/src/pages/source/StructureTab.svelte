<script>
  let { detail } = $props();
  let files = $derived(Object.entries(detail.model || {}));
</script>

{#each files as [file, m]}
  <div class="mb-2 text-xs text-zinc-500 mono">{file}</div>
  <div class="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
    {#each m.blocks as b}
      <div class="card p-3.5">
        <div class="flex items-center gap-2">
          <span class="mono font-semibold {b.snippet ? 'text-violet-300' : 'text-emerald-300'}">{b.snippet ? `(${b.label})` : b.label}</span>
          {#if b.snippet}<span class="text-[11px] text-zinc-500">snippet</span>{/if}
          <span class="ml-auto text-[11px] text-zinc-600">line {b.line}</span>
        </div>
        {#if b.imports.length}
          <div class="mt-2 flex flex-wrap gap-1">
            {#each b.imports as i}<span class="chip bg-violet-400/10 text-violet-300 ring-violet-400/20">import {i}</span>{/each}
          </div>
        {/if}
        <div class="mt-2 flex flex-wrap gap-1">
          {#each b.plugins as p}<span class="chip mono bg-sky-400/[0.07] text-sky-200 ring-sky-400/15">{p}</span>{/each}
        </div>
        {#if b.zoneFiles.length}
          <div class="mt-2 text-xs text-zinc-500">zone files: <span class="mono text-zinc-300">{b.zoneFiles.join(', ')}</span></div>
        {/if}
      </div>
    {/each}
  </div>
{/each}
