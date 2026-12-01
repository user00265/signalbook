<script>
  const STANDARD_BANDS = [
    '2190m',
    '630m',
    '160m',
    '80m',
    '60m',
    '40m',
    '30m',
    '20m',
    '17m',
    '15m',
    '12m',
    '10m',
    '6m',
    '4m',
    '2m',
    '1.25m',
    '70cm',
    '33cm',
    '23cm',
    '13cm',
    '9cm',
    '6cm',
    '3cm',
    '1.25cm'
  ];

  const HF_BANDS = ['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m'];
  const VHF_UHF_BANDS = ['6m', '4m', '2m', '1.25m', '70cm', '33cm', '23cm', '13cm'];

  let {
    selected = $bindable([]),
    idPrefix = 'bands',
    disabled = false
  } = $props();

  let selectedSet = $derived(
    new Set(
      (Array.isArray(selected) ? selected : [])
        .map((b) => String(b || '').trim().toLowerCase())
        .filter(Boolean)
    )
  );

  function toCanonicalList(set) {
    const out = STANDARD_BANDS.filter((band) => set.has(band));
    for (const extra of set) {
      if (!STANDARD_BANDS.includes(extra)) {
        out.push(extra);
      }
    }
    return out;
  }

  function toggleBand(band) {
    if (disabled) return;
    const next = new Set(selectedSet);
    if (next.has(band)) {
      next.delete(band);
    } else {
      next.add(band);
    }
    selected = toCanonicalList(next);
  }

  function selectGroup(group) {
    if (disabled) return;
    const next = new Set(selectedSet);
    for (const band of group) {
      next.add(band);
    }
    selected = toCanonicalList(next);
  }

  function clearAll() {
    if (disabled) return;
    selected = [];
  }
</script>

<div class="flex flex-col gap-2.5 p-3 border border-border rounded-md bg-surface {disabled ? 'opacity-60' : ''}">
  <div class="flex flex-wrap items-center justify-between gap-2">
    <span class="text-xs text-muted">
      {#if selectedSet.size === 0}
        No bands selected
      {:else if selectedSet.size === 1}
        1 band selected
      {:else}
        {selectedSet.size} bands selected
      {/if}
    </span>
    <div class="flex flex-wrap items-center gap-1.5">
      <button
        type="button"
        class="btn btn-sm"
        {disabled}
        onclick={() => selectGroup(HF_BANDS)}
      >
        All HF
      </button>
      <button
        type="button"
        class="btn btn-sm"
        {disabled}
        onclick={() => selectGroup(VHF_UHF_BANDS)}
      >
        VHF / UHF
      </button>
      <button
        type="button"
        class="btn btn-sm"
        disabled={disabled || selectedSet.size === 0}
        onclick={clearAll}
      >
        Clear
      </button>
    </div>
  </div>

  <div class="grid grid-cols-3 sm:grid-cols-5 md:grid-cols-6 gap-2">
    {#each STANDARD_BANDS as band (band)}
      {@const checked = selectedSet.has(band)}
      {@const inputId = `${idPrefix}-${band.replace(/[^a-z0-9]/gi, '_')}`}
      <label
        for={inputId}
        class="flex items-center gap-2 px-2.5 py-1.5 rounded-md border text-xs select-none transition-colors {disabled
          ? 'cursor-not-allowed'
          : 'cursor-pointer'} {checked
          ? 'border-accent bg-confirmed-bg/45 text-ink font-semibold'
          : 'border-border-muted bg-subtle/60 text-muted hover:border-border hover:text-ink'}"
      >
        <input
          id={inputId}
          type="checkbox"
          class="accent-[var(--accent)] shrink-0"
          {checked}
          {disabled}
          onchange={() => toggleBand(band)}
        />
        <span class="mono leading-none">{band}</span>
      </label>
    {/each}
  </div>
</div>
