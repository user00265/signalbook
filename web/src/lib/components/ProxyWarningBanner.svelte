<script>
  let {
    visible = false,
    docsUrl = '/documentation/reverse-proxy.md'
  } = $props();
</script>

{#if visible}
  <div
    class="flex items-start gap-3 px-5 py-2.5 bg-alert-bg border-b border-alert text-ink text-sm leading-snug"
    role="alert"
    aria-live="polite"
  >
    <svg class="w-4 h-4 mt-0.5 text-alert shrink-0" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path
        fill="currentColor"
        d="M6.457 1.047c.659-1.234 2.427-1.234 3.086 0l6.082 11.378A1.75 1.75 0 0 1 14.082 15H1.918a1.75 1.75 0 0 1-1.543-2.575L6.457 1.047ZM8 5a.75.75 0 0 0-.75.75v3.5a.75.75 0 0 0 1.5 0v-3.5A.75.75 0 0 0 8 5Zm0 7.75a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z"
      />
    </svg>
    <p class="m-0">
      <strong>Untrusted reverse proxy detected.</strong>
      Signal Book received forwarded client headers from a peer outside
      <code>proxy.trusted_proxies</code> and ignored them. Add your proxy IP or CIDR range in
      configuration.
      <a class="font-semibold ml-1" href={docsUrl} target="_blank" rel="noopener noreferrer">
        Read reverse proxy setup instructions
      </a>
    </p>
  </div>
{/if}
