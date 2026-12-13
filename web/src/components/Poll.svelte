<script>
  // A poll inside a message bubble, laid out like WhatsApp: round check per option,
  // voters' avatars and count on the right, a bar underneath. Tapping votes.
  import Check from '@lucide/svelte/icons/check';
  import CheckCheck from '@lucide/svelte/icons/check-check';
  import Avatar from './Avatar.svelte';
  import { wamVotePoll } from '$lib/api.js';
  import { wamAlert } from '$lib/state.svelte.js';
  import { cn } from '$lib/utils.js';

  let { m } = $props();
  const poll = $derived(m.poll);
  const total = $derived((poll?.options || []).reduce((n, o) => n + o.count, 0));
  let busy = $state(false);

  async function wamVote(option) {
    if (busy) return;
    const mine = poll.options.filter((o) => o.mine).map((o) => o.name);
    let next;
    if (poll.selectable === 1) next = mine.includes(option) ? [] : [option];
    else next = mine.includes(option) ? mine.filter((o) => o !== option) : [...mine, option];
    busy = true;
    try {
      await wamVotePoll(m.chat_jid, m.id, next);
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      busy = false;
    }
  }
</script>

<div class="my-1 min-w-64">
  <div class="text-[15px] font-semibold">{m.text}</div>
  {#if poll}
    <div class="mt-0.5 mb-3 flex items-center gap-1 text-[13px] text-muted-foreground">
      {#if poll.selectable === 1}<Check class="size-3.5" />Select one{:else}<CheckCheck class="size-3.5" />Select one or more{/if}
    </div>
    <ul class="grid gap-3" aria-label="Poll options">
      {#each poll.options as o (o.name)}
        <li>
          <button type="button" class="w-full text-left disabled:opacity-60" disabled={busy} aria-pressed={o.mine} onclick={() => wamVote(o.name)}>
            <div class="flex items-center gap-2.5">
              <span
                class={cn(
                  'grid size-5 shrink-0 place-items-center rounded-full border-2',
                  o.mine ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/70'
                )}
              >
                {#if o.mine}<Check class="size-3.5" strokeWidth={3} />{/if}
              </span>
              <span class="min-w-0 flex-1 text-[15px] break-words">{o.name}</span>
              {#if o.count}
                <span class="flex -space-x-1.5">
                  {#each o.voters.slice(0, 3) as v (v.jid)}
                    <Avatar jid={v.jid} name={v.name} photo size="sm" class="size-5 text-[8px] ring-2 ring-bubble-out" />
                  {/each}
                </span>
              {/if}
              <span class="w-4 text-right text-sm tabular-nums text-muted-foreground">{o.count}</span>
            </div>
            <div class="mt-1.5 ml-7.5 h-1.5 overflow-hidden rounded-full bg-foreground/15">
              <div class="h-full rounded-full bg-primary transition-[width]" style:width="{total ? (o.count / total) * 100 : 0}%"></div>
            </div>
          </button>
        </li>
      {/each}
    </ul>
  {:else}
    <div class="mt-1 text-xs text-muted-foreground italic">Poll options aren't available.</div>
  {/if}
</div>
