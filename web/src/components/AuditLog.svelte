<script>
  import { onMount } from 'svelte';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import ShieldAlert from '@lucide/svelte/icons/shield-alert';
  import Download from '@lucide/svelte/icons/download';
  import Search from '@lucide/svelte/icons/search';
  import { Button } from '$lib/components/ui/button/index.js';
  import { Input } from '$lib/components/ui/input/index.js';
  import * as Table from '$lib/components/ui/table/index.js';
  import { wamAlert } from '$lib/state.svelte.js';
  import { wamFetchAudit, wamVerifyAudit } from '$lib/api.js';
  import { cn } from '$lib/utils.js';

  let busy = $state(false);

  let entries = $state([]);
  let actor = $state('');
  let action = $state('');
  let more = $state(false);
  let verify = $state(null);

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

  async function wamLoadAudit(append = false) {
    const params = { limit: 100 };
    if (actor) params.actor = actor;
    if (action) params.action = action;
    if (append && entries.length) params.before_id = entries[entries.length - 1].id;
    const rows = await wamRun(() => wamFetchAudit(params));
    if (!rows) return;
    entries = append ? [...entries, ...rows] : rows;
    more = rows.length === 100;
  }

  const wamVerify = () => wamRun(async () => { verify = await wamVerifyAudit(); });
  const csvHref = $derived('/api/admin/audit.csv?' + new URLSearchParams({ ...(actor && { actor }), ...(action && { action }) }));

  onMount(() => wamLoadAudit());
</script>

<section class="flex h-full min-h-0 flex-col">
  <header class="flex shrink-0 items-center gap-2 px-4 pt-[max(env(safe-area-inset-top),0.75rem)] pb-2 md:px-6">
    <h1 class="flex-1 text-2xl font-semibold tracking-tight">Audit log</h1>
  </header>

  <div class="flex min-h-0 flex-1 flex-col">

    <div class="flex min-h-0 flex-1 flex-col p-4 pt-1 md:p-6 md:pt-1">
      <div class="flex flex-col gap-2 pb-4 md:flex-row md:flex-wrap md:items-center">
        <Input placeholder="Actor (email or hook:name)" bind:value={actor} class="h-9 md:w-64" />
        <Input placeholder="Action prefix (e.g. moderation.)" bind:value={action} class="h-9 md:w-64" />
        <div class="flex flex-wrap gap-2">
          <Button size="lg" onclick={() => wamLoadAudit()}><Search /> Filter</Button>
          <Button size="lg" variant="outline" href={csvHref}><Download /> CSV</Button>
          <Button size="lg" variant="outline" onclick={wamVerify}><ShieldCheck /> Verify chain</Button>
        </div>
        {#if verify}
          <span class={cn('inline-flex items-center gap-1.5 text-sm font-medium', verify.ok ? 'text-primary' : 'text-destructive')}>
            {#if verify.ok}<ShieldCheck class="size-4" /> {verify.checked} entries intact{:else}<ShieldAlert class="size-4" /> Broken at #{verify.broken_at}: {verify.reason}{/if}
          </span>
        {/if}
      </div>

      <div class="min-h-0 flex-1 overflow-y-auto">
        <!-- Mobile: stacked cards -->
        <ul class="space-y-2 md:hidden">
          {#each entries as e (e.id)}
            <li class="rounded-xl border p-3 text-sm">
              <div class="flex items-center justify-between gap-2">
                <code class="font-mono text-xs font-medium">{e.action}</code>
                <span class="text-xs text-muted-foreground">#{e.id}</span>
              </div>
              <div class="mt-1 truncate">{e.actor}</div>
              <div class="text-xs text-muted-foreground">{new Date(e.ts).toLocaleString()}</div>
              {#if e.target}<div class="mt-1 text-xs break-all text-muted-foreground">{e.target}</div>{/if}
              <code class="mt-2 block font-mono text-[11px] break-all text-muted-foreground">{JSON.stringify(e.details)}</code>
            </li>
          {/each}
        </ul>
        <!-- md+: table -->
        <Table.Root class="hidden md:table">
          <Table.Header>
            <Table.Row>
              <Table.Head class="w-14">#</Table.Head>
              <Table.Head>Time</Table.Head>
              <Table.Head>Actor</Table.Head>
              <Table.Head>Action</Table.Head>
              <Table.Head>Target</Table.Head>
              <Table.Head>Details</Table.Head>
            </Table.Row>
          </Table.Header>
          <Table.Body>
            {#each entries as e (e.id)}
              <Table.Row>
                <Table.Cell class="text-muted-foreground">{e.id}</Table.Cell>
                <Table.Cell class="whitespace-nowrap">{new Date(e.ts).toLocaleString()}</Table.Cell>
                <Table.Cell>{e.actor}</Table.Cell>
                <Table.Cell><code class="font-mono text-xs">{e.action}</code></Table.Cell>
                <Table.Cell class="max-w-52 text-xs break-all whitespace-normal">{e.target}</Table.Cell>
                <Table.Cell class="max-w-96 font-mono text-[11px] break-all whitespace-normal text-muted-foreground">{JSON.stringify(e.details)}</Table.Cell>
              </Table.Row>
            {/each}
          </Table.Body>
        </Table.Root>
        {#if more}<Button variant="outline" class="mt-3" onclick={() => wamLoadAudit(true)}>Load more</Button>{/if}
      </div>
    </div>
  </div>
</section>
