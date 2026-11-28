<script>
  import { api } from '../lib/api.js';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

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

  let awardTabs = $derived(
    cards.map((card) => ({
      id: card.code,
      label: awardTabLabel(card.code),
      count: `${card.confirmed}/${card.target}`,
      title: `${card.name}: ${card.confirmed} confirmed of ${card.target}`
    }))
  );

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

<div class="flex flex-col gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-col gap-0.5 min-w-0">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Awards</h1>
      <p class="text-sm text-muted">
        {personalScope
          ? 'Combining all personal logbooks under your account. Club logbooks stay excluded.'
          : `Showing progress for ${activeLogbook?.name || 'the active logbook'} only.`}
      </p>
    </div>

    <div class="inline-flex flex-wrap items-center gap-2" role="group" aria-label="Logbook scope">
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
        All personal logbooks
      </button>
    </div>
  </div>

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
    <section class="card overflow-hidden" aria-label="Award progress">
      <div class="px-4 pt-2 bg-surface">
        <TabBar
          tabs={awardTabs}
          active={activeAwardCode}
          ariaLabel="Award programs"
          compact={true}
          onSelect={(id) => (activeAwardCode = id)}
        />
      </div>

      {#if activeCard}
        {@const confirmedPct = pctOfTarget(activeCard.confirmed, activeCard.target)}
        {@const workedPct = pctOfTarget(activeCard.worked, activeCard.target)}
        {@const qualified = activeCard.confirmed >= activeCard.target}
        <div
          id={`panel-${activeCard.code}`}
          role="tabpanel"
          aria-labelledby={`tab-${activeCard.code}`}
          class="card-body flex flex-col gap-4"
        >
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 class="text-lg font-semibold text-ink">{activeCard.name}</h2>
              <p class="text-sm text-muted">
                Target: {activeCard.target.toLocaleString()} confirmed {activeCard.unit}
              </p>
            </div>
            <StatusBadge
              variant={qualified ? 'confirmed' : 'worked'}
              label={qualified ? 'Target reached' : 'In progress'}
            />
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div class="px-4 py-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-0.5 text-sm">
              <span class="text-muted">Confirmed</span>
              <strong class="text-2xl font-bold leading-tight text-ink mono">
                {activeCard.confirmed.toLocaleString()}
              </strong>
              <span class="text-muted mono text-xs">{confirmedPct}% of target</span>
            </div>
            <div class="px-4 py-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-0.5 text-sm">
              <span class="text-muted">Worked</span>
              <strong class="text-2xl font-bold leading-tight text-ink mono">
                {activeCard.worked.toLocaleString()}
              </strong>
              <span class="text-muted mono text-xs">{workedPct}% of target</span>
            </div>
            <div class="px-4 py-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-0.5 text-sm">
              <span class="text-muted">Awaiting confirmation</span>
              <strong class="text-2xl font-bold leading-tight text-ink mono">
                {Math.max(0, activeCard.worked - activeCard.confirmed).toLocaleString()}
              </strong>
              <span class="text-muted text-xs">{activeCard.unit}</span>
            </div>
          </div>

          <div class="flex flex-col gap-2" aria-label={`${activeCard.name} progress`}>
            <div class="relative h-3 rounded-full bg-subtle border border-border-muted overflow-hidden">
              <div
                class="absolute inset-y-0 left-0 rounded-full bg-worked/55 transition-[width] duration-150"
                style={`width: ${workedPct}%`}
              ></div>
              <div
                class="absolute inset-y-0 left-0 rounded-full bg-confirmed transition-[width] duration-150"
                style={`width: ${confirmedPct}%`}
              ></div>
            </div>
            <div class="flex flex-wrap gap-2">
              <StatusBadge variant="confirmed" label={`Confirmed (${activeCard.confirmed})`} />
              <StatusBadge variant="worked" label={`Worked (${activeCard.worked})`} />
            </div>
          </div>
        </div>
      {/if}
    </section>

    <section class="card overflow-hidden" aria-label="Entity by band confirmation matrix">
      <div class="card-header">
        <div>
          <h2 class="card-title">{activeCard ? awardTabLabel(activeCard.code) : 'DXCC'} entity by band matrix</h2>
          <p class="card-subtitle">
            Each cell pairs a letter, symbol, and color so status never relies on color alone.
          </p>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <div>
            <label for="award-entity-search" class="sr-only">Filter entities</label>
            <input
              id="award-entity-search"
              type="search"
              class="input !w-auto !min-h-8 !py-1 !px-2.5 text-[13px]"
              placeholder="Filter entity or DXCC..."
              bind:value={matrixQuery}
            />
          </div>
          <label for="award-status-filter" class="sr-only">Filter by confirmation status</label>
          <select
            id="award-status-filter"
            class="select !w-auto !min-h-8 !py-1 !px-2.5 text-[13px]"
            bind:value={matrixFilter}
          >
            <option value="all">All entities</option>
            <option value="confirmed">Has confirmed</option>
            <option value="worked_only">Needs confirmation</option>
          </select>
        </div>
      </div>

      <div
        class="flex flex-wrap items-center gap-4 px-5 py-3 border-b border-border-muted bg-subtle text-[13px] text-muted"
        aria-label="Matrix symbol legend"
      >
        <span class="inline-flex items-center gap-2">
          <span
            class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-confirmed/35 bg-confirmed-bg text-confirmed font-mono text-xs font-semibold leading-tight"
            aria-hidden="true"
          >
            <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" focusable="false">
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

        <span class="inline-flex items-center gap-2">
          <span
            class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-worked/35 bg-worked-bg text-worked font-mono text-xs font-semibold leading-tight"
            aria-hidden="true"
          >
            <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" focusable="false">
              <circle cx="6" cy="6" r="3" fill="currentColor" />
            </svg>
            <span>W</span>
          </span>
          <span>Worked</span>
        </span>

        <span class="inline-flex items-center gap-2">
          <span
            class="inline-flex items-center justify-center min-w-9 px-1.5 py-0.5 rounded-sm border border-border-muted bg-unworked-bg text-unworked font-mono text-xs font-semibold leading-tight"
            aria-hidden="true"
          >
            -
          </span>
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
        <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
          <table class="data-table">
            <thead>
              <tr>
                <th scope="col">Entity</th>
                <th scope="col" class="num">DXCC</th>
                {#each bands as band}
                  <th scope="col" class="text-center mono">{band}</th>
                {/each}
                <th scope="col" class="num">Confirmed / Worked</th>
              </tr>
            </thead>
            <tbody>
              {#each filteredMatrix as row (row.key || row.dxcc || row.entity)}
                {@const totals = rowCounts(row)}
                <tr>
                  <td>
                    <span class="inline-flex items-center gap-2 font-medium">
                      <FlagIcon code={row.country_code} name={row.entity} />
                      <span>{row.entity}</span>
                    </span>
                  </td>
                  <td class="num text-muted">{row.dxcc > 0 ? row.dxcc : (row.key || '--')}</td>
                  {#each bands as band}
                    {@const state = row.bands?.[band] || 'none'}
                    <td class="text-center">
                      {#if state === 'confirmed'}
                        <span
                          class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-confirmed/35 bg-confirmed-bg text-confirmed font-mono text-xs font-semibold leading-tight"
                          title={`${row.entity} ${band}: Confirmed`}
                          aria-label={`${row.entity} ${band}: Confirmed`}
                        >
                          <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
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
                          class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-worked/35 bg-worked-bg text-worked font-mono text-xs font-semibold leading-tight"
                          title={`${row.entity} ${band}: Worked`}
                          aria-label={`${row.entity} ${band}: Worked`}
                        >
                          <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                            <circle cx="6" cy="6" r="3" fill="currentColor" />
                          </svg>
                          <span>W</span>
                        </span>
                      {:else}
                        <span
                          class="inline-flex items-center justify-center min-w-9 px-1.5 py-0.5 rounded-sm border border-border-muted bg-unworked-bg text-unworked font-mono text-xs font-semibold leading-tight"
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
