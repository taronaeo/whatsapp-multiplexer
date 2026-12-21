<script>
  // A PDF, full screen: its pages as images, with a download button.
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import Download from '@lucide/svelte/icons/download';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { wamApi } from '$lib/api.js';
  import { WAM_VIEWER_BUTTON } from '$lib/format.js';

  let { open = $bindable(false), url, name } = $props();

  let pages = $state(0);
  let error = $state('');

  $effect(() => {
    if (!open || pages) return;
    error = '';
    wamApi(`${url.replace(/\/media$/, '')}/pdf`)
      .then((res) => (pages = res.pages))
      .catch((e) => (error = e.message));
  });
</script>

<Dialog.Root bind:open>
  <Dialog.Content
    showCloseButton={false}
    class="top-0 left-0 flex h-dvh w-screen max-w-none translate-x-0 translate-y-0 flex-col gap-0 rounded-none bg-black p-0 pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] text-white ring-0 sm:max-w-none"
  >
    <header class="grid shrink-0 grid-cols-[3rem_1fr_3rem] items-center gap-2 px-2.5 py-2">
      <Dialog.Close class={WAM_VIEWER_BUTTON} aria-label="Close">
        <ChevronLeft class="size-7 pr-0.5" />
      </Dialog.Close>
      <Dialog.Title class="truncate text-center text-base font-semibold">{name}</Dialog.Title>
      <a href="{url}?download=1" download={name} class={WAM_VIEWER_BUTTON} aria-label="Download">
        <Download class="size-5" />
      </a>
    </header>
    <!-- A tap beside the pages closes the viewer. -->
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="min-h-0 flex-1 overflow-y-auto" onclick={(e) => e.target.tagName !== 'IMG' && (open = false)}>
      {#if error}
        <p class="p-8 text-center text-sm text-white/70">{error}. You can still download it.</p>
      {:else if !pages}
        <p class="p-8 text-center text-sm text-white/70">Loading…</p>
      {/if}
      <div class="mx-auto grid max-w-3xl gap-2 px-2 pb-2">
        {#each { length: pages } as _, i (i)}
          <img src="{url.replace(/\/media$/, '')}/pdf/{i + 1}" alt="Page {i + 1}" loading="lazy" decoding="async" class="min-h-40 w-full bg-white" />
        {/each}
      </div>
    </div>
  </Dialog.Content>
</Dialog.Root>
