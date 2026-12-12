<script>
  import X from '@lucide/svelte/icons/x';
  let { open = $bindable(false), title = '', size = 'max-w-3xl', onclose, children, footer } = $props();

  function close() {
    open = false;
    onclose?.();
  }
  function onkey(e) {
    if (open && e.key === 'Escape') close();
  }
</script>

<svelte:window onkeydown={onkey} />

{#if open}
  <div class="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto p-4 pt-[8vh]">
    <button class="fixed inset-0 animate-fade-in bg-black/60 backdrop-blur-sm" aria-label="Close" onclick={close}></button>
    <div class="card relative w-full {size} animate-slide-up border-white/10 bg-zinc-900/95" role="dialog" aria-modal="true">
      <div class="flex items-center justify-between border-b border-white/[0.06] px-5 py-3.5">
        <h2 class="text-[15px] font-semibold text-zinc-50">{title}</h2>
        <button class="btn-ghost -mr-2 p-1.5" onclick={close} aria-label="Close"><X size={16} /></button>
      </div>
      <div class="max-h-[70vh] overflow-y-auto px-5 py-4">
        {@render children?.()}
      </div>
      {#if footer}
        <div class="flex items-center justify-end gap-2 border-t border-white/[0.06] px-5 py-3">
          {@render footer()}
        </div>
      {/if}
    </div>
  </div>
{/if}
