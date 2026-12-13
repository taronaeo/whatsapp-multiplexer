<script>
  // Contact / group info, opened by tapping the chat header (like WhatsApp):
  // photo, number, About or description, notes, scheduled messages, shared
  // media/docs/links, AI moderation, and group members.
  import X from '@lucide/svelte/icons/x';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import Clock from '@lucide/svelte/icons/clock';
  import FileText from '@lucide/svelte/icons/file-text';
  import Link from '@lucide/svelte/icons/link';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import Paperclip from '@lucide/svelte/icons/paperclip';
  import BadgeCheck from '@lucide/svelte/icons/badge-check';
  import Avatar from './Avatar.svelte';
  import { Button } from '$lib/components/ui/button/index.js';
  import { wamFetchChatInfo, wamFetchChatMedia, wamFetchScheduled, wamCancelScheduled } from '$lib/api.js';
  import { wamState, wamAlert, wamMessageContact } from '$lib/state.svelte.js';
  import { wamChatTitle } from '$lib/format.js';
  import { cn } from '$lib/utils.js';

  let { chat, onClose, isAdmin = false, modActive = false, modOn = false, modSaving = false, onToggleModeration } = $props();
  const jid = $derived(chat.jid);

  let info = $state(null);
  let tab = $state('media');
  let items = $state([]);
  let scheduled = $state([]);
  let memberQuery = $state('');

  $effect(() => {
    const j = jid;
    wamFetchChatInfo(j)
      .then((i) => j === jid && (info = i))
      .catch(() => {});
  });
  $effect(() => {
    const j = jid;
    const k = tab;
    wamFetchChatMedia(j, k)
      .then((r) => j === jid && k === tab && (items = r))
      .catch(() => (items = []));
  });
  $effect(() => {
    wamState.scheduledVersion[jid];
    const j = jid;
    wamFetchScheduled(j)
      .then((r) => j === jid && (scheduled = r))
      .catch(() => {});
  });

  const contact = $derived(wamState.contactsByJid[jid]);
  const title = $derived(wamChatTitle(chat));
  const phone = $derived(info?.phone ? '+' + info.phone : '');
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

  async function wamCancel(s) {
    try {
      await wamCancelScheduled(s.id);
      scheduled = scheduled.filter((x) => x.id !== s.id);
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }
</script>

<aside class="absolute inset-0 z-30 flex flex-col bg-background md:static md:w-96 md:shrink-0 md:border-l" aria-label={chat.is_group ? 'Group info' : 'Contact info'}>
  <header class="flex shrink-0 items-center gap-2 border-b px-2 pt-[max(env(safe-area-inset-top),0.5rem)] pb-2 md:px-3">
    <Button variant="ghost" size="icon-lg" class="rounded-full" aria-label="Close" onclick={onClose}>
      <ArrowLeft class="size-5 md:hidden" /><X class="hidden size-5 md:block" />
    </Button>
    <h2 class="font-semibold">{chat.is_group ? 'Group info' : 'Contact info'}</h2>
  </header>

  <div class="min-h-0 flex-1 overflow-y-auto bg-muted/30 pb-8">
    <section class="flex flex-col items-center bg-background px-4 pt-6 pb-5 text-center">
      <Avatar {jid} name={title} group={chat.is_group} photo class="size-32 text-4xl" />
      <h3 class="mt-3 text-xl font-semibold">{title}</h3>
      {#if chat.is_group}
        <p class="text-sm text-muted-foreground">Group{info?.size ? ` · ${info.size} members` : ''}</p>
      {:else if phone && phone !== title}
        <p class="text-muted-foreground">{phone}</p>
      {/if}
      {#if info?.business}<p class="mt-1 flex items-center gap-1 text-sm text-brand-text"><BadgeCheck class="size-4" />{info.business}</p>{/if}
    </section>

    {#if info?.about || info?.description || contact?.notes}
      <section class="mt-2 grid gap-3 bg-background px-5 py-4 text-sm">
        {#if info?.description}<div><div class="text-xs text-muted-foreground">Description</div><p class="whitespace-pre-wrap">{info.description}</p></div>{/if}
        {#if info?.about}<div><div class="text-xs text-muted-foreground">About</div><p>{info.about}</p></div>{/if}
        {#if contact?.notes}<div><div class="text-xs text-muted-foreground">Notes (internal)</div><p class="whitespace-pre-wrap">{contact.notes}</p></div>{/if}
      </section>
    {/if}
    {#if info?.created_at}<p class="bg-background px-5 pb-3 text-xs text-muted-foreground">Created {new Date(info.created_at).toLocaleDateString()}</p>{/if}

    <section class="mt-2 bg-background py-3">
      <div class="flex items-center gap-1 px-5">
        <h4 class="flex-1 text-sm font-medium">Media, links and docs</h4>
      </div>
      <div class="mx-5 mt-2 grid grid-cols-3 rounded-full bg-muted p-0.5 text-sm">
        {#each [['media', 'Media'], ['docs', 'Docs'], ['links', 'Links']] as [k, label]}
          <button type="button" class={cn('rounded-full py-1', tab === k ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground')} onclick={() => (tab = k)}>{label}</button>
        {/each}
      </div>
      <div class="mt-3 px-5">
        {#if !items.length}
          <p class="py-4 text-center text-sm text-muted-foreground">Nothing shared yet.</p>
        {:else if tab === 'media'}
          <div class="grid grid-cols-3 gap-1">
            {#each items as m (m.id)}
              <a href={mediaUrl(m)} target="_blank" rel="noopener" class="relative block aspect-square overflow-hidden rounded-md bg-muted">
                {#if m.kind === 'image' && m.has_media}<img src={mediaUrl(m)} alt="" loading="lazy" class="size-full object-cover" onerror={(e) => (e.currentTarget.style.display = 'none')} />{/if}
                {#if m.kind === 'video'}<span class="absolute inset-0 grid place-items-center text-xs text-muted-foreground">Video</span>{/if}
              </a>
            {/each}
          </div>
        {:else if tab === 'docs'}
          <ul class="grid gap-1">
            {#each items as m (m.id)}
              <li>
                <a href={m.has_media ? `${mediaUrl(m)}?download=1` : undefined} class="flex items-center gap-3 rounded-lg px-2 py-2 hover:bg-muted">
                  <FileText class="size-6 shrink-0 text-muted-foreground" />
                  <span class="min-w-0 flex-1"><span class="block truncate text-sm">{m.text || 'Document'}</span><span class="text-xs text-muted-foreground">{new Date(m.timestamp).toLocaleDateString()}</span></span>
                </a>
              </li>
            {/each}
          </ul>
        {:else}
          <ul class="grid gap-1">
            {#each items as m (m.id)}
              {#each links(m.text).slice(0, 3) as url}
                <li><a href={url} target="_blank" rel="noopener noreferrer" class="flex items-center gap-3 rounded-lg px-2 py-2 hover:bg-muted"><Link class="size-5 shrink-0 text-muted-foreground" /><span class="min-w-0 truncate text-sm text-brand-text">{url}</span></a></li>
              {/each}
            {/each}
          </ul>
        {/if}
      </div>
    </section>

    <section class="mt-2 bg-background py-3">
      <h4 class="flex items-center gap-2 px-5 text-sm font-medium"><Clock class="size-4 text-brand-text" />Scheduled messages</h4>
      {#if scheduled.length}
        <ul class="mt-2 divide-y">
          {#each scheduled as s (s.id)}
            <li class="flex items-start gap-3 px-5 py-2">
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
        <p class="px-5 pt-1 text-sm text-muted-foreground">None. Use the clock next to Send to schedule one.</p>
      {/if}
    </section>

    {#if isAdmin || (modActive && modOn)}
      <section class="mt-2 bg-background px-5 py-3">
        <div class="flex items-center gap-3">
          <ShieldCheck class={cn('size-5', modActive && modOn ? 'text-brand-text' : 'text-muted-foreground')} />
          <div class="min-w-0 flex-1">
            <div class="text-sm font-medium">AI moderation</div>
            <div class="text-xs text-muted-foreground">{modActive ? (modOn ? 'On for this chat' : 'Off for this chat') : 'The Moderation hook is off (You → Hooks)'}</div>
          </div>
          {#if isAdmin}
            <button
              type="button"
              role="switch"
              aria-checked={modActive && modOn}
              aria-label="AI moderation for this chat"
              disabled={modSaving || !modActive}
              class={cn('relative h-6 w-11 shrink-0 rounded-full transition-colors disabled:opacity-50', modActive && modOn ? 'bg-primary' : 'bg-muted-foreground/30')}
              onclick={onToggleModeration}
            >
              <span class={cn('absolute top-0.5 left-0.5 size-5 rounded-full bg-white shadow transition-transform', modActive && modOn && 'translate-x-5')}></span>
            </button>
          {/if}
        </div>
      </section>
    {/if}

    {#if chat.is_group}
      <section class="mt-2 bg-background py-3">
        <h4 class="px-5 text-sm font-medium">{info?.size ? `${info.size} members` : 'Members'}</h4>
        {#if info?.participants?.length > 8}
          <input bind:value={memberQuery} placeholder="Search members" class="mx-5 mt-2 h-9 w-[calc(100%-2.5rem)] rounded-full bg-muted px-4 text-sm outline-none" />
        {/if}
        {#if info && !info.live}
          <p class="px-5 pt-1 text-sm text-muted-foreground">Connect WhatsApp to see members.</p>
        {/if}
        <ul class="mt-1">
          <li class="flex items-center gap-3 px-5 py-2">
            <Avatar jid="me" name="You" size="md" />
            <span class="min-w-0 flex-1 font-medium">You (shared number)</span>
            {#if info?.we_are_admin}<span class="rounded-full bg-brand-soft px-2 py-0.5 text-xs text-brand-text">Group admin</span>{/if}
          </li>
          {#each members as p (p.jid)}
            <li>
              <button type="button" class="flex w-full items-center gap-3 px-5 py-2 text-left hover:bg-muted" onclick={() => wamMessageContact(p.jid)}>
                <Avatar jid={p.jid} name={p.name || p.phone} photo size="md" />
                <span class="min-w-0 flex-1">
                  <span class="block truncate">{wamState.contactsByJid[p.jid]?.name || p.name || (p.phone ? '+' + p.phone : 'Member')}</span>
                  {#if p.phone && (wamState.contactsByJid[p.jid]?.name || p.name)}<span class="block truncate text-xs text-muted-foreground">+{p.phone}</span>{/if}
                </span>
                {#if p.is_admin}<span class="rounded-full bg-brand-soft px-2 py-0.5 text-xs text-brand-text">Group admin</span>{/if}
              </button>
            </li>
          {/each}
        </ul>
      </section>
    {/if}
  </div>
</aside>
