<script>
  import { api } from '../lib/api.js';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let { activeLogbook = null } = $props();

  const MODE_COLUMNS = [
    { key: 'ft8', label: 'FT8' },
    { key: 'cw', label: 'CW' },
    { key: 'ssb', label: 'SSB' },
    { key: 'ft4', label: 'FT4' },
    { key: 'fm', label: 'FM' },
    { key: 'msk144', label: 'MSK144' }
  ];

  let loading = $state(true);
  let error = $state('');
  let stats = $state(null);

  // Drill-down state: null | { type: 'band', band } | { type: 'mode', key, label } | { type: 'cell', band, key, label }
  let drilldown = $state(null);

  async function loadStats(signal) {
    loading = true;
    error = '';
    try {
      stats = await api.get('/demo/stats', {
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

  function formatUtc(iso) {
    if (!iso) return '';
    return `${String(iso).slice(0, 10)} ${String(iso).slice(11, 16)} UTC`;
  }
</script>

<div class="stats-page">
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
    <!-- Breadcrumb bar when drilled down -->
    {#if drilldown && drilldownData}
      <nav class="card breadcrumb-bar" aria-label="Statistics breadcrumb">
        <div class="breadcrumb-trail">
          <button
            type="button"
            class="btn btn-sm"
            onclick={() => (drilldown = null)}
          >
            Back to overview
          </button>
          <ol class="crumb-list">
            <li>
              <button
                type="button"
                class="crumb-link"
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
                  class="crumb-link"
                  onclick={() => (drilldown = { type: 'band', band: drilldown.band })}
                >
                  Band {drilldown.band}
                </button>
              </li>
              <li aria-hidden="true">/</li>
              <li aria-current="page" class="crumb-current">{drilldown.label}</li>
            {:else}
              <li aria-hidden="true">/</li>
              <li aria-current="page" class="crumb-current">{drilldownData.title}</li>
            {/if}
          </ol>
        </div>
        <StatusBadge variant="confirmed" label={drilldownData.subtitle} />
      </nav>

      <section class="card drilldown-card" aria-label="Filtered breakdown">
        <div class="card-header">
          <div>
            <h2 class="card-title">{drilldownData.title} breakdown</h2>
            <p class="card-subtitle">{drilldownData.breakdownTitle}</p>
          </div>
          <button type="button" class="btn btn-sm" onclick={() => (drilldown = null)}>
            Clear filter
          </button>
        </div>
        <div class="card-body drilldown-grid">
          <div class="bar-list">
            {#each drilldownData.breakdown as item}
              <div class="hbar-row">
                <div class="hbar-head">
                  <span class="mono">{item.label}</span>
                  <span class="mono muted">
                    {item.count.toLocaleString()} ({item.pct.toFixed(1)}%)
                  </span>
                </div>
                <div class="hbar-track" aria-hidden="true">
                  <div class="hbar-fill" style={`width: ${Math.max(2, item.pct)}%`}></div>
                </div>
              </div>
            {/each}
          </div>

          <div class="drilldown-records">
            <h3 class="section-subhead">Matching distance records</h3>
            {#if drilldownData.records.length === 0}
              <p class="muted">No distance records logged for this slice.</p>
            {:else}
              <ul class="mini-record-list">
                {#each drilldownData.records as rec}
                  <li>
                    <span class="record-call">
                      <FlagIcon code={rec.country_code} name={rec.country} />
                      <span class="callsign">{rec.call}</span>
                      <span class="muted">{rec.country}</span>
                    </span>
                    <span class="mono">{rec.distance_km.toLocaleString()} km</span>
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        </div>
      </section>
    {/if}

    <!-- Top summary metrics -->
    <section class="summary-grid" aria-label="Logbook summary">
      <div class="card stat-tile">
        <span class="stat-label">Total contacts</span>
        <span class="stat-value mono">{totalQsos.toLocaleString()}</span>
        <span class="stat-meta muted">{activeLogbook?.name || 'Active logbook'}</span>
      </div>

      <div class="card stat-tile">
        <span class="stat-label">Bands worked</span>
        <span class="stat-value mono">{bandRows.length}</span>
        <span class="stat-meta muted">HF, VHF, and UHF</span>
      </div>

      <div class="card stat-tile">
        <span class="stat-label">Modes tracked</span>
        <span class="stat-value mono">
          {MODE_COLUMNS.filter((c) => modeTotals[c.key] > 0).length}
        </span>
        <span class="stat-meta muted">Click matrix headers to filter</span>
      </div>

      <div class="card stat-tile">
        <span class="stat-label">Longest path</span>
        <span class="stat-value mono">
          {longestRecord ? `${longestRecord.distance_km.toLocaleString()} km` : '--'}
        </span>
        <span class="stat-meta muted">
          {#if longestRecord}
            <span class="callsign">{longestRecord.call}</span> on {longestRecord.band}
          {:else}
            No distance records
          {/if}
        </span>
      </div>
    </section>

    <!-- Band x Mode interactive matrix -->
    <section class="card" aria-label="Band and mode matrix">
      <div class="card-header">
        <div>
          <h2 class="card-title">Band and mode matrix</h2>
          <p class="card-subtitle">
            Select any band, mode header, or cell count to drill into its breakdown.
          </p>
        </div>
      </div>

      <div class="table-wrap matrix-table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">Band</th>
              {#each MODE_COLUMNS as col}
                <th scope="col" class="num">
                  <button
                    type="button"
                    class="matrix-header-btn"
                    class:active={drilldown?.type === 'mode' && drilldown.key === col.key}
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
              <tr>
                <th scope="row">
                  <button
                    type="button"
                    class="matrix-band-btn mono"
                    class:active={drilldown?.type === 'band' && drilldown.band === row.band}
                    onclick={() => (drilldown = { type: 'band', band: row.band })}
                  >
                    {row.band}
                  </button>
                </th>
                {#each MODE_COLUMNS as col}
                  {@const count = Number(row[col.key] || 0)}
                  <td class="num" style={cellTintStyle(count)}>
                    {#if count > 0}
                      <button
                        type="button"
                        class="matrix-cell-btn mono"
                        class:active={drilldown?.type === 'cell' &&
                          drilldown.band === row.band &&
                          drilldown.key === col.key}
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
                      <span class="muted">0</span>
                    {/if}
                  </td>
                {/each}
                <td class="num total-col">
                  <strong>{Number(row.total || 0).toLocaleString()}</strong>
                </td>
              </tr>
            {/each}
          </tbody>
          <tfoot>
            <tr class="totals-row">
              <th scope="row">Total</th>
              {#each MODE_COLUMNS as col}
                <td class="num">{modeTotals[col.key].toLocaleString()}</td>
              {/each}
              <td class="num">{totalQsos.toLocaleString()}</td>
            </tr>
          </tfoot>
        </table>
      </div>
    </section>

    <!-- Yearly QSO chart -->
    <section class="card" aria-label="Contacts by year">
      <div class="card-header">
        <div>
          <h2 class="card-title">Yearly contacts</h2>
          <p class="card-subtitle">Annual QSO volume across the logbook.</p>
        </div>
      </div>
      <div class="card-body">
        <figure class="yearly-figure">
          <div class="yearly-bars" role="list" aria-label="Yearly QSO bar chart">
            {#each yearlyRows as item (item.year)}
              {@const pct = Math.max(4, (Number(item.qsos || 0) / maxYearly) * 100)}
              <div class="year-col" role="listitem">
                <span class="year-count mono">{Number(item.qsos || 0).toLocaleString()}</span>
                <div class="year-track" aria-hidden="true">
                  <div class="year-bar" style={`height: ${pct}%`}></div>
                </div>
                <span class="year-label mono">{item.year}</span>
              </div>
            {/each}
          </div>
          <figcaption class="sr-only">
            Yearly contact totals from {yearlyRows[0]?.year} to {yearlyRows[yearlyRows.length - 1]?.year}.
          </figcaption>
        </figure>
      </div>
    </section>

    <!-- Continents + Top DXCC -->
    <div class="two-col-grid">
      <section class="card" aria-label="Continents distribution">
        <div class="card-header">
          <div>
            <h2 class="card-title">Continents</h2>
            <p class="card-subtitle">Share of contacts by continent.</p>
          </div>
        </div>
        <div class="card-body bar-list">
          {#each continentRows as item (item.continent)}
            {@const pct = (Number(item.qsos || 0) / totalContinents) * 100}
            <div class="hbar-row">
              <div class="hbar-head">
                <span class="entity-inline">
                  <span class="continent-code mono">{item.continent}</span>
                  <span>{item.name}</span>
                </span>
                <span class="mono muted">
                  {Number(item.qsos || 0).toLocaleString()} ({pct.toFixed(1)}%)
                </span>
              </div>
              <div class="hbar-track" aria-hidden="true">
                <div class="hbar-fill" style={`width: ${Math.max(2, pct)}%`}></div>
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
        <div class="card-body bar-list">
          {#each topDxccRows as item (item.dxcc)}
            {@const pct = (Number(item.qsos || 0) / maxDxcc) * 100}
            <div class="hbar-row">
              <div class="hbar-head">
                <span class="entity-inline">
                  <FlagIcon code={item.country_code} name={item.entity} />
                  <span>{item.entity}</span>
                  <span class="mono muted">#{item.dxcc}</span>
                </span>
                <span class="mono">{Number(item.qsos || 0).toLocaleString()}</span>
              </div>
              <div class="hbar-track" aria-hidden="true">
                <div class="hbar-fill hbar-secondary" style={`width: ${Math.max(3, pct)}%`}></div>
              </div>
            </div>
          {/each}
        </div>
      </section>
    </div>

    <!-- Distance records -->
    <section class="card" aria-label="Distance records">
      <div class="card-header">
        <div>
          <h2 class="card-title">Distance records</h2>
          <p class="card-subtitle">Longest great-circle paths logged per band.</p>
        </div>
      </div>
      <div class="table-wrap matrix-table-wrap">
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
            {#each distanceRecords as rec (rec.call + rec.band + rec.qso_start)}
              <tr>
                <td class="mono">{rec.band}</td>
                <td class="callsign">{rec.call}</td>
                <td>
                  <span class="entity-inline">
                    <FlagIcon code={rec.country_code} name={rec.country} />
                    <span>{rec.country}</span>
                  </span>
                </td>
                <td class="mono">{rec.mode}</td>
                <td class="num">{Number(rec.distance_km || 0).toLocaleString()} km</td>
                <td class="utc-time">{formatUtc(rec.qso_start)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>
  {/if}
</div>

<style>
  .stats-page {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .breadcrumb-bar {
    padding: var(--space-3) var(--space-4);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .breadcrumb-trail {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
  }

  .crumb-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  .crumb-link {
    border: none;
    background: transparent;
    padding: 0;
    color: var(--accent);
    font: inherit;
    cursor: pointer;
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  .crumb-current {
    color: var(--text-primary);
    font-weight: 600;
  }

  .drilldown-grid {
    display: grid;
    grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr);
    gap: var(--space-5);
  }

  .section-subhead {
    font-size: 0.875rem;
    font-weight: 600;
    margin-bottom: var(--space-3);
  }

  .mini-record-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .mini-record-list li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-md);
    font-size: 0.875rem;
  }

  .record-call {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }

  .summary-grid {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--space-4);
  }

  .stat-tile {
    padding: var(--space-4) var(--space-5);
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .stat-label {
    font-size: 0.875rem;
    color: var(--text-secondary);
    font-weight: 500;
  }

  .stat-value {
    font-size: 1.625rem;
    font-weight: 700;
    line-height: 1.2;
    color: var(--text-primary);
  }

  .stat-meta {
    font-size: 0.8125rem;
  }

  .matrix-table-wrap {
    border: none;
    border-radius: 0 0 var(--radius-lg) var(--radius-lg);
  }

  .matrix-header-btn,
  .matrix-band-btn,
  .matrix-cell-btn {
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
    padding: 0.125rem 0.375rem;
    transition: background-color var(--transition-fast), border-color var(--transition-fast);
  }

  .matrix-header-btn {
    color: var(--text-primary);
    font-weight: 600;
  }

  .matrix-band-btn {
    font-weight: 600;
    color: var(--accent);
  }

  .matrix-header-btn:hover,
  .matrix-band-btn:hover,
  .matrix-cell-btn:hover {
    background-color: var(--bg-subtle);
    border-color: var(--border-default);
  }

  .matrix-header-btn.active,
  .matrix-band-btn.active,
  .matrix-cell-btn.active {
    background-color: var(--status-confirmed-bg);
    border-color: var(--status-confirmed);
    color: var(--status-confirmed);
    font-weight: 600;
  }

  .totals-row th,
  .totals-row td {
    background-color: var(--bg-subtle);
    border-top: 1px solid var(--border-default);
    font-weight: 600;
  }

  .total-col {
    background-color: var(--bg-subtle);
  }

  .yearly-figure {
    margin: 0;
  }

  .yearly-bars {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(64px, 1fr));
    gap: var(--space-4);
    align-items: end;
    height: 210px;
    padding-top: var(--space-2);
  }

  .year-col {
    height: 100%;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--space-2);
  }

  .year-count {
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .year-track {
    flex: 1;
    width: 100%;
    max-width: 56px;
    display: flex;
    align-items: flex-end;
    background-color: var(--bg-subtle);
    border-radius: var(--radius-sm);
    overflow: hidden;
  }

  .year-bar {
    width: 100%;
    background-color: var(--status-confirmed);
    border-radius: var(--radius-sm) var(--radius-sm) 0 0;
    transition: height var(--transition-fast);
  }

  .year-label {
    font-size: 0.875rem;
    font-weight: 600;
  }

  .two-col-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-5);
  }

  .bar-list {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .hbar-row {
    display: flex;
    flex-direction: column;
    gap: 0.375rem;
  }

  .hbar-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    font-size: 0.875rem;
  }

  .hbar-track {
    height: 8px;
    border-radius: 999px;
    background-color: var(--bg-subtle);
    overflow: hidden;
  }

  .hbar-fill {
    height: 100%;
    border-radius: 999px;
    background-color: var(--status-confirmed);
  }

  .hbar-secondary {
    background-color: var(--status-worked);
  }

  .entity-inline {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }

  .continent-code {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 28px;
    padding: 0.0625rem 0.375rem;
    border-radius: var(--radius-sm);
    background-color: var(--bg-subtle);
    border: 1px solid var(--border-default);
    font-size: 0.75rem;
    font-weight: 600;
  }

  @media (max-width: 960px) {
    .summary-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .two-col-grid,
    .drilldown-grid {
      grid-template-columns: 1fr;
    }
  }

  @media (max-width: 520px) {
    .summary-grid {
      grid-template-columns: 1fr;
    }
  }
</style>
