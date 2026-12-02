<script>
  import { Circle, CircleCheck, CircleDot, Clock, TriangleAlert } from '@lucide/svelte';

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
  class="flex flex-wrap items-center gap-x-1 gap-y-0.5 border-b border-border"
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
      class="inline-flex items-center gap-1.5 whitespace-nowrap shrink-0 border-0 border-b-2 bg-transparent cursor-pointer transition-colors {compact
        ? 'px-2.5 py-1.5 text-xs'
        : 'px-3 py-2 text-sm'} {isActive
        ? 'border-accent text-ink font-semibold'
        : 'border-transparent text-muted font-medium hover:text-ink hover:border-border'}"
      onclick={() => selectTab(tab.id)}
    >
      {#if dot}
        <span class="inline-flex items-center {dot.colorClass}" aria-hidden="true">
          {#if tab.dotVariant === 'confirmed'}
            <CircleCheck class="w-3 h-3 shrink-0" aria-hidden="true" />
          {:else if tab.dotVariant === 'worked'}
            <CircleDot class="w-3 h-3 shrink-0" aria-hidden="true" />
          {:else if tab.dotVariant === 'queued'}
            <Clock class="w-3 h-3 shrink-0" aria-hidden="true" />
          {:else if tab.dotVariant === 'alert'}
            <TriangleAlert class="w-3 h-3 shrink-0" aria-hidden="true" />
          {:else}
            <Circle class="w-3 h-3 shrink-0" aria-hidden="true" />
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
