<script>
  import L from 'leaflet';
  import 'leaflet/dist/leaflet.css';
  import { formatDistance, formatNumber } from '../format.js';

  let {
    mode = 'qso',
    home = null,
    points = [],
    grids = [],
    tileUrl = 'https://tile.openstreetmap.org/{z}/{x}/{y}.png',
    attribution = '© OpenStreetMap contributors',
    subdomains = '',
    units = 'km',
    height = '460px',
    selectedCall = '',
    selectedGrid = '',
    onSelectPoint = null,
    onSelectGrid = null
  } = $props();

  let containerEl = $state(null);
  let mapInstance = $state(null);
  let tileLayer = null;
  let overlayGroup = null;
  let isDark = $state(
    typeof document !== 'undefined' && document.documentElement.dataset.theme === 'dark'
  );

  function escapeHtml(value) {
    return String(value ?? '')
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;')
      .replaceAll("'", '&#39;');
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

  const WORLD_OFFSETS = [-360, 0, 360];

  function unwrapLonNear(lon, refLon) {
    if (refLon === null || refLon === undefined) return lon;
    let adjusted = lon;
    while (adjusted - refLon > 180) adjusted -= 360;
    while (adjusted - refLon < -180) adjusted += 360;
    return adjusted;
  }

  // Computes a continuous spherical great-circle path starting at (lat1, lon1),
  // unwrapping longitudes smoothly across the +/-180 deg antimeridian.
  function greatCirclePath(lat1, lon1, lat2, lon2, steps = 48) {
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
    const sinO = Math.sin(omega);

    const path = [];
    let prevLon = lon1;
    for (let i = 0; i <= steps; i += 1) {
      const f = i / steps;
      let lat;
      let lon;
      if (omega < 1e-6) {
        lat = lat1;
        lon = lon1;
      } else if (sinO < 1e-6) {
        // Nearly antipodal: interpolate directly to avoid division by zero.
        lat = lat1 + f * (lat2 - lat1);
        lon = lon1 + f * (unwrapLonNear(lon2, lon1) - lon1);
      } else {
        const a = Math.sin((1 - f) * omega) / sinO;
        const b = Math.sin(f * omega) / sinO;
        const x = a * x1 + b * x2;
        const y = a * y1 + b * y2;
        const z = a * z1 + b * z2;
        lat = toDeg(Math.atan2(z, Math.sqrt(x * x + y * y)));
        lon = toDeg(Math.atan2(y, x));
      }

      lon = i === 0 ? lon1 : unwrapLonNear(lon, prevLon);
      prevLon = lon;
      path.push([lat, lon]);
    }

    return path;
  }

  // Decode 4-character Maidenhead grid square to [[south, west], [north, east]] (2 deg lon x 1 deg lat).
  function maidenheadBounds(grid) {
    const clean = String(grid || '').trim().toUpperCase();
    if (!/^[A-R]{2}[0-9]{2}/.test(clean)) {
      return null;
    }
    const fieldLon = clean.charCodeAt(0) - 65;
    const fieldLat = clean.charCodeAt(1) - 65;
    const sqLon = Number(clean[2]);
    const sqLat = Number(clean[3]);

    const west = fieldLon * 20 + sqLon * 2 - 180;
    const south = fieldLat * 10 + sqLat * 1 - 90;
    return [
      [south, west],
      [south + 1, west + 2]
    ];
  }

  function hasCoords(lat, lon) {
    return Number.isFinite(Number(lat)) && Number.isFinite(Number(lon));
  }

  function readCssVar(name, fallback) {
    if (typeof document === 'undefined') return fallback;
    const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    return value || fallback;
  }

  // Watch document theme changes so vector colors match GitHub Primer Light / Dark.
  $effect(() => {
    if (typeof document === 'undefined') return;
    const root = document.documentElement;
    isDark = root.dataset.theme === 'dark';

    const observer = new MutationObserver(() => {
      isDark = root.dataset.theme === 'dark';
    });
    observer.observe(root, { attributes: true, attributeFilter: ['data-theme'] });
    return () => observer.disconnect();
  });

  // Mount and tear down the Leaflet map instance.
  $effect(() => {
    if (!containerEl) return;

    const initialCenter =
      home && hasCoords(home.lat, home.lon) ? [Number(home.lat), Number(home.lon)] : [25, 0];
    const initialZoom = home && hasCoords(home.lat, home.lon) ? 3 : 2;

    const map = L.map(containerEl, {
      center: initialCenter,
      zoom: initialZoom,
      minZoom: 2,
      maxZoom: 18,
      worldCopyJump: true,
      zoomControl: true
    });

    overlayGroup = L.layerGroup().addTo(map);
    mapInstance = map;

    let resizeObserver = null;
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        map.invalidateSize({ pan: false });
      });
      resizeObserver.observe(containerEl);
    }

    return () => {
      if (resizeObserver) {
        resizeObserver.disconnect();
      }
      tileLayer = null;
      overlayGroup = null;
      mapInstance = null;
      map.remove();
    };
  });

  function normalizeSubdomains(raw) {
    if (Array.isArray(raw)) {
      const cleaned = raw.map((item) => String(item || '').trim()).filter(Boolean);
      return cleaned.length > 0 ? cleaned : null;
    }
    const text = String(raw || '').trim();
    if (!text) return null;
    if (text.includes(',')) {
      const cleaned = text.split(',').map((item) => item.trim()).filter(Boolean);
      return cleaned.length > 0 ? cleaned : null;
    }
    return text;
  }

  // Update tile layer whenever tileUrl, attribution, or subdomains changes.
  $effect(() => {
    const map = mapInstance;
    const url = tileUrl || 'https://tile.openstreetmap.org/{z}/{x}/{y}.png';
    const attr = attribution || '© OpenStreetMap contributors';
    const subs = normalizeSubdomains(subdomains);
    if (!map) return;

    if (tileLayer) {
      map.removeLayer(tileLayer);
    }
    const tileOptions = {
      attribution: attr,
      maxZoom: 18,
      noWrap: false
    };
    if (subs) {
      tileOptions.subdomains = subs;
    }
    tileLayer = L.tileLayer(url, tileOptions).addTo(map);
  });

  // Render QSO paths/markers or Maidenhead grid overlays.
  $effect(() => {
    const map = mapInstance;
    const group = overlayGroup;
    const currentMode = mode;
    const currentHome = home;
    const currentPoints = points;
    const currentGrids = grids;
    const activeCall = selectedCall;
    const activeGrid = selectedGrid;
    const distanceUnits = units;
    // Read isDark so this effect re-runs when the active theme switches.
    void isDark;

    if (!map || !group) return;
    group.clearLayers();

    const confirmedColor = readCssVar('--status-confirmed', '');
    const workedColor = readCssVar('--status-worked', '');
    const accentColor = readCssVar('--accent', confirmedColor);
    const homeFill = readCssVar('--text-primary', '');
    const surfaceColor = readCssVar('--bg-surface', '');

    if (currentMode === 'qso') {
      const homeValid = currentHome && hasCoords(currentHome.lat, currentHome.lon);
      const homeLat = homeValid ? Number(currentHome.lat) : null;
      const homeLon = homeValid ? Number(currentHome.lon) : null;

      // Great-circle geodesic paths
      for (const pt of currentPoints || []) {
        if (!hasCoords(pt.lat, pt.lon)) continue;
        const origLat = hasCoords(pt.my_lat, pt.my_lon) && (pt.my_lat !== 0 || pt.my_lon !== 0)
          ? Number(pt.my_lat)
          : homeLat;
        const origLon = hasCoords(pt.my_lat, pt.my_lon) && (pt.my_lat !== 0 || pt.my_lon !== 0)
          ? Number(pt.my_lon)
          : homeLon;

        if (origLat === null || origLon === null) continue;

        const isConfirmed = Boolean(pt.confirmed);
        const isSelected = Boolean(activeCall) && pt.call === activeCall;
        const path = greatCirclePath(origLat, origLon, Number(pt.lat), Number(pt.lon), 48);
        const lineOpts = {
          color: isConfirmed ? confirmedColor : workedColor,
          weight: isSelected ? 3 : 1.8,
          opacity: isSelected ? 0.95 : 0.72,
          dashArray: isConfirmed ? undefined : '6 4',
          interactive: false
        };

        for (const offset of WORLD_OFFSETS) {
          const shifted = offset === 0 ? path : path.map(([lat, lon]) => [lat, lon + offset]);
          L.polyline(shifted, lineOpts).addTo(group);
        }
      }

      // Clickable QSO circle markers (replicated across adjacent world copies)
      for (const pt of currentPoints || []) {
        if (!hasCoords(pt.lat, pt.lon)) continue;
        const isConfirmed = Boolean(pt.confirmed);
        const isSelected = Boolean(activeCall) && pt.call === activeCall;
        const color = isConfirmed ? confirmedColor : workedColor;

        const distKm =
          Number.isFinite(Number(pt.distance_km)) && Number(pt.distance_km) > 0
            ? Math.round(Number(pt.distance_km))
            : homeValid
              ? greatCircleDistanceKm(homeLat, homeLon, Number(pt.lat), Number(pt.lon))
              : 0;

        const markerOpts = {
          radius: isSelected ? 7.5 : 5.5,
          color: surfaceColor,
          weight: isSelected ? 2.5 : 1.75,
          fillColor: color,
          fillOpacity: 0.95
        };

        const statusLabel = isConfirmed ? 'Confirmed' : 'Worked';
        const bandMode = [pt.band, pt.mode].filter(Boolean).join(' ');
        const gridLine = pt.grid
          ? `<div class="sb-popup-row"><span>Grid</span><span class="mono">${escapeHtml(pt.grid)}</span></div>`
          : '';
        const distLine = distKm > 0
          ? `<div class="sb-popup-row"><span>Distance</span><span class="mono">${escapeHtml(formatDistance(distKm, distanceUnits))}</span></div>`
          : '';

        const popupHtml = `<div class="sb-popup">
            <div class="sb-popup-head">
              <strong class="mono">${escapeHtml(pt.call || 'Station')}</strong>
              <span class="sb-popup-status ${isConfirmed ? 'is-confirmed' : 'is-worked'}">${escapeHtml(statusLabel)}</span>
            </div>
            ${bandMode ? `<div class="sb-popup-row"><span>Band and mode</span><span class="mono">${escapeHtml(bandMode)}</span></div>` : ''}
            ${gridLine}
            ${distLine}
          </div>`;

        const ptLat = Number(pt.lat);
        const ptLon = Number(pt.lon);
        for (const offset of WORLD_OFFSETS) {
          const marker = L.circleMarker([ptLat, ptLon + offset], markerOpts);
          marker.bindPopup(popupHtml, { maxWidth: 240 });
          marker.on('click', () => {
            if (typeof onSelectPoint === 'function') {
              onSelectPoint(pt);
            }
          });
          marker.addTo(group);
        }
      }

      // Home station marker (distinct outer ring + center circle)
      if (homeValid) {
        const homeCall = currentHome.callsign || currentHome.call || 'Home QTH';
        const homeGrid = currentHome.grid || '';
        const homePopupHtml = `<div class="sb-popup">
            <div class="sb-popup-head">
              <strong class="mono">${escapeHtml(homeCall)}</strong>
              <span class="sb-popup-status is-home">Station QTH</span>
            </div>
            ${homeGrid ? `<div class="sb-popup-row"><span>Grid</span><span class="mono">${escapeHtml(homeGrid)}</span></div>` : ''}
            <div class="sb-popup-row"><span>Coordinates</span><span class="mono">${homeLat.toFixed(2)}, ${homeLon.toFixed(2)}</span></div>
          </div>`;

        for (const offset of WORLD_OFFSETS) {
          L.circleMarker([homeLat, homeLon + offset], {
            radius: 11,
            color: accentColor,
            weight: 2,
            fillColor: accentColor,
            fillOpacity: 0.16,
            interactive: false
          }).addTo(group);

          const homeMarker = L.circleMarker([homeLat, homeLon + offset], {
            radius: 6,
            color: surfaceColor,
            weight: 2,
            fillColor: homeFill,
            fillOpacity: 1
          });
          homeMarker.bindPopup(homePopupHtml, { maxWidth: 240 });
          homeMarker.addTo(group);
        }
      }
    } else {
      // Maidenhead 4-character grid square overlays
      for (const item of currentGrids || []) {
        const bounds = maidenheadBounds(item.grid);
        if (!bounds) continue;

        const isConfirmed =
          typeof item.confirmed === 'boolean' ? item.confirmed : item.status === 'confirmed';
        const count = Number(item.count ?? item.qsos ?? 0);
        const isSelected = Boolean(activeGrid) && item.grid === activeGrid;
        const color = isConfirmed ? confirmedColor : workedColor;

        const rectOpts = {
          color,
          weight: isSelected ? 2.5 : 1.5,
          dashArray: isConfirmed ? undefined : '4 3',
          fillColor: color,
          fillOpacity: isConfirmed ? 0.36 : 0.28
        };

        const statusLabel = isConfirmed ? 'Confirmed' : 'Worked';
        const qsoWord = count === 1 ? 'QSO' : 'QSOs';
        const tooltipHtml = `<div class="sb-tooltip">
            <strong class="mono">${escapeHtml(item.grid)}</strong>
            <span>${escapeHtml(formatNumber(count, distanceUnits))} ${qsoWord}</span>
            <span>${escapeHtml(statusLabel)}</span>
          </div>`;

        const [[south, west], [north, east]] = bounds;
        for (const offset of WORLD_OFFSETS) {
          const rect = L.rectangle(
            [
              [south, west + offset],
              [north, east + offset]
            ],
            rectOpts
          );
          rect.bindTooltip(tooltipHtml, { sticky: true, direction: 'top', offset: [0, -6] });
          rect.on('click', () => {
            if (typeof onSelectGrid === 'function') {
              onSelectGrid(item);
            }
          });
          rect.addTo(group);
        }
      }
    }
  });

  export function fitView() {
    const map = mapInstance;
    if (!map) return;

    const coords = [];
    const hasHome = home && hasCoords(home.lat, home.lon);
    const refLon = hasHome ? Number(home.lon) : null;
    if (hasHome) {
      coords.push([Number(home.lat), refLon]);
    }

    if (mode === 'qso') {
      for (const pt of points || []) {
        if (hasCoords(pt.lat, pt.lon)) {
          coords.push([Number(pt.lat), unwrapLonNear(Number(pt.lon), refLon)]);
        }
      }
    } else {
      for (const item of grids || []) {
        const bounds = maidenheadBounds(item.grid);
        if (bounds) {
          const [[south, west], [north, east]] = bounds;
          const shift = unwrapLonNear(west + 1, refLon) - (west + 1);
          coords.push([south, west + shift], [north, east + shift]);
        }
      }
    }

    if (coords.length > 1) {
      map.fitBounds(L.latLngBounds(coords), { padding: [36, 36], maxZoom: 7 });
    } else if (coords.length === 1) {
      map.setView(coords[0], 4);
    } else {
      map.setView([25, 0], 2);
    }
  }
</script>

<div
  class="leaflet-host relative w-full min-h-[240px] isolate z-[1] bg-subtle rounded-md overflow-hidden border border-border"
  style={`height: ${height}`}
  role="region"
  aria-label={mode === 'qso' ? 'Interactive QSO map' : 'Interactive Maidenhead grid map'}
>
  <div class="w-full h-full" bind:this={containerEl}></div>
</div>

<style>
  /* Dark-mode OSM tile filter tuned for GitHub Primer Dark legibility */
  :global([data-theme="dark"]) .leaflet-host :global(.leaflet-tile-pane) {
    filter: invert(100%) hue-rotate(180deg) brightness(92%) contrast(88%);
  }

  .leaflet-host :global(.leaflet-container) {
    background-color: var(--bg-canvas);
    font-family: var(--font-sans);
    color: var(--text-primary);
  }

  .leaflet-host :global(.leaflet-bar) {
    border: 1px solid var(--border-default);
    box-shadow: var(--shadow-sm);
    border-radius: var(--radius-md);
    overflow: hidden;
  }

  .leaflet-host :global(.leaflet-bar a) {
    background-color: var(--bg-surface);
    color: var(--text-primary);
    border-bottom-color: var(--border-muted);
    text-decoration: none;
  }

  .leaflet-host :global(.leaflet-bar a:hover) {
    background-color: var(--bg-subtle);
    color: var(--text-primary);
  }

  .leaflet-host :global(.leaflet-control-attribution) {
    background-color: color-mix(in srgb, var(--bg-surface) 88%, transparent);
    color: var(--text-secondary);
    font-size: 0.75rem;
    padding: 0.125rem 0.5rem;
  }

  .leaflet-host :global(.leaflet-control-attribution a) {
    color: var(--accent);
  }

  .leaflet-host :global(.leaflet-popup-content-wrapper),
  .leaflet-host :global(.leaflet-popup-tip) {
    background-color: var(--bg-surface);
    color: var(--text-primary);
    border: 1px solid var(--border-default);
    box-shadow: var(--shadow-md);
  }

  .leaflet-host :global(.leaflet-popup-content-wrapper) {
    border-radius: var(--radius-md);
  }

  .leaflet-host :global(.leaflet-popup-content) {
    margin: 0.625rem 0.75rem;
    font-family: var(--font-sans);
    font-size: 0.8125rem;
    line-height: 1.45;
  }

  .leaflet-host :global(.leaflet-popup-close-button) {
    color: var(--text-secondary);
  }

  .leaflet-host :global(.leaflet-popup-close-button:hover) {
    color: var(--text-primary);
  }

  .leaflet-host :global(.leaflet-tooltip) {
    background-color: var(--bg-surface);
    color: var(--text-primary);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    box-shadow: var(--shadow-sm);
    padding: 0.375rem 0.5rem;
    font-family: var(--font-sans);
    font-size: 0.8125rem;
  }

  .leaflet-host :global(.sb-popup) {
    display: flex;
    flex-direction: column;
    gap: 0.3125rem;
    min-width: 170px;
  }

  .leaflet-host :global(.sb-popup-head) {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    padding-bottom: 0.25rem;
    border-bottom: 1px solid var(--border-muted);
    font-size: 0.875rem;
  }

  .leaflet-host :global(.sb-popup-status) {
    font-size: 0.75rem;
    font-weight: 600;
    padding: 0.0625rem 0.375rem;
    border-radius: var(--radius-sm);
  }

  .leaflet-host :global(.sb-popup-status.is-confirmed) {
    color: var(--status-confirmed);
    background-color: var(--status-confirmed-bg);
  }

  .leaflet-host :global(.sb-popup-status.is-worked) {
    color: var(--status-worked);
    background-color: var(--status-worked-bg);
  }

  .leaflet-host :global(.sb-popup-status.is-home) {
    color: var(--text-primary);
    background-color: var(--bg-subtle);
  }

  .leaflet-host :global(.sb-popup-row) {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.75rem;
    color: var(--text-secondary);
  }

  .leaflet-host :global(.sb-popup-row .mono) {
    color: var(--text-primary);
    font-weight: 500;
  }

  .leaflet-host :global(.sb-tooltip) {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }
</style>
