<script>
  import { toasts } from '../lib/state.svelte.js';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import CircleX from '@lucide/svelte/icons/circle-x';
  import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
  import Info from '@lucide/svelte/icons/info';

  const style = {
    ok: ['text-emerald-300', CircleCheck],
    error: ['text-rose-300', CircleX],
    warn: ['text-amber-300', AlertTriangle],
    info: ['text-sky-300', Info],
  };
</script>

<div class="pointer-events-none fixed top-16 right-4 z-[60] flex w-96 max-w-[calc(100vw-2rem)] flex-col gap-2">
  {#each toasts as t (t.id)}
    {@const [color, Icon] = style[t.kind] || style.info}
    <div class="card pointer-events-auto flex animate-slide-up items-start gap-2.5 border-white/10 bg-zinc-900/95 px-3.5 py-3 text-sm">
      <Icon size={16} class="mt-0.5 shrink-0 {color}" />
      <div class="text-zinc-200">{t.message}</div>
    </div>
  {/each}
</div>
