<script>
  // Contact / group / business info, opened by tapping the chat header. Laid
  // out like WhatsApp on iPhone: photo and name, round action buttons, then
  // grouped cards, with media, scheduled messages and search as sub-pages.
  import X from '@lucide/svelte/icons/x';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Forward from '@lucide/svelte/icons/forward';
  import Search from '@lucide/svelte/icons/search';
  import Info from '@lucide/svelte/icons/info';
  import Image from '@lucide/svelte/icons/image';
  import Clock from '@lucide/svelte/icons/clock';
  import FileText from '@lucide/svelte/icons/file-text';
  import Link from '@lucide/svelte/icons/link';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import Paperclip from '@lucide/svelte/icons/paperclip';
  import CircleUser from '@lucide/svelte/icons/circle-user';
  import Avatar from './Avatar.svelte';
  import PhotoViewer from './PhotoViewer.svelte';
  import ContactDialog from './ContactDialog.svelte';
  import { Button } from '$lib/components/ui/button/index.js';
  import { wamFetchChatInfo, wamFetchChatMedia, wamSearchChat, wamFetchScheduled, wamCancelScheduled } from '$lib/api.js';
  import { wamState, wamAlert, wamMessageContact } from '$lib/state.svelte.js';
  import { wamChatTitle, wamSenderName } from '$lib/format.js';
  import { cn } from '$lib/utils.js';

  let { chat, onClose, isAdmin = false, modActive = false, modOn = false, modSaving = false, onToggleModeration } = $props();
  const jid = $derived(chat.jid);

  let info = $state(null);
  let page = $state('main'); // main | media | scheduled | search
  let tab = $state('media');
  let shared = $state({ media: [], docs: [], links: [] });
  let scheduled = $state([]);
  let memberQuery = $state('');
  let query = $state('');
  let results = $state([]);
  let scrolled = $state(false);
  let contactOpen = $state(false);

  $effect(() => {
    const j = jid;
    wamFetchChatInfo(j)
      .then((i) => j === jid && (info = i))
      .catch(() => {});
    for (const k of ['media', 'docs', 'links']) {
      wamFetchChatMedia(j, k)
        .then((r) => j === jid && (shared[k] = r))
        .catch(() => {});
    }
  });
  $effect(() => {
    wamState.scheduledVersion[jid];
    const j = jid;
    wamFetchScheduled(j)
      .then((r) => j === jid && (scheduled = r))
      .catch(() => {});
  });
  // Search as you type, after a short pause.
  $effect(() => {
    const q = query.trim();
    if (!q) {
      results = [];
      return;
    }
    const t = setTimeout(() => {
      wamSearchChat(jid, q)
        .then((r) => q === query.trim() && (results = r))
        .catch((e) => wamAlert(e.message, 'error'));
    }, 250);
    return () => clearTimeout(t);
  });

  const contact = $derived(wamState.contactsByJid[jid]);
  const title = $derived(wamChatTitle(chat));
  const phone = $derived(info?.phone ? '+' + info.phone : '');
  const kindTitle = $derived(chat.is_group ? 'Group info' : info?.business ? 'Business info' : 'Contact info');
  const heading = $derived(
    page === 'media' ? 'Media, links and docs' : page === 'scheduled' ? 'Scheduled messages' : page === 'search' ? 'Search' : scrolled ? title : kindTitle
  );
  const sharedCount = $derived.by(() => {
    const lists = Object.values(shared);
    const n = lists.reduce((sum, l) => sum + l.length, 0);
    return n ? (lists.some((l) => l.length >= 60) ? `${n}+` : String(n)) : 'None';
  });
  const items = $derived(shared[tab]);
  const mediaUrl = (m) => `/api/chats/${encodeURIComponent(m.chat_jid)}/messages/${encodeURIComponent(m.id)}/media`;
  const when = (t) => new Date(t).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
  const members = $derived.by(() => {
    const q = memberQuery.trim().toLowerCase();
    const list = info?.participants || [];
    return list
      .filter((p) => !q || (p.name || '').toLowerCase().includes(q) || (p.phone || '').includes(q.replace(/\D/g, '') || '\u0000'))
      .sort((a, b) => Number(b.is_admin) - Number(a.is_admin) || (a.name || a.phone || '').localeCompare(b.name || b.phone || ''));
  });
  const links = (text) => text.match(/https?:\/\/[^\s]+/g) || [];

  function wamBack() {
    if (page === 'main') return onClose();
    page = 'main';
    scrolled = false;
  }

  async function wamShare() {
    const text = `${title}\n${phone}`;
    try {
      if (navigator.share) return await navigator.share({ title, text });
      await navigator.clipboard.writeText(text);
      wamAlert('Name and number copied');
    } catch (e) {
      if (e.name !== 'AbortError') wamAlert("Couldn't share this contact", 'error');
    }
  }

  async function wamCancel(s) {
    try {
      await wamCancelScheduled(s.id);
      scheduled = scheduled.filter((x) => x.id !== s.id);
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }

  const card = 'overflow-hidden rounded-3xl bg-muted/60';
  const row = 'flex w-full items-center gap-4 px-5 py-3.5 text-left';
  const glass =
    'rounded-full border border-foreground/10 bg-background/60 shadow-[inset_0_1px_0_rgba(255,255,255,0.12)] backdrop-blur-xl backdrop-saturate-150';
  let viewingPhoto = $state(false);
  let viewing = $state(null); // shared photo open full screen
</script>

<aside class="absolute inset-0 z-30 flex flex-col bg-background md:relative md:inset-auto md:w-96 md:shrink-0 md:border-l" aria-label={chat.is_group ? 'Group info' : 'Contact info'}>
  <header
    class={cn(
      'absolute inset-x-0 top-0 z-10 flex items-center gap-2 px-2.5 pt-[max(env(safe-area-inset-top),0.5rem)] pb-2 transition-colors',
      scrolled && 'border-b bg-background/70 backdrop-blur-xl'
    )}
  >
    <button type="button" class={cn(glass, 'grid size-12 shrink-0 place-items-center')} aria-label={page === 'main' ? 'Close' : 'Back'} onclick={wamBack}>
      {#if page === 'main'}
        <ChevronLeft class="size-7 pr-0.5 md:hidden" /><X class="hidden size-5 md:block" />
      {:else}
        <ChevronLeft class="size-7 pr-0.5" />
      {/if}
    </button>
    <h2 class="min-w-0 flex-1 truncate pr-12 text-center font-semibold">{heading}</h2>
  </header>

  <div
    class="min-h-0 flex-1 overflow-y-auto px-4 pt-[calc(max(env(safe-area-inset-top),0.5rem)+4rem)] pb-[max(env(safe-area-inset-bottom),2rem)]"
    onscroll={(e) => (scrolled = e.currentTarget.scrollTop > (page === 'main' ? 180 : 4))}
  >
    {#key page}
      {#if page === 'main'}
        <div class="grid gap-4">
          <section class="flex flex-col items-center pt-2 text-center">
            <!-- The avatar has no <img> when there is no photo to enlarge. -->
            <button type="button" class="cursor-zoom-in rounded-full" aria-label="View photo" onclick={(e) => e.currentTarget.querySelector('img') && (viewingPhoto = true)}>
              <Avatar {jid} name={title} group={chat.is_group} photo class="size-36 [&_[data-slot=avatar-fallback]]:text-4xl" />
            </button>
            <h3 class="mt-4 text-2xl font-bold break-words">{title}</h3>
            {#if chat.is_group}
              <p class="text-muted-foreground">Group{info?.size ? ` · ${info.size} members` : ''}</p>
            {:else if phone && phone !== title}
              <p class="text-muted-foreground tabular-nums">{phone}</p>
            {/if}
            <div class="mt-5 flex justify-center gap-10">
              {#if !chat.is_group && phone}
                <button type="button" class="grid justify-items-center gap-1.5 text-xs" onclick={wamShare}>
                  <span class="grid h-14 w-18 place-items-center rounded-full bg-muted/60"><Forward class="size-6" /></span>Share
                </button>
              {/if}
              <button type="button" class="grid justify-items-center gap-1.5 text-xs" onclick={() => ((page = 'search'), (scrolled = false))}>
                <span class="grid h-14 w-18 place-items-center rounded-full bg-muted/60"><Search class="size-6" /></span>Search
              </button>
            </div>
          </section>

          {#if info?.about || info?.description}
            <section class={cn(card, 'px-5 py-3.5')}>
              <p class="whitespace-pre-wrap">{info.description || info.about}</p>
              <p class="mt-1 text-xs text-muted-foreground">{info.description ? 'Description' : 'About'}</p>
            </section>
          {/if}

          {#if isAdmin && !chat.is_group && info && !contact}
            <section class={card}>
              <button type="button" class={cn(row, 'text-brand-text hover:bg-foreground/5')} onclick={() => (contactOpen = true)}>Add {title} to contacts</button>
            </section>
          {/if}

          {#if info?.business}
            <section class={cn(card, row)}>
              <Info class="size-5 shrink-0" />
              <div>
                <div>Business account</div>
                <div class="text-xs text-muted-foreground">This account uses WhatsApp Business as “{info.business}”.</div>
              </div>
            </section>
          {/if}

          <section class={cn(card, 'divide-y')}>
            <button type="button" class={cn(row, 'hover:bg-foreground/5')} onclick={() => ((page = 'media'), (scrolled = false))}>
              <Image class="size-5 shrink-0" /><span class="flex-1">Media, links and docs</span>
              <span class="text-muted-foreground">{sharedCount}</span><ChevronRight class="size-4 text-muted-foreground" />
            </button>
            <button type="button" class={cn(row, 'hover:bg-foreground/5')} onclick={() => ((page = 'scheduled'), (scrolled = false))}>
              <Clock class="size-5 shrink-0" /><span class="flex-1">Scheduled messages</span>
              <span class="text-muted-foreground">{scheduled.length || 'None'}</span><ChevronRight class="size-4 text-muted-foreground" />
            </button>
          </section>

          {#if isAdmin || (modActive && modOn)}
            <section class={cn(card, row)}>
              <ShieldCheck class="size-5 shrink-0" />
              <div class="min-w-0 flex-1">
                <div>AI moderation</div>
                <div class="text-xs text-muted-foreground">{modActive ? (modOn ? 'On for this chat' : 'Off for this chat') : 'The Moderation hook is off (You → Hooks)'}</div>
              </div>
              {#if isAdmin}
                <button
                  type="button"
                  role="switch"
                  aria-checked={modActive && modOn}
                  aria-label="AI moderation for this chat"
                  disabled={modSaving || !modActive}
                  class={cn('relative h-7 w-12 shrink-0 rounded-full transition-colors disabled:opacity-50', modActive && modOn ? 'bg-primary' : 'bg-muted-foreground/30')}
                  onclick={onToggleModeration}
                >
                  <span class={cn('absolute top-0.5 left-0.5 size-6 rounded-full bg-white shadow transition-transform', modActive && modOn && 'translate-x-5')}></span>
                </button>
              {/if}
            </section>
          {/if}

          {#if contact}
            <section class={card}>
              <button type="button" class={cn(row, isAdmin && 'hover:bg-foreground/5')} disabled={!isAdmin} onclick={() => (contactOpen = true)}>
                <CircleUser class="size-5 shrink-0" />
                <span class="min-w-0 flex-1">
                  <span class="block">Contact details</span>
                  {#if contact.notes}<span class="block text-xs whitespace-pre-wrap text-muted-foreground">{contact.notes}</span>{/if}
                </span>
                {#if isAdmin}<ChevronRight class="size-4 text-muted-foreground" />{/if}
              </button>
            </section>
          {/if}

          {#if chat.is_group}
            <h4 class="px-5 pt-2 text-lg font-semibold">{info?.size ? `${info.size} members` : 'Members'}</h4>
            {#if info?.participants?.length > 8}
              <input bind:value={memberQuery} placeholder="Search members" class="h-10 w-full rounded-full bg-muted/60 px-5 text-base outline-none md:text-sm" />
            {/if}
            <section class={cn(card, 'divide-y')}>
              <div class={cn(row, 'py-2.5')}>
                <Avatar jid="me" name="You" size="md" />
                <span class="min-w-0 flex-1">You (shared number)</span>
                {#if info?.we_are_admin}<span class="text-xs text-muted-foreground">Admin</span>{/if}
              </div>
              {#each members as p (p.jid)}
                <button type="button" class={cn(row, 'py-2.5 hover:bg-foreground/5')} onclick={() => wamMessageContact(p.jid)}>
                  <Avatar jid={p.jid} name={p.name || p.phone} photo size="md" />
                  <span class="min-w-0 flex-1">
                    <span class="block truncate">{wamState.contactsByJid[p.jid]?.name || p.name || (p.phone ? '+' + p.phone : 'Member')}</span>
                    {#if p.phone && (wamState.contactsByJid[p.jid]?.name || p.name)}<span class="block truncate text-xs text-muted-foreground">+{p.phone}</span>{/if}
                  </span>
                  {#if p.is_admin}<span class="text-xs text-muted-foreground">Admin</span>{/if}
                </button>
              {/each}
            </section>
            {#if info && !info.live}<p class="px-5 text-xs text-muted-foreground">Connect WhatsApp to see members.</p>{/if}
            {#if info?.created_at}<p class="px-5 text-xs text-muted-foreground">Group created {new Date(info.created_at).toLocaleDateString()}</p>{/if}
          {/if}
        </div>
      {:else if page === 'media'}
        <div class="grid grid-cols-3 rounded-full bg-muted/60 p-1 text-sm">
          {#each [['media', 'Media'], ['docs', 'Docs'], ['links', 'Links']] as [k, label]}
            <button type="button" class={cn('rounded-full py-1.5', tab === k ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground')} onclick={() => (tab = k)}>{label}</button>
          {/each}
        </div>
        <div class="mt-4">
          {#if !items.length}
            <p class="py-8 text-center text-sm text-muted-foreground">Nothing shared yet.</p>
          {:else if tab === 'media'}
            <div class="grid grid-cols-4 gap-1">
              {#each items as m (m.id)}
                <!-- Photos open in the viewer, like in the chat; videos play in a new tab. -->
                <svelte:element
                  this={m.kind === 'image' && m.has_media ? 'button' : 'a'}
                  type={m.kind === 'image' && m.has_media ? 'button' : undefined}
                  href={m.kind === 'image' && m.has_media ? undefined : mediaUrl(m)}
                  target={m.kind === 'image' && m.has_media ? undefined : '_blank'}
                  rel="noopener"
                  aria-label={m.kind === 'image' ? 'View photo' : 'Play video'}
                  onclick={m.kind === 'image' && m.has_media ? () => (viewing = m) : undefined}
                  class="relative block aspect-square overflow-hidden rounded-md bg-muted"
                >
                  {#if m.kind === 'image' && m.has_media}<img src={mediaUrl(m)} alt="" loading="lazy" class="size-full object-cover" onerror={(e) => (e.currentTarget.style.display = 'none')} />{/if}
                  {#if m.kind === 'video'}<span class="absolute inset-0 grid place-items-center text-xs text-muted-foreground">Video</span>{/if}
                </svelte:element>
              {/each}
            </div>
          {:else if tab === 'docs'}
            <ul class={cn(card, 'divide-y')}>
              {#each items as m (m.id)}
                <li>
                  <a href={m.has_media ? `${mediaUrl(m)}?download=1` : undefined} class={cn(row, 'hover:bg-foreground/5')}>
                    <FileText class="size-6 shrink-0 text-muted-foreground" />
                    <span class="min-w-0 flex-1"><span class="block truncate text-sm">{m.document?.name || m.text || 'Document'}</span><span class="text-xs text-muted-foreground">{new Date(m.timestamp).toLocaleDateString()}</span></span>
                  </a>
                </li>
              {/each}
            </ul>
          {:else}
            <ul class={cn(card, 'divide-y')}>
              {#each items as m (m.id)}
                {#each links(m.text).slice(0, 3) as url}
                  <li><a href={url} target="_blank" rel="noopener noreferrer" class={cn(row, 'hover:bg-foreground/5')}><Link class="size-5 shrink-0 text-muted-foreground" /><span class="min-w-0 truncate text-sm text-brand-text">{url}</span></a></li>
                {/each}
              {/each}
            </ul>
          {/if}
        </div>
      {:else if page === 'scheduled'}
        {#if scheduled.length}
          <ul class={cn(card, 'divide-y')}>
            {#each scheduled as s (s.id)}
              <li class="flex items-start gap-3 px-5 py-3">
                <div class="min-w-0 flex-1 text-sm">
                  <div class={cn('text-xs font-medium', s.status === 'failed' ? 'text-destructive' : 'text-brand-text')}>
                    {s.status === 'failed' ? 'Failed · was due ' : ''}{when(s.send_at)} · by {s.created_by}
                  </div>
                  {#if s.file_name}<div class="flex items-center gap-1 text-xs text-muted-foreground"><Paperclip class="size-3" />{s.file_name}</div>{/if}
                  {#if s.text}<div class="line-clamp-3 whitespace-pre-wrap">{s.text}</div>{/if}
                </div>
                <Button variant="ghost" size="sm" onclick={() => wamCancel(s)}>{s.status === 'failed' ? 'Dismiss' : 'Cancel'}</Button>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="py-8 text-center text-sm text-muted-foreground">None. Use the clock next to Send to schedule one.</p>
        {/if}
      {:else}
        <!-- svelte-ignore a11y_autofocus -->
        <input bind:value={query} autofocus type="search" placeholder="Search this chat" class="h-11 w-full rounded-full bg-muted/60 px-5 text-base outline-none" />
        {#if results.length}
          <ul class={cn(card, 'mt-4 divide-y')}>
            {#each results as m (m.id)}
              <li class="px-5 py-3 text-sm">
                <div class="flex justify-between gap-2 text-xs text-muted-foreground">
                  <span class="truncate font-medium">{m.from_me ? 'You' : wamSenderName(m)}</span><span class="shrink-0">{when(m.timestamp)}</span>
                </div>
                <p class="line-clamp-4 break-words whitespace-pre-wrap">{m.text}</p>
              </li>
            {/each}
          </ul>
        {:else if query.trim()}
          <p class="py-8 text-center text-sm text-muted-foreground">No messages found.</p>
        {/if}
      {/if}
    {/key}
  </div>
</aside>

{#if isAdmin}
  <ContactDialog bind:open={contactOpen} {contact} prefill={contact ? null : { phone: info?.phone || '', name: title.replace(/^~ /, '').replace(/^\+.*/, '') }} />
{/if}

<PhotoViewer bind:open={viewingPhoto} src="/api/chats/{encodeURIComponent(jid)}/photo?full=1" {title} />
{#if viewing}
  <PhotoViewer
    bind:open={() => true, (open) => !open && (viewing = null)}
    src={mediaUrl(viewing)}
    title={viewing.from_me ? 'You' : wamSenderName(viewing)}
    subtitle={new Date(viewing.timestamp).toLocaleString([], { dateStyle: 'short', timeStyle: 'short' })}
    caption={viewing.text}
  />
{/if}
