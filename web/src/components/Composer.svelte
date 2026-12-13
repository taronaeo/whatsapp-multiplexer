<script>
  import SendHorizontal from '@lucide/svelte/icons/send-horizontal';
  import Check from '@lucide/svelte/icons/check';
  import X from '@lucide/svelte/icons/x';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Reply from '@lucide/svelte/icons/reply';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Textarea } from '$lib/components/ui/textarea/index.js';
  import { wamSenderName } from '$lib/format.js';

  let { replyTo, editing, disabled, onCancel, onSubmit } = $props();

  let text = $state('');
  let sending = $state(false);
  let input = $state(null);

  // Entering edit mode pre-fills the text; reply/edit both focus the input.
  $effect(() => {
    if (editing) text = editing.text;
    if (editing || replyTo) input?.focus();
  });

  async function wamSubmit() {
    const t = text.trim();
    if (!t || sending || disabled) return;
    sending = true;
    if (await onSubmit(t)) text = '';
    sending = false;
    input?.focus();
  }

  function wamCancel() {
    if (editing) text = '';
    onCancel();
  }

  function wamKey(e) {
    // Enter sends on devices with a physical keyboard; on touch devices Enter inserts a newline.
    const touch = matchMedia('(pointer: coarse)').matches;
    if (e.key === 'Enter' && !e.shiftKey && !touch) {
      e.preventDefault();
      wamSubmit();
    } else if (e.key === 'Escape' && (editing || replyTo)) {
      wamCancel();
    }
  }
</script>

<footer class="flex shrink-0 items-end gap-2 px-2 pt-2 pb-[max(env(safe-area-inset-bottom),0.5rem)] md:px-4 md:pb-3">
  <div class="min-w-0 flex-1 overflow-hidden rounded-3xl bg-background shadow-xs ring-1 ring-border">
    {#if replyTo || editing}
      <div class="m-1.5 mb-0 flex items-center gap-2 rounded-2xl border-l-4 border-primary bg-muted py-1.5 pr-1 pl-3">
        <span class="text-brand-text">{#if editing}<Pencil class="size-4" />{:else}<Reply class="size-4" />{/if}</span>
        <div class="min-w-0 flex-1">
          <div class="text-xs font-semibold text-brand-text">{editing ? 'Editing message' : replyTo.from_me ? 'You' : wamSenderName(replyTo)}</div>
          <div class="truncate text-xs text-muted-foreground">{(editing || replyTo).text}</div>
        </div>
        <Button variant="ghost" size="icon-sm" class="rounded-full" aria-label="Cancel" onclick={wamCancel}><X /></Button>
      </div>
    {/if}
    <Textarea
      bind:ref={input}
      bind:value={text}
      rows={1}
      placeholder={disabled ? 'WhatsApp is not connected' : 'Message'}
      {disabled}
      onkeydown={wamKey}
      class="field-sizing-content max-h-40 min-h-11 resize-none rounded-none border-0 bg-transparent px-4 py-3 text-base shadow-none focus-visible:ring-0 dark:bg-transparent md:text-[15px]"
    />
  </div>
  <Button
    size="icon-lg"
    class="size-11 shrink-0 rounded-full"
    aria-label={editing ? 'Save edit' : 'Send'}
    disabled={disabled || sending || !text.trim()}
    onclick={wamSubmit}
  >
    {#if editing}<Check class="size-5" />{:else}<SendHorizontal class="size-5" />{/if}
  </Button>
</footer>
