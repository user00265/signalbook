<script>
  let {
    code = '',
    name = '',
    decorative = false
  } = $props();

  let normalized = $derived.by(() => {
    const raw = String(code || '').trim().toLowerCase();
    return /^[a-z]{2}(-[a-z]{2,3})?$/.test(raw) ? raw : '';
  });

  let fallbackText = $derived.by(() => {
    const raw = String(code || '').trim().toUpperCase();
    return raw ? raw.slice(0, 3) : '--';
  });

  let accessibleName = $derived(name || (normalized ? normalized.toUpperCase() : 'Unknown country'));
</script>

{#if normalized}
  <span
    class="fi fi-{normalized} flag-svg"
    role={decorative ? undefined : 'img'}
    aria-label={decorative ? undefined : accessibleName}
    aria-hidden={decorative ? 'true' : undefined}
    title={accessibleName}
  ></span>
{:else}
  <span
    class="flag-fallback mono"
    role={decorative ? undefined : 'img'}
    aria-label={decorative ? undefined : accessibleName}
    aria-hidden={decorative ? 'true' : undefined}
    title={accessibleName}
  >
    {fallbackText}
  </span>
{/if}

<style>
  .flag-svg {
    display: inline-block;
    width: 1.25em;
    height: 0.9375em;
    border-radius: 2px;
    box-shadow: 0 0 0 1px color-mix(in srgb, var(--border-default) 85%, transparent);
    vertical-align: -0.1em;
    flex-shrink: 0;
  }

  .flag-fallback {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 1.75em;
    padding: 0 0.25rem;
    height: 1.15em;
    border-radius: 2px;
    border: 1px solid var(--border-default);
    background-color: var(--bg-subtle);
    color: var(--text-secondary);
    font-size: 0.6875rem;
    font-weight: 600;
    line-height: 1;
    vertical-align: middle;
    flex-shrink: 0;
  }
</style>
