<script>
  import Search from '@lucide/svelte/icons/search';
  import FileInput from '@lucide/svelte/icons/file-input';
  import UserPlus from '@lucide/svelte/icons/user-plus';
  import Users from '@lucide/svelte/icons/users';
  import EllipsisVertical from '@lucide/svelte/icons/ellipsis-vertical';
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Smartphone from '@lucide/svelte/icons/smartphone';
  import BookmarkPlus from '@lucide/svelte/icons/bookmark-plus';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
  import { wamState, wamMessageContact, wamAlert, wamLoadPhoneContacts, wamLoadLists } from '$lib/state.svelte.js';
  import { wamDeleteContact, wamSaveList, wamDeleteList } from '$lib/api.js';
  import { wamJidLabel } from '$lib/format.js';
  import Avatar from './Avatar.svelte';
  import ContactDialog from './ContactDialog.svelte';
  import ImportDialog from './ImportDialog.svelte';
  import ListDialog from './ListDialog.svelte';
  import BroadcastDialog from './BroadcastDialog.svelte';
  import Megaphone from '@lucide/svelte/icons/megaphone';
  import Send from '@lucide/svelte/icons/send';
  import Plus from '@lucide/svelte/icons/plus';
  import ListChecks from '@lucide/svelte/icons/list-checks';
  import Circle from '@lucide/svelte/icons/circle';
  import CircleCheck from '@lucide/svelte/icons/circle-check';

  let query = $state('');
  let listOpen = $state(false);
  let editingList = $state(null);
  let sendingTo = $state(null);

  $effect(() => {
    wamLoadLists().catch(() => {});
  });
  // Selection mode: tick contacts to make, add to or edit a broadcast list.
  // editingList is set while changing who is on an existing one.
  let selecting = $state(false);
  let selected = $state([]);
  function wamStopSelecting() {
    selecting = false;
    selected = [];
    editingList = null;
  }
  function wamEditList(l) {
    editingList = l;
    selected = [...(l?.members || [])];
    selecting = true;
    query = '';
  }
  async function wamRemoveList() {
    const l = editingList;
    if (!confirm(`Delete the list “${l.name}”?`)) return;
    try {
      await wamDeleteList(l.id);
      await wamLoadLists();
      wamStopSelecting();
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }
  function wamToggle(jid) {
    selected = selected.includes(jid) ? selected.filter((j) => j !== jid) : [...selected, jid];
  }
  const allSelected = $derived(visible.length > 0 && visible.every((c) => selected.includes(c.jid)));
  function wamSelectAll() {
    const shown = visible.map((c) => c.jid);
    selected = allSelected ? selected.filter((j) => !shown.includes(j)) : [...new Set([...selected, ...shown])];
  }
  async function wamAddToList(l) {
    try {
      await wamSaveList({ id: l.id, name: l.name, members: [...new Set([...l.members, ...selected])] });
      await wamLoadLists();
      wamAlert(`Added to ${l.name}`);
      wamStopSelecting();
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }
  let importOpen = $state(false);
  let editOpen = $state(false);
  let editing = $state(null);
  let pendingDelete = $state(null);

  const isAdmin = $derived(!!wamState.me?.is_admin);

  // Organisation contacts first; people saved only on the linked phone are added
  // (read-only) so the list matches what staff see in chats.
  $effect(() => {
    wamLoadPhoneContacts().catch(() => {});
  });
  let prefill = $state(null);
  const all = $derived.by(() => {
    const fromPhone = wamState.phoneContacts
      .filter((c) => !wamState.contactsByJid[c.jid])
      .map((c) => ({ ...c, fromPhone: true }));
    return [...wamState.contacts, ...fromPhone].sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }));
  });

  const visible = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return all;
    const digits = q.replace(/\D/g, '');
    return all.filter(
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
    prefill = null;
    editOpen = true;
  }

  // Copy a phone contact into the organisation's contacts (to add notes, or keep it if the phone changes).
  function wamSaveFromPhone(c) {
    editing = null;
    prefill = c;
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
    <h1 class="flex-1 text-2xl font-semibold tracking-tight">
      {#if selecting}{selected.length} selected{#if editingList}<span class="block truncate text-sm font-normal text-muted-foreground">Editing {editingList.name}</span>{/if}{:else}{visible.length} {visible.length === 1 ? 'Contact' : 'Contacts'}{/if}
    </h1>
    {#if selecting}
      <Button variant="ghost" size="lg" onclick={wamSelectAll}>{allSelected ? 'Select none' : 'Select all'}</Button>
      <Button variant="ghost" size="lg" onclick={wamStopSelecting}>Cancel</Button>
    {:else if isAdmin}
      <Button variant="ghost" size="icon-lg" class="rounded-full sm:hidden" aria-label="Select contacts" onclick={() => (selecting = true)}><ListChecks class="size-5" /></Button>
      <Button variant="outline" size="lg" class="mr-2 hidden sm:inline-flex" onclick={() => (selecting = true)}><ListChecks /> Select</Button>
      <Button variant="ghost" size="icon-lg" class="rounded-full sm:hidden" aria-label="Import CSV" onclick={() => (importOpen = true)}><FileInput class="size-5" /></Button>
      <Button variant="ghost" size="icon-lg" class="rounded-full sm:hidden" aria-label="Add contact" onclick={() => wamEdit(null)}><UserPlus class="size-5" /></Button>
      <div class="hidden gap-2 sm:flex">
        <Button variant="outline" size="lg" onclick={() => (importOpen = true)}><FileInput /> Import CSV</Button>
        <Button size="lg" onclick={() => wamEdit(null)}><UserPlus /> Add contact</Button>
      </div>
    {/if}
  </header>

  <div class="px-4 pb-3 md:max-w-3xl md:px-6 md:pr-5">
    <div class="relative">
      <Search class="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input type="search" placeholder="Search name, phone or notes" bind:value={query} class="h-10 rounded-full border-transparent bg-muted pl-10 text-base md:text-sm" />
    </div>
  </div>

  <div class="min-h-0 flex-1 overflow-y-auto px-2 md:px-4 md:pb-4 {selecting ? '' : 'pb-tabbar'}">
    {#if !query.trim() && (wamState.lists.length || isAdmin)}
      <div class="px-3 py-1 text-xs font-semibold text-brand-text">Broadcast lists</div>
      <ul class="mb-2 md:max-w-3xl {selecting ? 'pointer-events-none opacity-40' : ''}" inert={selecting}>
        {#each wamState.lists as l (l.id)}
          <li class="flex items-center rounded-xl transition-colors hover:bg-muted/60">
            <button class="flex min-w-0 flex-1 items-center gap-3 px-2 py-2.5 text-left" onclick={() => (isAdmin ? wamEditList(l) : (sendingTo = l))}>
              <span class="grid size-12 shrink-0 place-items-center rounded-full bg-brand-soft text-brand-text"><Megaphone class="size-5" /></span>
              <span class="min-w-0 flex-1">
                <span class="block truncate font-medium">{l.name}</span>
                <span class="block text-sm text-muted-foreground">{l.members.length} {l.members.length === 1 ? 'contact' : 'contacts'}</span>
              </span>
            </button>
            <Button variant="ghost" size="icon-lg" class="mr-1 rounded-full text-brand-text" aria-label="Message {l.name}" onclick={() => (sendingTo = l)}><Send class="size-5" /></Button>
          </li>
        {/each}
        {#if isAdmin}
          <li>
            <button class="flex w-full items-center gap-3 rounded-xl px-2 py-2.5 text-left text-brand-text hover:bg-muted/60" onclick={() => wamEditList(null)}>
              <span class="grid size-12 shrink-0 place-items-center rounded-full bg-brand-soft"><Plus class="size-5" /></span>New list
            </button>
          </li>
        {/if}
      </ul>
    {/if}

    {#each groups as g (g.letter)}
      <div class="sticky top-0 z-10 bg-background/95 px-3 py-1 text-xs font-semibold text-brand-text backdrop-blur">{g.letter}</div>
      <ul class="md:max-w-3xl">
        {#each g.items as c (c.jid)}
          <li class="flex items-center rounded-xl transition-colors hover:bg-muted/60">
            <button
              class="flex min-w-0 flex-1 items-center gap-3 px-2 py-2.5 text-left"
              aria-pressed={selecting ? selected.includes(c.jid) : undefined}
              onclick={() => (selecting ? wamToggle(c.jid) : wamMessageContact(c.jid))}
            >
              {#if selecting}
                {#if selected.includes(c.jid)}<CircleCheck class="size-6 shrink-0 text-brand-text" />{:else}<Circle class="size-6 shrink-0 text-muted-foreground" />{/if}
              {/if}
              <Avatar jid={c.jid} name={c.name} photo />
              <div class="min-w-0 flex-1">
                <div class="truncate font-medium">{c.name}</div>
                <div class="truncate text-sm text-muted-foreground">
                  {#if c.fromPhone}<Smartphone class="mr-0.5 inline size-3.5 align-[-2px]" aria-label="Saved on the phone" />{/if}
                  <span class="tabular-nums">{wamJidLabel(c.jid)}</span>{#if c.notes}{' · '}{c.notes}{/if}
                </div>
              </div>
            </button>
            {#if isAdmin && !selecting}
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
                  {#if c.fromPhone}
                    <DropdownMenu.Item onSelect={() => wamSaveFromPhone(c)}><BookmarkPlus /> Save to contacts</DropdownMenu.Item>
                  {:else}
                    <DropdownMenu.Item onSelect={() => wamEdit(c)}><Pencil /> Edit</DropdownMenu.Item>
                    <DropdownMenu.Separator />
                    <DropdownMenu.Item variant="destructive" onSelect={() => (pendingDelete = c)}><Trash2 /> Delete</DropdownMenu.Item>
                  {/if}
                </DropdownMenu.Content>
              </DropdownMenu.Root>
            {/if}
          </li>
        {/each}
      </ul>
    {:else}
      <div class="mx-auto max-w-sm px-6 py-16 text-center">
        {#if all.length}
          <p class="text-sm text-muted-foreground">No contacts match “{query}”.</p>
        {:else}
          <div class="mx-auto mb-4 grid size-16 place-items-center rounded-full bg-brand-soft text-brand-text"><Users class="size-8" /></div>
          <h2 class="font-medium">No contacts yet</h2>
          <p class="mt-1 text-sm text-muted-foreground">
            {isAdmin ? 'Import a CSV of names and phone numbers so chats show who people are.' : 'Ask an admin to import the organisation’s contacts.'}
          </p>
          {#if isAdmin}
            <Button class="mt-5" size="lg" onclick={() => (importOpen = true)}><FileInput /> Import CSV</Button>
          {/if}
        {/if}
      </div>
    {/each}
  </div>

  {#if selecting}
    <div class="border-t border-border px-4 pt-3 pb-tabbar md:max-w-3xl md:px-6 md:pb-4">
      {#if editingList}
        <div class="flex gap-2">
          <Button variant="ghost" size="lg" class="text-destructive" onclick={wamRemoveList}>Delete list</Button>
          <Button size="lg" class="flex-1" disabled={!selected.length} onclick={() => (listOpen = true)}>Save list ({selected.length})</Button>
        </div>
      {:else}
        <DropdownMenu.Root>
          <DropdownMenu.Trigger>
            {#snippet child({ props })}
              <Button {...props} size="lg" class="w-full" disabled={!selected.length}><Megaphone /> Add to broadcast list</Button>
            {/snippet}
          </DropdownMenu.Trigger>
          <DropdownMenu.Content side="top" class="w-64">
            {#each wamState.lists as l (l.id)}
              <DropdownMenu.Item onSelect={() => wamAddToList(l)}><Megaphone /> <span class="truncate">{l.name}</span></DropdownMenu.Item>
            {/each}
            {#if wamState.lists.length}<DropdownMenu.Separator />{/if}
            <DropdownMenu.Item onSelect={() => (listOpen = true)}><Plus /> New list…</DropdownMenu.Item>
          </DropdownMenu.Content>
        </DropdownMenu.Root>
      {/if}
    </div>
  {/if}
</section>

<BroadcastDialog bind:list={sendingTo} />

{#if isAdmin}
  <ListDialog bind:open={listOpen} list={editingList} members={selected} onSaved={wamStopSelecting} />
  <ImportDialog bind:open={importOpen} />
  <ContactDialog bind:open={editOpen} contact={editing} {prefill} />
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
