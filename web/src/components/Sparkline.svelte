<script>
  let { points = [], height = 36, class: cls = '' } = $props();
  const W = 200;
  let path = $derived.by(() => {
    const v = points.map((p) => p.qps ?? 0);
    if (v.length < 2) return null;
    const max = Math.max(...v, 0.001);
    const step = W / (v.length - 1);
    const pts = v.map((y, i) => [i * step, height - 2 - (y / max) * (height - 6)]);
    const line = pts.map((p, i) => (i ? 'L' : 'M') + p[0].toFixed(1) + ' ' + p[1].toFixed(1)).join(' ');
    return { line, area: `${line} L ${W} ${height} L 0 ${height} Z` };
  });
  const id = 'g' + Math.random().toString(36).slice(2);
</script>

<svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" class="w-full {cls}" style="height:{height}px">
  {#if path}
    <defs>
      <linearGradient {id} x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" stop-color="rgb(52 211 153)" stop-opacity="0.35" />
        <stop offset="1" stop-color="rgb(52 211 153)" stop-opacity="0" />
      </linearGradient>
    </defs>
    <path d={path.area} fill="url(#{id})" />
    <path d={path.line} fill="none" stroke="rgb(52 211 153)" stroke-width="1.5" vector-effect="non-scaling-stroke" />
  {:else}
    <line x1="0" x2={W} y1={height - 2} y2={height - 2} stroke="rgb(255 255 255 / 0.08)" stroke-dasharray="3 4" />
  {/if}
</svg>
