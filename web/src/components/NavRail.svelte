<script>
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import Settings from '@lucide/svelte/icons/settings';
  import Contact from '@lucide/svelte/icons/contact';
  import ScrollText from '@lucide/svelte/icons/scroll-text';
  import LogOut from '@lucide/svelte/icons/log-out';
  import EllipsisVertical from '@lucide/svelte/icons/ellipsis-vertical';
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import * as Tooltip from '$lib/components/ui/tooltip/index.js';
  import { Badge } from '$lib/components/ui/badge/index.js';
  import { wamState } from '$lib/state.svelte.js';
  import { wamSignOut } from '$lib/session.js';
  import { cn } from '$lib/utils.js';
  import Avatar from './Avatar.svelte';

  // variant: "rail" (md+ side rail, labels from lg) or "bottom" (mobile tab bar)
  let { variant = 'rail', class: className = '' } = $props();

  const unreadChats = $derived(wamState.chats.reduce((n, c) => n + (c.unread ? 1 : 0), 0));
  const waDown = $derived(!!wamState.waStatus && wamState.waStatus.state !== 'connected');

  // The phone bottom bar has Chats, Contacts and Settings. Admins reach the
  // audit log from the side rail on wider screens or the chat list's menu.
  const items = $derived([
    { key: 'chats', label: 'Chats', icon: MessageCircle, count: unreadChats },
    { key: 'contacts', label: 'Contacts', icon: Contact },
    { key: 'settings', label: 'Settings', icon: Settings, dot: waDown },
    ...(wamState.me.is_admin && variant === 'rail' ? [{ key: 'audit', label: 'Audit log', icon: ScrollText, admin: true }] : []),
  ]);

  const wamIsOn = (key) => wamState.view === key;
  const wamGo = (key) => (wamState.view = key);
</script>

{#if variant === 'bottom'}
  <nav class={cn('grid shrink-0 border-t bg-background pb-[env(safe-area-inset-bottom)]', className)} style:grid-template-columns="repeat({items.length}, minmax(0, 1fr))">
    {#each items as item (item.key)}
      <button
        class={cn('relative flex flex-col items-center gap-1 py-2 text-xs text-muted-foreground', wamIsOn(item.key) && 'text-foreground')}
        onclick={() => wamGo(item.key)}
      >
        <span class={cn('relative rounded-full px-5 py-1', wamIsOn(item.key) && 'bg-brand-soft text-brand-text')}>
          <item.icon class="size-5" />
          {#if item.count}<Badge class="absolute -top-1 right-1 h-4 min-w-4 px-1 text-[10px]">{item.count}</Badge>{/if}
          {#if item.dot}<span class="absolute top-0.5 right-4 size-2 rounded-full bg-destructive"></span>{/if}
        </span>
        {item.label}
      </button>
    {/each}
  </nav>
{:else}
  <nav class={cn('w-16 shrink-0 flex-col justify-between border-r bg-sidebar p-2 lg:w-60', className)}>
    <div class="flex flex-col gap-1">
      {#each items as item, i (item.key)}
        {#if item.admin && !items[i - 1].admin}
          <div class="mt-4 mb-1 hidden px-3 text-xs font-medium text-muted-foreground lg:block">Admin</div>
          <div class="mx-3 my-2 border-t lg:hidden"></div>
        {/if}
        <Tooltip.Root>
          <Tooltip.Trigger>
            {#snippet child({ props })}
              <button
                {...props}
                class={cn(
                  'relative flex h-10 items-center gap-3 rounded-lg px-3 text-sm text-sidebar-foreground transition-colors hover:bg-sidebar-accent',
                  wamIsOn(item.key) && 'bg-brand-soft font-medium text-brand-text hover:bg-brand-soft'
                )}
                onclick={() => wamGo(item.key)}
              >
                <item.icon class="size-5 shrink-0" />
                <span class="hidden flex-1 truncate text-left lg:inline">{item.label}</span>
                {#if item.count}
                  <span class="hidden text-xs text-muted-foreground lg:inline">{item.count}</span>
                  <span class="absolute top-1.5 left-7 size-2 rounded-full bg-primary lg:hidden"></span>
                {/if}
                {#if item.dot}<span class="absolute top-1.5 left-7 size-2 rounded-full bg-destructive lg:static"></span>{/if}
              </button>
            {/snippet}
          </Tooltip.Trigger>
          <Tooltip.Content side="right" class="lg:hidden">{item.label}</Tooltip.Content>
        </Tooltip.Root>
      {/each}
    </div>

    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <button {...props} class="flex items-center gap-3 rounded-lg p-1.5 text-left hover:bg-sidebar-accent">
            <Avatar name={wamState.me.name || wamState.me.email} jid={wamState.me.email} size="sm" />
            <span class="hidden min-w-0 flex-1 lg:block">
              <span class="block truncate text-sm font-medium">{wamState.me.name || 'You'}</span>
              <span class="block truncate text-xs text-muted-foreground">{wamState.me.email}</span>
            </span>
            <EllipsisVertical class="hidden size-4 text-muted-foreground lg:block" />
          </button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content side="top" align="start" class="w-56">
        <DropdownMenu.Label class="truncate font-normal text-muted-foreground">{wamState.me.email}</DropdownMenu.Label>
        <DropdownMenu.Separator />
        <DropdownMenu.Item onSelect={wamSignOut}><LogOut /> Sign out</DropdownMenu.Item>
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </nav>
{/if}
