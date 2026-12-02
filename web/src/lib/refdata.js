import { api } from './api.js';

let dxccCache = null;
let dxccPromise = null;

/**
 * Loads active DXCC entities from /api/refdata/dxcc, sharing a single
 * in-flight request and caching the resulting array for the session.
 *
 * @returns {Promise<Array<{ adif: number, name: string, prefix: string }>>}
 */
export async function loadDxccEntities() {
  if (dxccCache !== null) {
    return dxccCache;
  }
  if (!dxccPromise) {
    dxccPromise = api
      .get('/refdata/dxcc')
      .then((data) => {
        const items = Array.isArray(data?.items)
          ? data.items
          : Array.isArray(data)
            ? data
            : [];
        if (items.length > 0) {
          dxccCache = items;
        }
        return items;
      })
      .catch(() => [])
      .finally(() => {
        dxccPromise = null;
      });
  }
  return dxccPromise;
}

/**
 * Looks up award references (POTA, SOTA, IOTA, WWFF, DOK, RDA) by prefix.
 *
 * @param {string} program
 * @param {string} q
 * @param {{ signal?: AbortSignal }} [options]
 * @returns {Promise<Array<{ code: string, name: string, country: string, grid: string }>>}
 */
export async function lookupAwardRefs(program, q, options = {}) {
  const prog = String(program ?? '').trim().toLowerCase();
  const query = String(q ?? '').trim();
  if (!prog || query.length < 1) {
    return [];
  }
  try {
    const data = await api.get('/refdata/awards', {
      query: { program: prog, q: query },
      signal: options.signal
    });
    return Array.isArray(data?.items) ? data.items : Array.isArray(data) ? data : [];
  } catch {
    return [];
  }
}

/**
 * Resolves a Maidenhead grid locator (4+ chars) to coordinates, zones, and
 * administrative location metadata.
 *
 * @param {string} grid
 * @param {{ signal?: AbortSignal }} [options]
 * @returns {Promise<{ grid: string, lat: number, lon: number, cq_zone: number, itu_zone: number, dxcc: number, state: string, county: string, country_code: string, source: string } | null>}
 */
export async function lookupGrid(grid, options = {}) {
  const trimmed = String(grid ?? '').trim().toUpperCase();
  if (trimmed.length < 4) {
    return null;
  }
  try {
    const data = await api.get('/refdata/grid-lookup', {
      query: { grid: trimmed },
      signal: options.signal
    });
    return data && typeof data === 'object' ? data : null;
  } catch {
    return null;
  }
}
