// Mode-to-signal-report defaults following Wavelog's setRst() table.
const DB_MODES = new Set([
  'JT65',
  'JT65B',
  'JT6C',
  'JTMS',
  'ISCAT',
  'MSK144',
  'JTMSK',
  'QRA64',
  'FT8',
  'FT4',
  'JS8',
  'JT9',
  'JT9-1',
  'ROS'
]);

const METEOR_SCATTER_MODES = new Set(['FSK441', 'JT6M']);
const DIGITAL_599_MODES = new Set(['RTTY', 'PSK31', 'PSK63']);
const IMAGE_595_MODES = new Set(['SSTV', 'ATV']);

/**
 * Returns the default RST/signal report for a given ADIF mode, optional submode,
 * and optional propagation mode.
 */
export function defaultRst(mode, submode = '', propMode = '') {
  const normalizedSub = String(submode || '').trim().toUpperCase();
  const normalizedMode = String(mode || '').trim().toUpperCase();
  const normalizedProp = String(propMode || '').trim().toUpperCase();
  const active = normalizedSub || normalizedMode;

  if (DB_MODES.has(active) || DB_MODES.has(normalizedMode)) {
    return '-05';
  }
  if (METEOR_SCATTER_MODES.has(active) || METEOR_SCATTER_MODES.has(normalizedMode)) {
    return '26';
  }
  if (normalizedMode === 'CW' || active === 'CW') {
    return normalizedProp === 'AUR' ? '59A' : '599';
  }
  if (DIGITAL_599_MODES.has(active) || DIGITAL_599_MODES.has(normalizedMode)) {
    return '599';
  }
  if (IMAGE_595_MODES.has(active) || IMAGE_595_MODES.has(normalizedMode)) {
    return '595';
  }
  return '59';
}

/**
 * Formats an integer frequency in Hz as an exact MHz decimal string without
 * floating-point arithmetic.
 *
 * Examples:
 *   formatHzToMHz(14074000) -> "14.074"
 *   formatHzToMHz(14250500, { minDecimals: 3 }) -> "14.2505"
 *   formatHzToMHz(7000000, { minDecimals: 3 }) -> "7.000"
 */
export function formatHzToMHz(hz, { minDecimals = 3, trimTrailingZeros = true } = {}) {
  if (hz === null || hz === undefined || hz === '') {
    return '';
  }

  let value;
  try {
    value = typeof hz === 'bigint' ? hz : BigInt(String(hz).trim());
  } catch {
    return '';
  }

  const negative = value < 0n;
  const abs = negative ? -value : value;
  const whole = abs / 1000000n;
  const frac = (abs % 1000000n).toString().padStart(6, '0');

  let fractional = frac;
  if (trimTrailingZeros) {
    fractional = fractional.replace(/0+$/, '');
  }
  if (fractional.length < minDecimals) {
    fractional = fractional.padEnd(minDecimals, '0');
  }

  const sign = negative ? '-' : '';
  return fractional.length > 0 ? `${sign}${whole.toString()}.${fractional}` : `${sign}${whole.toString()}`;
}

/**
 * Parses a MHz decimal string into an exact integer Hz number (or null if invalid),
 * using string arithmetic so decimal frequencies never drift through floats.
 *
 * Examples:
 *   parseMHzToHz("14.074") -> 14074000
 *   parseMHzToHz("144.200125") -> 144200125
 */
export function parseMHzToHz(mhzString) {
  if (mhzString === null || mhzString === undefined) {
    return null;
  }
  const raw = String(mhzString).trim();
  if (!raw) {
    return null;
  }
  const match = /^(\d+)(?:\.(\d+))?$/.exec(raw);
  if (!match) {
    return null;
  }

  const wholePart = BigInt(match[1]);
  const fracRaw = match[2] || '';
  if (fracRaw.length > 6) {
    // Reject sub-Hz precision rather than silently rounding.
    const extra = fracRaw.slice(6);
    if (/[1-9]/.test(extra)) {
      return null;
    }
  }
  const fracPart = BigInt(fracRaw.slice(0, 6).padEnd(6, '0'));
  const total = wholePart * 1000000n + fracPart;
  if (total > BigInt(Number.MAX_SAFE_INTEGER)) {
    return null;
  }
  return Number(total);
}
