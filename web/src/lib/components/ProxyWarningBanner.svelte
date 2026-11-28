<script>
  let {
    visible = false,
    docsUrl = 'documentation/reverse-proxy.md'
  } = $props();
</script>

{#if visible}
  <div class="proxy-banner" role="alert" aria-live="polite">
    <svg class="proxy-icon" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path
        fill="currentColor"
        d="M6.457 1.047c.659-1.234 2.427-1.234 3.086 0l6.082 11.378A1.75 1.75 0 0 1 14.082 15H1.918a1.75 1.75 0 0 1-1.543-2.575L6.457 1.047ZM8 5a.75.75 0 0 0-.75.75v3.5a.75.75 0 0 0 1.5 0v-3.5A.75.75 0 0 0 8 5Zm0 7.75a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z"
      />
    </svg>
    <p class="proxy-message">
      <strong>Untrusted reverse proxy detected.</strong>
      Signal Book received forwarded client headers from a peer outside
      <code>proxy.trusted_proxies</code> and ignored them. Add your proxy IP or CIDR range in
      configuration.
      <a href={docsUrl} target="_blank" rel="noopener noreferrer">
        Read reverse proxy setup instructions
      </a>
    </p>
  </div>
{/if}

<style>
  .proxy-banner {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
    padding: 0.625rem var(--space-5);
    background-color: var(--status-alert-bg);
    border-bottom: 1px solid var(--status-alert);
    color: var(--text-primary);
    font-size: 0.875rem;
    line-height: 1.45;
  }

  .proxy-icon {
    width: 16px;
    height: 16px;
    margin-top: 2px;
    color: var(--status-alert);
    flex-shrink: 0;
  }

  .proxy-message {
    margin: 0;
  }

  .proxy-message a {
    font-weight: 600;
    margin-left: 0.25rem;
  }
</style>
