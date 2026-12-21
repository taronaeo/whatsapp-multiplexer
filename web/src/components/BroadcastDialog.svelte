<script>
  // Write one message and send it privately to everyone on a list.
  import { tick } from 'svelte';
  import { Button } from '$lib/components/ui/button/index.js';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { wamState, wamAlert } from '$lib/state.svelte.js';
  import { wamJidLabel } from '$lib/format.js';
  import * as AvatarUI from '$lib/components/ui/avatar/index.js';
  import Avatar from './Avatar.svelte';
  import { wamSendList } from '$lib/api.js';

  let { list = $bindable(null) } = $props();

  let text = $state('');
  let busy = $state(false);
  let box; // the message textarea; it remembers where the cursor was
  // Filled in for each person by the server.
  const PLACEHOLDERS = ['%FULL_NAME%', '%FIRST_NAME%', '%PHONE%'];
  async function wamInsert(token) {
    const at = box.selectionStart;
    text = text.slice(0, at) + token + text.slice(box.selectionEnd);
    await tick();
    box.focus();
    box.setSelectionRange(at + token.length, at + token.length);
  }
  const count = $derived(list?.members.length || 0);
  const people = $derived(`${count} ${count === 1 ? 'person' : 'people'}`);

  // Overlapping pictures, as many as fit the row; the last spot becomes "+N".
  const SIZE = 40;
  const STEP = 32; // the group overlaps by 8px
  let width = $state(0);
  const fit = $derived(width ? Math.max(2, Math.floor((width - SIZE) / STEP) + 1) : 0);
  const shown = $derived((list?.members || []).slice(0, count > fit ? Math.max(0, fit - 1) : count));
  const rest = $derived(count - shown.length);
  const nameOf = (jid) => wamState.contactsByJid[jid]?.name || wamState.phoneContacts.find((c) => c.jid === jid)?.name || wamJidLabel(jid);

  async function wamSend(e) {
    e.preventDefault();
    busy = true;
    try {
      await wamSendList(list.id, text);
      wamAlert(`Sending to ${people}`);
      text = '';
      list = null;
    } catch (err) {
      wamAlert(err.message, 'error');
    } finally {
      busy = false;
    }
  }
</script>

<Dialog.Root open={!!list} onOpenChange={(o) => !o && (list = null)}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>Message {list?.name}</Dialog.Title>
      <Dialog.Description>Sent privately to {people}, a few seconds apart.</Dialog.Description>
    </Dialog.Header>
    <!-- shadcn-svelte's avatar group, greyscale as in its example. -->
    <div class="min-w-0" bind:clientWidth={width}>
      <AvatarUI.Group class="*:data-[slot=avatar]:ring-popover *:data-[slot=avatar]:grayscale" role="img" aria-label="Recipients: {people}">
        {#each shown as jid (jid)}
          <Avatar {jid} name={nameOf(jid)} size="md" photo class="bg-popover" />
        {/each}
        {#if fit && rest}
          <AvatarUI.GroupCount class="size-10 tabular-nums ring-popover">+{rest}</AvatarUI.GroupCount>
        {/if}
      </AvatarUI.Group>
    </div>
    <form class="grid gap-3" onsubmit={wamSend}>
      <textarea
        class="min-h-28 w-full rounded-lg border border-input bg-transparent px-3 py-2 text-base outline-none focus-visible:border-ring md:text-sm"
        placeholder="Type a message"
        aria-label="Message"
        bind:this={box}
        bind:value={text}
      ></textarea>
      <div class="flex flex-wrap gap-1.5" role="group" aria-label="Insert a placeholder">
        {#each PLACEHOLDERS as token (token)}
          <button type="button" class="rounded-full bg-muted px-3 py-1 font-mono text-xs text-muted-foreground hover:bg-muted/70 hover:text-foreground" onclick={() => wamInsert(token)}>{token}</button>
        {/each}
      </div>
      <Button type="submit" disabled={busy || !text.trim()}>Send to {people}</Button>
    </form>
  </Dialog.Content>
</Dialog.Root>
