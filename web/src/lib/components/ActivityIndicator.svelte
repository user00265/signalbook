<script>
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
  class="activity-pill tier-{parsed.tier}"
  title={parsed.summary}
  aria-label={parsed.summary}
>
  {#if parsed.tier === 'recent'}
    <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <circle cx="6" cy="6" r="4.5" fill="currentColor" />
    </svg>
  {:else if parsed.tier === 'moderate'}
    <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <polygon points="6,1.5 10.5,6 6,10.5 1.5,6" fill="currentColor" />
    </svg>
  {:else if parsed.tier === 'stale'}
    <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <polygon points="6,1.5 10.8,10 1.2,10" fill="currentColor" />
    </svg>
  {:else}
    <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <circle cx="6" cy="6" r="4" fill="none" stroke="currentColor" stroke-width="1.5" />
    </svg>
  {/if}
  <span class="activity-service">{service}</span>
  {#if showDate && parsed.isoDate}
    <span class="activity-date mono">{parsed.isoDate}</span>
  {:else if showDate}
    <span class="activity-date">Never</span>
  {/if}
</span>

<style>
  .activity-pill {
    display: inline-flex;
    align-items: center;
    gap: 0.3125rem;
    padding: 0.125rem 0.4375rem;
    border-radius: var(--radius-sm);
    border: 1px solid transparent;
    font-size: 0.75rem;
    font-weight: 600;
    line-height: 1.35;
    white-space: nowrap;
  }

  .activity-pill svg {
    width: 10px;
    height: 10px;
    flex-shrink: 0;
  }

  .activity-date {
    font-weight: 400;
  }

  .tier-recent {
    color: var(--activity-recent);
    background-color: var(--activity-recent-bg);
    border-color: color-mix(in srgb, var(--activity-recent) 30%, transparent);
  }

  .tier-moderate {
    color: var(--activity-moderate);
    background-color: var(--activity-moderate-bg);
    border-color: color-mix(in srgb, var(--activity-moderate) 30%, transparent);
  }

  .tier-stale {
    color: var(--activity-stale);
    background-color: var(--activity-stale-bg);
    border-color: color-mix(in srgb, var(--activity-stale) 30%, transparent);
  }

  .tier-never {
    color: var(--activity-never);
    background-color: var(--activity-never-bg);
    border-color: var(--border-default);
  }
</style>
