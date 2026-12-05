<script>
  import { api } from '../lib/api.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  let { activeLogbook = null, demoMode = false, onNavigate = null } = $props();

  const ON_AIR_TABS = [
    { id: 'satellites', label: 'Satellites & passes' },
    { id: 'dxpeditions', label: 'DXpeditions' },
    { id: 'contests', label: 'Contests' }
  ];

  function handleOnAirNav(id) {
    if (id === 'satellites') return;
    onNavigate?.(id);
  }

  const PASS_PRESET_KEY = 'signalbook.satellites.passPreset';
  const HOURS_24 = Array.from({ length: 24 }, (_, idx) => idx);

  const AMSAT_STATES = {
    heard: {
      code: 'H',
      label: 'Heard',
      cls: 'text-confirmed bg-confirmed-bg border-confirmed/35'
    },
    crew_active: {
      code: 'C',
      label: 'Crew active',
      cls: 'text-queued bg-queued-bg border-queued/35'
    },
    telemetry: {
      code: 'T',
      label: 'Telemetry only',
      cls: 'text-worked bg-worked-bg border-worked/35'
    },
    not_heard: {
      code: 'N',
      label: 'Not heard',
      cls: 'text-alert bg-alert-bg border-alert/35'
    },
    no_report: {
      code: '·',
      label: 'No report',
      cls: 'text-muted/60 bg-subtle border-border-muted'
    }
  };

  // Demo fallback metadata when Hamsat alert rows omit user-specific grid or LoTW history.
  const DEMO_GRID_STATUS = {
    EN25: 'confirmed',
    FK68: 'confirmed',
    EN26: 'unworked',
    DN40: 'worked'
  };

  const DEMO_LOTW_LAST_SEEN = {
    'K0JM/R': '2026-11-27',
    N7BHC: '2026-11-18',
    'KP4/KF0ACN': '2026-11-28'
  };

  function loadStoredPreset() {
    const defaults = {
      stationGrid: 'EN34',
      minElevation: 0,
      minAzimuth: 0,
      maxAzimuth: 360,
      satFilter: 'all',
      timeWindow: 'all'
    };
    if (typeof window === 'undefined') return defaults;
    try {
      const raw = window.localStorage.getItem(PASS_PRESET_KEY);
      if (!raw) return defaults;
      const parsed = JSON.parse(raw);
      return {
        stationGrid: typeof parsed.stationGrid === 'string' ? parsed.stationGrid : defaults.stationGrid,
        minElevation: Number.isFinite(Number(parsed.minElevation)) ? Number(parsed.minElevation) : 0,
        minAzimuth: Number.isFinite(Number(parsed.minAzimuth)) ? Number(parsed.minAzimuth) : 0,
        maxAzimuth: Number.isFinite(Number(parsed.maxAzimuth)) ? Number(parsed.maxAzimuth) : 360,
        satFilter: typeof parsed.satFilter === 'string' ? parsed.satFilter : 'all',
        timeWindow: typeof parsed.timeWindow === 'string' ? parsed.timeWindow : 'all'
      };
    } catch {
      return defaults;
    }
  }

  const initialPreset = loadStoredPreset();

  let activeTab = $state('passes'); // 'passes' | 'amsat' | 'hamsat'
  let passSearchOpen = $state(false);
  let stationGrid = $state(initialPreset.stationGrid);
  let appliedGrid = $state(initialPreset.stationGrid.trim().toUpperCase());
  let minElevation = $state(initialPreset.minElevation);
  let minAzimuth = $state(initialPreset.minAzimuth);
  let maxAzimuth = $state(initialPreset.maxAzimuth);
  let satFilter = $state(initialPreset.satFilter);
  let timeWindow = $state(initialPreset.timeWindow);
  let presetSaved = $state(false);
  let workableOnly = $state(false);

  let loading = $state(true);
  let error = $state('');
  let satData = $state(null);

  function applyStationGrid() {
    const normalized = stationGrid.trim().toUpperCase();
    stationGrid = normalized;
    if (normalized !== appliedGrid) {
      appliedGrid = normalized;
    }
  }

  function savePassPreset() {
    applyStationGrid();
    if (typeof window === 'undefined') return;
    try {
      window.localStorage.setItem(
        PASS_PRESET_KEY,
        JSON.stringify({
          stationGrid: stationGrid.trim().toUpperCase(),
          minElevation: Number(minElevation || 0),
          minAzimuth: Number(minAzimuth || 0),
          maxAzimuth: Number(maxAzimuth || 360),
          satFilter,
          timeWindow
        })
      );
      presetSaved = true;
      setTimeout(() => {
        presetSaved = false;
      }, 2200);
    } catch {
      // Ignore storage write errors in restricted contexts.
    }
  }

  function resetPassFilters() {
    minElevation = 0;
    minAzimuth = 0;
    maxAzimuth = 360;
    satFilter = 'all';
    timeWindow = 'all';
  }

  async function loadSatellites(signal) {
    loading = true;
    error = '';
    try {
      const query = {};
      if (activeLogbook?.id) query.logbook_id = activeLogbook.id;
      const grid = appliedGrid.trim().toUpperCase();
      if (grid) query.grid = grid;
      satData = await api.get('/satellites', {
        signal,
        query: Object.keys(query).length > 0 ? query : undefined
      });
    } catch (err) {
      if (err?.name === 'AbortError') return;
      error = err instanceof Error ? err.message : 'Unable to load satellite schedules.';
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const _lb = activeLogbook?.id;
    const _grid = appliedGrid;
    const controller = new AbortController();
    loadSatellites(controller.signal);
    return () => controller.abort();
  });

  let passes = $derived(satData?.passes || []);
  let amsatRows = $derived(satData?.amsat_status || []);
  let hamsatAlerts = $derived(satData?.hamsat_alerts || []);

  let availableSatellites = $derived.by(() => {
    const seen = new Set();
    for (const p of passes) {
      if (p.sat_name) seen.add(p.sat_name);
    }
    return Array.from(seen);
  });

  let passFilterCount = $derived.by(() => {
    let count = 0;
    if (Number(minElevation || 0) > 0) count += 1;
    if (Number(minAzimuth || 0) > 0 || Number(maxAzimuth ?? 360) < 360) count += 1;
    if (satFilter !== 'all') count += 1;
    if (timeWindow !== 'all') count += 1;
    return count;
  });

  let filteredPasses = $derived.by(() => {
    const elThreshold = Math.max(0, Math.min(90, Number(minElevation || 0)));
    const azMin = Math.max(0, Math.min(360, Number(minAzimuth || 0)));
    const azMax = Math.max(0, Math.min(360, Number(maxAzimuth ?? 360)));

    let windowLimitMs = null;
    if (timeWindow !== 'all' && passes.length > 0) {
      const hours = Number(timeWindow);
      const earliest = Math.min(
        ...passes.map((p) => Date.parse(p.aos_utc)).filter((t) => !Number.isNaN(t))
      );
      if (Number.isFinite(earliest) && Number.isFinite(hours)) {
        windowLimitMs = earliest + hours * 3600 * 1000;
      }
    }

    return passes.filter((p) => {
      if (Number(p.max_elevation || 0) < elThreshold) return false;
      if (satFilter !== 'all' && p.sat_name !== satFilter) return false;

      const aosAz = Number(p.aos_azimuth ?? 0);
      const losAz = Number(p.los_azimuth ?? 0);
      if (azMin > 0 || azMax < 360) {
        const aosInRange = aosAz >= azMin && aosAz <= azMax;
        const losInRange = losAz >= azMin && losAz <= azMax;
        if (!aosInRange && !losInRange) return false;
      }

      if (windowLimitMs !== null) {
        const aosMs = Date.parse(p.aos_utc);
        if (!Number.isNaN(aosMs) && aosMs > windowLimitMs) return false;
      }

      return true;
    });
  });

  let amsatKpis = $derived.by(() => {
    const reporting = amsatRows.length;
    const activeLastHour = amsatRows.filter((row) => {
      const series = Array.isArray(row.hours) && row.hours.length > 0 ? row.hours : row.slots || [];
      if (series.length === 0) return false;
      const latest = String(series[series.length - 1] || '').toLowerCase();
      return latest === 'heard' || latest === 'crew_active';
    }).length;
    const nextPass = passes.length > 0 ? passes[0] : null;
    return { reporting, activeLastHour, nextPass };
  });

  let passSatNames = $derived(new Set(passes.map((p) => p.sat_name)));

  function isAlertWorkable(alert) {
    if (typeof alert?.workable === 'boolean') return alert.workable;
    if (passSatNames.has(alert?.sat_name)) return true;
    const grids = alert?.grids || [];
    return grids.some((g) => gridStatusFor(alert, g) === 'unworked');
  }

  let enrichedHamsatAlerts = $derived(
    hamsatAlerts.map((alert) => ({
      ...alert,
      isWorkable: isAlertWorkable(alert)
    }))
  );

  let workableCount = $derived(
    enrichedHamsatAlerts.filter((a) => a.isWorkable).length
  );

  let visibleHamsatAlerts = $derived(
    workableOnly
      ? enrichedHamsatAlerts.filter((a) => a.isWorkable)
      : enrichedHamsatAlerts
  );

  let satTabs = $derived([
    { id: 'passes', label: 'Upcoming passes', count: filteredPasses.length },
    { id: 'amsat', label: 'AMSAT status', count: amsatRows.length },
    { id: 'hamsat', label: 'Hamsat activations', count: hamsatAlerts.length }
  ]);

  function expandTo24Hours(series) {
    if (!Array.isArray(series) || series.length === 0) {
      return HOURS_24.map(() => 'no_report');
    }
    if (series.length >= 24) {
      return series.slice(series.length - 24);
    }
    const result = [];
    for (let h = 0; h < 24; h += 1) {
      const idx = Math.min(series.length - 1, Math.floor((h * series.length) / 24));
      result.push(series[idx]);
    }
    return result;
  }

  function formatUtcTime(iso) {
    if (!iso) return '--';
    return `${String(iso).slice(11, 16)} UTC`;
  }

  function formatUtcDateTime(iso) {
    if (!iso) return '--';
    return `${String(iso).slice(0, 10)} ${String(iso).slice(11, 16)} UTC`;
  }

  function formatDuration(aosIso, losIso) {
    const start = Date.parse(aosIso);
    const end = Date.parse(losIso);
    if (Number.isNaN(start) || Number.isNaN(end) || end <= start) return '--';
    const mins = Math.round((end - start) / 60000);
    return `${mins} min`;
  }

  function formatFreqMHz(hz) {
    const num = Number(hz || 0);
    if (!num) return '--';
    return `${(num / 1_000_000).toFixed(3)} MHz`;
  }

  function slotMeta(raw) {
    const key = String(raw || '').toLowerCase();
    return AMSAT_STATES[key] || AMSAT_STATES.no_report;
  }

  function latestAmsatBadge(series) {
    if (!Array.isArray(series) || series.length === 0) {
      return { variant: 'unworked', label: 'No report' };
    }
    for (let i = series.length - 1; i >= 0; i -= 1) {
      const state = String(series[i] || '').toLowerCase();
      if (!state || state === 'no_report') continue;
      if (state === 'heard') return { variant: 'confirmed', label: 'Heard' };
      if (state === 'crew_active') return { variant: 'queued', label: 'Crew active' };
      if (state === 'telemetry') return { variant: 'worked', label: 'Telemetry only' };
      if (state === 'not_heard') return { variant: 'alert', label: 'Not heard' };
    }
    return { variant: 'unworked', label: 'No report' };
  }

  function gridStatusFor(alert, grid) {
    if (alert?.grid_status && alert.grid_status[grid]) {
      return alert.grid_status[grid];
    }
    if (demoMode && DEMO_GRID_STATUS[grid]) {
      return DEMO_GRID_STATUS[grid];
    }
    return 'unworked';
  }

  function lotwDateFor(alert) {
    if (alert?.lotw_last_upload) return alert.lotw_last_upload;
    if (demoMode && DEMO_LOTW_LAST_SEEN[alert?.call]) {
      return DEMO_LOTW_LAST_SEEN[alert.call];
    }
    return null;
  }
</script>

<div class="flex flex-col gap-4">
  <TabBar
    tabs={ON_AIR_TABS}
    active="satellites"
    ariaLabel="On-Air tools"
    compact={true}
    onSelect={handleOnAirNav}
  />

  <div class="flex flex-wrap items-center justify-between gap-3">
    <h1 class="text-xl font-semibold tracking-tight text-ink">Satellites</h1>
  </div>

  {#if loading && !satData}
    <StateBox
      state="loading"
      title="Loading satellite predictions"
      message="Fetching upcoming passes, AMSAT transponder reports, and Hamsat activations."
    />
  {:else if error}
    <StateBox
      state="error"
      title="Could not load satellite data"
      message={error}
      onRetry={() => loadSatellites()}
    />
  {:else if !satData}
    <StateBox
      state="empty"
      title="No satellite data available"
      message="Wait for the next TLE and AMSAT status sync from the background worker."
    />
  {:else}
    <section class="card overflow-hidden" aria-label="Satellite views">
      <div class="flex flex-wrap items-center justify-between gap-3 px-4 pt-2 border-b border-border bg-surface">
        <div class="-mb-px">
          <TabBar
            tabs={satTabs}
            active={activeTab}
            ariaLabel="Satellite sections"
            onSelect={(id) => (activeTab = id)}
          />
        </div>

        {#if activeTab === 'passes'}
          <div class="inline-flex flex-wrap items-center gap-2 pb-2">
            <button
              type="button"
              class="btn btn-sm"
              class:btn-primary={passSearchOpen}
              aria-expanded={passSearchOpen}
              aria-controls="sat-pass-search"
              onclick={() => (passSearchOpen = !passSearchOpen)}
            >
              <span>Pass search</span>
              {#if passFilterCount > 0}
                <span
                  class="inline-flex items-center justify-center min-w-5 h-5 px-1.5 rounded-full text-[11px] font-mono font-semibold tabular-nums {passSearchOpen
                    ? 'bg-surface/20 text-accent-contrast'
                    : 'bg-confirmed-bg text-confirmed'}"
                >
                  {passFilterCount}
                </span>
              {/if}
            </button>
            {#if passFilterCount > 0}
              <button type="button" class="btn btn-sm btn-ghost" onclick={resetPassFilters}>
                Reset
              </button>
            {/if}
          </div>
        {:else if activeTab === 'hamsat'}
          <div class="inline-flex items-center gap-2 pb-2">
            <button
              type="button"
              class="btn btn-sm"
              class:btn-primary={workableOnly}
              aria-pressed={workableOnly}
              onclick={() => (workableOnly = !workableOnly)}
            >
              <span>Workable only</span>
              <span
                class="inline-flex items-center justify-center min-w-5 h-5 px-1.5 rounded-full text-[11px] font-mono font-semibold tabular-nums {workableOnly
                  ? 'bg-surface/20 text-accent-contrast'
                  : 'bg-confirmed-bg text-confirmed'}"
              >
                {workableCount}
              </span>
            </button>
          </div>
        {/if}
      </div>

      {#if activeTab === 'passes'}
        <div id="panel-passes" role="tabpanel" aria-labelledby="tab-passes">
          {#if passSearchOpen}
            <div
              id="sat-pass-search"
              class="px-5 py-4 border-b border-border-muted bg-subtle/60 grid grid-cols-1 md:grid-cols-2 gap-4"
            >
              <div class="p-4 rounded-md border border-border-muted bg-surface flex flex-col gap-3">
                <h2 class="text-sm font-semibold text-ink">Your station</h2>
                <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div class="flex flex-col gap-1">
                    <label for="sat-station-grid" class="text-xs font-medium text-muted">Grid square</label>
                    <input
                      id="sat-station-grid"
                      type="text"
                      maxlength="8"
                      class="input !h-8 !min-h-8 !py-0 !px-2.5 text-[13px] mono uppercase"
                      placeholder="EN34"
                      bind:value={stationGrid}
                      onchange={applyStationGrid}
                      onkeydown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault();
                          applyStationGrid();
                        }
                      }}
                    />
                  </div>

                  <div class="flex flex-col gap-1">
                    <label for="sat-min-el" class="text-xs font-medium text-muted">
                      Min elevation ({minElevation}°)
                    </label>
                    <div class="flex items-center gap-2">
                      <input
                        id="sat-min-el"
                        type="range"
                        min="0"
                        max="90"
                        step="5"
                        class="flex-1 accent-accent"
                        bind:value={minElevation}
                      />
                      <input
                        type="number"
                        min="0"
                        max="90"
                        aria-label="Minimum elevation degrees"
                        class="input !w-16 !h-8 !min-h-8 !py-0 !px-2 text-xs mono text-right"
                        bind:value={minElevation}
                      />
                    </div>
                  </div>

                  <div class="flex flex-col gap-1">
                    <label for="sat-min-az" class="text-xs font-medium text-muted">Min azimuth (0–360°)</label>
                    <input
                      id="sat-min-az"
                      type="number"
                      min="0"
                      max="360"
                      class="input !h-8 !min-h-8 !py-0 !px-2.5 text-[13px] mono"
                      bind:value={minAzimuth}
                    />
                  </div>

                  <div class="flex flex-col gap-1">
                    <label for="sat-max-az" class="text-xs font-medium text-muted">Max azimuth (0–360°)</label>
                    <input
                      id="sat-max-az"
                      type="number"
                      min="0"
                      max="360"
                      class="input !h-8 !min-h-8 !py-0 !px-2.5 text-[13px] mono"
                      bind:value={maxAzimuth}
                    />
                  </div>
                </div>
              </div>

              <div class="p-4 rounded-md border border-border-muted bg-surface flex flex-col justify-between gap-3">
                <div class="flex flex-col gap-3">
                  <h2 class="text-sm font-semibold text-ink">Satellite and time window</h2>
                  <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div class="flex flex-col gap-1">
                      <label for="sat-name-filter" class="text-xs font-medium text-muted">Satellite</label>
                      <select
                        id="sat-name-filter"
                        class="select !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-[13px]"
                        bind:value={satFilter}
                      >
                        <option value="all">All satellites</option>
                        {#each availableSatellites as name}
                          <option value={name}>{name}</option>
                        {/each}
                      </select>
                    </div>

                    <div class="flex flex-col gap-1">
                      <label for="sat-time-window" class="text-xs font-medium text-muted">Time window</label>
                      <select
                        id="sat-time-window"
                        class="select !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-[13px]"
                        bind:value={timeWindow}
                      >
                        <option value="all">All upcoming passes</option>
                        <option value="3">Next 3 hours</option>
                        <option value="6">Next 6 hours</option>
                        <option value="12">Next 12 hours</option>
                        <option value="24">Next 24 hours</option>
                      </select>
                    </div>
                  </div>
                </div>

                <div class="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-border-muted">
                  <span class="text-xs text-muted">
                    {#if presetSaved}
                      <span class="text-confirmed font-medium">Preset saved to this browser.</span>
                    {:else}
                      Save station and pass filters for your next visit.
                    {/if}
                  </span>
                  <div class="inline-flex items-center gap-2">
                    <button type="button" class="btn btn-sm" onclick={resetPassFilters}>
                      Reset
                    </button>
                    <button type="button" class="btn btn-sm btn-primary" onclick={savePassPreset}>
                      Save preset
                    </button>
                  </div>
                </div>
              </div>
            </div>
          {/if}

          {#if filteredPasses.length === 0}
            <div class="card-body">
              <StateBox
                state="empty"
                title="No passes match your search criteria"
                message="Lower the minimum elevation or widen the azimuth and satellite filters to see more passes."
              />
            </div>
          {:else}
            <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
              <table class="data-table">
                <thead>
                  <tr>
                    <th scope="col">Satellite</th>
                    <th scope="col">Mode</th>
                    <th scope="col">AOS UTC</th>
                    <th scope="col">LOS UTC</th>
                    <th scope="col">Duration</th>
                    <th scope="col">Max elevation</th>
                    <th scope="col">Azimuth (AOS to LOS)</th>
                    <th scope="col">Uplink / Downlink</th>
                  </tr>
                </thead>
                <tbody>
                  {#each filteredPasses as pass, idx (`${pass.sat_name}|${pass.aos_utc}|${idx}`)}
                    <tr>
                      <td>
                        <div class="flex flex-col gap-0.5">
                          <span class="callsign">{pass.sat_name}</span>
                          <span class="mono text-xs text-muted">NORAD {pass.norad_id}</span>
                        </div>
                      </td>
                      <td>{pass.mode}</td>
                      <td class="utc-time">{formatUtcDateTime(pass.aos_utc)}</td>
                      <td class="utc-time">{formatUtcTime(pass.los_utc)}</td>
                      <td class="mono">{formatDuration(pass.aos_utc, pass.los_utc)}</td>
                      <td>
                        <div class="flex items-center gap-2 min-w-28">
                          <span class="mono min-w-8 font-semibold">{pass.max_elevation}°</span>
                          <div class="flex-1 h-2 rounded-full bg-subtle overflow-hidden" aria-hidden="true">
                            <div
                              class="h-full rounded-full bg-confirmed"
                              style={`width: ${Math.min(100, Math.round((pass.max_elevation / 90) * 100))}%`}
                            ></div>
                          </div>
                        </div>
                      </td>
                      <td class="mono">{pass.aos_azimuth}° to {pass.los_azimuth}°</td>
                      <td>
                        {#if pass.uplink_hz || pass.downlink_hz}
                          <div class="flex flex-col gap-0.5 text-[13px] mono">
                            {#if pass.uplink_hz}
                              <span>Up {formatFreqMHz(pass.uplink_hz)}</span>
                            {/if}
                            {#if pass.downlink_hz}
                              <span class="text-muted">Down {formatFreqMHz(pass.downlink_hz)}</span>
                            {/if}
                          </div>
                        {:else}
                          <span class="text-xs text-muted">--</span>
                        {/if}
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </div>
      {:else if activeTab === 'amsat'}
        <div id="panel-amsat" role="tabpanel" aria-labelledby="tab-amsat">
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3 p-4 border-b border-border-muted bg-subtle/40">
            <div class="px-4 py-3 rounded-md border border-border-muted bg-surface flex flex-col gap-0.5">
              <span class="text-xs font-medium text-muted">Satellites reporting</span>
              <span class="text-2xl font-bold leading-tight text-ink mono tabular-nums">
                {amsatKpis.reporting}
              </span>
              <span class="text-xs text-muted">With reports in the past 24h on status.amsat.org</span>
            </div>

            <div class="px-4 py-3 rounded-md border border-border-muted bg-surface flex flex-col gap-0.5">
              <span class="text-xs font-medium text-muted">Active last hour</span>
              <span class="text-2xl font-bold leading-tight text-confirmed mono tabular-nums">
                {amsatKpis.activeLastHour}
              </span>
              <span class="text-xs text-muted">Heard or crew active in latest hour</span>
            </div>

            <div class="px-4 py-3 rounded-md border border-border-muted bg-surface flex flex-col gap-0.5">
              <span class="text-xs font-medium text-muted">Next pass</span>
              {#if amsatKpis.nextPass}
                <span class="text-lg font-bold leading-tight text-ink callsign truncate">
                  {amsatKpis.nextPass.sat_name}
                  <span class="mono font-semibold text-confirmed text-sm ml-1">
                    {amsatKpis.nextPass.max_elevation}°
                  </span>
                </span>
                <span class="text-xs text-muted utc-time">
                  AOS {formatUtcTime(amsatKpis.nextPass.aos_utc)}
                </span>
              {:else}
                <span class="text-lg font-bold leading-tight text-muted mono">--</span>
                <span class="text-xs text-muted">No upcoming passes loaded</span>
              {/if}
            </div>
          </div>

          <div
            class="flex flex-wrap items-center gap-4 px-5 py-3 border-b border-border-muted bg-subtle text-[13px] text-muted"
            aria-label="AMSAT status legend"
          >
            <span class="inline-flex items-center gap-1.5">
              <span class="inline-flex items-center justify-center w-6 h-5 rounded-sm border font-mono text-xs font-semibold text-confirmed bg-confirmed-bg border-confirmed/35">
                H
              </span>
              <span>Heard</span>
            </span>

            <span class="inline-flex items-center gap-1.5">
              <span class="inline-flex items-center justify-center w-6 h-5 rounded-sm border font-mono text-xs font-semibold text-queued bg-queued-bg border-queued/35">
                C
              </span>
              <span>Crew active</span>
            </span>

            <span class="inline-flex items-center gap-1.5">
              <span class="inline-flex items-center justify-center w-6 h-5 rounded-sm border font-mono text-xs font-semibold text-worked bg-worked-bg border-worked/35">
                T
              </span>
              <span>Telemetry only</span>
            </span>

            <span class="inline-flex items-center gap-1.5">
              <span class="inline-flex items-center justify-center w-6 h-5 rounded-sm border font-mono text-xs font-semibold text-alert bg-alert-bg border-alert/35">
                N
              </span>
              <span>Not heard</span>
            </span>

            <span class="inline-flex items-center gap-1.5">
              <span class="inline-flex items-center justify-center w-6 h-5 rounded-sm border font-mono text-xs font-semibold text-muted/60 bg-subtle border-border-muted">
                ·
              </span>
              <span>No report</span>
            </span>

            <span class="text-xs text-muted ml-auto">
              24-hour pill timeline from 24h ago (left) to current hour (right)
            </span>
          </div>

          {#if amsatRows.length === 0}
            <div class="card-body">
              <StateBox
                state="empty"
                title="No AMSAT status reports"
                message="Transponder reports appear here after the 15-minute AMSAT sync completes."
              />
            </div>
          {:else}
            <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
              <table class="data-table">
                <thead>
                  <tr>
                    <th scope="col">Satellite</th>
                    <th scope="col">Mode</th>
                    <th scope="col">Next AOS</th>
                    <th scope="col">
                      <div class="flex items-center justify-between gap-2 min-w-[576px]">
                        <span>24-hour status timeline</span>
                        <span class="mono text-[11px] font-normal text-muted">24h ago to now</span>
                      </div>
                    </th>
                    <th scope="col">Latest</th>
                  </tr>
                </thead>
                <tbody>
                  {#each amsatRows as row, idx (`${row.sat_name}|${row.mode}|${idx}`)}
                    {@const series = Array.isArray(row.hours) && row.hours.length > 0 ? row.hours : row.slots}
                    {@const latest = latestAmsatBadge(series)}
                    {@const hours = expandTo24Hours(series)}
                    <tr>
                      <td class="whitespace-nowrap">
                        <div class="inline-flex items-center gap-1.5">
                          <span class="callsign">{row.sat_name}</span>
                          {#if row.report_count > 0}
                            <span
                              class="px-1.5 py-0.5 rounded bg-subtle border border-border-muted mono text-[11px] text-muted"
                              title={`${row.report_count} reports in past 24h`}
                            >
                              {row.report_count}
                            </span>
                          {/if}
                        </div>
                      </td>
                      <td class="whitespace-nowrap">{row.mode}</td>
                      <td class="whitespace-nowrap mono text-xs">
                        {#if row.next_aos}
                          <span class="text-ink">{formatUtcTime(row.next_aos)}</span>
                          {#if row.next_max_el}
                            <span class="text-muted ml-1">{row.next_max_el}°</span>
                          {/if}
                        {:else}
                          <span class="text-muted">--</span>
                        {/if}
                      </td>
                      <td>
                        <div class="grid grid-cols-24 gap-1 min-w-[576px]" role="list" aria-label={`${row.sat_name} 24-hour timeline`}>
                          {#each hours as slot, hourIdx}
                            {@const meta = slotMeta(slot)}
                            {@const hoursAgo = 23 - hourIdx}
                            {@const ageText = hoursAgo === 0 ? 'Current hour' : `${hoursAgo}h ago`}
                            <span
                              role="listitem"
                              class={`inline-flex items-center justify-center h-6 rounded-xs border font-mono text-[11px] font-semibold leading-none select-none ${meta.cls}`}
                              title={`${row.sat_name} (${row.mode}) — ${ageText}: ${meta.label}`}
                              aria-label={`${row.sat_name} ${ageText}: ${meta.label}`}
                            >
                              {meta.code}
                            </span>
                          {/each}
                        </div>
                        <div class="flex items-center justify-between mt-1 text-[10px] mono text-muted min-w-[576px]">
                          <span>-24h</span>
                          <span>-18h</span>
                          <span>-12h</span>
                          <span>-6h</span>
                          <span>Now</span>
                        </div>
                      </td>
                      <td class="whitespace-nowrap">
                        <StatusBadge variant={latest.variant} label={latest.label} />
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </div>
      {:else}
        <div id="panel-hamsat" role="tabpanel" aria-labelledby="tab-hamsat" class="card-body">
          {#if visibleHamsatAlerts.length === 0}
            <StateBox
              state="empty"
              title={workableOnly ? 'No workable Hamsat activations right now' : 'No upcoming Hamsat activations'}
              message={workableOnly
                ? 'Disable the Workable only filter to view all scheduled satellite rover activations.'
                : 'Scheduled satellite rover activations will appear here when published on Hamsat.'}
            />
          {:else}
            <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
              {#each visibleHamsatAlerts as alert, idx (`${alert.call}|${alert.aos_utc}|${idx}`)}
                <article class="p-4 border border-border rounded-md bg-surface flex flex-col gap-3">
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div class="inline-flex flex-wrap items-center gap-2">
                      <span class="callsign text-base text-ink">{alert.call}</span>
                      <span class="mono px-1.5 py-0.5 rounded-sm bg-subtle border border-border text-xs font-semibold text-ink">
                        {alert.sat_name}
                      </span>
                      <span class="text-sm text-muted">{alert.mode}</span>
                    </div>

                    <div class="inline-flex items-center gap-2">
                      <StatusBadge
                        variant={alert.isWorkable ? 'confirmed' : 'unworked'}
                        label={alert.isWorkable ? 'Workable' : 'Out of window'}
                      />
                      <ActivityIndicator
                        service="LoTW"
                        lastSeen={lotwDateFor(alert)}
                        showDate={true}
                      />
                    </div>
                  </div>

                  <div class="flex flex-wrap gap-3 text-[13px] mono">
                    <span>AOS {formatUtcDateTime(alert.aos_utc)}</span>
                    <span class="text-muted">LOS {formatUtcTime(alert.los_utc)}</span>
                    <span class="text-muted">Duration {formatDuration(alert.aos_utc, alert.los_utc)}</span>
                  </div>

                  {#if alert.comment}
                    <p class="text-sm text-muted">{alert.comment}</p>
                  {/if}

                  <div
                    class="flex flex-wrap gap-2 pt-2 border-t border-border-muted"
                    aria-label="Activated grid squares"
                  >
                    {#each alert.grids || [] as grid}
                      {@const status = gridStatusFor(alert, grid)}
                      <span class="inline-flex items-center gap-2 px-2 py-0.5 rounded-md bg-subtle border border-border-muted text-[13px]">
                        <span class="grid-ref">{grid}</span>
                        <StatusBadge
                          variant={status}
                          label={status === 'confirmed'
                            ? 'Confirmed'
                            : status === 'worked'
                              ? 'Worked'
                              : 'Needed'}
                        />
                      </span>
                    {/each}
                  </div>
                </article>
              {/each}
            </div>
          {/if}
        </div>
      {/if}
    </section>
  {/if}
</div>
