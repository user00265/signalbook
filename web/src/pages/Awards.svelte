<script>
  import { Check, CircleDot } from '@lucide/svelte';
  import { api } from '../lib/api.js';
  import { formatNumber } from '../lib/format.js';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    activeLogbook = null,
    personalScope = $bindable(false),
    initialProgram = 'DXCC',
    navigationNonce = 0,
    displayPrefs = null
  } = $props();

  function fmtNum(val) {
    return formatNumber(val, displayPrefs?.units);
  }

  const AWARD_GROUPS = [
    { id: 'core', label: 'Core', codes: ['DXCC', 'WAS', 'VUCC', 'WAZ', 'WPX'] },
    { id: 'portable-islands', label: 'Portable & islands', codes: ['POTA', 'SOTA', 'WWFF', 'IOTA'] },
    { id: 'regional-satellite', label: 'Regional & satellite', codes: ['DOK', 'CQ', 'RDA', 'AMSAT_ROVER'] }
  ];

  const AWARD_ORDER = AWARD_GROUPS.flatMap((group) => group.codes);

  const AWARD_ADIF_INFO = {
    DXCC: {
      summary: 'ARRL DX Century Club credits unique DXCC entities confirmed via LoTW or paper QSL.',
      fields: ['DXCC', 'BAND', 'MODE', 'QSL_RCVD', 'LOTW_QSL_RCVD']
    },
    WAS: {
      summary: 'Worked All States tracks all 50 US states across DXCC entities 291, 110, and 6.',
      fields: ['STATE', 'DXCC', 'BAND', 'QSL_RCVD', 'LOTW_QSL_RCVD']
    },
    VUCC: {
      summary: 'VHF/UHF Century Club counts confirmed four-character Maidenhead grid locators on 6m and above.',
      fields: ['GRIDSQUARE', 'VUCC_GRIDS', 'BAND', 'LOTW_QSL_RCVD']
    },
    IOTA: {
      summary: 'Islands on the Air tracks confirmed island group references by continent and number.',
      fields: ['IOTA', 'BAND', 'QSL_RCVD', 'LOTW_QSL_RCVD']
    },
    SOTA: {
      summary: 'Summits on the Air tracks worked and confirmed mountain summit references.',
      fields: ['SOTA_REF', 'MY_SOTA_REF', 'BAND', 'MODE']
    },
    POTA: {
      summary: 'Parks on the Air credits unique park references worked as hunter or activator.',
      fields: ['POTA_REF', 'MY_POTA_REF', 'SIG', 'SIG_INFO']
    },
    WAZ: {
      summary: 'CQ Worked All Zones tracks all 40 CQ magazine geographic zones.',
      fields: ['CQZ', 'BAND', 'MODE', 'QSL_RCVD', 'LOTW_QSL_RCVD']
    },
    WPX: {
      summary: 'CQ WPX counts unique amateur radio callsign prefixes worked and confirmed.',
      fields: ['CALL', 'PFX', 'BAND', 'LOTW_QSL_RCVD']
    },
    DOK: {
      summary: 'DARC Ortsverband (DOK) award tracks German local club district codes.',
      fields: ['DARC_DOK', 'DXCC', 'BAND', 'QSL_RCVD']
    },
    WWFF: {
      summary: 'World Wide Flora and Fauna tracks protected nature reserve references.',
      fields: ['WWFF_REF', 'MY_WWFF_REF', 'SIG', 'SIG_INFO']
    },
    CQ: {
      summary: 'CQ DX Marathon scores annual unique DXCC entities plus CQ zones worked.',
      fields: ['DXCC', 'CQZ', 'QSO_DATE', 'BAND']
    },
    RDA: {
      summary: 'Russian Districts Award tracks confirmed oblast and district subdivisions.',
      fields: ['CNTY', 'STATE', 'DXCC', 'QSL_RCVD']
    },
    AMSAT_ROVER: {
      summary: 'AMSAT GridMaster and Rover awards track confirmed four-character satellite grids.',
      fields: ['PROP_MODE', 'SAT_NAME', 'GRIDSQUARE', 'MY_GRIDSQUARE']
    }
  };

  const STATUS_PRESETS = [
    { id: 'all', label: 'All' },
    { id: 'confirmed', label: 'Confirmed only' },
    { id: 'worked_only', label: 'Worked only' },
    { id: 'unworked', label: 'Unworked' }
  ];

  const BAND_GROUPS = [
    { id: 'all', label: 'All bands' },
    { id: 'hf', label: 'HF' },
    { id: 'vhf', label: 'VHF/UHF' },
    { id: 'sat', label: 'SAT' }
  ];

  const HF_BANDS = new Set(['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m']);
  const VHF_BANDS = new Set(['6m', '4m', '2m', '1.25m', '70cm', '33cm', '23cm', '13cm']);
  const SAT_BANDS = new Set(['SAT', 'sat', '2m', '70cm', '13cm']);

  const TIER_TRACKS = {
    POTA: [
      { name: 'Bronze', target: 10 },
      { name: 'Silver', target: 25 },
      { name: 'Gold', target: 50 },
      { name: 'Platinum', target: 100 },
      { name: 'Diamond', target: 250 },
      { name: 'Sapphire', target: 500 }
    ],
    SOTA: [
      { name: 'Bronze', target: 10 },
      { name: 'Silver', target: 25 },
      { name: 'Gold', target: 50 },
      { name: 'Platinum', target: 100 },
      { name: 'Shack Sloth', target: 1000 }
    ]
  };

  const GRID_ENDORSEMENTS = {
    VUCC: [100, 125, 150, 200, 250, 300],
    AMSAT_ROVER: [25, 50, 100, 150, 200]
  };

  function awardTabLabel(code) {
    if (code === 'AMSAT_ROVER') return 'AMSAT Rover';
    return code;
  }

  let loading = $state(true);
  let error = $state('');
  let awardsData = $state(null);

  let activeAwardCode = $state('DXCC');
  let awardView = $state('matrix'); // 'matrix' | 'progress'
  let infoOpen = $state(false);
  let filtersOpen = $state(false);
  let matrixQuery = $state('');
  let matrixFilter = $state('all'); // 'all' | 'confirmed' | 'worked_only' | 'unworked'
  let bandGroup = $state('all'); // 'all' | 'hf' | 'vhf' | 'sat'

  $effect(() => {
    const _n = navigationNonce;
    if (
      initialProgram &&
      (AWARD_ORDER.includes(initialProgram) || cards.some((c) => c.code === initialProgram))
    ) {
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
    const known = new Set(AWARD_ORDER);
    const ordered = AWARD_ORDER.map((code) => byCode.get(code)).filter(Boolean);
    const extras = list.filter((c) => c?.code && !known.has(c.code));
    return [...ordered, ...extras];
  });

  let groupedAwardCards = $derived.by(() => {
    const byCode = new Map(cards.map((c) => [c.code, c]));
    const known = new Set();
    const groups = AWARD_GROUPS.map((group) => {
      const items = group.codes
        .map((code) => {
          known.add(code);
          return byCode.get(code);
        })
        .filter(Boolean);
      return { id: group.id, label: group.label, items };
    }).filter((group) => group.items.length > 0);

    const extras = cards.filter((c) => !known.has(c.code));
    if (extras.length > 0) {
      groups.push({ id: 'other', label: 'Other programs', items: extras });
    }
    return groups;
  });

  let activeCard = $derived(
    cards.find((c) => c.code === activeAwardCode) || cards[0] || null
  );

  let activeAdifInfo = $derived(
    AWARD_ADIF_INFO[activeCard?.code || activeAwardCode] || AWARD_ADIF_INFO.DXCC
  );

  let bands = $derived(awardsData?.bands || []);

  let visibleBands = $derived.by(() => {
    if (bandGroup === 'all') return bands;
    if (bandGroup === 'hf') return bands.filter((b) => HF_BANDS.has(b));
    if (bandGroup === 'vhf') return bands.filter((b) => VHF_BANDS.has(b));
    if (bandGroup === 'sat') {
      const satMatches = bands.filter((b) => SAT_BANDS.has(b));
      return satMatches.length > 0 ? satMatches : bands;
    }
    return bands;
  });

  let activeFilterCount = $derived.by(() => {
    let count = 0;
    if (matrixQuery.trim()) count += 1;
    if (matrixFilter !== 'all') count += 1;
    if (bandGroup !== 'all') count += 1;
    return count;
  });

  function resetMatrixFilters() {
    matrixQuery = '';
    matrixFilter = 'all';
    bandGroup = 'all';
  }

  let filteredMatrix = $derived.by(() => {
    const rows = awardsData?.matrix || [];
    const q = matrixQuery.trim().toLowerCase();
    const checkBands = visibleBands.length > 0 ? visibleBands : bands;

    return rows.filter((row) => {
      if (q) {
        const nameMatch = String(row.entity || '').toLowerCase().includes(q);
        const keyMatch = String(row.key || '').toLowerCase().includes(q);
        const dxccMatch = String(row.dxcc || '').includes(q);
        if (!nameMatch && !keyMatch && !dxccMatch) return false;
      }

      const values = checkBands.map((b) => row.bands?.[b] || 'none');
      if (matrixFilter === 'confirmed') {
        return values.some((v) => v === 'confirmed');
      }
      if (matrixFilter === 'worked_only') {
        return values.some((v) => v === 'worked') && !values.some((v) => v === 'confirmed');
      }
      if (matrixFilter === 'unworked') {
        return values.every((v) => v === 'none');
      }
      return true;
    });
  });

  let matrixFooterTotals = $derived.by(() => {
    const perBand = {};
    let totalWorkedSlots = 0;
    let totalConfirmedSlots = 0;

    for (const band of visibleBands) {
      perBand[band] = { worked: 0, confirmed: 0 };
    }

    for (const row of filteredMatrix) {
      for (const band of visibleBands) {
        const state = row.bands?.[band] || 'none';
        if (state === 'confirmed') {
          perBand[band].confirmed += 1;
          perBand[band].worked += 1;
          totalConfirmedSlots += 1;
          totalWorkedSlots += 1;
        } else if (state === 'worked') {
          perBand[band].worked += 1;
          totalWorkedSlots += 1;
        }
      }
    }

    return { perBand, totalWorkedSlots, totalConfirmedSlots };
  });

  let tierCallout = $derived.by(() => {
    if (!activeCard) return null;
    const tiers = TIER_TRACKS[activeCard.code];
    if (!tiers) return null;

    const count = Number(activeCard.confirmed || 0);
    let currentTier = null;
    let nextTier = null;
    for (const tier of tiers) {
      if (count >= tier.target) {
        currentTier = tier;
      } else if (!nextTier) {
        nextTier = tier;
      }
    }

    const nextTarget = nextTier ? nextTier.target : tiers[tiers.length - 1].target;
    const remaining = nextTier ? Math.max(0, nextTier.target - count) : 0;
    const pct = nextTarget > 0 ? Math.min(100, Math.round((count / nextTarget) * 100)) : 100;

    return {
      program: activeCard.code,
      tiers,
      count,
      currentTier,
      nextTier,
      remaining,
      pct
    };
  });

  let gridCallout = $derived.by(() => {
    if (!activeCard) return null;
    const steps = GRID_ENDORSEMENTS[activeCard.code];
    if (!steps) return null;

    const confirmed = Number(activeCard.confirmed || 0);
    const worked = Number(activeCard.worked || 0);
    const nextStep = steps.find((s) => s > confirmed) || steps[steps.length - 1];
    const remaining = Math.max(0, nextStep - confirmed);
    const pct = nextStep > 0 ? Math.min(100, Math.round((confirmed / nextStep) * 100)) : 100;

    return {
      program: awardTabLabel(activeCard.code),
      confirmed,
      worked,
      unconfirmed: Math.max(0, worked - confirmed),
      steps,
      nextStep,
      remaining,
      pct
    };
  });

  function pctOfTarget(value, target) {
    if (!target || target <= 0) return 0;
    return Math.min(100, Math.round((Number(value || 0) / target) * 100));
  }

  function rowCounts(row) {
    let confirmed = 0;
    let worked = 0;
    for (const band of visibleBands) {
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
      <div
        class="px-4 py-3 border-b border-border bg-subtle/40 flex flex-wrap items-start gap-x-6 gap-y-3"
        role="tablist"
        aria-label="Award programs"
      >
        {#each groupedAwardCards as group (group.id)}
          <div class="flex flex-col gap-1.5 min-w-0">
            <span class="text-xs font-semibold text-muted">{group.label}</span>
            <div class="flex flex-wrap items-center gap-1.5">
              {#each group.items as card (card.code)}
                {@const isActive = card.code === activeAwardCode}
                <button
                  type="button"
                  role="tab"
                  id={`tab-${card.code}`}
                  aria-selected={isActive}
                  aria-controls={`panel-${card.code}`}
                  title={`${card.name}: ${card.confirmed} confirmed of ${card.target}`}
                  class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs whitespace-nowrap transition-colors cursor-pointer {isActive
                    ? 'bg-confirmed-bg border-confirmed/40 text-confirmed font-semibold'
                    : 'bg-surface border-border text-ink font-medium hover:bg-subtle'}"
                  onclick={() => (activeAwardCode = card.code)}
                >
                  <span>{awardTabLabel(card.code)}</span>
                  <span
                    class="inline-flex items-center justify-center px-1.5 py-0.5 rounded-full text-[11px] font-mono tabular-nums font-medium leading-none {isActive
                      ? 'bg-surface/80 text-confirmed'
                      : 'bg-subtle text-muted'}"
                  >
                    {card.confirmed}/{card.target}
                  </span>
                </button>
              {/each}
            </div>
          </div>
        {/each}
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
                Target: {fmtNum(activeCard.target)} confirmed {activeCard.unit}
              </p>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <div
                class="inline-flex rounded-md border border-border bg-subtle p-0.5"
                role="group"
                aria-label="Award view"
              >
                <button
                  type="button"
                  aria-pressed={awardView === 'matrix'}
                  class="px-2.5 py-1 rounded-sm text-xs font-medium cursor-pointer transition-colors {awardView === 'matrix'
                    ? 'bg-surface text-ink font-semibold shadow-xs'
                    : 'bg-transparent text-muted hover:text-ink'}"
                  onclick={() => (awardView = 'matrix')}
                >
                  Matrix
                </button>
                <button
                  type="button"
                  aria-pressed={awardView === 'progress'}
                  class="px-2.5 py-1 rounded-sm text-xs font-medium cursor-pointer transition-colors {awardView === 'progress'
                    ? 'bg-surface text-ink font-semibold shadow-xs'
                    : 'bg-transparent text-muted hover:text-ink'}"
                  onclick={() => (awardView = 'progress')}
                >
                  Progress
                </button>
              </div>

              <button
                type="button"
                class="btn btn-sm"
                aria-expanded={infoOpen}
                aria-controls="award-adif-info"
                onclick={() => (infoOpen = !infoOpen)}
              >
                Award info
              </button>

              <StatusBadge
                variant={qualified ? 'confirmed' : 'worked'}
                label={qualified ? 'Target reached' : 'In progress'}
              />
            </div>
          </div>

          {#if infoOpen}
            <div
              id="award-adif-info"
              class="px-4 py-3 rounded-md border border-border-muted bg-subtle text-sm flex flex-col gap-2"
            >
              <p class="text-ink">{activeAdifInfo.summary}</p>
              <div class="flex flex-wrap items-center gap-1.5 text-xs text-muted">
                <span class="font-medium">ADIF fields evaluated:</span>
                {#each activeAdifInfo.fields as field}
                  <code class="px-1.5 py-0.5 rounded-sm bg-surface border border-border text-ink mono">
                    {field}
                  </code>
                {/each}
              </div>
            </div>
          {/if}

          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div class="px-4 py-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-0.5 text-sm">
              <span class="text-muted">Confirmed</span>
              <strong class="text-2xl font-bold leading-tight text-ink mono">
                {fmtNum(activeCard.confirmed)}
              </strong>
              <span class="text-muted mono text-xs">{confirmedPct}% of target</span>
            </div>
            <div class="px-4 py-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-0.5 text-sm">
              <span class="text-muted">Worked</span>
              <strong class="text-2xl font-bold leading-tight text-ink mono">
                {fmtNum(activeCard.worked)}
              </strong>
              <span class="text-muted mono text-xs">{workedPct}% of target</span>
            </div>
            <div class="px-4 py-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-0.5 text-sm">
              <span class="text-muted">Awaiting confirmation</span>
              <strong class="text-2xl font-bold leading-tight text-ink mono">
                {fmtNum(Math.max(0, activeCard.worked - activeCard.confirmed))}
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

          {#if tierCallout}
            <div
              class="p-4 rounded-md border border-confirmed/35 bg-confirmed-bg/40 flex flex-col gap-3"
              aria-label={`${tierCallout.program} tier milestones`}
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex flex-col gap-0.5">
                  <span class="text-sm font-semibold text-ink">
                    {tierCallout.program} milestone tiers
                  </span>
                  <span class="text-xs text-muted">
                    {#if tierCallout.nextTier}
                      {fmtNum(tierCallout.remaining)} more confirmed {activeCard.unit} to reach {tierCallout.nextTier.name} ({tierCallout.nextTier.target})
                    {:else}
                      Highest milestone tier reached ({fmtNum(tierCallout.count)} confirmed)
                    {/if}
                  </span>
                </div>
                {#if tierCallout.currentTier}
                  <StatusBadge variant="confirmed" label={`Current: ${tierCallout.currentTier.name}`} />
                {:else}
                  <StatusBadge variant="worked" label={`Next: ${tierCallout.tiers[0].name}`} />
                {/if}
              </div>

              <div class="flex flex-wrap gap-1.5">
                {#each tierCallout.tiers as tier (tier.name)}
                  {@const reached = tierCallout.count >= tier.target}
                  <span
                    class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs font-medium {reached
                      ? 'bg-confirmed-bg border-confirmed/40 text-confirmed font-semibold'
                      : 'bg-surface border-border text-muted'}"
                  >
                    <span>{tier.name}</span>
                    <span class="mono">{tier.target}</span>
                  </span>
                {/each}
              </div>
            </div>
          {/if}

          {#if gridCallout}
            <div
              class="p-4 rounded-md border border-confirmed/35 bg-confirmed-bg/40 flex flex-col gap-3"
              aria-label={`${gridCallout.program} grid endorsement progress`}
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex flex-col gap-0.5">
                  <span class="text-sm font-semibold text-ink">
                    {gridCallout.program} Maidenhead grid progress
                  </span>
                  <span class="text-xs text-muted">
                    {fmtNum(gridCallout.confirmed)} confirmed and {fmtNum(gridCallout.unconfirmed)} awaiting QSL toward the {gridCallout.nextStep}-grid endorsement ({gridCallout.remaining} remaining).
                  </span>
                </div>
                <StatusBadge variant="confirmed" label={`${gridCallout.pct}% of ${gridCallout.nextStep} grids`} />
              </div>

              <div class="flex flex-wrap gap-1.5">
                {#each gridCallout.steps as step (step)}
                  {@const reached = gridCallout.confirmed >= step}
                  <span
                    class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs font-medium mono {reached
                      ? 'bg-confirmed-bg border-confirmed/40 text-confirmed font-semibold'
                      : 'bg-surface border-border text-muted'}"
                  >
                    {step} grids
                  </span>
                {/each}
              </div>
            </div>
          {/if}
        </div>
      {/if}
    </section>

    {#if awardView === 'matrix'}
      <section class="card overflow-hidden" aria-label="Entity by band confirmation matrix">
        <div class="card-header">
          <div>
            <h2 class="card-title">{activeCard ? awardTabLabel(activeCard.code) : 'DXCC'} entity by band matrix</h2>
            <p class="card-subtitle">
              Each cell pairs a letter, symbol, and color so status never relies on color alone.
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="btn btn-sm"
              class:btn-primary={filtersOpen}
              aria-expanded={filtersOpen}
              aria-controls="awards-matrix-filters"
              onclick={() => (filtersOpen = !filtersOpen)}
            >
              <span>Filters</span>
              {#if activeFilterCount > 0}
                <span
                  class="inline-flex items-center justify-center min-w-5 h-5 px-1.5 rounded-full text-[11px] font-mono font-semibold tabular-nums {filtersOpen
                    ? 'bg-surface/20 text-accent-contrast'
                    : 'bg-confirmed-bg text-confirmed'}"
                >
                  {activeFilterCount}
                </span>
              {/if}
            </button>
            {#if activeFilterCount > 0}
              <button type="button" class="btn btn-sm btn-ghost" onclick={resetMatrixFilters}>
                Clear
              </button>
            {/if}
          </div>
        </div>

        {#if filtersOpen}
          <div
            id="awards-matrix-filters"
            class="px-5 py-4 border-b border-border-muted bg-subtle/60 flex flex-col gap-3"
          >
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Confirmation status presets">
                {#each STATUS_PRESETS as preset (preset.id)}
                  {@const active = matrixFilter === preset.id}
                  <button
                    type="button"
                    aria-pressed={active}
                    class="px-2.5 py-1 rounded-md border text-xs font-medium cursor-pointer transition-colors {active
                      ? 'bg-confirmed-bg border-confirmed/40 text-confirmed font-semibold'
                      : 'bg-surface border-border text-ink hover:bg-subtle'}"
                    onclick={() => (matrixFilter = preset.id)}
                  >
                    {preset.label}
                  </button>
                {/each}
              </div>

              <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Band groups">
                {#each BAND_GROUPS as grp (grp.id)}
                  {@const active = bandGroup === grp.id}
                  <button
                    type="button"
                    aria-pressed={active}
                    class="px-2.5 py-1 rounded-md border text-xs font-medium cursor-pointer transition-colors {active
                      ? 'bg-confirmed-bg border-confirmed/40 text-confirmed font-semibold'
                      : 'bg-surface border-border text-ink hover:bg-subtle'}"
                    onclick={() => (bandGroup = grp.id)}
                  >
                    {grp.label}
                  </button>
                {/each}
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <label for="award-entity-search" class="sr-only">Filter entities</label>
              <input
                id="award-entity-search"
                type="search"
                class="input !w-full sm:!w-72 !h-8 !min-h-8 !py-0 !px-2.5 text-[13px]"
                placeholder="Search entity, key, or DXCC number..."
                bind:value={matrixQuery}
              />
              <span class="text-xs text-muted mono">
                Showing {filteredMatrix.length} rows across {visibleBands.length} bands
              </span>
            </div>
          </div>
        {/if}

        <div
          class="flex flex-wrap items-center gap-4 px-5 py-3 border-b border-border-muted bg-subtle text-[13px] text-muted"
          aria-label="Matrix symbol legend"
        >
          <span class="inline-flex items-center gap-2">
            <span
              class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-confirmed/35 bg-confirmed-bg text-confirmed font-mono text-xs font-semibold leading-tight"
              aria-hidden="true"
            >
              <Check class="w-3 h-3 shrink-0" aria-hidden="true" />
              <span>C</span>
            </span>
            <span>Confirmed</span>
          </span>

          <span class="inline-flex items-center gap-2">
            <span
              class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-worked/35 bg-worked-bg text-worked font-mono text-xs font-semibold leading-tight"
              aria-hidden="true"
            >
              <CircleDot class="w-3 h-3 shrink-0" aria-hidden="true" />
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

        {#if filteredMatrix.length === 0 || visibleBands.length === 0}
          <div class="card-body">
            <StateBox
              state="empty"
              title="No matching entities"
              message="Adjust the search text, band group, or status filter to view more rows."
            />
          </div>
        {:else}
          <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">Entity</th>
                  <th scope="col" class="num">DXCC</th>
                  {#each visibleBands as band}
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
                    {#each visibleBands as band}
                      {@const state = row.bands?.[band] || 'none'}
                      <td class="text-center">
                        {#if state === 'confirmed'}
                          <span
                            class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-confirmed/35 bg-confirmed-bg text-confirmed font-mono text-xs font-semibold leading-tight"
                            title={`${row.entity} ${band}: Confirmed`}
                            aria-label={`${row.entity} ${band}: Confirmed`}
                          >
                            <Check class="w-3 h-3 shrink-0" aria-hidden="true" />
                            <span>C</span>
                          </span>
                        {:else if state === 'worked'}
                          <span
                            class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border border-worked/35 bg-worked-bg text-worked font-mono text-xs font-semibold leading-tight"
                            title={`${row.entity} ${band}: Worked`}
                            aria-label={`${row.entity} ${band}: Worked`}
                          >
                            <CircleDot class="w-3 h-3 shrink-0" aria-hidden="true" />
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
                    <td class="num mono">
                      {totals.confirmed} / {totals.worked}
                    </td>
                  </tr>
                {/each}
              </tbody>
              <tfoot>
                <tr class="bg-subtle font-semibold">
                  <th scope="row" colspan="2" class="border-t border-border text-ink">
                    Total worked
                  </th>
                  {#each visibleBands as band}
                    <td class="text-center mono border-t border-border text-worked">
                      {matrixFooterTotals.perBand[band]?.worked || 0}
                    </td>
                  {/each}
                  <td class="num mono border-t border-border text-worked">
                    {fmtNum(matrixFooterTotals.totalWorkedSlots)} slots
                  </td>
                </tr>
                <tr class="bg-subtle font-semibold">
                  <th scope="row" colspan="2" class="border-t border-border-muted text-ink">
                    Total confirmed
                  </th>
                  {#each visibleBands as band}
                    <td class="text-center mono border-t border-border-muted text-confirmed">
                      {matrixFooterTotals.perBand[band]?.confirmed || 0}
                    </td>
                  {/each}
                  <td class="num mono border-t border-border-muted text-confirmed">
                    {fmtNum(matrixFooterTotals.totalConfirmedSlots)} slots
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        {/if}
      </section>
    {:else}
      <section class="card" aria-label="All award programs progress">
        <div class="card-header">
          <div>
            <h2 class="card-title">All award programs</h2>
            <p class="card-subtitle">
              Progress across every tracked award program. Select any program to open its band matrix.
            </p>
          </div>
        </div>
        <div class="card-body grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
          {#each cards as card (card.code)}
            {@const cPct = pctOfTarget(card.confirmed, card.target)}
            {@const wPct = pctOfTarget(card.worked, card.target)}
            {@const isCurrent = card.code === activeAwardCode}
            <article
              class="p-4 rounded-md border flex flex-col gap-3 {isCurrent
                ? 'border-confirmed/45 bg-confirmed-bg/25'
                : 'border-border-muted bg-subtle/40'}"
            >
              <div class="flex items-start justify-between gap-2">
                <div class="min-w-0">
                  <h3 class="text-sm font-semibold text-ink truncate">{card.name}</h3>
                  <span class="text-xs text-muted mono">
                    {fmtNum(card.confirmed)} / {fmtNum(card.target)} {card.unit}
                  </span>
                </div>
                <StatusBadge
                  variant={card.confirmed >= card.target ? 'confirmed' : 'worked'}
                  label={`${cPct}%`}
                />
              </div>

              <div class="relative h-2 rounded-full bg-surface border border-border-muted overflow-hidden">
                <div
                  class="absolute inset-y-0 left-0 rounded-full bg-worked/55"
                  style={`width: ${wPct}%`}
                ></div>
                <div
                  class="absolute inset-y-0 left-0 rounded-full bg-confirmed"
                  style={`width: ${cPct}%`}
                ></div>
              </div>

              <div class="flex items-center justify-between gap-2 text-xs text-muted">
                <span class="mono">Worked {fmtNum(card.worked)}</span>
                <button
                  type="button"
                  class="btn btn-sm"
                  onclick={() => {
                    activeAwardCode = card.code;
                    awardView = 'matrix';
                  }}
                >
                  Open matrix
                </button>
              </div>
            </article>
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>
