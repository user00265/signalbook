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
  class="state-box state-{state}"
  role={state === 'error' ? 'alert' : 'status'}
  aria-live={state === 'error' ? 'assertive' : 'polite'}
>
  <div class="state-icon" aria-hidden="true">
    {#if state === 'loading'}
      <span class="spinner"></span>
    {:else if state === 'error'}
      <svg viewBox="0 0 24 24" focusable="false">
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
      <svg viewBox="0 0 24 24" focusable="false">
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

  <div class="state-copy">
    <p class="state-title">{title || defaultTitle}</p>
    <p class="state-message">{message || defaultMessage}</p>
  </div>

  {#if onRetry}
    <button type="button" class="btn" onclick={onRetry}>
      {retryLabel}
    </button>
  {/if}
</div>

<style>
  .state-box {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    gap: var(--space-3);
    padding: var(--space-8) var(--space-5);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
    background-color: var(--bg-surface);
  }

  .state-error {
    border-color: var(--status-alert);
    background-color: var(--status-alert-bg);
  }

  .state-icon {
    width: 36px;
    height: 36px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
  }

  .state-error .state-icon {
    color: var(--status-alert);
  }

  .state-icon svg {
    width: 28px;
    height: 28px;
  }

  .spinner {
    width: 24px;
    height: 24px;
    border: 2.5px solid var(--border-default);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: sb-spin 0.8s linear infinite;
  }

  .state-copy {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    max-width: 48ch;
  }

  .state-title {
    font-weight: 600;
    color: var(--text-primary);
  }

  .state-message {
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  @keyframes sb-spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
