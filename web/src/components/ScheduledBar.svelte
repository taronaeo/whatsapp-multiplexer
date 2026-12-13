<script>
  // Messages waiting to be sent in this chat (and ones that failed), above the composer.
  import Clock from '@lucide/svelte/icons/clock';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import Paperclip from '@lucide/svelte/icons/paperclip';
  import CircleAlert from '@lucide/svelte/icons/circle-alert';
  import { Button } from '$lib/components/ui/button/index.js';
  import { wamState, wamAlert } from '$lib/state.svelte.js';
  import { wamFetchScheduled, wamCancelScheduled } from '$lib/api.js';
  import { cn } from '$lib/utils.js';

  let { jid } = $props();
  let list = $state([]);
  let open = $state(false);

  async function wamLoad(chat) {
    try {
      const rows = await wamFetchScheduled(chat);
      if (chat === jid) list = rows;
    } catch {
      /* not critical */
    }
  }

  $effect(() => {
    wamState.scheduledVersion[jid]; // reload when this chat's schedule changes
    wamLoad(jid);
  });

  const failed = $derived(list.filter((s) => s.status === 'failed').length);
  const wamWhen = (t) =>
    new Date(t).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });

  async function wamCancel(s) {
    try {
      await wamCancelScheduled(s.id);
      list = list.filter((x) => x.id !== s.id);
      wamAlert(s.status === 'failed' ? 'Dismissed' : 'Scheduled message cancelled');
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }
</script>

{#if list.length}
  <div class="mx-2 mb-1 overflow-hidden rounded-2xl bg-background/95 shadow-xs ring-1 ring-border md:mx-4">
    <button type="button" class="flex w-full items-center gap-2 px-3 py-2 text-left text-sm" aria-expanded={open} onclick={() => (open = !open)}>
      <Clock class="size-4 text-brand-text" />
      <span class="flex-1">
        {list.length - failed ? `${list.length - failed} scheduled` : ''}{list.length - failed && failed ? ' · ' : ''}{#if failed}<span class="text-destructive">{failed} failed</span>{/if}
      </span>
      <ChevronDown class={cn('size-4 text-muted-foreground transition-transform', open && 'rotate-180')} />
    </button>
    {#if open}
      <ul class="max-h-60 divide-y overflow-y-auto border-t">
        {#each list as s (s.id)}
          <li class="flex items-start gap-3 px-3 py-2">
            <div class="min-w-0 flex-1 text-sm">
              <div class={cn('text-xs font-medium', s.status === 'failed' ? 'text-destructive' : 'text-brand-text')}>
                {s.status === 'failed' ? 'Failed · was due' : s.status === 'sending' ? 'Sending…' : ''} {wamWhen(s.send_at)} · by {s.created_by}
              </div>
              {#if s.file_name}<div class="flex items-center gap-1 truncate text-muted-foreground"><Paperclip class="size-3.5 shrink-0" /> {s.file_name}</div>{/if}
              {#if s.text}<div class="line-clamp-2 whitespace-pre-wrap">{s.text}</div>{/if}
              {#if s.error}<div class="mt-0.5 flex items-start gap-1 text-xs text-destructive"><CircleAlert class="mt-px size-3.5 shrink-0" /> {s.error}</div>{/if}
            </div>
            {#if s.status !== 'sending'}
              <Button variant="ghost" size="sm" class="shrink-0" onclick={() => wamCancel(s)}>{s.status === 'failed' ? 'Dismiss' : 'Cancel'}</Button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </div>
{/if}
