<script>
  import { api } from '../lib/api.js';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    activeLogbook = null,
    personalScope = $bindable(false),
    initialProgram = 'DXCC',
    navigationNonce = 0
  } = $props();

  const AWARD_ORDER = [
    'DXCC', 'WAS', 'VUCC', 'IOTA', 'SOTA', 'POTA',
    'WAZ', 'WPX', 'DOK', 'WWFF', 'CQ', 'RDA', 'AMSAT_ROVER'
  ];

  function awardTabLabel(code) {
    if (code === 'AMSAT_ROVER') return 'AMSAT Rover';
    return code;
  }

  let loading = $state(true);
  let error = $state('');
  let awardsData = $state(null);

  let activeAwardCode = $state('DXCC');
  let matrixQuery = $state('');
  let matrixFilter = $state('all'); // 'all' | 'confirmed' | 'worked_only'

  $effect(() => {
    const _n = navigationNonce;
    if (initialProgram && AWARD_ORDER.includes(initialProgram)) {
      activeAwardCode = initialProgram;
    }
  });

  async function loadAwards(signal) {
    loading = true;
    error = '';
    try {
      awardsData = await api.get('/awards', {
        signal,
        query: {
          personal_scope: personalScope ? 'true' : 'false',
          logbook_id: personalScope ? undefined : activeLogbook?.id,
          program: activeAwardCode.toLowerCase()
        }
      });
    } catch (err) {
      if (err?.name === 'AbortError') return;
      error = err instanceof Error ? err.message : 'Unable to load award progress.';
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const _lb = activeLogbook?.id;
    const _scope = personalScope;
    const _program = activeAwardCode;
    const controller = new AbortController();
    loadAwards(controller.signal);
    return () => controller.abort();
  });

  let cards = $derived.by(() => {
    const list = awardsData?.cards || [];
    const byCode = new Map(list.map((c) => [c.code, c]));
    return AWARD_ORDER.map((code) => byCode.get(code)).filter(Boolean);
  });

  let activeCard = $derived(
    cards.find((c) => c.code === activeAwardCode) || cards[0] || null
  );

  let bands = $derived(awardsData?.bands || []);

  let filteredMatrix = $derived.by(() => {
    const rows = awardsData?.matrix || [];
    const q = matrixQuery.trim().toLowerCase();

    return rows.filter((row) => {
      if (q) {
        const nameMatch = String(row.entity || '').toLowerCase().includes(q);
        const keyMatch = String(row.key || '').toLowerCase().includes(q);
        const dxccMatch = String(row.dxcc || '').includes(q);
        if (!nameMatch && !keyMatch && !dxccMatch) return false;
      }

      const values = bands.map((b) => row.bands?.[b] || 'none');
      if (matrixFilter === 'confirmed') {
        return values.some((v) => v === 'confirmed');
      }
      if (matrixFilter === 'worked_only') {
        return values.some((v) => v === 'worked') && !values.every((v) => v === 'confirmed');
      }
      return true;
    });
  });

  function pctOfTarget(value, target) {
    if (!target || target <= 0) return 0;
    return Math.min(100, Math.round((Number(value || 0) / target) * 100));
  }

  function rowCounts(row) {
    let confirmed = 0;
    let worked = 0;
    for (const band of bands) {
      const state = row.bands?.[band] || 'none';
      if (state === 'confirmed') {
        confirmed += 1;
        worked += 1;
      } else if (state === 'worked') {
        worked += 1;
      }
    }
    return { confirmed, worked };
  }
</script>

<div class="awards-page">
  <!-- Scope selector -->
  <section class="card scope-bar" aria-label="Award calculation scope">
    <div class="scope-copy">
      <h2 class="card-title">Award scope</h2>
      <p class="card-subtitle">
        {personalScope
          ? 'Combining all personal logbooks under your account. Club logbooks stay excluded.'
          : `Showing progress for ${activeLogbook?.name || 'the active logbook'} only.`}
      </p>
    </div>

    <div class="scope-toggle" role="group" aria-label="Logbook scope">
      <button
        type="button"
        class="btn btn-sm"
        class:btn-primary={!personalScope}
        aria-pressed={!personalScope}
        onclick={() => (personalScope = false)}
      >
        Current logbook
      </button>
      <button
        type="button"
        class="btn btn-sm"
        class:btn-primary={personalScope}
        aria-pressed={personalScope}
        onclick={() => (personalScope = true)}
      >
        All personal logbooks (excluding clubs)
      </button>
    </div>
  </section>

  {#if loading && !awardsData}
    <StateBox
      state="loading"
      title="Loading award progress"
      message="Calculating worked and confirmed totals across your logbook."
    />
  {:else if error}
    <StateBox
      state="error"
      title="Could not load awards"
      message={error}
      onRetry={() => loadAwards()}
    />
  {:else if cards.length === 0}
    <StateBox
      state="empty"
      title="No award data available"
      message="Log contacts with DXCC, state, grid, or reference details to track awards."
    />
  {:else}
    <!-- Award selector tabs -->
    <section class="card" aria-label="Award selector">
      <div class="award-tabs-wrap">
        <div class="tabs award-tabs" role="tablist" aria-label="Awards">
          {#each cards as card (card.code)}
            <button
              type="button"
              role="tab"
              id={`tab-award-${card.code}`}
              class="tab-btn"
              aria-selected={activeAwardCode === card.code}
              aria-controls="panel-award-detail"
              onclick={() => (activeAwardCode = card.code)}
            >
              <span>{awardTabLabel(card.code)}</span>
              <span class="tab-count mono">{card.confirmed}/{card.target}</span>
            </button>
          {/each}
        </div>
      </div>

      {#if activeCard}
        {@const confirmedPct = pctOfTarget(activeCard.confirmed, activeCard.target)}
        {@const workedPct = pctOfTarget(activeCard.worked, activeCard.target)}
        {@const qualified = activeCard.confirmed >= activeCard.target}
        <div
          id="panel-award-detail"
          role="tabpanel"
          aria-labelledby={`tab-award-${activeCard.code}`}
          class="card-body featured-award"
        >
          <div class="featured-head">
            <div>
              <h2 class="featured-title">{activeCard.name}</h2>
              <p class="muted">
                Target: {activeCard.target.toLocaleString()} confirmed {activeCard.unit}
              </p>
            </div>
            <StatusBadge
              variant={qualified ? 'confirmed' : 'worked'}
              label={qualified ? 'Target reached' : 'In progress'}
            />
          </div>

          <div class="featured-metrics">
            <div class="metric-block">
              <span class="muted">Confirmed</span>
              <strong class="metric-num mono">{activeCard.confirmed.toLocaleString()}</strong>
              <span class="muted mono">{confirmedPct}% of target</span>
            </div>
            <div class="metric-block">
              <span class="muted">Worked</span>
              <strong class="metric-num mono">{activeCard.worked.toLocaleString()}</strong>
              <span class="muted mono">{workedPct}% of target</span>
            </div>
            <div class="metric-block">
              <span class="muted">Awaiting confirmation</span>
              <strong class="metric-num mono">
                {Math.max(0, activeCard.worked - activeCard.confirmed).toLocaleString()}
              </strong>
              <span class="muted">{activeCard.unit}</span>
            </div>
          </div>

          <div class="dual-progress" aria-label={`${activeCard.name} progress`}>
            <div class="dual-track">
              <div class="dual-worked" style={`width: ${workedPct}%`}></div>
              <div class="dual-confirmed" style={`width: ${confirmedPct}%`}></div>
            </div>
            <div class="progress-legend">
              <StatusBadge variant="confirmed" label={`Confirmed (${activeCard.confirmed})`} />
              <StatusBadge variant="worked" label={`Worked (${activeCard.worked})`} />
            </div>
          </div>
        </div>
      {/if}
    </section>

    <!-- All award summary cards -->
    <section aria-label="All award progress cards">
      <div class="award-cards-grid">
        {#each cards as card (card.code)}
          {@const confirmedPct = pctOfTarget(card.confirmed, card.target)}
          {@const workedPct = pctOfTarget(card.worked, card.target)}
          <button
            type="button"
            class="card award-card"
            class:selected={activeAwardCode === card.code}
            onclick={() => (activeAwardCode = card.code)}
          >
            <div class="award-card-head">
              <span class="award-code mono">{awardTabLabel(card.code)}</span>
              <span class="award-target mono muted">
                {card.confirmed}/{card.target}
              </span>
            </div>
            <div class="award-card-name">{card.name}</div>
            <div class="dual-track dual-track-sm" aria-hidden="true">
              <div class="dual-worked" style={`width: ${workedPct}%`}></div>
              <div class="dual-confirmed" style={`width: ${confirmedPct}%`}></div>
            </div>
            <div class="award-card-counts">
              <span class="mono">Confirmed {card.confirmed}</span>
              <span class="mono muted">Worked {card.worked}</span>
            </div>
          </button>
        {/each}
      </div>
    </section>

    <!-- Wavelog-style Entity x Band matrix -->
    <section class="card" aria-label="Entity by band confirmation matrix">
      <div class="card-header">
        <div>
          <h2 class="card-title">{activeCard ? awardTabLabel(activeCard.code) : 'DXCC'} entity by band matrix</h2>
          <p class="card-subtitle">
            Each cell pairs a letter, symbol, and color so status never relies on color alone.
          </p>
        </div>

        <div class="matrix-controls">
          <div class="matrix-search">
            <label for="award-entity-search" class="sr-only">Filter entities</label>
            <input
              id="award-entity-search"
              type="search"
              class="input input-compact"
              placeholder="Filter entity or DXCC..."
              bind:value={matrixQuery}
            />
          </div>
          <label for="award-status-filter" class="sr-only">Filter by confirmation status</label>
          <select id="award-status-filter" class="select select-compact" bind:value={matrixFilter}>
            <option value="all">All entities</option>
            <option value="confirmed">Has confirmed</option>
            <option value="worked_only">Needs confirmation</option>
          </select>
        </div>
      </div>

      <div class="matrix-legend-bar" aria-label="Matrix symbol legend">
        <span class="matrix-legend-item">
          <span class="matrix-pill pill-confirmed" aria-hidden="true">
            <svg viewBox="0 0 12 12" focusable="false">
              <path
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
                d="M2.2 6.2 4.8 8.8 9.8 3.2"
              />
            </svg>
            <span>C</span>
          </span>
          <span>Confirmed</span>
        </span>

        <span class="matrix-legend-item">
          <span class="matrix-pill pill-worked" aria-hidden="true">
            <svg viewBox="0 0 12 12" focusable="false">
              <circle cx="6" cy="6" r="3" fill="currentColor" />
            </svg>
            <span>W</span>
          </span>
          <span>Worked</span>
        </span>

        <span class="matrix-legend-item">
          <span class="matrix-pill pill-none" aria-hidden="true">-</span>
          <span>Unworked</span>
        </span>
      </div>

      {#if filteredMatrix.length === 0}
        <div class="card-body">
          <StateBox
            state="empty"
            title="No matching entities"
            message="Adjust the search text or status filter to view more rows."
          />
        </div>
      {:else}
        <div class="table-wrap matrix-table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th scope="col">Entity</th>
                <th scope="col" class="num">DXCC</th>
                {#each bands as band}
                  <th scope="col" class="band-col mono">{band}</th>
                {/each}
                <th scope="col" class="num">Confirmed / Worked</th>
              </tr>
            </thead>
            <tbody>
              {#each filteredMatrix as row (row.key || row.dxcc || row.entity)}
                {@const totals = rowCounts(row)}
                <tr>
                  <td>
                    <span class="entity-cell">
                      <FlagIcon code={row.country_code} name={row.entity} />
                      <span>{row.entity}</span>
                    </span>
                  </td>
                  <td class="num muted">{row.dxcc > 0 ? row.dxcc : (row.key || '--')}</td>
                  {#each bands as band}
                    {@const state = row.bands?.[band] || 'none'}
                    <td class="band-col">
                      {#if state === 'confirmed'}
                        <span
                          class="matrix-pill pill-confirmed"
                          title={`${row.entity} ${band}: Confirmed`}
                          aria-label={`${row.entity} ${band}: Confirmed`}
                        >
                          <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                            <path
                              fill="none"
                              stroke="currentColor"
                              stroke-width="1.8"
                              stroke-linecap="round"
                              stroke-linejoin="round"
                              d="M2.2 6.2 4.8 8.8 9.8 3.2"
                            />
                          </svg>
                          <span>C</span>
                        </span>
                      {:else if state === 'worked'}
                        <span
                          class="matrix-pill pill-worked"
                          title={`${row.entity} ${band}: Worked`}
                          aria-label={`${row.entity} ${band}: Worked`}
                        >
                          <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                            <circle cx="6" cy="6" r="3" fill="currentColor" />
                          </svg>
                          <span>W</span>
                        </span>
                      {:else}
                        <span
                          class="matrix-pill pill-none"
                          title={`${row.entity} ${band}: Unworked`}
                          aria-label={`${row.entity} ${band}: Unworked`}
                        >
                          -
                        </span>
                      {/if}
                    </td>
                  {/each}
                  <td class="num">
                    {totals.confirmed} / {totals.worked}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>
  {/if}
</div>

<style>
  .awards-page {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .scope-bar {
    padding: var(--space-4) var(--space-5);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .scope-toggle {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .award-tabs-wrap {
    padding: var(--space-2) var(--space-4) 0;
    border-bottom: 1px solid var(--border-default);
    overflow-x: auto;
  }

  .award-tabs {
    border-bottom: none;
    flex-wrap: nowrap;
  }

  .tab-count {
    font-size: 0.75rem;
    color: var(--text-secondary);
    padding: 0.0625rem 0.375rem;
    border-radius: 999px;
    background-color: var(--bg-subtle);
  }

  .featured-award {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .featured-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .featured-title {
    font-size: 1.25rem;
  }

  .featured-metrics {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--space-4);
  }

  .metric-block {
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 0.875rem;
  }

  .metric-num {
    font-size: 1.5rem;
    font-weight: 700;
    line-height: 1.2;
  }

  .dual-progress {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .dual-track {
    position: relative;
    height: 12px;
    border-radius: 999px;
    background-color: var(--bg-subtle);
    border: 1px solid var(--border-muted);
    overflow: hidden;
  }

  .dual-track-sm {
    height: 8px;
  }

  .dual-worked,
  .dual-confirmed {
    position: absolute;
    top: 0;
    left: 0;
    bottom: 0;
    border-radius: 999px;
    transition: width var(--transition-fast);
  }

  .dual-worked {
    background-color: var(--status-worked);
    opacity: 0.55;
  }

  .dual-confirmed {
    background-color: var(--status-confirmed);
  }

  .progress-legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .award-cards-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
    gap: var(--space-3);
  }

  .award-card {
    padding: var(--space-4);
    text-align: left;
    font-family: var(--font-sans);
    color: var(--text-primary);
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    transition: border-color var(--transition-fast), background-color var(--transition-fast);
  }

  .award-card:hover {
    border-color: var(--text-secondary);
  }

  .award-card.selected {
    border-color: var(--status-confirmed);
    background-color: color-mix(in srgb, var(--status-confirmed-bg) 45%, var(--bg-surface));
  }

  .award-card-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .award-code {
    font-weight: 700;
    font-size: 0.9375rem;
  }

  .award-target {
    font-size: 0.8125rem;
  }

  .award-card-name {
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .award-card-counts {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 0.75rem;
  }

  .matrix-controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .input-compact,
  .select-compact {
    min-height: 32px;
    padding: 0.25rem 0.625rem;
    font-size: 0.8125rem;
    width: auto;
  }

  .matrix-legend-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-4);
    padding: var(--space-3) var(--space-5);
    border-bottom: 1px solid var(--border-muted);
    background-color: var(--bg-subtle);
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .matrix-legend-item {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }

  .matrix-table-wrap {
    border: none;
    border-radius: 0 0 var(--radius-lg) var(--radius-lg);
  }

  .entity-cell {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-weight: 500;
  }

  .band-col {
    text-align: center;
  }

  .matrix-pill {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.1875rem;
    min-width: 36px;
    padding: 0.125rem 0.375rem;
    border-radius: var(--radius-sm);
    border: 1px solid transparent;
    font-family: var(--font-mono);
    font-size: 0.75rem;
    font-weight: 600;
    line-height: 1.3;
  }

  .matrix-pill svg {
    width: 11px;
    height: 11px;
    flex-shrink: 0;
  }

  .pill-confirmed {
    color: var(--status-confirmed);
    background-color: var(--status-confirmed-bg);
    border-color: color-mix(in srgb, var(--status-confirmed) 35%, transparent);
  }

  .pill-worked {
    color: var(--status-worked);
    background-color: var(--status-worked-bg);
    border-color: color-mix(in srgb, var(--status-worked) 35%, transparent);
  }

  .pill-none {
    color: var(--status-unworked);
    background-color: var(--status-unworked-bg);
    border-color: var(--border-muted);
  }

  @media (max-width: 720px) {
    .featured-metrics {
      grid-template-columns: 1fr;
    }
  }
</style>
