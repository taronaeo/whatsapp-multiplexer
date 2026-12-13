<script>
  import Users from '@lucide/svelte/icons/users';
  import User from '@lucide/svelte/icons/user';
  import * as Avatar from '$lib/components/ui/avatar/index.js';
  import { wamInitials, wamAvatarColors } from '$lib/format.js';
  import { cn } from '$lib/utils.js';

  // size: sm (32px) | md (40px) | lg (48px)
  // photo: load the chat's WhatsApp profile photo (served and cached by our server).
  let { jid, name, group = false, photo = false, size = 'lg', class: className = '' } = $props();

  const colors = $derived(wamAvatarColors(jid));
  const sizes = { sm: 'size-8 text-xs', md: 'size-10 text-sm', lg: 'size-12 text-base' };
  // A bare phone number has no useful initials.
  const unnamed = $derived(!name || /^[+\d\s()-]+$/.test(name));
  const src = $derived(photo && jid ? `/api/chats/${encodeURIComponent(jid)}/photo` : '');

  let loaded = $state(false);
  let failed = $state(false);
  $effect(() => {
    src;
    loaded = false;
    failed = false;
  });
</script>

<Avatar.Root class={cn(sizes[size], 'relative shrink-0 after:hidden', className)}>
  <Avatar.Fallback class="font-semibold" style="background:{colors.bg};color:{colors.fg}">
    {#if group}
      <Users class="size-1/2" fill="currentColor" strokeWidth={1.5} />
    {:else if unnamed}
      <User class="size-1/2" fill="currentColor" strokeWidth={1.5} />
    {:else}
      {wamInitials(name)}
    {/if}
  </Avatar.Fallback>
  {#if src && !failed}
    <!-- Native lazy loading: only rows scrolled into view ask the server for a photo. -->
    <img
      {src}
      alt=""
      loading="lazy"
      decoding="async"
      class={cn('absolute inset-0 size-full rounded-full object-cover transition-opacity', loaded ? 'opacity-100' : 'opacity-0')}
      onload={() => (loaded = true)}
      onerror={() => (failed = true)}
    />
  {/if}
</Avatar.Root>
