<script>
  import { api } from '../lib/api.js';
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

  let {
    activeLogbook = null,
    tileUrl: configTileUrl = '',
    attribution: configAttribution = '',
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
  let bandFilter = $state('all');
  let statusFilter = $state('all');

  let loading = $state(true);
  let error = $state('');
  let mapData = $state(null);

  let selectedPathCall = $state('');
  let selectedGridCode = $state('');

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

  async function loadMap(signal) {
    loading = true;
    error = '';
    try {
      const data = await api.get('/map', {
        signal,
        query: activeLogbook?.id ? { logbook_id: activeLogbook.id } : undefined
      });
      mapData = data;
      if (data?.paths?.length && !selectedPathCall) {
        selectedPathCall = data.paths[0].call;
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
    const _lb = activeLogbook?.id;
    const controller = new AbortController();
    loadMap(controller.signal);
    return () => controller.abort();
  });

  let tileUrl = $derived(configTileUrl || mapData?.map_tile_url || mapData?.tile_url || DEFAULT_TILE_URL);
  let attribution = $derived(configAttribution || mapData?.map_attribution || DEFAULT_ATTRIBUTION);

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
    const list = mapData?.paths || [];
    const seen = new Set();
    for (const item of list) {
      if (item.band) seen.add(item.band);
    }
    return Array.from(seen);
  });

  let filteredPaths = $derived.by(() => {
    const list = mapData?.paths || [];
    return list
      .filter((item) => {
        if (bandFilter !== 'all' && item.band !== bandFilter) return false;
        if (statusFilter === 'confirmed' && !item.confirmed) return false;
        if (statusFilter === 'worked' && item.confirmed) return false;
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
    return filteredPaths.find((p) => p.call === selectedPathCall) || filteredPaths[0];
  });

  let filteredGrids = $derived.by(() => {
    const list = mapData?.grids || [];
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
      pathsConfirmed: paths.filter((p) => p.confirmed).length,
      pathsWorked: paths.filter((p) => !p.confirmed).length,
      gridsConfirmed: grids.filter((g) =>
        typeof g.confirmed === 'boolean' ? g.confirmed : g.status === 'confirmed'
      ).length,
      gridsWorked: grids.filter((g) =>
        typeof g.confirmed === 'boolean' ? !g.confirmed : g.status !== 'confirmed'
      ).length
    };
  });

  function handleSelectPoint(pt) {
    if (pt?.call) {
      selectedPathCall = pt.call;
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
      {#if station}
        <span class="text-sm text-muted">
          Station QTH <span class="callsign text-ink">{station.call}</span>
          {#if station.grid}
            <span class="grid-ref text-ink ml-1">{station.grid}</span>
          {/if}
          <span class="mono ml-1">{formatCoord(station.lat, station.lon)}</span>
        </span>
      {/if}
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
    <section class="card px-4 pt-2 pb-3 flex flex-wrap items-center justify-between gap-3" aria-label="Map controls">
      <TabBar
        tabs={MAP_TABS}
        active={viewMode}
        ariaLabel="Map mode"
        onSelect={(id) => (viewMode = id)}
      />

      <div class="flex flex-wrap items-center gap-3">
        {#if viewMode === 'qso'}
          <div class="inline-flex items-center gap-2 text-sm text-muted">
            <label for="map-band-filter">Band</label>
            <select
              id="map-band-filter"
              class="select !w-auto !min-h-8 !py-1 !px-2.5 text-[13px]"
              bind:value={bandFilter}
            >
              <option value="all">All bands</option>
              {#each availableBands as band}
                <option value={band}>{band}</option>
              {/each}
            </select>
          </div>
        {/if}

        <div class="inline-flex items-center gap-2 text-sm text-muted">
          <label for="map-status-filter">Status</label>
          <select
            id="map-status-filter"
            class="select !w-auto !min-h-8 !py-1 !px-2.5 text-[13px]"
            bind:value={statusFilter}
          >
            <option value="all">All statuses</option>
            <option value="confirmed">Confirmed only</option>
            <option value="worked">Worked only</option>
          </select>
        </div>
      </div>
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

          <div class="flex flex-wrap items-center gap-3 text-[13px] text-muted" aria-label="Map legend">
            {#if viewMode === 'qso'}
              <span class="inline-flex items-center gap-1.5">
                <span class="inline-block w-4 h-0 border-t-2 border-solid border-confirmed" aria-hidden="true"></span>
                <span class="inline-block w-2 h-2 rounded-full bg-confirmed" aria-hidden="true"></span>
                <span>Confirmed path</span>
              </span>
              <span class="inline-flex items-center gap-1.5">
                <span class="inline-block w-4 h-0 border-t-2 border-dashed border-worked" aria-hidden="true"></span>
                <span class="inline-block w-2 h-2 rounded-full bg-worked" aria-hidden="true"></span>
                <span>Worked path (dashed)</span>
              </span>
              <span class="inline-flex items-center gap-1.5">
                <span class="inline-block w-3 h-3 rounded-full bg-ink border-2 border-confirmed ring-2 ring-confirmed-bg" aria-hidden="true"></span>
                <span>Station QTH</span>
              </span>
            {:else}
              <span class="inline-flex items-center gap-1.5">
                <span class="inline-block w-3.5 h-3.5 rounded-xs bg-confirmed/35 border-[1.5px] border-solid border-confirmed" aria-hidden="true"></span>
                <span>Confirmed grid (solid)</span>
              </span>
              <span class="inline-flex items-center gap-1.5">
                <span class="inline-block w-3.5 h-3.5 rounded-xs bg-worked/30 border-[1.5px] border-dashed border-worked" aria-hidden="true"></span>
                <span>Worked grid (dashed)</span>
              </span>
            {/if}
          </div>
        </div>

        <div class="p-3 bg-subtle">
          <LeafletMap
            mode={viewMode}
            home={homeStation}
            points={filteredPaths}
            grids={filteredGrids}
            {tileUrl}
            {attribution}
            height="520px"
            selectedCall={selectedPath?.call || ''}
            selectedGrid={selectedGrid?.grid || ''}
            onSelectPoint={handleSelectPoint}
            onSelectGrid={handleSelectGrid}
          />
        </div>

        <div class="card-footer justify-start gap-2 text-[13px] text-muted">
          <span class="font-medium">Tile source</span>
          <code class="text-xs text-ink break-all">{tileUrl}</code>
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
                    <dd class="m-0 font-medium text-right mono">{selectedPath.distanceKm.toLocaleString('en-US')} km</dd>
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
                <p class="text-sm text-muted">No paths match the active band and status filters.</p>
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
                <p class="text-sm text-muted">Adjust the band or status filter to show worked stations.</p>
              </div>
            {:else}
              <ul class="list-none m-0 p-2 flex flex-col gap-0.5 max-h-80 overflow-y-auto">
                {#each filteredPaths as item, idx (item.call + '|' + item.band + '|' + (item.qso_start || idx))}
                  {@const isSelected = selectedPath?.call === item.call}
                  <li>
                    <button
                      type="button"
                      class="w-full flex items-center justify-between gap-2 px-2.5 py-2 rounded-md border text-[13px] text-left cursor-pointer transition-colors {isSelected
                        ? 'bg-confirmed-bg border-confirmed/35 text-ink'
                        : 'bg-transparent border-transparent text-ink hover:bg-subtle'}"
                      onclick={() => (selectedPathCall = item.call)}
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
                    <dd class="m-0 font-medium text-right mono">{selectedGrid.count.toLocaleString('en-US')}</dd>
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
                <p class="text-sm text-muted">No grids match the active status filter.</p>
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
                <p class="text-sm text-muted">Adjust the status filter to display worked grid squares.</p>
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
