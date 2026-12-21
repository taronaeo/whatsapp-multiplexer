<script>
  import Sparkles from '@lucide/svelte/icons/sparkles';
  // A shared file, like WhatsApp: first-page preview (when the sender's app
  // made one), then the file name with pages, size and type. Tapping downloads.
  import PdfViewer from './PdfViewer.svelte';
  let { m, url = '' } = $props();
  let viewing = $state(false);

  const doc = $derived(m.document || {});
  const name = $derived(doc.name || m.text || 'Document');
  const ext = $derived(/\.([a-z0-9]{1,5})$/i.exec(name)?.[1].toLowerCase() || doc.mime?.split('/')[1]?.slice(0, 5) || '');
  const size = (n) => (n >= 1048576 ? `${(n / 1048576).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);
  const details = $derived(
    [doc.pages && `${doc.pages} page${doc.pages > 1 ? 's' : ''}`, doc.size && size(doc.size), ext, !url && 'unavailable'].filter(Boolean).join(' • ')
  );
  const colors = { pdf: 'bg-red-600', doc: 'bg-blue-600', docx: 'bg-blue-600', xls: 'bg-green-600', xlsx: 'bg-green-600', csv: 'bg-green-600', ppt: 'bg-orange-600', pptx: 'bg-orange-600' };
</script>

<!-- A PDF opens in the viewer; other files download. -->
<svelte:element
  this={!url ? 'div' : ext === 'pdf' ? 'button' : 'a'}
  type={url && ext === 'pdf' ? 'button' : undefined}
  href={url && ext !== 'pdf' ? `${url}?download=1` : undefined}
  download={url && ext !== 'pdf' ? name : undefined}
  onclick={url && ext === 'pdf' ? () => (viewing = true) : undefined}
  class="-mx-[9px] mt-0.5 block text-left w-[294px] max-w-[calc(100%+18px)] overflow-hidden rounded-[15px] first:-mt-[3px] bg-foreground/5 no-underline {url ? 'hover:bg-foreground/10' : ''}"
>
  {#if doc.thumb}
    <img src={doc.thumb} alt="" class="h-24 w-full bg-white object-cover object-top" />
  {/if}
  <span class="flex items-center gap-3 px-3 py-2.5">
    <span class="grid size-10 shrink-0 place-items-center rounded-lg text-[9px] font-bold text-white uppercase {colors[ext] || 'bg-neutral-500'}">{ext.slice(0, 4) || 'file'}</span>
    <span class="min-w-0 flex-1">
      <span class="line-clamp-2 text-sm wrap-anywhere">{name}</span>
      <span class="block text-xs text-muted-foreground">{details}</span>
    </span>
  </span>
  {#if m.summary}
    <span class="block border-t border-foreground/10 px-3 py-2 text-xs leading-snug">
      <span class="mb-0.5 flex items-center gap-1 text-[11px] text-muted-foreground"><Sparkles class="size-3" />AI summary</span>
      {m.summary}
    </span>
  {/if}
</svelte:element>

{#if url && ext === 'pdf'}
  <PdfViewer bind:open={viewing} {url} {name} />
{/if}
