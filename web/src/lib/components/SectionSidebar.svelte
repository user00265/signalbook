<script>
  const BADGE_VARIANTS = {
    confirmed: 'bg-confirmed-bg text-confirmed',
    worked: 'bg-worked-bg text-worked',
    queued: 'bg-queued-bg text-queued',
    alert: 'bg-alert-bg text-alert',
    unworked: 'bg-subtle text-muted'
  };

  let {
    groups = [],
    active = '',
    ariaLabel = 'Section navigation',
    onSelect = () => {}
  } = $props();

  function selectItem(id) {
    if (typeof onSelect === 'function') {
      onSelect(id);
    }
  }

  function badgeClasses(variant, isActive) {
    if (variant && BADGE_VARIANTS[variant]) {
      return BADGE_VARIANTS[variant];
    }
    return isActive ? 'bg-surface/80 text-confirmed' : 'bg-subtle text-muted';
  }
</script>

<div class="w-full lg:w-60 shrink-0 lg:sticky lg:top-20">
  <div class="lg:hidden">
    <select
      class="select w-full"
      aria-label={ariaLabel}
      value={active}
      onchange={(e) => selectItem(e.currentTarget.value)}
    >
      {#each groups as group (group.label)}
        <optgroup label={group.label}>
          {#each group.items as item (item.id)}
            <option value={item.id}>
              {item.label}{item.badge !== undefined && item.badge !== null && item.badge !== ''
                ? ` (${item.badge})`
                : ''}
            </option>
          {/each}
        </optgroup>
      {/each}
    </select>
  </div>

  <nav
    aria-label={ariaLabel}
    class="hidden lg:flex lg:flex-col rounded-lg border border-border bg-surface p-2"
  >
    {#each groups as group, groupIndex (group.label)}
      <div
        class="text-xs font-semibold text-muted px-2.5 pb-1 {groupIndex === 0
          ? 'pt-1.5'
          : 'pt-3'}"
      >
        {group.label}
      </div>
      <div class="flex flex-col gap-0.5">
        {#each group.items as item (item.id)}
          {@const isActive = String(item.id) === String(active)}
          <button
            type="button"
            id={`tab-${item.id}`}
            aria-current={isActive ? 'page' : undefined}
            class="w-full flex items-center justify-between gap-2 text-left px-2.5 py-1.5 rounded-md text-sm transition-colors cursor-pointer border-0 {isActive
              ? 'bg-confirmed-bg text-confirmed font-semibold'
              : 'bg-transparent text-ink font-medium hover:bg-subtle'}"
            onclick={() => selectItem(item.id)}
          >
            <span class="truncate">{item.label}</span>
            {#if item.badge !== undefined && item.badge !== null && item.badge !== ''}
              <span
                class="inline-flex items-center justify-center px-1.5 py-0.5 rounded-full text-[11px] font-mono tabular-nums font-medium leading-none shrink-0 {badgeClasses(
                  item.badgeVariant,
                  isActive
                )}"
              >
                {item.badge}
              </span>
            {/if}
          </button>
        {/each}
      </div>
    {/each}
  </nav>
</div>
