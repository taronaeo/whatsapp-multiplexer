<script>
  // Settings → Hooks (admins only): every hook compiled into the server, with an on/off switch.
  import { onMount, untrack } from 'svelte';
  import Webhook from '@lucide/svelte/icons/webhook';
  import CircleAlert from '@lucide/svelte/icons/circle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import { wamState, wamAlert } from '$lib/state.svelte.js';
  import { wamFetchHooks, wamSwitchHook } from '$lib/api.js';
  import { cn } from '$lib/utils.js';

  let list = $state(null);
  let busy = $state(''); // name of the hook being switched

  async function wamLoad() {
    try {
      list = await wamFetchHooks();
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  }

  onMount(wamLoad);

  // Another admin switched a hook (or this one did): refresh.
  $effect(() => {
    if (wamState.hooksVersion && !untrack(() => busy)) untrack(wamLoad);
  });

  async function wamToggle(hook) {
    const on = !hook.on;
    busy = hook.name;
    try {
      list = await wamSwitchHook(hook.name, on);
      wamAlert(`${hook.title} is ${on ? 'on' : 'off'}`);
    } catch (e) {
      // Starting failed: say why straight away, and show it under the hook until fixed.
      wamAlert(`Couldn't turn on ${hook.title}: ${e.message}`, 'error');
      const i = list.findIndex((h) => h.name === hook.name);
      if (i >= 0) list[i] = { ...list[i], on: false, error: e.message };
    } finally {
      busy = '';
    }
  }
</script>

<div class="grid gap-2">
  <h2 class="px-5 text-sm font-medium text-muted-foreground">Hooks</h2>
  <div class="overflow-hidden rounded-2xl bg-muted/60">
    {#if !list}
      <p class="px-5 py-4 text-sm text-muted-foreground">Loading…</p>
    {:else if !list.length}
      <p class="px-5 py-4 text-sm text-muted-foreground">No hooks are built into this server.</p>
    {:else}
      <ul class="divide-y">
        {#each list as hook (hook.name)}
          <li class="flex items-start gap-4 px-5 py-3.5">
            <Webhook class="mt-0.5 size-5 shrink-0 text-muted-foreground" />
            <div class="min-w-0 flex-1">
              <div class="font-medium">{hook.title}</div>
              {#if hook.description}
                <p class="text-sm text-muted-foreground">{hook.description}</p>
              {/if}
              {#if hook.error}
                <p class="mt-1.5 flex items-start gap-1.5 text-sm text-destructive">
                  <CircleAlert class="mt-0.5 size-4 shrink-0" />
                  <span class="min-w-0 break-words">{hook.error}</span>
                </p>
              {/if}
            </div>
            <button
              type="button"
              role="switch"
              aria-checked={hook.on}
              aria-label={`${hook.title}: ${hook.on ? 'on' : 'off'}`}
              disabled={!!busy}
              onclick={() => wamToggle(hook)}
              class={cn(
                'relative mt-0.5 inline-flex h-6 w-11 shrink-0 items-center rounded-full transition-colors focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none disabled:opacity-60',
                hook.on ? 'bg-primary' : 'bg-foreground/20'
              )}
            >
              <span
                class={cn(
                  'grid size-5 place-items-center rounded-full bg-background shadow transition-transform',
                  hook.on ? 'translate-x-5.5' : 'translate-x-0.5'
                )}
              >
                {#if busy === hook.name}<LoaderCircle class="size-3.5 animate-spin text-muted-foreground" />{/if}
              </span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
  <p class="px-5 text-xs text-muted-foreground">Hooks are built into the server. Switching one takes effect straight away and is kept after a restart.</p>
</div>
