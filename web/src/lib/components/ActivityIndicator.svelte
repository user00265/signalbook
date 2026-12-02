<script>
  const TIER_STYLES = {
    fresh: {
      bg: 'bg-[#0969DA] text-white border-[#0969DA]',
      label: 'active within 7 days'
    },
    recent: {
      bg: 'bg-gradient-to-b from-[#0969DA] to-[#D29922] text-white border-[#0969DA]/60',
      label: 'active within 30 days'
    },
    aging: {
      bg: 'bg-gradient-to-b from-[#0969DA] to-[#BC4C00] text-white border-[#BC4C00]/60',
      label: 'active within 1 year'
    },
    stale: {
      bg: 'bg-gradient-to-b from-[#0969DA] to-[#CF222E] text-white border-[#CF222E]/60',
      label: 'over 1 year ago'
    },
    never: {
      bg: 'bg-subtle text-muted border-border opacity-60',
      label: 'never seen'
    }
  };

  let {
    service = 'LoTW',
    lastSeen = null,
    showDate = false,
    ag = false
  } = $props();

  let letter = $derived.by(() => {
    const s = String(service || '').toLowerCase();
    if (s.includes('eqsl')) return 'e';
    if (s.includes('lotw')) return 'L';
    return (service || '?').slice(0, 1).toUpperCase();
  });

  let parsed = $derived.by(() => {
    const agSuffix = ag ? ', AG (Authenticity Guaranteed)' : '';
    if (!lastSeen) {
      return {
        tier: 'never',
        isoDate: '',
        ageDays: null,
        summary: `${service}: never seen${agSuffix}`
      };
    }
    const date = lastSeen instanceof Date ? lastSeen : new Date(lastSeen);
    if (Number.isNaN(date.getTime())) {
      return {
        tier: 'never',
        isoDate: '',
        ageDays: null,
        summary: `${service}: never seen${agSuffix}`
      };
    }
    const isoDate = date.toISOString().slice(0, 10);
    const diffMs = Date.now() - date.getTime();
    const ageDays = Math.max(0, Math.floor(diffMs / 86400000));

    let tier = 'stale';
    if (ageDays <= 7) {
      tier = 'fresh';
    } else if (ageDays <= 30) {
      tier = 'recent';
    } else if (ageDays <= 365) {
      tier = 'aging';
    }

    const daysText = ageDays === 1 ? '1 day ago' : `${ageDays} days ago`;
    return {
      tier,
      isoDate,
      ageDays,
      summary: `${service} last upload ${isoDate} (${daysText}, ${TIER_STYLES[tier].label})${agSuffix}`
    };
  });
</script>

<span
  class="inline-flex items-center gap-1.5 whitespace-nowrap"
  title={parsed.summary}
  aria-label={parsed.summary}
>
  <span
    class="relative inline-flex items-center justify-center w-5 h-5 rounded-[4px] border text-[11px] font-bold font-mono leading-none select-none shadow-2xs {TIER_STYLES[parsed.tier].bg}"
    aria-hidden="true"
  >
    {letter}
    {#if ag}
      <svg
        class="absolute -top-1 -right-1 w-2.5 h-2.5 pointer-events-none drop-shadow-[0_1px_1px_rgba(0,0,0,0.45)]"
        viewBox="0 0 12 12"
        aria-hidden="true"
      >
        <path
          d="M6 0.6l1.55 3.14 3.47.5-2.51 2.45.59 3.45L6 8.51 2.9 10.14l.59-3.45L.98 4.24l3.47-.5L6 0.6z"
          fill="#FACC15"
          stroke="#1B2430"
          stroke-width="0.9"
          stroke-linejoin="round"
        />
      </svg>
    {/if}
  </span>
  {#if showDate}
    <span class="text-xs font-mono tabular-nums text-muted">
      {parsed.isoDate || 'Never'}
    </span>
  {/if}
</span>
