<script>
  import { onMount } from 'svelte';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import QrCode from '@lucide/svelte/icons/qr-code';
  import Unlink from '@lucide/svelte/icons/unlink';
  import Lock from '@lucide/svelte/icons/lock';
  import Smartphone from '@lucide/svelte/icons/smartphone';
  import AccessList from './AccessList.svelte';
  import HookList from './HookList.svelte';
  import Bell from '@lucide/svelte/icons/bell';
  import { wamPushSupported, wamPushIsOn, wamPushEnable, wamPushDisable } from '$lib/push.js';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import { Label } from '$lib/components/ui/label/index.js';
  import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
  import { wamState, wamAlert, wamLoadProfile } from '$lib/state.svelte.js';
  import { wamStartPairing, wamPairPhone, wamUnlinkWA } from '$lib/api.js';
  import { wamJidLabel, wamInitials, wamAvatarColors } from '$lib/format.js';
  import { cn } from '$lib/utils.js';

  let linking = $state(false); // showing the "Link WhatsApp" sub-page
  let phone = $state('');
  let pairCode = $state('');
  let busy = $state(false);
  let confirmUnlink = $state(false);

  const isAdmin = $derived(!!wamState.me?.is_admin);
  const waState = $derived(wamState.waStatus?.state || 'unknown');
  const linked = $derived(waState !== 'unpaired' && waState !== 'pairing' && waState !== 'unknown');
  const profile = $derived(wamState.waProfile);
  const title = $derived(profile?.name || (profile?.phone ? wamJidLabel(profile.jid) : 'No account linked'));
  const colors = $derived(wamAvatarColors(profile?.jid || ''));

  const stateText = {
    connected: ['Connected', 'bg-primary'],
    connecting: ['Connecting…', 'bg-warning'],
    disconnected: ['Disconnected, reconnecting', 'bg-destructive'],
    pairing: ['Waiting for the phone to link', 'bg-warning'],
    unpaired: ['Not linked', 'bg-muted-foreground'],
  };

  // Leave the link page once the phone has linked.
  $effect(() => {
    if (linked && linking) {
      linking = false;
      wamAlert('WhatsApp linked');
    }
  });

  onMount(() => wamLoadProfile().catch(() => {}));

  let pushOn = $state(false);
  let pushBusy = $state(false);
  const pushSupported = wamPushSupported();
  onMount(() => {
    wamPushIsOn().then((on) => (pushOn = on)).catch(() => {});
  });

  async function wamTogglePush(on) {
    pushBusy = true;
    try {
      await (on ? wamPushEnable() : wamPushDisable());
      wamAlert(`Notifications are ${on ? 'on' : 'off'} for this device`);
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      pushOn = await wamPushIsOn().catch(() => false);
      pushBusy = false;
    }
  }

  async function wamRun(fn) {
    busy = true;
    try {
      return await fn();
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  const wamPair = () => wamRun(async () => { pairCode = ''; await wamStartPairing(); });
  const wamPhone = () => wamRun(async () => { pairCode = (await wamPairPhone(phone.replace(/\D/g, ''))).code; });
  const wamUnlink = () => { confirmUnlink = false; wamRun(wamUnlinkWA); };
</script>

{#snippet row(Icon, label, onclick, { destructive = false, disabled = false } = {})}
  <button
    class={cn(
      'flex w-full items-center gap-4 px-5 py-3.5 text-left transition-colors hover:bg-foreground/5 disabled:pointer-events-none disabled:opacity-50',
      destructive && 'text-destructive'
    )}
    {disabled}
    {onclick}
  >
    <Icon class="size-5 shrink-0" />
    <span class="flex-1">{label}</span>
    {#if !destructive}<ChevronRight class="size-4 text-muted-foreground" />{/if}
  </button>
{/snippet}

<section class="flex h-full min-h-0 flex-col">
  {#if linking}
    <header class="relative flex shrink-0 items-center justify-center px-2 pt-[max(env(safe-area-inset-top),0.75rem)] pb-3">
      <Button variant="ghost" size="icon-lg" class="absolute left-2 rounded-full" aria-label="Back to settings" onclick={() => (linking = false)}>
        <ArrowLeft class="size-5" />
      </Button>
      <h1 class="text-lg font-semibold">Link WhatsApp</h1>
    </header>
    <div class="min-h-0 flex-1 overflow-y-auto px-4 pb-tabbar md:pb-6">
      <div class="mx-auto grid max-w-xl gap-4">
        <ol class="list-decimal space-y-1 rounded-2xl bg-muted/60 py-4 pr-4 pl-9 text-sm">
          <li>Open WhatsApp on the phone that owns the shared number.</li>
          <li>Go to <strong>Settings → Linked devices → Link a device</strong>.</li>
          <li>Scan the QR code below, or choose <strong>Link with phone number</strong> and enter the code.</li>
        </ol>

        <div class="grid place-items-center gap-3 rounded-2xl bg-muted/60 p-5">
          {#if waState === 'pairing' && wamState.waStatus?.qr}
            <img class="size-64 rounded-xl bg-white p-3 [image-rendering:pixelated]" src={wamState.waStatus.qr} alt="WhatsApp pairing QR code" />
            <p class="text-center text-xs text-muted-foreground">The code refreshes automatically.</p>
          {:else if waState === 'pairing'}
            <p class="py-10 text-sm text-muted-foreground">Waiting for QR code…</p>
          {:else}
            <QrCode class="size-12 text-muted-foreground" />
            <Button size="lg" disabled={busy} onclick={wamPair}>Generate QR code</Button>
          {/if}
        </div>

        {#if waState === 'pairing'}
          <div class="grid gap-2 rounded-2xl bg-muted/60 p-4">
            <Label for="wam-pair-phone">Or link with a phone number</Label>
            <div class="flex gap-2">
              <Input id="wam-pair-phone" inputmode="tel" placeholder="+65 9123 4567" bind:value={phone} class="h-10 bg-background text-base md:text-sm" />
              <Button variant="outline" size="lg" class="h-10" disabled={busy || !phone} onclick={wamPhone}>Get code</Button>
            </div>
            {#if pairCode}
              <p class="text-sm">Enter this code on the phone:</p>
              <code class="justify-self-start rounded-lg bg-background px-3 py-1.5 font-mono text-xl tracking-widest">{pairCode}</code>
            {/if}
          </div>
        {/if}
      </div>
    </div>
  {:else}
    <header class="shrink-0 px-4 pt-[max(env(safe-area-inset-top),0.75rem)] pb-3 md:px-6">
      <h1 class="mx-auto max-w-xl text-2xl font-semibold tracking-tight">You</h1>
    </header>
    <div class="min-h-0 flex-1 overflow-y-auto px-4 pb-tabbar md:pb-6 md:px-6">
      <div class="mx-auto grid max-w-xl gap-6">
        <!-- Profile preview of the linked account -->
        <div class="flex items-center gap-4 rounded-2xl bg-muted/60 p-5">
          <div class="relative size-20 shrink-0 overflow-hidden rounded-full" style:background={colors.bg} style:color={colors.fg}>
            {#if profile?.picture_id}
              <img class="size-full object-cover" src="/api/wa/profile/photo?v={encodeURIComponent(profile.picture_id)}" alt="" />
            {:else if profile?.jid}
              <span class="grid size-full place-items-center text-2xl font-semibold">{wamInitials(title)}</span>
            {:else}
              <span class="grid size-full place-items-center"><Smartphone class="size-8" /></span>
            {/if}
          </div>
          <div class="min-w-0 flex-1">
            <div class="truncate text-lg font-semibold">{title}</div>
            {#if profile?.name && profile?.jid}
              <div class="truncate text-sm text-muted-foreground tabular-nums">{wamJidLabel(profile.jid)}</div>
            {/if}
            {#if profile?.about?.trim()}
              <div class="mt-2 inline-block max-w-full truncate rounded-full border bg-background px-3 py-1 text-sm">{profile.about}</div>
            {/if}
            <div class="mt-2 flex items-center gap-1.5 text-xs text-muted-foreground">
              <span class={cn('size-2 rounded-full', stateText[waState]?.[1] || 'bg-muted-foreground')}></span>
              {stateText[waState]?.[0] || 'Unknown'}
            </div>
          </div>
        </div>

        <div class="grid gap-2">
          <div class="overflow-hidden rounded-2xl bg-muted/60">
            {#if linked}
              {@render row(Unlink, 'Unlink WhatsApp', () => (confirmUnlink = true), { destructive: true, disabled: !isAdmin || busy })}
            {:else}
              {@render row(QrCode, 'Link WhatsApp', () => (linking = true), { disabled: !isAdmin })}
            {/if}
          </div>
          {#if !isAdmin}
            <p class="flex items-center gap-1.5 px-5 text-xs text-muted-foreground"><Lock class="size-3" /> Only admins can link or unlink WhatsApp.</p>
          {/if}
        </div>

        <div class="flex items-center gap-4 rounded-2xl bg-muted/60 px-5 py-3.5">
          <Bell class="size-5 shrink-0" />
          <div class="min-w-0 flex-1">
            <div>Notifications</div>
            <div class="text-xs text-muted-foreground">
              {pushSupported
                ? 'New messages notify this device, with the sender and a preview.'
                : 'Not available here. On iPhone, add the app to your Home Screen (Share → Add to Home Screen) and open it from there.'}
            </div>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={pushOn}
            aria-label="Notifications"
            disabled={!pushSupported || pushBusy}
            onclick={() => wamTogglePush(!pushOn)}
            class={cn(
              'relative inline-flex h-6 w-11 shrink-0 items-center rounded-full transition-colors focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none disabled:opacity-60',
              pushOn ? 'bg-primary' : 'bg-foreground/20'
            )}
          >
            <span class={cn('size-5 rounded-full bg-background shadow transition-transform', pushOn ? 'translate-x-5.5' : 'translate-x-0.5')}></span>
          </button>
        </div>

        {#if isAdmin}
          <HookList />
          <AccessList />
        {/if}

        <p class="px-5 text-xs text-muted-foreground md:hidden">Signed in as {wamState.me?.email}</p>
      </div>
    </div>
  {/if}
</section>

<AlertDialog.Root bind:open={confirmUnlink}>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>Unlink WhatsApp?</AlertDialog.Title>
      <AlertDialog.Description>
        Nobody will be able to send or receive messages until an admin links the shared number again. Chat history stays here.
      </AlertDialog.Description>
    </AlertDialog.Header>
    <AlertDialog.Footer>
      <AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
      <AlertDialog.Action variant="destructive" onclick={wamUnlink}>Unlink</AlertDialog.Action>
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>
