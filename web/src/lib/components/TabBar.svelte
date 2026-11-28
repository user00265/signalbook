<script>
  const DOT_META = {
    confirmed: {
      colorClass: 'text-confirmed',
      label: 'Confirmed'
    },
    worked: {
      colorClass: 'text-worked',
      label: 'Worked'
    },
    queued: {
      colorClass: 'text-queued',
      label: 'Queued'
    },
    unworked: {
      colorClass: 'text-unworked',
      label: 'Unworked'
    },
    alert: {
      colorClass: 'text-alert',
      label: 'Alert'
    }
  };

  let {
    tabs = [],
    active = '',
    onSelect = null,
    ariaLabel = 'Sections',
    compact = false
  } = $props();

  function selectTab(id) {
    if (typeof onSelect === 'function') {
      onSelect(id);
    }
  }
</script>

<div
  class="flex items-center gap-1 overflow-x-auto border-b border-border"
  role="tablist"
  aria-label={ariaLabel}
>
  {#each tabs as tab (tab.id)}
    {@const isActive = String(tab.id) === String(active)}
    {@const dot = tab.dotVariant ? DOT_META[tab.dotVariant] || DOT_META.unworked : null}
    <button
      type="button"
      role="tab"
      id={`tab-${tab.id}`}
      aria-selected={isActive}
      aria-controls={`panel-${tab.id}`}
      title={tab.title || undefined}
      class="inline-flex items-center gap-1.5 whitespace-nowrap shrink-0 -mb-px border-0 border-b-2 bg-transparent cursor-pointer transition-colors {compact
        ? 'px-2.5 py-1.5 text-xs'
        : 'px-3 py-2 text-sm'} {isActive
        ? 'border-accent text-ink font-semibold'
        : 'border-transparent text-muted font-medium hover:text-ink hover:border-border'}"
      onclick={() => selectTab(tab.id)}
    >
      {#if dot}
        <span class="inline-flex items-center {dot.colorClass}" aria-hidden="true">
          {#if tab.dotVariant === 'confirmed'}
            <svg class="w-3 h-3 shrink-0" viewBox="0 0 16 16" focusable="false">
              <path
                fill="currentColor"
                d="M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Zm3.28 4.78-3.9 4.2a.75.75 0 0 1-1.08.02L4.72 8.92a.75.75 0 1 1 1.06-1.06l1.03 1.03 3.37-3.63a.75.75 0 1 1 1.1 1.02Z"
              />
            </svg>
          {:else if tab.dotVariant === 'worked'}
            <svg class="w-3 h-3 shrink-0" viewBox="0 0 16 16" focusable="false">
              <path
                fill="currentColor"
                d="M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13ZM8 3a5 5 0 0 1 0 10V3Z"
              />
            </svg>
          {:else if tab.dotVariant === 'queued'}
            <svg class="w-3 h-3 shrink-0" viewBox="0 0 16 16" focusable="false">
              <path
                fill="currentColor"
                d="M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Zm.75 3.25a.75.75 0 0 0-1.5 0v3.5c0 .2.08.39.22.53l2.15 2.15a.75.75 0 1 0 1.06-1.06L8.75 7.94V4.75Z"
              />
            </svg>
          {:else if tab.dotVariant === 'alert'}
            <svg class="w-3 h-3 shrink-0" viewBox="0 0 16 16" focusable="false">
              <path
                fill="currentColor"
                d="M6.457 1.047c.659-1.234 2.427-1.234 3.086 0l6.082 11.378A1.75 1.75 0 0 1 14.082 15H1.918a1.75 1.75 0 0 1-1.543-2.575L6.457 1.047ZM8 5a.75.75 0 0 0-.75.75v3.5a.75.75 0 0 0 1.5 0v-3.5A.75.75 0 0 0 8 5Zm0 7.75a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z"
              />
            </svg>
          {:else}
            <svg class="w-3 h-3 shrink-0" viewBox="0 0 16 16" focusable="false">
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
        </span>
        <span class="sr-only">({dot.label})</span>
      {/if}

      <span>{tab.label}</span>

      {#if tab.count !== undefined && tab.count !== null}
        <span
          class="inline-flex items-center justify-center px-1.5 py-0.5 rounded-full bg-subtle text-muted text-[11px] font-medium font-mono tabular-nums leading-none"
        >
          {tab.count}
        </span>
      {/if}
    </button>
  {/each}
</div>
