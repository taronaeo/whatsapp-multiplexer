<script>
  // Shared contacts (vCards), like WhatsApp: avatar and name, then a Message button
  // for numbers that are on WhatsApp.
  import Avatar from './Avatar.svelte';
  import { wamMessageContact } from '$lib/state.svelte.js';
  let { cards } = $props();
</script>

<div class="-mx-1.5 mt-0.5 mb-1 grid w-64 max-w-[calc(100%+0.75rem)] gap-1.5">
  {#each cards as c, i (i)}
    {@const wa = c.phones.find((p) => p.jid)}
    <div class="overflow-hidden rounded-xl bg-foreground/5">
      <div class="flex items-center gap-3 px-3 py-2.5">
        <Avatar jid={wa?.jid || c.name} name={c.name} size="md" />
        <div class="min-w-0 flex-1">
          <div class="truncate font-medium">{c.name || 'Contact'}</div>
          {#each c.phones as p}
            <div class="truncate text-xs text-muted-foreground">{p.number}{p.label ? ` · ${p.label}` : ''}</div>
          {/each}
        </div>
      </div>
      {#if wa}
        <button type="button" class="w-full border-t border-foreground/10 py-2 text-sm font-medium text-brand-text hover:bg-foreground/5" onclick={() => wamMessageContact(wa.jid)}>
          Message
        </button>
      {/if}
    </div>
  {/each}
</div>
