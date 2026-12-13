<script>
  // Share a contact card: pick from the organisation's contacts or the phone's, or type one.
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import Avatar from './Avatar.svelte';
  import { wamSendContactCard } from '$lib/api.js';
  import { wamState, wamAlert, wamLoadPhoneContacts } from '$lib/state.svelte.js';

  let { jid, open = $bindable(false) } = $props();
  let q = $state('');
  let sending = $state(false);

  $effect(() => {
    if (open) {
      q = '';
      if (!wamState.phoneContacts.length) wamLoadPhoneContacts().catch(() => {});
    }
  });

  const all = $derived.by(() => {
    const seen = new Set();
    return [...wamState.contacts, ...wamState.phoneContacts]
      .filter((c) => c.name && c.phone && !seen.has(c.jid) && seen.add(c.jid))
      .sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }));
  });
  const shown = $derived.by(() => {
    const t = q.trim().toLowerCase();
    const d = t.replace(/\D/g, '');
    return all.filter((c) => !t || c.name.toLowerCase().includes(t) || (d && c.phone.includes(d))).slice(0, 100);
  });

  async function wamShare(c) {
    sending = true;
    try {
      await wamSendContactCard(jid, c.name, c.phone);
      open = false;
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      sending = false;
    }
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="flex max-h-[85vh] flex-col sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>Share contact</Dialog.Title>
    </Dialog.Header>
    <Input bind:value={q} placeholder="Search name or number" class="h-10" aria-label="Search contacts" />
    <ul class="-mx-2 min-h-0 flex-1 overflow-y-auto">
      {#each shown as c (c.jid)}
        <li>
          <button type="button" disabled={sending} class="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left hover:bg-muted disabled:opacity-60" onclick={() => wamShare(c)}>
            <Avatar jid={c.jid} name={c.name} size="md" />
            <span class="min-w-0 flex-1">
              <span class="block truncate font-medium">{c.name}</span>
              <span class="block truncate text-xs text-muted-foreground">+{c.phone}</span>
            </span>
          </button>
        </li>
      {:else}
        <li class="px-2 py-6 text-center text-sm text-muted-foreground">No contacts found.</li>
      {/each}
    </ul>
    <Dialog.Footer><Button variant="outline" onclick={() => (open = false)}>Cancel</Button></Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
