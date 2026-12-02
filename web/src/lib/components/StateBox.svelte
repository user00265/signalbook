<script>
  import { Inbox, LoaderCircle, TriangleAlert } from '@lucide/svelte';

  let {
    state = 'empty',
    title = '',
    message = '',
    retryLabel = 'Try again',
    onRetry = null
  } = $props();

  let defaultTitle = $derived.by(() => {
    if (state === 'loading') return 'Loading data';
    if (state === 'error') return 'Could not load this view';
    return 'Nothing to show yet';
  });

  let defaultMessage = $derived.by(() => {
    if (state === 'loading') return 'Waiting for a response from the server.';
    if (state === 'error') return 'Check your connection or try loading again.';
    return 'No records match the current view.';
  });
</script>

<div
  class="flex flex-col items-center justify-center text-center gap-3 px-5 py-8 border rounded-[10px] {state === 'error'
    ? 'border-alert bg-alert-bg'
    : 'border-border bg-surface'}"
  role={state === 'error' ? 'alert' : 'status'}
  aria-live={state === 'error' ? 'assertive' : 'polite'}
>
  <div
    class="w-9 h-9 inline-flex items-center justify-center {state === 'error' ? 'text-alert' : 'text-muted'}"
    aria-hidden="true"
  >
    {#if state === 'loading'}
      <LoaderCircle class="w-6 h-6 text-accent animate-spin" aria-hidden="true" />
    {:else if state === 'error'}
      <TriangleAlert class="w-7 h-7" aria-hidden="true" />
    {:else}
      <Inbox class="w-7 h-7" aria-hidden="true" />
    {/if}
  </div>

  <div class="flex flex-col gap-1 max-w-[48ch]">
    <p class="font-semibold text-ink">{title || defaultTitle}</p>
    <p class="text-sm text-muted">{message || defaultMessage}</p>
  </div>

  {#if onRetry}
    <button type="button" class="btn" onclick={onRetry}>
      {retryLabel}
    </button>
  {/if}
</div>
