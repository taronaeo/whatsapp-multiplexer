<script>
  // A photo, full screen like WhatsApp: the back button, Esc or a tap on the
  // black around the picture closes it.
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { WAM_VIEWER_BUTTON } from '$lib/format.js';

  let { open = $bindable(false), src, title, subtitle = '', caption = '' } = $props();

  // The image element fills the screen, so work out where the picture itself is.
  function wamCloseOutside(e) {
    const img = e.currentTarget;
    const box = img.getBoundingClientRect();
    const scale = Math.min(box.width / img.naturalWidth, box.height / img.naturalHeight);
    const dx = Math.abs(e.clientX - (box.left + box.width / 2));
    const dy = Math.abs(e.clientY - (box.top + box.height / 2));
    if (dx > (img.naturalWidth * scale) / 2 || dy > (img.naturalHeight * scale) / 2) open = false;
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content
    showCloseButton={false}
    class="top-0 left-0 flex h-dvh w-screen max-w-none translate-x-0 translate-y-0 flex-col gap-0 rounded-none bg-black p-0 pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] text-white ring-0 sm:max-w-none"
  >
    <Dialog.Title class="sr-only">{caption || title}</Dialog.Title>
    <header class="grid shrink-0 grid-cols-[3rem_1fr_3rem] items-center gap-2 px-2.5 py-2">
      <Dialog.Close class={WAM_VIEWER_BUTTON} aria-label="Close">
        <ChevronLeft class="size-7 pr-0.5" />
      </Dialog.Close>
      <div class="min-w-0 text-center">
        <div class="truncate font-semibold">{title}</div>
        {#if subtitle}<div class="text-xs text-white/70">{subtitle}</div>{/if}
      </div>
    </header>
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
    <img {src} alt={caption || title} class="min-h-0 w-full flex-1 object-contain" onclick={wamCloseOutside} />
    {#if caption}
      <p class="max-h-[20dvh] shrink-0 overflow-y-auto px-4 py-3 text-center text-sm whitespace-pre-wrap">{caption}</p>
    {/if}
  </Dialog.Content>
</Dialog.Root>
