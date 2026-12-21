<script>
  // Name a broadcast list and save it. Who is on it is ticked on the Contacts page.
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import { wamAlert, wamLoadLists } from '$lib/state.svelte.js';
  import { wamSaveList } from '$lib/api.js';

  let { open = $bindable(false), list = null, members = [], onSaved } = $props();

  let name = $state('');
  let busy = $state(false);

  $effect(() => {
    if (open) name = list?.name || '';
  });

  async function wamSave(e) {
    e.preventDefault();
    busy = true;
    try {
      await wamSaveList({ id: list?.id, name, members });
      await wamLoadLists();
      wamAlert(`Saved ${name}`);
      open = false;
      onSaved?.();
    } catch (err) {
      wamAlert(err.message, 'error');
    } finally {
      busy = false;
    }
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{list ? 'Save broadcast list' : 'New broadcast list'}</Dialog.Title>
      <Dialog.Description>{members.length} {members.length === 1 ? 'contact' : 'contacts'}. Each gets messages privately.</Dialog.Description>
    </Dialog.Header>
    <form class="grid gap-3" onsubmit={wamSave}>
      <Input placeholder="List name" aria-label="List name" maxlength={100} bind:value={name} />
      <Button type="submit" disabled={busy || !name.trim() || !members.length}>Save</Button>
    </form>
  </Dialog.Content>
</Dialog.Root>
