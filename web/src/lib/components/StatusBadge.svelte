<script>
  const VARIANT_META = {
    confirmed: { defaultLabel: 'Confirmed' },
    worked: { defaultLabel: 'Worked' },
    queued: { defaultLabel: 'Queued' },
    unworked: { defaultLabel: 'Unworked' },
    alert: { defaultLabel: 'Alert' }
  };

  let {
    variant = 'unworked',
    label = '',
    title = ''
  } = $props();

  let safeVariant = $derived(VARIANT_META[variant] ? variant : 'unworked');
  let text = $derived(label || VARIANT_META[safeVariant].defaultLabel);
</script>

<span
  class="status-badge status-{safeVariant}"
  title={title || text}
>
  {#if safeVariant === 'confirmed'}
    <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path
        fill="currentColor"
        d="M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Zm3.28 4.78-3.9 4.2a.75.75 0 0 1-1.08.02L4.72 8.92a.75.75 0 1 1 1.06-1.06l1.03 1.03 3.37-3.63a.75.75 0 1 1 1.1 1.02Z"
      />
    </svg>
  {:else if safeVariant === 'worked'}
    <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path
        fill="currentColor"
        d="M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13ZM8 3a5 5 0 0 1 0 10V3Z"
      />
    </svg>
  {:else if safeVariant === 'queued'}
    <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path
        fill="currentColor"
        d="M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Zm.75 3.25a.75.75 0 0 0-1.5 0v3.5c0 .2.08.39.22.53l2.15 2.15a.75.75 0 1 0 1.06-1.06L8.75 7.94V4.75Z"
      />
    </svg>
  {:else if safeVariant === 'alert'}
    <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path
        fill="currentColor"
        d="M6.457 1.047c.659-1.234 2.427-1.234 3.086 0l6.082 11.378A1.75 1.75 0 0 1 14.082 15H1.918a1.75 1.75 0 0 1-1.543-2.575L6.457 1.047ZM8 5a.75.75 0 0 0-.75.75v3.5a.75.75 0 0 0 1.5 0v-3.5A.75.75 0 0 0 8 5Zm0 7.75a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z"
      />
    </svg>
  {:else}
    <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <circle
        cx="8"
        cy="8"
        r="5.25"
        fill="none"
        stroke="currentColor"
        stroke-width="1.5"
      />
    </svg>
  {/if}
  <span>{text}</span>
</span>

<style>
  .status-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.3125rem;
    padding: 0.125rem 0.5rem;
    border-radius: 999px;
    border: 1px solid transparent;
    font-size: 0.75rem;
    font-weight: 600;
    line-height: 1.4;
    white-space: nowrap;
  }

  .status-badge svg {
    width: 12px;
    height: 12px;
    flex-shrink: 0;
  }

  .status-confirmed {
    color: var(--status-confirmed);
    background-color: var(--status-confirmed-bg);
    border-color: color-mix(in srgb, var(--status-confirmed) 30%, transparent);
  }

  .status-worked {
    color: var(--status-worked);
    background-color: var(--status-worked-bg);
    border-color: color-mix(in srgb, var(--status-worked) 30%, transparent);
  }

  .status-queued {
    color: var(--status-queued);
    background-color: var(--status-queued-bg);
    border-color: color-mix(in srgb, var(--status-queued) 30%, transparent);
  }

  .status-unworked {
    color: var(--status-unworked);
    background-color: var(--status-unworked-bg);
    border-color: var(--border-default);
  }

  .status-alert {
    color: var(--status-alert);
    background-color: var(--status-alert-bg);
    border-color: color-mix(in srgb, var(--status-alert) 35%, transparent);
  }
</style>
