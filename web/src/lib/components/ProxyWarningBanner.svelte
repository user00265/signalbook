<script>
  import { TriangleAlert } from '@lucide/svelte';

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
    <TriangleAlert class="w-4 h-4 mt-0.5 text-alert shrink-0" aria-hidden="true" />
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
