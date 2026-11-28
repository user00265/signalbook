// Maidenhead grid square and great-circle geodesic helpers.

const EARTH_RADIUS_KM = 6371;

function toRad(deg) {
  return (deg * Math.PI) / 180;
}

function toDeg(rad) {
  return (rad * 180) / Math.PI;
}

/**
 * Converts a 4-, 6-, or 8-character Maidenhead locator to the center { lat, lon }
 * in decimal degrees, or null if invalid.
 */
export function gridToLatLon(rawGrid) {
  const g = String(rawGrid || '').trim().toUpperCase();
  if (!/^[A-R]{2}\d{2}([A-X]{2}(\d{2})?)?$/.test(g)) {
    return null;
  }

  let lon = (g.charCodeAt(0) - 65) * 20 - 180;
  let lat = (g.charCodeAt(1) - 65) * 10 - 90;

  lon += Number(g[2]) * 2;
  lat += Number(g[3]) * 1;

  if (g.length === 4) {
    return { lat: lat + 0.5, lon: lon + 1.0 };
  }

  lon += (g.charCodeAt(4) - 65) * (2 / 24);
  lat += (g.charCodeAt(5) - 65) * (1 / 24);

  if (g.length === 6) {
    return { lat: lat + 1 / 48, lon: lon + 1 / 24 };
  }

  lon += Number(g[6]) * (2 / 240);
  lat += Number(g[7]) * (1 / 240);

  return { lat: lat + 1 / 480, lon: lon + 1 / 240 };
}

/**
 * Great-circle distance in whole kilometers using the haversine formula.
 */
export function haversineKm(lat1, lon1, lat2, lon2) {
  const dLat = toRad(lat2 - lat1);
  const dLon = toRad(lon2 - lon1);
  const a =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(toRad(lat1)) * Math.cos(toRad(lat2)) * Math.sin(dLon / 2) ** 2;
  return Math.round(2 * EARTH_RADIUS_KM * Math.asin(Math.min(1, Math.sqrt(a))));
}

/**
 * Initial forward azimuth bearing in whole degrees (0..359).
 */
export function initialBearingDeg(lat1, lon1, lat2, lon2) {
  const p1 = toRad(lat1);
  const p2 = toRad(lat2);
  const dLon = toRad(lon2 - lon1);
  const y = Math.sin(dLon) * Math.cos(p2);
  const x =
    Math.cos(p1) * Math.sin(p2) -
    Math.sin(p1) * Math.cos(p2) * Math.cos(dLon);
  return (Math.round(toDeg(Math.atan2(y, x))) + 360) % 360;
}

/**
 * Computes distance and short/long-path bearings between two Maidenhead grids.
 * Returns null if either grid is invalid.
 */
export function gridPathInfo(fromGrid, toGrid) {
  const origin = gridToLatLon(fromGrid);
  const target = gridToLatLon(toGrid);
  if (!origin || !target) return null;

  const distanceKm = haversineKm(origin.lat, origin.lon, target.lat, target.lon);
  const shortPathDeg = initialBearingDeg(origin.lat, origin.lon, target.lat, target.lon);
  const longPathDeg = (shortPathDeg + 180) % 360;

  return {
    origin,
    target,
    distanceKm,
    shortPathDeg,
    longPathDeg
  };
}
