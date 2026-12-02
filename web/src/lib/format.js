const KM_TO_MI = 0.621371;

const SUPPORTED_DATE_FORMATS = new Set([
  'YYYY-MM-DD',
  'DD/MM/YYYY',
  'MM/DD/YYYY',
  'DD.MM.YYYY',
  'DD MMM YYYY'
]);

const DATE_ONLY_RE = /^\d{4}-\d{2}-\d{2}$/;

/**
 * Validates an IANA timezone identifier, falling back to UTC if invalid.
 * @param {string | undefined | null} tz
 * @returns {string}
 */
export function resolveTimezone(tz) {
  const candidate = typeof tz === 'string' ? tz.trim() : '';
  if (!candidate || candidate.toUpperCase() === 'UTC' || candidate.toUpperCase() === 'GMT') {
    return 'UTC';
  }
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: candidate });
    return candidate;
  } catch {
    return 'UTC';
  }
}

/**
 * Resolves effective display preferences from user profile, user preferences, and instance defaults.
 * @param {object | null | undefined} user
 * @param {object | null | undefined} preferences
 * @param {object | null | undefined} appDefaults
 */
export function resolveDisplayPrefs(user, preferences, appDefaults) {
  const rawUnits = String(preferences?.units || appDefaults?.default_units || 'km')
    .trim()
    .toLowerCase();
  const units = rawUnits === 'mi' ? 'mi' : 'km';

  const rawDateFormat = String(
    preferences?.date_format || appDefaults?.default_date_format || 'YYYY-MM-DD'
  ).trim();
  const dateFormat = SUPPORTED_DATE_FORMATS.has(rawDateFormat) ? rawDateFormat : 'YYYY-MM-DD';

  const timezone = resolveTimezone(user?.timezone);

  let showDashboardMap = true;
  if (typeof preferences?.show_dashboard_map === 'boolean') {
    showDashboardMap = preferences.show_dashboard_map;
  } else if (typeof appDefaults?.show_dashboard_map === 'boolean') {
    showDashboardMap = appDefaults.show_dashboard_map;
  }

  return {
    units,
    dateFormat,
    timezone,
    showDashboardMap
  };
}

/**
 * Returns the Intl number locale corresponding to the user's unit system:
 * Imperial ('mi') -> 'en-US' (comma thousands, dot decimal),
 * Metric ('km') -> 'de-DE' (dot thousands, comma decimal).
 * @param {'km' | 'mi' | string | null | undefined} units
 * @returns {string}
 */
export function numberLocaleForUnits(units = 'km') {
  return String(units || '').trim().toLowerCase() === 'mi' ? 'en-US' : 'de-DE';
}

/**
 * Formats a numeric quantity, total, or count using the user's unit-system preference.
 * @param {number | string | null | undefined} value
 * @param {'km' | 'mi' | string | null | undefined} [units='km']
 * @param {Intl.NumberFormatOptions} [options]
 * @returns {string}
 */
export function formatNumber(value, units = 'km', options = undefined) {
  if (value === null || value === undefined || value === '') return '0';
  const num = Number(value);
  if (!Number.isFinite(num)) return String(value);
  return new Intl.NumberFormat(numberLocaleForUnits(units), options).format(num);
}

/**
 * Formats standalone integer quantities (>= 1000) embedded in human-readable
 * status or result messages (e.g. "synced 238506 LoTW user activity records" ->
 * "synced 238,506 LoTW user activity records"), skipping ISO dates, years,
 * identifiers, and decimals.
 * @param {string | null | undefined} text
 * @param {'km' | 'mi' | string | null | undefined} [units='km']
 * @returns {string}
 */
export function formatNumbersInText(text, units = 'km') {
  if (text === null || text === undefined) return '';
  const raw = String(text);
  if (!raw) return '';
  return raw.replace(/(?<![A-Za-z0-9._:/-])(\d{4,})(?![A-Za-z0-9._:/-])/g, (match) => {
    const n = Number(match);
    if (!Number.isSafeInteger(n)) return match;
    if (match.length === 4 && n >= 1900 && n <= 2099) return match;
    return formatNumber(n, units);
  });
}

/**
 * Formats a distance given in kilometers into km or mi.
 * @param {number | string | null | undefined} km
 * @param {'km' | 'mi'} [units='km']
 * @returns {string}
 */
export function formatDistance(km, units = 'km') {
  if (km === null || km === undefined || km === '') return '--';
  const num = Number(km);
  if (!Number.isFinite(num)) return '--';
  if (units === 'mi') {
    const miles = Math.round(num * KM_TO_MI);
    return `${formatNumber(miles, units)} mi`;
  }
  return `${formatNumber(Math.round(num), units)} km`;
}

function parseDateValue(isoOrDate) {
  if (isoOrDate instanceof Date) {
    return { date: isoOrDate, dateOnly: false };
  }
  if (typeof isoOrDate !== 'string' && typeof isoOrDate !== 'number') {
    return { date: null, dateOnly: false };
  }
  const raw = String(isoOrDate).trim();
  if (!raw) {
    return { date: null, dateOnly: false };
  }
  if (DATE_ONLY_RE.test(raw)) {
    return { date: new Date(`${raw}T00:00:00Z`), dateOnly: true };
  }
  return { date: new Date(raw), dateOnly: false };
}

function extractParts(date, timeZone, includeTime, includeSeconds) {
  const options = {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit'
  };
  if (includeTime) {
    options.hour = '2-digit';
    options.minute = '2-digit';
    options.hourCycle = 'h23';
    if (includeSeconds) {
      options.second = '2-digit';
    }
    if (timeZone !== 'UTC') {
      options.timeZoneName = 'short';
    }
  }
  const parts = new Intl.DateTimeFormat('en-US', options).formatToParts(date);
  const map = {};
  for (const part of parts) {
    if (part.type !== 'literal') {
      map[part.type] = part.value;
    }
  }
  const monthShortParts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    month: 'short'
  }).formatToParts(date);
  const monthShort = monthShortParts.find((p) => p.type === 'month')?.value || map.month;
  return { ...map, monthShort };
}

function formatDateFromParts(parts, dateFormat) {
  const { year, month, day, monthShort } = parts;
  switch (dateFormat) {
    case 'DD/MM/YYYY':
      return `${day}/${month}/${year}`;
    case 'MM/DD/YYYY':
      return `${month}/${day}/${year}`;
    case 'DD.MM.YYYY':
      return `${day}.${month}.${year}`;
    case 'DD MMM YYYY':
      return `${day} ${monthShort} ${year}`;
    case 'YYYY-MM-DD':
    default:
      return `${year}-${month}-${day}`;
  }
}

/**
 * Formats a date or ISO timestamp according to display preferences.
 * @param {string | number | Date | null | undefined} isoOrDate
 * @param {{ dateFormat?: string, timezone?: string }} [prefs]
 * @returns {string}
 */
export function formatDate(isoOrDate, prefs = {}) {
  const { date, dateOnly } = parseDateValue(isoOrDate);
  if (!date || Number.isNaN(date.getTime())) {
    return isoOrDate ? String(isoOrDate) : '--';
  }
  const dateFormat = SUPPORTED_DATE_FORMATS.has(prefs?.dateFormat) ? prefs.dateFormat : 'YYYY-MM-DD';
  const timeZone = dateOnly ? 'UTC' : resolveTimezone(prefs?.timezone);
  const parts = extractParts(date, timeZone, false, false);
  return formatDateFromParts(parts, dateFormat);
}

/**
 * Formats an ISO timestamp with date, 24h time, and timezone suffix.
 * @param {string | number | Date | null | undefined} isoOrDate
 * @param {{ dateFormat?: string, timezone?: string, includeSeconds?: boolean }} [prefs]
 * @returns {string}
 */
export function formatDateTime(isoOrDate, prefs = {}) {
  const { date, dateOnly } = parseDateValue(isoOrDate);
  if (!date || Number.isNaN(date.getTime())) {
    return isoOrDate ? String(isoOrDate) : '--';
  }
  const dateFormat = SUPPORTED_DATE_FORMATS.has(prefs?.dateFormat) ? prefs.dateFormat : 'YYYY-MM-DD';
  if (dateOnly) {
    const parts = extractParts(date, 'UTC', false, false);
    return formatDateFromParts(parts, dateFormat);
  }
  const timeZone = resolveTimezone(prefs?.timezone);
  const includeSeconds = Boolean(prefs?.includeSeconds);
  const parts = extractParts(date, timeZone, true, includeSeconds);
  const datePart = formatDateFromParts(parts, dateFormat);
  const hh = parts.hour === '24' ? '00' : parts.hour;
  const timePart = includeSeconds ? `${hh}:${parts.minute}:${parts.second}` : `${hh}:${parts.minute}`;
  const tzSuffix = timeZone === 'UTC' ? 'Z' : parts.timeZoneName ? ` ${parts.timeZoneName}` : '';
  return `${datePart} ${timePart}${tzSuffix}`;
}
