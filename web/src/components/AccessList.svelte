<script>
  // Settings → Sign-in access (admins only): who may sign in, plus add and revoke.
  import { onMount } from 'svelte';
  import UserPlus from '@lucide/svelte/icons/user-plus';
  import UserX from '@lucide/svelte/icons/user-x';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import Globe from '@lucide/svelte/icons/globe';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
  import { wamAlert } from '$lib/state.svelte.js';
  import { wamFetchAccess, wamGrantAccess, wamRevokeAccess } from '$lib/api.js';

  let access = $state(null);
  let email = $state('');
  let busy = $state(false);
  let pendingRevoke = $state(null);
  let confirmOpen = $state(false);

  const fixed = $derived.by(() => {
    if (!access) return [];
    const admins = new Set(access.admin_emails);
    return [
      ...access.admin_emails.map((e) => ({ email: e, note: 'Admin · set in config.json' })),
      ...access.config_emails.filter((e) => !admins.has(e)).map((e) => ({ email: e, note: 'Set in config.json' })),
    ];
  });

  onMount(async () => {
    try {
      access = await wamFetchAccess();
    } catch (e) {
      wamAlert(e.message, 'error');
    }
  });

  async function wamAdd(event) {
    event.preventDefault();
    const value = email.trim();
    if (!value) return;
    busy = true;
    try {
      access = await wamGrantAccess(value);
      email = '';
      wamAlert(`${value.toLowerCase()} can now sign in`);
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  function wamAskRevoke(entry) {
    pendingRevoke = entry;
    confirmOpen = true;
  }

  async function wamRevoke() {
    const target = pendingRevoke;
    confirmOpen = false;
    if (!target) return;
    busy = true;
    try {
      access = await wamRevokeAccess(target.email);
      wamAlert(`Access revoked for ${target.email}`);
    } catch (e) {
      wamAlert(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  const wamDate = (ts) => new Date(ts).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
</script>

<div class="grid gap-2">
  <h2 class="px-5 text-sm font-medium text-muted-foreground">Sign-in access</h2>
  <div class="overflow-hidden rounded-2xl bg-muted/60">
    <form class="flex gap-2 p-4" onsubmit={wamAdd}>
      <Input
        type="email"
        inputmode="email"
        autocomplete="off"
        placeholder="name@gmail.com"
        aria-label="Email address to allow"
        bind:value={email}
        class="h-10 bg-background text-base md:text-sm"
      />
      <Button type="submit" size="lg" class="h-10" disabled={busy || !email.trim()}><UserPlus /> Allow</Button>
    </form>

    {#if !access}
      <p class="px-5 pb-4 text-sm text-muted-foreground">Loading…</p>
    {:else}
      <ul class="border-t">
        {#each access.emails as entry (entry.email)}
          <li class="flex items-center gap-3 px-5 py-3">
            <div class="min-w-0 flex-1">
              <div class="truncate">{entry.email}</div>
              <div class="truncate text-xs text-muted-foreground">Added by {entry.added_by} · {wamDate(entry.added_at)}</div>
            </div>
            <Button
              variant="ghost"
              size="sm"
              class="shrink-0 text-destructive hover:bg-destructive/10 hover:text-destructive"
              disabled={busy}
              aria-label={`Revoke access for ${entry.email}`}
              onclick={() => wamAskRevoke(entry)}
            >
              <UserX /> Revoke
            </Button>
          </li>
        {/each}
        {#each fixed as entry (entry.email)}
          <li class="flex items-center gap-3 px-5 py-3">
            <div class="min-w-0 flex-1">
              <div class="truncate">{entry.email}</div>
              <div class="truncate text-xs text-muted-foreground">{entry.note}</div>
            </div>
            <ShieldCheck class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          </li>
        {/each}
        {#each access.allowed_domains as domain (domain)}
          <li class="flex items-center gap-3 px-5 py-3">
            <div class="min-w-0 flex-1">
              <div class="truncate">Anyone at @{domain}</div>
              <div class="truncate text-xs text-muted-foreground">Set in config.json</div>
            </div>
            <Globe class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          </li>
        {/each}
      </ul>
    {/if}
  </div>
  <p class="px-5 text-xs text-muted-foreground">
    People sign in with their Google account, including personal gmail.com accounts. Revoking signs them out straight away.
  </p>
</div>

<AlertDialog.Root bind:open={confirmOpen}>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>Revoke access?</AlertDialog.Title>
      <AlertDialog.Description>
        {pendingRevoke?.email} will be signed out now and can't sign in again unless you allow them again. What they sent stays in the audit log.
      </AlertDialog.Description>
    </AlertDialog.Header>
    <AlertDialog.Footer>
      <AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
      <AlertDialog.Action variant="destructive" onclick={wamRevoke}>Revoke</AlertDialog.Action>
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>
