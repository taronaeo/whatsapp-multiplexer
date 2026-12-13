<script>
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import LogIn from '@lucide/svelte/icons/log-in';
  import CircleAlert from '@lucide/svelte/icons/circle-alert';
  import { Button } from '$lib/components/ui/button/index.js';
  import * as Card from '$lib/components/ui/card/index.js';
  import * as Alert from '$lib/components/ui/alert/index.js';
  import { wamState } from '$lib/state.svelte.js';

  const error = new URLSearchParams(location.search).get('error');
  const messages = {
    forbidden: 'Your account is not authorised to use this app. Contact your administrator.',
    login_failed: 'Sign-in failed. Please try again.',
  };
</script>

<div class="flex min-h-dvh items-center justify-center bg-muted/40 p-4">
  <Card.Root class="w-full max-w-sm">
    <Card.Header class="items-center text-center">
      {#if wamState.config?.logo_url}
        <img class="mx-auto mb-2 max-h-14" src={wamState.config.logo_url} alt="" />
      {:else}
        <div class="mx-auto mb-2 grid size-16 place-items-center rounded-full bg-brand-soft text-brand-text">
          <MessageCircle class="size-8" />
        </div>
      {/if}
      <Card.Title class="text-xl">{wamState.config?.org_name}</Card.Title>
      <Card.Description>Sign in with your organisation account to access the shared WhatsApp inbox.</Card.Description>
    </Card.Header>
    <Card.Content class="space-y-4">
      {#if error}
        <Alert.Root variant="destructive">
          <CircleAlert />
          <Alert.Description>{messages[error] || 'Sign-in failed.'}</Alert.Description>
        </Alert.Root>
      {/if}
      <Button size="lg" class="h-11 w-full text-base" href="/auth/login"><LogIn /> Sign in with {wamState.config?.provider_name}</Button>
    </Card.Content>
  </Card.Root>
</div>
