<script>
  // An audio message, like WhatsApp's: the sender's photo, play, the waveform
  // with a seek dot, and the length underneath.
  import Play from '@lucide/svelte/icons/play';
  import Pause from '@lucide/svelte/icons/pause';
  import Mic from '@lucide/svelte/icons/mic';
  import { wamState, wamAlert } from '$lib/state.svelte.js';
  import { wamSenderName } from '$lib/format.js';
  import Avatar from './Avatar.svelte';

  let { m, url } = $props();

  let audio;
  let paused = $state(true);
  let current = $state(0);
  let loaded = $state(0); // length as the browser reads it
  const total = $derived(m.audio?.seconds || (Number.isFinite(loaded) ? loaded : 0) || 0);
  const progress = $derived(total ? Math.min(1, current / total) : 0);

  // WhatsApp sends 64 loudness samples; files without any get an even line.
  const BARS = 36;
  const bars = $derived.by(() => {
    const w = m.audio?.waveform;
    return Array.from({ length: BARS }, (_, i) => (w?.length ? w[Math.floor((i * w.length) / BARS)] : 15));
  });

  const photo = $derived(
    !m.from_me
      ? ''
      : wamState.waProfile?.picture_id
        ? `/api/wa/profile/photo?v=${encodeURIComponent(wamState.waProfile.picture_id)}`
        : ''
  );
  const clock = (s) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`;

  // A seek made before the audio has loaded is applied once it has.
  let pending = null;
  function wamSeek(seconds) {
    current = seconds;
    if (audio.readyState) {
      audio.currentTime = seconds;
    } else {
      pending = seconds;
      audio.preload = 'metadata';
      audio.load();
    }
  }
  function wamLoaded() {
    if (pending === null) return;
    audio.currentTime = pending;
    current = pending;
    pending = null;
  }

  async function wamToggle() {
    if (!paused) return audio.pause();
    // One at a time.
    for (const other of document.querySelectorAll('audio')) if (other !== audio) other.pause();
    try {
      await audio.play();
    } catch {
      wamAlert("This audio can't be played", 'error');
    }
  }
</script>

<!-- The negative bottom margin puts the length on the same line as the sent time. -->
<div class="mt-1 -mb-[19px] flex w-72 max-w-full items-start gap-2.5">
  <audio bind:this={audio} bind:paused bind:duration={loaded} src={url} preload={m.audio?.seconds ? 'none' : 'metadata'} onloadedmetadata={wamLoaded}
    ontimeupdate={() => pending === null && (current = audio.currentTime)}
    onended={() => wamSeek(0)}
  ></audio>
  <span class="relative shrink-0">
    {#if m.from_me}
      <Avatar jid={wamState.waProfile?.jid || m.sender_jid} name={wamState.waProfile?.name || 'You'} />
      {#if photo}<img src={photo} alt="" class="absolute inset-0 size-full rounded-full object-cover" />{/if}
    {:else}
      <Avatar jid={m.sender_jid || m.chat_jid} name={wamSenderName(m)} photo />
    {/if}
    {#if m.audio?.voice}<Mic class="absolute -right-1.5 -bottom-0.5 size-5 text-tick-read drop-shadow" strokeWidth={2.5} />{/if}
  </span>
  <button type="button" class="grid h-12 w-7 shrink-0 place-items-center text-muted-foreground hover:text-foreground" aria-label={paused ? 'Play' : 'Pause'} onclick={wamToggle}>
    {#if paused}<Play class="size-6" fill="currentColor" />{:else}<Pause class="size-6" fill="currentColor" />{/if}
  </button>
  <span class="min-w-0 flex-1">
    <span class="relative flex h-12 items-center">
      <span class="flex h-6 w-full items-center justify-between" aria-hidden="true">
        {#each bars as v, i (i)}
          <span class="w-0.5 rounded-full {i / BARS < progress ? 'bg-foreground' : 'bg-foreground/35'}" style="height:{Math.max(12, Math.min(100, v))}%"></span>
        {/each}
      </span>
      <span class="pointer-events-none absolute top-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-white shadow" style="left:{progress * 100}%"></span>
      <input
        type="range"
        class="absolute inset-0 size-full cursor-pointer opacity-0"
        aria-label="Seek"
        min="0"
        max={total || 1}
        step="0.1"
        value={current}
        disabled={!total}
        oninput={(e) => wamSeek(+e.currentTarget.value)}
      />
    </span>
    <span class="block h-[11px] text-[11px] leading-none text-muted-foreground tabular-nums">{clock(current || total)}</span>
  </span>
</div>
