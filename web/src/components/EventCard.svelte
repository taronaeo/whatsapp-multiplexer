<script>
  // A WhatsApp event: date tile, name, time, place, description, who's going, and RSVP.
  import MapPin from '@lucide/svelte/icons/map-pin';
  import Link from '@lucide/svelte/icons/link';
  import Clock from '@lucide/svelte/icons/clock';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import Avatar from './Avatar.svelte';
  import { wamRespondEvent } from '$lib/api.js';
  import { wamAlert } from '$lib/state.svelte.js';
  import { cn } from '$lib/utils.js';

  let { m } = $props();
  const ev = $derived(m.event);
  const start = $derived(new Date(ev.start));
  const end = $derived(ev.end ? new Date(ev.end) : null);
  const past = $derived((end || start) < new Date());
  const going = $derived(ev.going || []);
  let busy = $state(false);
  let open = $state(false);

  const day = (d) => d.toLocaleDateString([], { weekday: 'long', day: 'numeric', month: 'long' });
  const time = (d) => d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  const when = $derived(
    end
      ? end.toDateString() === start.toDateString()
        ? `${day(start)}, ${time(start)} – ${time(end)}`
        : `${day(start)}, ${time(start)} – ${day(end)}, ${time(end)}`
      : `${day(start)}, ${time(start)}`
  );

  async function wamRespond(r) {
    busy = true;
    try {
      await wamRespondEvent(m.chat_jid, m.id, r);
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  const choices = [
    ['going', 'Going'],
    ['maybe', 'Maybe'],
    ['not_going', 'Not going'],
  ];
  const groups = $derived([
    ['Going', ev.going || []],
    ['Maybe', ev.maybe || []],
    ["Can't go", ev.not_going || []],
  ]);
</script>

<div class="my-1 w-72 max-w-full">
  <div class="flex gap-3">
    <div class="grid w-12 shrink-0 place-items-center self-start overflow-hidden rounded-xl bg-background/60 text-center">
      <div class="w-full bg-destructive py-0.5 text-[10px] font-semibold text-white uppercase">{start.toLocaleDateString([], { month: 'short' })}</div>
      <div class="py-1 text-lg leading-none font-semibold">{start.getDate()}</div>
    </div>
    <div class="min-w-0 flex-1">
      <div class={cn('text-[15px] font-semibold', ev.canceled && 'line-through')}>{m.text}</div>
      {#if ev.canceled}<div class="text-xs font-medium text-destructive">Event cancelled</div>{:else if past}<div class="text-xs text-muted-foreground">Event ended</div>{/if}
      <div class="mt-1 flex items-start gap-1.5 text-sm text-muted-foreground"><Clock class="mt-0.5 size-3.5 shrink-0" />{when}</div>
      {#if ev.location}<div class="mt-0.5 flex items-start gap-1.5 text-sm text-muted-foreground"><MapPin class="mt-0.5 size-3.5 shrink-0" />{ev.location}</div>{/if}
      {#if ev.join_link}
        <a href={ev.join_link} target="_blank" rel="noopener noreferrer" class="mt-0.5 flex items-center gap-1.5 text-sm text-brand-text"><Link class="size-3.5 shrink-0" />Join call</a>
      {/if}
    </div>
  </div>
  {#if ev.description}<p class="mt-2 text-sm whitespace-pre-wrap">{ev.description}</p>{/if}

  <button type="button" class="mt-2 flex items-center gap-2 text-sm text-muted-foreground hover:underline" onclick={() => (open = true)}>
    {#if going.length}
      <span class="flex -space-x-1.5">
        {#each going.slice(0, 3) as v (v.jid)}<Avatar jid={v.jid} name={v.name} photo size="sm" class="size-5 text-[8px] ring-2 ring-bubble-in" />{/each}
      </span>
    {/if}
    {going.length} going
  </button>

  {#if !ev.canceled}
    <div class="-mx-3 mt-2 grid grid-cols-3 border-t border-foreground/10">
      {#each choices as [key, label]}
        <button
          type="button"
          disabled={busy}
          class={cn('py-2 text-sm font-medium text-brand-text hover:bg-foreground/5 disabled:opacity-60', ev.mine === key && 'bg-brand-soft')}
          aria-pressed={ev.mine === key}
          onclick={() => wamRespond(key)}
        >
          {label}
        </button>
      {/each}
    </div>
  {/if}
</div>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[85vh] overflow-y-auto sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>{m.text}</Dialog.Title>
      <Dialog.Description>{when}</Dialog.Description>
    </Dialog.Header>
    <div class="grid gap-3">
      {#each groups as [label, people]}
        <section class="rounded-xl bg-muted/50 px-4 py-3">
          <div class="flex justify-between text-sm font-medium"><span>{label}</span><span class="text-muted-foreground">{people.length}</span></div>
          {#if people.length}
            <ul class="mt-2 grid gap-2.5">
              {#each people as v (v.jid)}
                <li class="flex items-center gap-3">
                  <Avatar jid={v.jid} name={v.name} photo size="md" />
                  <span class="min-w-0 flex-1 truncate">{v.name}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </section>
      {/each}
    </div>
  </Dialog.Content>
</Dialog.Root>
