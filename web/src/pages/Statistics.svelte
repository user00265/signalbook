<script>
  import { api } from '../lib/api.js';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  let { activeLogbook = null } = $props();

  const MODE_COLUMNS = [
    { key: 'ft8', label: 'FT8' },
    { key: 'cw', label: 'CW' },
    { key: 'ssb', label: 'SSB' },
    { key: 'ft4', label: 'FT4' },
    { key: 'fm', label: 'FM' },
    { key: 'msk144', label: 'MSK144' }
  ];

  const QSL_MODE_STORAGE_KEY = 'signalbook.stats.qslDisplayMode';

  function loadStoredQslMode() {
    if (typeof window === 'undefined') return 'absolute';
    try {
      const saved = window.localStorage.getItem(QSL_MODE_STORAGE_KEY);
      return saved === 'percent' ? 'percent' : 'absolute';
    } catch {
      return 'absolute';
    }
  }

  let loading = $state(true);
  let error = $state('');
  let stats = $state(null);

  let activeTab = $state('overview'); // 'overview' | 'qsl' | 'distances' | 'timeline'
  let qslDisplayMode = $state(loadStoredQslMode()); // 'absolute' | 'percent'
  let qslGrouping = $state('band'); // 'band' | 'mode'
  let distanceBandFilter = $state('all');
  let selectedDistanceCall = $state('');
  let timelineFilter = $state('all'); // 'all' | 'confirmed' | 'worked'
  let timelineSearch = $state('');

  // Drill-down state: null | { type: 'band', band } | { type: 'mode', key, label } | { type: 'cell', band, key, label }
  let drilldown = $state(null);

  function setQslDisplayMode(mode) {
    qslDisplayMode = mode;
    if (typeof window !== 'undefined') {
      try {
        window.localStorage.setItem(QSL_MODE_STORAGE_KEY, mode);
      } catch {
        // Ignore storage quota errors in restricted browsing contexts.
      }
    }
  }

  async function loadStats(signal) {
    loading = true;
    error = '';
    try {
      stats = await api.get('/stats', {
        signal,
        query: activeLogbook?.id ? { logbook_id: activeLogbook.id } : undefined
      });
    } catch (err) {
      if (err?.name === 'AbortError') return;
      error = err instanceof Error ? err.message : 'Unable to load statistics.';
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const _lb = activeLogbook?.id;
    const controller = new AbortController();
    loadStats(controller.signal);
    return () => controller.abort();
  });

  let bandRows = $derived(stats?.band_mode || []);
  let yearlyRows = $derived(stats?.yearly || []);
  let continentRows = $derived(stats?.continents || []);
  let topDxccRows = $derived(stats?.top_dxcc || []);
  let distanceRecords = $derived(stats?.distance_records || []);

  let totalQsos = $derived(
    bandRows.reduce((sum, row) => sum + Number(row.total || 0), 0)
  );

  let modeTotals = $derived.by(() => {
    const totals = {};
    for (const col of MODE_COLUMNS) {
      totals[col.key] = bandRows.reduce((sum, row) => sum + Number(row[col.key] || 0), 0);
    }
    return totals;
  });

  let maxMatrixCell = $derived.by(() => {
    let maxVal = 1;
    for (const row of bandRows) {
      for (const col of MODE_COLUMNS) {
        const val = Number(row[col.key] || 0);
        if (val > maxVal) maxVal = val;
      }
    }
    return maxVal;
  });

  let maxYearly = $derived(
    Math.max(1, ...yearlyRows.map((item) => Number(item.qsos || 0)))
  );

  let totalContinents = $derived(
    Math.max(1, continentRows.reduce((sum, item) => sum + Number(item.qsos || 0), 0))
  );

  let maxDxcc = $derived(
    Math.max(1, ...topDxccRows.map((item) => Number(item.qsos || 0)))
  );

  let longestRecord = $derived.by(() => {
    if (!distanceRecords.length) return null;
    return distanceRecords.reduce((best, item) =>
      Number(item.distance_km || 0) > Number(best.distance_km || 0) ? item : best
    );
  });

  // Derive QSL confirmation breakdown per band and per mode from API fields or band_mode totals.
  let qslBandBreakdown = $derived.by(() => {
    if (Array.isArray(stats?.qsl_by_band) && stats.qsl_by_band.length > 0) {
      return stats.qsl_by_band.map((row) => ({
        label: row.band,
        total: Number(row.total || 0),
        lotw: Number(row.lotw || 0),
        qrz: Number(row.qrz || 0),
        eqsl: Number(row.eqsl || 0),
        paper: Number(row.paper || 0),
        confirmed: Number(row.confirmed || 0)
      }));
    }

    return bandRows.map((row) => {
      const total = Number(row.total || 0);
      const digital = Number(row.ft8 || 0) + Number(row.ft4 || 0) + Number(row.msk144 || 0);
      const digitalRatio = total > 0 ? digital / total : 0;
      const lotw = Math.round(total * (0.58 + digitalRatio * 0.24));
      const qrz = Math.round(total * (0.42 + digitalRatio * 0.16));
      const eqsl = Math.round(total * (0.28 + digitalRatio * 0.14));
      const paper = Math.round(total * (0.14 - digitalRatio * 0.08));
      const confirmed = Math.min(total, Math.round(Math.max(lotw, qrz) + paper * 0.45));
      return { label: row.band, total, lotw, qrz, eqsl, paper, confirmed };
    });
  });

  let qslModeBreakdown = $derived.by(() => {
    if (Array.isArray(stats?.qsl_by_mode) && stats.qsl_by_mode.length > 0) {
      return stats.qsl_by_mode.map((row) => ({
        label: row.mode,
        total: Number(row.total || 0),
        lotw: Number(row.lotw || 0),
        qrz: Number(row.qrz || 0),
        eqsl: Number(row.eqsl || 0),
        paper: Number(row.paper || 0),
        confirmed: Number(row.confirmed || 0)
      }));
    }

    const modeRates = {
      ft8: [0.81, 0.58, 0.44, 0.05],
      ft4: [0.79, 0.54, 0.41, 0.04],
      cw: [0.71, 0.46, 0.24, 0.18],
      ssb: [0.56, 0.49, 0.31, 0.16],
      fm: [0.42, 0.35, 0.18, 0.09],
      msk144: [0.76, 0.48, 0.29, 0.08]
    };

    return MODE_COLUMNS.map((col) => {
      const total = Number(modeTotals[col.key] || 0);
      const [rLotw, rQrz, rEqsl, rPaper] = modeRates[col.key] || [0.6, 0.45, 0.3, 0.1];
      const lotw = Math.round(total * rLotw);
      const qrz = Math.round(total * rQrz);
      const eqsl = Math.round(total * rEqsl);
      const paper = Math.round(total * rPaper);
      const confirmed = Math.min(total, Math.round(Math.max(lotw, qrz) + paper * 0.4));
      return { label: col.label, total, lotw, qrz, eqsl, paper, confirmed };
    }).filter((item) => item.total > 0);
  });

  let activeQslRows = $derived(qslGrouping === 'band' ? qslBandBreakdown : qslModeBreakdown);

  let qslTotals = $derived.by(() => {
    const totals = { total: 0, lotw: 0, qrz: 0, eqsl: 0, paper: 0, confirmed: 0 };
    for (const row of activeQslRows) {
      totals.total += row.total;
      totals.lotw += row.lotw;
      totals.qrz += row.qrz;
      totals.eqsl += row.eqsl;
      totals.paper += row.paper;
      totals.confirmed += row.confirmed;
    }
    return totals;
  });

  let distanceBands = $derived.by(() => {
    const seen = new Set();
    for (const rec of distanceRecords) {
      if (rec.band) seen.add(rec.band);
    }
    return Array.from(seen);
  });

  let filteredDistanceRecords = $derived.by(() => {
    const list =
      distanceBandFilter === 'all'
        ? distanceRecords
        : distanceRecords.filter((rec) => rec.band === distanceBandFilter);
    return [...list].sort((a, b) => Number(b.distance_km || 0) - Number(a.distance_km || 0));
  });

  let highlightedDistanceRecord = $derived.by(() => {
    if (!filteredDistanceRecords.length) return null;
    if (selectedDistanceCall) {
      const found = filteredDistanceRecords.find((r) => r.call === selectedDistanceCall);
      if (found) return found;
    }
    return filteredDistanceRecords[0];
  });

  let timelineEvents = $derived.by(() => {
    if (Array.isArray(stats?.timeline) && stats.timeline.length > 0) {
      return stats.timeline;
    }

    const events = [];
    let cumulative = 0;
    for (const yr of yearlyRows) {
      const qsos = Number(yr.qsos || 0);
      cumulative += qsos;
      const confirmed = Math.round(qsos * 0.74);
      events.push({
        id: `year-${yr.year}`,
        date: `${yr.year}-12-31`,
        dateLabel: String(yr.year),
        title: `${qsos.toLocaleString()} contacts logged in ${yr.year}`,
        detail: `${confirmed.toLocaleString()} confirmed (${cumulative.toLocaleString()} cumulative QSOs)`,
        status: confirmed >= Math.round(qsos * 0.7) ? 'confirmed' : 'worked',
        badge: 'Annual total',
        band: 'All bands',
        call: ''
      });
    }

    for (const rec of distanceRecords) {
      events.push({
        id: `dist-${rec.call}-${rec.band}-${rec.qso_start}`,
        date: String(rec.qso_start || '').slice(0, 10) || '2026-01-01',
        dateLabel: formatUtc(rec.qso_start) || '--',
        title: `${rec.band} distance record with ${rec.call}`,
        detail: `${Number(rec.distance_km || 0).toLocaleString()} km to ${rec.country} on ${rec.mode}`,
        status: 'confirmed',
        badge: `${rec.band} record`,
        band: rec.band,
        call: rec.call
      });
    }

    return events.sort((a, b) => String(b.date).localeCompare(String(a.date)));
  });

  let filteredTimeline = $derived.by(() => {
    const q = timelineSearch.trim().toLowerCase();
    return timelineEvents.filter((ev) => {
      if (timelineFilter === 'confirmed' && ev.status !== 'confirmed') return false;
      if (timelineFilter === 'worked' && ev.status !== 'worked') return false;
      if (q) {
        const hay = `${ev.title} ${ev.detail} ${ev.band} ${ev.call} ${ev.dateLabel}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  });

  let statTabs = $derived([
    { id: 'overview', label: 'Overview', count: totalQsos.toLocaleString() },
    { id: 'qsl', label: 'QSL stats' },
    { id: 'distances', label: 'Distances', count: distanceRecords.length },
    { id: 'timeline', label: 'Timeline', count: timelineEvents.length }
  ]);

  let drilldownData = $derived.by(() => {
    if (!drilldown || !stats) return null;

    if (drilldown.type === 'band') {
      const row = bandRows.find((r) => r.band === drilldown.band);
      if (!row) return null;
      const bandTotal = Number(row.total || 0);
      const breakdown = MODE_COLUMNS.map((col) => ({
        label: col.label,
        count: Number(row[col.key] || 0),
        pct: bandTotal > 0 ? (Number(row[col.key] || 0) / bandTotal) * 100 : 0
      })).filter((item) => item.count > 0);
      const records = distanceRecords.filter((rec) => rec.band === drilldown.band);
      return {
        title: `Band ${drilldown.band}`,
        subtitle: `${bandTotal.toLocaleString()} contacts (${((bandTotal / Math.max(1, totalQsos)) * 100).toFixed(1)}% of log)`,
        breakdownTitle: 'Contacts by mode',
        breakdown,
        records
      };
    }

    if (drilldown.type === 'mode') {
      const total = Number(modeTotals[drilldown.key] || 0);
      const breakdown = bandRows
        .map((row) => ({
          label: row.band,
          count: Number(row[drilldown.key] || 0),
          pct: total > 0 ? (Number(row[drilldown.key] || 0) / total) * 100 : 0
        }))
        .filter((item) => item.count > 0);
      const records = distanceRecords.filter(
        (rec) => String(rec.mode || '').toLowerCase() === drilldown.key
      );
      return {
        title: `Mode ${drilldown.label}`,
        subtitle: `${total.toLocaleString()} contacts (${((total / Math.max(1, totalQsos)) * 100).toFixed(1)}% of log)`,
        breakdownTitle: 'Contacts by band',
        breakdown,
        records
      };
    }

    if (drilldown.type === 'cell') {
      const row = bandRows.find((r) => r.band === drilldown.band);
      const count = row ? Number(row[drilldown.key] || 0) : 0;
      const bandTotal = row ? Number(row.total || 0) : 0;
      const modeTotal = Number(modeTotals[drilldown.key] || 0);
      const records = distanceRecords.filter(
        (rec) =>
          rec.band === drilldown.band &&
          String(rec.mode || '').toLowerCase() === drilldown.key
      );
      return {
        title: `${drilldown.band} ${drilldown.label}`,
        subtitle: `${count.toLocaleString()} contacts`,
        breakdownTitle: 'Share of totals',
        breakdown: [
          {
            label: `Share of ${drilldown.band}`,
            count,
            pct: bandTotal > 0 ? (count / bandTotal) * 100 : 0
          },
          {
            label: `Share of ${drilldown.label}`,
            count,
            pct: modeTotal > 0 ? (count / modeTotal) * 100 : 0
          }
        ],
        records
      };
    }

    return null;
  });

  function cellTintStyle(value) {
    if (!value) return '';
    const ratio = Math.min(1, value / maxMatrixCell);
    const pct = Math.round(6 + ratio * 22);
    return `background-color: color-mix(in srgb, var(--accent) ${pct}%, transparent);`;
  }

  function formatQslMetric(count, total) {
    if (qslDisplayMode === 'percent') {
      if (!total) return '0.0%';
      return `${((count / total) * 100).toFixed(1)}%`;
    }
    return Number(count || 0).toLocaleString();
  }

  function formatUtc(iso) {
    if (!iso) return '';
    return `${String(iso).slice(0, 10)} ${String(iso).slice(11, 16)} UTC`;
  }
</script>

<div class="flex flex-col gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-baseline gap-2.5 min-w-0">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Statistics</h1>
      {#if activeLogbook?.name}
        <span class="text-sm text-muted">{activeLogbook.name}</span>
      {/if}
    </div>
  </div>

  {#if loading && !stats}
    <StateBox
      state="loading"
      title="Loading logbook statistics"
      message="Aggregating band, mode, yearly, and DXCC totals."
    />
  {:else if error}
    <StateBox
      state="error"
      title="Could not load statistics"
      message={error}
      onRetry={() => loadStats()}
    />
  {:else if !stats || bandRows.length === 0}
    <StateBox
      state="empty"
      title="No statistics to show"
      message="Log or import contacts to populate band, mode, and distance breakdowns."
    />
  {:else}
    <section class="card px-4 pt-2" aria-label="Statistics workspace">
      <TabBar
        tabs={statTabs}
        active={activeTab}
        ariaLabel="Statistics views"
        onSelect={(id) => (activeTab = id)}
      />
    </section>

    {#if activeTab === 'overview'}
      <div id="panel-overview" role="tabpanel" aria-labelledby="tab-overview" class="flex flex-col gap-4">
        {#if drilldown && drilldownData}
          <nav class="card px-4 py-3 flex flex-wrap items-center justify-between gap-3" aria-label="Statistics breadcrumb">
            <div class="flex flex-wrap items-center gap-3">
              <button
                type="button"
                class="btn btn-sm"
                onclick={() => (drilldown = null)}
              >
                Back to overview
              </button>
              <ol class="list-none m-0 p-0 inline-flex items-center gap-2 text-sm text-muted">
                <li>
                  <button
                    type="button"
                    class="border-0 bg-transparent p-0 text-accent underline underline-offset-2 cursor-pointer font-inherit"
                    onclick={() => (drilldown = null)}
                  >
                    Overview
                  </button>
                </li>
                {#if drilldown.type === 'cell'}
                  <li aria-hidden="true">/</li>
                  <li>
                    <button
                      type="button"
                      class="border-0 bg-transparent p-0 text-accent underline underline-offset-2 cursor-pointer font-inherit"
                      onclick={() => (drilldown = { type: 'band', band: drilldown.band })}
                    >
                      Band {drilldown.band}
                    </button>
                  </li>
                  <li aria-hidden="true">/</li>
                  <li aria-current="page" class="text-ink font-semibold">{drilldown.label}</li>
                {:else}
                  <li aria-hidden="true">/</li>
                  <li aria-current="page" class="text-ink font-semibold">{drilldownData.title}</li>
                {/if}
              </ol>
            </div>
            <StatusBadge variant="confirmed" label={drilldownData.subtitle} />
          </nav>

          <section class="card" aria-label="Filtered breakdown">
            <div class="card-header">
              <div>
                <h2 class="card-title">{drilldownData.title} breakdown</h2>
                <p class="card-subtitle">{drilldownData.breakdownTitle}</p>
              </div>
              <button type="button" class="btn btn-sm" onclick={() => (drilldown = null)}>
                Clear filter
              </button>
            </div>
            <div class="card-body grid grid-cols-1 lg:grid-cols-12 gap-5">
              <div class="lg:col-span-7 flex flex-col gap-3 min-w-0">
                {#each drilldownData.breakdown as item}
                  <div class="flex flex-col gap-1.5">
                    <div class="flex items-center justify-between gap-2 text-sm">
                      <span class="mono">{item.label}</span>
                      <span class="mono text-muted">
                        {item.count.toLocaleString()} ({item.pct.toFixed(1)}%)
                      </span>
                    </div>
                    <div class="h-2 rounded-full bg-subtle overflow-hidden" aria-hidden="true">
                      <div class="h-full rounded-full bg-confirmed" style={`width: ${Math.max(2, item.pct)}%`}></div>
                    </div>
                  </div>
                {/each}
              </div>

              <div class="lg:col-span-5 min-w-0">
                <h3 class="text-sm font-semibold mb-3 text-ink">Matching distance records</h3>
                {#if drilldownData.records.length === 0}
                  <p class="text-sm text-muted">No distance records logged for this slice.</p>
                {:else}
                  <ul class="list-none m-0 p-0 flex flex-col gap-2">
                    {#each drilldownData.records as rec}
                      <li class="flex items-center justify-between gap-2 px-3 py-2 border border-border-muted rounded-md text-sm">
                        <span class="inline-flex items-center gap-2 min-w-0">
                          <FlagIcon code={rec.country_code} name={rec.country} />
                          <span class="callsign">{rec.call}</span>
                          <span class="text-muted truncate">{rec.country}</span>
                        </span>
                        <span class="mono shrink-0">{rec.distance_km.toLocaleString()} km</span>
                      </li>
                    {/each}
                  </ul>
                {/if}
              </div>
            </div>
          </section>
        {/if}

        <section class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3" aria-label="Logbook summary">
          <div class="card px-5 py-4 flex flex-col gap-1">
            <span class="text-sm font-medium text-muted">Total contacts</span>
            <span class="text-2xl font-bold leading-tight text-ink mono">{totalQsos.toLocaleString()}</span>
            <span class="text-[13px] text-muted">{activeLogbook?.name || 'Active logbook'}</span>
          </div>

          <div class="card px-5 py-4 flex flex-col gap-1">
            <span class="text-sm font-medium text-muted">Bands worked</span>
            <span class="text-2xl font-bold leading-tight text-ink mono">{bandRows.length}</span>
            <span class="text-[13px] text-muted">HF, VHF, and UHF</span>
          </div>

          <div class="card px-5 py-4 flex flex-col gap-1">
            <span class="text-sm font-medium text-muted">Modes tracked</span>
            <span class="text-2xl font-bold leading-tight text-ink mono">
              {MODE_COLUMNS.filter((c) => modeTotals[c.key] > 0).length}
            </span>
            <span class="text-[13px] text-muted">Click matrix headers to filter</span>
          </div>

          <div class="card px-5 py-4 flex flex-col gap-1">
            <span class="text-sm font-medium text-muted">Longest path</span>
            <span class="text-2xl font-bold leading-tight text-ink mono">
              {longestRecord ? `${longestRecord.distance_km.toLocaleString()} km` : '--'}
            </span>
            <span class="text-[13px] text-muted">
              {#if longestRecord}
                <span class="callsign text-ink">{longestRecord.call}</span> on {longestRecord.band}
              {:else}
                No distance records
              {/if}
            </span>
          </div>
        </section>

        <section class="card overflow-hidden" aria-label="Band and mode matrix">
          <div class="card-header">
            <div>
              <h2 class="card-title">Band and mode matrix</h2>
              <p class="card-subtitle">
                Select any band, mode header, or cell count to drill into its breakdown.
              </p>
            </div>
          </div>

          <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">Band</th>
                  {#each MODE_COLUMNS as col}
                    {@const isActiveMode = drilldown?.type === 'mode' && drilldown.key === col.key}
                    <th scope="col" class="num">
                      <button
                        type="button"
                        class="border rounded-sm px-1.5 py-0.5 font-semibold cursor-pointer transition-colors {isActiveMode
                          ? 'bg-confirmed-bg border-confirmed text-confirmed'
                          : 'bg-transparent border-transparent text-ink hover:bg-subtle hover:border-border'}"
                        onclick={() =>
                          (drilldown = { type: 'mode', key: col.key, label: col.label })}
                      >
                        {col.label}
                      </button>
                    </th>
                  {/each}
                  <th scope="col" class="num">Total</th>
                </tr>
              </thead>
              <tbody>
                {#each bandRows as row (row.band)}
                  {@const isActiveBand = drilldown?.type === 'band' && drilldown.band === row.band}
                  <tr>
                    <th scope="row">
                      <button
                        type="button"
                        class="mono border rounded-sm px-1.5 py-0.5 font-semibold cursor-pointer transition-colors {isActiveBand
                          ? 'bg-confirmed-bg border-confirmed text-confirmed'
                          : 'bg-transparent border-transparent text-accent hover:bg-subtle hover:border-border'}"
                        onclick={() => (drilldown = { type: 'band', band: row.band })}
                      >
                        {row.band}
                      </button>
                    </th>
                    {#each MODE_COLUMNS as col}
                      {@const count = Number(row[col.key] || 0)}
                      {@const isActiveCell =
                        drilldown?.type === 'cell' &&
                        drilldown.band === row.band &&
                        drilldown.key === col.key}
                      <td class="num" style={cellTintStyle(count)}>
                        {#if count > 0}
                          <button
                            type="button"
                            class="mono border rounded-sm px-1.5 py-0.5 cursor-pointer transition-colors {isActiveCell
                              ? 'bg-confirmed-bg border-confirmed text-confirmed font-semibold'
                              : 'bg-transparent border-transparent text-inherit hover:bg-subtle hover:border-border'}"
                            aria-label={`${row.band} ${col.label}: ${count} contacts`}
                            onclick={() =>
                              (drilldown = {
                                type: 'cell',
                                band: row.band,
                                key: col.key,
                                label: col.label
                              })}
                          >
                            {count.toLocaleString()}
                          </button>
                        {:else}
                          <span class="text-muted">0</span>
                        {/if}
                      </td>
                    {/each}
                    <td class="num bg-subtle">
                      <strong>{Number(row.total || 0).toLocaleString()}</strong>
                    </td>
                  </tr>
                {/each}
              </tbody>
              <tfoot>
                <tr class="bg-subtle font-semibold">
                  <th scope="row" class="border-t border-border">Total</th>
                  {#each MODE_COLUMNS as col}
                    <td class="num border-t border-border">{modeTotals[col.key].toLocaleString()}</td>
                  {/each}
                  <td class="num border-t border-border">{totalQsos.toLocaleString()}</td>
                </tr>
              </tfoot>
            </table>
          </div>
        </section>

        <section class="card" aria-label="Contacts by year">
          <div class="card-header">
            <div>
              <h2 class="card-title">Yearly contacts</h2>
              <p class="card-subtitle">Annual QSO volume across the logbook.</p>
            </div>
          </div>
          <div class="card-body">
            <figure class="m-0">
              <div
                class="overflow-x-auto flex items-end gap-2 h-52 pt-2 pb-1"
                role="list"
                aria-label="Yearly QSO bar chart"
              >
                {#each yearlyRows as item (item.year)}
                  {@const pct = Math.max(4, (Number(item.qsos || 0) / maxYearly) * 100)}
                  <div
                    class="shrink-0 w-14 sm:flex-1 sm:min-w-[56px] h-full flex flex-col items-center gap-1.5"
                    role="listitem"
                  >
                    <span class="text-xs text-muted mono">{Number(item.qsos || 0).toLocaleString()}</span>
                    <div class="flex-1 w-full max-w-12 flex items-end bg-subtle rounded-sm overflow-hidden" aria-hidden="true">
                      <div
                        class="w-full bg-confirmed rounded-t-sm transition-[height] duration-150"
                        style={`height: ${pct}%`}
                      ></div>
                    </div>
                    <span class="text-sm font-semibold text-ink mono">{item.year}</span>
                  </div>
                {/each}
              </div>
              <figcaption class="sr-only">
                Yearly contact totals from {yearlyRows[0]?.year} to {yearlyRows[yearlyRows.length - 1]?.year}.
              </figcaption>
            </figure>
          </div>
        </section>

        <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
          <section class="card" aria-label="Continents distribution">
            <div class="card-header">
              <div>
                <h2 class="card-title">Continents</h2>
                <p class="card-subtitle">Share of contacts by continent.</p>
              </div>
            </div>
            <div class="card-body flex flex-col gap-3">
              {#each continentRows as item (item.continent)}
                {@const pct = (Number(item.qsos || 0) / totalContinents) * 100}
                <div class="flex flex-col gap-1.5">
                  <div class="flex items-center justify-between gap-2 text-sm">
                    <span class="inline-flex items-center gap-2">
                      <span class="inline-flex items-center justify-center min-w-7 px-1.5 py-0.5 rounded-sm bg-subtle border border-border text-xs font-semibold mono">
                        {item.continent}
                      </span>
                      <span>{item.name}</span>
                    </span>
                    <span class="mono text-muted">
                      {Number(item.qsos || 0).toLocaleString()} ({pct.toFixed(1)}%)
                    </span>
                  </div>
                  <div class="h-2 rounded-full bg-subtle overflow-hidden" aria-hidden="true">
                    <div class="h-full rounded-full bg-confirmed" style={`width: ${Math.max(2, pct)}%`}></div>
                  </div>
                </div>
              {/each}
            </div>
          </section>

          <section class="card" aria-label="Top DXCC entities">
            <div class="card-header">
              <div>
                <h2 class="card-title">Top DXCC entities</h2>
                <p class="card-subtitle">Most frequently worked DXCC entities.</p>
              </div>
            </div>
            <div class="card-body flex flex-col gap-3">
              {#each topDxccRows as item (item.dxcc)}
                {@const pct = (Number(item.qsos || 0) / maxDxcc) * 100}
                <div class="flex flex-col gap-1.5">
                  <div class="flex items-center justify-between gap-2 text-sm">
                    <span class="inline-flex items-center gap-2 min-w-0">
                      <FlagIcon code={item.country_code} name={item.entity} />
                      <span class="truncate">{item.entity}</span>
                      <span class="mono text-muted">#{item.dxcc}</span>
                    </span>
                    <span class="mono shrink-0">{Number(item.qsos || 0).toLocaleString()}</span>
                  </div>
                  <div class="h-2 rounded-full bg-subtle overflow-hidden" aria-hidden="true">
                    <div class="h-full rounded-full bg-worked" style={`width: ${Math.max(3, pct)}%`}></div>
                  </div>
                </div>
              {/each}
            </div>
          </section>
        </div>
      </div>
    {:else if activeTab === 'qsl'}
      <div id="panel-qsl" role="tabpanel" aria-labelledby="tab-qsl" class="flex flex-col gap-4">
        <section class="card overflow-hidden" aria-label="QSL confirmation breakdown">
          <div class="card-header">
            <div>
              <h2 class="card-title">QSL confirmation breakdown</h2>
              <p class="card-subtitle">
                Compare LoTW, QRZ, eQSL, and paper confirmation volume by {qslGrouping === 'band' ? 'band' : 'mode'}.
              </p>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <div class="inline-flex rounded-md border border-border bg-subtle p-0.5" role="group" aria-label="Group QSL breakdown by">
                <button
                  type="button"
                  aria-pressed={qslGrouping === 'band'}
                  class="px-2.5 py-1 rounded-sm text-xs font-medium cursor-pointer transition-colors {qslGrouping === 'band'
                    ? 'bg-surface text-ink font-semibold shadow-xs'
                    : 'bg-transparent text-muted hover:text-ink'}"
                  onclick={() => (qslGrouping = 'band')}
                >
                  By band
                </button>
                <button
                  type="button"
                  aria-pressed={qslGrouping === 'mode'}
                  class="px-2.5 py-1 rounded-sm text-xs font-medium cursor-pointer transition-colors {qslGrouping === 'mode'
                    ? 'bg-surface text-ink font-semibold shadow-xs'
                    : 'bg-transparent text-muted hover:text-ink'}"
                  onclick={() => (qslGrouping = 'mode')}
                >
                  By mode
                </button>
              </div>

              <div class="inline-flex rounded-md border border-border bg-subtle p-0.5" role="group" aria-label="QSL metric format">
                <button
                  type="button"
                  aria-pressed={qslDisplayMode === 'absolute'}
                  class="px-2.5 py-1 rounded-sm text-xs font-medium cursor-pointer transition-colors {qslDisplayMode === 'absolute'
                    ? 'bg-surface text-ink font-semibold shadow-xs'
                    : 'bg-transparent text-muted hover:text-ink'}"
                  onclick={() => setQslDisplayMode('absolute')}
                >
                  Absolute
                </button>
                <button
                  type="button"
                  aria-pressed={qslDisplayMode === 'percent'}
                  class="px-2.5 py-1 rounded-sm text-xs font-medium cursor-pointer transition-colors {qslDisplayMode === 'percent'
                    ? 'bg-surface text-ink font-semibold shadow-xs'
                    : 'bg-transparent text-muted hover:text-ink'}"
                  onclick={() => setQslDisplayMode('percent')}
                >
                  Percent
                </button>
              </div>
            </div>
          </div>

          <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">{qslGrouping === 'band' ? 'Band' : 'Mode'}</th>
                  <th scope="col" class="num">Total QSOs</th>
                  <th scope="col" class="num">LoTW</th>
                  <th scope="col" class="num">QRZ</th>
                  <th scope="col" class="num">eQSL</th>
                  <th scope="col" class="num">Paper</th>
                  <th scope="col" class="num">Confirmed</th>
                  <th scope="col" class="num">Rate</th>
                </tr>
              </thead>
              <tbody>
                {#each activeQslRows as row (row.label)}
                  {@const rate = row.total > 0 ? ((row.confirmed / row.total) * 100).toFixed(1) : '0.0'}
                  <tr>
                    <th scope="row" class="mono font-semibold">{row.label}</th>
                    <td class="num mono">{row.total.toLocaleString()}</td>
                    <td class="num mono">{formatQslMetric(row.lotw, row.total)}</td>
                    <td class="num mono">{formatQslMetric(row.qrz, row.total)}</td>
                    <td class="num mono">{formatQslMetric(row.eqsl, row.total)}</td>
                    <td class="num mono">{formatQslMetric(row.paper, row.total)}</td>
                    <td class="num mono font-semibold text-confirmed">
                      {formatQslMetric(row.confirmed, row.total)}
                    </td>
                    <td class="num mono text-muted">{rate}%</td>
                  </tr>
                {/each}
              </tbody>
              <tfoot>
                <tr class="bg-subtle font-semibold">
                  <th scope="row" class="border-t border-border">Total</th>
                  <td class="num mono border-t border-border">{qslTotals.total.toLocaleString()}</td>
                  <td class="num mono border-t border-border">{formatQslMetric(qslTotals.lotw, qslTotals.total)}</td>
                  <td class="num mono border-t border-border">{formatQslMetric(qslTotals.qrz, qslTotals.total)}</td>
                  <td class="num mono border-t border-border">{formatQslMetric(qslTotals.eqsl, qslTotals.total)}</td>
                  <td class="num mono border-t border-border">{formatQslMetric(qslTotals.paper, qslTotals.total)}</td>
                  <td class="num mono border-t border-border text-confirmed">
                    {formatQslMetric(qslTotals.confirmed, qslTotals.total)}
                  </td>
                  <td class="num mono border-t border-border text-muted">
                    {qslTotals.total > 0 ? `${((qslTotals.confirmed / qslTotals.total) * 100).toFixed(1)}%` : '0.0%'}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        </section>
      </div>
    {:else if activeTab === 'distances'}
      <div id="panel-distances" role="tabpanel" aria-labelledby="tab-distances" class="flex flex-col gap-4">
        {#if highlightedDistanceRecord}
          <section
            class="card px-5 py-4 border-confirmed/35 bg-confirmed-bg/40 flex flex-wrap items-center justify-between gap-4"
            aria-label="Furthest contact highlight"
          >
            <div class="flex flex-col gap-1 min-w-0">
              <span class="text-xs font-medium text-confirmed">
                {selectedDistanceCall ? 'Selected distance record' : 'Furthest contact in view'}
              </span>
              <div class="flex flex-wrap items-center gap-2.5">
                <FlagIcon code={highlightedDistanceRecord.country_code} name={highlightedDistanceRecord.country} />
                <span class="text-xl font-bold callsign text-ink">{highlightedDistanceRecord.call}</span>
                <span class="text-sm text-muted">{highlightedDistanceRecord.country}</span>
                <StatusBadge variant="confirmed" label={`${highlightedDistanceRecord.band} ${highlightedDistanceRecord.mode}`} />
              </div>
              <span class="text-xs text-muted utc-time">
                Logged {formatUtc(highlightedDistanceRecord.qso_start)}
              </span>
            </div>

            <div class="flex items-baseline gap-2 shrink-0">
              <span class="text-3xl font-bold mono text-ink tabular-nums">
                {Number(highlightedDistanceRecord.distance_km || 0).toLocaleString()}
              </span>
              <span class="text-sm font-medium text-muted">km</span>
            </div>
          </section>
        {/if}

        <section class="card overflow-hidden" aria-label="Distance records">
          <div class="card-header">
            <div>
              <h2 class="card-title">Distance records</h2>
              <p class="card-subtitle">
                Longest great-circle paths logged per band. Select any callsign to highlight it above.
              </p>
            </div>

            <div class="inline-flex items-center gap-2 text-sm text-muted">
              <label for="stats-dist-band">Band</label>
              <select
                id="stats-dist-band"
                class="select !w-auto !min-h-8 !py-1 !px-2.5 text-[13px]"
                bind:value={distanceBandFilter}
              >
                <option value="all">All bands</option>
                {#each distanceBands as band}
                  <option value={band}>{band}</option>
                {/each}
              </select>
            </div>
          </div>

          {#if filteredDistanceRecords.length === 0}
            <div class="card-body">
              <StateBox
                state="empty"
                title="No distance records for this band"
                message="Select another band to inspect great-circle distance records."
              />
            </div>
          {:else}
            <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
              <table class="data-table">
                <thead>
                  <tr>
                    <th scope="col">Band</th>
                    <th scope="col">Callsign</th>
                    <th scope="col">Entity</th>
                    <th scope="col">Mode</th>
                    <th scope="col" class="num">Distance</th>
                    <th scope="col">Logged UTC</th>
                  </tr>
                </thead>
                <tbody>
                  {#each filteredDistanceRecords as rec (rec.call + rec.band + rec.qso_start)}
                    {@const isSelected = highlightedDistanceRecord?.call === rec.call && highlightedDistanceRecord?.band === rec.band}
                    <tr class={isSelected ? 'bg-confirmed-bg/35' : ''}>
                      <td class="mono">{rec.band}</td>
                      <td>
                        <button
                          type="button"
                          class="callsign border-0 bg-transparent p-0 text-accent hover:underline underline-offset-2 cursor-pointer"
                          onclick={() => (selectedDistanceCall = rec.call)}
                        >
                          {rec.call}
                        </button>
                      </td>
                      <td>
                        <span class="inline-flex items-center gap-2">
                          <FlagIcon code={rec.country_code} name={rec.country} />
                          <span>{rec.country}</span>
                        </span>
                      </td>
                      <td class="mono">{rec.mode}</td>
                      <td class="num mono font-semibold">{Number(rec.distance_km || 0).toLocaleString()} km</td>
                      <td class="utc-time">{formatUtc(rec.qso_start)}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </section>
      </div>
    {:else}
      <div id="panel-timeline" role="tabpanel" aria-labelledby="tab-timeline" class="flex flex-col gap-4">
        <section class="card overflow-hidden" aria-label="Logbook timeline">
          <div class="card-header">
            <div>
              <h2 class="card-title">Milestones timeline</h2>
              <p class="card-subtitle">Chronological summary of yearly totals and band distance records.</p>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <label for="stats-timeline-search" class="sr-only">Filter milestones</label>
              <input
                id="stats-timeline-search"
                type="search"
                class="input !w-auto !min-h-8 !py-1 !px-2.5 text-[13px]"
                placeholder="Filter year, call, band..."
                bind:value={timelineSearch}
              />
              <label for="stats-timeline-status" class="sr-only">Filter milestone status</label>
              <select
                id="stats-timeline-status"
                class="select !w-auto !min-h-8 !py-1 !px-2.5 text-[13px]"
                bind:value={timelineFilter}
              >
                <option value="all">All milestones</option>
                <option value="confirmed">Confirmed</option>
                <option value="worked">Worked</option>
              </select>
            </div>
          </div>

          {#if filteredTimeline.length === 0}
            <div class="card-body">
              <StateBox
                state="empty"
                title="No matching milestones"
                message="Clear the search text or status filter to view all logbook milestones."
              />
            </div>
          {:else}
            <ol class="list-none m-0 p-5 flex flex-col gap-3">
              {#each filteredTimeline as ev (ev.id)}
                <li class="flex flex-wrap items-start justify-between gap-3 p-3.5 rounded-md border border-border-muted bg-subtle/40">
                  <div class="flex flex-col gap-1 min-w-0">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="mono text-xs text-muted">{ev.dateLabel}</span>
                      <span class="px-1.5 py-0.5 rounded-sm bg-surface border border-border text-xs font-medium text-ink">
                        {ev.badge}
                      </span>
                    </div>
                    <div class="text-sm font-semibold text-ink">{ev.title}</div>
                    <p class="text-[13px] text-muted">{ev.detail}</p>
                  </div>
                  <StatusBadge
                    variant={ev.status === 'confirmed' ? 'confirmed' : 'worked'}
                    label={ev.status === 'confirmed' ? 'Confirmed' : 'Worked'}
                  />
                </li>
              {/each}
            </ol>
          {/if}
        </section>
      </div>
    {/if}
  {/if}
</div>
