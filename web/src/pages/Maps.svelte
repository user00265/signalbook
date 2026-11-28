<script>
  import { api } from '../lib/api.js';
  import LeafletMap from '../lib/components/LeafletMap.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  const DEFAULT_TILE_URL = 'https://tile.openstreetmap.org/{z}/{x}/{y}.png';
  const DEFAULT_ATTRIBUTION = '© OpenStreetMap contributors';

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

<div class="maps-page">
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
    <section class="card map-toolbar-card" aria-label="Map controls">
      <div class="toolbar-row">
        <div class="tabs map-tabs" role="tablist" aria-label="Map mode">
          <button
            type="button"
            role="tab"
            id="tab-qso-map"
            class="tab-btn"
            aria-selected={viewMode === 'qso'}
            aria-controls="panel-qso-map"
            onclick={() => (viewMode = 'qso')}
          >
            QSO map
          </button>
          <button
            type="button"
            role="tab"
            id="tab-grid-map"
            class="tab-btn"
            aria-selected={viewMode === 'grid'}
            aria-controls="panel-grid-map"
            onclick={() => (viewMode = 'grid')}
          >
            Grid map
          </button>
        </div>

        <div class="filter-controls">
          {#if viewMode === 'qso'}
            <div class="inline-field">
              <label for="map-band-filter">Band</label>
              <select id="map-band-filter" class="select select-compact" bind:value={bandFilter}>
                <option value="all">All bands</option>
                {#each availableBands as band}
                  <option value={band}>{band}</option>
                {/each}
              </select>
            </div>
          {/if}

          <div class="inline-field">
            <label for="map-status-filter">Status</label>
            <select id="map-status-filter" class="select select-compact" bind:value={statusFilter}>
              <option value="all">All statuses</option>
              <option value="confirmed">Confirmed only</option>
              <option value="worked">Worked only</option>
            </select>
          </div>
        </div>
      </div>

      <div class="map-meta-strip">
        {#if station}
          <div class="meta-item">
            <span class="muted">Station QTH</span>
            <span class="callsign">{station.call}</span>
            {#if station.grid}
              <span class="grid-ref">{station.grid}</span>
            {/if}
            <span class="mono muted">{formatCoord(station.lat, station.lon)}</span>
          </div>
        {/if}

        <div class="meta-item">
          {#if viewMode === 'qso'}
            <StatusBadge variant="confirmed" label={`${summaryCounts.pathsConfirmed} confirmed paths`} />
            <StatusBadge variant="worked" label={`${summaryCounts.pathsWorked} worked paths`} />
          {:else}
            <StatusBadge variant="confirmed" label={`${summaryCounts.gridsConfirmed} confirmed grids`} />
            <StatusBadge variant="worked" label={`${summaryCounts.gridsWorked} worked grids`} />
          {/if}
        </div>
      </div>
    </section>

    <div class="map-workspace">
      <div
        id={viewMode === 'qso' ? 'panel-qso-map' : 'panel-grid-map'}
        role="tabpanel"
        aria-labelledby={viewMode === 'qso' ? 'tab-qso-map' : 'tab-grid-map'}
        class="card map-stage-card"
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

          <div class="map-legend" aria-label="Map legend">
            {#if viewMode === 'qso'}
              <span class="legend-item">
                <span class="legend-line legend-confirmed" aria-hidden="true"></span>
                <span class="legend-dot dot-confirmed" aria-hidden="true"></span>
                <span>Confirmed path</span>
              </span>
              <span class="legend-item">
                <span class="legend-line legend-worked" aria-hidden="true"></span>
                <span class="legend-dot dot-worked" aria-hidden="true"></span>
                <span>Worked path (dashed)</span>
              </span>
              <span class="legend-item">
                <span class="legend-qth" aria-hidden="true"></span>
                <span>Station QTH</span>
              </span>
            {:else}
              <span class="legend-item">
                <span class="legend-swatch swatch-confirmed" aria-hidden="true"></span>
                <span>Confirmed grid (solid)</span>
              </span>
              <span class="legend-item">
                <span class="legend-swatch swatch-worked" aria-hidden="true"></span>
                <span>Worked grid (dashed)</span>
              </span>
            {/if}
          </div>
        </div>

        <div class="map-canvas-wrap">
          <LeafletMap
            mode={viewMode}
            home={homeStation}
            points={filteredPaths}
            grids={filteredGrids}
            {tileUrl}
            {attribution}
            height="480px"
            selectedCall={selectedPath?.call || ''}
            selectedGrid={selectedGrid?.grid || ''}
            onSelectPoint={handleSelectPoint}
            onSelectGrid={handleSelectGrid}
          />
        </div>

        {#if viewMode === 'qso' && selectedPath}
          <div class="selected-bar" aria-label="Selected QSO summary">
            <div class="selected-bar-main">
              <span class="callsign">{selectedPath.call}</span>
              <span class="mono">{selectedPath.band} {selectedPath.mode}</span>
              {#if selectedPath.grid}
                <span class="grid-ref">{selectedPath.grid}</span>
              {/if}
              <span class="mono muted">{selectedPath.distanceKm.toLocaleString('en-US')} km</span>
              <span class="mono muted">{selectedPath.bearingDeg}°</span>
            </div>
            <StatusBadge
              variant={selectedPath.confirmed ? 'confirmed' : 'worked'}
              label={selectedPath.confirmed ? 'Confirmed' : 'Worked'}
            />
          </div>
        {:else if viewMode === 'grid' && selectedGrid}
          <div class="selected-bar" aria-label="Selected grid summary">
            <div class="selected-bar-main">
              <span class="grid-ref">{selectedGrid.grid}</span>
              <span class="mono">{selectedGrid.count.toLocaleString('en-US')} QSOs</span>
              <span class="mono muted">{formatCoord(selectedGrid.center.lat, selectedGrid.center.lon)}</span>
            </div>
            <StatusBadge
              variant={selectedGrid.confirmed ? 'confirmed' : 'worked'}
              label={selectedGrid.confirmed ? 'Confirmed' : 'Worked'}
            />
          </div>
        {/if}

        <div class="card-footer tile-note-footer">
          <span class="tile-source-label">Tile source</span>
          <code class="tile-url">{tileUrl}</code>
        </div>
      </div>

      <aside class="map-inspector" aria-label="Selected map item details">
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
                <div class="detail-call callsign">{selectedPath.call}</div>
                <dl class="detail-list">
                  <div class="detail-row">
                    <dt>Grid square</dt>
                    <dd class="mono">{selectedPath.grid || '--'}</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Band and mode</dt>
                    <dd class="mono">{selectedPath.band} {selectedPath.mode}</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Great-circle distance</dt>
                    <dd class="mono">{selectedPath.distanceKm.toLocaleString('en-US')} km</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Initial bearing</dt>
                    <dd class="mono">{selectedPath.bearingDeg}°</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Coordinates</dt>
                    <dd class="mono">{formatCoord(selectedPath.lat, selectedPath.lon)}</dd>
                  </div>
                </dl>
              {:else}
                <p class="muted">No paths match the active band and status filters.</p>
              {/if}
            </div>
          </section>

          <section class="card">
            <div class="card-header">
              <h3 class="card-title">Plotted stations</h3>
              <span class="mono muted">{filteredPaths.length}</span>
            </div>
            {#if filteredPaths.length === 0}
              <div class="card-body">
                <p class="muted">Adjust the band or status filter to show worked stations.</p>
              </div>
            {:else}
              <ul class="selector-list">
                {#each filteredPaths as item, idx (item.call + '|' + item.band + '|' + (item.qso_start || idx))}
                  <li>
                    <button
                      type="button"
                      class="selector-item"
                      class:active={selectedPath?.call === item.call}
                      onclick={() => (selectedPathCall = item.call)}
                    >
                      <span class="selector-main">
                        <span class="callsign">{item.call}</span>
                        <span class="mono muted">{item.grid}</span>
                      </span>
                      <span class="selector-meta">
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
                <div class="detail-call mono">{selectedGrid.grid}</div>
                <dl class="detail-list">
                  <div class="detail-row">
                    <dt>Contacts logged</dt>
                    <dd class="mono">{selectedGrid.count.toLocaleString('en-US')}</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Square center</dt>
                    <dd class="mono">
                      {formatCoord(selectedGrid.center.lat, selectedGrid.center.lon)}
                    </dd>
                  </div>
                  <div class="detail-row">
                    <dt>Confirmation state</dt>
                    <dd>{selectedGrid.confirmed ? 'Confirmed via QSL' : 'Worked, awaiting QSL'}</dd>
                  </div>
                </dl>
              {:else}
                <p class="muted">No grids match the active status filter.</p>
              {/if}
            </div>
          </section>

          <section class="card">
            <div class="card-header">
              <h3 class="card-title">Maidenhead directory</h3>
              <span class="mono muted">{filteredGrids.length}</span>
            </div>
            {#if filteredGrids.length === 0}
              <div class="card-body">
                <p class="muted">Adjust the status filter to display worked grid squares.</p>
              </div>
            {:else}
              <ul class="selector-list">
                {#each filteredGrids as item (item.grid)}
                  <li>
                    <button
                      type="button"
                      class="selector-item"
                      class:active={selectedGrid?.grid === item.grid}
                      onclick={() => (selectedGridCode = item.grid)}
                    >
                      <span class="selector-main">
                        <span class="grid-ref">{item.grid}</span>
                        <span class="mono muted">{item.count} QSOs</span>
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

<style>
  .maps-page {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .map-toolbar-card {
    padding: var(--space-4) var(--space-5);
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .toolbar-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .map-tabs {
    border-bottom: none;
  }

  .filter-controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
  }

  .inline-field {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  .select-compact {
    width: auto;
    min-height: 32px;
    padding: 0.25rem 0.625rem;
    font-size: 0.8125rem;
  }

  .map-meta-strip {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding-top: var(--space-3);
    border-top: 1px solid var(--border-muted);
    font-size: 0.875rem;
  }

  .meta-item {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .map-workspace {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 320px;
    gap: var(--space-5);
    align-items: start;
  }

  .map-stage-card {
    overflow: hidden;
  }

  .map-legend {
    display: flex;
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

  .legend-line {
    width: 16px;
    height: 0;
    border-top-width: 2px;
  }

  .legend-confirmed {
    border-top-style: solid;
    border-top-color: var(--status-confirmed);
  }

  .legend-worked {
    border-top-style: dashed;
    border-top-color: var(--status-worked);
  }

  .legend-dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    display: inline-block;
  }

  .dot-confirmed {
    background-color: var(--status-confirmed);
  }

  .dot-worked {
    background-color: var(--status-worked);
  }

  .legend-qth {
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background-color: var(--text-primary);
    box-shadow: 0 0 0 3px var(--status-confirmed-bg);
    border: 2px solid var(--status-confirmed);
    display: inline-block;
  }

  .legend-swatch {
    width: 14px;
    height: 14px;
    border-radius: 2px;
    display: inline-block;
  }

  .swatch-confirmed {
    background-color: color-mix(in srgb, var(--status-confirmed) 36%, transparent);
    border: 1.5px solid var(--status-confirmed);
  }

  .swatch-worked {
    background-color: color-mix(in srgb, var(--status-worked) 28%, transparent);
    border: 1.5px dashed var(--status-worked);
  }

  .map-canvas-wrap {
    padding: var(--space-3);
    background-color: var(--bg-subtle);
  }

  .selected-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-5);
    border-top: 1px solid var(--border-muted);
    background-color: var(--bg-surface);
    font-size: 0.875rem;
  }

  .selected-bar-main {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
  }

  .tile-note-footer {
    justify-content: flex-start;
    gap: var(--space-2);
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .tile-source-label {
    font-weight: 500;
  }

  .tile-url {
    font-size: 0.75rem;
    color: var(--text-primary);
    word-break: break-all;
  }

  .map-inspector {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .detail-call {
    font-size: 1.375rem;
    font-weight: 700;
    margin-bottom: var(--space-3);
  }

  .detail-list {
    margin: 0;
    display: grid;
    gap: var(--space-2);
  }

  .detail-row {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-3);
    padding-bottom: var(--space-2);
    border-bottom: 1px solid var(--border-muted);
    font-size: 0.875rem;
  }

  .detail-row:last-child {
    border-bottom: none;
    padding-bottom: 0;
  }

  .detail-row dt {
    color: var(--text-secondary);
  }

  .detail-row dd {
    margin: 0;
    font-weight: 500;
    text-align: right;
  }

  .selector-list {
    list-style: none;
    margin: 0;
    padding: var(--space-2);
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 320px;
    overflow-y: auto;
  }

  .selector-item {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    padding: 0.5rem 0.625rem;
    border: 1px solid transparent;
    border-radius: var(--radius-md);
    background: transparent;
    color: var(--text-primary);
    font-family: var(--font-sans);
    font-size: 0.8125rem;
    text-align: left;
    cursor: pointer;
    transition: background-color var(--transition-fast), border-color var(--transition-fast);
  }

  .selector-item:hover {
    background-color: var(--bg-subtle);
  }

  .selector-item.active {
    background-color: var(--status-confirmed-bg);
    border-color: color-mix(in srgb, var(--status-confirmed) 35%, transparent);
  }

  .selector-main,
  .selector-meta {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }

  @media (max-width: 1040px) {
    .map-workspace {
      grid-template-columns: 1fr;
    }
  }
</style>
