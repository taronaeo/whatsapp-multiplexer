<script>
  // "View votes" under a poll, opening WhatsApp-style poll details: each option,
  // its vote count (a star on the leader) and who voted for it, with when.
  import Star from '@lucide/svelte/icons/star';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import Avatar from './Avatar.svelte';
  import { wamListTime, wamTime } from '$lib/format.js';

  let { m } = $props();
  let open = $state(false);
  const poll = $derived(m.poll);
  const top = $derived(Math.max(0, ...(poll?.options || []).map((o) => o.count)));
  const any = $derived(top > 0);

  function wamWhen(at) {
    const day = wamListTime(at);
    const time = wamTime(at);
    return day === time ? `Today ${time}` : `${day} ${time}`;
  }
</script>

{#if poll}
  <button
    type="button"
    class="mt-1 w-full py-1.5 text-center text-sm font-medium text-brand-text hover:underline disabled:text-muted-foreground disabled:no-underline"
    disabled={!any}
    onclick={() => (open = true)}
  >
    View votes
  </button>

  <Dialog.Root bind:open>
    <Dialog.Content class="max-h-[85vh] overflow-y-auto sm:max-w-md">
      <Dialog.Header>
        <Dialog.Title>Poll details</Dialog.Title>
      </Dialog.Header>
      <div class="rounded-xl bg-muted/50 px-4 py-3 text-[15px] font-semibold">{m.text}</div>
      <div class="grid gap-3">
        {#each poll.options as o (o.name)}
          <section class="rounded-xl bg-muted/50 px-4 py-3">
            <div class="flex items-center gap-2">
              <span class="min-w-0 flex-1 font-medium break-words">{o.name}</span>
              <span class="flex items-center gap-1 text-sm text-muted-foreground">
                {o.count}
                {o.count === 1 ? 'vote' : 'votes'}
                {#if any && o.count === top}<Star class="size-4 fill-current text-amber-400" aria-label="Most votes" />{/if}
              </span>
            </div>
            {#if o.voters.length}
              <ul class="mt-2 grid gap-2.5">
                {#each o.voters as v (v.jid)}
                  <li class="flex items-center gap-3">
                    <Avatar jid={v.jid} name={v.name} photo size="md" />
                    <span class="min-w-0 flex-1 truncate">{v.name}</span>
                    <span class="text-xs text-muted-foreground">{wamWhen(v.at)}</span>
                  </li>
                {/each}
              </ul>
            {/if}
          </section>
        {/each}
      </div>
    </Dialog.Content>
  </Dialog.Root>
{/if}
