<script>
  import { onMount } from 'svelte';
  import { ModeWatcher } from 'mode-watcher';
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import Lock from '@lucide/svelte/icons/lock';
  import { Toaster } from '$lib/components/ui/sonner/index.js';
  import * as Tooltip from '$lib/components/ui/tooltip/index.js';
  import { wamPushResume } from '$lib/push.js';
  import { wamState, wamOpenChat, wamLoadChats, wamLoadContacts, wamLoadProfile, wamMarkActiveRead } from '$lib/state.svelte.js';
  import { wamFetchMe, wamFetchPublicConfig, wamFetchWAStatus } from '$lib/api.js';
  import { wamConnectSocket } from '$lib/socket.js';
  import { cn } from '$lib/utils.js';
  import Login from './components/Login.svelte';
  import NavRail from './components/NavRail.svelte';
  import Watermark from './components/Watermark.svelte';
  import ChatList from './components/ChatList.svelte';
  import Conversation from './components/Conversation.svelte';
  import AuditLog from './components/AuditLog.svelte';
  import Settings from './components/Settings.svelte';
  import Contacts from './components/Contacts.svelte';
  import Calls from './components/Calls.svelte';

  let loading = $state(true);

  const inChat = $derived(wamState.view === 'chats' && !!wamState.activeJid);

  onMount(async () => {
    wamState.config = await wamFetchPublicConfig().catch(() => ({ org_name: 'WhatsApp Multiplexer' }));
    document.title = wamState.config.org_name;
    try {
      wamState.me = await wamFetchMe();
    } catch {
      wamState.me = null;
    }
    if (wamState.me) {
      await Promise.all([
        wamLoadChats(),
        wamLoadContacts().catch(() => {}),
        wamLoadProfile().catch(() => {}),
        wamFetchWAStatus().then((s) => (wamState.waStatus = s)),
      ]);
      wamConnectSocket();
      wamPushResume().catch(() => {});
      // Tapping a notification opens its chat, whether or not the app was running.
      const wamShowChat = (jid) => {
        if (!jid) return;
        wamState.view = 'chats';
        wamOpenChat(jid).catch(() => {});
      };
      navigator.serviceWorker?.addEventListener('message', (e) => e.data?.type === 'wam-open-chat' && wamShowChat(e.data.chat));
      const fromNotification = new URLSearchParams(location.search).get('chat');
      if (fromNotification) {
        history.replaceState(null, '', location.pathname);
        wamShowChat(fromNotification);
      }
      if (wamState.me.is_admin && wamState.waStatus?.state === 'unpaired') {
        wamState.view = 'settings';
      }
    }
    loading = false;
  });
</script>

<svelte:window onfocus={wamMarkActiveRead} />
<ModeWatcher />
<Toaster position="bottom-center" offset={{ bottom: 88 }} mobileOffset={{ bottom: 88 }} />

<Tooltip.Provider delayDuration={300}>
  {#if loading}
    <div class="grid h-dvh place-items-center">
      <div class="size-8 animate-spin rounded-full border-3 border-muted border-t-primary"></div>
    </div>
  {:else if !wamState.me}
    <Login />
  {:else}
    <!-- Mobile first: one screen at a time with a bottom bar; md adds the rail and splits list/chat. -->
    <div class="flex h-dvh flex-col bg-background md:flex-row">
      <NavRail variant="rail" class="hidden md:flex" />

      <div class="relative flex min-h-0 flex-1">
        {#if wamState.view === 'audit' && wamState.me.is_admin}
          <main class="min-w-0 flex-1"><AuditLog /></main>
        {:else if wamState.view === 'settings'}
          <main class="min-w-0 flex-1"><Settings /></main>
        {:else if wamState.view === 'calls'}
          <main class="min-w-0 flex-1"><Calls /></main>
        {:else if wamState.view === 'contacts'}
          <main class="min-w-0 flex-1"><Contacts /></main>
        {:else}
          <ChatList class={cn('w-full md:w-80 md:border-r lg:w-96', inChat ? 'hidden md:flex' : 'flex')} />
          <main class={cn('min-w-0 flex-1 flex-col bg-chat', inChat ? 'flex' : 'hidden md:flex')}>
            {#if wamState.activeJid}
              {#key wamState.activeJid}
                <Conversation jid={wamState.activeJid} />
              {/key}
            {:else}
              <div class="m-auto max-w-md p-8 text-center">
                <div class="mx-auto mb-5 grid size-20 place-items-center rounded-full bg-brand-soft text-brand-text">
                  <MessageCircle class="size-9" />
                </div>
                <h1 class="text-2xl font-medium tracking-tight">{wamState.config.org_name}</h1>
                <p class="mt-2 text-muted-foreground">Select a chat to start messaging from the shared WhatsApp account.</p>
                <p class="mt-8 flex items-start justify-center gap-2 text-left text-xs text-muted-foreground">
                  <Lock class="mt-0.5 size-3.5 shrink-0" />
                  Your email is recorded with every message you send, for internal records only. It is never sent to WhatsApp.
                </p>
              </div>
            {/if}
          </main>
          <!-- Chat list and open chats only. -->
          <Watermark email={wamState.me.email} />
        {/if}
      </div>

      {#if !inChat}
        <NavRail variant="bottom" class="md:hidden" />
      {/if}
    </div>
  {/if}
</Tooltip.Provider>
