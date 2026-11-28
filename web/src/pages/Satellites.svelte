<script>
  import { api } from '../lib/api.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let { activeLogbook = null } = $props();

  const AMSAT_SLOT_LABELS = [
    '-24h to -20h',
    '-20h to -16h',
    '-16h to -12h',
    '-12h to -8h',
    '-8h to -4h',
    '-4h to now'
  ];

  const AMSAT_STATES = {
    heard: { code: 'H', label: 'Heard', cls: 'slot-heard' },
    crew_active: { code: 'C', label: 'Crew active', cls: 'slot-crew' },
    telemetry: { code: 'T', label: 'Telemetry only', cls: 'slot-telemetry' },
    not_heard: { code: 'N', label: 'Not heard', cls: 'slot-not-heard' }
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

  let activeTab = $state('passes'); // 'passes' | 'amsat' | 'hamsat'
  let minElevation = $state('0');

  let loading = $state(true);
  let error = $state('');
  let satData = $state(null);

  async function loadSatellites(signal) {
    loading = true;
    error = '';
    try {
      satData = await api.get('/demo/satellites', {
        signal,
        query: activeLogbook?.id ? { logbook_id: activeLogbook.id } : undefined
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
    const controller = new AbortController();
    loadSatellites(controller.signal);
    return () => controller.abort();
  });

  let passes = $derived(satData?.passes || []);
  let amsatRows = $derived(satData?.amsat_status || []);
  let hamsatAlerts = $derived(satData?.hamsat_alerts || []);

  let filteredPasses = $derived.by(() => {
    const threshold = Number(minElevation || 0);
    return passes.filter((p) => Number(p.max_elevation || 0) >= threshold);
  });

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
    return AMSAT_STATES[key] || AMSAT_STATES.not_heard;
  }

  function latestAmsatBadge(slots) {
    if (!Array.isArray(slots) || slots.length === 0) {
      return { variant: 'unworked', label: 'No reports' };
    }
    const last = String(slots[slots.length - 1] || '').toLowerCase();
    if (last === 'heard') return { variant: 'confirmed', label: 'Heard' };
    if (last === 'crew_active') return { variant: 'queued', label: 'Crew active' };
    if (last === 'telemetry') return { variant: 'worked', label: 'Telemetry only' };
    return { variant: 'alert', label: 'Not heard' };
  }

  function gridStatusFor(alert, grid) {
    if (alert?.grid_status && alert.grid_status[grid]) {
      return alert.grid_status[grid];
    }
    return DEMO_GRID_STATUS[grid] || 'unworked';
  }

  function lotwDateFor(alert) {
    if (alert?.lotw_last_upload) return alert.lotw_last_upload;
    return DEMO_LOTW_LAST_SEEN[alert?.call] || null;
  }
</script>

<div class="satellites-page">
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
    <section class="card" aria-label="Satellite views">
      <div class="sat-tabs-header">
        <div class="tabs sat-tabs" role="tablist" aria-label="Satellite sections">
          <button
            type="button"
            role="tab"
            id="tab-sat-passes"
            class="tab-btn"
            aria-selected={activeTab === 'passes'}
            aria-controls="panel-sat-passes"
            onclick={() => (activeTab = 'passes')}
          >
            <span>Upcoming passes</span>
            <span class="tab-pill mono">{passes.length}</span>
          </button>
          <button
            type="button"
            role="tab"
            id="tab-sat-amsat"
            class="tab-btn"
            aria-selected={activeTab === 'amsat'}
            aria-controls="panel-sat-amsat"
            onclick={() => (activeTab = 'amsat')}
          >
            <span>AMSAT status</span>
            <span class="tab-pill mono">{amsatRows.length}</span>
          </button>
          <button
            type="button"
            role="tab"
            id="tab-sat-hamsat"
            class="tab-btn"
            aria-selected={activeTab === 'hamsat'}
            aria-controls="panel-sat-hamsat"
            onclick={() => (activeTab = 'hamsat')}
          >
            <span>Hamsat activations</span>
            <span class="tab-pill mono">{hamsatAlerts.length}</span>
          </button>
        </div>

        {#if activeTab === 'passes'}
          <div class="pass-filter">
            <label for="sat-min-el">Minimum elevation</label>
            <select id="sat-min-el" class="select select-compact" bind:value={minElevation}>
              <option value="0">All passes</option>
              <option value="30">30° or higher</option>
              <option value="50">50° or higher</option>
            </select>
          </div>
        {/if}
      </div>

      <!-- Tab 1: Upcoming Passes -->
      {#if activeTab === 'passes'}
        <div id="panel-sat-passes" role="tabpanel" aria-labelledby="tab-sat-passes">
          {#if filteredPasses.length === 0}
            <div class="card-body">
              <StateBox
                state="empty"
                title="No passes meet this elevation threshold"
                message="Lower the minimum elevation filter to view additional passes."
              />
            </div>
          {:else}
            <div class="table-wrap sat-table-wrap">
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
                  {#each filteredPasses as pass (pass.sat_name + pass.aos_utc)}
                    <tr>
                      <td>
                        <div class="sat-id">
                          <span class="callsign">{pass.sat_name}</span>
                          <span class="mono muted">NORAD {pass.norad_id}</span>
                        </div>
                      </td>
                      <td>{pass.mode}</td>
                      <td class="utc-time">{formatUtcDateTime(pass.aos_utc)}</td>
                      <td class="utc-time">{formatUtcTime(pass.los_utc)}</td>
                      <td class="mono">{formatDuration(pass.aos_utc, pass.los_utc)}</td>
                      <td>
                        <div class="el-meter">
                          <span class="mono el-value">{pass.max_elevation}°</span>
                          <div class="el-track" aria-hidden="true">
                            <div
                              class="el-fill"
                              style={`width: ${Math.min(100, Math.round((pass.max_elevation / 90) * 100))}%`}
                            ></div>
                          </div>
                        </div>
                      </td>
                      <td class="mono">{pass.aos_azimuth}° to {pass.los_azimuth}°</td>
                      <td>
                        <div class="freq-pair mono">
                          <span>Up {formatFreqMHz(pass.uplink_hz)}</span>
                          <span class="muted">Down {formatFreqMHz(pass.downlink_hz)}</span>
                        </div>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </div>

      <!-- Tab 2: AMSAT Status -->
      {:else if activeTab === 'amsat'}
        <div id="panel-sat-amsat" role="tabpanel" aria-labelledby="tab-sat-amsat">
          <div class="amsat-legend" aria-label="AMSAT status legend">
            <span class="legend-entry">
              <span class="amsat-cell slot-heard" aria-hidden="true">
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
                <span>H</span>
              </span>
              <span>Heard</span>
            </span>

            <span class="legend-entry">
              <span class="amsat-cell slot-crew" aria-hidden="true">
                <svg viewBox="0 0 12 12" focusable="false">
                  <polygon points="6,1.5 7.4,4.4 10.6,4.8 8.2,7 8.8,10.2 6,8.6 3.2,10.2 3.8,7 1.4,4.8 4.6,4.4" fill="currentColor" />
                </svg>
                <span>C</span>
              </span>
              <span>Crew active</span>
            </span>

            <span class="legend-entry">
              <span class="amsat-cell slot-telemetry" aria-hidden="true">
                <svg viewBox="0 0 12 12" focusable="false">
                  <path
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.6"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    d="M1.5 6h2l1.3-3 2.2 6 1.5-3h2"
                  />
                </svg>
                <span>T</span>
              </span>
              <span>Telemetry only</span>
            </span>

            <span class="legend-entry">
              <span class="amsat-cell slot-not-heard" aria-hidden="true">
                <svg viewBox="0 0 12 12" focusable="false">
                  <path
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.7"
                    stroke-linecap="round"
                    d="M3 3l6 6M9 3 3 9"
                  />
                </svg>
                <span>N</span>
              </span>
              <span>Not heard</span>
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
            <div class="table-wrap sat-table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th scope="col">Satellite</th>
                    <th scope="col">Mode</th>
                    {#each AMSAT_SLOT_LABELS as label}
                      <th scope="col" class="slot-col mono">{label}</th>
                    {/each}
                    <th scope="col">Latest</th>
                  </tr>
                </thead>
                <tbody>
                  {#each amsatRows as row (row.sat_name)}
                    {@const latest = latestAmsatBadge(row.slots)}
                    <tr>
                      <td class="callsign">{row.sat_name}</td>
                      <td>{row.mode}</td>
                      {#each row.slots || [] as slot, idx}
                        {@const meta = slotMeta(slot)}
                        <td class="slot-col">
                          <span
                            class={`amsat-cell ${meta.cls}`}
                            title={`${row.sat_name} (${AMSAT_SLOT_LABELS[idx] || 'Slot'}): ${meta.label}`}
                            aria-label={`${row.sat_name} ${AMSAT_SLOT_LABELS[idx] || ''}: ${meta.label}`}
                          >
                            {#if meta.code === 'H'}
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
                            {:else if meta.code === 'C'}
                              <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                                <polygon points="6,1.5 7.4,4.4 10.6,4.8 8.2,7 8.8,10.2 6,8.6 3.2,10.2 3.8,7 1.4,4.8 4.6,4.4" fill="currentColor" />
                              </svg>
                            {:else if meta.code === 'T'}
                              <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                                <path
                                  fill="none"
                                  stroke="currentColor"
                                  stroke-width="1.6"
                                  stroke-linecap="round"
                                  stroke-linejoin="round"
                                  d="M1.5 6h2l1.3-3 2.2 6 1.5-3h2"
                                />
                              </svg>
                            {:else}
                              <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                                <path
                                  fill="none"
                                  stroke="currentColor"
                                  stroke-width="1.7"
                                  stroke-linecap="round"
                                  d="M3 3l6 6M9 3 3 9"
                                />
                              </svg>
                            {/if}
                            <span>{meta.code}</span>
                          </span>
                        </td>
                      {/each}
                      <td>
                        <StatusBadge variant={latest.variant} label={latest.label} />
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </div>

      <!-- Tab 3: Hamsat Activations -->
      {:else}
        <div id="panel-sat-hamsat" role="tabpanel" aria-labelledby="tab-sat-hamsat" class="card-body">
          {#if hamsatAlerts.length === 0}
            <StateBox
              state="empty"
              title="No upcoming Hamsat activations"
              message="Scheduled satellite rover activations will appear here when published on Hamsat."
            />
          {:else}
            <div class="hamsat-list">
              {#each hamsatAlerts as alert (alert.call + alert.aos_utc)}
                <article class="hamsat-card">
                  <div class="hamsat-top">
                    <div class="hamsat-identity">
                      <span class="callsign hamsat-call">{alert.call}</span>
                      <span class="mono sat-tag">{alert.sat_name}</span>
                      <span class="muted">{alert.mode}</span>
                    </div>

                    <div class="hamsat-activity">
                      <ActivityIndicator
                        service="LoTW"
                        lastSeen={lotwDateFor(alert)}
                        showDate={true}
                      />
                    </div>
                  </div>

                  <div class="hamsat-window mono">
                    <span>AOS {formatUtcDateTime(alert.aos_utc)}</span>
                    <span class="muted">LOS {formatUtcTime(alert.los_utc)}</span>
                    <span class="muted">Duration {formatDuration(alert.aos_utc, alert.los_utc)}</span>
                  </div>

                  {#if alert.comment}
                    <p class="hamsat-comment">{alert.comment}</p>
                  {/if}

                  <div class="hamsat-grids" aria-label="Activated grid squares">
                    {#each alert.grids || [] as grid}
                      {@const status = gridStatusFor(alert, grid)}
                      <span class="grid-badge-pair">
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

<style>
  .satellites-page {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .sat-tabs-header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-2) var(--space-4) 0;
    border-bottom: 1px solid var(--border-default);
  }

  .sat-tabs {
    border-bottom: none;
  }

  .tab-pill {
    font-size: 0.75rem;
    color: var(--text-secondary);
    padding: 0.0625rem 0.375rem;
    border-radius: 999px;
    background-color: var(--bg-subtle);
  }

  .pass-filter {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    padding-bottom: var(--space-2);
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  .select-compact {
    width: auto;
    min-height: 30px;
    padding: 0.1875rem 0.5rem;
    font-size: 0.8125rem;
  }

  .sat-table-wrap {
    border: none;
    border-radius: 0 0 var(--radius-lg) var(--radius-lg);
  }

  .sat-id {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .sat-id .muted {
    font-size: 0.75rem;
  }

  .el-meter {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 108px;
  }

  .el-value {
    min-width: 32px;
    font-weight: 600;
  }

  .el-track {
    flex: 1;
    height: 7px;
    border-radius: 999px;
    background-color: var(--bg-subtle);
    overflow: hidden;
  }

  .el-fill {
    height: 100%;
    border-radius: 999px;
    background-color: var(--status-confirmed);
  }

  .freq-pair {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 0.8125rem;
  }

  .amsat-legend {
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

  .legend-entry {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }

  .slot-col {
    text-align: center;
  }

  .amsat-cell {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.1875rem;
    min-width: 38px;
    padding: 0.1875rem 0.375rem;
    border-radius: var(--radius-sm);
    border: 1px solid transparent;
    font-family: var(--font-mono);
    font-size: 0.75rem;
    font-weight: 600;
    line-height: 1.2;
  }

  .amsat-cell svg {
    width: 11px;
    height: 11px;
    flex-shrink: 0;
  }

  .slot-heard {
    color: var(--status-confirmed);
    background-color: var(--status-confirmed-bg);
    border-color: color-mix(in srgb, var(--status-confirmed) 35%, transparent);
  }

  .slot-crew {
    color: var(--status-queued);
    background-color: var(--status-queued-bg);
    border-color: color-mix(in srgb, var(--status-queued) 35%, transparent);
  }

  .slot-telemetry {
    color: var(--status-worked);
    background-color: var(--status-worked-bg);
    border-color: color-mix(in srgb, var(--status-worked) 35%, transparent);
  }

  .slot-not-heard {
    color: var(--status-alert);
    background-color: var(--status-alert-bg);
    border-color: color-mix(in srgb, var(--status-alert) 35%, transparent);
  }

  .hamsat-list {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
    gap: var(--space-4);
  }

  .hamsat-card {
    padding: var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .hamsat-top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .hamsat-identity {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .hamsat-call {
    font-size: 1.0625rem;
  }

  .sat-tag {
    padding: 0.0625rem 0.4375rem;
    border-radius: var(--radius-sm);
    background-color: var(--bg-subtle);
    border: 1px solid var(--border-default);
    font-size: 0.75rem;
    font-weight: 600;
  }

  .hamsat-window {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
    font-size: 0.8125rem;
  }

  .hamsat-comment {
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  .hamsat-grids {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    padding-top: var(--space-2);
    border-top: 1px solid var(--border-muted);
  }

  .grid-badge-pair {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    padding: 0.1875rem 0.4375rem;
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    border: 1px solid var(--border-muted);
    font-size: 0.8125rem;
  }

  @media (max-width: 520px) {
    .hamsat-list {
      grid-template-columns: 1fr;
    }
  }
</style>
