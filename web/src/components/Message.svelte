<script>
  import DocumentCard from './DocumentCard.svelte';
  import VoiceNote from './VoiceNote.svelte';
  import Languages from '@lucide/svelte/icons/languages';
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
  import PhotoViewer from './PhotoViewer.svelte';
  import ChartBar from '@lucide/svelte/icons/chart-bar';
  import Poll from './Poll.svelte';
  import PollVotes from './PollVotes.svelte';
  import PhoneMissed from '@lucide/svelte/icons/phone-missed';
  import Forward from '@lucide/svelte/icons/forward';
  import ChevronsRight from '@lucide/svelte/icons/chevrons-right';
  import LocationCard from './LocationCard.svelte';
  import ContactCards from './ContactCards.svelte';
  import EventCard from './EventCard.svelte';
  import CalendarDays from '@lucide/svelte/icons/calendar-days';
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import { wamFetchAttribution, wamReactMessage } from '$lib/api.js';
  import { wamTime, wamSenderColor, wamSenderName, wamTextParts, wamJidLabel, wamPhoneLabel, WAM_EDIT_WINDOW_MS } from '$lib/format.js';
  import { wamAlert, wamState } from '$lib/state.svelte.js';
  import { cn } from '$lib/utils.js';

  let { m, showSender, spaced, tail, tiled, onJump, onReply, onEdit, onDelete, canModerate } = $props();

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
    poll: [ChartBar, 'Poll'],
    event: [CalendarDays, 'Event'],
  };
  const kind = $derived(kinds[m.kind]);

  // Like WhatsApp, someone in neither address book shows "~ name" and their number.
  const unsavedPhone = $derived.by(() => {
    const [user, server] = (m.sender_jid || '').split('@');
    if (!showSender || server !== 's.whatsapp.net') return '';
    const saved = wamState.contactsByJid[m.sender_jid] || wamState.phoneContacts.some((c) => c.jid === m.sender_jid);
    return saved ? '' : user.split(':')[0];
  });

  // Who is being replied to. A message that just arrived has no sender from the
  // server yet, so look for the quoted one among those loaded.
  const quoted = $derived.by(() => {
    const found = m.quoted_sender_jid || m.quoted_from_me ? null : wamState.messages[m.chat_jid]?.find((x) => x.id === m.quoted_id);
    const jid = m.quoted_sender_jid || found?.sender_jid || '';
    const fromMe = m.quoted_from_me || !!found?.from_me;
    if (!fromMe && !jid) return { name: '', color: 'var(--primary)' };
    if (fromMe) return { name: 'You', color: 'var(--primary)' };
    return { name: wamSenderName({ sender_jid: jid, sender_name: m.quoted_sender_name || found?.sender_name }), color: wamSenderColor(jid) };
  });

  // Stickers and photos are fetched through our server (never from WhatsApp's CDN directly).
  const mediaUrl = $derived(
    m.has_media && !deleted && (m.kind === 'sticker' || m.kind === 'image')
      ? `/api/chats/${encodeURIComponent(m.chat_jid)}/messages/${encodeURIComponent(m.id)}/media`
      : ''
  );
  // Videos, voice notes and documents stream through the same endpoint on demand.
  const fileUrl = $derived(
    m.has_media && !deleted && ['video', 'audio', 'document'].includes(m.kind)
      ? `/api/chats/${encodeURIComponent(m.chat_jid)}/messages/${encodeURIComponent(m.id)}/media`
      : ''
  );
  // Long messages are cut like WhatsApp's, with "Read more" to expand.
  const WAM_MAX_LINES = 20;
  const WAM_MAX_CHARS = 1000;
  let expanded = $state(false);
  const longText = $derived.by(() => {
    const t = m.text || '';
    const lines = t.split('\n');
    if (t.length <= WAM_MAX_CHARS + 100 && lines.length <= WAM_MAX_LINES + 3) return '';
    let cut = lines.slice(0, WAM_MAX_LINES).join('\n');
    if (cut.length > WAM_MAX_CHARS) {
      cut = cut.slice(0, WAM_MAX_CHARS);
      const sp = cut.lastIndexOf(' ');
      if (sp > WAM_MAX_CHARS - 80) cut = cut.slice(0, sp);
    }
    return cut.trimEnd() + '…';
  });
  const shownText = $derived(longText && !expanded ? longText : m.text);
  let mediaFailed = $state(false);
  let viewing = $state(false); // full-size photo popup
  const showMedia = $derived(!!mediaUrl && !mediaFailed);
  // Like WhatsApp, a sticker floats without a bubble.
  const bare = $derived(showMedia && m.kind === 'sticker' && !m.quoted_id);
  // Cards (photos, files, polls, events, contacts, places) span the bubble evenly;
  // only plain text keeps room on the right for the touch-screen menu button.
  const card = $derived(
    !deleted &&
      (showMedia ||
        !!fileUrl ||
        m.kind === 'document' ||
        (m.kind === 'poll' && !!m.poll) ||
        (m.kind === 'event' && !!m.event) ||
        (m.kind === 'contact' && !!m.contacts?.length) ||
        (m.kind === 'location' && !!m.location))
  );

  // Reactions: a pill under the bubble, like WhatsApp; the quick row in the menu toggles ours.
  const WAM_QUICK_REACTIONS = ['👍', '❤️', '😂', '😮', '😢', '🙏'];
  const reactions = $derived(deleted ? [] : m.reactions || []);
  const reactionTotal = $derived(reactions.reduce((n, r) => n + r.count, 0));
  const reactionTitle = $derived(reactions.map((r) => `${r.emoji} ${r.senders.join(', ')}`).join('\n'));
  const myReaction = $derived(reactions.find((r) => r.mine)?.emoji || '');

  async function wamReact(emoji) {
    try {
      await wamReactMessage(m.chat_jid, m.id, emoji === myReaction ? '' : emoji);
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }

  async function wamInfo() {
    try {
      const rows = await wamFetchAttribution(m.chat_jid, m.id);
      if (!rows.length) return wamAlert('No internal actions recorded for this message (sent from the phone or received).', 'note');
      wamAlert(rows.map((r) => `${r.action} by ${r.actor} · ${new Date(r.created_at).toLocaleString()}`).join('\n'), 'note');
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }
</script>

<div data-msg={m.id} class={cn('flex rounded-lg', m.from_me ? 'justify-end' : 'justify-start', spaced && 'mt-2', reactions.length && 'mb-3.5')}>
  <div
    class={cn(
      'group relative max-w-[85%] min-w-24 rounded-2xl text-[15px] leading-snug break-words md:max-w-[65%]',
      bare ? 'pb-1' : cn('px-3 shadow-xs', card ? 'pt-1.5 pb-2' : 'pt-2 pb-1.5 [@media(hover:none)]:pr-9'),
      bare ? '' : m.from_me ? 'bg-bubble-out' : 'bg-bubble-in',
      tail && !bare && (m.from_me ? 'wam-tail-out' : 'wam-tail-in'),
      showMedia && m.kind === 'image' && 'w-72 max-w-[85%]',
      tiled && 'max-w-full md:max-w-full'
    )}
  >
    {#if showSender}
      <!-- Over a sticker, which has no bubble, the name gets a pill of its own. -->
      <div class={cn('flex items-baseline justify-between gap-4 text-sm', bare ? 'wam-tail-in relative mb-1 w-fit max-w-full rounded-2xl bg-bubble-in px-3 py-1' : 'mb-0.5', card && !bare && '[@media(hover:none)]:pr-6')}>
        <span class="min-w-0 truncate font-semibold" style:color={wamSenderColor(m.sender_jid)}>{unsavedPhone ? '~ ' : ''}{unsavedPhone ? wamSenderName(m).replace(/^~\s*/, '') : wamSenderName(m)}</span>
        {#if unsavedPhone && wamSenderName(m) !== wamJidLabel(m.sender_jid)}
          <span class="shrink-0 text-xs text-muted-foreground tabular-nums">{wamPhoneLabel(unsavedPhone)}</span>
        {/if}
      </div>
    {/if}
    {#if m.forwarded && !deleted}
      <div class="mb-0.5 flex items-center gap-1 pr-6 text-xs text-muted-foreground italic">
        {#if m.forwarded >= 5}<ChevronsRight class="size-3.5" />Forwarded many times{:else}<Forward class="size-3.5" />Forwarded{/if}
      </div>
    {/if}
    {#if m.quoted_id && !deleted}
      <!-- The colour bar is its own strip: a border would curve round the corners. -->
      <button
        type="button"
        class="mt-1 mb-1.5 flex w-full cursor-pointer overflow-hidden rounded-md bg-foreground/5 text-left text-sm text-muted-foreground hover:bg-foreground/10"
        aria-label="Go to the quoted message"
        onclick={() => onJump(m.quoted_id)}
      >
        <div class="w-1 shrink-0" style:background={quoted.color}></div>
        <div class="min-w-0 flex-1 px-2.5 py-1.5">
        {#if quoted.name}<div class="truncate font-semibold" style:color={quoted.color}>{quoted.name}</div>{/if}
        <!-- Clamped inside the padding, or a fourth line would show through it. -->
        <div class="line-clamp-3 break-words">{#if m.quoted_text}{#each wamTextParts(m.quoted_text, m.mentions) as p}{#if p.mention}<span class="font-medium text-brand-text">{p.mention}</span>{:else}{p.text}{/if}{/each}{:else}Message{/if}</div>
        </div>
      </button>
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
      {:else if fileUrl && m.kind === 'video'}
        <!-- svelte-ignore a11y_media_has_caption -->
        <video controls preload="none" src={fileUrl} class="-mx-1.5 mt-0.5 mb-1 block max-h-80 w-[calc(100%+0.75rem)] rounded-xl bg-black"></video>
      {:else if fileUrl && m.kind === 'audio'}
        <VoiceNote {m} url={fileUrl} />
      {:else if m.kind === 'document'}
        <DocumentCard {m} url={fileUrl} />
      {:else if m.kind === 'poll'}
        <Poll {m} />
      {:else if m.kind === 'location' && m.location}
        <LocationCard loc={m.location} />
      {:else if m.kind === 'contact' && m.contacts?.length}
        <ContactCards cards={m.contacts} />
      {:else if m.kind === 'event' && m.event}
        <EventCard {m} />
      {:else if m.kind === 'call'}
        <span class="flex items-center gap-2"><PhoneMissed class="size-4 shrink-0 text-destructive" />{m.text}</span>
      {:else if kind}
        <!-- Media we can't show: say so on its own line, then the caption. -->
        {@const Icon = kind[0]}
        <span class="mb-0.5 flex items-center gap-1.5 text-sm text-muted-foreground italic">
          <Icon class="size-4 shrink-0" />
          {['image', 'video', 'audio', 'document', 'sticker'].includes(m.kind)
            ? `${kind[1]} can't be downloaded right now`
            : kind[1]}
        </span>
      {/if}
      {#if !['poll', 'call'].includes(m.kind) && !(m.kind === 'event' && m.event) && !(m.kind === 'contact' && m.contacts?.length) && !(m.kind === 'location' && m.location) && !(m.kind === 'document' && m.text === (m.document?.name || m.text) )}<span class="whitespace-pre-wrap">{#each wamTextParts(shownText, m.mentions) as p}{#if p.mention}<span class="font-medium text-brand-text">{p.mention}</span>{:else}{p.text}{/if}{/each}</span>{#if longText && !expanded}<button type="button" class="ml-1 font-medium text-brand-text hover:underline" onclick={() => (expanded = true)}>Read more</button>{/if}{/if}
      {#if m.translation}
        <div class="mt-1.5 border-t border-foreground/10 pt-1">
          <div class="flex items-center gap-1 text-[11px] text-muted-foreground"><Languages class="size-3" />Translated to English</div>
          <p class="whitespace-pre-wrap">{m.translation}</p>
        </div>
      {/if}
    {/if}

    <span
      class={cn(
        'inline-flex items-center gap-1 text-[11px] leading-none',
        bare ? 'mt-1 rounded-full bg-background/80 px-2 py-1 text-muted-foreground' : cn('float-right mt-2 ml-3 text-muted-foreground', !card && '-mb-0.5'),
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

    {#if m.kind === 'poll' && m.poll && !deleted}
      <div class="clear-both"></div>
      <div class="-mx-3 mt-2.5 border-t border-foreground/10 px-3"><PollVotes {m} /></div>
    {/if}

    {#if m.from_me && m.sent_by}
      <div class="clear-both"></div>
      <div class="mt-2.5 truncate border-t border-foreground/10 pt-1 text-[11px] text-muted-foreground" title="Internal attribution, not visible on WhatsApp">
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
        <DropdownMenu.Content align="end" class="w-60">
          <div class="flex justify-between px-1 pb-1" role="group" aria-label="React">
            {#each WAM_QUICK_REACTIONS as emoji (emoji)}
              <DropdownMenu.Item
                class={cn('size-9 justify-center rounded-full p-0 text-xl', myReaction === emoji && 'bg-brand-soft')}
                aria-label={myReaction === emoji ? `Remove ${emoji} reaction` : `React with ${emoji}`}
                onSelect={() => wamReact(emoji)}>{emoji}</DropdownMenu.Item
              >
            {/each}
          </div>
          <DropdownMenu.Separator />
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

    {#if reactions.length}
      <button
        type="button"
        class={cn(
          'absolute -bottom-4 flex items-center gap-0.5 rounded-full border bg-background px-1.5 py-0.5 text-sm leading-none shadow-xs',
          m.from_me ? 'right-2' : 'left-2'
        )}
        title={reactionTitle}
        aria-label={`Reactions: ${reactionTitle.replaceAll('\n', '; ')}`}
        onclick={() => wamAlert(reactionTitle, 'note')}
      >
        {#each reactions.slice(0, 3) as r (r.emoji)}<span>{r.emoji}</span>{/each}
        {#if reactionTotal > 1}<span class="ml-0.5 text-xs text-muted-foreground tabular-nums">{reactionTotal}</span>{/if}
      </button>
    {/if}
  </div>
</div>

{#if showMedia && m.kind === 'image'}
  <PhotoViewer
    bind:open={viewing}
    src={mediaUrl}
    title={m.from_me ? 'You' : wamSenderName(m)}
    subtitle={new Date(m.timestamp).toLocaleString([], { dateStyle: 'short', timeStyle: 'short' })}
    caption={m.text}
  />
{/if}
