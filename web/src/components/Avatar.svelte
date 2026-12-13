<script>
  import Users from '@lucide/svelte/icons/users';
  import * as Avatar from '$lib/components/ui/avatar/index.js';
  import { wamInitials, wamAvatarColors } from '$lib/format.js';
  import { cn } from '$lib/utils.js';

  // size: sm (32px) | md (40px) | lg (48px)
  let { jid, name, group = false, size = 'lg', class: className = '' } = $props();

  const colors = $derived(wamAvatarColors(jid));
  const sizes = { sm: 'size-8 text-xs', md: 'size-10 text-sm', lg: 'size-12 text-base' };
</script>

<Avatar.Root class={cn(sizes[size], 'shrink-0 after:hidden', className)}>
  <Avatar.Fallback class="font-semibold" style="background:{colors.bg};color:{colors.fg}">
    {#if group}
      <Users class="size-1/2" fill="currentColor" strokeWidth={1.5} />
    {:else}
      {wamInitials(name)}
    {/if}
  </Avatar.Fallback>
</Avatar.Root>
