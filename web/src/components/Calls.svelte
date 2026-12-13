<script>
  // Call log: incoming calls the shared number received (declined automatically).
  // Tapping one opens the chat so staff can follow up.
  import PhoneMissed from '@lucide/svelte/icons/phone-missed';
  import Video from '@lucide/svelte/icons/video';
  import Avatar from './Avatar.svelte';
  import { wamFetchCalls } from '$lib/api.js';
  import { wamState, wamMessageContact, wamAlert } from '$lib/state.svelte.js';
  import { wamChatTitle, wamListTime, wamTime } from '$lib/format.js';

  let calls = $state([]);
  let loading = $state(true);

  $effect(() => {
    wamState.callsVersion;
    wamFetchCalls()
      .then((c) => (calls = c))
      .catch((e) => wamAlert(e.message, 'error'))
      .finally(() => (loading = false));
  });

  function wamTitle(c) {
    const chat = wamState.chats.find((x) => x.jid === c.chat_jid);
    return chat ? wamChatTitle(chat) : c.sender_name || '+' + c.chat_jid.split('@')[0];
  }
</script>

<div class="flex h-full flex-col">
  <header class="px-4 pt-[max(env(safe-area-inset-top),0.75rem)] pb-2">
    <h1 class="text-2xl font-semibold tracking-tight">Calls</h1>
    <p class="text-sm text-muted-foreground">Incoming calls are declined automatically. Call back from your phone.</p>
  </header>
  <ul class="min-h-0 flex-1 overflow-y-auto pb-tabbar md:pb-4">
    {#each calls as c (c.chat_jid + c.id)}
      {@const video = c.text.includes('video')}
      <li>
        <button type="button" class="flex w-full items-center gap-3 px-4 py-2.5 text-left hover:bg-muted" onclick={() => wamMessageContact(c.chat_jid)}>
          <Avatar jid={c.chat_jid} name={wamTitle(c)} group={c.is_group} photo />
          <span class="min-w-0 flex-1">
            <span class="block truncate font-medium text-destructive">{wamTitle(c)}</span>
            <span class="flex items-center gap-1 text-sm text-muted-foreground">
              {#if video}<Video class="size-3.5" />{:else}<PhoneMissed class="size-3.5" />{/if}
              Missed {video ? 'video' : 'voice'} call
            </span>
          </span>
          <span class="text-xs text-muted-foreground">{wamListTime(c.timestamp) === wamTime(c.timestamp) ? wamTime(c.timestamp) : wamListTime(c.timestamp)}</span>
        </button>
      </li>
    {:else}
      {#if !loading}<li class="px-4 py-16 text-center text-sm text-muted-foreground">No calls yet.</li>{/if}
    {/each}
  </ul>
</div>
