<script>
  // A shared location, like WhatsApp: map preview (WhatsApp's own thumbnail), name and address.
  // Tapping opens it in Google Maps.
  import MapPin from '@lucide/svelte/icons/map-pin';
  let { loc } = $props();
  const href = $derived(`https://www.google.com/maps/search/?api=1&query=${loc.lat},${loc.lng}`);
</script>

<a {href} target="_blank" rel="noopener noreferrer" class="-mx-1.5 mt-0.5 mb-1 block w-64 max-w-[calc(100%+0.75rem)] overflow-hidden rounded-xl bg-foreground/5 no-underline hover:bg-foreground/10">
  <div class="relative grid h-36 place-items-center bg-foreground/10">
    {#if loc.thumb}
      <img src={loc.thumb} alt="Map" class="absolute inset-0 size-full object-cover" />
    {/if}
    <MapPin class="relative size-8 fill-destructive text-background drop-shadow" />
  </div>
  <div class="px-3 py-2">
    {#if loc.live}<div class="text-xs font-medium text-brand-text">Live location</div>{/if}
    <div class="truncate text-sm font-medium">{loc.name || (loc.live ? 'Shared live location' : 'Location')}</div>
    <div class="truncate text-xs text-muted-foreground">{loc.address || `${loc.lat.toFixed(5)}, ${loc.lng.toFixed(5)}`}</div>
  </div>
</a>
