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
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import { wamFetchAttribution } from '$lib/api.js';
  import { wamTime, wamSenderColor, wamSenderName, WAM_EDIT_WINDOW_MS } from '$lib/format.js';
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
      'group relative max-w-[85%] min-w-24 rounded-2xl px-3 pt-1.5 pb-2 [@media(hover:none)]:pr-9 text-[15px] leading-snug break-words shadow-xs md:max-w-[65%]',
      m.from_me ? 'rounded-br-md bg-bubble-out' : 'rounded-bl-md bg-bubble-in'
    )}
  >
    {#if showSender}
      <div class="mb-0.5 pr-6 text-sm font-semibold" style:color={wamSenderColor(m.sender_jid)}>{wamSenderName(m)}</div>
    {/if}
    {#if m.quoted_id && !deleted}
      <div class="mt-1 mb-1.5 line-clamp-3 rounded-lg border-l-4 border-primary bg-foreground/5 px-2.5 py-1.5 text-sm text-muted-foreground">
        {m.quoted_text || 'Message'}
      </div>
    {/if}

    {#if deleted}
      <span class="inline-flex items-center gap-1.5 text-muted-foreground italic">
        <Ban class="size-4" /> This message was deleted{m.revoked_by ? ` by ${m.revoked_by}` : ''}
      </span>
    {:else}
      {#if kind}
        {@const Icon = kind[0]}
        <span class="mr-1 inline-flex items-center gap-1 align-[-2px] text-muted-foreground"><Icon class="size-4" />{m.text ? '' : kind[1]}</span>
      {/if}
      <span class="whitespace-pre-wrap">{m.text}</span>
    {/if}

    <span class="float-right mt-2 -mb-1 ml-3 inline-flex items-center gap-1 text-[11px] leading-none text-muted-foreground">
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
                m.from_me ? 'bg-bubble-out' : 'bg-bubble-in',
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
