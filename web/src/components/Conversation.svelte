<script>
  import { tick } from 'svelte';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import Lock from '@lucide/svelte/icons/lock';
  import Shield from '@lucide/svelte/icons/shield';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
  import { wamState, wamOpenChat, wamLoadOlder, wamLoadPhoneContacts, wamAlert } from '$lib/state.svelte.js';
  import { wamSendText, wamSendFile, wamScheduleMessage, wamEditMessage, wamDeleteMessage, wamSetModeration } from '$lib/api.js';
  import ScheduledBar from './ScheduledBar.svelte';
  import PollDialog from './PollDialog.svelte';
  import ChatInfo from './ChatInfo.svelte';
  let infoOpen = $state(false);
  import ContactShareDialog from './ContactShareDialog.svelte';
  import EventDialog from './EventDialog.svelte';
  let contactOpen = $state(false);
  let eventOpen = $state(false);
  let pollOpen = $state(false);
  import { cn } from '$lib/utils.js';
  import { wamChatTitle, wamContactFor, wamDayLabel, wamJidLabel, wamSenderName } from '$lib/format.js';
  import Avatar from './Avatar.svelte';
  import Message from './Message.svelte';
  import Composer from './Composer.svelte';

  let { jid } = $props();

  let scroller = $state();
  let replyTo = $state(null);
  let editing = $state(null);
  let pendingDelete = $state(null);
  let loadingOlder = false;
  let stickToBottom = true;

  const chat = $derived(wamState.chats.find((c) => c.jid === jid) || { jid, name: '', is_group: jid.endsWith('@g.us') });
  const messages = $derived(wamState.messages[jid] || []);
  const subtitle = $derived.by(() => {
    if (!chat.is_group) {
      const notes = wamContactFor(jid)?.notes;
      return notes ? `${wamJidLabel(jid)} · ${notes}` : wamJidLabel(jid);
    }
    const names = [...new Set(messages.filter((m) => !m.from_me).map(wamSenderName))];
    return names.length ? ['You', ...names].join(', ') : 'Group';
  });

  // Group senders are marked unsaved only if the phone doesn't know them either.
  $effect(() => {
    if (chat.is_group && !wamState.phoneContacts.length) wamLoadPhoneContacts().catch(() => {});
  });

  $effect(() => {
    wamOpenChat(jid).catch((e) => wamAlert(e.message, 'error'));
  });

  // Keep pinned to the bottom when new messages arrive, unless the user scrolled up.
  $effect(() => {
    messages.length;
    if (stickToBottom) tick().then(() => scroller && (scroller.scrollTop = scroller.scrollHeight));
  });

  async function wamOnScroll() {
    stickToBottom = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 80;
    if (scroller.scrollTop < 120 && !loadingOlder && wamState.hasMore[jid]) {
      loadingOlder = true;
      const prevHeight = scroller.scrollHeight;
      try {
        if (await wamLoadOlder(jid)) {
          await tick();
          scroller.scrollTop = scroller.scrollHeight - prevHeight + scroller.scrollTop;
        }
      } finally {
        loadingOlder = false;
      }
    }
  }

  // Tapping a quoted reply scrolls to the original, loading older pages until
  // it is there, and flashes it.
  async function wamJumpTo(id) {
    stickToBottom = false;
    const find = () => scroller?.querySelector(`[data-msg="${CSS.escape(id)}"]`);
    loadingOlder = true; // the scroll handler must not load at the same time
    try {
      for (let pages = 0; !find() && wamState.hasMore[jid] && pages < 20; pages++) {
        if (!(await wamLoadOlder(jid))) break;
        await tick();
      }
    } catch (e) {
      return wamAlert(e.message, 'error');
    } finally {
      loadingOlder = false;
    }
    const el = find();
    if (!el) return wamAlert('The original message is not in this chat’s history', 'note');
    el.scrollIntoView({ block: 'center', behavior: 'smooth' });
    el.animate([{ backgroundColor: 'transparent' }, { backgroundColor: 'color-mix(in oklab, var(--primary) 25%, transparent)', offset: 0.3 }, { backgroundColor: 'transparent' }], { duration: 1600, delay: 250 });
  }

  async function wamSubmit(text, { file = null, sendAt = '' } = {}) {
    try {
      if (editing) {
        await wamEditMessage(jid, editing.id, text);
        editing = null;
      } else if (sendAt) {
        await wamScheduleMessage(jid, text, replyTo?.id, file, sendAt);
        replyTo = null;
        wamAlert(`Scheduled for ${new Date(sendAt).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })}`);
      } else {
        stickToBottom = true;
        if (file) await wamSendFile(jid, text, replyTo?.id, file);
        else await wamSendText(jid, text, replyTo?.id);
        replyTo = null;
      }
      return true;
    } catch (e) {
      wamAlert(e.message, 'error');
      return false;
    }
  }

  async function wamConfirmDelete() {
    const m = pendingDelete;
    pendingDelete = null;
    try {
      await wamDeleteMessage(jid, m.id);
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }

  // The header's floating glass pills.
  const glass =
    'pointer-events-auto rounded-full border border-foreground/10 bg-background/60 shadow-[0_6px_24px_-8px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.12)] backdrop-blur-xl backdrop-saturate-150';

  // ---- AI moderation switch (admins toggle it; everyone sees when it is on) ----
  const isAdmin = $derived(!!wamState.me?.is_admin);
  const modActive = $derived(!!wamState.config?.moderation_active);
  const modOn = $derived.by(() => {
    if (chat.moderation !== null && chat.moderation !== undefined) return chat.moderation;
    const scope = wamState.config?.moderation_scope;
    return scope === 'all' || (scope === 'groups' && chat.is_group);
  });
  let modSaving = $state(false);

  async function wamToggleModeration() {
    if (!modActive) {
      return wamAlert('The Moderation hook is off. Turn it on in Settings → Hooks first.', 'error');
    }
    modSaving = true;
    try {
      const updated = await wamSetModeration(jid, !modOn);
      const i = wamState.chats.findIndex((c) => c.jid === jid);
      if (i >= 0) wamState.chats[i] = { ...wamState.chats[i], moderation: updated.moderation };
      wamAlert(
        updated.moderation
          ? chat.is_group
            ? 'AI moderation is on. The shared number must be a group admin to delete other people’s messages.'
            : 'AI moderation is on for this chat.'
          : 'AI moderation is off for this chat.'
      );
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      modSaving = false;
    }
  }

  // Messages grouped by day, so each day's date label sticks only while that day is on screen.
  const days = $derived.by(() => {
    const out = [];
    messages.forEach((m, i) => {
      if (wamShowDay(i)) out.push({ key: m.id, label: wamDayLabel(m.timestamp), items: [] });
      // Stickers sent one after another sit two to a row, like WhatsApp.
      const items = out.at(-1).items;
      const last = items.at(-1)?.at(-1)?.m;
      if (last && wamIsSticker(m) && wamIsSticker(last) && last.from_me === m.from_me && (m.from_me || last.sender_jid === m.sender_jid)) {
        items.at(-1).push({ m, i });
      } else {
        items.push([{ m, i }]);
      }
    });
    return out;
  });

  const wamIsSticker = (m) => m.kind === 'sticker' && m.has_media && !m.revoked_at && !m.quoted_id;

  // Where one person's run of messages ends and another's begins.
  const wamNewSpeaker = (i) =>
    messages[i - 1].from_me !== messages[i].from_me || (!messages[i].from_me && messages[i - 1].sender_jid !== messages[i].sender_jid);

  function wamShowDay(i) {
    if (i === 0) return true;
    return new Date(messages[i - 1].timestamp).toDateString() !== new Date(messages[i].timestamp).toDateString();
  }
</script>

<div class="relative flex h-full min-h-0">
<section class="relative flex h-full min-h-0 min-w-0 flex-1 flex-col [--wam-head:calc(max(env(safe-area-inset-top),0.5rem)+3.75rem)]">
  <!-- Floating "liquid glass" header: messages scroll underneath and fade out. -->
  <header class="pointer-events-none absolute inset-x-0 top-0 z-20 flex items-center gap-2 px-2.5 pt-[max(env(safe-area-inset-top),0.5rem)] pb-3 md:px-4">
    <div class="absolute inset-0 -z-10 bg-gradient-to-b from-chat from-25% to-transparent"></div>
    <button type="button" class={cn(glass, 'grid size-12 shrink-0 place-items-center md:hidden')} aria-label="Back" onclick={() => (wamState.activeJid = null)}>
      <ChevronLeft class="size-7 pr-0.5" />
    </button>
    <button
      type="button"
      class={cn(glass, 'flex h-12 min-w-0 items-center gap-2.5 pr-5 pl-[3px] text-left')}
      aria-label={chat.is_group ? 'Group info' : 'Contact info'}
      onclick={() => (infoOpen = true)}
    >
      <Avatar {jid} name={wamChatTitle(chat)} group={chat.is_group} photo class="size-10 text-sm" />
      <div class="min-w-0 leading-tight">
        <div class="truncate font-semibold">{wamChatTitle(chat)}</div>
        <div class="truncate text-xs text-muted-foreground">{subtitle}</div>
      </div>
    </button>
    {#if isAdmin}
      <button
        type="button"
        class={cn(glass, 'ml-auto grid size-12 shrink-0 place-items-center', modActive && modOn ? 'text-brand-text' : 'text-muted-foreground')}
        aria-label={modOn && modActive ? 'AI moderation is on. Turn off' : 'Turn on AI moderation'}
        aria-pressed={modActive && modOn}
        title={modActive ? (modOn ? 'AI moderation: on (click to turn off)' : 'AI moderation: off (click to turn on)') : 'The Moderation hook is off (Settings → Hooks)'}
        disabled={modSaving}
        onclick={wamToggleModeration}
      >
        {#if modActive && modOn}<ShieldCheck class="size-5" />{:else}<Shield class="size-5" />{/if}
      </button>
    {:else if modActive && modOn}
      <span class={cn(glass, 'ml-auto grid size-12 shrink-0 place-items-center text-brand-text')} title="AI moderation is on for this chat" aria-label="AI moderation is on">
        <ShieldCheck class="size-5" />
      </span>
    {/if}
  </header>

  <div class="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto px-3 pt-[var(--wam-head)] pb-3 md:px-[6%]" bind:this={scroller} onscroll={wamOnScroll}>
    {#if !wamState.hasMore[jid] && messages.length}
      <div class="mx-auto my-2 flex max-w-sm items-start gap-2 rounded-lg bg-background/80 px-3 py-2 text-center text-xs text-warning shadow-xs">
        <Lock class="mt-0.5 size-3.5 shrink-0" />
        Messages are end-to-end encrypted between WhatsApp and this server. Staff attribution is kept internally and never sent to WhatsApp.
      </div>
    {/if}
    {#each days as day (day.key)}
      <div class="flex flex-col gap-1">
        <div class="sticky top-0 z-10 my-2 flex justify-center">
          <span class="rounded-md bg-background/90 px-3 py-1 text-xs font-medium shadow-xs backdrop-blur">{day.label}</span>
        </div>
      {#each day.items as run (run[0].m.id)}
      <div class={run.length > 1 ? cn('grid grid-cols-[repeat(2,9rem)] items-end gap-x-0.5 gap-y-1', run[0].m.from_me ? 'self-end' : 'self-start') : 'contents'}>
      {#each run as { m, i } (m.id)}
      <Message
        {m}
        tiled={run.length > 1}
        onJump={wamJumpTo}
        tail={i === messages.length - 1 || wamShowDay(i + 1) || wamNewSpeaker(i + 1)}
        spaced={!wamShowDay(i) && wamNewSpeaker(i)}
        showSender={chat.is_group && !m.from_me && (i === 0 || messages[i - 1].sender_jid !== m.sender_jid || wamShowDay(i))}
        onReply={(msg) => { editing = null; replyTo = msg; }}
        onEdit={(msg) => { replyTo = null; editing = msg; }}
        onDelete={(msg) => (pendingDelete = msg)}
        canModerate={chat.is_group}
      />
      {/each}
      </div>
      {/each}
      </div>
    {/each}
  </div>

  <ScheduledBar {jid} />
  <Composer
    chatJid={jid}
    isGroup={!!chat?.is_group}
    {replyTo}
    {editing}
    disabled={wamState.waStatus?.state !== 'connected'}
    onCancel={() => { replyTo = null; editing = null; }}
    onSubmit={wamSubmit}
    onPoll={() => (pollOpen = true)}
    onContact={() => (contactOpen = true)}
    onEvent={() => (eventOpen = true)}
  />
  <PollDialog {jid} bind:open={pollOpen} />
  <ContactShareDialog {jid} bind:open={contactOpen} />
  <EventDialog {jid} bind:open={eventOpen} />
</section>
{#if infoOpen}
  <ChatInfo {chat} {isAdmin} {modActive} {modOn} {modSaving} onToggleModeration={wamToggleModeration} onClose={() => (infoOpen = false)} />
{/if}
</div>

<AlertDialog.Root open={!!pendingDelete} onOpenChange={(o) => !o && (pendingDelete = null)}>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>Delete for everyone?</AlertDialog.Title>
      <AlertDialog.Description>
        {#if pendingDelete && !pendingDelete.from_me}
          This removes {wamSenderName(pendingDelete)}'s message for everyone in the group.
        {:else}
          This removes the message for everyone in the chat.
        {/if}
        The deletion is recorded in the audit log under your email.
      </AlertDialog.Description>
    </AlertDialog.Header>
    <AlertDialog.Footer>
      <AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
      <AlertDialog.Action variant="destructive" onclick={wamConfirmDelete}>Delete</AlertDialog.Action>
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>
