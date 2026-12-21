<script>
  import Pin from '@lucide/svelte/icons/pin';
  import Check from '@lucide/svelte/icons/check';
  import CheckCheck from '@lucide/svelte/icons/check-check';
  import Clock from '@lucide/svelte/icons/clock';
  import SquarePen from '@lucide/svelte/icons/square-pen';
  import Contact from '@lucide/svelte/icons/contact';
  import Search from '@lucide/svelte/icons/search';
  import EllipsisVertical from '@lucide/svelte/icons/ellipsis-vertical';
  import LogOut from '@lucide/svelte/icons/log-out';
  import Settings from '@lucide/svelte/icons/settings';
  import ScrollText from '@lucide/svelte/icons/scroll-text';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import WifiOff from '@lucide/svelte/icons/wifi-off';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import { Badge } from '$lib/components/ui/badge/index.js';
  import * as Alert from '$lib/components/ui/alert/index.js';
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import * as ToggleGroup from '$lib/components/ui/toggle-group/index.js';
  import { wamState, wamOpenChat } from '$lib/state.svelte.js';
  import { wamSignOut } from '$lib/session.js';
  import { wamChatTitle, wamListTime, wamSenderName } from '$lib/format.js';
  import { cn } from '$lib/utils.js';
  import Avatar from './Avatar.svelte';

  let { class: className = '' } = $props();

  let query = $state('');
  let filter = $state('all'); // all | unread | groups

  const visible = $derived(
    wamState.chats.filter((c) => {
      if (filter === 'unread' && !c.unread) return false;
      if (filter === 'groups' && !c.is_group) return false;
      if (!query) return true;
      const q = query.toLowerCase();
      const contact = wamState.contactsByJid[c.jid];
      return (
        wamChatTitle(c).toLowerCase().includes(q) ||
        c.jid.includes(q.replace(/[^\d]/g, '') || q) ||
        !!contact?.notes?.toLowerCase().includes(q)
      );
    })
  );

  const waState = $derived(wamState.waStatus?.state);

  const wamGo = (view) => (wamState.view = view);
</script>

<aside class={cn('min-h-0 flex-col bg-background', className)}>
  <header class="flex items-center gap-2 px-4 pt-[max(env(safe-area-inset-top),0.75rem)] pb-2">
    <h1 class="flex-1 text-2xl font-semibold tracking-tight">Chats</h1>
    <Button variant="ghost" size="icon-lg" class="rounded-full" aria-label="New chat" title="New chat" onclick={() => wamGo('contacts')}><SquarePen class="size-5" /></Button>
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Button {...props} variant="ghost" size="icon-lg" class="rounded-full" aria-label="Menu"><EllipsisVertical class="size-5" /></Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content align="end" class="w-60">
        <DropdownMenu.Label class="truncate font-normal text-muted-foreground">{wamState.me.email}</DropdownMenu.Label>
        <DropdownMenu.Separator />
        <DropdownMenu.Item onSelect={() => wamGo('contacts')}><Contact /> Contacts</DropdownMenu.Item>
        <DropdownMenu.Item onSelect={() => wamGo('settings')}><Settings /> Settings</DropdownMenu.Item>
        {#if wamState.me.is_admin}
          <DropdownMenu.Item onSelect={() => wamGo('audit')}><ScrollText /> Audit log</DropdownMenu.Item>
        {/if}
        <DropdownMenu.Separator />
        <DropdownMenu.Item onSelect={wamSignOut}><LogOut /> Sign out</DropdownMenu.Item>
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </header>

  <div class="space-y-3 px-4 pb-3">
    <div class="relative">
      <Search class="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input type="search" placeholder="Search chats" bind:value={query} class="h-10 rounded-full border-transparent bg-muted pl-10 text-base md:text-sm" />
    </div>
    <ToggleGroup.Root type="single" bind:value={() => filter, (v) => (filter = v || 'all')} spacing={2} class="justify-start">
      {#each [['all', 'All'], ['unread', 'Unread'], ['groups', 'Groups']] as [key, label] (key)}
        <ToggleGroup.Item
          value={key}
          class="h-8 rounded-full border px-3.5 text-sm data-[state=on]:border-transparent data-[state=on]:bg-brand-soft data-[state=on]:text-brand-text"
        >
          {label}
        </ToggleGroup.Item>
      {/each}
    </ToggleGroup.Root>
  </div>

  {#if waState && waState !== 'connected'}
    <Alert.Root class="mx-4 mb-2 w-auto border-warning/40 bg-warning/10">
      <TriangleAlert class="text-warning" />
      <Alert.Title>
        {#if waState === 'unpaired' || waState === 'pairing'}WhatsApp is not linked{:else if waState === 'connecting'}Connecting to WhatsApp…{:else}WhatsApp disconnected{/if}
      </Alert.Title>
      <Alert.Description>
        {#if waState === 'unpaired' || waState === 'pairing'}
          {#if wamState.me.is_admin}
            <button class="font-medium text-brand-text underline-offset-4 hover:underline" onclick={() => wamGo('settings')}>Link WhatsApp in Settings</button>
          {:else}
            Ask an admin to link the shared number.
          {/if}
        {:else if waState === 'disconnected'}
          Reconnecting automatically.
        {/if}
      </Alert.Description>
    </Alert.Root>
  {:else if !wamState.connected}
    <Alert.Root class="mx-4 mb-2 w-auto">
      <WifiOff />
      <Alert.Title>Reconnecting to server…</Alert.Title>
    </Alert.Root>
  {/if}

  <ul class="min-h-0 flex-1 overflow-y-auto px-2 pb-tabbar md:pb-2">
    {#each visible as chat (chat.jid)}
      <li>
        <button
          class={cn(
            'flex w-full items-center gap-3 rounded-xl px-2 py-2.5 text-left transition-colors hover:bg-muted/60 active:bg-muted',
            chat.jid === wamState.activeJid && 'md:bg-muted'
          )}
          onclick={() => wamOpenChat(chat.jid)}
        >
          <Avatar jid={chat.jid} name={wamChatTitle(chat)} group={chat.is_group} photo />
          <div class="min-w-0 flex-1">
            <div class="flex items-baseline justify-between gap-2">
              <span class="truncate font-medium">{wamChatTitle(chat)}</span>
              <span class={cn('shrink-0 text-xs text-muted-foreground', chat.unread && 'font-medium text-primary')}>
                {wamListTime(chat.last_msg_at)}
              </span>
            </div>
            <div class="mt-0.5 flex items-center justify-between gap-2">
              <span class="truncate text-sm text-muted-foreground">
                {#if chat.last_msg_from_me && !chat.is_group && chat.last_msg_id}<span
                    class={cn('mr-1 inline-flex align-text-bottom', chat.last_msg_status === 'read' && 'text-tick-read')}
                    aria-label={chat.last_msg_status || 'pending'}
                  >
                    {#if chat.last_msg_status === 'read' || chat.last_msg_status === 'delivered'}<CheckCheck class="size-4" strokeWidth={2.25} />
                    {:else if chat.last_msg_status === 'sent'}<Check class="size-4" strokeWidth={2.25} />
                    {:else}<Clock class="size-3.5" strokeWidth={2.25} />{/if}
                  </span>{:else if chat.last_msg_from_me}<span class="text-foreground/70">{'You: '}</span>{:else if chat.is_group && chat.last_msg_sender}<span class="text-foreground/70"
                    >{wamSenderName({ sender_jid: chat.last_msg_sender, sender_name: chat.last_msg_sender_name })}{": "}
                  </span>{/if}{chat.last_msg_text}
              </span>
              {#if chat.pinned || chat.unread}
                <span class="flex shrink-0 items-center gap-1.5">
                  {#if chat.pinned}<Pin class="size-4 rotate-45 text-muted-foreground" fill="currentColor" aria-label="Pinned" />{/if}
                  {#if chat.unread}<Badge class="h-5 min-w-5 rounded-full px-1.5">{chat.unread}</Badge>{/if}
                </span>
              {/if}
            </div>
          </div>
        </button>
      </li>
    {:else}
      <li class="px-6 py-12 text-center text-sm text-muted-foreground">
        {wamState.chats.length ? 'No chats match.' : 'No chats yet. Messages appear here once WhatsApp syncs.'}
      </li>
    {/each}
  </ul>
</aside>
