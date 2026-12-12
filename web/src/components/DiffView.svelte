<script>
  let { diff = '' } = $props();
  let lines = $derived(
    diff
      .split('\n')
      .filter((l, i, a) => !(i === a.length - 1 && l === ''))
      .filter((l) => !l.startsWith('--- ') && !l.startsWith('+++ '))
  );
  const cls = (l) =>
    l.startsWith('@@')
      ? 'bg-sky-400/[0.06] text-sky-300/80'
      : l.startsWith('+')
        ? 'bg-emerald-400/[0.09] text-emerald-200'
        : l.startsWith('-')
          ? 'bg-rose-500/[0.09] text-rose-200'
          : 'text-zinc-400';
</script>

<div class="overflow-x-auto rounded-lg border border-white/[0.06] bg-zinc-950/70 py-1">
  <pre class="mono min-w-fit leading-[1.55] [tab-size:8]">{#each lines as l}<div class="px-3 whitespace-pre {cls(l)}"><span class="mr-3 inline-block w-3 select-none opacity-60">{l[0] === '@' ? '' : l[0] || ' '}</span>{l.startsWith('@@') ? l : l.slice(1)}</div>{/each}</pre>
</div>
