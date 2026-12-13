<script>
  import SendHorizontal from '@lucide/svelte/icons/send-horizontal';
  import Check from '@lucide/svelte/icons/check';
  import X from '@lucide/svelte/icons/x';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Reply from '@lucide/svelte/icons/reply';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Textarea } from '$lib/components/ui/textarea/index.js';
  import { wamSenderName, wamContactFor, wamJidLabel } from '$lib/format.js';
  import { wamFetchParticipants } from '$lib/api.js';
  import Avatar from './Avatar.svelte';
  import { cn } from '$lib/utils.js';

  let { chatJid, isGroup = false, replyTo, editing, disabled, onCancel, onSubmit } = $props();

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

  async function wamSubmit() {
    const t = text.trim();
    if (!t || sending || disabled) return;
    sending = true;
    mentionQuery = null;
    if (await onSubmit(editing ? t : wamEncodeMentions(t))) {
      text = '';
      picked = [];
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
      wamSubmit();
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
    <Textarea
      bind:ref={input}
      bind:value={text}
      rows={1}
      placeholder={disabled ? 'WhatsApp is not connected' : 'Message'}
      {disabled}
      onkeydown={wamKey}
      oninput={wamDetectMention}
      onclick={wamDetectMention}
      onblur={() => (mentionQuery = null)}
      class="field-sizing-content max-h-40 min-h-11 resize-none rounded-none border-0 bg-transparent px-4 py-3 text-base shadow-none focus-visible:ring-0 dark:bg-transparent md:text-[15px]"
    />
  </div>
  <Button
    size="icon-lg"
    class="size-11 shrink-0 rounded-full"
    aria-label={editing ? 'Save edit' : 'Send'}
    disabled={disabled || sending || !text.trim()}
    onclick={wamSubmit}
  >
    {#if editing}<Check class="size-5" />{:else}<SendHorizontal class="size-5" />{/if}
  </Button>
</footer>
