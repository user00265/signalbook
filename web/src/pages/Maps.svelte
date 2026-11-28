<script>
  import { api } from '../lib/api.js';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let { activeLogbook = null } = $props();

  const MAP_WIDTH = 1000;
  const MAP_HEIGHT = 500;

  // Simplified equirectangular continent outlines (lon, lat pairs) for clear geographic orientation.
  const LANDMASSES = [
    // North America
    [
      [-168, 66], [-162, 70], [-140, 70], [-125, 71], [-95, 72], [-80, 64],
      [-64, 60], [-55, 52], [-66, 44], [-75, 36], [-81, 25], [-88, 21],
      [-83, 10], [-78, 8], [-85, 11], [-92, 15], [-105, 20], [-115, 32],
      [-124, 42], [-130, 54], [-148, 60], [-162, 58], [-168, 66]
    ],
    // Greenland
    [
      [-52, 60], [-42, 60], [-20, 70], [-18, 81], [-45, 83], [-60, 76], [-52, 60]
    ],
    // South America
    [
      [-78, 9], [-62, 10], [-50, 1], [-35, -6], [-39, -18], [-48, -28],
      [-58, -38], [-66, -54], [-74, -52], [-72, -36], [-70, -18], [-81, -5], [-78, 9]
    ],
    // Europe
    [
      [-9, 37], [0, 38], [5, 43], [16, 40], [26, 40], [30, 46], [42, 46],
      [48, 56], [42, 66], [28, 70], [10, 68], [5, 60], [8, 54], [2, 51],
      [-5, 48], [-9, 43], [-9, 37]
    ],
    // Great Britain & Ireland
    [
      [-6, 50], [2, 51], [1, 55], [-4, 58], [-7, 55], [-6, 50]
    ],
    // Africa
    [
      [-17, 15], [-10, 35], [10, 37], [32, 31], [43, 12], [51, 12],
      [41, -2], [35, -24], [20, -35], [14, -22], [10, -4], [8, 4],
      [-8, 5], [-17, 15]
    ],
    // Asia
    [
      [28, 41], [42, 42], [52, 46], [62, 68], [104, 74], [142, 72],
      [172, 66], [162, 56], [142, 52], [130, 42], [122, 32], [110, 20],
      [102, 10], [96, 16], [88, 22], [77, 8], [68, 24], [56, 26],
      [44, 13], [35, 31], [28, 41]
    ],
    // Japan
    [
      [130, 32], [136, 35], [141, 38], [145, 44], [140, 42], [134, 36], [130, 32]
    ],
    // Australia
    [
      [114, -22], [130, -12], [142, -11], [153, -26], [150, -37],
      [138, -36], [115, -34], [114, -22]
    ],
    // New Zealand
    [
      [167, -46], [174, -41], [178, -37], [173, -35], [171, -42], [167, -46]
    ]
  ];

  const REGION_VIEWS = [
    { id: 'world', label: 'World', viewBox: '0 0 1000 500' },
    { id: 'na', label: 'North America', viewBox: '85 45 310 195' },
    { id: 'eu', label: 'Europe', viewBox: '455 45 190 140' },
    { id: 'apac', label: 'Asia & Pacific', viewBox: '695 100 295 275' }
  ];

  let viewMode = $state('qso'); // 'qso' | 'grid'
  let bandFilter = $state('all');
  let statusFilter = $state('all');
  let regionId = $state('world');

  let loading = $state(true);
  let error = $state('');
  let mapData = $state(null);

  let selectedPathCall = $state('');
  let selectedGridCode = $state('');

  function project(lat, lon) {
    return {
      x: ((lon + 180) / 360) * MAP_WIDTH,
      y: ((90 - lat) / 180) * MAP_HEIGHT
    };
  }

  function polygonPoints(coords) {
    return coords
      .map(([lon, lat]) => {
        const pt = project(lat, lon);
        return `${pt.x.toFixed(1)},${pt.y.toFixed(1)}`;
      })
      .join(' ');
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

  // Computes great-circle segments split cleanly across the +/-180 deg antimeridian.
  function greatCircleSegments(lat1, lon1, lat2, lon2, steps = 48) {
    const p1 = toRad(lat1);
    const l1 = toRad(lon1);
    const p2 = toRad(lat2);
    const l2 = toRad(lon2);

    const x1 = Math.cos(p1) * Math.cos(l1);
    const y1 = Math.cos(p1) * Math.sin(l1);
    const z1 = Math.sin(p1);

    const x2 = Math.cos(p2) * Math.cos(l2);
    const y2 = Math.cos(p2) * Math.sin(l2);
    const z2 = Math.sin(p2);

    const dot = Math.max(-1, Math.min(1, x1 * x2 + y1 * y2 + z1 * z2));
    const omega = Math.acos(dot);

    const raw = [];
    for (let i = 0; i <= steps; i += 1) {
      const f = i / steps;
      let x;
      let y;
      let z;
      if (omega < 1e-6) {
        x = x1;
        y = y1;
        z = z1;
      } else {
        const sinO = Math.sin(omega);
        const a = Math.sin((1 - f) * omega) / sinO;
        const b = Math.sin(f * omega) / sinO;
        x = a * x1 + b * x2;
        y = a * y1 + b * y2;
        z = a * z1 + b * z2;
      }
      const lat = toDeg(Math.atan2(z, Math.sqrt(x * x + y * y)));
      const lon = toDeg(Math.atan2(y, x));
      raw.push({ lat, lon, ...project(lat, lon) });
    }

    const segments = [];
    let current = [];
    for (let i = 0; i < raw.length; i += 1) {
      const pt = raw[i];
      if (i > 0 && Math.abs(pt.lon - raw[i - 1].lon) > 180) {
        if (current.length > 1) {
          segments.push(current);
        }
        current = [pt];
      } else {
        current.push(pt);
      }
    }
    if (current.length > 1) {
      segments.push(current);
    }

    return segments.map((seg) =>
      seg
        .map((pt, idx) => `${idx === 0 ? 'M' : 'L'}${pt.x.toFixed(1)},${pt.y.toFixed(1)}`)
        .join(' ')
    );
  }

  // Decode 4-character Maidenhead locator (e.g. EN34) to bounding box in SVG coordinates.
  function gridToRect(grid) {
    const clean = String(grid || '').trim().toUpperCase();
    if (!/^[A-R]{2}[0-9]{2}/.test(clean)) {
      return null;
    }
    const fieldLon = clean.charCodeAt(0) - 65;
    const fieldLat = clean.charCodeAt(1) - 65;
    const sqLon = Number(clean[2]);
    const sqLat = Number(clean[3]);

    const lonWest = fieldLon * 20 + sqLon * 2 - 180;
    const latSouth = fieldLat * 10 + sqLat * 1 - 90;
    const lonEast = lonWest + 2;
    const latNorth = latSouth + 1;

    const topLeft = project(latNorth, lonWest);
    const bottomRight = project(latSouth, lonEast);

    return {
      x: topLeft.x,
      y: topLeft.y,
      width: Math.max(2, bottomRight.x - topLeft.x),
      height: Math.max(2, bottomRight.y - topLeft.y),
      cx: (topLeft.x + bottomRight.x) / 2,
      cy: (topLeft.y + bottomRight.y) / 2,
      latCenter: latSouth + 0.5,
      lonCenter: lonWest + 1
    };
  }

  function formatCoord(lat, lon) {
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

  let station = $derived(mapData?.station || null);
  let stationPoint = $derived(station ? project(station.lat, station.lon) : null);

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
        const pt = project(item.lat, item.lon);
        const segments = station
          ? greatCircleSegments(station.lat, station.lon, item.lat, item.lon)
          : [];
        const distanceKm = station
          ? greatCircleDistanceKm(station.lat, station.lon, item.lat, item.lon)
          : 0;
        const bearingDeg = station
          ? initialBearingDeg(station.lat, station.lon, item.lat, item.lon)
          : 0;
        return {
          ...item,
          x: pt.x,
          y: pt.y,
          segments,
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
      .filter((item) => {
        if (statusFilter === 'confirmed' && item.status !== 'confirmed') return false;
        if (statusFilter === 'worked' && item.status !== 'worked') return false;
        return true;
      })
      .map((item) => ({
        ...item,
        rect: gridToRect(item.grid)
      }))
      .filter((item) => item.rect !== null);
  });

  let selectedGrid = $derived.by(() => {
    if (!filteredGrids.length) return null;
    return filteredGrids.find((g) => g.grid === selectedGridCode) || filteredGrids[0];
  });

  let activeRegion = $derived(
    REGION_VIEWS.find((r) => r.id === regionId) || REGION_VIEWS[0]
  );

  let summaryCounts = $derived.by(() => {
    const paths = mapData?.paths || [];
    const grids = mapData?.grids || [];
    return {
      pathsConfirmed: paths.filter((p) => p.confirmed).length,
      pathsWorked: paths.filter((p) => !p.confirmed).length,
      gridsConfirmed: grids.filter((g) => g.status === 'confirmed').length,
      gridsWorked: grids.filter((g) => g.status === 'worked').length
    };
  });

  function handleMarkerKeydown(event, callback) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      callback();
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
        <div class="tabs map-tabs" role="tablist" aria-label="Map projection mode">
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

          <div class="region-group" role="group" aria-label="Map region focus">
            {#each REGION_VIEWS as region}
              <button
                type="button"
                class="btn btn-sm"
                class:btn-primary={regionId === region.id}
                aria-pressed={regionId === region.id}
                onclick={() => (regionId = region.id)}
              >
                {region.label}
              </button>
            {/each}
          </div>
        </div>
      </div>

      <div class="map-meta-strip">
        {#if station}
          <div class="meta-item">
            <span class="muted">Station QTH</span>
            <span class="callsign">{station.call}</span>
            <span class="grid-ref">{station.grid}</span>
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
                : 'Four-character Maidenhead squares shaded by confirmation state with distinct fill patterns.'}
            </p>
          </div>

          <div class="map-legend" aria-label="Map legend">
            {#if viewMode === 'qso'}
              <span class="legend-item">
                <span class="legend-line legend-confirmed" aria-hidden="true"></span>
                <span>Confirmed path</span>
              </span>
              <span class="legend-item">
                <span class="legend-line legend-worked" aria-hidden="true"></span>
                <span>Worked path</span>
              </span>
              <span class="legend-item">
                <span class="legend-qth" aria-hidden="true"></span>
                <span>Station QTH</span>
              </span>
            {:else}
              <span class="legend-item">
                <span class="legend-swatch swatch-confirmed" aria-hidden="true"></span>
                <span>Confirmed grid</span>
              </span>
              <span class="legend-item">
                <span class="legend-swatch swatch-worked" aria-hidden="true"></span>
                <span>Worked grid (hatched)</span>
              </span>
            {/if}
          </div>
        </div>

        <div class="map-canvas-wrap">
          <svg
            class="world-svg"
            viewBox={activeRegion.viewBox}
            role="img"
            aria-label={viewMode === 'qso'
              ? 'Equirectangular world map showing great-circle QSO paths from station QTH'
              : 'Equirectangular world map showing worked and confirmed Maidenhead grid squares'}
          >
            <defs>
              <pattern
                id="sb-grid-worked-hatch"
                width="6"
                height="6"
                patternUnits="userSpaceOnUse"
                patternTransform="rotate(45)"
              >
                <rect width="6" height="6" fill="var(--status-worked-bg)" />
                <line
                  x1="0"
                  y1="0"
                  x2="0"
                  y2="6"
                  stroke="var(--status-worked)"
                  stroke-width="2"
                />
              </pattern>

              <pattern
                id="sb-grid-confirmed-dots"
                width="5"
                height="5"
                patternUnits="userSpaceOnUse"
              >
                <rect width="5" height="5" fill="var(--status-confirmed)" fill-opacity="0.78" />
                <circle cx="2.5" cy="2.5" r="0.7" fill="var(--accent-contrast)" fill-opacity="0.6" />
              </pattern>
            </defs>

            <!-- Ocean background -->
            <rect x="0" y="0" width={MAP_WIDTH} height={MAP_HEIGHT} class="map-ocean" />

            <!-- Latitude / Longitude graticule -->
            <g class="map-graticule" aria-hidden="true">
              {#each [-150, -120, -90, -60, -30, 0, 30, 60, 90, 120, 150] as lon}
                {@const x = ((lon + 180) / 360) * MAP_WIDTH}
                <line
                  x1={x}
                  y1="0"
                  x2={x}
                  y2={MAP_HEIGHT}
                  class:graticule-axis={lon === 0}
                />
              {/each}
              {#each [-60, -30, 0, 30, 60] as lat}
                {@const y = ((90 - lat) / 180) * MAP_HEIGHT}
                <line
                  x1="0"
                  y1={y}
                  x2={MAP_WIDTH}
                  y2={y}
                  class:graticule-axis={lat === 0}
                />
              {/each}
            </g>

            <!-- Maidenhead field lines in grid mode -->
            {#if viewMode === 'grid'}
              <g class="maidenhead-fields" aria-hidden="true">
                {#each Array.from({ length: 18 }, (_, i) => i) as idx}
                  <line
                    x1={(idx * MAP_WIDTH) / 18}
                    y1="0"
                    x2={(idx * MAP_WIDTH) / 18}
                    y2={MAP_HEIGHT}
                  />
                  <line
                    x1="0"
                    y1={(idx * MAP_HEIGHT) / 18}
                    x2={MAP_WIDTH}
                    y2={(idx * MAP_HEIGHT) / 18}
                  />
                {/each}
              </g>
            {/if}

            <!-- Simplified landmasses -->
            <g class="map-land" aria-hidden="true">
              {#each LANDMASSES as poly}
                <polygon points={polygonPoints(poly)} />
              {/each}
            </g>

            {#if viewMode === 'qso'}
              <!-- Great-circle arcs -->
              <g class="qso-arcs">
                {#each filteredPaths as item, idx (item.call + '|' + item.band + '|' + (item.qso_start || idx))}
                  {@const isSelected = selectedPath?.call === item.call}
                  {#each item.segments as d}
                    <path
                      {d}
                      class="arc-path"
                      class:arc-confirmed={item.confirmed}
                      class:arc-worked={!item.confirmed}
                      class:arc-selected={isSelected}
                    />
                  {/each}
                {/each}
              </g>

              <!-- Worked station markers -->
              <g class="qso-markers">
                {#each filteredPaths as item, idx (item.call + '|' + item.band + '|' + (item.qso_start || idx))}
                  {@const isSelected = selectedPath?.call === item.call}
                  <g
                    class="station-marker"
                    class:marker-selected={isSelected}
                    role="button"
                    tabindex="0"
                    aria-label={`${item.call} in ${item.grid} on ${item.band} ${item.mode}, ${item.confirmed ? 'confirmed' : 'worked'}`}
                    onclick={() => (selectedPathCall = item.call)}
                    onmouseenter={() => (selectedPathCall = item.call)}
                    onkeydown={(e) => handleMarkerKeydown(e, () => (selectedPathCall = item.call))}
                  >
                    <circle
                      cx={item.x}
                      cy={item.y}
                      r={isSelected ? 10 : 7}
                      class="marker-hit"
                    />
                    {#if item.confirmed}
                      <circle
                        cx={item.x}
                        cy={item.y}
                        r={isSelected ? 5.5 : 4.2}
                        class="marker-dot-confirmed"
                      />
                    {:else}
                      <rect
                        x={item.x - (isSelected ? 4.5 : 3.5)}
                        y={item.y - (isSelected ? 4.5 : 3.5)}
                        width={isSelected ? 9 : 7}
                        height={isSelected ? 9 : 7}
                        class="marker-dot-worked"
                      />
                    {/if}
                    <text x={item.x + 7} y={item.y - 6} class="map-label mono">
                      {item.call}
                    </text>
                  </g>
                {/each}
              </g>

              <!-- Station QTH beacon -->
              {#if station && stationPoint}
                <g class="qth-beacon" aria-label={`Home station ${station.call} in ${station.grid}`}>
                  <circle cx={stationPoint.x} cy={stationPoint.y} r="9" class="qth-halo" />
                  <polygon
                    points={`${stationPoint.x},${stationPoint.y - 6} ${stationPoint.x + 6},${stationPoint.y} ${stationPoint.x},${stationPoint.y + 6} ${stationPoint.x - 6},${stationPoint.y}`}
                    class="qth-diamond"
                  />
                  <text x={stationPoint.x + 9} y={stationPoint.y + 4} class="qth-label mono">
                    {station.call}
                  </text>
                </g>
              {/if}
            {:else}
              <!-- Maidenhead grid squares -->
              <g class="grid-squares">
                {#each filteredGrids as item (item.grid)}
                  {@const isSelected = selectedGrid?.grid === item.grid}
                  {@const pad = regionId === 'world' ? 3.5 : 1.5}
                  <g
                    class="grid-cell-node"
                    class:grid-selected={isSelected}
                    role="button"
                    tabindex="0"
                    aria-label={`Grid ${item.grid}: ${item.status}, ${item.qsos} QSOs`}
                    onclick={() => (selectedGridCode = item.grid)}
                    onmouseenter={() => (selectedGridCode = item.grid)}
                    onkeydown={(e) => handleMarkerKeydown(e, () => (selectedGridCode = item.grid))}
                  >
                    <rect
                      x={item.rect.x - pad}
                      y={item.rect.y - pad}
                      width={item.rect.width + pad * 2}
                      height={item.rect.height + pad * 2}
                      rx="1.5"
                      fill={item.status === 'confirmed'
                        ? 'url(#sb-grid-confirmed-dots)'
                        : 'url(#sb-grid-worked-hatch)'}
                      class={item.status === 'confirmed'
                        ? 'grid-rect-confirmed'
                        : 'grid-rect-worked'}
                    />
                    <text
                      x={item.rect.cx}
                      y={item.rect.y - pad - 3}
                      text-anchor="middle"
                      class="grid-label mono"
                    >
                      {item.grid}
                    </text>
                  </g>
                {/each}
              </g>
            {/if}
          </svg>
        </div>

        <div class="card-footer tile-note-footer">
          <p class="tile-note">
            Interactive tile maps use a configurable tile URL in Settings so deployments can point
            at a self-hosted tile server instead of OpenStreetMap's rate-limited public tiles.
          </p>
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
                    <dd class="mono">{selectedPath.grid}</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Band and mode</dt>
                    <dd class="mono">{selectedPath.band} {selectedPath.mode}</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Great-circle distance</dt>
                    <dd class="mono">{selectedPath.distanceKm.toLocaleString()} km</dd>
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
          </section>
        {:else}
          <section class="card">
            <div class="card-header">
              <h2 class="card-title">Grid square detail</h2>
              {#if selectedGrid}
                <StatusBadge
                  variant={selectedGrid.status === 'confirmed' ? 'confirmed' : 'worked'}
                  label={selectedGrid.status === 'confirmed' ? 'Confirmed' : 'Worked'}
                />
              {/if}
            </div>
            <div class="card-body">
              {#if selectedGrid}
                <div class="detail-call mono">{selectedGrid.grid}</div>
                <dl class="detail-list">
                  <div class="detail-row">
                    <dt>Contacts logged</dt>
                    <dd class="mono">{selectedGrid.qsos.toLocaleString()}</dd>
                  </div>
                  <div class="detail-row">
                    <dt>Square center</dt>
                    <dd class="mono">
                      {formatCoord(selectedGrid.rect.latCenter, selectedGrid.rect.lonCenter)}
                    </dd>
                  </div>
                  <div class="detail-row">
                    <dt>Confirmation state</dt>
                    <dd>{selectedGrid.status === 'confirmed' ? 'Confirmed via QSL' : 'Worked, awaiting QSL'}</dd>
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
                      <span class="mono muted">{item.qsos} QSOs</span>
                    </span>
                    <StatusBadge
                      variant={item.status === 'confirmed' ? 'confirmed' : 'worked'}
                      label={item.status === 'confirmed' ? 'Confirmed' : 'Worked'}
                    />
                  </button>
                </li>
              {/each}
            </ul>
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

  .region-group {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--space-1);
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
    width: 18px;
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

  .legend-qth {
    width: 10px;
    height: 10px;
    background-color: var(--text-primary);
    transform: rotate(45deg);
    display: inline-block;
  }

  .legend-swatch {
    width: 14px;
    height: 14px;
    border-radius: 2px;
    display: inline-block;
  }

  .swatch-confirmed {
    background-color: var(--status-confirmed);
    border: 1px solid var(--status-confirmed);
  }

  .swatch-worked {
    background: repeating-linear-gradient(
      45deg,
      var(--status-worked-bg),
      var(--status-worked-bg) 3px,
      var(--status-worked) 3px,
      var(--status-worked) 5px
    );
    border: 1px dashed var(--status-worked);
  }

  .map-canvas-wrap {
    background-color: var(--bg-subtle);
    padding: var(--space-3);
  }

  .world-svg {
    display: block;
    width: 100%;
    height: auto;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background-color: var(--bg-canvas);
  }

  .map-ocean {
    fill: var(--bg-canvas);
  }

  .map-graticule line {
    stroke: var(--border-muted);
    stroke-width: 0.6;
  }

  .map-graticule line.graticule-axis {
    stroke: var(--border-default);
    stroke-width: 1;
  }

  .maidenhead-fields line {
    stroke: var(--border-default);
    stroke-width: 0.45;
    stroke-dasharray: 2 3;
    opacity: 0.7;
  }

  .map-land polygon {
    fill: var(--bg-subtle);
    stroke: var(--border-default);
    stroke-width: 0.8;
    stroke-linejoin: round;
  }

  .arc-path {
    fill: none;
    stroke-linecap: round;
    opacity: 0.75;
    transition: opacity var(--transition-fast), stroke-width var(--transition-fast);
  }

  .arc-confirmed {
    stroke: var(--status-confirmed);
    stroke-width: 1.6;
  }

  .arc-worked {
    stroke: var(--status-worked);
    stroke-width: 1.6;
    stroke-dasharray: 5 4;
  }

  .arc-selected {
    opacity: 1;
    stroke-width: 2.8;
  }

  .station-marker,
  .grid-cell-node {
    cursor: pointer;
  }

  .station-marker:focus-visible,
  .grid-cell-node:focus-visible {
    outline: none;
  }

  .station-marker:focus-visible .marker-dot-confirmed,
  .station-marker:focus-visible .marker-dot-worked,
  .grid-cell-node:focus-visible rect {
    stroke: var(--focus-ring);
    stroke-width: 2.5;
  }

  .marker-hit {
    fill: transparent;
  }

  .marker-dot-confirmed {
    fill: var(--status-confirmed);
    stroke: var(--bg-surface);
    stroke-width: 1.4;
  }

  .marker-dot-worked {
    fill: var(--status-worked);
    stroke: var(--bg-surface);
    stroke-width: 1.4;
  }

  .map-label,
  .grid-label {
    font-size: 9.5px;
    font-weight: 600;
    fill: var(--text-primary);
    paint-order: stroke;
    stroke: var(--bg-canvas);
    stroke-width: 2.5px;
    stroke-linejoin: round;
    pointer-events: none;
  }

  .qth-halo {
    fill: color-mix(in srgb, var(--accent) 18%, transparent);
  }

  .qth-diamond {
    fill: var(--text-primary);
    stroke: var(--bg-surface);
    stroke-width: 1.5;
  }

  .qth-label {
    font-size: 10.5px;
    font-weight: 700;
    fill: var(--text-primary);
    paint-order: stroke;
    stroke: var(--bg-canvas);
    stroke-width: 3px;
  }

  .grid-rect-confirmed {
    stroke: var(--status-confirmed);
    stroke-width: 1.2;
  }

  .grid-rect-worked {
    stroke: var(--status-worked);
    stroke-width: 1.2;
    stroke-dasharray: 3 2;
  }

  .grid-selected rect {
    stroke-width: 2.4;
  }

  .tile-note-footer {
    justify-content: flex-start;
  }

  .tile-note {
    font-size: 0.8125rem;
    color: var(--text-secondary);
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
