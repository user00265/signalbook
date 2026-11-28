<script>
  import { api } from '../lib/api.js';
  import { formatHzToMHz } from '../lib/rst.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import LeafletMap from '../lib/components/LeafletMap.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  const DEFAULT_TILE_URL = 'https://tile.openstreetmap.org/{z}/{x}/{y}.png';
  const DEFAULT_ATTRIBUTION = '© OpenStreetMap contributors';

  let {
    activeLogbook = null,
    onNavigate = null,
    tileUrl = '',
    attribution = ''
  } = $props();

  let status = $state('loading'); // 'loading' | 'ready' | 'error'
  let errorMessage = $state('');
  let dashboard = $state(null);

  let mapExpanded = $state(true);
  let mapLoading = $state(true);
  let mapError = $state('');
  let mapData = $state(null);

  let maxBandQsos = $derived.by(() => {
    const items = dashboard?.by_band || [];
    return items.reduce((max, item) => Math.max(max, Number(item.qsos) || 0), 1);
  });

  let maxModeQsos = $derived.by(() => {
    const items = dashboard?.by_mode || [];
    return items.reduce((max, item) => Math.max(max, Number(item.qsos) || 0), 1);
  });

  let totalModeQsos = $derived.by(() => {
    const items = dashboard?.by_mode || [];
    return items.reduce((sum, item) => sum + (Number(item.qsos) || 0), 0);
  });

  let mapHome = $derived(
    mapData?.station
      ? {
          lat: mapData.station.lat,
          lon: mapData.station.lon,
          callsign: mapData.station.call || mapData.station.callsign || '',
          grid: mapData.station.grid || ''
        }
      : null
  );

  let mapPoints = $derived(Array.isArray(mapData?.paths) ? mapData.paths : []);

  $effect(() => {
    const logbookId = activeLogbook?.id || '';
    const controller = new AbortController();
    loadDashboard(logbookId, controller.signal);
    loadDashboardMap(logbookId, controller.signal);
    return () => controller.abort();
  });

  async function loadDashboard(logbookId = activeLogbook?.id || '', signal = undefined) {
    status = 'loading';
    errorMessage = '';
    try {
      const data = await api.get('/dashboard', {
        query: logbookId ? { logbook_id: logbookId } : undefined,
        signal
      });
      dashboard = data;
      status = 'ready';
    } catch (err) {
      if (err?.name === 'AbortError') return;
      errorMessage = err instanceof Error
        ? err.message
        : 'Unable to load dashboard data. Try refreshing the page.';
      status = 'error';
    }
  }

  async function loadDashboardMap(logbookId = activeLogbook?.id || '', signal = undefined) {
    mapLoading = true;
    mapError = '';
    try {
      const data = await api.get('/map', {
        query: logbookId ? { logbook_id: logbookId } : undefined,
        signal
      });
      mapData = data;
    } catch (err) {
      if (err?.name === 'AbortError') return;
      mapError = err instanceof Error ? err.message : 'Unable to load station map.';
    } finally {
      mapLoading = false;
    }
  }

  function formatUtcTimestamp(iso) {
    if (!iso) return '--';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    return `${d.toISOString().slice(0, 10)} ${d.toISOString().slice(11, 16)}Z`;
  }

  function formatContestWindow(startIso, endIso) {
    if (!startIso) return '--';
    const start = formatUtcTimestamp(startIso);
    if (!endIso) return start;
    return `${start} to ${formatUtcTimestamp(endIso)}`;
  }

  function formatCount(n) {
    const num = Number(n);
    if (!Number.isFinite(num)) return '0';
    return num.toLocaleString('en-US');
  }

  function pct(part, total) {
    const p = Number(part) || 0;
    const t = Number(total) || 0;
    if (t <= 0) return 0;
    return Math.min(100, Math.round((p / t) * 100));
  }

  function conditionVariant(rating) {
    const norm = String(rating || '').trim().toLowerCase();
    if (norm === 'good') return 'good';
    if (norm === 'fair') return 'fair';
    return 'poor';
  }

  function dxpeditionBadge(dxp) {
    if (dxp.confirmed) return { variant: 'confirmed', label: 'Confirmed' };
    if (dxp.worked) return { variant: 'worked', label: 'Worked' };
    return { variant: 'unworked', label: 'Needed' };
  }

  function qsoQslSummary(qso) {
    const qsl = qso?.qsl;
    const services = qsl
      ? [
          ['Paper', qsl.paper],
          ['LoTW', qsl.lotw],
          ['eQSL', qsl.eqsl],
          ['QRZ', qsl.qrz],
          ['ClubLog', qsl.clublog],
          ['HRDlog', qsl.hrdlog],
          ['DCL', qsl.dcl]
        ]
      : [
          ['Paper', { sent: qso?.qsl_sent, rcvd: qso?.qsl_rcvd }],
          ['LoTW', { sent: qso?.lotw_qsl_sent, rcvd: qso?.lotw_qsl_rcvd }],
          ['eQSL', { sent: qso?.eqsl_qsl_sent, rcvd: qso?.eqsl_qsl_rcvd }],
          ['QRZ', { sent: qso?.qrz_qsl_sent, rcvd: qso?.qrz_qsl_rcvd }],
          ['ClubLog', { sent: qso?.club_log_qsl_sent, rcvd: qso?.club_log_qsl_rcvd }],
          ['HRDlog', { sent: qso?.hrdlog_qsl_sent, rcvd: '' }],
          ['DCL', { sent: qso?.dcl_qsl_sent, rcvd: qso?.dcl_qsl_rcvd }]
        ];
    const confirmed = services.filter(([, s]) => s?.rcvd === 'Y').map(([name]) => name);
    if (confirmed.length > 0) {
      return {
        variant: 'confirmed',
        label: 'Confirmed',
        title: `Confirmed via ${confirmed.join(', ')}`
      };
    }
    const queued = services.filter(([, s]) => s?.sent === 'Q').map(([name]) => name);
    if (queued.length > 0) {
      return {
        variant: 'queued',
        label: 'Queued',
        title: `Queued for ${queued.join(', ')}`
      };
    }
    const sent = services.filter(([, s]) => s?.sent === 'Y' || s?.sent === 'R').map(([name]) => name);
    if (sent.length > 0) {
      return {
        variant: 'worked',
        label: 'Sent',
        title: `Sent to ${sent.join(', ')}, awaiting confirmation`
      };
    }
    return { variant: 'unworked', label: 'Unconfirmed', title: 'No QSL sent or received' };
  }

  function goTo(routeId) {
    if (typeof onNavigate === 'function') {
      onNavigate(routeId);
    }
  }
</script>

{#if status === 'loading'}
  <StateBox
    state="loading"
    title="Loading station dashboard"
    message="Fetching QSO totals, solar conditions, active DXpeditions, and recent contacts."
  />
{:else if status === 'error'}
  <StateBox
    state="error"
    title="Could not load station dashboard"
    message={errorMessage}
    onRetry={() => loadDashboard()}
  />
{:else if !dashboard}
  <StateBox
    state="empty"
    title="No dashboard data available"
    message="Log your first contact or import an ADIF file to populate station metrics."
  />
{:else}
  {@const summary = dashboard.summary || {}}
  {@const solar = dashboard.solar || {}}
  {@const byBand = dashboard.by_band || []}
  {@const byMode = dashboard.by_mode || []}
  {@const dxpeditions = dashboard.dxpeditions || []}
  {@const contests = dashboard.contests || []}
  {@const recentQsos = dashboard.recent_qsos || []}

  <div class="dashboard-stack">
    <section class="kpi-strip" aria-label="Station summary">
      <div class="kpi-card kpi-emphasis">
        <span class="kpi-label">Total QSOs</span>
        <span class="kpi-value mono">{formatCount(summary.qsos_total)}</span>
        <span class="kpi-sub">
          {#if activeLogbook?.station_callsign}
            Station <span class="mono">{activeLogbook.station_callsign}</span>
          {:else}
            All active logbooks
          {/if}
        </span>
      </div>

      <div class="kpi-card">
        <span class="kpi-label">This year</span>
        <span class="kpi-value mono">{formatCount(summary.qsos_year)}</span>
        <span class="kpi-sub">Calendar year</span>
      </div>

      <div class="kpi-card">
        <span class="kpi-label">This month</span>
        <span class="kpi-value mono">{formatCount(summary.qsos_month)}</span>
        <span class="kpi-sub">Current month</span>
      </div>

      <div class="kpi-card">
        <span class="kpi-label">Today</span>
        <span class="kpi-value mono">{formatCount(summary.qsos_today)}</span>
        <span class="kpi-sub">UTC day</span>
      </div>

      <div class="kpi-card">
        <span class="kpi-label">DXCC worked and confirmed</span>
        <div class="kpi-pair mono">
          <span class="kpi-value">{formatCount(summary.dxcc_confirmed)}</span>
          <span class="kpi-denom">/ {formatCount(summary.dxcc_worked)}</span>
        </div>
        <div class="kpi-bar" aria-hidden="true">
          <span class="kpi-bar-fill" style={`width: ${pct(summary.dxcc_confirmed, summary.dxcc_worked)}%`}></span>
        </div>
        <span class="kpi-sub">Confirmed ({pct(summary.dxcc_confirmed, summary.dxcc_worked)}%)</span>
      </div>

      <div class="kpi-card">
        <span class="kpi-label">Grids worked and confirmed</span>
        <div class="kpi-pair mono">
          <span class="kpi-value">{formatCount(summary.grids_confirmed)}</span>
          <span class="kpi-denom">/ {formatCount(summary.grids_worked)}</span>
        </div>
        <div class="kpi-bar" aria-hidden="true">
          <span class="kpi-bar-fill" style={`width: ${pct(summary.grids_confirmed, summary.grids_worked)}%`}></span>
        </div>
        <span class="kpi-sub">Confirmed ({pct(summary.grids_confirmed, summary.grids_worked)}%)</span>
      </div>
    </section>

    <section class="card map-card" aria-labelledby="dashboard-map-heading">
      <div class="card-header">
        <div>
          <h2 id="dashboard-map-heading" class="card-title">QSO map</h2>
          <p class="card-subtitle">
            Recent contacts plotted with great-circle paths from your station QTH.
          </p>
        </div>

        <div class="header-actions">
          <div class="legend-inline map-legend-inline" aria-label="Map legend">
            <span class="legend-item">
              <span class="legend-line legend-confirmed" aria-hidden="true"></span>
              Confirmed
            </span>
            <span class="legend-item">
              <span class="legend-line legend-worked" aria-hidden="true"></span>
              Worked
            </span>
          </div>

          {#if onNavigate}
            <button type="button" class="btn btn-sm" onclick={() => goTo('maps')}>
              Open full map
            </button>
          {/if}

          <button
            type="button"
            class="btn btn-sm"
            aria-expanded={mapExpanded}
            aria-controls="dashboard-qso-map-panel"
            onclick={() => (mapExpanded = !mapExpanded)}
          >
            {mapExpanded ? 'Hide map' : 'Show map'}
          </button>
        </div>
      </div>

      {#if mapExpanded}
        <div id="dashboard-qso-map-panel" class="dashboard-map-body">
          {#if mapLoading && !mapData}
            <div class="map-state-pad">
              <StateBox
                state="loading"
                title="Loading QSO map"
                message="Fetching station coordinates and recent contact paths."
              />
            </div>
          {:else if mapError}
            <div class="map-state-pad">
              <StateBox
                state="error"
                title="Could not load QSO map"
                message={mapError}
                onRetry={() => loadDashboardMap()}
              />
            </div>
          {:else}
            <LeafletMap
              mode="qso"
              home={mapHome}
              points={mapPoints}
              tileUrl={tileUrl || mapData?.map_tile_url || mapData?.tile_url || DEFAULT_TILE_URL}
              attribution={attribution || mapData?.map_attribution || DEFAULT_ATTRIBUTION}
              height="340px"
            />
          {/if}
        </div>
      {/if}
    </section>

    <div class="dashboard-split">
      <div class="dashboard-main-col">
        <section class="card" aria-labelledby="recent-qsos-heading">
          <div class="card-header">
            <div>
              <h2 id="recent-qsos-heading" class="card-title">Recent QSOs</h2>
              <p class="card-subtitle">Latest logged contacts with service activity and QSL status.</p>
            </div>
            <div class="header-actions">
              {#if onNavigate}
                <button type="button" class="btn btn-sm" onclick={() => goTo('logbook')}>
                  Open logbook
                </button>
                <button type="button" class="btn btn-primary btn-sm" onclick={() => goTo('log-qso')}>
                  Log QSO
                </button>
              {/if}
            </div>
          </div>

          {#if recentQsos.length === 0}
            <div class="card-body">
              <StateBox
                state="empty"
                title="No contacts logged yet"
                message="Record a contact in Log QSO or import an ADIF file to see recent activity."
              />
            </div>
          {:else}
            <div class="table-wrap table-flush">
              <table class="data-table compact-qso-table">
                <thead>
                  <tr>
                    <th scope="col">UTC</th>
                    <th scope="col">Callsign</th>
                    <th scope="col">Entity</th>
                    <th scope="col">Band</th>
                    <th scope="col">Mode</th>
                    <th scope="col">RST S/R</th>
                    <th scope="col">Grid</th>
                    <th scope="col">Activity</th>
                    <th scope="col">QSL</th>
                  </tr>
                </thead>
                <tbody>
                  {#each recentQsos as qso (qso.id)}
                    {@const qslBadge = qsoQslSummary(qso)}
                    <tr>
                      <td class="mono utc-col">{formatUtcTimestamp(qso.qso_start)}</td>
                      <td class="callsign">{qso.call}</td>
                      <td>
                        <span class="country-cell">
                          <FlagIcon code={qso.country_code} name={qso.country} />
                          <span>{qso.country || '--'}</span>
                        </span>
                      </td>
                      <td class="mono">
                        <span>{qso.band}</span>
                        {#if qso.freq_hz}
                          <span class="muted freq-sub">{formatHzToMHz(qso.freq_hz)}</span>
                        {/if}
                      </td>
                      <td class="mono">
                        {qso.submode || qso.mode}
                        {#if qso.prop_mode === 'SAT' && qso.sat_name}
                          <span class="muted">({qso.sat_name})</span>
                        {/if}
                      </td>
                      <td class="mono">{qso.rst_sent || '--'} / {qso.rst_rcvd || '--'}</td>
                      <td class="mono">{qso.grid || '--'}</td>
                      <td>
                        <div class="activity-pair">
                          <ActivityIndicator service="LoTW" lastSeen={qso.activity?.lotw_last_upload} />
                          <ActivityIndicator service="eQSL" lastSeen={qso.activity?.eqsl_last_upload} />
                        </div>
                      </td>
                      <td>
                        <StatusBadge
                          variant={qslBadge.variant}
                          label={qslBadge.label}
                          title={qslBadge.title}
                        />
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </section>

        <section class="card" aria-labelledby="breakdown-heading">
          <div class="card-header">
            <div>
              <h2 id="breakdown-heading" class="card-title">Band and mode breakdown</h2>
              <p class="card-subtitle">Worked totals and confirmed counts across active bands and modes.</p>
            </div>
            <div class="legend-inline" aria-label="Bar chart legend">
              <span class="legend-item">
                <span class="legend-swatch swatch-confirmed" aria-hidden="true"></span>
                Confirmed
              </span>
              <span class="legend-item">
                <span class="legend-swatch swatch-worked" aria-hidden="true"></span>
                Worked
              </span>
            </div>
          </div>

          <div class="card-body breakdown-grid">
            <div class="breakdown-col">
              <h3 class="section-label">By band</h3>
              {#if byBand.length === 0}
                <StateBox
                  state="empty"
                  title="No band activity yet"
                  message="Logged contacts will appear here grouped by band."
                />
              {:else}
                <ul class="bar-list">
                  {#each byBand as item}
                    {@const workedWidth = pct(item.qsos, maxBandQsos)}
                    {@const confirmedWidth = pct(item.confirmed, maxBandQsos)}
                    <li class="bar-row">
                      <span class="bar-name mono">{item.band}</span>
                      <div
                        class="bar-track"
                        role="img"
                        aria-label={`${item.band}: ${item.qsos} worked, ${item.confirmed} confirmed`}
                      >
                        <span class="bar-fill-worked" style={`width: ${workedWidth}%`}></span>
                        <span class="bar-fill-confirmed" style={`width: ${confirmedWidth}%`}></span>
                      </div>
                      <span class="bar-count mono">
                        <strong>{formatCount(item.confirmed)}</strong>/{formatCount(item.qsos)}
                      </span>
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>

            <div class="breakdown-col">
              <h3 class="section-label">By mode</h3>
              {#if byMode.length === 0}
                <StateBox
                  state="empty"
                  title="No mode activity yet"
                  message="Logged contacts will appear here grouped by mode."
                />
              {:else}
                <ul class="bar-list">
                  {#each byMode as item}
                    {@const share = pct(item.qsos, totalModeQsos)}
                    <li class="bar-row">
                      <span class="bar-name mono">{item.mode}</span>
                      <div
                        class="bar-track"
                        role="img"
                        aria-label={`${item.mode}: ${item.qsos} QSOs (${share}%)`}
                      >
                        <span class="bar-fill-mode" style={`width: ${pct(item.qsos, maxModeQsos)}%`}></span>
                      </div>
                      <span class="bar-count mono">
                        <strong>{formatCount(item.qsos)}</strong>
                        <span class="muted">({share}%)</span>
                      </span>
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>
          </div>
        </section>
      </div>

      <aside class="dashboard-side-col" aria-label="Propagation and operating schedule">
        <section class="card solar-card" aria-labelledby="solar-heading">
          <div class="card-header">
            <div>
              <h2 id="solar-heading" class="card-title">Solar and propagation</h2>
              <p class="card-subtitle">
                Updated <span class="mono">{formatUtcTimestamp(solar.updated)}</span>
              </p>
            </div>
            {#if solar.stale}
              <StatusBadge variant="alert" label="Stale feed" title="Using last cached solar report" />
            {:else if solar.geomag}
              <StatusBadge variant="confirmed" label={solar.geomag} title={`Geomagnetic field: ${solar.geomag}`} />
            {/if}
          </div>

          <div class="card-body solar-body">
            <dl class="solar-metrics">
              <div class="solar-metric">
                <dt>SFI</dt>
                <dd class="mono">{solar.sfi ?? '--'}</dd>
              </div>
              <div class="solar-metric">
                <dt>Sunspots</dt>
                <dd class="mono">{solar.sn ?? '--'}</dd>
              </div>
              <div class="solar-metric">
                <dt>A-index</dt>
                <dd class="mono">{solar.a_index ?? '--'}</dd>
              </div>
              <div class="solar-metric">
                <dt>K-index</dt>
                <dd class="mono">{solar.k_index ?? '--'}</dd>
              </div>
              <div class="solar-metric">
                <dt>X-ray</dt>
                <dd class="mono">{solar.xray || '--'}</dd>
              </div>
              <div class="solar-metric">
                <dt>Solar wind</dt>
                <dd class="mono">{solar.solar_wind || '--'}</dd>
              </div>
            </dl>

            {#if solar.band_conditions && solar.band_conditions.length > 0}
              <div class="table-wrap">
                <table class="data-table solar-table">
                  <thead>
                    <tr>
                      <th scope="col">HF bands</th>
                      <th scope="col">Day</th>
                      <th scope="col">Night</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each solar.band_conditions as row}
                      {@const dayKind = conditionVariant(row.day)}
                      {@const nightKind = conditionVariant(row.night)}
                      <tr>
                        <td class="mono">{row.bands}</td>
                        <td>
                          <span class={`cond-pill cond-${dayKind}`}>
                            <span class="cond-mark" aria-hidden="true">
                              {#if dayKind === 'good'}●{:else if dayKind === 'fair'}◆{:else}▲{/if}
                            </span>
                            {row.day}
                          </span>
                        </td>
                        <td>
                          <span class={`cond-pill cond-${nightKind}`}>
                            <span class="cond-mark" aria-hidden="true">
                              {#if nightKind === 'good'}●{:else if nightKind === 'fair'}◆{:else}▲{/if}
                            </span>
                            {row.night}
                          </span>
                        </td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}
          </div>

          <div class="card-footer solar-footer">
            {#if solar.signal_noise}
              <span class="muted">Noise floor <span class="mono">{solar.signal_noise}</span></span>
            {/if}
            <a
              href={solar.credit_url || 'https://www.hamqsl.com/solar.html'}
              target="_blank"
              rel="noopener noreferrer"
            >
              {solar.credit || 'Data courtesy of HAMQSL.com'}
            </a>
          </div>
        </section>

        <section class="card" aria-labelledby="dxpeditions-heading">
          <div class="card-header">
            <div>
              <h2 id="dxpeditions-heading" class="card-title">Active DXpeditions</h2>
              <p class="card-subtitle">Current operations matched against your DXCC status.</p>
            </div>
          </div>

          <div class="card-body">
            {#if dxpeditions.length === 0}
              <StateBox
                state="empty"
                title="No active DXpeditions listed"
                message="Scheduled DXpedition updates from NG3K will appear here."
              />
            {:else}
              <ul class="entity-list">
                {#each dxpeditions as dxp}
                  {@const badge = dxpeditionBadge(dxp)}
                  <li class="entity-row">
                    <div class="entity-main">
                      <div class="entity-title">
                        {#if dxp.country_code}
                          <FlagIcon code={dxp.country_code} name={dxp.entity || dxp.title} />
                        {/if}
                        {#if dxp.call}
                          <span class="callsign">{dxp.call}</span>
                          <span>{dxp.entity}</span>
                        {:else if dxp.link}
                          <a href={dxp.link} target="_blank" rel="noopener noreferrer">{dxp.title}</a>
                        {:else}
                          <span>{dxp.title}</span>
                        {/if}
                      </div>
                      <div class="entity-meta">
                        {#if dxp.start_date || dxp.end_date}
                          <span class="mono">{dxp.start_date} to {dxp.end_date}</span>
                        {:else if dxp.pub_date}
                          <span class="mono">{dxp.pub_date}</span>
                        {/if}
                        {#if dxp.modes}
                          <span class="muted">Modes: {dxp.modes}</span>
                        {/if}
                        {#if dxp.qsl_via}
                          <span class="muted">QSL via <span class="mono">{dxp.qsl_via}</span></span>
                        {:else if dxp.description}
                          <span class="muted">{dxp.description}</span>
                        {/if}
                      </div>
                    </div>
                    {#if dxp.call}
                      <StatusBadge variant={badge.variant} label={badge.label} />
                    {/if}
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        </section>

        <section class="card" aria-labelledby="contests-heading">
          <div class="card-header">
            <div>
              <h2 id="contests-heading" class="card-title">Upcoming contests</h2>
              <p class="card-subtitle">Calendar schedule in UTC.</p>
            </div>
          </div>

          <div class="card-body">
            {#if contests.length === 0}
              <StateBox
                state="empty"
                title="No upcoming contests"
                message="Contest calendar entries will appear after the next scheduled refresh."
              />
            {:else}
              <ul class="entity-list">
                {#each contests as contest}
                  {@const contestName = contest.name || contest.title}
                  {@const contestUrl = contest.url || contest.link}
                  <li class="entity-row">
                    <div class="entity-main">
                      <div class="entity-title">
                        {#if contestUrl}
                          <a href={contestUrl} target="_blank" rel="noopener noreferrer">
                            {contestName}
                          </a>
                        {:else}
                          <span>{contestName}</span>
                        {/if}
                      </div>
                      <div class="entity-meta">
                        {#if contest.start_utc}
                          <span class="mono">{formatContestWindow(contest.start_utc, contest.end_utc)}</span>
                        {:else if contest.description}
                          <span class="muted">{contest.description}</span>
                        {:else if contest.pub_date}
                          <span class="mono">{contest.pub_date}</span>
                        {/if}
                        {#if contest.mode}
                          <span class="mode-tag mono">{contest.mode}</span>
                        {/if}
                      </div>
                    </div>
                    {#if contest.in_progress}
                      <StatusBadge variant="confirmed" label="In progress" />
                    {:else}
                      <StatusBadge variant="queued" label="Upcoming" />
                    {/if}
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        </section>
      </aside>
    </div>
  </div>
{/if}

<style>
  .dashboard-stack {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .kpi-strip {
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    gap: var(--space-3);
  }

  .kpi-card {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    padding: var(--space-4);
    background-color: var(--bg-surface);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-sm);
    min-width: 0;
  }

  .kpi-emphasis {
    border-color: color-mix(in srgb, var(--accent) 45%, var(--border-default));
    background-color: color-mix(in srgb, var(--status-confirmed-bg) 35%, var(--bg-surface));
  }

  .kpi-label {
    font-size: 0.8125rem;
    font-weight: 500;
    color: var(--text-secondary);
  }

  .kpi-value {
    font-size: 1.625rem;
    font-weight: 700;
    line-height: 1.15;
    color: var(--text-primary);
  }

  .kpi-pair {
    display: flex;
    align-items: baseline;
    gap: 0.25rem;
  }

  .kpi-denom {
    font-size: 0.9375rem;
    color: var(--text-secondary);
  }

  .kpi-sub {
    font-size: 0.75rem;
    color: var(--text-secondary);
  }

  .kpi-bar {
    height: 5px;
    border-radius: 999px;
    background-color: var(--bg-subtle);
    overflow: hidden;
    margin: 0.125rem 0;
  }

  .kpi-bar-fill {
    display: block;
    height: 100%;
    background-color: var(--status-confirmed);
    border-radius: 999px;
  }

  .map-card {
    overflow: hidden;
  }

  .dashboard-map-body {
    padding: var(--space-3);
    background-color: var(--bg-subtle);
  }

  .map-state-pad {
    padding: var(--space-3);
  }

  .map-legend-inline {
    margin-right: var(--space-2);
  }

  .legend-line {
    width: 14px;
    height: 0;
    border-top-width: 2px;
    display: inline-block;
  }

  .legend-confirmed {
    border-top-style: solid;
    border-top-color: var(--status-confirmed);
  }

  .legend-worked {
    border-top-style: dashed;
    border-top-color: var(--status-worked);
  }

  .dashboard-split {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(300px, 1fr);
    gap: var(--space-5);
    align-items: start;
  }

  .dashboard-main-col,
  .dashboard-side-col {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
    min-width: 0;
  }

  .breakdown-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-6);
  }

  .breakdown-col {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    min-width: 0;
  }

  .section-label {
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--text-secondary);
  }

  .legend-inline {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .legend-item {
    display: inline-flex;
    align-items: center;
    gap: 0.375rem;
  }

  .legend-swatch {
    width: 10px;
    height: 10px;
    border-radius: 2px;
    display: inline-block;
  }

  .swatch-confirmed {
    background-color: var(--status-confirmed);
  }

  .swatch-worked {
    background-color: color-mix(in srgb, var(--status-worked) 55%, var(--bg-subtle));
  }

  .bar-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.625rem;
  }

  .bar-row {
    display: grid;
    grid-template-columns: 54px minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--space-3);
    font-size: 0.8125rem;
  }

  .bar-name {
    font-weight: 600;
    color: var(--text-primary);
  }

  .bar-track {
    position: relative;
    height: 10px;
    border-radius: 999px;
    background-color: var(--bg-subtle);
    overflow: hidden;
  }

  .bar-fill-worked,
  .bar-fill-confirmed,
  .bar-fill-mode {
    position: absolute;
    top: 0;
    left: 0;
    bottom: 0;
    border-radius: 999px;
  }

  .bar-fill-worked {
    background-color: color-mix(in srgb, var(--status-worked) 48%, var(--bg-subtle));
  }

  .bar-fill-confirmed {
    background-color: var(--status-confirmed);
  }

  .bar-fill-mode {
    background-color: var(--accent);
  }

  .bar-count {
    font-size: 0.75rem;
    white-space: nowrap;
    color: var(--text-secondary);
  }

  .bar-count strong {
    color: var(--text-primary);
  }

  .solar-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .solar-metrics {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--space-2);
    margin: 0;
  }

  .solar-metric {
    padding: var(--space-2) var(--space-3);
    background-color: var(--bg-subtle);
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-md);
  }

  .solar-metric dt {
    font-size: 0.75rem;
    color: var(--text-secondary);
  }

  .solar-metric dd {
    margin: 0.125rem 0 0;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .solar-table th,
  .solar-table td {
    padding: 0.5rem 0.625rem;
  }

  .cond-pill {
    display: inline-flex;
    align-items: center;
    gap: 0.3125rem;
    padding: 0.125rem 0.5rem;
    border-radius: var(--radius-sm);
    font-size: 0.75rem;
    font-weight: 600;
  }

  .cond-mark {
    font-size: 0.625rem;
    line-height: 1;
  }

  .cond-good {
    color: var(--status-confirmed);
    background-color: var(--status-confirmed-bg);
  }

  .cond-fair {
    color: var(--status-worked);
    background-color: var(--status-worked-bg);
  }

  .cond-poor {
    color: var(--status-alert);
    background-color: var(--status-alert-bg);
  }

  .solar-footer {
    justify-content: space-between;
    font-size: 0.8125rem;
  }

  .entity-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
  }

  .entity-row {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-3) 0;
    border-bottom: 1px solid var(--border-muted);
  }

  .entity-row:first-child {
    padding-top: 0;
  }

  .entity-row:last-child {
    padding-bottom: 0;
    border-bottom: none;
  }

  .entity-main {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    min-width: 0;
  }

  .entity-title {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .entity-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .mode-tag {
    padding: 0.0625rem 0.375rem;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-default);
    background-color: var(--bg-subtle);
    color: var(--text-primary);
    font-size: 0.75rem;
  }

  .header-actions {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .table-flush {
    border: none;
    border-radius: 0 0 var(--radius-lg) var(--radius-lg);
  }

  .compact-qso-table th,
  .compact-qso-table td {
    padding: 0.5rem 0.625rem;
    font-size: 0.8125rem;
  }

  .utc-col {
    white-space: nowrap;
  }

  .freq-sub {
    margin-left: 0.25rem;
    font-size: 0.75rem;
  }

  .country-cell {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    white-space: nowrap;
  }

  .activity-pair {
    display: inline-flex;
    align-items: center;
    gap: 0.375rem;
  }

  @media (max-width: 1180px) {
    .kpi-strip {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }

    .dashboard-split {
      grid-template-columns: 1fr;
    }
  }

  @media (max-width: 720px) {
    .kpi-strip {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .breakdown-grid {
      grid-template-columns: 1fr;
    }
  }

  @media (max-width: 420px) {
    .kpi-strip {
      grid-template-columns: 1fr;
    }

    .solar-metrics {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
