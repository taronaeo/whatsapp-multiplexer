<script>
  import Check from '@lucide/svelte/icons/check';
  import CheckCheck from '@lucide/svelte/icons/check-check';
  import Clock from '@lucide/svelte/icons/clock';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import Ban from '@lucide/svelte/icons/ban';
  import Reply from '@lucide/svelte/icons/reply';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Info from '@lucide/svelte/icons/info';
  import Image from '@lucide/svelte/icons/image';
  import Video from '@lucide/svelte/icons/video';
  import Mic from '@lucide/svelte/icons/mic';
  import FileText from '@lucide/svelte/icons/file-text';
  import Sticker from '@lucide/svelte/icons/sticker';
  import MapPin from '@lucide/svelte/icons/map-pin';
  import Contact from '@lucide/svelte/icons/contact';
  import X from '@lucide/svelte/icons/x';
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { wamFetchAttribution } from '$lib/api.js';
  import { wamTime, wamSenderColor, wamSenderName, wamTextParts, WAM_EDIT_WINDOW_MS } from '$lib/format.js';
  import { wamAlert } from '$lib/state.svelte.js';
  import { cn } from '$lib/utils.js';

  let { m, showSender, onReply, onEdit, onDelete, canModerate } = $props();

  const deleted = $derived(!!m.revoked_at);
  const canEdit = $derived(m.from_me && !deleted && m.kind === 'text' && Date.now() - new Date(m.timestamp) < WAM_EDIT_WINDOW_MS);
  const canDelete = $derived(!deleted && (m.from_me || canModerate));
  const kinds = {
    image: [Image, 'Photo'],
    video: [Video, 'Video'],
    audio: [Mic, 'Voice message'],
    document: [FileText, 'Document'],
    sticker: [Sticker, 'Sticker'],
    location: [MapPin, 'Location'],
    contact: [Contact, 'Contact'],
  };
  const kind = $derived(kinds[m.kind]);

  // Stickers and photos are fetched through our server (never from WhatsApp's CDN directly).
  const mediaUrl = $derived(
    m.has_media && !deleted && (m.kind === 'sticker' || m.kind === 'image')
      ? `/api/chats/${encodeURIComponent(m.chat_jid)}/messages/${encodeURIComponent(m.id)}/media`
      : ''
  );
  let mediaFailed = $state(false);
  let viewing = $state(false); // full-size photo popup
  const showMedia = $derived(!!mediaUrl && !mediaFailed);
  // Like WhatsApp, a sticker floats without a bubble.
  const bare = $derived(showMedia && m.kind === 'sticker' && !m.quoted_id);

  async function wamInfo() {
    try {
      const rows = await wamFetchAttribution(m.chat_jid, m.id);
      if (!rows.length) return wamAlert('No internal actions recorded for this message (sent from the phone or received).');
      wamAlert(rows.map((r) => `${r.action} by ${r.actor} · ${new Date(r.created_at).toLocaleString()}`).join('\n'));
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }
</script>

<div class={cn('flex', m.from_me ? 'justify-end' : 'justify-start', showSender && 'mt-2')}>
  <div
    class={cn(
      'group relative max-w-[85%] min-w-24 rounded-2xl text-[15px] leading-snug break-words md:max-w-[65%]',
      bare ? 'pb-1' : 'px-3 pt-1.5 pb-2 shadow-xs [@media(hover:none)]:pr-9',
      bare ? '' : m.from_me ? 'rounded-br-md bg-bubble-out' : 'rounded-bl-md bg-bubble-in',
      showMedia && m.kind === 'image' && 'w-72 max-w-[85%]'
    )}
  >
    {#if showSender}
      <div class="mb-0.5 pr-6 text-sm font-semibold" style:color={wamSenderColor(m.sender_jid)}>{wamSenderName(m)}</div>
    {/if}
    {#if m.quoted_id && !deleted}
      <div class="mt-1 mb-1.5 line-clamp-3 rounded-lg border-l-4 border-primary bg-foreground/5 px-2.5 py-1.5 text-sm text-muted-foreground">
        {#if m.quoted_text}{#each wamTextParts(m.quoted_text, m.mentions) as p}{#if p.mention}<span class="font-medium text-brand-text">{p.mention}</span>{:else}{p.text}{/if}{/each}{:else}Message{/if}
      </div>
    {/if}

    {#if deleted}
      <span class="inline-flex items-center gap-1.5 text-muted-foreground italic">
        <Ban class="size-4" /> This message was deleted{m.revoked_by ? ` by ${m.revoked_by}` : ''}
      </span>
    {:else}
      {#if showMedia && m.kind === 'sticker'}
        <img
          src={mediaUrl}
          alt="Sticker"
          loading="lazy"
          decoding="async"
          class="size-36 object-contain"
          onerror={() => (mediaFailed = true)}
        />
      {:else if showMedia}
        <button
          type="button"
          aria-label="View photo"
          class="-mx-1.5 mt-0.5 mb-1 block w-[calc(100%+0.75rem)] cursor-zoom-in overflow-hidden rounded-xl bg-foreground/5"
          onclick={() => (viewing = true)}
        >
          <img
            src={mediaUrl}
            alt={m.text || 'Photo'}
            loading="lazy"
            decoding="async"
            class="max-h-80 min-h-32 w-full object-cover"
            onerror={() => (mediaFailed = true)}
          />
        </button>
      {:else if kind}
        {@const Icon = kind[0]}
        <span class="mr-1 inline-flex items-center gap-1 align-[-2px] text-muted-foreground"><Icon class="size-4" />{m.text ? '' : kind[1]}</span>
      {/if}
      <span class="whitespace-pre-wrap">{#each wamTextParts(m.text, m.mentions) as p}{#if p.mention}<span class="font-medium text-brand-text">{p.mention}</span>{:else}{p.text}{/if}{/each}</span>
    {/if}

    <span
      class={cn(
        'inline-flex items-center gap-1 text-[11px] leading-none',
        bare ? 'mt-1 rounded-full bg-background/80 px-2 py-1 text-muted-foreground' : 'float-right mt-2 -mb-1 ml-3 text-muted-foreground',
        bare && (m.from_me ? 'float-right' : 'float-left')
      )}
    >
      {#if m.edited_at && !deleted}<span>Edited</span>{/if}
      <span>{wamTime(m.timestamp)}</span>
      {#if m.from_me && !deleted}
        <span class={cn('inline-flex', m.status === 'read' && 'text-tick-read')} aria-label={m.status || 'pending'}>
          {#if m.status === 'read' || m.status === 'delivered'}
            <CheckCheck class="size-4" strokeWidth={2.25} />
          {:else if m.status === 'sent'}
            <Check class="size-4" strokeWidth={2.25} />
          {:else}
            <Clock class="size-3.5" strokeWidth={2.25} />
          {/if}
        </span>
      {/if}
    </span>

    {#if m.from_me && m.sent_by}
      <div class="clear-both mt-1.5 truncate border-t border-foreground/10 pt-1 text-[11px] text-muted-foreground" title="Internal attribution, not visible on WhatsApp">
        Sent by {m.sent_by}
      </div>
    {/if}

    {#if !deleted}
      <DropdownMenu.Root>
        <DropdownMenu.Trigger>
          {#snippet child({ props })}
            <button
              {...props}
              aria-label="Message options"
              class={cn(
                'absolute top-1 right-1 grid size-7 place-items-center rounded-full text-muted-foreground transition-opacity',
                bare ? 'bg-background/80' : m.from_me ? 'bg-bubble-out' : 'bg-bubble-in',
                '[@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover:opacity-100 data-[state=open]:opacity-100'
              )}
            >
              <ChevronDown class="size-4" />
            </button>
          {/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="end" class="w-52">
          <DropdownMenu.Item onSelect={() => onReply(m)}><Reply /> Reply</DropdownMenu.Item>
          {#if canEdit}<DropdownMenu.Item onSelect={() => onEdit(m)}><Pencil /> Edit</DropdownMenu.Item>{/if}
          <DropdownMenu.Item onSelect={wamInfo}><Info /> Message info</DropdownMenu.Item>
          {#if canDelete}
            <DropdownMenu.Separator />
            <DropdownMenu.Item variant="destructive" onSelect={() => onDelete(m)}><Trash2 /> Delete for everyone</DropdownMenu.Item>
          {/if}
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    {/if}
  </div>
</div>

{#if showMedia && m.kind === 'image'}
  <!-- Tap outside, press Esc or use the close button to dismiss. -->
  <Dialog.Root bind:open={viewing}>
    <Dialog.Content
      showCloseButton={false}
      class="w-auto max-w-[calc(100vw-1rem)] border-0 bg-transparent p-0 shadow-none ring-0 sm:max-w-[calc(100vw-4rem)]"
    >
      <Dialog.Title class="sr-only">{m.text || 'Photo'}</Dialog.Title>
      <div class="relative">
        <img src={mediaUrl} alt={m.text || 'Photo'} class="max-h-[85dvh] max-w-full rounded-lg object-contain" />
        <Dialog.Close
          class="absolute top-2 right-2 grid size-9 place-items-center rounded-full bg-black/60 text-white backdrop-blur-sm hover:bg-black/80"
          aria-label="Close"
        >
          <X class="size-5" />
        </Dialog.Close>
      </div>
      {#if m.text}
        <p class="mt-2 text-center text-sm text-white/90">{m.text}</p>
      {/if}
    </Dialog.Content>
  </Dialog.Root>
{/if}
