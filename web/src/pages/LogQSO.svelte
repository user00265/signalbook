<script>
  import { api, ApiError } from '../lib/api.js';
  import { defaultRst, formatHzToMHz, parseMHzToHz } from '../lib/rst.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  const BANDS = [
    { name: '160m', defaultMHz: '1.840', minHz: 1800000, maxHz: 2000000 },
    { name: '80m', defaultMHz: '3.573', minHz: 3500000, maxHz: 4000000 },
    { name: '60m', defaultMHz: '5.357', minHz: 5060000, maxHz: 5450000 },
    { name: '40m', defaultMHz: '7.074', minHz: 7000000, maxHz: 7300000 },
    { name: '30m', defaultMHz: '10.136', minHz: 10100000, maxHz: 10150000 },
    { name: '20m', defaultMHz: '14.074', minHz: 14000000, maxHz: 14350000 },
    { name: '17m', defaultMHz: '18.100', minHz: 18068000, maxHz: 18168000 },
    { name: '15m', defaultMHz: '21.074', minHz: 21000000, maxHz: 21450000 },
    { name: '12m', defaultMHz: '24.915', minHz: 24890000, maxHz: 24990000 },
    { name: '10m', defaultMHz: '28.074', minHz: 28000000, maxHz: 29700000 },
    { name: '6m', defaultMHz: '50.313', minHz: 50000000, maxHz: 54000000 },
    { name: '2m', defaultMHz: '146.520', minHz: 144000000, maxHz: 148000000 },
    { name: '70cm', defaultMHz: '435.250', minHz: 420000000, maxHz: 450000000 },
    { name: '23cm', defaultMHz: '1296.100', minHz: 1240000000, maxHz: 1300000000 },
    { name: '13cm', defaultMHz: '2400.150', minHz: 2300000000, maxHz: 2450000000 }
  ];

  const MODES = [
    { mode: 'SSB', submodes: ['USB', 'LSB'] },
    { mode: 'CW', submodes: [] },
    { mode: 'FT8', submodes: [] },
    { mode: 'MFSK', submodes: ['FT4', 'JS8'] },
    { mode: 'FM', submodes: [] },
    { mode: 'AM', submodes: [] },
    { mode: 'RTTY', submodes: [] },
    { mode: 'PSK31', submodes: [] },
    { mode: 'PSK63', submodes: [] },
    { mode: 'MSK144', submodes: [] },
    { mode: 'JT65', submodes: ['JT65B', 'JT6C'] },
    { mode: 'JT9', submodes: ['JT9-1'] },
    { mode: 'FSK441', submodes: [] },
    { mode: 'SSTV', submodes: [] },
    { mode: 'ATV', submodes: [] }
  ];

  const PROP_MODES = [
    { value: '', label: 'None (standard)' },
    { value: 'F2', label: 'F2 reflection' },
    { value: 'ES', label: 'Sporadic E' },
    { value: 'TEP', label: 'Trans-equatorial' },
    { value: 'AUR', label: 'Aurora' },
    { value: 'MS', label: 'Meteor scatter' },
    { value: 'SAT', label: 'Satellite' },
    { value: 'EME', label: 'Earth-Moon-Earth' },
    { value: 'TRO', label: 'Tropospheric ducting' },
    { value: 'RPT', label: 'Terrestrial repeater' }
  ];

  const SATELLITES = ['AO-91', 'SO-50', 'RS-44', 'ISS', 'QO-100', 'IO-117', 'TEVEL-1'];
  const SAT_MODES = ['FM', 'Linear', 'V/U', 'U/V', 'NB', 'CW/SSB'];

  // Demo callbook reference table so callsign entry gives immediate realistic feedback.
  const DEMO_CALLBOOK = {
    VK2BKM: {
      name: 'Liam Reid',
      country: 'Australia',
      country_code: 'au',
      dxcc: 150,
      cq_zone: 30,
      itu_zone: 59,
      grid: 'QF56',
      lotw_last_upload: '2026-11-28',
      eqsl_last_upload: '2026-11-26'
    },
    DL1ABC: {
      name: 'Lukas Weber',
      country: 'Fed. Rep. of Germany',
      country_code: 'de',
      dxcc: 230,
      cq_zone: 14,
      itu_zone: 28,
      grid: 'JO62',
      lotw_last_upload: '2026-11-27',
      eqsl_last_upload: '2026-10-12'
    },
    G3PQA: {
      name: 'Claire Davies',
      country: 'England',
      country_code: 'gb',
      dxcc: 223,
      cq_zone: 14,
      itu_zone: 27,
      grid: 'IO91',
      lotw_last_upload: '2026-11-25',
      eqsl_last_upload: '2026-11-20'
    },
    JA1YVT: {
      name: 'Kenji Sato',
      country: 'Japan',
      country_code: 'jp',
      dxcc: 339,
      cq_zone: 25,
      itu_zone: 45,
      grid: 'PM95',
      lotw_last_upload: '2026-11-28',
      eqsl_last_upload: '2026-11-27'
    },
    K1JT: {
      name: 'Joe Taylor',
      country: 'United States',
      country_code: 'us',
      dxcc: 291,
      cq_zone: 5,
      itu_zone: 8,
      state: 'NJ',
      grid: 'FN20',
      lotw_last_upload: '2026-11-26',
      eqsl_last_upload: ''
    },
    VE3VIG: {
      name: 'Nora Patel',
      country: 'Canada',
      country_code: 'ca',
      dxcc: 1,
      cq_zone: 4,
      itu_zone: 4,
      state: 'ON',
      grid: 'FN03',
      lotw_last_upload: '2026-11-25',
      eqsl_last_upload: '2026-11-24'
    },
    KP4JRS: {
      name: 'Mateo Rivera',
      country: 'Puerto Rico',
      country_code: 'pr',
      dxcc: 202,
      cq_zone: 8,
      itu_zone: 11,
      state: 'PR',
      iota: 'NA-099',
      grid: 'FK68',
      lotw_last_upload: '2026-11-27',
      eqsl_last_upload: '2026-11-22'
    }
  };

  function utcParts(date = new Date()) {
    const iso = date.toISOString();
    return {
      date: iso.slice(0, 10),
      time: iso.slice(11, 19)
    };
  }

  function bandFromHz(hz) {
    if (!hz) return '';
    const match = BANDS.find((b) => hz >= b.minHz && hz <= b.maxHz);
    return match ? match.name : '';
  }

  function lookupDemoCallbook(rawCall) {
    const clean = String(rawCall || '').trim().toUpperCase();
    if (clean.length < 3) return null;
    if (DEMO_CALLBOOK[clean]) {
      return { ...DEMO_CALLBOOK[clean], source: 'Demo callbook' };
    }
    const base = clean.split('/').find((seg) => /\d/.test(seg) && seg.length >= 3) || clean;
    if (DEMO_CALLBOOK[base]) {
      return { ...DEMO_CALLBOOK[base], source: 'Demo callbook' };
    }
    if (/^(K|N|W|A[A-L])\d/.test(base)) {
      return {
        name: 'Unlisted US station',
        country: 'United States',
        country_code: 'us',
        dxcc: 291,
        cq_zone: 4,
        itu_zone: 7,
        grid: '',
        lotw_last_upload: '2026-11-18',
        eqsl_last_upload: '2026-08-05',
        source: 'Prefix estimate'
      };
    }
    if (/^(VE|VA|VO|VY)\d/.test(base)) {
      return {
        name: 'Unlisted Canadian station',
        country: 'Canada',
        country_code: 'ca',
        dxcc: 1,
        cq_zone: 4,
        itu_zone: 4,
        grid: '',
        lotw_last_upload: '2026-11-10',
        eqsl_last_upload: '',
        source: 'Prefix estimate'
      };
    }
    if (/^(DL|DA|DB|DC|DD|DF|DG|DH|DJ|DK|DM|DO)\d/.test(base)) {
      return {
        name: 'Unlisted German station',
        country: 'Fed. Rep. of Germany',
        country_code: 'de',
        dxcc: 230,
        cq_zone: 14,
        itu_zone: 28,
        grid: '',
        lotw_last_upload: '2026-11-01',
        eqsl_last_upload: '2026-10-15',
        source: 'Prefix estimate'
      };
    }
    return {
      name: 'No callbook record',
      country: 'Prefix pending lookup',
      country_code: '',
      dxcc: 0,
      cq_zone: 0,
      itu_zone: 0,
      grid: '',
      lotw_last_upload: '',
      eqsl_last_upload: '',
      source: 'Offline'
    };
  }

  let {
    activeLogbook = null,
    stationLocations = [],
    operatorCallsign = ''
  } = $props();

  const initialUtc = utcParts();

  let liveUtc = $state(true);
  let qsoDate = $state(initialUtc.date);
  let qsoTime = $state(initialUtc.time);

  let call = $state('');
  let band = $state('20m');
  let freqMHz = $state('14.074');
  let mode = $state('FT8');
  let submode = $state('');
  let propMode = $state('');
  let satName = $state('');
  let satMode = $state('FM');
  let rstSent = $state(defaultRst('FT8', '', ''));
  let rstRcvd = $state(defaultRst('FT8', '', ''));

  let stationLocationId = $state('');
  let operatorName = $state('');
  let qth = $state('');
  let grid = $state('');
  let country = $state('');
  let dxcc = $state('');
  let stateCode = $state('');
  let iota = $state('');
  let sotaRef = $state('');
  let potaRef = $state('');
  let wwffRef = $state('');
  let comment = $state('');
  let notes = $state('');

  let fieldErrors = $state({});
  let submitting = $state(false);
  let submitError = $state('');
  let submitSuccess = $state('');
  let sessionLogged = $state([]);
  let liveActivity = $state(null);

  // Live callbook lookup state
  let autoLookup = $state(false);
  let callbookLoading = $state(false);
  let callbookError = $state('');
  let liveCallbook = $state(null);

  let availableSubmodes = $derived.by(() => {
    const entry = MODES.find((m) => m.mode === mode);
    return entry ? entry.submodes : [];
  });

  let selectedLocation = $derived.by(() => {
    if (!Array.isArray(stationLocations) || stationLocations.length === 0) return null;
    return (
      stationLocations.find((loc) => String(loc.id) === String(stationLocationId)) ||
      stationLocations.find((loc) => String(loc.id) === String(activeLogbook?.default_location_id)) ||
      stationLocations.find((loc) => String(loc.logbook_id) === String(activeLogbook?.id)) ||
      stationLocations[0]
    );
  });

  let effectiveStationCallsign = $derived(
    selectedLocation?.station_callsign ||
      activeLogbook?.callsign ||
      activeLogbook?.station_callsign ||
      operatorCallsign ||
      'N0CALL'
  );

  let selectedLocationGrid = $derived(
    selectedLocation?.gridsquare || selectedLocation?.my_gridsquare || ''
  );

  let selectedLocationPota = $derived(
    selectedLocation?.pota_ref || selectedLocation?.my_pota_ref || ''
  );

  let selectedLocationIota = $derived(
    selectedLocation?.iota || selectedLocation?.my_iota || ''
  );

  let selectedLocationSota = $derived(
    selectedLocation?.sota_ref || selectedLocation?.my_sota_ref || ''
  );

  let selectedLocationWwff = $derived(
    selectedLocation?.wwff_ref || selectedLocation?.my_wwff_ref || ''
  );

  let effectiveOperator = $derived(operatorCallsign || effectiveStationCallsign);

  let isClubOperating = $derived(
    effectiveStationCallsign &&
      effectiveOperator &&
      effectiveStationCallsign.toUpperCase() !== effectiveOperator.toUpperCase()
  );

  let callbookPreview = $derived.by(() => {
    const clean = call.trim().toUpperCase();
    if (liveCallbook && liveCallbook.query === clean) {
      return liveCallbook;
    }
    return lookupDemoCallbook(call);
  });

  let activityForCall = $derived.by(() => {
    const clean = call.trim().toUpperCase();
    if (liveActivity && liveActivity.callsign === clean) {
      return liveActivity;
    }
    return {
      lotw_last_upload: callbookPreview?.lotw_last_upload || '',
      eqsl_last_upload: callbookPreview?.eqsl_last_upload || '',
      eqsl_ag: false
    };
  });

  $effect(() => {
    const clean = call.trim().toUpperCase();
    if (clean.length < 3) {
      liveActivity = null;
      return;
    }

    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const data = await api.get(`/activity/${encodeURIComponent(clean)}`, {
          signal: controller.signal
        });
        if (!controller.signal.aborted) {
          liveActivity = {
            callsign: clean,
            lotw_last_upload: data?.lotw_last_upload || '',
            eqsl_last_upload: data?.eqsl_last_upload || '',
            eqsl_ag: Boolean(data?.eqsl_ag)
          };
        }
      } catch (err) {
        if (err?.name === 'AbortError') return;
        liveActivity = null;
      }
    }, 300);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  });

  $effect(() => {
    if (!liveUtc) return;
    const tick = () => {
      const now = utcParts();
      qsoDate = now.date;
      qsoTime = now.time;
    };
    tick();
    const timer = window.setInterval(tick, 1000);
    return () => window.clearInterval(timer);
  });

  $effect(() => {
    if (!Array.isArray(stationLocations) || stationLocations.length === 0) return;
    const preferred =
      stationLocations.find((loc) => String(loc.id) === String(activeLogbook?.default_location_id)) ||
      stationLocations.find((loc) => String(loc.logbook_id) === String(activeLogbook?.id)) ||
      stationLocations[0];
    if (preferred && !stationLocations.some((loc) => String(loc.id) === String(stationLocationId))) {
      stationLocationId = String(preferred.id);
    }
  });

  $effect(() => {
    const clean = call.trim().toUpperCase();
    if (clean.length < 3) {
      liveCallbook = null;
      callbookError = '';
      return;
    }
    if (!autoLookup) return;

    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      lookupCallbook(clean, { populate: true, signal: controller.signal });
    }, 500);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  });

  function handleCallInput(event) {
    call = event.currentTarget.value.toUpperCase().replace(/\s+/g, '');
    if (liveCallbook && liveCallbook.query !== call.trim().toUpperCase()) {
      liveCallbook = null;
      callbookError = '';
    }
    if (fieldErrors.call) {
      fieldErrors = { ...fieldErrors, call: '' };
    }
  }

  function applyCallbookFields(info) {
    if (!info) return;
    if (info.name && !operatorName.trim()) operatorName = info.name;
    if (info.qth && !qth.trim()) qth = info.qth;
    if (info.grid && !grid.trim()) grid = info.grid;
    if (info.state && !stateCode.trim()) stateCode = info.state;
    if (info.country && !country.trim()) country = info.country;
    if (info.dxcc && !String(dxcc).trim()) dxcc = String(info.dxcc);
    if (info.iota && !iota.trim()) iota = info.iota;
  }

  async function lookupCallbook(rawCall = call, { populate = true, signal = undefined } = {}) {
    const clean = String(rawCall || '').trim().toUpperCase();
    if (clean.length < 3) return;

    callbookLoading = true;
    callbookError = '';
    try {
      const data = await api.get(`/callbook/${encodeURIComponent(clean)}`, { signal });
      if (signal?.aborted) return;
      const fallback = lookupDemoCallbook(clean);
      const record = {
        query: clean,
        callsign: data?.callsign || clean,
        name: data?.name || '',
        qth: data?.qth || '',
        grid: data?.grid || '',
        state: data?.state || '',
        county: data?.county || '',
        country: data?.country || '',
        country_code: data?.country_code || fallback?.country_code || '',
        dxcc: Number(data?.dxcc) || 0,
        cq_zone: Number(data?.cq_zone) || 0,
        itu_zone: Number(data?.itu_zone) || 0,
        qsl_info: data?.qsl_info || '',
        source: data?.source || 'callbook'
      };
      liveCallbook = record;
      if (populate) {
        applyCallbookFields(record);
      }
    } catch (err) {
      if (err?.name === 'AbortError') return;
      liveCallbook = null;
      if (err instanceof ApiError && err.status === 404) {
        callbookError = `No callbook record found for ${clean}.`;
      } else {
        callbookError =
          err instanceof Error ? err.message : 'Callbook lookup failed. Try again.';
      }
    } finally {
      if (!signal?.aborted) {
        callbookLoading = false;
      }
    }
  }

  function handleBandChange(event) {
    const nextBand = event.currentTarget.value;
    band = nextBand;
    const spec = BANDS.find((b) => b.name === nextBand);
    const currentHz = parseMHzToHz(freqMHz);
    if (spec && (!currentHz || currentHz < spec.minHz || currentHz > spec.maxHz)) {
      freqMHz = spec.defaultMHz;
    }
    if (fieldErrors.band) {
      fieldErrors = { ...fieldErrors, band: '' };
    }
  }

  function handleFreqInput(event) {
    freqMHz = event.currentTarget.value;
    const hz = parseMHzToHz(freqMHz);
    if (hz) {
      const matchedBand = bandFromHz(hz);
      if (matchedBand) {
        band = matchedBand;
      }
      if (fieldErrors.freqMHz) {
        fieldErrors = { ...fieldErrors, freqMHz: '' };
      }
    }
  }

  function syncDefaultRst(nextMode, nextSubmode, nextProp) {
    const rst = defaultRst(nextMode, nextSubmode, nextProp);
    rstSent = rst;
    rstRcvd = rst;
  }

  function handleModeChange(event) {
    const nextMode = event.currentTarget.value;
    mode = nextMode;
    const entry = MODES.find((m) => m.mode === nextMode);
    const nextSub = entry && entry.submodes.length > 0 ? entry.submodes[0] : '';
    submode = nextSub;
    syncDefaultRst(nextMode, nextSub, propMode);
    if (fieldErrors.mode) {
      fieldErrors = { ...fieldErrors, mode: '' };
    }
  }

  function handleSubmodeChange(event) {
    submode = event.currentTarget.value;
    syncDefaultRst(mode, submode, propMode);
  }

  function handlePropModeChange(event) {
    propMode = event.currentTarget.value;
    if (propMode === 'SAT' && !satName) {
      satName = SATELLITES[0];
    }
    syncDefaultRst(mode, submode, propMode);
  }

  function validateForm() {
    const errors = {};
    const cleanCall = call.trim().toUpperCase();
    if (!cleanCall) {
      errors.call = 'Enter the contacted station callsign.';
    } else if (!/^[A-Z0-9/]{3,20}$/.test(cleanCall)) {
      errors.call = 'Use letters, digits, and optional / modifiers (3 to 20 characters).';
    }

    if (!band) {
      errors.band = 'Select a band.';
    }

    if (!mode) {
      errors.mode = 'Select a mode.';
    }

    const parsedHz = parseMHzToHz(freqMHz);
    if (parsedHz === null || parsedHz <= 0) {
      errors.freqMHz = 'Enter a valid frequency in MHz, such as 14.074 or 7.0245.';
    }

    if (!liveUtc) {
      if (!/^\d{4}-\d{2}-\d{2}$/.test(qsoDate)) {
        errors.qsoTime = 'Enter a valid UTC date (YYYY-MM-DD).';
      } else if (!/^\d{2}:\d{2}(:\d{2})?$/.test(qsoTime)) {
        errors.qsoTime = 'Enter a valid UTC time (HH:MM or HH:MM:SS).';
      }
    }

    if (propMode === 'SAT' && !satName.trim()) {
      errors.satName = 'Enter or select a satellite name when propagation mode is SAT.';
    }

    fieldErrors = errors;
    return { valid: Object.keys(errors).length === 0, parsedHz };
  }

  function buildUtcIso() {
    if (liveUtc) {
      return new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
    }
    const timeNormalized = qsoTime.length === 5 ? `${qsoTime}:00` : qsoTime;
    return `${qsoDate}T${timeNormalized}Z`;
  }

  async function handleSubmit(event) {
    event.preventDefault();
    submitError = '';
    submitSuccess = '';

    const { valid, parsedHz } = validateForm();
    if (!valid) {
      submitError = 'Fix the highlighted fields before saving the contact.';
      return;
    }

    if (!activeLogbook?.id) {
      submitError = 'Select or create a logbook before logging a contact.';
      return;
    }

    const preview = callbookPreview;
    const payload = {
      station_location_id: stationLocationId || selectedLocation?.id || '',
      call: call.trim().toUpperCase(),
      qso_start: buildUtcIso(),
      band,
      freq_hz: parsedHz,
      mode,
      submode,
      rst_sent: rstSent.trim() || defaultRst(mode, submode, propMode),
      rst_rcvd: rstRcvd.trim() || defaultRst(mode, submode, propMode),
      name: operatorName.trim(),
      qth: qth.trim(),
      grid: grid.trim().toUpperCase(),
      country: country.trim() || preview?.country || '',
      country_code: preview?.country_code || '',
      dxcc: Number(dxcc) || preview?.dxcc || 0,
      cq_zone: preview?.cq_zone || 0,
      itu_zone: preview?.itu_zone || 0,
      state: stateCode.trim().toUpperCase(),
      iota: iota.trim().toUpperCase(),
      sota_ref: sotaRef.trim().toUpperCase(),
      pota_ref: potaRef.trim().toUpperCase(),
      wwff_ref: wwffRef.trim().toUpperCase(),
      prop_mode: propMode,
      sat_name: propMode === 'SAT' ? satName.trim().toUpperCase() : '',
      sat_mode: propMode === 'SAT' ? satMode : '',
      operator: effectiveOperator,
      comment: comment.trim(),
      notes: notes.trim()
    };

    submitting = true;
    try {
      const res = await api.post(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos`,
        payload
      );
      const saved = res?.qso || { ...payload, id: `local-${Date.now()}` };
      const action = res?.action || 'added';
      sessionLogged = [
        saved,
        ...sessionLogged.filter((item) => item.id !== saved.id)
      ].slice(0, 8);
      if (action === 'merged') {
        submitSuccess = `Merged new details into existing QSO with ${saved.call} on ${saved.band} ${saved.submode || saved.mode}.`;
      } else if (action === 'skipped') {
        submitSuccess = `Duplicate QSO with ${saved.call} on ${saved.band} ${saved.submode || saved.mode} already exists; no fields changed.`;
      } else {
        submitSuccess = `Logged ${saved.call} on ${saved.band} ${saved.submode || saved.mode} (${formatHzToMHz(saved.freq_hz)} MHz).`;
      }
      call = '';
      operatorName = '';
      qth = '';
      grid = '';
      country = '';
      dxcc = '';
      stateCode = '';
      iota = '';
      sotaRef = '';
      potaRef = '';
      wwffRef = '';
      comment = '';
      notes = '';
      liveCallbook = null;
      callbookError = '';
      syncDefaultRst(mode, submode, propMode);
      fieldErrors = {};
    } catch (err) {
      submitError = err instanceof Error
        ? err.message
        : 'Could not save the contact. Check your connection and try again.';
    } finally {
      submitting = false;
    }
  }

  function resetForm() {
    call = '';
    band = '20m';
    freqMHz = '14.074';
    mode = 'FT8';
    submode = '';
    propMode = '';
    satName = '';
    satMode = 'FM';
    syncDefaultRst('FT8', '', '');
    operatorName = '';
    qth = '';
    grid = '';
    country = '';
    dxcc = '';
    stateCode = '';
    iota = '';
    sotaRef = '';
    potaRef = '';
    wwffRef = '';
    comment = '';
    notes = '';
    liveCallbook = null;
    callbookError = '';
    fieldErrors = {};
    submitError = '';
    submitSuccess = '';
  }
</script>

<div class="log-workbench">
  <form class="card" onsubmit={handleSubmit} novalidate aria-label="Log a new QSO">
    <div class="card-header">
      <div>
        <h2 class="card-title">Contact details</h2>
        <p class="card-subtitle">
          Logging as <span class="mono">{effectiveStationCallsign}</span>
          {#if isClubOperating}
            with operator <span class="mono">{effectiveOperator}</span>
          {/if}
        </p>
      </div>

      <div class="time-mode-toggle" role="group" aria-label="Time entry mode">
        <button
          type="button"
          class="btn btn-sm"
          class:btn-primary={liveUtc}
          aria-pressed={liveUtc}
          onclick={() => (liveUtc = true)}
        >
          Live UTC
        </button>
        <button
          type="button"
          class="btn btn-sm"
          class:btn-primary={!liveUtc}
          aria-pressed={!liveUtc}
          onclick={() => (liveUtc = false)}
        >
          Post-QSO time
        </button>
      </div>
    </div>

    <div class="card-body form-grid">
      {#if submitSuccess}
        <div class="alert alert-info" role="status">
          <p>{submitSuccess}</p>
        </div>
      {/if}

      {#if submitError}
        <div class="alert alert-error" role="alert">
          <p>{submitError}</p>
        </div>
      {/if}

      <div class="form-row time-call-row">
        <div class="field callsign-field">
          <label for="qso-call">Callsign</label>
          <div class="input-with-action">
            <input
              id="qso-call"
              name="call"
              type="text"
              class="input mono callsign-input"
              placeholder="VK2BKM"
              autocomplete="off"
              spellcheck="false"
              value={call}
              oninput={handleCallInput}
              aria-invalid={fieldErrors.call ? 'true' : undefined}
              aria-describedby={fieldErrors.call ? 'qso-call-err' : undefined}
              required
            />
            <button
              type="button"
              class="btn"
              onclick={() => lookupCallbook(call, { populate: true })}
              disabled={call.trim().length < 3 || callbookLoading}
            >
              {callbookLoading ? 'Looking up...' : 'Lookup callsign'}
            </button>
          </div>
          {#if fieldErrors.call}
            <span id="qso-call-err" class="field-error">{fieldErrors.call}</span>
          {:else}
            <span class="field-hint">Supports prefix and suffix modifiers such as KP4/W1AW or K0MOS/P.</span>
          {/if}
        </div>

        <div class="field">
          <label for="qso-date">UTC date</label>
          <input
            id="qso-date"
            name="qso_date"
            type="date"
            class="input mono"
            bind:value={qsoDate}
            disabled={liveUtc}
            aria-invalid={fieldErrors.qsoTime ? 'true' : undefined}
          />
        </div>

        <div class="field">
          <label for="qso-time">UTC time</label>
          <input
            id="qso-time"
            name="qso_time"
            type="text"
            class="input mono"
            placeholder="14:30:00"
            bind:value={qsoTime}
            disabled={liveUtc}
            aria-invalid={fieldErrors.qsoTime ? 'true' : undefined}
          />
          {#if fieldErrors.qsoTime}
            <span class="field-error">{fieldErrors.qsoTime}</span>
          {/if}
        </div>
      </div>

      <div class="form-row">
        <div class="field">
          <label for="qso-freq">Frequency (MHz)</label>
          <input
            id="qso-freq"
            name="freq_mhz"
            type="text"
            inputmode="decimal"
            class="input mono"
            placeholder="14.074"
            value={freqMHz}
            oninput={handleFreqInput}
            aria-invalid={fieldErrors.freqMHz ? 'true' : undefined}
            aria-describedby={fieldErrors.freqMHz ? 'qso-freq-err' : undefined}
            required
          />
          {#if fieldErrors.freqMHz}
            <span id="qso-freq-err" class="field-error">{fieldErrors.freqMHz}</span>
          {:else}
            <span class="field-hint">Stored as exact integer Hz without float drift.</span>
          {/if}
        </div>

        <div class="field">
          <label for="qso-band">Band</label>
          <select
            id="qso-band"
            name="band"
            class="select mono"
            value={band}
            onchange={handleBandChange}
            aria-invalid={fieldErrors.band ? 'true' : undefined}
            required
          >
            {#each BANDS as item}
              <option value={item.name}>{item.name}</option>
            {/each}
          </select>
          {#if fieldErrors.band}
            <span class="field-error">{fieldErrors.band}</span>
          {/if}
        </div>

        <div class="field">
          <label for="qso-mode">Mode</label>
          <select
            id="qso-mode"
            name="mode"
            class="select mono"
            value={mode}
            onchange={handleModeChange}
            aria-invalid={fieldErrors.mode ? 'true' : undefined}
            required
          >
            {#each MODES as item}
              <option value={item.mode}>{item.mode}</option>
            {/each}
          </select>
          {#if fieldErrors.mode}
            <span class="field-error">{fieldErrors.mode}</span>
          {/if}
        </div>

        <div class="field">
          <label for="qso-submode">Submode</label>
          <select
            id="qso-submode"
            name="submode"
            class="select mono"
            value={submode}
            onchange={handleSubmodeChange}
            disabled={availableSubmodes.length === 0}
          >
            {#if availableSubmodes.length === 0}
              <option value="">None</option>
            {:else}
              {#each availableSubmodes as sub}
                <option value={sub}>{sub}</option>
              {/each}
            {/if}
          </select>
        </div>
      </div>

      <div class="form-row">
        <div class="field">
          <label for="qso-rst-sent">RST sent</label>
          <input
            id="qso-rst-sent"
            name="rst_sent"
            type="text"
            class="input mono"
            bind:value={rstSent}
          />
          <span class="field-hint">Default for {submode || mode}: <span class="mono">{defaultRst(mode, submode, propMode)}</span></span>
        </div>

        <div class="field">
          <label for="qso-rst-rcvd">RST received</label>
          <input
            id="qso-rst-rcvd"
            name="rst_rcvd"
            type="text"
            class="input mono"
            bind:value={rstRcvd}
          />
        </div>

        <div class="field">
          <label for="qso-prop">Propagation mode</label>
          <select
            id="qso-prop"
            name="prop_mode"
            class="select"
            value={propMode}
            onchange={handlePropModeChange}
          >
            {#each PROP_MODES as pm}
              <option value={pm.value}>{pm.label}</option>
            {/each}
          </select>
        </div>

        <div class="field">
          <label for="qso-station-loc">Station location</label>
          <select
            id="qso-station-loc"
            name="station_location_id"
            class="select"
            bind:value={stationLocationId}
            disabled={!stationLocations || stationLocations.length === 0}
          >
            {#if !stationLocations || stationLocations.length === 0}
              <option value="">Default station location</option>
            {:else}
              {#each stationLocations as loc}
                {@const locGrid = loc.gridsquare || loc.my_gridsquare}
                <option value={String(loc.id)}>
                  {loc.name} ({loc.station_callsign}{locGrid ? `, ${locGrid}` : ''})
                </option>
              {/each}
            {/if}
          </select>
        </div>
      </div>

      {#if propMode === 'SAT'}
        <div class="sat-panel">
          <div class="form-row">
            <div class="field">
              <label for="qso-sat-name">Satellite name</label>
              <input
                id="qso-sat-name"
                name="sat_name"
                type="text"
                list="sat-name-options"
                class="input mono"
                placeholder="AO-91"
                bind:value={satName}
                aria-invalid={fieldErrors.satName ? 'true' : undefined}
              />
              <datalist id="sat-name-options">
                {#each SATELLITES as sat}
                  <option value={sat}></option>
                {/each}
              </datalist>
              {#if fieldErrors.satName}
                <span class="field-error">{fieldErrors.satName}</span>
              {/if}
            </div>

            <div class="field">
              <label for="qso-sat-mode">Satellite mode</label>
              <select id="qso-sat-mode" name="sat_mode" class="select mono" bind:value={satMode}>
                {#each SAT_MODES as sm}
                  <option value={sm}>{sm}</option>
                {/each}
              </select>
            </div>
          </div>
        </div>
      {/if}

      <fieldset class="qth-fieldset">
        <legend>Contact QTH and award references</legend>
        <div class="form-row">
          <div class="field">
            <label for="qso-name">Operator name</label>
            <input
              id="qso-name"
              name="name"
              type="text"
              class="input"
              placeholder="Operator name"
              bind:value={operatorName}
            />
          </div>

          <div class="field">
            <label for="qso-qth">QTH</label>
            <input
              id="qso-qth"
              name="qth"
              type="text"
              class="input"
              placeholder="City or town"
              bind:value={qth}
            />
          </div>
        </div>

        <div class="form-row">
          <div class="field">
            <label for="qso-grid">Grid square</label>
            <input
              id="qso-grid"
              name="grid"
              type="text"
              class="input mono"
              placeholder="EN34"
              bind:value={grid}
            />
          </div>

          <div class="field">
            <label for="qso-country">Entity or country</label>
            <input
              id="qso-country"
              name="country"
              type="text"
              class="input"
              placeholder="Australia"
              bind:value={country}
            />
          </div>

          <div class="field">
            <label for="qso-dxcc">DXCC number</label>
            <input
              id="qso-dxcc"
              name="dxcc"
              type="text"
              inputmode="numeric"
              class="input mono"
              placeholder="150"
              bind:value={dxcc}
            />
          </div>

          <div class="field">
            <label for="qso-state">State or province</label>
            <input
              id="qso-state"
              name="state"
              type="text"
              class="input mono"
              placeholder="MN"
              bind:value={stateCode}
            />
          </div>
        </div>

        <div class="form-row">
          <div class="field">
            <label for="qso-sota">SOTA reference</label>
            <input
              id="qso-sota"
              name="sota_ref"
              type="text"
              class="input mono"
              placeholder="W0C/FR-004"
              bind:value={sotaRef}
            />
          </div>

          <div class="field">
            <label for="qso-pota">POTA reference</label>
            <input
              id="qso-pota"
              name="pota_ref"
              type="text"
              class="input mono"
              placeholder="US-2485"
              bind:value={potaRef}
            />
          </div>

          <div class="field">
            <label for="qso-iota">IOTA reference</label>
            <input
              id="qso-iota"
              name="iota"
              type="text"
              class="input mono"
              placeholder="NA-099"
              bind:value={iota}
            />
          </div>

          <div class="field">
            <label for="qso-wwff">WWFF reference</label>
            <input
              id="qso-wwff"
              name="wwff_ref"
              type="text"
              class="input mono"
              placeholder="KFF-2485"
              bind:value={wwffRef}
            />
          </div>
        </div>

        <div class="form-row">
          <div class="field">
            <label for="qso-comment">Comment</label>
            <input
              id="qso-comment"
              name="comment"
              type="text"
              class="input"
              placeholder="Rig, antenna, power, or QSO remarks"
              bind:value={comment}
            />
          </div>
        </div>

        <div class="field">
          <label for="qso-notes">Notes</label>
          <textarea
            id="qso-notes"
            name="notes"
            class="textarea"
            placeholder="Private logbook notes"
            bind:value={notes}
          ></textarea>
        </div>
      </fieldset>
    </div>

    <div class="card-footer">
      <button type="button" class="btn" onclick={resetForm} disabled={submitting}>
        Reset form
      </button>
      <button type="submit" class="btn btn-primary" disabled={submitting}>
        {submitting ? 'Saving QSO...' : 'Save QSO'}
      </button>
    </div>
  </form>

  <aside class="workbench-side" aria-label="Callbook and station snapshot">
    <section class="card" aria-labelledby="callbook-heading">
      <div class="card-header">
        <div>
          <h2 id="callbook-heading" class="card-title">Callbook preview</h2>
          <p class="card-subtitle">Entity and QSL activity for the entered callsign.</p>
        </div>
        <label class="auto-lookup-toggle">
          <input type="checkbox" bind:checked={autoLookup} />
          <span>Auto-lookup</span>
        </label>
      </div>

      <div class="card-body">
        {#if callbookError}
          <div class="alert alert-warning callbook-alert" role="status">
            <p>{callbookError}</p>
          </div>
        {/if}

        {#if !callbookPreview}
          <StateBox
            state="empty"
            title="Enter a callsign"
            message="Type at least 3 characters to preview DXCC entity, grid square, and LoTW or eQSL activity."
          />
        {:else}
          <div class="callbook-summary">
            <div class="callbook-head">
              <FlagIcon code={callbookPreview.country_code} name={callbookPreview.country} />
              <span class="callsign callbook-call">{call.trim().toUpperCase()}</span>
              <span class="muted">{callbookPreview.country || '--'}</span>
            </div>

            <div class="activity-row">
              <ActivityIndicator
                service="LoTW"
                lastSeen={activityForCall.lotw_last_upload}
                showDate={true}
              />
              <ActivityIndicator
                service="eQSL"
                lastSeen={activityForCall.eqsl_last_upload}
                showDate={true}
              />
            </div>

            <dl class="meta-kv">
              <div>
                <dt>Operator name</dt>
                <dd>{callbookPreview.name || '--'}</dd>
              </div>
              {#if callbookPreview.qth || callbookPreview.state}
                <div>
                  <dt>QTH</dt>
                  <dd>
                    {[callbookPreview.qth, callbookPreview.state].filter(Boolean).join(', ')}
                  </dd>
                </div>
              {/if}
              <div>
                <dt>Grid</dt>
                <dd class="mono">{callbookPreview.grid || '--'}</dd>
              </div>
              <div>
                <dt>DXCC / CQ / ITU</dt>
                <dd class="mono">
                  {callbookPreview.dxcc || '--'} / {callbookPreview.cq_zone || '--'} / {callbookPreview.itu_zone || '--'}
                </dd>
              </div>
              {#if callbookPreview.qsl_info}
                <div>
                  <dt>QSL info</dt>
                  <dd>{callbookPreview.qsl_info}</dd>
                </div>
              {/if}
              <div>
                <dt>Source</dt>
                <dd>{callbookLoading ? 'Looking up...' : callbookPreview.source}</dd>
              </div>
            </dl>
          </div>
        {/if}
      </div>
    </section>

    <section class="card" aria-labelledby="snapshot-heading">
      <div class="card-header">
        <div>
          <h2 id="snapshot-heading" class="card-title">Station snapshot</h2>
          <p class="card-subtitle">Copied to the QSO so later edits never alter history.</p>
        </div>
        {#if isClubOperating}
          <StatusBadge variant="queued" label="Club station" />
        {/if}
      </div>

      <div class="card-body">
        <dl class="meta-kv">
          <div>
            <dt>Station callsign</dt>
            <dd class="callsign">{effectiveStationCallsign}</dd>
          </div>
          <div>
            <dt>Operator callsign</dt>
            <dd class="callsign">{effectiveOperator}</dd>
          </div>
          <div>
            <dt>My grid</dt>
            <dd class="mono">{selectedLocationGrid || '--'}</dd>
          </div>
          <div>
            <dt>My QTH</dt>
            <dd>
              {#if selectedLocation}
                {selectedLocation.name}
              {:else}
                Not selected
              {/if}
            </dd>
          </div>
          {#if selectedLocationPota}
            <div>
              <dt>My POTA</dt>
              <dd class="mono">{selectedLocationPota}</dd>
            </div>
          {/if}
          {#if selectedLocationSota}
            <div>
              <dt>My SOTA</dt>
              <dd class="mono">{selectedLocationSota}</dd>
            </div>
          {/if}
          {#if selectedLocationIota}
            <div>
              <dt>My IOTA</dt>
              <dd class="mono">{selectedLocationIota}</dd>
            </div>
          {/if}
          {#if selectedLocationWwff}
            <div>
              <dt>My WWFF</dt>
              <dd class="mono">{selectedLocationWwff}</dd>
            </div>
          {/if}
        </dl>
      </div>
    </section>

    {#if sessionLogged.length > 0}
      <section class="card" aria-labelledby="session-logged-heading">
        <div class="card-header">
          <h2 id="session-logged-heading" class="card-title">Logged this session</h2>
        </div>
        <div class="card-body">
          <ul class="session-list">
            {#each sessionLogged as item (item.id)}
              <li class="session-item">
                <span class="callsign">{item.call}</span>
                <span class="mono muted">{item.band} {item.submode || item.mode}</span>
                <span class="mono">{formatHzToMHz(item.freq_hz)} MHz</span>
              </li>
            {/each}
          </ul>
        </div>
      </section>
    {/if}
  </aside>
</div>

<style>
  .log-workbench {
    display: grid;
    grid-template-columns: minmax(0, 1.65fr) minmax(280px, 1fr);
    gap: var(--space-5);
    align-items: start;
  }

  .workbench-side {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .time-mode-toggle {
    display: inline-flex;
    gap: var(--space-1);
  }

  .time-call-row {
    grid-template-columns: minmax(220px, 1.6fr) minmax(140px, 1fr) minmax(130px, 1fr);
  }

  .input-with-action {
    display: flex;
    gap: var(--space-2);
  }

  .callsign-input {
    font-size: 1.125rem;
    font-weight: 700;
    letter-spacing: 0.04em;
  }

  .sat-panel {
    padding: var(--space-4);
    border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border-default));
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
  }

  .qth-fieldset {
    margin: 0;
    padding: var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .qth-fieldset legend {
    padding: 0 var(--space-2);
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--text-secondary);
  }

  .callbook-summary {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .auto-lookup-toggle {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: 0.8125rem;
    font-weight: 500;
    color: var(--text-secondary);
    cursor: pointer;
    white-space: nowrap;
  }

  .auto-lookup-toggle input {
    accent-color: var(--accent);
  }

  .callbook-alert {
    margin-bottom: var(--space-3);
  }

  .callbook-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .callbook-call {
    font-size: 1.125rem;
  }

  .activity-row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .meta-kv {
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    border-top: 1px solid var(--border-muted);
    padding-top: var(--space-3);
  }

  .meta-kv > div {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-3);
    font-size: 0.875rem;
  }

  .meta-kv dt {
    color: var(--text-secondary);
  }

  .meta-kv dd {
    margin: 0;
    font-weight: 500;
    text-align: right;
  }

  .session-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .session-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    font-size: 0.8125rem;
    padding-bottom: var(--space-2);
    border-bottom: 1px solid var(--border-muted);
  }

  .session-item:last-child {
    padding-bottom: 0;
    border-bottom: none;
  }

  @media (max-width: 1020px) {
    .log-workbench {
      grid-template-columns: 1fr;
    }
  }

  @media (max-width: 640px) {
    .time-call-row {
      grid-template-columns: 1fr;
    }
  }
</style>
