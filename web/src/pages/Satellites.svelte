<script>
  import { api } from '../lib/api.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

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

  let activeTab = $state('passes'); // 'passes' | 'amsat' | 'hamsat'
  let minElevation = $state('0');

  let loading = $state(true);
  let error = $state('');
  let satData = $state(null);

  async function loadSatellites(signal) {
    loading = true;
    error = '';
    try {
      satData = await api.get('/satellites', {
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

  let satTabs = $derived([
    { id: 'passes', label: 'Upcoming passes', count: passes.length },
    { id: 'amsat', label: 'AMSAT status', count: amsatRows.length },
    { id: 'hamsat', label: 'Hamsat activations', count: hamsatAlerts.length }
  ]);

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

<div class="flex flex-col gap-4">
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
          <div class="inline-flex items-center gap-2 pb-2 text-sm text-muted">
            <label for="sat-min-el">Minimum elevation</label>
            <select
              id="sat-min-el"
              class="select !w-auto !min-h-8 !py-1 !px-2 text-[13px]"
              bind:value={minElevation}
            >
              <option value="0">All passes</option>
              <option value="30">30° or higher</option>
              <option value="50">50° or higher</option>
            </select>
          </div>
        {/if}
      </div>

      {#if activeTab === 'passes'}
        <div id="panel-passes" role="tabpanel" aria-labelledby="tab-passes">
          {#if filteredPasses.length === 0}
            <div class="card-body">
              <StateBox
                state="empty"
                title="No passes meet this elevation threshold"
                message="Lower the minimum elevation filter to view additional passes."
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
                  {#each filteredPasses as pass (pass.sat_name + pass.aos_utc)}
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
                        <div class="flex flex-col gap-0.5 text-[13px] mono">
                          <span>Up {formatFreqMHz(pass.uplink_hz)}</span>
                          <span class="text-muted">Down {formatFreqMHz(pass.downlink_hz)}</span>
                        </div>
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
          <div
            class="flex flex-wrap items-center gap-4 px-5 py-3 border-b border-border-muted bg-subtle text-[13px] text-muted"
            aria-label="AMSAT status legend"
          >
            <span class="inline-flex items-center gap-2">
              <span
                class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border font-mono text-xs font-semibold leading-tight text-confirmed bg-confirmed-bg border-confirmed/35"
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
                <span>H</span>
              </span>
              <span>Heard</span>
            </span>

            <span class="inline-flex items-center gap-2">
              <span
                class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border font-mono text-xs font-semibold leading-tight text-queued bg-queued-bg border-queued/35"
                aria-hidden="true"
              >
                <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" focusable="false">
                  <polygon points="6,1.5 7.4,4.4 10.6,4.8 8.2,7 8.8,10.2 6,8.6 3.2,10.2 3.8,7 1.4,4.8 4.6,4.4" fill="currentColor" />
                </svg>
                <span>C</span>
              </span>
              <span>Crew active</span>
            </span>

            <span class="inline-flex items-center gap-2">
              <span
                class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border font-mono text-xs font-semibold leading-tight text-worked bg-worked-bg border-worked/35"
                aria-hidden="true"
              >
                <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" focusable="false">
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

            <span class="inline-flex items-center gap-2">
              <span
                class="inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border font-mono text-xs font-semibold leading-tight text-alert bg-alert-bg border-alert/35"
                aria-hidden="true"
              >
                <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" focusable="false">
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
            <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
              <table class="data-table">
                <thead>
                  <tr>
                    <th scope="col">Satellite</th>
                    <th scope="col">Mode</th>
                    {#each AMSAT_SLOT_LABELS as label}
                      <th scope="col" class="text-center mono">{label}</th>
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
                        <td class="text-center">
                          <span
                            class={`inline-flex items-center justify-center gap-1 min-w-9 px-1.5 py-0.5 rounded-sm border font-mono text-xs font-semibold leading-tight ${meta.cls}`}
                            title={`${row.sat_name} (${AMSAT_SLOT_LABELS[idx] || 'Slot'}): ${meta.label}`}
                            aria-label={`${row.sat_name} ${AMSAT_SLOT_LABELS[idx] || ''}: ${meta.label}`}
                          >
                            {#if meta.code === 'H'}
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
                            {:else if meta.code === 'C'}
                              <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                                <polygon points="6,1.5 7.4,4.4 10.6,4.8 8.2,7 8.8,10.2 6,8.6 3.2,10.2 3.8,7 1.4,4.8 4.6,4.4" fill="currentColor" />
                              </svg>
                            {:else if meta.code === 'T'}
                              <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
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
                              <svg class="w-3 h-3 shrink-0" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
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
      {:else}
        <div id="panel-hamsat" role="tabpanel" aria-labelledby="tab-hamsat" class="card-body">
          {#if hamsatAlerts.length === 0}
            <StateBox
              state="empty"
              title="No upcoming Hamsat activations"
              message="Scheduled satellite rover activations will appear here when published on Hamsat."
            />
          {:else}
            <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
              {#each hamsatAlerts as alert (alert.call + alert.aos_utc)}
                <article class="p-4 border border-border rounded-md bg-surface flex flex-col gap-3">
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div class="inline-flex flex-wrap items-center gap-2">
                      <span class="callsign text-base text-ink">{alert.call}</span>
                      <span class="mono px-1.5 py-0.5 rounded-sm bg-subtle border border-border text-xs font-semibold text-ink">
                        {alert.sat_name}
                      </span>
                      <span class="text-sm text-muted">{alert.mode}</span>
                    </div>

                    <div>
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
