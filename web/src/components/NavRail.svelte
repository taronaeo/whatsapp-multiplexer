<script>
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import Phone from '@lucide/svelte/icons/phone';
  import CircleUser from '@lucide/svelte/icons/circle-user';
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

  // Like WhatsApp on iPhone, with Contacts in place of Updates and Communities.
  // Wider screens also list the audit log (admins) in the side rail.
  const items = $derived(
    variant === 'bottom'
      ? [
          { key: 'calls', label: 'Calls', icon: Phone },
          { key: 'contacts', label: 'Contacts', icon: Contact },
          { key: 'chats', label: 'Chats', icon: MessageCircle, count: unreadChats },
          { key: 'settings', label: 'You', icon: CircleUser, dot: waDown, you: true },
        ]
      : [
          { key: 'calls', label: 'Calls', icon: Phone },
          { key: 'contacts', label: 'Contacts', icon: Contact },
          { key: 'chats', label: 'Chats', icon: MessageCircle, count: unreadChats },
          { key: 'settings', label: 'You', icon: CircleUser, dot: waDown },
          ...(wamState.me.is_admin ? [{ key: 'audit', label: 'Audit log', icon: ScrollText, admin: true }] : []),
        ]
  );
  const photo = $derived(wamState.waProfile?.picture_id ? `/api/wa/profile/photo?v=${encodeURIComponent(wamState.waProfile.picture_id)}` : '');
  const badge = (n) => (n > 99 ? '99+' : String(n));

  const wamIsOn = (key) => wamState.view === key;
  const wamGo = (key) => {
    compact = false;
    wamState.view = key;
  };

  // Like iOS: the tab bar shrinks while you scroll down a list, and grows back
  // when you scroll up, reach the top, or touch it.
  let compact = $state(false);
  $effect(() => {
    if (variant !== 'bottom') return;
    const last = new WeakMap();
    const onScroll = (e) => {
      const el = e.target === document ? document.scrollingElement : e.target;
      if (!(el instanceof Element) || el.closest('nav')) return;
      const top = el.scrollTop;
      const delta = top - (last.get(el) ?? top);
      last.set(el, top);
      if (top < 24) compact = false;
      else if (delta > 6) compact = true;
      else if (delta < -6) compact = false;
    };
    addEventListener('scroll', onScroll, { capture: true, passive: true });
    return () => removeEventListener('scroll', onScroll, { capture: true });
  });
  $effect(() => {
    wamState.view;
    wamState.activeJid;
    compact = false;
  });
</script>

{#if variant === 'bottom'}
  <!-- Floating "liquid glass" tab bar: translucent, blurred, with a soft highlight. -->
  <nav
    class={cn('pointer-events-none fixed inset-x-0 bottom-0 z-40 flex justify-center px-4 pb-[max(env(safe-area-inset-bottom),0.75rem)]', className)}
    aria-label="Main"
  >
    <div
      class={cn(
        'pointer-events-auto relative flex w-full items-stretch gap-1 overflow-hidden rounded-full border border-white/15 bg-background/55 shadow-[0_10px_40px_-8px_rgba(0,0,0,0.55),inset_0_1px_0_rgba(255,255,255,0.18)] backdrop-blur-2xl backdrop-saturate-150 transition-all duration-300 ease-out',
        compact ? 'max-w-60 p-1' : 'max-w-sm p-1.5'
      )}
      role="presentation"
      onpointerenter={() => (compact = false)}
      ontouchstart={() => (compact = false)}
    >
      <span class="pointer-events-none absolute inset-0 rounded-full bg-gradient-to-b from-white/10 to-transparent"></span>
      {#each items as item (item.key)}
        <button
          class={cn(
            'relative flex flex-1 flex-col items-center rounded-full text-[11px] font-medium text-foreground/80 transition-all duration-300',
            compact ? 'py-1' : 'gap-0.5 py-1.5',
            wamIsOn(item.key) && 'bg-foreground/10 text-foreground shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]'
          )}
          aria-current={wamIsOn(item.key) ? 'page' : undefined}
          onclick={() => wamGo(item.key)}
        >
          <span class={cn('relative grid place-items-center transition-transform duration-300', compact ? 'h-7 scale-90' : 'h-7')}>
            {#if item.you && photo}
              <img src={photo} alt="" class="size-7 rounded-full object-cover ring-1 ring-white/20" />
            {:else}
              <item.icon class="size-6" strokeWidth={1.75} />
            {/if}
            {#if item.count}
              <span class="absolute -top-1 left-3.5 min-w-5 rounded-full bg-primary px-1.5 text-center text-[11px] leading-5 font-semibold text-primary-foreground">{badge(item.count)}</span>
            {/if}
            {#if item.dot}<span class="absolute top-0 -right-0.5 size-2.5 rounded-full border-2 border-background bg-destructive"></span>{/if}
          </span>
          <span class={cn('overflow-hidden leading-4 transition-all duration-300', compact ? 'max-h-0 opacity-0' : 'max-h-4 opacity-100')}>{item.label}</span>
        </button>
      {/each}
    </div>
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
