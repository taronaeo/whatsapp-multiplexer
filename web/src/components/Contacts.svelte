<script>
  import Search from '@lucide/svelte/icons/search';
  import Upload from '@lucide/svelte/icons/upload';
  import UserPlus from '@lucide/svelte/icons/user-plus';
  import Users from '@lucide/svelte/icons/users';
  import EllipsisVertical from '@lucide/svelte/icons/ellipsis-vertical';
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
  import { wamState, wamMessageContact, wamAlert } from '$lib/state.svelte.js';
  import { wamDeleteContact } from '$lib/api.js';
  import { wamJidLabel } from '$lib/format.js';
  import Avatar from './Avatar.svelte';
  import ContactDialog from './ContactDialog.svelte';
  import ImportDialog from './ImportDialog.svelte';

  let query = $state('');
  let importOpen = $state(false);
  let editOpen = $state(false);
  let editing = $state(null);
  let pendingDelete = $state(null);

  const isAdmin = $derived(!!wamState.me?.is_admin);

  const visible = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return wamState.contacts;
    const digits = q.replace(/\D/g, '');
    return wamState.contacts.filter(
      (c) =>
        c.name.toLowerCase().includes(q) ||
        (digits && c.phone.includes(digits)) ||
        c.notes?.toLowerCase().includes(q)
    );
  });

  // Group under the first letter of the name, like a phone's address book.
  const groups = $derived.by(() => {
    const out = [];
    for (const c of visible) {
      const ch = c.name.trim()[0]?.toUpperCase() || '#';
      const letter = /\p{L}/u.test(ch) ? ch : '#';
      if (out.at(-1)?.letter !== letter) out.push({ letter, items: [] });
      out.at(-1).items.push(c);
    }
    return out;
  });

  function wamEdit(c) {
    editing = c;
    editOpen = true;
  }

  async function wamConfirmDelete() {
    const c = pendingDelete;
    pendingDelete = null;
    try {
      await wamDeleteContact(c.jid);
      wamAlert(`Deleted ${c.name}`);
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }
</script>

<section class="flex h-full min-h-0 flex-col">
  <header class="flex items-center gap-1 px-4 pt-[max(env(safe-area-inset-top),0.75rem)] pb-2 md:max-w-3xl md:px-6 md:pr-5">
    <h1 class="flex-1 text-2xl font-semibold tracking-tight">Contacts</h1>
    {#if isAdmin}
      <Button variant="ghost" size="icon-lg" class="rounded-full sm:hidden" aria-label="Import CSV" onclick={() => (importOpen = true)}><Upload class="size-5" /></Button>
      <Button variant="ghost" size="icon-lg" class="rounded-full sm:hidden" aria-label="Add contact" onclick={() => wamEdit(null)}><UserPlus class="size-5" /></Button>
      <div class="hidden gap-2 sm:flex">
        <Button variant="outline" size="lg" onclick={() => (importOpen = true)}><Upload /> Import CSV</Button>
        <Button size="lg" onclick={() => wamEdit(null)}><UserPlus /> Add contact</Button>
      </div>
    {/if}
  </header>

  <div class="px-4 pb-3 md:max-w-3xl md:px-6 md:pr-5">
    <div class="relative">
      <Search class="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input type="search" placeholder="Search name, phone or notes" bind:value={query} class="h-10 rounded-full border-transparent bg-muted pl-10 text-base md:text-sm" />
    </div>
    <p class="mt-2 px-1 text-xs text-muted-foreground">
      {wamState.contacts.length} {wamState.contacts.length === 1 ? 'contact' : 'contacts'} · names here replace WhatsApp profile names in chats
    </p>
  </div>

  <div class="min-h-0 flex-1 overflow-y-auto px-2 pb-4 md:px-4">
    {#each groups as g (g.letter)}
      <div class="sticky top-0 z-10 bg-background/95 px-3 py-1 text-xs font-semibold text-brand-text backdrop-blur">{g.letter}</div>
      <ul class="md:max-w-3xl">
        {#each g.items as c (c.jid)}
          <li class="flex items-center rounded-xl transition-colors hover:bg-muted/60">
            <button class="flex min-w-0 flex-1 items-center gap-3 px-2 py-2.5 text-left" onclick={() => wamMessageContact(c.jid)}>
              <Avatar jid={c.jid} name={c.name} />
              <div class="min-w-0 flex-1">
                <div class="truncate font-medium">{c.name}</div>
                <div class="truncate text-sm text-muted-foreground">
                  <span class="tabular-nums">{wamJidLabel(c.jid)}</span>{#if c.notes}{' · '}{c.notes}{/if}
                </div>
              </div>
            </button>
            {#if isAdmin}
              <DropdownMenu.Root>
                <DropdownMenu.Trigger>
                  {#snippet child({ props })}
                    <Button {...props} variant="ghost" size="icon-lg" class="mr-1 rounded-full text-muted-foreground" aria-label="Options for {c.name}">
                      <EllipsisVertical class="size-5" />
                    </Button>
                  {/snippet}
                </DropdownMenu.Trigger>
                <DropdownMenu.Content align="end" class="w-44">
                  <DropdownMenu.Item onSelect={() => wamMessageContact(c.jid)}><MessageCircle /> Message</DropdownMenu.Item>
                  <DropdownMenu.Item onSelect={() => wamEdit(c)}><Pencil /> Edit</DropdownMenu.Item>
                  <DropdownMenu.Separator />
                  <DropdownMenu.Item variant="destructive" onSelect={() => (pendingDelete = c)}><Trash2 /> Delete</DropdownMenu.Item>
                </DropdownMenu.Content>
              </DropdownMenu.Root>
            {/if}
          </li>
        {/each}
      </ul>
    {:else}
      <div class="mx-auto max-w-sm px-6 py-16 text-center">
        {#if wamState.contacts.length}
          <p class="text-sm text-muted-foreground">No contacts match “{query}”.</p>
        {:else}
          <div class="mx-auto mb-4 grid size-16 place-items-center rounded-full bg-brand-soft text-brand-text"><Users class="size-8" /></div>
          <h2 class="font-medium">No contacts yet</h2>
          <p class="mt-1 text-sm text-muted-foreground">
            {isAdmin ? 'Import a CSV of names and phone numbers so chats show who people are.' : 'Ask an admin to import the organisation’s contacts.'}
          </p>
          {#if isAdmin}
            <Button class="mt-5" size="lg" onclick={() => (importOpen = true)}><Upload /> Import CSV</Button>
          {/if}
        {/if}
      </div>
    {/each}
  </div>
</section>

{#if isAdmin}
  <ImportDialog bind:open={importOpen} />
  <ContactDialog bind:open={editOpen} contact={editing} />
  <AlertDialog.Root open={!!pendingDelete} onOpenChange={(o) => !o && (pendingDelete = null)}>
    <AlertDialog.Content>
      <AlertDialog.Header>
        <AlertDialog.Title>Delete {pendingDelete?.name}?</AlertDialog.Title>
        <AlertDialog.Description>
          Chats with {pendingDelete ? wamJidLabel(pendingDelete.jid) : ''} will show the WhatsApp profile name again. Messages are kept.
        </AlertDialog.Description>
      </AlertDialog.Header>
      <AlertDialog.Footer>
        <AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
        <AlertDialog.Action variant="destructive" onclick={wamConfirmDelete}>Delete</AlertDialog.Action>
      </AlertDialog.Footer>
    </AlertDialog.Content>
  </AlertDialog.Root>
{/if}
