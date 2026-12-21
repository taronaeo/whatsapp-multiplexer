<script>
  import FileUp from '@lucide/svelte/icons/file-up';
  import FileText from '@lucide/svelte/icons/file-text';
  import Download from '@lucide/svelte/icons/download';
  import CircleAlert from '@lucide/svelte/icons/circle-alert';
  import * as Dialog from '$lib/components/ui/dialog/index.js';
  import * as Alert from '$lib/components/ui/alert/index.js';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Badge } from '$lib/components/ui/badge/index.js';
  import { wamImportContacts } from '$lib/api.js';
  import { wamAlert } from '$lib/state.svelte.js';
  import { WAM_CONTACTS_TEMPLATE } from '$lib/format.js';

  let { open = $bindable(false) } = $props();

  let fileName = $state('');
  let csv = $state('');
  let preview = $state(null); // dry-run result
  let error = $state('');
  let busy = $state(false);
  let dragging = $state(false);
  let fileInput = $state();

  const templateHref = 'data:text/csv;charset=utf-8,' + encodeURIComponent(WAM_CONTACTS_TEMPLATE);

  $effect(() => {
    if (!open) {
      fileName = csv = error = '';
      preview = null;
    }
  });

  async function wamReadFile(file) {
    if (!file) return;
    if (file.size > 5 * 1024 * 1024) {
      error = 'The file is larger than 5 MB.';
      return;
    }
    fileName = file.name;
    csv = await file.text();
    await wamPreview();
  }

  // Dry run: the server parses and counts without writing anything.
  async function wamPreview() {
    if (!csv) return;
    busy = true;
    error = '';
    preview = null;
    try {
      preview = await wamImportContacts(csv, { dryRun: true });
    } catch (e) {
      error = e.message;
    } finally {
      busy = false;
    }
  }

  async function wamImport() {
    busy = true;
    try {
      const res = await wamImportContacts(csv);
      wamAlert(`Imported contacts: ${res.created} added, ${res.updated} updated${res.skipped.length ? `, ${res.skipped.length} skipped` : ''}.`);
      open = false;
    } catch (e) {
      error = e.message;
    } finally {
      busy = false;
    }
  }

  function wamDrop(e) {
    e.preventDefault();
    dragging = false;
    wamReadFile(e.dataTransfer?.files?.[0]);
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
    <Dialog.Header>
      <Dialog.Title>Import contacts</Dialog.Title>
      <Dialog.Description>
        Upload a CSV with a header row and the columns <strong>name</strong>, <strong>phone</strong> (with country code, like +65 9123 4567)
        and optionally <strong>list</strong> (the name of a broadcast list; separate several with ;) and <strong>notes</strong>.
        Existing contacts with the same phone are updated.
      </Dialog.Description>
    </Dialog.Header>

    <div class="grid gap-4">
      <button
        type="button"
        class="flex flex-col items-center gap-2 rounded-xl border-2 border-dashed px-4 py-6 text-center transition-colors hover:bg-muted/50 data-[drag=true]:border-primary data-[drag=true]:bg-brand-soft"
        data-drag={dragging}
        onclick={() => fileInput.click()}
        ondragover={(e) => { e.preventDefault(); dragging = true; }}
        ondragleave={() => (dragging = false)}
        ondrop={wamDrop}
      >
        {#if fileName}
          <FileText class="size-8 text-brand-text" />
          <span class="text-sm font-medium break-all">{fileName}</span>
          <span class="text-xs text-muted-foreground">Tap to choose a different file</span>
        {:else}
          <FileUp class="size-8 text-muted-foreground" />
          <span class="text-sm font-medium">Choose a CSV file</span>
          <span class="text-xs text-muted-foreground">or drop it here · up to 5 MB</span>
        {/if}
      </button>
      <input bind:this={fileInput} type="file" accept=".csv,text/csv" class="hidden" onchange={(e) => wamReadFile(e.currentTarget.files?.[0])} />

      <Button variant="link" size="sm" class="justify-self-start px-0" href={templateHref} download="contacts-template.csv"><Download /> Download template</Button>

      {#if error}
        <Alert.Root variant="destructive">
          <CircleAlert />
          <Alert.Description>{error}</Alert.Description>
        </Alert.Root>
      {/if}

      {#if busy && !preview}
        <p class="text-sm text-muted-foreground">Checking file…</p>
      {/if}

      {#if preview}
        <div class="grid gap-3 rounded-xl border p-3">
          <div class="flex flex-wrap gap-2">
            <Badge>{preview.created} new</Badge>
            <Badge variant="secondary">{preview.updated} updated</Badge>
            {#if preview.skipped.length}<Badge variant="destructive">{preview.skipped.length} skipped</Badge>{/if}
            {#if preview.list_added}<Badge variant="secondary">{preview.list_added} added to lists</Badge>{/if}
          </div>
          {#if preview.list_missing?.length}
            <p class="text-xs text-warning">No broadcast list called {preview.list_missing.join(', ')}. Those contacts are imported without it; create the list first and import again to add them.</p>
          {/if}
          {#if preview.list_full?.length}
            <p class="text-xs text-warning">{preview.list_full.join(', ')} is full (256 people), so some contacts are not added.</p>
          {/if}
          {#if preview.preview?.length}
            <ul class="divide-y text-sm">
              {#each preview.preview as c (c.jid)}
                <li class="flex justify-between gap-3 py-1.5">
                  <span class="truncate">{c.name}</span>
                  <span class="shrink-0 text-muted-foreground tabular-nums">+{c.phone}</span>
                </li>
              {/each}
            </ul>
          {/if}
          {#if preview.skipped.length}
            <div class="grid gap-1">
              <p class="text-xs font-medium text-muted-foreground">Rows that will be skipped</p>
              <ul class="max-h-36 space-y-1 overflow-y-auto text-xs">
                {#each preview.skipped as s (s.line)}
                  <li><span class="font-medium">Line {s.line}:</span> <span class="text-muted-foreground">{s.reason}</span></li>
                {/each}
              </ul>
            </div>
          {/if}
        </div>
      {/if}
    </div>

    <Dialog.Footer>
      <Dialog.Close>
        {#snippet child({ props })}<Button {...props} variant="outline" size="lg">Cancel</Button>{/snippet}
      </Dialog.Close>
      <Button size="lg" disabled={busy || !preview || preview.created + preview.updated === 0} onclick={wamImport}>
        Import {preview ? preview.created + preview.updated : ''} contacts
      </Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
