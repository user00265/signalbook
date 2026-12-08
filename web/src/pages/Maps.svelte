<script>
  import { api } from '../lib/api.js';
  import { formatDistance, formatNumber } from '../lib/format.js';
  import LeafletMap from '../lib/components/LeafletMap.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  const DEFAULT_TILE_URL = 'https://tile.openstreetmap.org/{z}/{x}/{y}.png';
  const DEFAULT_ATTRIBUTION = '© OpenStreetMap contributors';

  const MAP_TABS = [
    { id: 'qso', label: 'QSO map' },
    { id: 'grid', label: 'Grid map' }
  ];

  const DATE_PRESETS = [
    { id: 'today', label: 'Today' },
    { id: '7d', label: 'Last 7d' },
    { id: '30d', label: 'Last 30d' },
    { id: 'month', label: 'This month' },
    { id: 'year', label: 'This year' },
    { id: 'all', label: 'All time' }
  ];

  const QSL_SOURCES = [
    { id: 'paper', label: 'Paper' },
    { id: 'lotw', label: 'LoTW' },
    { id: 'eqsl', label: 'eQSL' },
    { id: 'qrz', label: 'QRZ' },
    { id: 'clublog', label: 'ClubLog' }
  ];

  let {
    activeLogbook = null,
    activeLocation = null,
    logbooks = [],
    stationLocations = [],
    stationCallsigns = [],
    tileUrl: configTileUrl = '',
    attribution: configAttribution = '',
    subdomains: configSubdomains = '',
    displayPrefs = { units: 'km', dateFormat: 'YYYY-MM-DD', timezone: 'UTC', showDashboardMap: true },
    initialMode = 'qso',
    navigationNonce = 0
  } = $props();

  let viewMode = $state('qso'); // 'qso' | 'grid'

  $effect(() => {
    const _n = navigationNonce;
    if (initialMode === 'qso' || initialMode === 'grid') {
      viewMode = initialMode;
    }
  });

  let filtersOpen = $state(false);
  let scopeTouched = $state(false);
  let selectedLogbookScope = $state(''); // 'all_personal' | logbook.id
  let selectedStationLocationId = $state('');
  let selectedStationCallsign = $state('');
  let datePreset = $state('all');
  let dateFrom = $state('');
  let dateTo = $state('');
  let callsignFilter = $state('');
  let bandFilter = $state('all');
  let statusFilter = $state('all');
  let selectedQslSources = $state([]);

  let availableLogbooks = $derived(
    Array.isArray(logbooks) && logbooks.length > 0
      ? logbooks
      : activeLogbook
        ? [activeLogbook]
        : []
  );

  $effect(() => {
    if (!scopeTouched) {
      selectedLogbookScope = activeLogbook?.id ? String(activeLogbook.id) : 'all_personal';
      selectedStationLocationId = activeLocation?.id ? String(activeLocation.id) : '';
    }
  });

  let availableLocations = $derived.by(() => {
    const dedupe = (list) => {
      const seen = new Map();
      for (const loc of list || []) {
        if (!loc || !loc.id) continue;
        const key = String(loc.id);
        if (!seen.has(key)) seen.set(key, loc);
      }
      return Array.from(seen.values());
    };

    if (selectedLogbookScope === 'all_personal') {
      const personalLbs = availableLogbooks.filter((lb) => !lb.is_club);
      const fromPersonalLbs = personalLbs.flatMap((lb) => (Array.isArray(lb.locations) ? lb.locations : []));
      if (fromPersonalLbs.length > 0) return dedupe(fromPersonalLbs);
      const personalIds = new Set(personalLbs.map((lb) => String(lb.id)));
      return dedupe(
        (stationLocations || []).filter((loc) => {
          if (loc.owner_type === 'logbook') return false;
          if (Array.isArray(loc.logbook_ids) && loc.logbook_ids.length > 0) {
            return loc.logbook_ids.some((id) => personalIds.has(String(id)));
          }
          return !loc.logbook_id || personalIds.has(String(loc.logbook_id));
        })
      );
    }

    const targetLb = availableLogbooks.find((lb) => String(lb.id) === String(selectedLogbookScope));
    if (!targetLb) return [];
    if (Array.isArray(targetLb.locations) && targetLb.locations.length > 0) {
      return dedupe(targetLb.locations);
    }
    const targetId = String(targetLb.id);
    return dedupe(
      (stationLocations || []).filter((loc) => {
        if (Array.isArray(loc.logbook_ids) && loc.logbook_ids.length > 0) {
          return loc.logbook_ids.some((id) => String(id) === targetId);
        }
        return String(loc.logbook_id) === targetId;
      })
    );
  });

  $effect(() => {
    if (
      selectedStationLocationId &&
      !availableLocations.some((loc) => String(loc.id) === String(selectedStationLocationId))
    ) {
      selectedStationLocationId = '';
    }
  });

  let selectedLogbookObj = $derived(
    selectedLogbookScope === 'all_personal'
      ? null
      : availableLogbooks.find((lb) => String(lb.id) === String(selectedLogbookScope)) || null
  );

  let selectedLocationObj = $derived(
    selectedStationLocationId
      ? availableLocations.find((loc) => String(loc.id) === String(selectedStationLocationId)) || null
      : null
  );

  let availableStationCallsigns = $derived.by(() => {
    const seen = new Set();
    const add = (val) => {
      const c = String(val || '').trim().toUpperCase();
      if (c) seen.add(c);
    };
    for (const c of Array.isArray(stationCallsigns) ? stationCallsigns : []) add(c);
    for (const lb of availableLogbooks) {
      add(lb?.callsign);
      add(lb?.station_callsign);
    }
    for (const loc of availableLocations) {
      add(loc?.station_callsign);
    }
    for (const pt of mapData?.paths || []) {
      add(pt?.station_callsign);
    }
    return Array.from(seen).sort();
  });

  function handleLogbookScopeChange(event) {
    scopeTouched = true;
    selectedLogbookScope = event.currentTarget.value;
    selectedPathKey = '';
    selectedGridCode = '';
  }

  function handleStationLocationChange(event) {
    scopeTouched = true;
    selectedStationLocationId = event.currentTarget.value;
    selectedPathKey = '';
    selectedGridCode = '';
  }

  function handleStationCallsignChange(event) {
    scopeTouched = true;
    selectedStationCallsign = event.currentTarget.value;
    selectedPathKey = '';
    selectedGridCode = '';
  }

  let loading = $state(true);
  let error = $state('');
  let mapData = $state(null);

  let mapRef = $state(null);
  let selectedPathKey = $state('');

  function pathItemKey(item, idx = 0) {
    if (!item) return '';
    return item.id || `${item.call || ''}|${item.band || ''}|${item.mode || ''}|${item.qso_start || ''}|${idx}`;
  }
  let selectedGridCode = $state('');

  function toIsoDate(date) {
    const y = date.getUTCFullYear();
    const m = String(date.getUTCMonth() + 1).padStart(2, '0');
    const d = String(date.getUTCDate()).padStart(2, '0');
    return `${y}-${m}-${d}`;
  }

  function applyDatePreset(presetId) {
    datePreset = presetId;
    const now = new Date();
    const todayStr = toIsoDate(now);

    if (presetId === 'all') {
      dateFrom = '';
      dateTo = '';
      return;
    }
    if (presetId === 'today') {
      dateFrom = todayStr;
      dateTo = todayStr;
      return;
    }
    if (presetId === '7d') {
      const start = new Date(now);
      start.setUTCDate(start.getUTCDate() - 6);
      dateFrom = toIsoDate(start);
      dateTo = todayStr;
      return;
    }
    if (presetId === '30d') {
      const start = new Date(now);
      start.setUTCDate(start.getUTCDate() - 29);
      dateFrom = toIsoDate(start);
      dateTo = todayStr;
      return;
    }
    if (presetId === 'month') {
      const start = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1));
      dateFrom = toIsoDate(start);
      dateTo = todayStr;
      return;
    }
    if (presetId === 'year') {
      const start = new Date(Date.UTC(now.getUTCFullYear(), 0, 1));
      dateFrom = toIsoDate(start);
      dateTo = todayStr;
    }
  }

  function handleDateInputChange() {
    if (!dateFrom && !dateTo) {
      datePreset = 'all';
    } else {
      datePreset = 'custom';
    }
  }

  function toggleQslSource(sourceId) {
    if (selectedQslSources.includes(sourceId)) {
      selectedQslSources = selectedQslSources.filter((s) => s !== sourceId);
    } else {
      selectedQslSources = [...selectedQslSources, sourceId];
    }
  }

  function resetFilters() {
    datePreset = 'all';
    dateFrom = '';
    dateTo = '';
    callsignFilter = '';
    bandFilter = 'all';
    statusFilter = 'all';
    selectedQslSources = [];
    selectedStationCallsign = '';
    scopeTouched = false;
  }

  function toRad(deg) {
    return (deg * Math.PI) / 180;
  }

  function toDeg(rad) {
    return (rad * 180) / Math.PI;
  }

  function greatCircleDistanceKm(lat1, lon1, lat2, lon2) {
    const r = 6371;
    const dLat = toRad(lat2 - lat1);
    const dLon = toRad(lon2 - lon1);
    const a =
      Math.sin(dLat / 2) ** 2 +
      Math.cos(toRad(lat1)) * Math.cos(toRad(lat2)) * Math.sin(dLon / 2) ** 2;
    return Math.round(2 * r * Math.asin(Math.min(1, Math.sqrt(a))));
  }

  function initialBearingDeg(lat1, lon1, lat2, lon2) {
    const p1 = toRad(lat1);
    const p2 = toRad(lat2);
    const dLon = toRad(lon2 - lon1);
    const y = Math.sin(dLon) * Math.cos(p2);
    const x =
      Math.cos(p1) * Math.sin(p2) -
      Math.sin(p1) * Math.cos(p2) * Math.cos(dLon);
    return Math.round((toDeg(Math.atan2(y, x)) + 360) % 360);
  }

  function gridCenter(grid) {
    const clean = String(grid || '').trim().toUpperCase();
    if (!/^[A-R]{2}[0-9]{2}/.test(clean)) return null;
    const fieldLon = clean.charCodeAt(0) - 65;
    const fieldLat = clean.charCodeAt(1) - 65;
    const sqLon = Number(clean[2]);
    const sqLat = Number(clean[3]);
    return {
      lat: fieldLat * 10 + sqLat * 1 - 90 + 0.5,
      lon: fieldLon * 20 + sqLon * 2 - 180 + 1
    };
  }

  function formatCoord(lat, lon) {
    if (!Number.isFinite(Number(lat)) || !Number.isFinite(Number(lon))) return '--';
    const ns = lat >= 0 ? 'N' : 'S';
    const ew = lon >= 0 ? 'E' : 'W';
    return `${Math.abs(lat).toFixed(2)}°${ns} ${Math.abs(lon).toFixed(2)}°${ew}`;
  }

  function nextIsoDateUtc(ymd) {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(ymd)) return '';
    const d = new Date(`${ymd}T00:00:00Z`);
    if (Number.isNaN(d.getTime())) return '';
    d.setUTCDate(d.getUTCDate() + 1);
    return toIsoDate(d);
  }

  function matchesDateRange(iso) {
    if (!dateFrom && !dateTo) return true;
    if (!iso) return true;
    const day = String(iso).slice(0, 10);
    if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return true;
    if (dateFrom && day < dateFrom) return false;
    if (dateTo && day > dateTo) return false;
    return true;
  }

  function matchesQslSources(item) {
    if (selectedQslSources.length === 0) return true;
    return selectedQslSources.some((src) => {
      if (src === 'paper') return Boolean(item?.confirmed_paper);
      if (src === 'lotw') return Boolean(item?.confirmed_lotw);
      if (src === 'eqsl') return Boolean(item?.confirmed_eqsl);
      if (src === 'qrz') return Boolean(item?.confirmed_qrz);
      if (src === 'clublog') return Boolean(item?.confirmed_clublog);
      return false;
    });
  }

  async function loadMap(signal) {
    loading = true;
    error = '';
    try {
      const query = {};
      if (selectedLogbookScope === 'all_personal') {
        query.personal_scope = 'true';
      } else if (selectedLogbookScope) {
        query.logbook_id = selectedLogbookScope;
      } else if (activeLogbook?.id) {
        query.logbook_id = activeLogbook.id;
      }
      if (selectedStationLocationId) {
        query.station_location_id = selectedStationLocationId;
      }
      if (selectedStationCallsign) {
        query.station_callsign = selectedStationCallsign;
      }
      if (dateFrom && /^\d{4}-\d{2}-\d{2}$/.test(dateFrom)) {
        query.start = `${dateFrom}T00:00:00Z`;
      }
      if (dateTo && /^\d{4}-\d{2}-\d{2}$/.test(dateTo)) {
        const nextDay = nextIsoDateUtc(dateTo);
        if (nextDay) query.end = `${nextDay}T00:00:00Z`;
      }
      const data = await api.get('/map', {
        signal,
        query: Object.keys(query).length > 0 ? query : undefined
      });
      mapData = data;
      if (data?.paths?.length && !selectedPathKey) {
        selectedPathKey = pathItemKey(data.paths[0], 0);
      }
      if (data?.grids?.length && !selectedGridCode) {
        selectedGridCode = data.grids[0].grid;
      }
    } catch (err) {
      if (err?.name === 'AbortError') return;
      error = err instanceof Error ? err.message : 'Unable to load map data.';
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const _lbScope = selectedLogbookScope;
    const _loc = selectedStationLocationId;
    const _call = selectedStationCallsign;
    const _from = dateFrom;
    const _to = dateTo;
    const controller = new AbortController();
    loadMap(controller.signal);
    return () => controller.abort();
  });

  let tileUrl = $derived(configTileUrl || mapData?.map_tile_url || mapData?.tile_url || DEFAULT_TILE_URL);
  let attribution = $derived(configAttribution || mapData?.map_attribution || DEFAULT_ATTRIBUTION);
  let subdomains = $derived(
    configSubdomains || mapData?.map_subdomains || mapData?.tile_config?.subdomains || ''
  );

  let tileHost = $derived.by(() => {
    try {
      return new URL(tileUrl).host;
    } catch {
      return tileUrl;
    }
  });

  let station = $derived(mapData?.station || null);

  let homeStation = $derived(
    station
      ? {
          lat: station.lat,
          lon: station.lon,
          callsign: station.call || station.callsign || '',
          grid: station.grid || ''
        }
      : null
  );

  let availableBands = $derived.by(() => {
    const seen = new Set();
    for (const item of mapData?.paths || []) {
      if (item.band) seen.add(item.band);
    }
    for (const grid of mapData?.grids || []) {
      if (grid.band) seen.add(grid.band);
      if (Array.isArray(grid.bands)) {
        for (const b of grid.bands) {
          if (b) seen.add(b);
        }
      }
    }
    return Array.from(seen);
  });

  let activeFilterCount = $derived.by(() => {
    let count = 0;
    if (datePreset !== 'all' || dateFrom || dateTo) count += 1;
    if (callsignFilter.trim()) count += 1;
    if (bandFilter !== 'all') count += 1;
    if (statusFilter !== 'all') count += 1;
    if (selectedQslSources.length > 0) count += selectedQslSources.length;
    return count;
  });

  let filteredPaths = $derived.by(() => {
    const list = mapData?.paths || [];
    const callQuery = callsignFilter.trim().toUpperCase();
    return list
      .filter((item) => {
        if (bandFilter !== 'all' && item.band !== bandFilter) return false;
        if (statusFilter === 'confirmed' && !item.confirmed) return false;
        if (statusFilter === 'worked' && item.confirmed) return false;
        if (callQuery) {
          const callMatch = String(item.call || '').toUpperCase().includes(callQuery);
          const gridMatch = String(item.grid || '').toUpperCase().includes(callQuery);
          if (!callMatch && !gridMatch) return false;
        }
        if (!matchesDateRange(item.qso_start || item.date)) return false;
        if (!matchesQslSources(item)) return false;
        return true;
      })
      .map((item) => {
        const distanceKm =
          Number.isFinite(Number(item.distance_km)) && Number(item.distance_km) > 0
            ? Math.round(Number(item.distance_km))
            : station
              ? greatCircleDistanceKm(station.lat, station.lon, item.lat, item.lon)
              : 0;
        const bearingDeg = station
          ? initialBearingDeg(station.lat, station.lon, item.lat, item.lon)
          : 0;
        return {
          ...item,
          distanceKm,
          bearingDeg
        };
      });
  });

  let selectedPath = $derived.by(() => {
    if (!filteredPaths.length) return null;
    if (selectedPathKey) {
      const exactIdx = filteredPaths.findIndex((p, i) => pathItemKey(p, i) === selectedPathKey);
      if (exactIdx >= 0) return filteredPaths[exactIdx];
      const byCall = filteredPaths.find((p) => p.call === selectedPathKey);
      if (byCall) return byCall;
    }
    return filteredPaths[0];
  });

  let pathBandsByGrid = $derived.by(() => {
    const map = new Map();
    for (const item of mapData?.paths || []) {
      const code = String(item.grid || '').trim().toUpperCase().slice(0, 4);
      if (!code) continue;
      if (!map.has(code)) map.set(code, new Set());
      if (item.band) map.get(code).add(item.band);
    }
    return map;
  });

  let pathCallsByGrid = $derived.by(() => {
    const map = new Map();
    for (const item of mapData?.paths || []) {
      const code = String(item.grid || '').trim().toUpperCase().slice(0, 4);
      if (!code || !item.call) continue;
      if (!map.has(code)) map.set(code, []);
      map.get(code).push(String(item.call).toUpperCase());
    }
    return map;
  });

  let filteredGrids = $derived.by(() => {
    const list = mapData?.grids || [];
    const callQuery = callsignFilter.trim().toUpperCase();
    return list
      .map((item) => {
        const confirmed =
          typeof item.confirmed === 'boolean' ? item.confirmed : item.status === 'confirmed';
        const worked =
          typeof item.worked === 'boolean'
            ? item.worked
            : item.status === 'worked' || confirmed;
        const count = Number(item.count ?? item.qsos ?? 0);
        const center = gridCenter(item.grid);
        return {
          ...item,
          confirmed,
          worked,
          count,
          status: confirmed ? 'confirmed' : 'worked',
          center
        };
      })
      .filter((item) => {
        if (!item.center) return false;
        if (statusFilter === 'confirmed' && !item.confirmed) return false;
        if (statusFilter === 'worked' && item.confirmed) return false;

        const grid4 = String(item.grid || '').trim().toUpperCase().slice(0, 4);
        if (bandFilter !== 'all') {
          const explicitBands = Array.isArray(item.bands)
            ? item.bands
            : item.band
              ? [item.band]
              : null;
          if (explicitBands && explicitBands.length > 0) {
            if (!explicitBands.includes(bandFilter)) return false;
          } else {
            const derivedBands = pathBandsByGrid.get(grid4);
            if (!derivedBands || !derivedBands.has(bandFilter)) return false;
          }
        }

        if (callQuery) {
          const gridMatch = grid4.includes(callQuery);
          const calls = pathCallsByGrid.get(grid4) || [];
          const callMatch = calls.some((c) => c.includes(callQuery));
          if (!gridMatch && !callMatch) return false;
        }

        if (!matchesDateRange(item.last_qso || item.qso_start)) return false;
        if (!matchesQslSources(item)) return false;
        return true;
      });
  });

  let selectedGrid = $derived.by(() => {
    if (!filteredGrids.length) return null;
    return filteredGrids.find((g) => g.grid === selectedGridCode) || filteredGrids[0];
  });

  let summaryCounts = $derived.by(() => {
    const paths = mapData?.paths || [];
    const grids = mapData?.grids || [];
    return {
      pathsTotal: paths.length,
      pathsConfirmed: paths.filter((p) => p.confirmed).length,
      pathsWorked: paths.filter((p) => !p.confirmed).length,
      gridsTotal: grids.length,
      gridsConfirmed: grids.filter((g) =>
        typeof g.confirmed === 'boolean' ? g.confirmed : g.status === 'confirmed'
      ).length,
      gridsWorked: grids.filter((g) =>
        typeof g.confirmed === 'boolean' ? !g.confirmed : g.status !== 'confirmed'
      ).length
    };
  });

  let telemetry = $derived.by(() => {
    const items = viewMode === 'qso' ? filteredPaths : filteredGrids;
    const total = viewMode === 'qso' ? summaryCounts.pathsTotal : summaryCounts.gridsTotal;
    const confirmedCount = items.filter((i) => i.confirmed).length;
    const rate = items.length > 0 ? ((confirmedCount / items.length) * 100).toFixed(1) : '0.0';
    return {
      plotted: items.length,
      total,
      confirmedCount,
      rate
    };
  });

  function handleSelectPoint(pt) {
    if (!pt) return;
    const matchIdx = filteredPaths.findIndex(
      (p) => p.call === pt.call && (!pt.qso_start || p.qso_start === pt.qso_start) && (!pt.band || p.band === pt.band)
    );
    if (matchIdx >= 0) {
      selectedPathKey = pathItemKey(filteredPaths[matchIdx], matchIdx);
    } else if (pt.call) {
      selectedPathKey = pt.call;
    }
  }

  function handleSelectGrid(gridItem) {
    if (gridItem?.grid) {
      selectedGridCode = gridItem.grid;
    }
  }
</script>

<div class="flex flex-col gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-baseline gap-2.5 min-w-0">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Maps</h1>
      <span class="text-sm text-muted">
        {#if selectedLogbookScope === 'all_personal'}
          <span class="font-medium text-ink">All personal logbooks</span>
        {:else if selectedLogbookObj}
          Logbook <span class="font-medium text-ink">{selectedLogbookObj.name}</span>
        {:else if activeLogbook}
          Logbook <span class="font-medium text-ink">{activeLogbook.name}</span>
        {/if}
        {#if selectedLocationObj}
          <span class="mx-1">/</span>
          Station <span class="font-medium text-ink">{selectedLocationObj.name}</span>
        {/if}
        {#if selectedStationCallsign}
          <span class="mx-1">/</span>
          Callsign <span class="mono font-medium text-ink">{selectedStationCallsign}</span>
        {:else if station?.call && !selectedLocationObj && selectedLogbookScope !== 'all_personal'}
          <span class="mx-1">/</span>
          <span class="mono font-medium text-ink">{station.call}</span>
        {/if}
        {#if station?.grid}
          <span class="grid-ref text-ink ml-1.5">{station.grid}</span>
        {/if}
      </span>
    </div>

    {#if mapData}
      <div class="flex flex-wrap items-center gap-2">
        {#if viewMode === 'qso'}
          <StatusBadge variant="confirmed" label={`${summaryCounts.pathsConfirmed} confirmed paths`} />
          <StatusBadge variant="worked" label={`${summaryCounts.pathsWorked} worked paths`} />
        {:else}
          <StatusBadge variant="confirmed" label={`${summaryCounts.gridsConfirmed} confirmed grids`} />
          <StatusBadge variant="worked" label={`${summaryCounts.gridsWorked} worked grids`} />
        {/if}
      </div>
    {/if}
  </div>

  {#if loading && !mapData}
    <StateBox
      state="loading"
      title="Loading station maps"
      message="Fetching great-circle paths and Maidenhead grid squares."
    />
  {:else if error}
    <StateBox
      state="error"
      title="Could not load map data"
      message={error}
      onRetry={() => loadMap()}
    />
  {:else if !mapData}
    <StateBox
      state="empty"
      title="No map coordinates available"
      message="Log contacts with grid squares or station coordinates to plot them here."
    />
  {:else}
    <section class="card overflow-hidden" aria-label="Map controls">
      <div class="px-4 pt-2 pb-2.5 flex flex-wrap items-center justify-between gap-3">
        <TabBar
          tabs={MAP_TABS}
          active={viewMode}
          ariaLabel="Map mode"
          onSelect={(id) => (viewMode = id)}
        />

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="btn btn-sm"
            class:btn-primary={filtersOpen}
            aria-expanded={filtersOpen}
            aria-controls="map-filter-panel"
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

          {#if activeFilterCount > 0 || scopeTouched}
            <button type="button" class="btn btn-sm btn-ghost" onclick={resetFilters}>
              Clear
            </button>
          {/if}
        </div>
      </div>

      <div
        class="px-5 py-3 border-t border-border-muted bg-subtle/40 grid grid-cols-1 sm:grid-cols-3 gap-3 items-end"
        aria-label="Map scope"
      >
        <div class="flex flex-col gap-1">
          <label for="map-logbook-scope" class="text-xs font-medium text-muted">Logbook</label>
          <select
            id="map-logbook-scope"
            class="select !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-[13px]"
            value={selectedLogbookScope}
            onchange={handleLogbookScopeChange}
          >
            <option value="all_personal">All personal logbooks</option>
            {#each availableLogbooks as lb (lb.id)}
              <option value={String(lb.id)}>
                {lb.name} ({lb.station_callsign || lb.callsign}{lb.is_club ? ', club' : ''})
              </option>
            {/each}
          </select>
        </div>

        <div class="flex flex-col gap-1">
          <label for="map-station-location" class="text-xs font-medium text-muted">
            Station location
          </label>
          <select
            id="map-station-location"
            class="select !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-[13px]"
            value={selectedStationLocationId}
            onchange={handleStationLocationChange}
            disabled={availableLocations.length === 0}
          >
            <option value="">All stations</option>
            {#each availableLocations as loc (loc.id)}
              {@const locGrid = loc.gridsquare || loc.my_gridsquare}
              <option value={String(loc.id)}>
                {loc.name}{loc.station_callsign ? ` — ${loc.station_callsign}` : ''}{locGrid ? ` (${locGrid})` : ''}
              </option>
            {/each}
          </select>
        </div>

        <div class="flex flex-col gap-1">
          <label for="map-station-callsign" class="text-xs font-medium text-muted">
            Station callsign
          </label>
          <select
            id="map-station-callsign"
            class="select !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-[13px] mono"
            value={selectedStationCallsign}
            onchange={handleStationCallsignChange}
          >
            <option value="">All station callsigns</option>
            {#each availableStationCallsigns as call (call)}
              <option value={call}>{call}</option>
            {/each}
          </select>
        </div>
      </div>

      {#if filtersOpen}
        <div
          id="map-filter-panel"
          class="px-5 py-4 border-t border-border-muted bg-subtle/60 flex flex-col gap-4"
        >
          <div class="flex flex-col gap-2">
            <span class="text-xs font-medium text-muted">Date range</span>
            <div class="flex flex-wrap items-center gap-2">
              <div class="inline-flex flex-wrap items-center gap-1.5" role="group" aria-label="Date presets">
                {#each DATE_PRESETS as preset (preset.id)}
                  {@const isActive = datePreset === preset.id}
                  <button
                    type="button"
                    aria-pressed={isActive}
                    class="px-2.5 py-1 rounded-md border text-xs font-medium cursor-pointer transition-colors {isActive
                      ? 'bg-confirmed-bg border-confirmed/40 text-confirmed font-semibold'
                      : 'bg-surface border-border text-ink hover:bg-subtle'}"
                    onclick={() => applyDatePreset(preset.id)}
                  >
                    {preset.label}
                  </button>
                {/each}
              </div>

              <div class="inline-flex flex-wrap items-center gap-2 ml-auto">
                <label class="inline-flex items-center gap-1.5 text-xs text-muted">
                  <span>From</span>
                  <input
                    type="date"
                    class="input !w-auto !h-8 !min-h-8 !py-0 !px-2 text-xs mono"
                    bind:value={dateFrom}
                    onchange={handleDateInputChange}
                  />
                </label>
                <label class="inline-flex items-center gap-1.5 text-xs text-muted">
                  <span>To</span>
                  <input
                    type="date"
                    class="input !w-auto !h-8 !min-h-8 !py-0 !px-2 text-xs mono"
                    bind:value={dateTo}
                    onchange={handleDateInputChange}
                  />
                </label>
              </div>
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 items-end">
            <div class="flex flex-col gap-1">
              <label for="map-callsign-filter" class="text-xs font-medium text-muted">
                Worked callsign or grid
              </label>
              <input
                id="map-callsign-filter"
                type="search"
                class="input !h-8 !min-h-8 !py-0 !px-2.5 text-[13px] mono"
                placeholder="e.g. DL1ABC or JO62"
                bind:value={callsignFilter}
              />
            </div>

            <div class="flex flex-col gap-1">
              <label for="map-band-filter" class="text-xs font-medium text-muted">Band</label>
              <select
                id="map-band-filter"
                class="select !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-[13px]"
                bind:value={bandFilter}
              >
                <option value="all">All bands</option>
                {#each availableBands as band}
                  <option value={band}>{band}</option>
                {/each}
              </select>
            </div>

            <div class="flex flex-col gap-1">
              <label for="map-status-filter" class="text-xs font-medium text-muted">Status</label>
              <select
                id="map-status-filter"
                class="select !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-[13px]"
                bind:value={statusFilter}
              >
                <option value="all">All statuses</option>
                <option value="confirmed">Confirmed</option>
                <option value="worked">Worked</option>
              </select>
            </div>

            <div class="flex flex-col gap-1">
              <span class="text-xs font-medium text-muted">QSL source</span>
              <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="QSL source filters">
                {#each QSL_SOURCES as src (src.id)}
                  {@const active = selectedQslSources.includes(src.id)}
                  <button
                    type="button"
                    aria-pressed={active}
                    class="px-2 py-1 rounded-full border text-xs font-medium cursor-pointer transition-colors {active
                      ? 'bg-confirmed-bg border-confirmed/40 text-confirmed font-semibold'
                      : 'bg-surface border-border text-muted hover:text-ink hover:bg-subtle'}"
                    onclick={() => toggleQslSource(src.id)}
                  >
                    {src.label}
                  </button>
                {/each}
              </div>
            </div>
          </div>
        </div>
      {/if}
    </section>

    <div class="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
      <div
        id={viewMode === 'qso' ? 'panel-qso' : 'panel-grid'}
        role="tabpanel"
        aria-labelledby={viewMode === 'qso' ? 'tab-qso' : 'tab-grid'}
        class="lg:col-span-9 card overflow-hidden"
      >
        <div class="card-header">
          <div>
            <h2 class="card-title">
              {viewMode === 'qso' ? 'Great-circle QSO paths' : 'Maidenhead grid squares'}
            </h2>
            <p class="card-subtitle">
              {viewMode === 'qso'
                ? 'Select any worked station marker to inspect bearing, distance, and confirmation status.'
                : 'Four-character Maidenhead squares shaded by confirmation state with solid and dashed borders.'}
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <div class="flex flex-wrap items-center gap-3 text-[13px] text-muted mr-1" aria-label="Map legend">
              {#if viewMode === 'qso'}
                <span class="inline-flex items-center gap-1.5">
                  <span class="inline-block w-4 h-0 border-t-2 border-solid border-confirmed" aria-hidden="true"></span>
                  <span class="inline-block w-2 h-2 rounded-full bg-confirmed" aria-hidden="true"></span>
                  <span>Confirmed</span>
                </span>
                <span class="inline-flex items-center gap-1.5">
                  <span class="inline-block w-4 h-0 border-t-2 border-dashed border-worked" aria-hidden="true"></span>
                  <span class="inline-block w-2 h-2 rounded-full bg-worked" aria-hidden="true"></span>
                  <span>Worked</span>
                </span>
                <span class="inline-flex items-center gap-1.5">
                  <span class="inline-block w-3 h-3 rounded-full bg-ink border-2 border-confirmed ring-2 ring-confirmed-bg" aria-hidden="true"></span>
                  <span>Station QTH</span>
                </span>
              {:else}
                <span class="inline-flex items-center gap-1.5">
                  <span class="inline-block w-3.5 h-3.5 rounded-xs bg-confirmed/35 border-[1.5px] border-solid border-confirmed" aria-hidden="true"></span>
                  <span>Confirmed</span>
                </span>
                <span class="inline-flex items-center gap-1.5">
                  <span class="inline-block w-3.5 h-3.5 rounded-xs bg-worked/30 border-[1.5px] border-dashed border-worked" aria-hidden="true"></span>
                  <span>Worked</span>
                </span>
              {/if}
            </div>

            <button
              type="button"
              class="btn btn-sm"
              onclick={() => mapRef?.fitView?.()}
            >
              Fit view
            </button>
            <button
              type="button"
              class="btn btn-sm"
              disabled={activeFilterCount === 0 && !scopeTouched}
              onclick={resetFilters}
            >
              Reset filters
            </button>
          </div>
        </div>

        <div class="p-3 bg-subtle">
          <LeafletMap
            bind:this={mapRef}
            mode={viewMode}
            home={homeStation}
            points={filteredPaths}
            grids={filteredGrids}
            {tileUrl}
            {attribution}
            {subdomains}
            units={displayPrefs?.units || 'km'}
            height="520px"
            selectedCall={selectedPath?.call || ''}
            selectedGrid={selectedGrid?.grid || ''}
            onSelectPoint={handleSelectPoint}
            onSelectGrid={handleSelectGrid}
          />
        </div>

        <div
          class="grid grid-cols-2 lg:grid-cols-4 gap-3 px-5 py-3 border-t border-border-muted bg-subtle text-xs"
          aria-label="Map telemetry"
        >
          <div class="min-w-0 flex flex-col gap-0.5">
            <span class="text-muted">Station grid</span>
            <span class="mono font-semibold text-ink truncate">
              {station?.grid || '--'}
              {#if station?.call}
                <span class="text-muted font-normal ml-1">{station.call}</span>
              {/if}
            </span>
          </div>

          <div class="min-w-0 flex flex-col gap-0.5">
            <span class="text-muted">
              {viewMode === 'qso' ? 'Plotted paths' : 'Plotted grids'}
            </span>
            <span class="mono font-semibold text-ink tabular-nums">
              {formatNumber(telemetry.plotted, displayPrefs?.units)} / {formatNumber(telemetry.total, displayPrefs?.units)}
            </span>
          </div>

          <div class="min-w-0 flex flex-col gap-0.5">
            <span class="text-muted">Confirmed rate</span>
            <span class="mono font-semibold text-confirmed tabular-nums">
              {telemetry.rate}%
              <span class="text-muted font-normal ml-1">({telemetry.confirmedCount})</span>
            </span>
          </div>

          <div class="min-w-0 flex flex-col gap-0.5">
            <span class="text-muted">Tile source</span>
            <code class="text-xs text-ink truncate block" title={tileUrl}>{tileHost}</code>
          </div>
        </div>
      </div>

      <aside class="lg:col-span-3 flex flex-col gap-4 min-w-0" aria-label="Selected map item details">
        {#if viewMode === 'qso'}
          <section class="card">
            <div class="card-header">
              <h2 class="card-title">Contact path detail</h2>
              {#if selectedPath}
                <StatusBadge
                  variant={selectedPath.confirmed ? 'confirmed' : 'worked'}
                  label={selectedPath.confirmed ? 'Confirmed' : 'Worked'}
                />
              {/if}
            </div>
            <div class="card-body">
              {#if selectedPath}
                <div class="text-xl font-bold mb-3 callsign text-ink">{selectedPath.call}</div>
                <dl class="m-0 grid gap-2 text-sm">
                  {#if selectedPath.station_callsign}
                    <div class="flex items-baseline justify-between gap-3 pb-2 border-b border-border-muted">
                      <dt class="text-muted">Station</dt>
                      <dd class="m-0 font-medium text-right mono">
                        {selectedPath.station_callsign}{#if selectedPath.my_gridsquare}{' '}({selectedPath.my_gridsquare}){/if}
                      </dd>
                    </div>
                  {/if}
                  <div class="flex items-baseline justify-between gap-3 pb-2 border-b border-border-muted">
                    <dt class="text-muted">Grid square</dt>
                    <dd class="m-0 font-medium text-right mono">{selectedPath.grid || '--'}</dd>
                  </div>
                  <div class="flex items-baseline justify-between gap-3 pb-2 border-b border-border-muted">
                    <dt class="text-muted">Band and mode</dt>
                    <dd class="m-0 font-medium text-right mono">{selectedPath.band} {selectedPath.mode}</dd>
                  </div>
                  <div class="flex items-baseline justify-between gap-3 pb-2 border-b border-border-muted">
                    <dt class="text-muted">Great-circle distance</dt>
                    <dd class="m-0 font-medium text-right mono">{formatDistance(selectedPath.distanceKm, displayPrefs?.units)}</dd>
                  </div>
                  <div class="flex items-baseline justify-between gap-3 pb-2 border-b border-border-muted">
                    <dt class="text-muted">Initial bearing</dt>
                    <dd class="m-0 font-medium text-right mono">{selectedPath.bearingDeg}°</dd>
                  </div>
                  <div class="flex items-baseline justify-between gap-3">
                    <dt class="text-muted">Coordinates</dt>
                    <dd class="m-0 font-medium text-right mono">{formatCoord(selectedPath.lat, selectedPath.lon)}</dd>
                  </div>
                </dl>
              {:else}
                <p class="text-sm text-muted">No paths match the active filters.</p>
              {/if}
            </div>
          </section>

          <section class="card">
            <div class="card-header">
              <h3 class="card-title">Plotted stations</h3>
              <span class="mono text-sm text-muted">{filteredPaths.length}</span>
            </div>
            {#if filteredPaths.length === 0}
              <div class="card-body">
                <p class="text-sm text-muted">Adjust or reset the active filters to show worked stations.</p>
              </div>
            {:else}
              <ul class="list-none m-0 p-2 flex flex-col gap-0.5 max-h-80 overflow-y-auto">
                {#each filteredPaths as item, idx (pathItemKey(item, idx))}
                  {@const itemKey = pathItemKey(item, idx)}
                  {@const isSelected = selectedPath === item}
                  <li>
                    <button
                      type="button"
                      class="w-full flex items-center justify-between gap-2 px-2.5 py-2 rounded-md border text-[13px] text-left cursor-pointer transition-colors {isSelected
                        ? 'bg-confirmed-bg border-confirmed/35 text-ink'
                        : 'bg-transparent border-transparent text-ink hover:bg-subtle'}"
                      onclick={() => (selectedPathKey = itemKey)}
                    >
                      <span class="inline-flex items-center gap-2 min-w-0">
                        <span class="callsign">{item.call}</span>
                        <span class="mono text-muted truncate">{item.grid}</span>
                      </span>
                      <span class="inline-flex items-center gap-2 shrink-0">
                        <span class="mono">{item.band}</span>
                        <StatusBadge
                          variant={item.confirmed ? 'confirmed' : 'worked'}
                          label={item.confirmed ? 'Confirmed' : 'Worked'}
                        />
                      </span>
                    </button>
                  </li>
                {/each}
              </ul>
            {/if}
          </section>
        {:else}
          <section class="card">
            <div class="card-header">
              <h2 class="card-title">Grid square detail</h2>
              {#if selectedGrid}
                <StatusBadge
                  variant={selectedGrid.confirmed ? 'confirmed' : 'worked'}
                  label={selectedGrid.confirmed ? 'Confirmed' : 'Worked'}
                />
              {/if}
            </div>
            <div class="card-body">
              {#if selectedGrid}
                <div class="text-xl font-bold mb-3 mono text-ink">{selectedGrid.grid}</div>
                <dl class="m-0 grid gap-2 text-sm">
                  <div class="flex items-baseline justify-between gap-3 pb-2 border-b border-border-muted">
                    <dt class="text-muted">Contacts logged</dt>
                    <dd class="m-0 font-medium text-right mono">{formatNumber(selectedGrid.count, displayPrefs?.units)}</dd>
                  </div>
                  <div class="flex items-baseline justify-between gap-3 pb-2 border-b border-border-muted">
                    <dt class="text-muted">Square center</dt>
                    <dd class="m-0 font-medium text-right mono">
                      {formatCoord(selectedGrid.center.lat, selectedGrid.center.lon)}
                    </dd>
                  </div>
                  <div class="flex items-baseline justify-between gap-3">
                    <dt class="text-muted">Confirmation state</dt>
                    <dd class="m-0 font-medium text-right">
                      {selectedGrid.confirmed ? 'Confirmed via QSL' : 'Worked, awaiting QSL'}
                    </dd>
                  </div>
                </dl>
              {:else}
                <p class="text-sm text-muted">No grids match the active filters.</p>
              {/if}
            </div>
          </section>

          <section class="card">
            <div class="card-header">
              <h3 class="card-title">Maidenhead directory</h3>
              <span class="mono text-sm text-muted">{filteredGrids.length}</span>
            </div>
            {#if filteredGrids.length === 0}
              <div class="card-body">
                <p class="text-sm text-muted">Adjust or reset the active filters to display worked grid squares.</p>
              </div>
            {:else}
              <ul class="list-none m-0 p-2 flex flex-col gap-0.5 max-h-80 overflow-y-auto">
                {#each filteredGrids as item (item.grid)}
                  {@const isSelected = selectedGrid?.grid === item.grid}
                  <li>
                    <button
                      type="button"
                      class="w-full flex items-center justify-between gap-2 px-2.5 py-2 rounded-md border text-[13px] text-left cursor-pointer transition-colors {isSelected
                        ? 'bg-confirmed-bg border-confirmed/35 text-ink'
                        : 'bg-transparent border-transparent text-ink hover:bg-subtle'}"
                      onclick={() => (selectedGridCode = item.grid)}
                    >
                      <span class="inline-flex items-center gap-2 min-w-0">
                        <span class="grid-ref">{item.grid}</span>
                        <span class="mono text-muted">{item.count} QSOs</span>
                      </span>
                      <StatusBadge
                        variant={item.confirmed ? 'confirmed' : 'worked'}
                        label={item.confirmed ? 'Confirmed' : 'Worked'}
                      />
                    </button>
                  </li>
                {/each}
              </ul>
            {/if}
          </section>
        {/if}
      </aside>
    </div>
  {/if}
</div>
