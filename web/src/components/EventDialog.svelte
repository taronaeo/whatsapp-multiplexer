<script>
  // Create a WhatsApp event: name, description, start (and optional end), location, call link.
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import { Label } from '$lib/components/ui/label/index.js';
  import { Textarea } from '$lib/components/ui/textarea/index.js';
  import { wamSendEvent } from '$lib/api.js';
  import { wamAlert } from '$lib/state.svelte.js';

  let { jid, open = $bindable(false) } = $props();
  let name = $state('');
  let description = $state('');
  let start = $state('');
  let end = $state('');
  let location = $state('');
  let joinLink = $state('');
  let sending = $state(false);

  const wamLocal = (d) => new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  $effect(() => {
    if (open) {
      const d = new Date(Date.now() + 3600000);
      d.setMinutes(0, 0, 0);
      name = description = end = location = joinLink = '';
      start = wamLocal(d);
    }
  });

  const valid = $derived(!!name.trim() && !!start && (!end || new Date(end) > new Date(start)));

  async function wamCreate() {
    sending = true;
    try {
      await wamSendEvent(jid, {
        name: name.trim(),
        description: description.trim(),
        location: location.trim(),
        join_link: joinLink.trim(),
        start: new Date(start).toISOString(),
        end: end ? new Date(end).toISOString() : null,
      });
      open = false;
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      sending = false;
    }
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90vh] overflow-y-auto sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>Create event</Dialog.Title>
      <Dialog.Description>Sent from the shared number, attributed to you.</Dialog.Description>
    </Dialog.Header>
    <div class="grid gap-3">
      <div class="grid gap-1.5">
        <Label for="wam-ev-name">Event name</Label>
        <Input id="wam-ev-name" maxlength={100} bind:value={name} class="h-10" />
      </div>
      <div class="grid gap-1.5">
        <Label for="wam-ev-desc">Description (optional)</Label>
        <Textarea id="wam-ev-desc" maxlength={2048} bind:value={description} rows={3} />
      </div>
      <div class="grid grid-cols-2 gap-2">
        <div class="grid gap-1.5">
          <Label for="wam-ev-start">Starts</Label>
          <Input id="wam-ev-start" type="datetime-local" bind:value={start} class="h-10" />
        </div>
        <div class="grid gap-1.5">
          <Label for="wam-ev-end">Ends (optional)</Label>
          <Input id="wam-ev-end" type="datetime-local" bind:value={end} min={start} class="h-10" />
        </div>
      </div>
      <div class="grid gap-1.5">
        <Label for="wam-ev-loc">Location (optional)</Label>
        <Input id="wam-ev-loc" bind:value={location} class="h-10" />
      </div>
      <div class="grid gap-1.5">
        <Label for="wam-ev-link">Call link (optional)</Label>
        <Input id="wam-ev-link" type="url" bind:value={joinLink} placeholder="https://" class="h-10" />
      </div>
    </div>
    <Dialog.Footer>
      <Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
      <Button disabled={!valid || sending} onclick={wamCreate}>Create event</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
