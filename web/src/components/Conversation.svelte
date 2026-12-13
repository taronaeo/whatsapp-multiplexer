<script>
  import { tick } from 'svelte';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import Lock from '@lucide/svelte/icons/lock';
  import { Button } from '$lib/components/ui/button/index.js';
  import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
  import { wamState, wamOpenChat, wamLoadOlder, wamAlert } from '$lib/state.svelte.js';
  import { wamSendText, wamEditMessage, wamDeleteMessage } from '$lib/api.js';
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

  async function wamSubmit(text) {
    try {
      if (editing) {
        await wamEditMessage(jid, editing.id, text);
        editing = null;
      } else {
        stickToBottom = true;
        await wamSendText(jid, text, replyTo?.id);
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

  function wamShowDay(i) {
    if (i === 0) return true;
    return new Date(messages[i - 1].timestamp).toDateString() !== new Date(messages[i].timestamp).toDateString();
  }
</script>

<section class="flex h-full min-h-0 flex-col">
  <header class="flex shrink-0 items-center gap-2 border-b bg-background/95 px-2 pt-[max(env(safe-area-inset-top),0.5rem)] pb-2 backdrop-blur md:px-4">
    <Button variant="ghost" size="icon-lg" class="rounded-full md:hidden" aria-label="Back" onclick={() => (wamState.activeJid = null)}>
      <ArrowLeft class="size-5" />
    </Button>
    <Avatar {jid} name={wamChatTitle(chat)} group={chat.is_group} size="md" photo />
    <div class="min-w-0 flex-1 pl-1">
      <div class="truncate font-semibold">{wamChatTitle(chat)}</div>
      <div class="truncate text-xs text-muted-foreground">{subtitle}</div>
    </div>
  </header>

  <div class="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto px-3 py-3 md:px-[6%]" bind:this={scroller} onscroll={wamOnScroll}>
    {#if !wamState.hasMore[jid] && messages.length}
      <div class="mx-auto my-2 flex max-w-sm items-start gap-2 rounded-lg bg-background/80 px-3 py-2 text-center text-xs text-warning shadow-xs">
        <Lock class="mt-0.5 size-3.5 shrink-0" />
        Messages are end-to-end encrypted between WhatsApp and this server. Staff attribution is kept internally and never sent to WhatsApp.
      </div>
    {/if}
    {#each messages as m, i (m.id)}
      {#if wamShowDay(i)}
        <div class="sticky top-0 z-10 my-2 flex justify-center">
          <span class="rounded-md bg-background/90 px-3 py-1 text-xs font-medium shadow-xs backdrop-blur">{wamDayLabel(m.timestamp)}</span>
        </div>
      {/if}
      <Message
        {m}
        showSender={chat.is_group && !m.from_me && (i === 0 || messages[i - 1].sender_jid !== m.sender_jid || wamShowDay(i))}
        onReply={(msg) => { editing = null; replyTo = msg; }}
        onEdit={(msg) => { replyTo = null; editing = msg; }}
        onDelete={(msg) => (pendingDelete = msg)}
        canModerate={chat.is_group}
      />
    {/each}
  </div>

  <Composer
    {replyTo}
    {editing}
    disabled={wamState.waStatus?.state !== 'connected'}
    onCancel={() => { replyTo = null; editing = null; }}
    onSubmit={wamSubmit}
  />
</section>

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
