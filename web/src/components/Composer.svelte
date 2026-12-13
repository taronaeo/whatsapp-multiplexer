<script>
  import SendHorizontal from '@lucide/svelte/icons/send-horizontal';
  import Check from '@lucide/svelte/icons/check';
  import X from '@lucide/svelte/icons/x';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Reply from '@lucide/svelte/icons/reply';
  import Paperclip from '@lucide/svelte/icons/paperclip';
  import Clock from '@lucide/svelte/icons/clock';
  import FileText from '@lucide/svelte/icons/file-text';
  import ChartBar from '@lucide/svelte/icons/chart-bar';
  import Images from '@lucide/svelte/icons/images';
  import UserRound from '@lucide/svelte/icons/user-round';
  import CalendarDays from '@lucide/svelte/icons/calendar-days';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import { Label } from '$lib/components/ui/label/index.js';
  import { wamAlert, wamState } from '$lib/state.svelte.js';
  import { wamPickFromDrive } from '$lib/drive.js';
  import HardDrive from '@lucide/svelte/icons/hard-drive';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Textarea } from '$lib/components/ui/textarea/index.js';
  import { wamSenderName, wamContactFor, wamJidLabel } from '$lib/format.js';
  import { wamFetchParticipants } from '$lib/api.js';
  import Avatar from './Avatar.svelte';
  import { cn } from '$lib/utils.js';

  // disabled: WhatsApp isn't connected, so nothing can be sent right now (scheduling still works).
  let { chatJid, isGroup = false, replyTo, editing, disabled, onCancel, onSubmit, onPoll, onContact, onEvent } = $props();
  let photoInput = $state(null);

  // ---- attachment (one file per message, like a WhatsApp caption) ----
  const WAM_MAX_FILE = 16 * 1024 * 1024;
  let file = $state(null);
  let filePreview = $state('');
  let fileInput = $state(null);

  function wamPickFile(e) {
    const f = e.currentTarget.files?.[0];
    e.currentTarget.value = '';
    wamSetFile(f);
  }

  let driveBusy = $state(false);
  async function wamFromDrive() {
    driveBusy = true;
    try {
      wamSetFile(await wamPickFromDrive(wamState.config.drive, WAM_MAX_FILE));
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      driveBusy = false;
    }
  }

  function wamSetFile(f) {
    if (!f) return;
    if (f.size > WAM_MAX_FILE) return wamAlert(`${f.name} is larger than 16 MB`, 'error');
    wamClearFile();
    file = f;
    if (f.type.startsWith('image/')) filePreview = URL.createObjectURL(f);
    input?.focus();
  }

  function wamClearFile() {
    if (filePreview) URL.revokeObjectURL(filePreview);
    file = null;
    filePreview = '';
  }

  const wamSize = (n) => (n >= 1048576 ? `${(n / 1048576).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);

  // ---- schedule ----
  let scheduling = $state(false);
  let when = $state('');
  const wamLocal = (d) => new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16);

  function wamOpenSchedule() {
    const d = new Date(Date.now() + 60 * 60 * 1000);
    d.setMinutes(0, 0, 0);
    when = wamLocal(d);
    scheduling = true;
  }

  async function wamSchedule() {
    const at = new Date(when);
    if (isNaN(at) || at < new Date()) return wamAlert('Pick a time in the future', 'error');
    scheduling = false;
    await wamSubmit(at.toISOString());
  }

  // ---- @mentions (groups only) ----
  // While typing "@na", a list of group members pops up. Picking one inserts "@Name"
  // into the text; on send, each picked "@Name" becomes "@<number>", which is how
  // WhatsApp encodes a mention (the server adds the notification list).
  const participantsCache = new Map(); // chat jid -> members
  let members = $state([]);
  let mentionQuery = $state(null); // text after "@" while picking, else null
  let mentionStart = 0;
  let highlighted = $state(0);
  let picked = []; // [{ label: '@Name', token }]

  const memberName = (p) => wamContactFor(p.jid)?.name || p.name || wamJidLabel(p.jid);
  const suggestions = $derived.by(() => {
    if (mentionQuery === null) return [];
    const q = mentionQuery.toLowerCase();
    return members
      .filter((p) => !q || memberName(p).toLowerCase().includes(q) || (p.phone || '').includes(q))
      .slice(0, 8);
  });

  async function wamLoadMembers() {
    if (participantsCache.has(chatJid)) return (members = participantsCache.get(chatJid));
    try {
      const list = await wamFetchParticipants(chatJid);
      participantsCache.set(chatJid, list);
      members = list;
    } catch {
      members = [];
    }
  }

  function wamDetectMention() {
    if (!isGroup || editing || !input) return (mentionQuery = null);
    const before = text.slice(0, input.selectionStart);
    const m = before.match(/(?:^|\s)@([^\s@]{0,30})$/);
    if (!m) return (mentionQuery = null);
    mentionStart = before.length - m[1].length - 1;
    if (mentionQuery === null) {
      highlighted = 0;
      wamLoadMembers();
    }
    mentionQuery = m[1];
  }

  function wamPick(p) {
    const label = '@' + memberName(p);
    const end = mentionStart + 1 + (mentionQuery?.length || 0);
    text = text.slice(0, mentionStart) + label + ' ' + text.slice(end);
    picked = [...picked.filter((x) => x.label !== label), { label, token: p.token }];
    mentionQuery = null;
    const caret = mentionStart + label.length + 1;
    requestAnimationFrame(() => {
      input?.focus();
      input?.setSelectionRange(caret, caret);
    });
  }

  // Turn picked "@Name" labels back into "@<number>" tokens for sending.
  function wamEncodeMentions(t) {
    for (const { label, token } of [...picked].sort((a, b) => b.label.length - a.label.length)) {
      t = t.split(label).join('@' + token);
    }
    return t;
  }

  let text = $state('');
  let sending = $state(false);
  let input = $state(null);

  // Entering edit mode pre-fills the text; reply/edit both focus the input.
  $effect(() => {
    if (editing) text = editing.text;
    if (editing || replyTo) input?.focus();
  });

  const canSend = $derived(!sending && (!!text.trim() || (!!file && !editing)));

  async function wamSubmit(sendAt = '') {
    const t = text.trim();
    if (!canSend || (disabled && !sendAt)) return;
    sending = true;
    mentionQuery = null;
    if (await onSubmit(editing ? t : wamEncodeMentions(t), { file: editing ? null : file, sendAt })) {
      text = '';
      picked = [];
      wamClearFile();
    }
    sending = false;
    input?.focus();
  }

  function wamCancel() {
    if (editing) text = '';
    onCancel();
  }

  function wamKey(e) {
    if (suggestions.length) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const n = suggestions.length;
        highlighted = (highlighted + (e.key === 'ArrowDown' ? 1 : n - 1)) % n;
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        wamPick(suggestions[Math.min(highlighted, suggestions.length - 1)]);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        mentionQuery = null;
        return;
      }
    }
    // Enter sends on devices with a physical keyboard; on touch devices Enter inserts a newline.
    const touch = matchMedia('(pointer: coarse)').matches;
    if (e.key === 'Enter' && !e.shiftKey && !touch) {
      e.preventDefault();
      if (!disabled) wamSubmit();
    } else if (e.key === 'Escape' && (editing || replyTo)) {
      wamCancel();
    }
  }
</script>

<footer class="relative flex shrink-0 items-end gap-2 px-2 pt-2 pb-[max(env(safe-area-inset-bottom),0.5rem)] md:px-4 md:pb-3">
  {#if suggestions.length}
    <ul
      role="listbox"
      aria-label="Mention someone"
      class="absolute right-2 bottom-full left-2 z-20 mb-1 max-h-72 overflow-y-auto rounded-2xl bg-popover p-1 shadow-lg ring-1 ring-border md:right-auto md:left-4 md:w-80"
    >
      {#each suggestions as p, i (p.token)}
        <li role="option" aria-selected={i === highlighted}>
          <button
            type="button"
            class={cn('flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left', i === highlighted ? 'bg-muted' : 'hover:bg-muted/60')}
            onmousedown={(e) => e.preventDefault()}
            onclick={() => wamPick(p)}
            onmouseenter={() => (highlighted = i)}
          >
            <Avatar jid={p.jid} name={memberName(p)} size="sm" photo />
            <div class="min-w-0 flex-1">
              <div class="truncate text-sm font-medium">{memberName(p)}</div>
              {#if p.phone}<div class="truncate text-xs text-muted-foreground tabular-nums">+{p.phone}</div>{/if}
            </div>
            {#if p.is_admin}<span class="text-[11px] text-muted-foreground">Admin</span>{/if}
          </button>
        </li>
      {/each}
    </ul>
  {/if}
  <div class="min-w-0 flex-1 overflow-hidden rounded-3xl bg-background shadow-xs ring-1 ring-border">
    {#if replyTo || editing}
      <div class="m-1.5 mb-0 flex items-center gap-2 rounded-2xl border-l-4 border-primary bg-muted py-1.5 pr-1 pl-3">
        <span class="text-brand-text">{#if editing}<Pencil class="size-4" />{:else}<Reply class="size-4" />{/if}</span>
        <div class="min-w-0 flex-1">
          <div class="text-xs font-semibold text-brand-text">{editing ? 'Editing message' : replyTo.from_me ? 'You' : wamSenderName(replyTo)}</div>
          <div class="truncate text-xs text-muted-foreground">{(editing || replyTo).text}</div>
        </div>
        <Button variant="ghost" size="icon-sm" class="rounded-full" aria-label="Cancel" onclick={wamCancel}><X /></Button>
      </div>
    {/if}
    {#if file}
      <div class="m-1.5 mb-0 flex items-center gap-3 rounded-2xl bg-muted p-1.5 pr-1">
        {#if filePreview}
          <img src={filePreview} alt="" class="size-12 shrink-0 rounded-xl object-cover" />
        {:else}
          <span class="grid size-12 shrink-0 place-items-center rounded-xl bg-background"><FileText class="size-6 text-muted-foreground" /></span>
        {/if}
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium">{file.name}</div>
          <div class="text-xs text-muted-foreground">{wamSize(file.size)}{text.trim() ? '' : ' · add a caption below (optional)'}</div>
        </div>
        <Button variant="ghost" size="icon-sm" class="rounded-full" aria-label="Remove attachment" onclick={wamClearFile}><X /></Button>
      </div>
    {/if}
    <div class="flex items-end">
    {#if !editing}
      <DropdownMenu.Root>
        <DropdownMenu.Trigger>
          {#snippet child({ props })}
            <Button {...props} variant="ghost" size="icon-lg" class="m-1 size-10 shrink-0 rounded-full text-muted-foreground" aria-label="Attach">
              <Paperclip class="size-5" />
            </Button>
          {/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="start" side="top" class="w-48">
          <DropdownMenu.Item onSelect={() => photoInput?.click()}><Images class="text-sky-500" /> Photos & videos</DropdownMenu.Item>
          <DropdownMenu.Item onSelect={() => fileInput?.click()}><FileText class="text-violet-500" /> Document</DropdownMenu.Item>
          {#if wamState.config?.drive}
            <DropdownMenu.Item disabled={driveBusy} onSelect={wamFromDrive}><HardDrive class="text-emerald-500" /> Google Drive</DropdownMenu.Item>
          {/if}
          {#if onContact}<DropdownMenu.Item disabled={disabled} onSelect={onContact}><UserRound class="text-teal-500" /> Contact</DropdownMenu.Item>{/if}
          {#if onPoll}<DropdownMenu.Item disabled={disabled} onSelect={onPoll}><ChartBar class="text-amber-500" /> Poll</DropdownMenu.Item>{/if}
          {#if onEvent}<DropdownMenu.Item disabled={disabled} onSelect={onEvent}><CalendarDays class="text-rose-500" /> Event</DropdownMenu.Item>{/if}
        </DropdownMenu.Content>
      </DropdownMenu.Root>
      <input bind:this={fileInput} type="file" class="hidden" onchange={wamPickFile} />
      <input bind:this={photoInput} type="file" accept="image/*,video/*" class="hidden" onchange={wamPickFile} />
    {/if}
    <Textarea
      bind:ref={input}
      bind:value={text}
      rows={1}
      placeholder={disabled ? 'WhatsApp is not connected (you can still schedule)' : file ? 'Add a caption' : 'Message'}
      onkeydown={wamKey}
      oninput={wamDetectMention}
      onclick={wamDetectMention}
      onblur={() => (mentionQuery = null)}
      class={cn(
        'field-sizing-content max-h-40 min-h-11 resize-none rounded-none border-0 bg-transparent py-3 pr-4 text-base shadow-none focus-visible:ring-0 dark:bg-transparent md:text-[15px]',
        editing ? 'pl-4' : 'pl-1'
      )}
    />
    </div>
  </div>
  {#if !editing}
    <Button
      variant="ghost"
      size="icon-lg"
      class="size-11 shrink-0 rounded-full text-muted-foreground"
      aria-label="Schedule message"
      title="Schedule for later"
      disabled={!canSend}
      onclick={wamOpenSchedule}
    >
      <Clock class="size-5" />
    </Button>
  {/if}
  <Button
    size="icon-lg"
    class="size-11 shrink-0 rounded-full"
    aria-label={editing ? 'Save edit' : 'Send'}
    disabled={disabled || !canSend}
    onclick={() => wamSubmit()}
  >
    {#if editing}<Check class="size-5" />{:else}<SendHorizontal class="size-5" />{/if}
  </Button>
</footer>

<Dialog.Root bind:open={scheduling}>
  <Dialog.Content class="sm:max-w-sm">
    <Dialog.Header>
      <Dialog.Title>Schedule message</Dialog.Title>
      <Dialog.Description>It's sent from the shared number at this time, attributed to you. Anyone on the team can cancel it before then.</Dialog.Description>
    </Dialog.Header>
    <div class="grid gap-2">
      <Label for="wam-schedule-at">Send at</Label>
      <Input id="wam-schedule-at" type="datetime-local" bind:value={when} min={wamLocal(new Date())} class="h-10" />
      {#if file}<p class="text-xs text-muted-foreground">With {file.name}</p>{/if}
    </div>
    <Dialog.Footer>
      <Button variant="outline" onclick={() => (scheduling = false)}>Cancel</Button>
      <Button disabled={!when || sending} onclick={wamSchedule}><Clock /> Schedule</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
