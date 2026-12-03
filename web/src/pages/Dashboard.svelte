<script>
  import { Plus } from '@lucide/svelte';
  import { api } from '../lib/api.js';
  import { formatDate, formatDateTime, formatNumber } from '../lib/format.js';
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
    activeLocation = null,
    onNavigate = null,
    tileUrl = '',
    attribution = '',
    subdomains = '',
    displayPrefs = { units: 'km', dateFormat: 'YYYY-MM-DD', timezone: 'UTC', showDashboardMap: true }
  } = $props();

  let status = $state('loading'); // 'loading' | 'ready' | 'error'
  let errorMessage = $state('');
  let dashboard = $state(null);

  let mapExpandedOverride = $state(null);
  let mapExpanded = $derived(
    mapExpandedOverride !== null ? mapExpandedOverride : displayPrefs?.showDashboardMap !== false
  );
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
    const locationId = activeLocation?.id || '';
    const controller = new AbortController();
    loadDashboard(logbookId, locationId, controller.signal);
    loadDashboardMap(logbookId, locationId, controller.signal);
    return () => controller.abort();
  });

  async function loadDashboard(
    logbookId = activeLogbook?.id || '',
    locationId = activeLocation?.id || '',
    signal = undefined
  ) {
    status = 'loading';
    errorMessage = '';
    try {
      const query = {};
      if (logbookId) query.logbook_id = logbookId;
      if (locationId) query.station_location_id = locationId;
      const data = await api.get('/dashboard', {
        query: Object.keys(query).length > 0 ? query : undefined,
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

  async function loadDashboardMap(
    logbookId = activeLogbook?.id || '',
    locationId = activeLocation?.id || '',
    signal = undefined
  ) {
    mapLoading = true;
    mapError = '';
    try {
      const query = {};
      if (logbookId) query.logbook_id = logbookId;
      if (locationId) query.station_location_id = locationId;
      const data = await api.get('/map', {
        query: Object.keys(query).length > 0 ? query : undefined,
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
    return formatDateTime(iso, displayPrefs);
  }

  function formatContestWindow(startIso, endIso) {
    if (!startIso) return '--';
    const start = formatUtcTimestamp(startIso);
    if (!endIso) return start;
    return `${start} to ${formatUtcTimestamp(endIso)}`;
  }

  function formatCount(n) {
    return formatNumber(n, displayPrefs?.units);
  }

  function pct(part, total) {
    const p = Number(part) || 0;
    const t = Number(total) || 0;
    if (t <= 0) return 0;
    return Math.min(100, Math.round((p / t) * 100));
  }

  const SOLAR_BAND_GROUPS = ['80m-40m', '30m-20m', '17m-15m', '12m-10m'];
  const DXCC_TOTAL_DEFAULT = 340;

  function normalizeBandKey(label) {
    return String(label || '')
      .toLowerCase()
      .replace(/\s+/g, '')
      .replace(/[–—]/g, '-');
  }

  function solarBandMatrix(conditions = []) {
    const list = Array.isArray(conditions) ? conditions : [];
    const byKey = new Map();
    for (const row of list) {
      byKey.set(normalizeBandKey(row?.bands), row);
    }
    const matched = SOLAR_BAND_GROUPS.map((bands) => {
      const found = byKey.get(normalizeBandKey(bands));
      return {
        bands,
        day: found?.day || '--',
        night: found?.night || '--'
      };
    });
    const anyFound = matched.some((m) => m.day !== '--' || m.night !== '--');
    if (anyFound || list.length === 0) {
      return matched;
    }
    return list.slice(0, 4).map((row) => ({
      bands: row.bands || '--',
      day: row.day || '--',
      night: row.night || '--'
    }));
  }

  function conditionVariant(rating) {
    const norm = String(rating || '').trim().toLowerCase();
    if (norm === 'good') return 'good';
    if (norm === 'fair') return 'fair';
    if (norm === 'poor') return 'poor';
    return 'unknown';
  }

  function conditionPillClass(kind) {
    if (kind === 'good') return 'text-confirmed bg-confirmed-bg';
    if (kind === 'fair') return 'text-worked bg-worked-bg';
    if (kind === 'poor') return 'text-alert bg-alert-bg';
    return 'text-muted bg-subtle';
  }

  function qsoServiceStatuses(qso) {
    const nested = qso?.qsl || {};
    return {
      paper: {
        sent: qso?.qsl_sent || nested.paper?.sent || 'N',
        rcvd: qso?.qsl_rcvd || nested.paper?.rcvd || 'N'
      },
      lotw: {
        sent: qso?.lotw_qsl_sent || nested.lotw?.sent || 'N',
        rcvd: qso?.lotw_qsl_rcvd || nested.lotw?.rcvd || 'N'
      },
      eqsl: {
        sent: qso?.eqsl_qsl_sent || nested.eqsl?.sent || 'N',
        rcvd: qso?.eqsl_qsl_rcvd || nested.eqsl?.rcvd || 'N'
      },
      qrz: {
        sent: qso?.qrz_upload_status || qso?.qrz_qsl_sent || nested.qrz?.sent || 'N',
        rcvd: qso?.qrz_qsl_rcvd || nested.qrz?.rcvd || 'N'
      },
      clublog: {
        sent: qso?.clublog_upload_status || qso?.club_log_qsl_sent || nested.clublog?.sent || 'N',
        rcvd: qso?.clublog_qsl_rcvd || qso?.club_log_qsl_rcvd || nested.clublog?.rcvd || 'N'
      }
    };
  }

  function buildQslServiceSummary(dash) {
    const services = [
      { key: 'paper', label: 'Paper' },
      { key: 'lotw', label: 'LoTW' },
      { key: 'eqsl', label: 'eQSL' },
      { key: 'qrz', label: 'QRZ' },
      { key: 'clublog', label: 'ClubLog' }
    ];
    const serverMap = dash?.qsl_summary;
    if (serverMap && typeof serverMap === 'object') {
      return {
        fromRecent: false,
        rows: services.map((svc) => ({
          key: svc.key,
          label: svc.label,
          sent: Number(serverMap[svc.key]?.sent) || 0,
          rcvd: Number(serverMap[svc.key]?.rcvd ?? serverMap[svc.key]?.received) || 0
        }))
      };
    }

    const recent = Array.isArray(dash?.recent_qsos) ? dash.recent_qsos : [];
    const counts = Object.fromEntries(services.map((svc) => [svc.key, { sent: 0, rcvd: 0 }]));
    for (const qso of recent) {
      const st = qsoServiceStatuses(qso);
      for (const svc of services) {
        const s = st[svc.key];
        if (s.sent === 'Y' || s.sent === 'M' || s.sent === 'Q' || s.sent === 'R') {
          counts[svc.key].sent += 1;
        }
        if (s.rcvd === 'Y' || s.rcvd === 'V') {
          counts[svc.key].rcvd += 1;
        }
      }
    }
    return {
      fromRecent: true,
      recentCount: recent.length,
      rows: services.map((svc) => ({
        key: svc.key,
        label: svc.label,
        sent: counts[svc.key].sent,
        rcvd: counts[svc.key].rcvd
      }))
    };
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
          ['QRZ', { sent: qso?.qrz_upload_status || qso?.qrz_qsl_sent, rcvd: qso?.qrz_qsl_rcvd }],
          ['ClubLog', { sent: qso?.clublog_upload_status || qso?.club_log_qsl_sent, rcvd: qso?.clublog_qsl_rcvd || qso?.club_log_qsl_rcvd }],
          ['HRDlog', { sent: qso?.hrdlog_upload_status || qso?.hrdlog_qsl_sent, rcvd: '' }],
          ['DCL', { sent: qso?.dcl_qsl_sent, rcvd: qso?.dcl_qsl_rcvd }]
        ];
    const confirmed = services.filter(([, s]) => s?.rcvd === 'Y' || s?.rcvd === 'V').map(([name]) => name);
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

  function goTo(routeId, options = undefined) {
    if (typeof onNavigate === 'function') {
      if (options !== undefined) {
        onNavigate(routeId, options);
      } else {
        onNavigate(routeId);
      }
    }
  }
</script>

<div class="flex flex-col gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-baseline gap-2.5 min-w-0">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Dashboard</h1>
      {#if activeLogbook}
        <span class="text-sm text-muted">
          Station <span class="mono font-medium text-ink">{activeLocation?.station_callsign || activeLogbook.station_callsign || activeLogbook.callsign}</span>{#if activeLocation?.name}{' '}({activeLocation.name}){/if}
          <span class="mx-1">/</span>
          Logbook <span class="font-medium text-ink">{activeLogbook.name}</span>
        </span>
      {/if}
    </div>

    {#if onNavigate}
      <div class="flex items-center gap-2">
        <button type="button" class="btn btn-primary btn-sm" onclick={() => goTo('log-qso')}>
          <Plus class="w-3.5 h-3.5" aria-hidden="true" />
          <span>Log QSO</span>
        </button>
      </div>
    {/if}
  </div>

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
    {@const solarCols = solarBandMatrix(solar.band_conditions)}
    {@const dxccTotal = Number(summary.dxcc_total) || DXCC_TOTAL_DEFAULT}
    {@const dxccWorked = Number(summary.dxcc_worked) || 0}
    {@const dxccConfirmed = Number(summary.dxcc_confirmed) || 0}
    {@const dxccAwaiting = Math.max(0, dxccWorked - dxccConfirmed)}
    {@const dxccNeeded = Math.max(0, dxccTotal - dxccWorked)}
    {@const qslBreakdown = buildQslServiceSummary(dashboard)}

    <section class="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3" aria-label="Station summary">
      <div class="bg-surface border border-border rounded-[10px] shadow-[var(--shadow-sm)] p-4 flex flex-col gap-1 min-w-0">
        <span class="text-[13px] font-medium text-muted">Total QSOs</span>
        <span class="text-2xl font-bold leading-tight text-ink mono">{formatCount(summary.qsos_total)}</span>
        <span class="text-xs text-muted">
          {#if activeLogbook?.station_callsign}
            Station <span class="mono">{activeLogbook.station_callsign}</span>
          {:else}
            All active logbooks
          {/if}
        </span>
      </div>

      <div class="bg-surface border border-border rounded-[10px] shadow-[var(--shadow-sm)] p-4 flex flex-col gap-1 min-w-0">
        <span class="text-[13px] font-medium text-muted">This year</span>
        <span class="text-2xl font-bold leading-tight text-ink mono">{formatCount(summary.qsos_year)}</span>
        <span class="text-xs text-muted">Calendar year</span>
      </div>

      <div class="bg-surface border border-border rounded-[10px] shadow-[var(--shadow-sm)] p-4 flex flex-col gap-1 min-w-0">
        <span class="text-[13px] font-medium text-muted">This month</span>
        <span class="text-2xl font-bold leading-tight text-ink mono">{formatCount(summary.qsos_month)}</span>
        <span class="text-xs text-muted">Current month</span>
      </div>

      <div class="bg-surface border border-border rounded-[10px] shadow-[var(--shadow-sm)] p-4 flex flex-col gap-1 min-w-0">
        <span class="text-[13px] font-medium text-muted">Today</span>
        <span class="text-2xl font-bold leading-tight text-ink mono">{formatCount(summary.qsos_today)}</span>
        <span class="text-xs text-muted">UTC day</span>
      </div>

      <div class="bg-surface border border-border rounded-[10px] shadow-[var(--shadow-sm)] p-4 flex flex-col gap-1 min-w-0">
        <span class="text-[13px] font-medium text-muted">DXCC confirmed</span>
        <div class="flex items-baseline gap-1 mono">
          <span class="text-2xl font-bold leading-tight text-ink">{formatCount(summary.dxcc_confirmed)}</span>
          <span class="text-sm text-muted">/ {formatCount(summary.dxcc_worked)}</span>
        </div>
        <div class="h-1.5 rounded-full bg-subtle overflow-hidden my-0.5" aria-hidden="true">
          <span
            class="block h-full bg-confirmed rounded-full"
            style={`width: ${pct(summary.dxcc_confirmed, summary.dxcc_worked)}%`}
          ></span>
        </div>
        <span class="text-xs text-muted">Confirmed ({pct(summary.dxcc_confirmed, summary.dxcc_worked)}%)</span>
      </div>

      <div class="bg-surface border border-border rounded-[10px] shadow-[var(--shadow-sm)] p-4 flex flex-col gap-1 min-w-0">
        <span class="text-[13px] font-medium text-muted">Grids confirmed</span>
        <div class="flex items-baseline gap-1 mono">
          <span class="text-2xl font-bold leading-tight text-ink">{formatCount(summary.grids_confirmed)}</span>
          <span class="text-sm text-muted">/ {formatCount(summary.grids_worked)}</span>
        </div>
        <div class="h-1.5 rounded-full bg-subtle overflow-hidden my-0.5" aria-hidden="true">
          <span
            class="block h-full bg-confirmed rounded-full"
            style={`width: ${pct(summary.grids_confirmed, summary.grids_worked)}%`}
          ></span>
        </div>
        <span class="text-xs text-muted">Confirmed ({pct(summary.grids_confirmed, summary.grids_worked)}%)</span>
      </div>
    </section>

    <section class="card overflow-hidden" aria-labelledby="dashboard-map-heading">
      <div class="card-header">
        <div>
          <h2 id="dashboard-map-heading" class="card-title">QSO map</h2>
          <p class="card-subtitle">
            Recent contacts plotted with great-circle paths from your station QTH.
          </p>
        </div>

        <div class="inline-flex flex-wrap items-center gap-2">
          <div class="inline-flex flex-wrap items-center gap-3 mr-2 text-[13px] text-muted" aria-label="Map legend">
            <span class="inline-flex items-center gap-1.5">
              <span class="inline-block w-3.5 h-0 border-t-2 border-solid border-confirmed" aria-hidden="true"></span>
              Confirmed
            </span>
            <span class="inline-flex items-center gap-1.5">
              <span class="inline-block w-3.5 h-0 border-t-2 border-dashed border-worked" aria-hidden="true"></span>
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
            onclick={() => (mapExpandedOverride = !mapExpanded)}
          >
            {mapExpanded ? 'Hide map' : 'Show map'}
          </button>
        </div>
      </div>

      {#if mapExpanded}
        <div id="dashboard-qso-map-panel" class="p-3 bg-subtle">
          {#if mapLoading && !mapData}
            <div class="p-3">
              <StateBox
                state="loading"
                title="Loading QSO map"
                message="Fetching station coordinates and recent contact paths."
              />
            </div>
          {:else if mapError}
            <div class="p-3">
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
              subdomains={subdomains || mapData?.map_subdomains || mapData?.tile_config?.subdomains || ''}
              units={displayPrefs?.units || 'km'}
              height="300px"
            />
          {/if}
        </div>
      {/if}
    </section>

    <div class="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
      <div class="lg:col-span-8 flex flex-col gap-4 min-w-0">
        <section class="card overflow-hidden" aria-labelledby="recent-qsos-heading">
          <div class="card-header">
            <div>
              <h2 id="recent-qsos-heading" class="card-title">Recent QSOs</h2>
              <p class="card-subtitle">Latest logged contacts with service activity and QSL status.</p>
            </div>
            {#if onNavigate}
              <div class="inline-flex flex-wrap items-center gap-2">
                <button type="button" class="btn btn-sm" onclick={() => goTo('logbook')}>
                  Open logbook
                </button>
              </div>
            {/if}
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
            <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
              <table class="data-table text-[13px]">
                <thead>
                  <tr>
                    <th scope="col" class="px-2.5 py-2">{displayPrefs?.timezone && displayPrefs.timezone !== 'UTC' ? 'Time' : 'UTC'}</th>
                    <th scope="col" class="px-2.5 py-2">Callsign</th>
                    <th scope="col" class="px-2.5 py-2">Entity</th>
                    <th scope="col" class="px-2.5 py-2">Band</th>
                    <th scope="col" class="px-2.5 py-2">Mode</th>
                    <th scope="col" class="px-2.5 py-2">RST S/R</th>
                    <th scope="col" class="px-2.5 py-2">Grid</th>
                    <th scope="col" class="px-2.5 py-2">Activity</th>
                    <th scope="col" class="px-2.5 py-2">QSL</th>
                  </tr>
                </thead>
                <tbody>
                  {#each recentQsos as qso (qso.id)}
                    {@const qslBadge = qsoQslSummary(qso)}
                    <tr>
                      <td class="mono whitespace-nowrap px-2.5 py-2">{formatUtcTimestamp(qso.qso_start)}</td>
                      <td class="px-2.5 py-2">
                        {#if onNavigate}
                          <button
                            type="button"
                            class="callsign text-accent hover:underline bg-transparent border-0 p-0 cursor-pointer text-left"
                            title={`Open ${qso.call} in logbook`}
                            onclick={() => goTo('logbook', { search: qso.call })}
                          >
                            {qso.call}
                          </button>
                        {:else}
                          <span class="callsign">{qso.call}</span>
                        {/if}
                      </td>
                      <td class="px-2.5 py-2">
                        <span class="inline-flex items-center gap-2 whitespace-nowrap">
                          <FlagIcon code={qso.country_code} name={qso.country} />
                          <span>{qso.country || '--'}</span>
                        </span>
                      </td>
                      <td class="mono px-2.5 py-2 whitespace-nowrap">
                        <span>{qso.band}</span>
                        {#if qso.freq_hz}
                          <span class="text-muted ml-1 text-xs">{formatHzToMHz(qso.freq_hz)}</span>
                        {/if}
                      </td>
                      <td class="mono px-2.5 py-2 whitespace-nowrap">
                        {qso.submode || qso.mode}
                        {#if qso.prop_mode === 'SAT' && qso.sat_name}
                          <span class="text-muted">({qso.sat_name})</span>
                        {/if}
                      </td>
                      <td class="mono px-2.5 py-2 whitespace-nowrap">{qso.rst_sent || '--'} / {qso.rst_rcvd || '--'}</td>
                      <td class="mono px-2.5 py-2 whitespace-nowrap">{qso.grid || '--'}</td>
                      <td class="px-2.5 py-2">
                        <div class="inline-flex items-center gap-1.5">
                          <ActivityIndicator service="LoTW" lastSeen={qso.activity?.lotw_last_upload} />
                          <ActivityIndicator service="eQSL" lastSeen={qso.activity?.eqsl_last_upload} ag={Boolean(qso.activity?.eqsl_ag)} />
                        </div>
                      </td>
                      <td class="px-2.5 py-2">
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
            <div class="inline-flex flex-wrap items-center gap-3 text-[13px] text-muted" aria-label="Bar chart legend">
              <span class="inline-flex items-center gap-1.5">
                <span class="inline-block w-2.5 h-2.5 rounded-xs bg-confirmed" aria-hidden="true"></span>
                Confirmed
              </span>
              <span class="inline-flex items-center gap-1.5">
                <span class="inline-block w-2.5 h-2.5 rounded-xs bg-worked/50" aria-hidden="true"></span>
                Worked
              </span>
            </div>
          </div>

          <div class="card-body grid grid-cols-1 md:grid-cols-2 gap-6">
            <div class="flex flex-col gap-3 min-w-0">
              <h3 class="text-sm font-semibold text-muted">By band</h3>
              {#if byBand.length === 0}
                <StateBox
                  state="empty"
                  title="No band activity yet"
                  message="Logged contacts will appear here grouped by band."
                />
              {:else}
                <ul class="list-none m-0 p-0 flex flex-col gap-2.5">
                  {#each byBand as item}
                    {@const workedWidth = pct(item.qsos, maxBandQsos)}
                    {@const confirmedWidth = pct(item.confirmed, maxBandQsos)}
                    <li class="grid grid-cols-[54px_minmax(0,1fr)_auto] items-center gap-3 text-[13px]">
                      <span class="mono font-semibold text-ink">{item.band}</span>
                      <div
                        class="relative h-2.5 rounded-full bg-subtle overflow-hidden"
                        role="img"
                        aria-label={`${item.band}: ${item.qsos} worked, ${item.confirmed} confirmed`}
                      >
                        <span
                          class="absolute inset-y-0 left-0 rounded-full bg-worked/50"
                          style={`width: ${workedWidth}%`}
                        ></span>
                        <span
                          class="absolute inset-y-0 left-0 rounded-full bg-confirmed"
                          style={`width: ${confirmedWidth}%`}
                        ></span>
                      </div>
                      <span class="mono text-xs whitespace-nowrap text-muted">
                        <strong class="text-ink">{formatCount(item.confirmed)}</strong>/{formatCount(item.qsos)}
                      </span>
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>

            <div class="flex flex-col gap-3 min-w-0">
              <h3 class="text-sm font-semibold text-muted">By mode</h3>
              {#if byMode.length === 0}
                <StateBox
                  state="empty"
                  title="No mode activity yet"
                  message="Logged contacts will appear here grouped by mode."
                />
              {:else}
                <ul class="list-none m-0 p-0 flex flex-col gap-2.5">
                  {#each byMode as item}
                    {@const share = pct(item.qsos, totalModeQsos)}
                    <li class="grid grid-cols-[54px_minmax(0,1fr)_auto] items-center gap-3 text-[13px]">
                      <span class="mono font-semibold text-ink">{item.mode}</span>
                      <div
                        class="relative h-2.5 rounded-full bg-subtle overflow-hidden"
                        role="img"
                        aria-label={`${item.mode}: ${item.qsos} QSOs (${share}%)`}
                      >
                        <span
                          class="absolute inset-y-0 left-0 rounded-full bg-accent"
                          style={`width: ${pct(item.qsos, maxModeQsos)}%`}
                        ></span>
                      </div>
                      <span class="mono text-xs whitespace-nowrap text-muted">
                        <strong class="text-ink">{formatCount(item.qsos)}</strong>
                        <span>({share}%)</span>
                      </span>
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>
          </div>
        </section>

        <section class="card" aria-labelledby="dxpeditions-heading">
          <div class="card-header">
            <div>
              <h2 id="dxpeditions-heading" class="card-title">Active DXpeditions</h2>
              <p class="card-subtitle">Current operations matched against your DXCC status.</p>
            </div>
            {#if onNavigate}
              <button type="button" class="btn btn-sm" onclick={() => goTo('dxpeditions')}>
                See more...
              </button>
            {/if}
          </div>

          <div class="card-body">
            {#if dxpeditions.length === 0}
              <StateBox
                state="empty"
                title="No active DXpeditions listed"
                message="Scheduled DXpedition updates from NG3K will appear here."
              />
            {:else}
              <ul class="list-none m-0 p-0 divide-y divide-border-muted">
                {#each dxpeditions.slice(0, 5) as dxp}
                  {@const badge = dxpeditionBadge(dxp)}
                  <li class="flex items-start justify-between gap-3 py-3 first:pt-0 last:pb-0">
                    <div class="flex flex-col gap-1 min-w-0">
                      <div class="flex flex-wrap items-center gap-2 text-[15px] font-semibold">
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
                      <div class="flex flex-wrap items-center gap-3 text-[13px] text-muted">
                        {#if dxp.start_date || dxp.end_date}
                          <span class="mono">{formatDate(dxp.start_date, displayPrefs)} to {formatDate(dxp.end_date, displayPrefs)}</span>
                        {:else if dxp.pub_date}
                          <span class="mono">{dxp.pub_date}</span>
                        {/if}
                        {#if dxp.modes}
                          <span>Modes: {dxp.modes}</span>
                        {/if}
                        {#if dxp.qsl_via}
                          <span>QSL via <span class="mono">{dxp.qsl_via}</span></span>
                        {:else if dxp.description}
                          <span>{dxp.description}</span>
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
      </div>

      <aside class="lg:col-span-4 grid grid-cols-1 md:grid-cols-2 lg:grid-cols-1 gap-4 min-w-0 items-start" aria-label="Propagation, awards, and operating schedule">
        <section class="card md:col-span-2 lg:col-span-1" aria-labelledby="solar-heading">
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

          <div class="card-body flex flex-col gap-3">
            <dl class="grid grid-cols-4 gap-1.5 m-0">
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">SFI</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate">{solar.sfi ?? '--'}</dd>
              </div>
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">SSN</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate">{solar.sn ?? '--'}</dd>
              </div>
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">A</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate">{solar.a_index ?? '--'}</dd>
              </div>
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">K</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate">{solar.k_index ?? '--'}</dd>
              </div>
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">X-Ray</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate">{solar.xray || '--'}</dd>
              </div>
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">Wind</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate">{solar.solar_wind || '--'}</dd>
              </div>
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">Geomag</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate" title={solar.geomag || ''}>{solar.geomag || '--'}</dd>
              </div>
              <div class="px-2 py-1.5 bg-subtle border border-border-muted rounded-md min-w-0">
                <dt class="text-[11px] text-muted truncate">Noise</dt>
                <dd class="m-0 mt-0.5 text-sm font-semibold text-ink mono truncate">{solar.signal_noise || '--'}</dd>
              </div>
            </dl>

            {#if solarCols.length > 0}
              <div class="table-wrap">
                <table class="data-table text-xs">
                  <thead>
                    <tr>
                      <th scope="col" class="px-2 py-1.5 w-14">Band</th>
                      {#each solarCols as col}
                        <th scope="col" class="px-1.5 py-1.5 text-center mono whitespace-nowrap">{col.bands}</th>
                      {/each}
                    </tr>
                  </thead>
                  <tbody>
                    <tr>
                      <th scope="row" class="px-2 py-1.5 text-left font-semibold text-muted">Day</th>
                      {#each solarCols as col}
                        {@const kind = conditionVariant(col.day)}
                        <td class="px-1.5 py-1.5 text-center">
                          <span
                            class={`inline-flex items-center justify-center gap-1 px-1.5 py-0.5 rounded-sm text-[11px] font-semibold whitespace-nowrap ${conditionPillClass(kind)}`}
                            title={`${col.bands} Day: ${col.day}`}
                          >
                            {#if kind !== 'unknown'}
                              <span class="text-[9px] leading-none" aria-hidden="true">
                                {#if kind === 'good'}●{:else if kind === 'fair'}◆{:else}▲{/if}
                              </span>
                            {/if}
                            {col.day}
                          </span>
                        </td>
                      {/each}
                    </tr>
                    <tr>
                      <th scope="row" class="px-2 py-1.5 text-left font-semibold text-muted">Night</th>
                      {#each solarCols as col}
                        {@const kind = conditionVariant(col.night)}
                        <td class="px-1.5 py-1.5 text-center">
                          <span
                            class={`inline-flex items-center justify-center gap-1 px-1.5 py-0.5 rounded-sm text-[11px] font-semibold whitespace-nowrap ${conditionPillClass(kind)}`}
                            title={`${col.bands} Night: ${col.night}`}
                          >
                            {#if kind !== 'unknown'}
                              <span class="text-[9px] leading-none" aria-hidden="true">
                                {#if kind === 'good'}●{:else if kind === 'fair'}◆{:else}▲{/if}
                              </span>
                            {/if}
                            {col.night}
                          </span>
                        </td>
                      {/each}
                    </tr>
                  </tbody>
                </table>
              </div>
            {/if}
          </div>

          <div class="card-footer justify-between text-[13px]">
            <span class="text-xs text-muted">Hourly solar report</span>
            <a
              class="font-medium text-accent hover:underline"
              href={solar.credit_url || 'https://www.hamqsl.com/solar.html'}
              target="_blank"
              rel="noopener noreferrer"
            >
              {solar.credit || 'Data courtesy of HAMQSL.com'}
            </a>
          </div>
        </section>

        <section class="card" aria-labelledby="dxcc-breakdown-heading">
          <div class="card-header">
            <div>
              <h2 id="dxcc-breakdown-heading" class="card-title">DXCC breakdown</h2>
              <p class="card-subtitle">Entity progress out of {formatCount(dxccTotal)} current entities.</p>
            </div>
            {#if onNavigate}
              <button type="button" class="btn btn-sm" onclick={() => goTo('awards', { awardProgram: 'DXCC' })}>
                Awards
              </button>
            {/if}
          </div>

          <div class="card-body flex flex-col gap-3">
            <dl class="grid grid-cols-2 sm:grid-cols-4 gap-2 m-0">
              <div class="px-2.5 py-2 rounded-md border border-border-muted bg-subtle">
                <dt class="text-xs text-muted">Worked</dt>
                <dd class="m-0 mt-0.5 text-lg font-bold text-ink mono">{formatCount(dxccWorked)}</dd>
              </div>
              <div class="px-2.5 py-2 rounded-md border border-confirmed/30 bg-confirmed-bg/50">
                <dt class="text-xs text-confirmed font-medium">Confirmed</dt>
                <dd class="m-0 mt-0.5 text-lg font-bold text-confirmed mono">{formatCount(dxccConfirmed)}</dd>
              </div>
              <div class="px-2.5 py-2 rounded-md border border-worked/30 bg-worked-bg/50">
                <dt class="text-xs text-worked font-medium">Awaiting</dt>
                <dd class="m-0 mt-0.5 text-lg font-bold text-worked mono">{formatCount(dxccAwaiting)}</dd>
              </div>
              <div class="px-2.5 py-2 rounded-md border border-border-muted bg-subtle">
                <dt class="text-xs text-muted">Needed</dt>
                <dd class="m-0 mt-0.5 text-lg font-bold text-muted mono">{formatCount(dxccNeeded)}</dd>
              </div>
            </dl>

            <div class="flex flex-col gap-1.5">
              <div
                class="h-2 rounded-full bg-subtle overflow-hidden flex"
                role="img"
                aria-label={`DXCC progress: ${dxccConfirmed} confirmed, ${dxccAwaiting} awaiting confirmation, ${dxccNeeded} needed out of ${dxccTotal}`}
              >
                <span
                  class="h-full bg-confirmed"
                  style={`width: ${pct(dxccConfirmed, dxccTotal)}%`}
                ></span>
                <span
                  class="h-full bg-worked/70"
                  style={`width: ${pct(dxccAwaiting, dxccTotal)}%`}
                ></span>
              </div>
              <div class="flex items-center justify-between text-xs text-muted mono">
                <span>{pct(dxccConfirmed, dxccTotal)}% confirmed</span>
                <span>{pct(dxccWorked, dxccTotal)}% worked</span>
              </div>
            </div>
          </div>
        </section>

        <section class="card" aria-labelledby="qsl-summary-heading">
          <div class="card-header">
            <div>
              <h2 id="qsl-summary-heading" class="card-title">QSL summary</h2>
              <p class="card-subtitle">
                {#if qslBreakdown.fromRecent}
                  Sent and received counts across {formatCount(qslBreakdown.recentCount)} recent contacts.
                {:else}
                  Sent and received totals by QSL service.
                {/if}
              </p>
            </div>
            {#if onNavigate}
              <button type="button" class="btn btn-sm" onclick={() => goTo('logbook')}>
                Logbook
              </button>
            {/if}
          </div>

          <div class="table-wrap border-0 rounded-none rounded-b-[10px]">
            <table class="data-table text-[13px]">
              <thead>
                <tr>
                  <th scope="col" class="px-3 py-2">Service</th>
                  <th scope="col" class="px-3 py-2 text-right">Sent</th>
                  <th scope="col" class="px-3 py-2 text-right">Received</th>
                </tr>
              </thead>
              <tbody>
                {#each qslBreakdown.rows as row (row.key)}
                  <tr>
                    <td class="px-3 py-1.5 font-medium text-ink">{row.label}</td>
                    <td class="px-3 py-1.5 text-right mono text-muted">
                      <span class="inline-flex items-center gap-1">
                        <span class="text-[10px] text-worked" aria-hidden="true">▲</span>
                        {formatCount(row.sent)}
                      </span>
                    </td>
                    <td class="px-3 py-1.5 text-right mono font-semibold text-confirmed">
                      <span class="inline-flex items-center gap-1">
                        <span class="text-[10px]" aria-hidden="true">▼</span>
                        {formatCount(row.rcvd)}
                      </span>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </section>

        <section class="card" aria-labelledby="contests-heading">
          <div class="card-header">
            <div>
              <h2 id="contests-heading" class="card-title">Upcoming contests</h2>
              <p class="card-subtitle">Calendar schedule in UTC.</p>
            </div>
            {#if onNavigate}
              <button type="button" class="btn btn-sm" onclick={() => goTo('contests')}>
                See more...
              </button>
            {/if}
          </div>

          <div class="card-body">
            {#if contests.length === 0}
              <StateBox
                state="empty"
                title="No upcoming contests"
                message="Contest calendar entries will appear after the next scheduled refresh."
              />
            {:else}
              <ul class="list-none m-0 p-0 divide-y divide-border-muted">
                {#each contests.slice(0, 5) as contest}
                  {@const contestName = contest.name || contest.title}
                  {@const contestUrl = contest.url || contest.link}
                  <li class="flex items-start justify-between gap-3 py-3 first:pt-0 last:pb-0">
                    <div class="flex flex-col gap-1 min-w-0">
                      <div class="flex flex-wrap items-center gap-2 text-[15px] font-semibold">
                        {#if contestUrl}
                          <a href={contestUrl} target="_blank" rel="noopener noreferrer">
                            {contestName}
                          </a>
                        {:else}
                          <span>{contestName}</span>
                        {/if}
                      </div>
                      <div class="flex flex-wrap items-center gap-3 text-[13px] text-muted">
                        {#if contest.start_utc}
                          <span class="mono">{formatContestWindow(contest.start_utc, contest.end_utc)}</span>
                        {:else if contest.description}
                          <span>{contest.description}</span>
                        {:else if contest.pub_date}
                          <span class="mono">{contest.pub_date}</span>
                        {/if}
                        {#if contest.mode}
                          <span class="px-1.5 py-0.5 rounded-sm border border-border bg-subtle text-ink text-xs mono">
                            {contest.mode}
                          </span>
                        {/if}
                      </div>
                    </div>
                    <StatusBadge variant="queued" label="Upcoming" />
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        </section>
      </aside>
    </div>
  {/if}
</div>
