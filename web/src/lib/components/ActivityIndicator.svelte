<script>
  const TIER_CLASSES = {
    recent:
      'text-[var(--activity-recent)] bg-[var(--activity-recent-bg)] border-[color-mix(in_srgb,var(--activity-recent)_30%,transparent)]',
    moderate:
      'text-[var(--activity-moderate)] bg-[var(--activity-moderate-bg)] border-[color-mix(in_srgb,var(--activity-moderate)_30%,transparent)]',
    stale:
      'text-[var(--activity-stale)] bg-[var(--activity-stale-bg)] border-[color-mix(in_srgb,var(--activity-stale)_30%,transparent)]',
    never: 'text-[var(--activity-never)] bg-[var(--activity-never-bg)] border-border'
  };

  let {
    service = 'LoTW',
    lastSeen = null,
    showDate = false
  } = $props();

  let parsed = $derived.by(() => {
    if (!lastSeen) {
      return { tier: 'never', isoDate: '', ageDays: null, summary: `${service}: never seen` };
    }
    const date = lastSeen instanceof Date ? lastSeen : new Date(lastSeen);
    if (Number.isNaN(date.getTime())) {
      return { tier: 'never', isoDate: '', ageDays: null, summary: `${service}: never seen` };
    }
    const isoDate = date.toISOString().slice(0, 10);
    const diffMs = Date.now() - date.getTime();
    const ageDays = Math.max(0, Math.floor(diffMs / 86400000));

    let tier = 'stale';
    let recencyLabel = 'over 180 days ago';
    if (ageDays < 30) {
      tier = 'recent';
      recencyLabel = 'active within 30 days';
    } else if (ageDays <= 180) {
      tier = 'moderate';
      recencyLabel = 'active within 180 days';
    }

    return {
      tier,
      isoDate,
      ageDays,
      summary: `${service} last upload ${isoDate} (${recencyLabel})`
    };
  });
</script>

<span
  class="inline-flex items-center gap-1.5 px-1.5 py-0.5 rounded border text-xs font-semibold leading-tight whitespace-nowrap {TIER_CLASSES[parsed.tier]}"
  title={parsed.summary}
  aria-label={parsed.summary}
>
  {#if parsed.tier === 'recent'}
    <svg class="w-2.5 h-2.5 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <circle cx="6" cy="6" r="4.5" fill="currentColor" />
    </svg>
  {:else if parsed.tier === 'moderate'}
    <svg class="w-2.5 h-2.5 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <polygon points="6,1.5 10.5,6 6,10.5 1.5,6" fill="currentColor" />
    </svg>
  {:else if parsed.tier === 'stale'}
    <svg class="w-2.5 h-2.5 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <polygon points="6,1.5 10.8,10 1.2,10" fill="currentColor" />
    </svg>
  {:else}
    <svg class="w-2.5 h-2.5 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <circle cx="6" cy="6" r="4" fill="none" stroke="currentColor" stroke-width="1.5" />
    </svg>
  {/if}
  <span>{service}</span>
  {#if showDate && parsed.isoDate}
    <span class="font-normal font-mono tabular-nums">{parsed.isoDate}</span>
  {:else if showDate}
    <span class="font-normal">Never</span>
  {/if}
</span>
