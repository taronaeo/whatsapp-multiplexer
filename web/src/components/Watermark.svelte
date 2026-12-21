<script>
  // A faint diagonal watermark over the chat list and open chats: who is signed in and the
  // current date and time, so any screenshot or photo of the screen shows who
  // took it and when. It never blocks taps or text selection.
  let { email } = $props();

  let now = $state(new Date());
  $effect(() => {
    const t = setInterval(() => (now = new Date()), 1000);
    return () => clearInterval(t);
  });

  const date = $derived(now.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }));
  const time = $derived(now.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit', second: '2-digit' }));
  const label = $derived(`${email} • ${date} • ${time}`);

  // Enough rows and repeats to cover any screen once rotated.
  const rows = Array.from({ length: 36 }, (_, i) => i);
  const cols = Array.from({ length: 6 }, (_, i) => i);
</script>

<div class="pointer-events-none absolute inset-0 z-[60] overflow-hidden select-none print:block" aria-hidden="true">
  <div class="absolute top-1/2 left-1/2 flex w-[300vmax] -translate-x-1/2 -translate-y-1/2 -rotate-45 flex-col gap-24">
    {#each rows as r (r)}
      <div class={['flex gap-24 whitespace-nowrap', r % 2 && 'pl-48']}>
        {#each cols as c (c)}
          <span class="text-base font-medium tracking-wide text-foreground/[0.07] tabular-nums">{label}</span>
        {/each}
      </div>
    {/each}
  </div>
</div>
