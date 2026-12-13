<script>
  // Create a poll: question, 2–12 options, single or multiple answers.
  import Plus from '@lucide/svelte/icons/plus';
  import X from '@lucide/svelte/icons/x';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import { Label } from '$lib/components/ui/label/index.js';
  import { wamSendPoll } from '$lib/api.js';
  import { wamAlert } from '$lib/state.svelte.js';

  let { jid, open = $bindable(false) } = $props();
  let question = $state('');
  let options = $state(['', '']);
  let multiple = $state(false);
  let sending = $state(false);

  const filled = $derived(options.map((o) => o.trim()).filter(Boolean));
  const valid = $derived(!!question.trim() && filled.length >= 2 && new Set(filled.map((o) => o.toLowerCase())).size === filled.length);

  $effect(() => {
    if (open) {
      question = '';
      options = ['', ''];
      multiple = false;
    }
  });

  async function wamSend() {
    sending = true;
    try {
      await wamSendPoll(jid, question.trim(), filled, multiple);
      open = false;
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      sending = false;
    }
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>Create poll</Dialog.Title>
      <Dialog.Description>Sent from the shared number, attributed to you.</Dialog.Description>
    </Dialog.Header>
    <div class="grid gap-3">
      <div class="grid gap-1.5">
        <Label for="wam-poll-q">Question</Label>
        <Input id="wam-poll-q" maxlength={255} bind:value={question} placeholder="Ask a question" class="h-10" />
      </div>
      <div class="grid gap-1.5">
        <Label>Options</Label>
        {#each options as _, i}
          <div class="flex gap-1">
            <Input maxlength={100} bind:value={options[i]} placeholder={`Option ${i + 1}`} class="h-10" aria-label={`Option ${i + 1}`} />
            {#if options.length > 2}
              <Button variant="ghost" size="icon" aria-label={`Remove option ${i + 1}`} onclick={() => (options = options.filter((_, j) => j !== i))}><X /></Button>
            {/if}
          </div>
        {/each}
        {#if options.length < 12}
          <Button variant="ghost" size="sm" class="justify-self-start" onclick={() => (options = [...options, ''])}><Plus /> Add option</Button>
        {/if}
      </div>
      <label class="flex items-center gap-2 text-sm">
        <input type="checkbox" bind:checked={multiple} class="size-4 accent-[var(--primary)]" />
        Allow multiple answers
      </label>
    </div>
    <Dialog.Footer>
      <Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
      <Button disabled={!valid || sending} onclick={wamSend}>Send poll</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
