<script>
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
      <span class="w-6 h-6 rounded-full border-2 border-border border-t-accent animate-spin"></span>
    {:else if state === 'error'}
      <svg class="w-7 h-7" viewBox="0 0 24 24" focusable="false">
        <path
          fill="none"
          stroke="currentColor"
          stroke-width="1.75"
          stroke-linecap="round"
          stroke-linejoin="round"
          d="M12 9v4m0 4h.01M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0Z"
        />
      </svg>
    {:else}
      <svg class="w-7 h-7" viewBox="0 0 24 24" focusable="false">
        <path
          fill="none"
          stroke="currentColor"
          stroke-width="1.75"
          stroke-linecap="round"
          stroke-linejoin="round"
          d="M4 7h16M4 12h16M4 17h10"
        />
      </svg>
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
