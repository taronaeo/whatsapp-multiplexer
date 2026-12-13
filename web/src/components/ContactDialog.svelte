<script>
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import { Label } from '$lib/components/ui/label/index.js';
  import { Textarea } from '$lib/components/ui/textarea/index.js';
  import { wamSaveContact } from '$lib/api.js';
  import { wamAlert } from '$lib/state.svelte.js';

  // contact: null to add, or the contact being edited.
  // prefill: values for a new contact (e.g. saving one from the phone).
  let { open = $bindable(false), contact = null, prefill = null } = $props();

  let form = $state({ phone: '', name: '', notes: '' });
  let error = $state('');
  let saving = $state(false);

  $effect(() => {
    if (open) {
      form = contact
        ? { phone: '+' + contact.phone, name: contact.name, notes: contact.notes || '' }
        : prefill
          ? { phone: '+' + prefill.phone, name: prefill.name, notes: '' }
          : { phone: '', name: '', notes: '' };
      error = '';
    }
  });

  async function wamSubmit(e) {
    e.preventDefault();
    saving = true;
    error = '';
    try {
      const saved = await wamSaveContact(form);
      wamAlert(`${contact ? 'Updated' : 'Added'} ${saved.name}`);
      open = false;
    } catch (err) {
      error = err.message;
    } finally {
      saving = false;
    }
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>{contact ? 'Edit contact' : 'Add contact'}</Dialog.Title>
      <Dialog.Description>Staff see this name instead of the WhatsApp profile name. Notes show next to the phone number.</Dialog.Description>
    </Dialog.Header>
    <form class="grid gap-4" onsubmit={wamSubmit}>
      <div class="grid gap-1.5">
        <Label for="wam-c-phone">Phone, with country code</Label>
        <Input id="wam-c-phone" inputmode="tel" autocomplete="off" placeholder="+65 9123 4567" bind:value={form.phone} disabled={!!contact} required class="h-10 text-base md:text-sm" />
      </div>
      <div class="grid gap-1.5">
        <Label for="wam-c-name">Name</Label>
        <Input id="wam-c-name" autocomplete="off" bind:value={form.name} required maxlength={100} class="h-10 text-base md:text-sm" />
      </div>
      <div class="grid gap-1.5">
        <Label for="wam-c-notes">Notes <span class="font-normal text-muted-foreground">(optional)</span></Label>
        <Textarea id="wam-c-notes" bind:value={form.notes} maxlength={1000} class="min-h-20 text-base md:text-sm" />
      </div>
      {#if error}<p class="text-sm text-destructive">{error}</p>{/if}
      <Dialog.Footer>
        <Dialog.Close>
          {#snippet child({ props })}<Button {...props} variant="outline" size="lg">Cancel</Button>{/snippet}
        </Dialog.Close>
        <Button type="submit" size="lg" disabled={saving}>{saving ? 'Saving…' : 'Save'}</Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
