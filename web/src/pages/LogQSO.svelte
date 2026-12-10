<script>
  import { tick } from 'svelte';
  import { Star, X } from '@lucide/svelte';
  import { api, ApiError } from '../lib/api.js';
  import { formatDateTime, formatDistance } from '../lib/format.js';
  import { gridPathInfo } from '../lib/geo.js';
  import { defaultRst, formatHzToMHz, parseMHzToHz } from '../lib/rst.js';
  import { lookupGrid } from '../lib/refdata.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import AwardRefInput from '../lib/components/AwardRefInput.svelte';
  import DxccSelect from '../lib/components/DxccSelect.svelte';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import LeafletMap from '../lib/components/LeafletMap.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  const PRESETS_STORAGE_KEY = 'signalbook_qso_presets';
  const PINNED_STORAGE_KEY = 'signalbook_qso_pinned_fields';
  const LAST_OP_STORAGE_KEY = 'signalbook_qso_last_op';
  const QSL_MSG_MAX_LEN = 240;

  function loadStoredLastOp() {
    const empty = { freqMHz: '', band: '', mode: '', submode: '' };
    if (typeof window === 'undefined') return empty;
    try {
      const raw = window.localStorage.getItem(LAST_OP_STORAGE_KEY);
      if (!raw) return empty;
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') {
        return {
          freqMHz: typeof parsed.freqMHz === 'string' ? parsed.freqMHz : '',
          band: typeof parsed.band === 'string' ? parsed.band : '',
          mode: typeof parsed.mode === 'string' ? parsed.mode : '',
          submode: typeof parsed.submode === 'string' ? parsed.submode : ''
        };
      }
    } catch {
      // Ignore malformed localStorage entries.
    }
    return empty;
  }

  function saveStoredLastOp(op) {
    if (typeof window === 'undefined') return;
    try {
      window.localStorage.setItem(LAST_OP_STORAGE_KEY, JSON.stringify(op));
    } catch {
      // Ignore storage quota or private mode errors.
    }
  }

  const DEFAULT_PRESETS = [
    {
      id: 'preset-20m-ft8',
      name: '20m FT8',
      band: '20m',
      freqMHz: '14.074',
      mode: 'FT8',
      submode: '',
      propMode: '',
      satName: '',
      satMode: 'FM',
      stationLocationId: ''
    },
    {
      id: 'preset-40m-cw',
      name: '40m CW',
      band: '40m',
      freqMHz: '7.030',
      mode: 'CW',
      submode: '',
      propMode: '',
      satName: '',
      satMode: 'FM',
      stationLocationId: ''
    },
    {
      id: 'preset-20m-ssb',
      name: '20m SSB',
      band: '20m',
      freqMHz: '14.250',
      mode: 'SSB',
      submode: 'USB',
      propMode: '',
      satName: '',
      satMode: 'FM',
      stationLocationId: ''
    }
  ];

  const PAPER_QSL_SENT_OPTIONS = [
    { value: 'N', label: 'N — No' },
    { value: 'Y', label: 'Y — Yes' },
    { value: 'R', label: 'R — Requested' },
    { value: 'Q', label: 'Q — Queued' },
    { value: 'I', label: 'I — Ignore' }
  ];

  const QSL_VIA_METHOD_OPTIONS = [
    { value: '', label: 'None' },
    { value: 'D', label: 'D — Direct' },
    { value: 'B', label: 'B — Bureau' },
    { value: 'E', label: 'E — Electronic' },
    { value: 'M', label: 'M — Manager' }
  ];

  const ANT_PATH_OPTIONS = [
    { value: '', label: 'Not specified' },
    { value: 'G', label: 'G — Grayline' },
    { value: 'O', label: 'O — Other' },
    { value: 'S', label: 'S — Short path' },
    { value: 'L', label: 'L — Long path' }
  ];

  const SERVICE_QSL_QUEUE_OPTIONS = [
    { value: 'N', label: 'N — Not queued' },
    { value: 'Q', label: 'Q — Queued for upload' },
    { value: 'Y', label: 'Y — Already sent' },
    { value: 'I', label: 'I — Ignore' }
  ];

  function loadStoredPresets() {
    if (typeof window === 'undefined') return [...DEFAULT_PRESETS];
    try {
      const raw = window.localStorage.getItem(PRESETS_STORAGE_KEY);
      if (!raw) return [...DEFAULT_PRESETS];
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed) && parsed.length > 0) {
        return parsed;
      }
    } catch {
      // Ignore malformed localStorage entries.
    }
    return [...DEFAULT_PRESETS];
  }

  const BAND_GROUPS = [
    {
      label: 'LF / MF',
      bands: [
        { name: '2190m', defaultMHz: '0.136', minHz: 135700, maxHz: 137800 },
        { name: '630m', defaultMHz: '0.4742', minHz: 472000, maxHz: 479000 },
        { name: '560m', defaultMHz: '0.501', minHz: 501000, maxHz: 504000 }
      ]
    },
    {
      label: 'HF',
      bands: [
        { name: '160m', defaultMHz: '1.840', minHz: 1800000, maxHz: 2000000 },
        { name: '80m', defaultMHz: '3.573', minHz: 3500000, maxHz: 4000000 },
        { name: '60m', defaultMHz: '5.357', minHz: 5060000, maxHz: 5450000 },
        { name: '40m', defaultMHz: '7.074', minHz: 7000000, maxHz: 7300000 },
        { name: '30m', defaultMHz: '10.136', minHz: 10100000, maxHz: 10150000 },
        { name: '20m', defaultMHz: '14.074', minHz: 14000000, maxHz: 14350000 },
        { name: '17m', defaultMHz: '18.100', minHz: 18068000, maxHz: 18168000 },
        { name: '15m', defaultMHz: '21.074', minHz: 21000000, maxHz: 21450000 },
        { name: '12m', defaultMHz: '24.915', minHz: 24890000, maxHz: 24990000 },
        { name: '10m', defaultMHz: '28.074', minHz: 28000000, maxHz: 29700000 }
      ]
    },
    {
      label: 'VHF',
      bands: [
        { name: '8m', defaultMHz: '40.680', minHz: 40000000, maxHz: 45000000 },
        { name: '6m', defaultMHz: '50.313', minHz: 50000000, maxHz: 54000000 },
        { name: '5m', defaultMHz: '54.000', minHz: 54000001, maxHz: 69900000 },
        { name: '4m', defaultMHz: '70.154', minHz: 70000000, maxHz: 71000000 },
        { name: '2m', defaultMHz: '146.520', minHz: 144000000, maxHz: 148000000 },
        { name: '1.25m', defaultMHz: '223.500', minHz: 222000000, maxHz: 225000000 }
      ]
    },
    {
      label: 'UHF',
      bands: [
        { name: '70cm', defaultMHz: '435.250', minHz: 420000000, maxHz: 450000000 },
        { name: '33cm', defaultMHz: '902.100', minHz: 902000000, maxHz: 928000000 },
        { name: '23cm', defaultMHz: '1296.100', minHz: 1240000000, maxHz: 1300000000 },
        { name: '13cm', defaultMHz: '2400.150', minHz: 2300000000, maxHz: 2450000000 }
      ]
    },
    {
      label: 'SHF / Microwave',
      bands: [
        { name: '9cm', defaultMHz: '3400.100', minHz: 3300000000, maxHz: 3500000000 },
        { name: '6cm', defaultMHz: '5760.100', minHz: 5650000000, maxHz: 5925000000 },
        { name: '3cm', defaultMHz: '10368.100', minHz: 10000000000, maxHz: 10500000000 },
        { name: '1.25cm', defaultMHz: '24048.100', minHz: 24000000000, maxHz: 24250000000 },
        { name: '6mm', defaultMHz: '47088.100', minHz: 47000000000, maxHz: 47200000000 },
        { name: '4mm', defaultMHz: '75500.000', minHz: 75500000000, maxHz: 81000000000 },
        { name: '2.5mm', defaultMHz: '122250.000', minHz: 119980000000, maxHz: 123000000000 },
        { name: '2mm', defaultMHz: '134000.000', minHz: 134000000000, maxHz: 149000000000 },
        { name: '1mm', defaultMHz: '241000.000', minHz: 241000000000, maxHz: 250000000000 },
        { name: 'submm', defaultMHz: '300000.000', minHz: 300000000000, maxHz: 7500000000000 }
      ]
    }
  ];

  const BANDS = BAND_GROUPS.flatMap((group) => group.bands);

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

  const PINNABLE_FIELDS = [
    { key: 'station', label: 'Station' },
    { key: 'pota', label: 'POTA' },
    { key: 'sota', label: 'SOTA' },
    { key: 'iota', label: 'IOTA' },
    { key: 'wwff', label: 'WWFF' },
    { key: 'dok', label: 'DOK' },
    { key: 'sig', label: 'SIG' }
  ];

  function loadStoredPinnedFields() {
    const defaults = {
      station: false,
      pota: false,
      sota: false,
      iota: false,
      wwff: false,
      dok: false,
      sig: false
    };
    if (typeof window === 'undefined') return defaults;
    try {
      const raw = window.localStorage.getItem(PINNED_STORAGE_KEY);
      if (!raw) return defaults;
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') {
        return { ...defaults, ...parsed };
      }
    } catch {
      // Ignore malformed localStorage entries.
    }
    return defaults;
  }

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

  function formatUtcCompact(iso) {
    return formatDateTime(iso, displayPrefs);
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
    activeLocation = null,
    activeRadio = null,
    stationLocations = [],
    operatorCallsign = '',
    demoMode = false,
    displayPrefs = { units: 'km', dateFormat: 'YYYY-MM-DD', timezone: 'UTC', showDashboardMap: true },
    enabledModes = [],
    tileUrl = '',
    attribution = '',
    subdomains = ''
  } = $props();

  const initialUtc = utcParts();
  const initialLastOp = loadStoredLastOp();

  let activeTab = $state('details');
  let callInputEl = $state(null);

  let liveUtc = $state(true);
  let qsoDate = $state(initialUtc.date);
  let qsoTime = $state(initialUtc.time);

  let call = $state('');
  let band = $state(initialLastOp.band);
  let freqMHz = $state(initialLastOp.freqMHz);
  let rxBand = $state('');
  let rxFreqMHz = $state('');
  let mode = $state(initialLastOp.mode);
  let submode = $state(initialLastOp.submode);
  let opTouched = $state(false);
  let propMode = $state('');
  let satName = $state('');
  let satMode = $state('');
  let qsoEndTime = $state('');
  let rstSent = $state('');
  let rstRcvd = $state('');

  let stationLocationId = $state('');
  let operatorOverride = $state('');
  let radios = $state([]);
  let antennas = $state([]);
  let radioSelection = $state('');
  let customMyRig = $state('');
  let antennaSelection = $state('');
  let customMyAntenna = $state('');
  let txPwr = $state('');
  let equipmentTouched = $state(false);
  let lastDefaultLocationId = $state('');
  let operatorName = $state('');
  let qth = $state('');
  let grid = $state('');
  let country = $state('');
  let dxcc = $state('');
  let cqZone = $state('');
  let ituZone = $state('');
  let stateCode = $state('');
  let county = $state('');
  let iota = $state('');
  let sotaRef = $state('');
  let potaRef = $state('');
  let wwffRef = $state('');
  let dok = $state('');
  let sig = $state('');
  let sigInfo = $state('');
  let antPath = $state('');
  let partnerEmail = $state('');
  let antAz = $state('');
  let antEl = $state('');
  let comment = $state('');
  let notes = $state('');

  // QSL tab state
  let qslSent = $state('N');
  let qslSentVia = $state('');
  let qslVia = $state('');
  let qslMsgSent = $state('');
  let lotwQslSent = $state('N');
  let eqslQslSent = $state('N');

  // Quick Presets ("Favourites") popover state
  let presets = $state(loadStoredPresets());
  let presetsOpen = $state(false);
  let newPresetName = $state('');
  let presetsPopoverEl = $state(null);

  // User-pinnable fields right on the QSO tab (persisted to localStorage)
  let pinnedFields = $state(loadStoredPinnedFields());

  let fieldErrors = $state({});
  let submitting = $state(false);
  let submitError = $state('');
  let submitSuccess = $state('');
  let liveActivity = $state(null);

  // Live callbook lookup state
  let autoLookup = $state(false);
  let callbookLoading = $state(false);
  let callbookError = $state('');
  let callbookWarnings = $state([]);
  let liveCallbook = $state(null);

  // Live context stack state (map + recent QSOs + worked-before matches)
  let mapLoading = $state(true);
  let mapError = $state('');
  let mapData = $state(null);

  let recentQsos = $state([]);
  let recentLoading = $state(false);
  let recentError = $state('');
  let workedMatches = $state([]);

  let scpSuggestions = $state([]);
  let hamsOfNote = $state([]);

  let modeList = $derived.by(() => {
    if (Array.isArray(enabledModes) && enabledModes.length > 0) {
      const submodeMap = new Map(MODES.map((m) => [m.mode, m.submodes]));
      const items = enabledModes.map((m) => ({
        mode: m,
        submodes: submodeMap.get(m) || []
      }));
      if (mode && !items.some((item) => item.mode === mode)) {
        items.unshift({ mode, submodes: submodeMap.get(mode) || [] });
      }
      return items;
    }
    return MODES;
  });

  let availableSubmodes = $derived.by(() => {
    const entry = modeList.find((m) => m.mode === mode);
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

  let selectedLocationState = $derived(
    selectedLocation?.state || selectedLocation?.my_state || ''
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

  let clubRadios = $derived(radios.filter((r) => r.owner_type === 'logbook'));
  let personalRadios = $derived(radios.filter((r) => r.owner_type !== 'logbook'));
  let clubAntennas = $derived(antennas.filter((a) => a.owner_type === 'logbook'));
  let personalAntennas = $derived(antennas.filter((a) => a.owner_type !== 'logbook'));

  let selectedRadio = $derived(
    radioSelection && radioSelection !== '__custom__'
      ? radios.find((r) => String(r.id) === String(radioSelection)) || null
      : null
  );

  let selectedAntenna = $derived(
    antennaSelection && antennaSelection !== '__custom__'
      ? antennas.find((a) => String(a.id) === String(antennaSelection)) || null
      : null
  );

  let effectiveMyRig = $derived(
    radioSelection === '__custom__' ? customMyRig.trim() : selectedRadio?.name || ''
  );

  let effectiveMyAntenna = $derived(
    antennaSelection === '__custom__' ? customMyAntenna.trim() : selectedAntenna?.name || ''
  );

  let effectiveTxPwr = $derived.by(() => {
    const parsed = Number(txPwr);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  });

  let effectiveOperator = $derived(
    operatorOverride.trim().toUpperCase() || operatorCallsign || effectiveStationCallsign
  );

  let isClubOperating = $derived(
    effectiveStationCallsign &&
      effectiveOperator &&
      effectiveStationCallsign.toUpperCase() !== effectiveOperator.toUpperCase()
  );

  let cleanTypedCall = $derived(call.trim().toUpperCase());

  let callbookPreview = $derived.by(() => {
    if (liveCallbook && liveCallbook.query === cleanTypedCall) {
      return liveCallbook;
    }
    return demoMode ? lookupDemoCallbook(call) : null;
  });

  let activityForCall = $derived.by(() => {
    if (liveActivity && liveActivity.callsign === cleanTypedCall) {
      return liveActivity;
    }
    if (demoMode && callbookPreview) {
      return {
        lotw_last_upload: callbookPreview.lotw_last_upload || '',
        eqsl_last_upload: callbookPreview.eqsl_last_upload || '',
        eqsl_ag: false
      };
    }
    return {
      lotw_last_upload: '',
      eqsl_last_upload: '',
      eqsl_ag: false
    };
  });

  let mapHome = $derived(
    mapData?.station
      ? {
          lat: mapData.station.lat,
          lon: mapData.station.lon,
          callsign: mapData.station.call || mapData.station.callsign || effectiveStationCallsign,
          grid: mapData.station.grid || selectedLocationGrid
        }
      : null
  );

  let mapPoints = $derived(Array.isArray(mapData?.paths) ? mapData.paths : []);

  let exactWorkedRows = $derived.by(() => {
    if (cleanTypedCall.length < 3) return [];
    const byId = new Map();
    for (const row of workedMatches) {
      if (String(row?.call || '').trim().toUpperCase() === cleanTypedCall) {
        byId.set(row.id, row);
      }
    }
    for (const row of recentQsos) {
      if (String(row?.call || '').trim().toUpperCase() === cleanTypedCall) {
        byId.set(row.id, row);
      }
    }
    return Array.from(byId.values()).sort((a, b) =>
      String(b.qso_start || '').localeCompare(String(a.qso_start || ''))
    );
  });

  let displayRecentRows = $derived.by(() => {
    if (exactWorkedRows.length > 0) {
      return exactWorkedRows.map((qso) => ({ qso, matched: true }));
    }
    return recentQsos.map((qso) => ({ qso, matched: false }));
  });

  let locatorInfo = $derived.by(() => {
    const homeGrid = selectedLocationGrid || mapHome?.grid || '';
    return gridPathInfo(homeGrid, grid);
  });

  let entryTabs = $derived([
    {
      id: 'details',
      label: 'Entity & details',
      count:
        [country, stateCode, county, String(dxcc), String(cqZone), String(ituZone), antPath, partnerEmail].filter(
          (v) => v.trim()
        ).length || undefined
    },
    {
      id: 'satellite',
      label: 'Satellite',
      dotVariant: fieldErrors.satName || fieldErrors.rxFreqMHz ? 'alert' : propMode === 'SAT' ? 'queued' : undefined
    },
    {
      id: 'qsl-notes',
      label: 'QSL & notes',
      dotVariant:
        qslSent === 'Q' || lotwQslSent === 'Q' || eqslQslSent === 'Q'
          ? 'queued'
          : qslSent === 'Y' || qslSent === 'R' || qslMsgSent.trim() || comment.trim() || notes.trim()
            ? 'worked'
            : undefined
    },
    {
      id: 'station',
      label: 'Station override'
    }
  ]);

  // Persist quick presets to localStorage.
  $effect(() => {
    if (typeof window === 'undefined') return;
    try {
      window.localStorage.setItem(PRESETS_STORAGE_KEY, JSON.stringify(presets));
    } catch {
      // Ignore storage quota or private mode errors.
    }
  });

  // Close presets popover on outside click.
  $effect(() => {
    if (!presetsOpen) return;
    function handlePointerDown(event) {
      if (presetsPopoverEl && !presetsPopoverEl.contains(event.target)) {
        presetsOpen = false;
      }
    }
    window.addEventListener('pointerdown', handlePointerDown);
    return () => {
      window.removeEventListener('pointerdown', handlePointerDown);
    };
  });

  // Escape closes the presets popover if open, otherwise clears the contact form.
  $effect(() => {
    function handleEscape(event) {
      if (event.key !== 'Escape') return;
      if (presetsOpen) {
        event.preventDefault();
        presetsOpen = false;
        return;
      }
      if (!submitting) {
        event.preventDefault();
        clearContact();
      }
    }
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  });

  function applyPreset(preset) {
    if (!preset) return;
    band = preset.band || '';
    freqMHz = preset.freqMHz || '';
    mode = preset.mode || '';
    submode = preset.submode || '';
    opTouched = true;
    propMode = preset.propMode || '';
    satName = preset.satName || '';
    satMode = preset.satMode || '';
    if (
      preset.stationLocationId &&
      Array.isArray(stationLocations) &&
      stationLocations.some((loc) => String(loc.id) === String(preset.stationLocationId))
    ) {
      stationLocationId = String(preset.stationLocationId);
    }
    fieldErrors = { ...fieldErrors, band: '', freqMHz: '', mode: '', satName: '' };
    presetsOpen = false;
  }

  function saveCurrentPreset() {
    const label =
      newPresetName.trim() ||
      [band, submode || mode, propMode === 'SAT' && satName ? satName : ''].filter(Boolean).join(' ');
    const entry = {
      id: `preset-${Date.now()}`,
      name: label,
      band,
      freqMHz: freqMHz.trim(),
      mode,
      submode,
      propMode,
      satName: propMode === 'SAT' ? satName.trim().toUpperCase() : '',
      satMode: propMode === 'SAT' ? satMode : '',
      stationLocationId: stationLocationId || ''
    };
    presets = [entry, ...presets];
    newPresetName = '';
  }

  function removePreset(id) {
    presets = presets.filter((item) => item.id !== id);
  }

  let anyPinned = $derived(
    pinnedFields.station ||
      pinnedFields.pota ||
      pinnedFields.sota ||
      pinnedFields.iota ||
      pinnedFields.wwff ||
      pinnedFields.dok ||
      pinnedFields.sig
  );

  // Focus callsign input on initial mount.
  $effect(() => {
    if (callInputEl) {
      callInputEl.focus();
    }
  });

  // Load recent QSOs, station map, and equipment catalogs whenever the active logbook changes.
  $effect(() => {
    const lbId = activeLogbook?.id || '';
    const controller = new AbortController();
    loadRecentQsos(lbId, controller.signal);
    loadMapContext(lbId, controller.signal);
    loadEquipment(lbId, controller.signal);
    return () => controller.abort();
  });

  // Debounced worked-before check against the active logbook when typing a callsign.
  $effect(() => {
    const lbId = activeLogbook?.id || '';
    const clean = cleanTypedCall;
    if (!lbId || clean.length < 3) {
      workedMatches = [];
      return;
    }

    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const data = await api.get(`/logbooks/${encodeURIComponent(lbId)}/qsos`, {
          query: { search: clean, limit: 25 },
          signal: controller.signal
        });
        if (!controller.signal.aborted) {
          workedMatches = Array.isArray(data?.items) ? data.items : [];
        }
      } catch (err) {
        if (err?.name === 'AbortError') return;
        workedMatches = [];
      }
    }, 260);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  });

  // Debounced LoTW / eQSL activity lookup.
  $effect(() => {
    const clean = cleanTypedCall;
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

  // Debounced SCP autocomplete and Hams of Note lookup.
  $effect(() => {
    const clean = cleanTypedCall;
    if (clean.length < 2) {
      scpSuggestions = [];
      hamsOfNote = [];
      return;
    }

    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const res = await api.get('/refdata/lookup', {
          query: { q: clean },
          signal: controller.signal
        });
        if (!controller.signal.aborted) {
          scpSuggestions = Array.isArray(res?.scp) ? res.scp : [];
          hamsOfNote = Array.isArray(res?.hams_of_note) ? res.hams_of_note : [];
        }
      } catch (err) {
        if (err?.name === 'AbortError') return;
        // Silently ignore refdata lookup failures.
      }
    }, 200);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  });

  // Live UTC ticker.
  $effect(() => {
    if (!liveUtc) return;
    const tickClock = () => {
      const now = utcParts();
      qsoDate = now.date;
      qsoTime = now.time;
    };
    tickClock();
    const timer = window.setInterval(tickClock, 1000);
    return () => window.clearInterval(timer);
  });

  // Keep stationLocationId synced to the active station (or active logbook's default location).
  $effect(() => {
    if (!Array.isArray(stationLocations) || stationLocations.length === 0) return;
    if (activeLocation?.id && stationLocations.some((loc) => String(loc.id) === String(activeLocation.id))) {
      stationLocationId = String(activeLocation.id);
      return;
    }
    const preferred =
      stationLocations.find((loc) => String(loc.id) === String(activeLogbook?.default_location_id)) ||
      stationLocations.find((loc) => String(loc.logbook_id) === String(activeLogbook?.id)) ||
      stationLocations[0];
    if (preferred && !stationLocations.some((loc) => String(loc.id) === String(stationLocationId))) {
      stationLocationId = String(preferred.id);
    }
  });

  // Sync radioSelection when the user switches Active Radio in the top bar.
  $effect(() => {
    const rid = activeRadio?.id ? String(activeRadio.id) : '';
    if (rid && (radios.length === 0 || radios.some((r) => String(r.id) === rid))) {
      radioSelection = rid;
      customMyRig = '';
    }
  });

  function applyLocationEquipmentDefaults(loc) {
    const preferredRadio = activeRadio?.id
      ? String(activeRadio.id)
      : loc?.default_radio_id
        ? String(loc.default_radio_id)
        : '';
    radioSelection =
      preferredRadio && (radios.length === 0 || radios.some((r) => String(r.id) === preferredRadio))
        ? preferredRadio
        : '';
    customMyRig = '';

    const defAntenna = loc?.default_antenna_id ? String(loc.default_antenna_id) : '';
    antennaSelection =
      defAntenna && (antennas.length === 0 || antennas.some((a) => String(a.id) === defAntenna))
        ? defAntenna
        : '';
    customMyAntenna = '';

    txPwr = Number(loc?.power_watts) > 0 ? String(loc.power_watts) : '';
  }

  // Pre-populate radio, antenna, and power from the selected station location unless manually overridden.
  $effect(() => {
    const loc = selectedLocation;
    const locId = loc?.id ? String(loc.id) : '';
    // Track equipment arrays so defaults re-bind cleanly once catalogs finish loading.
    const _rLen = radios.length;
    const _aLen = antennas.length;
    if (locId !== lastDefaultLocationId) {
      lastDefaultLocationId = locId;
      equipmentTouched = false;
      applyLocationEquipmentDefaults(loc);
    } else if (!equipmentTouched) {
      applyLocationEquipmentDefaults(loc);
    }
  });

  // Optional auto-lookup against /api/callbook/{call}.
  $effect(() => {
    const clean = cleanTypedCall;
    if (clean.length < 3) {
      liveCallbook = null;
      callbookError = '';
      callbookWarnings = [];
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

  async function loadRecentQsos(logbookId = activeLogbook?.id || '', signal = undefined) {
    if (!logbookId) {
      recentQsos = [];
      recentError = '';
      recentLoading = false;
      return;
    }
    recentLoading = true;
    recentError = '';
    try {
      const data = await api.get(`/logbooks/${encodeURIComponent(logbookId)}/qsos`, {
        query: { limit: 15 },
        signal
      });
      if (!signal?.aborted) {
        recentQsos = Array.isArray(data?.items) ? data.items : [];
        // Without CAT, pre-fill only the last frequency and mode from the most recent QSO when blank.
        if (!opTouched && !freqMHz && !band && !mode && recentQsos.length > 0) {
          const last = recentQsos[0];
          const lastFreq = last.freq_hz > 0 ? formatHzToMHz(last.freq_hz) : '';
          const lastBand = last.band || (last.freq_hz > 0 ? bandFromHz(last.freq_hz) : '');
          const lastMode = last.mode || '';
          const lastSubmode = last.submode || '';
          freqMHz = lastFreq;
          band = lastBand;
          mode = lastMode;
          submode = lastSubmode;
        }
      }
    } catch (err) {
      if (err?.name === 'AbortError') return;
      recentError = err instanceof Error ? err.message : 'Unable to load recent contacts.';
    } finally {
      if (!signal?.aborted) {
        recentLoading = false;
      }
    }
  }

  async function loadMapContext(logbookId = activeLogbook?.id || '', signal = undefined) {
    mapLoading = true;
    mapError = '';
    try {
      const data = await api.get('/map', {
        query: logbookId ? { logbook_id: logbookId } : undefined,
        signal
      });
      if (!signal?.aborted) {
        mapData = data;
      }
    } catch (err) {
      if (err?.name === 'AbortError') return;
      mapError = err instanceof Error ? err.message : 'Unable to load station map.';
    } finally {
      if (!signal?.aborted) {
        mapLoading = false;
      }
    }
  }

  async function loadEquipment(logbookId = activeLogbook?.id || '', signal = undefined) {
    const query = logbookId
      ? { logbook_id: logbookId, active_only: '1' }
      : { active_only: '1' };
    try {
      const [radiosRes, antennasRes] = await Promise.all([
        api.get('/radios', { query, signal }),
        api.get('/antennas', { query, signal })
      ]);
      if (!signal?.aborted) {
        radios = Array.isArray(radiosRes?.items) ? radiosRes.items : [];
        antennas = Array.isArray(antennasRes?.items) ? antennasRes.items : [];
      }
    } catch (err) {
      if (err?.name === 'AbortError') return;
      radios = [];
      antennas = [];
    }
  }

  function handleCallInput(event) {
    call = event.currentTarget.value.toUpperCase().replace(/\s+/g, '');
    if (liveCallbook && liveCallbook.query !== call.trim().toUpperCase()) {
      liveCallbook = null;
      callbookError = '';
      callbookWarnings = [];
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
    if (info.county && !county.trim()) county = info.county;
    if (info.country && !country.trim()) country = info.country;
    if (info.dxcc && !String(dxcc).trim()) dxcc = String(info.dxcc);
    if (info.cq_zone && !String(cqZone).trim()) cqZone = String(info.cq_zone);
    if (info.itu_zone && !String(ituZone).trim()) ituZone = String(info.itu_zone);
    if (info.iota && !iota.trim()) iota = info.iota;
    if (info.dok && !dok.trim()) dok = info.dok;
    if (info.email && !partnerEmail.trim()) partnerEmail = info.email;
    if (info.qsl_info && !qslVia.trim()) qslVia = info.qsl_info;
  }

  async function handleGridBlur() {
    const trimmed = grid.trim();
    if (trimmed.length < 4) return;
    const info = await lookupGrid(trimmed);
    if (!info) return;
    if (info.dxcc && !String(dxcc).trim()) dxcc = String(info.dxcc);
    if (info.cq_zone && !String(cqZone).trim()) cqZone = String(info.cq_zone);
    if (info.itu_zone && !String(ituZone).trim()) ituZone = String(info.itu_zone);
    if (info.state && !stateCode.trim()) stateCode = info.state;
    if (info.county && !county.trim()) county = info.county;
  }

  async function lookupCallbook(rawCall = call, { populate = true, signal = undefined } = {}) {
    const clean = String(rawCall || '').trim().toUpperCase();
    if (clean.length < 3) return;

    callbookLoading = true;
    callbookError = '';
    callbookWarnings = [];
    try {
      const data = await api.get(`/callbook/${encodeURIComponent(clean)}`, { signal });
      if (signal?.aborted) return;
      const fallback = demoMode ? lookupDemoCallbook(clean) : null;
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
        iota: data?.iota || '',
        dok: data?.dok || '',
        qsl_info: data?.qsl_info || '',
        source: data?.source || 'callbook',
        warnings: Array.isArray(data?.warnings) ? data.warnings.filter(Boolean) : []
      };
      liveCallbook = record;
      if (populate) {
        applyCallbookFields(record);
      }
    } catch (err) {
      if (err?.name === 'AbortError') return;
      liveCallbook = null;
      callbookWarnings =
        err instanceof ApiError && Array.isArray(err.data?.warnings)
          ? err.data.warnings.filter(Boolean)
          : [];
      if (err instanceof ApiError && err.status === 404) {
        callbookError = `No callbook record found for ${clean}.`;
      } else if (err instanceof ApiError && err.status === 503) {
        callbookError = 'Callbook providers are temporarily unavailable. Try again shortly.';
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

  function resetToUtcNow() {
    const now = utcParts();
    qsoDate = now.date;
    qsoTime = now.time;
    if (fieldErrors.qsoTime) {
      fieldErrors = { ...fieldErrors, qsoTime: '' };
    }
  }

  function handleBandChange(event) {
    const nextBand = event.currentTarget.value;
    band = nextBand;
    opTouched = true;
    const spec = BANDS.find((b) => b.name === nextBand);
    const currentHz = parseMHzToHz(freqMHz);
    if (currentHz && (!spec || currentHz < spec.minHz || currentHz > spec.maxHz)) {
      freqMHz = '';
    }
    if (fieldErrors.band) {
      fieldErrors = { ...fieldErrors, band: '' };
    }
  }

  function handleFreqInput(event) {
    freqMHz = event.currentTarget.value;
    opTouched = true;
    const hz = parseMHzToHz(freqMHz);
    if (hz) {
      const matchedBand = bandFromHz(hz);
      if (matchedBand) {
        band = matchedBand;
        if (fieldErrors.band) {
          fieldErrors = { ...fieldErrors, band: '' };
        }
      }
      if (fieldErrors.freqMHz) {
        fieldErrors = { ...fieldErrors, freqMHz: '' };
      }
    }
  }

  function handleRxFreqInput(event) {
    rxFreqMHz = event.currentTarget.value;
    const hz = parseMHzToHz(rxFreqMHz);
    if (hz) {
      const matchedBand = bandFromHz(hz);
      if (matchedBand) {
        rxBand = matchedBand;
      }
      if (fieldErrors.rxFreqMHz) {
        fieldErrors = { ...fieldErrors, rxFreqMHz: '' };
      }
    }
  }

  function handleModeChange(event) {
    const nextMode = event.currentTarget.value;
    mode = nextMode;
    opTouched = true;
    const entry = modeList.find((m) => m.mode === nextMode);
    submode = entry && entry.submodes.length > 0 ? entry.submodes[0] : '';
    if (fieldErrors.mode) {
      fieldErrors = { ...fieldErrors, mode: '' };
    }
  }

  function handleSubmodeChange(event) {
    submode = event.currentTarget.value;
    opTouched = true;
  }

  function handlePropModeChange(event) {
    propMode = event.currentTarget.value;
    if (propMode === 'SAT' && !satName) {
      satName = SATELLITES[0];
    }
  }

  function togglePinnedField(key) {
    pinnedFields = { ...pinnedFields, [key]: !pinnedFields[key] };
    try {
      window.localStorage.setItem(PINNED_STORAGE_KEY, JSON.stringify(pinnedFields));
    } catch {
      // Ignore storage quota errors.
    }
  }

  function hasPinnedValue(key) {
    switch (key) {
      case 'pota':
        return Boolean(potaRef.trim());
      case 'sota':
        return Boolean(sotaRef.trim());
      case 'iota':
        return Boolean(iota.trim());
      case 'wwff':
        return Boolean(wwffRef.trim());
      case 'dok':
        return Boolean(dok.trim());
      case 'sig':
        return Boolean(sig.trim() || sigInfo.trim());
      default:
        return false;
    }
  }

  function validateForm() {
    const errors = {};
    const cleanCall = call.trim().toUpperCase();
    if (!cleanCall) {
      errors.call = 'Enter the contacted station callsign.';
    } else if (!/^[A-Z0-9/]{3,20}$/.test(cleanCall)) {
      errors.call = 'Use letters, digits, and optional / modifiers (3 to 20 characters).';
    }

    let parsedHz = 0;
    if (freqMHz.trim()) {
      const hz = parseMHzToHz(freqMHz);
      if (hz === null || hz <= 0) {
        errors.freqMHz = 'Enter a valid frequency in MHz, such as 14.074 or 7.0245.';
      } else {
        parsedHz = hz;
        if (!band) {
          const matchedBand = bandFromHz(hz);
          if (matchedBand) {
            band = matchedBand;
          }
        }
      }
    }

    if (!band) {
      errors.band = 'Select a band or enter a frequency.';
    }

    if (!mode) {
      errors.mode = 'Select a mode.';
    }

    let parsedRxHz = 0;
    if (rxFreqMHz.trim()) {
      const rxHz = parseMHzToHz(rxFreqMHz);
      if (rxHz === null || rxHz <= 0) {
        errors.rxFreqMHz = 'Enter a valid RX frequency in MHz, or leave blank.';
      } else {
        parsedRxHz = rxHz;
      }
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
    return { valid: Object.keys(errors).length === 0, parsedHz, parsedRxHz };
  }

  function buildUtcIso() {
    if (liveUtc) {
      return new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
    }
    const timeNormalized = qsoTime.length === 5 ? `${qsoTime}:00` : qsoTime;
    return `${qsoDate}T${timeNormalized}Z`;
  }

  function buildUtcEndIso() {
    const trimmed = qsoEndTime.trim();
    if (!trimmed) return null;
    if (!/^\d{2}:\d{2}(:\d{2})?$/.test(trimmed)) return null;
    const endNormalized = trimmed.length === 5 ? `${trimmed}:00` : trimmed;
    const baseDate = liveUtc ? new Date().toISOString().slice(0, 10) : qsoDate;
    return `${baseDate}T${endNormalized}Z`;
  }

  async function focusCallsignInput() {
    await tick();
    callInputEl?.focus();
  }

  function resetContactFields() {
    call = '';
    rstSent = '';
    rstRcvd = '';
    operatorName = '';
    qth = '';
    grid = '';
    country = '';
    dxcc = '';
    cqZone = '';
    ituZone = '';
    stateCode = '';
    county = '';
    iota = '';
    sotaRef = '';
    potaRef = '';
    wwffRef = '';
    dok = '';
    sig = '';
    sigInfo = '';
    antPath = '';
    partnerEmail = '';
    antAz = '';
    antEl = '';
    qsoEndTime = '';
    qslVia = '';
    qslMsgSent = '';
    comment = '';
    notes = '';
    liveCallbook = null;
    callbookError = '';
    callbookWarnings = [];
    workedMatches = [];
    fieldErrors = {};
  }

  async function handleSubmit(event) {
    event.preventDefault();
    submitError = '';
    submitSuccess = '';

    const { valid, parsedHz, parsedRxHz } = validateForm();
    if (!valid) {
      submitError = 'Fix the highlighted fields before saving the contact.';
      if (fieldErrors.call) {
        await focusCallsignInput();
      } else if (fieldErrors.qsoTime) {
        await tick();
        document.getElementById('qso-time')?.focus();
      } else if (fieldErrors.freqMHz) {
        await tick();
        document.getElementById('qso-freq')?.focus();
      } else if (fieldErrors.band) {
        await tick();
        document.getElementById('qso-band')?.focus();
      } else if (fieldErrors.mode) {
        await tick();
        document.getElementById('qso-mode')?.focus();
      } else if (fieldErrors.satName || fieldErrors.rxFreqMHz) {
        activeTab = 'satellite';
      }
      return;
    }

    if (!activeLogbook?.id) {
      submitError = 'Select or create a logbook before logging a contact.';
      return;
    }

    const preview = demoMode
      ? callbookPreview
      : liveCallbook && liveCallbook.query === cleanTypedCall
        ? liveCallbook
        : null;
    const resolvedRadioId =
      radioSelection && radioSelection !== '__custom__' ? radioSelection : null;
    const resolvedAntennaId =
      antennaSelection && antennaSelection !== '__custom__' ? antennaSelection : null;
    const extraAdif = {};
    if (sig.trim()) extraAdif.SIG = sig.trim().toUpperCase();
    if (sigInfo.trim()) extraAdif.SIG_INFO = sigInfo.trim();
    if (antPath) extraAdif.ANT_PATH = antPath;
    if (partnerEmail.trim()) extraAdif.EMAIL = partnerEmail.trim();
    if (antAz.trim()) extraAdif.ANT_AZ = antAz.trim();
    if (antEl.trim()) extraAdif.ANT_EL = antEl.trim();

    const payload = {
      station_location_id: stationLocationId || selectedLocation?.id || '',
      explicit_equipment: true,
      radio_id: resolvedRadioId,
      my_rig: effectiveMyRig,
      antenna_id: resolvedAntennaId,
      my_antenna: effectiveMyAntenna,
      tx_pwr: effectiveTxPwr,
      call: call.trim().toUpperCase(),
      qso_start: buildUtcIso(),
      qso_end: buildUtcEndIso(),
      band,
      freq_hz: parsedHz,
      rx_band: rxBand,
      rx_freq_hz: parsedRxHz,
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
      cq_zone: Number(cqZone) || preview?.cq_zone || 0,
      itu_zone: Number(ituZone) || preview?.itu_zone || 0,
      state: stateCode.trim().toUpperCase(),
      county: county.trim(),
      iota: iota.trim().toUpperCase(),
      sota_ref: sotaRef.trim().toUpperCase(),
      pota_ref: potaRef.trim().toUpperCase(),
      wwff_ref: wwffRef.trim().toUpperCase(),
      dok: dok.trim().toUpperCase(),
      prop_mode: propMode,
      sat_name: propMode === 'SAT' ? satName.trim().toUpperCase() : '',
      sat_mode: propMode === 'SAT' ? satMode : '',
      operator: effectiveOperator,
      qsl_sent: qslSent,
      qsl_sent_via: qslSentVia,
      qsl_via: qslVia.trim(),
      qsl_msg_sent: qslMsgSent.trim().slice(0, QSL_MSG_MAX_LEN),
      lotw_qsl_sent: lotwQslSent,
      eqsl_qsl_sent: eqslQslSent,
      comment: comment.trim(),
      notes: notes.trim(),
      extra_adif: Object.keys(extraAdif).length > 0 ? extraAdif : undefined
    };

    submitting = true;
    try {
      const res = await api.post(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos`,
        payload
      );
      const saved = res?.qso || { ...payload, id: `local-${Date.now()}` };
      const action = res?.action || 'added';
      if (action === 'merged') {
        submitSuccess = `Merged new details into existing QSO with ${saved.call} on ${saved.band} ${saved.submode || saved.mode}.`;
      } else if (action === 'skipped') {
        submitSuccess = `Duplicate QSO with ${saved.call} on ${saved.band} ${saved.submode || saved.mode} already exists; no fields changed.`;
      } else {
        const freqSuffix = saved.freq_hz > 0 ? ` (${formatHzToMHz(saved.freq_hz)} MHz)` : '';
        submitSuccess = `Logged ${saved.call} on ${saved.band} ${saved.submode || saved.mode}${freqSuffix}.`;
      }
      saveStoredLastOp({
        freqMHz: saved.freq_hz > 0 ? formatHzToMHz(saved.freq_hz) : freqMHz.trim(),
        band: saved.band || band,
        mode: saved.mode || mode,
        submode: saved.submode || submode
      });
      recentQsos = [saved, ...recentQsos.filter((item) => item.id !== saved.id)].slice(0, 15);
      resetContactFields();
      await Promise.allSettled([
        loadRecentQsos(activeLogbook.id),
        loadMapContext(activeLogbook.id)
      ]);
      await focusCallsignInput();
    } catch (err) {
      submitError = err instanceof Error
        ? err.message
        : 'Could not save the contact. Check your connection and try again.';
    } finally {
      submitting = false;
    }
  }

  async function clearContact() {
    resetContactFields();
    submitError = '';
    submitSuccess = '';
    await focusCallsignInput();
  }

  async function resetForm() {
    resetContactFields();
    band = '';
    freqMHz = '';
    rxBand = '';
    rxFreqMHz = '';
    mode = '';
    submode = '';
    opTouched = true;
    propMode = '';
    satName = '';
    satMode = '';
    operatorOverride = '';
    qslSent = 'N';
    qslSentVia = '';
    lotwQslSent = 'N';
    eqslQslSent = 'N';
    equipmentTouched = false;
    applyLocationEquipmentDefaults(selectedLocation);
    submitError = '';
    submitSuccess = '';
    await focusCallsignInput();
  }
</script>

<div class="flex flex-col gap-4">
  <!-- Compact page header -->
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Log QSO</h1>
      <p class="text-sm text-muted">
        Station <span class="mono font-semibold text-ink">{effectiveStationCallsign}</span>
        {#if isClubOperating}
          <span class="ml-1.5">
            Operator <span class="mono font-semibold text-ink">{effectiveOperator}</span>
          </span>
        {/if}
        {#if selectedLocationGrid}
          <span class="ml-1.5 mono text-xs text-muted">{selectedLocationGrid}</span>
        {/if}
      </p>
      {#if isClubOperating}
        <StatusBadge variant="queued" label="Club station" />
      {/if}
    </div>

    <div
      class="inline-flex items-center gap-1 p-0.5 rounded-md border border-border bg-subtle"
      role="group"
      aria-label="Time entry mode"
    >
      <button
        type="button"
        class="px-2.5 py-1 rounded text-xs font-medium cursor-pointer border-0 transition-colors {liveUtc
          ? 'bg-accent text-accent-contrast shadow-[var(--shadow-sm)]'
          : 'bg-transparent text-muted hover:text-ink'}"
        aria-pressed={liveUtc}
        onclick={() => (liveUtc = true)}
      >
        Live UTC
      </button>
      <button
        type="button"
        class="px-2.5 py-1 rounded text-xs font-medium cursor-pointer border-0 transition-colors {!liveUtc
          ? 'bg-accent text-accent-contrast shadow-[var(--shadow-sm)]'
          : 'bg-transparent text-muted hover:text-ink'}"
        aria-pressed={!liveUtc}
        onclick={() => (liveUtc = false)}
      >
        Post-QSO
      </button>
    </div>
  </div>

  <!-- 5/7 Wavelog-style responsive workbench -->
  <div class="grid grid-cols-1 xl:grid-cols-12 gap-4 items-start">
    <!-- Left column (5/12): Pinned Core QSO + Sub-tabbed Secondary Details -->
    <form
      class="card xl:col-span-5 flex flex-col"
      onsubmit={handleSubmit}
      novalidate
      aria-label="Log a new QSO"
    >
      <div class="px-4 py-2 bg-subtle border-b border-border-muted rounded-t-[10px] flex items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0">
          <h2 class="text-sm font-semibold text-ink m-0 truncate">Contact entry</h2>
        </div>

        <div bind:this={presetsPopoverEl} class="relative ml-auto shrink-0">
          <button
            type="button"
            class="btn btn-sm inline-flex items-center gap-1"
            aria-expanded={presetsOpen}
            aria-controls="qso-presets-popover"
            title="Quick band and mode presets"
            onclick={() => (presetsOpen = !presetsOpen)}
          >
            <Star class="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
            <span>Presets</span>
          </button>

          {#if presetsOpen}
            <div
              id="qso-presets-popover"
              role="region"
              aria-label="Quick presets"
              class="absolute right-0 top-full mt-1.5 z-30 w-72 rounded-[10px] border border-border bg-surface shadow-[var(--shadow-lg)] p-3 flex flex-col gap-2.5"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="text-xs font-semibold text-ink">Quick presets</span>
                <span class="text-[11px] text-muted mono">{presets.length} saved</span>
              </div>

              {#if presets.length === 0}
                <p class="text-xs text-muted py-1">No presets saved yet.</p>
              {:else}
                <ul class="list-none m-0 p-0 flex flex-col gap-1 max-h-48 overflow-y-auto">
                  {#each presets as preset (preset.id)}
                    <li class="flex items-center gap-1">
                      <button
                        type="button"
                        class="flex-1 min-w-0 text-left px-2 py-1.5 rounded-md border border-transparent hover:border-border hover:bg-subtle bg-transparent cursor-pointer flex items-center justify-between gap-2 transition-colors"
                        onclick={() => applyPreset(preset)}
                      >
                        <span class="text-xs font-semibold text-ink truncate">{preset.name}</span>
                        <span class="text-[11px] mono text-muted shrink-0">
                          {preset.freqMHz || preset.band} {preset.submode || preset.mode}
                        </span>
                      </button>
                      <button
                        type="button"
                        class="btn btn-ghost btn-icon w-6 h-6 text-muted hover:text-alert shrink-0"
                        aria-label={`Remove preset ${preset.name}`}
                        title="Remove preset"
                        onclick={() => removePreset(preset.id)}
                      >
                        <X class="w-3 h-3" aria-hidden="true" />
                      </button>
                    </li>
                  {/each}
                </ul>
              {/if}

              <div class="pt-2 border-t border-border-muted flex items-center gap-1.5">
                <input
                  type="text"
                  class="input text-xs py-1 px-2 flex-1 min-w-0"
                  placeholder={[band, submode || mode].filter(Boolean).join(' ') || 'Preset name'}
                  aria-label="New preset name"
                  bind:value={newPresetName}
                  onkeydown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      saveCurrentPreset();
                    }
                  }}
                />
                <button
                  type="button"
                  class="btn btn-primary btn-sm shrink-0"
                  onclick={saveCurrentPreset}
                >
                  Save current
                </button>
              </div>
            </div>
          {/if}
        </div>
      </div>

      <!-- Pinned core QSO fields (always visible regardless of active sub-tab) -->
      <div class="p-4 flex flex-col gap-3">
        <!-- Callsign + inline Lookup + Auto -->
        <div class="field">
          <div class="flex items-center justify-between gap-2">
            <label for="qso-call">Callsign</label>
            <label class="inline-flex items-center gap-1.5 text-xs font-medium text-muted cursor-pointer select-none">
              <input
                type="checkbox"
                class="accent-[var(--accent)]"
                bind:checked={autoLookup}
              />
              <span>Auto</span>
            </label>
          </div>
          <div class="flex items-stretch gap-2">
            <input
              bind:this={callInputEl}
              id="qso-call"
              name="call"
              type="text"
              list="qso-call-scp"
              class="input mono text-lg font-bold tracking-wider uppercase flex-1 min-w-0"
              placeholder="VK2BKM"
              autocomplete="off"
              spellcheck="false"
              value={call}
              oninput={handleCallInput}
              aria-invalid={fieldErrors.call ? 'true' : undefined}
              aria-describedby={fieldErrors.call ? 'qso-call-err' : 'qso-call-feedback'}
              required
            />
            <datalist id="qso-call-scp">
              {#each scpSuggestions as suggestion (suggestion)}
                <option value={suggestion}></option>
              {/each}
            </datalist>
            <button
              type="button"
              class="btn shrink-0"
              onclick={() => lookupCallbook(call, { populate: true })}
              disabled={cleanTypedCall.length < 3 || callbookLoading}
            >
              {callbookLoading ? 'Looking up...' : 'Lookup'}
            </button>
          </div>
          {#if fieldErrors.call}
            <span id="qso-call-err" class="field-error">{fieldErrors.call}</span>
          {/if}

          <!-- Fixed-height micro-feedback strip (zero layout shift) -->
          <div
            id="qso-call-feedback"
            aria-live="polite"
            class="min-h-[32px] px-2.5 py-1 rounded-md border border-border-muted bg-subtle flex flex-wrap items-center justify-between gap-2 text-xs"
          >
            {#if cleanTypedCall.length >= 3}
              {@const shownDxcc = Number(dxcc) || callbookPreview?.dxcc || 0}
              {@const shownCq = Number(cqZone) || callbookPreview?.cq_zone || 0}
              {@const shownItu = Number(ituZone) || callbookPreview?.itu_zone || 0}
              <div class="inline-flex flex-wrap items-center gap-1.5 min-w-0">
                {#if callbookPreview}
                  <FlagIcon code={callbookPreview.country_code} name={callbookPreview.country} />
                  <span class="font-medium text-ink truncate">
                    {callbookPreview.country || 'Unknown entity'}
                  </span>
                {:else}
                  <span class="font-medium text-muted truncate">
                    {callbookLoading ? 'Looking up callbook...' : cleanTypedCall}
                  </span>
                {/if}
                {#if shownDxcc || shownCq || shownItu}
                  <span class="mono text-[11px] text-muted whitespace-nowrap">
                    {#if shownDxcc}DXCC {shownDxcc}{/if}{#if shownCq}{shownDxcc ? ' / ' : ''}CQ {shownCq}{/if}{#if shownItu}{shownDxcc || shownCq ? ' / ' : ''}ITU {shownItu}{/if}
                  </span>
                {/if}
                {#if exactWorkedRows.length > 0}
                  <span class="px-1.5 py-0.5 rounded bg-worked-bg text-worked border border-worked/30 font-semibold whitespace-nowrap">
                    Worked {exactWorkedRows.length}x
                  </span>
                {:else}
                  <span class="px-1.5 py-0.5 rounded bg-confirmed-bg text-confirmed border border-confirmed/30 font-semibold whitespace-nowrap">
                    New call
                  </span>
                {/if}
              </div>
              <div class="inline-flex items-center gap-1.5 shrink-0">
                <ActivityIndicator service="LoTW" lastSeen={activityForCall.lotw_last_upload} />
                <ActivityIndicator service="eQSL" lastSeen={activityForCall.eqsl_last_upload} ag={Boolean(activityForCall.eqsl_ag)} />
              </div>
            {:else}
              <span class="text-muted">
                Enter callsign for DXCC entity, worked history, and QSL activity.
              </span>
            {/if}
          </div>

          {#if hamsOfNote.length > 0}
            <div
              class="px-2.5 py-1.5 rounded-md border border-confirmed/35 bg-confirmed-bg/50 flex flex-col gap-1 text-xs"
              role="status"
              aria-live="polite"
            >
              {#each hamsOfNote as note (`${note.call}|${note.description}`)}
                <div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
                  <span class="px-1.5 py-0.5 rounded bg-confirmed-bg text-confirmed border border-confirmed/30 font-semibold whitespace-nowrap">
                    Ham of note
                  </span>
                  <span class="text-ink">{note.description}</span>
                  {#if note.link_url}
                    <a
                      href={note.link_url}
                      target="_blank"
                      rel="noopener noreferrer"
                      class="text-accent hover:underline"
                    >
                      {note.link_name || 'Details'}
                    </a>
                  {/if}
                </div>
              {/each}
            </div>
          {/if}
        </div>

            <!-- UTC Date, Start Time, and optional End Time -->
            <div class="grid {liveUtc ? 'grid-cols-2' : 'grid-cols-1 sm:grid-cols-3'} gap-2.5">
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
                <div class="flex items-center justify-between gap-2">
                  <label for="qso-time">{liveUtc ? 'UTC time' : 'Time on'}</label>
                  {#if !liveUtc}
                    <button
                      type="button"
                      class="text-xs font-medium text-accent hover:text-accent-hover bg-transparent border-0 p-0 cursor-pointer"
                      onclick={resetToUtcNow}
                    >
                      Now
                    </button>
                  {/if}
                </div>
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
              </div>

              {#if !liveUtc}
                <div class="field">
                  <label for="qso-time-off">Time off</label>
                  <input
                    id="qso-time-off"
                    name="qso_end_time"
                    type="text"
                    class="input mono"
                    placeholder="Optional"
                    bind:value={qsoEndTime}
                  />
                </div>
              {/if}
            </div>
            {#if fieldErrors.qsoTime}
              <span class="field-error -mt-2">{fieldErrors.qsoTime}</span>
            {/if}

            <!-- Frequency, Band, Mode, Submode -->
            <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
              <div class="field">
                <label for="qso-freq">Freq (MHz)</label>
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
                />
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
                  <option value="">Select band</option>
                  {#each BAND_GROUPS as group}
                    <optgroup label={group.label}>
                      {#each group.bands as item}
                        <option value={item.name}>{item.name}</option>
                      {/each}
                    </optgroup>
                  {/each}
                </select>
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
                  <option value="">Select mode</option>
                  {#each modeList as item}
                    <option value={item.mode}>{item.mode}</option>
                  {/each}
                </select>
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
            {#if fieldErrors.freqMHz}
              <span id="qso-freq-err" class="field-error -mt-2">{fieldErrors.freqMHz}</span>
            {:else if fieldErrors.band}
              <span class="field-error -mt-2">{fieldErrors.band}</span>
            {:else if fieldErrors.mode}
              <span class="field-error -mt-2">{fieldErrors.mode}</span>
            {/if}

            <!-- RST Sent & RST Rcvd -->
            <div class="grid grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-rst-sent">RST sent</label>
                <input
                  id="qso-rst-sent"
                  name="rst_sent"
                  type="text"
                  class="input mono"
                  placeholder={mode ? defaultRst(mode, submode, propMode) : ''}
                  bind:value={rstSent}
                />
              </div>

              <div class="field">
                <label for="qso-rst-rcvd">RST rcvd</label>
                <input
                  id="qso-rst-rcvd"
                  name="rst_rcvd"
                  type="text"
                  class="input mono"
                  placeholder={mode ? defaultRst(mode, submode, propMode) : ''}
                  bind:value={rstRcvd}
                />
              </div>
            </div>

            <!-- Name & QTH -->
            <div class="grid grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-name">Name</label>
                <input
                  id="qso-name"
                  name="name"
                  type="text"
                  class="input"
                  placeholder="Operator"
                  bind:value={operatorName}
                />
              </div>

              <div class="field">
                <label for="qso-qth-main">QTH</label>
                <input
                  id="qso-qth-main"
                  name="qth_main"
                  type="text"
                  class="input"
                  placeholder="City or town"
                  bind:value={qth}
                />
              </div>
            </div>

            <!-- Gridsquare & Comment -->
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-grid">Gridsquare</label>
                <input
                  id="qso-grid"
                  name="grid"
                  type="text"
                  class="input mono uppercase"
                  placeholder="EN34"
                  aria-describedby="locator_info"
                  bind:value={grid}
                  onblur={handleGridBlur}
                />
              </div>

              <div class="field">
                <label for="qso-comment-main">Comment</label>
                <input
                  id="qso-comment-main"
                  name="comment_main"
                  type="text"
                  class="input"
                  placeholder="Optional QSO remarks"
                  bind:value={comment}
                />
              </div>
            </div>

            <!-- Fixed-height live distance & bearing slot (zero layout shift) -->
            <div
              id="locator_info"
              aria-live="polite"
              class="min-h-5 -mt-1.5 text-xs mono text-muted flex flex-wrap items-center gap-x-3 gap-y-0.5"
            >
              {#if locatorInfo}
                <span class="font-semibold text-ink">{formatDistance(locatorInfo.distanceKm, displayPrefs?.units)}</span>
                <span>SP {locatorInfo.shortPathDeg}°</span>
                <span>LP {locatorInfo.longPathDeg}°</span>
                {#if selectedLocationGrid || mapHome?.grid}
                  <span class="text-muted">from {selectedLocationGrid || mapHome?.grid}</span>
                {/if}
              {:else if grid.trim().length > 0 && !(selectedLocationGrid || mapHome?.grid)}
                <span>Set a station gridsquare to compute distance and bearing.</span>
              {/if}
            </div>

            <!-- Award & reference field toggles -->
            <div class="pt-2 border-t border-border-muted flex flex-col gap-2">
              <div class="flex flex-wrap items-center gap-1.5">
                <span class="text-xs text-muted mr-1">Fields:</span>
                {#each PINNABLE_FIELDS as item}
                  {@const isPinned = pinnedFields[item.key]}
                  {@const hasVal = hasPinnedValue(item.key)}
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 px-2 py-0.5 rounded border text-xs font-medium cursor-pointer transition-colors {isPinned
                      ? 'bg-confirmed-bg border-confirmed text-confirmed'
                      : 'bg-subtle border-border text-muted hover:text-ink'}"
                    aria-pressed={isPinned}
                    onclick={() => togglePinnedField(item.key)}
                  >
                    <span>{item.label}</span>
                    {#if !isPinned && hasVal}
                      <span class="w-1.5 h-1.5 rounded-full bg-confirmed" aria-hidden="true"></span>
                    {/if}
                  </button>
                {/each}
              </div>

              {#if anyPinned}
                <div class="grid grid-cols-2 gap-2.5">
                  {#if pinnedFields.station}
                    <div class="field col-span-2">
                      <label for="qso-pin-station">Station location</label>
                      <select
                        id="qso-pin-station"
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
                  {/if}
                  {#if pinnedFields.pota}
                    <div class="field">
                      <label for="qso-pin-pota">POTA reference</label>
                      <AwardRefInput
                        id="qso-pin-pota"
                        name="pota_ref"
                        program="pota"
                        placeholder="US-2485"
                        bind:value={potaRef}
                      />
                    </div>
                  {/if}
                  {#if pinnedFields.sota}
                    <div class="field">
                      <label for="qso-pin-sota">SOTA reference</label>
                      <AwardRefInput
                        id="qso-pin-sota"
                        name="sota_ref"
                        program="sota"
                        placeholder="W0C/FR-004"
                        bind:value={sotaRef}
                      />
                    </div>
                  {/if}
                  {#if pinnedFields.iota}
                    <div class="field">
                      <label for="qso-pin-iota">IOTA reference</label>
                      <AwardRefInput
                        id="qso-pin-iota"
                        name="iota"
                        program="iota"
                        placeholder="NA-099"
                        bind:value={iota}
                      />
                    </div>
                  {/if}
                  {#if pinnedFields.wwff}
                    <div class="field">
                      <label for="qso-pin-wwff">WWFF reference</label>
                      <AwardRefInput
                        id="qso-pin-wwff"
                        name="wwff_ref"
                        program="wwff"
                        placeholder="KFF-2485"
                        bind:value={wwffRef}
                      />
                    </div>
                  {/if}
                  {#if pinnedFields.dok}
                    <div class="field">
                      <label for="qso-pin-dok">DOK</label>
                      <input
                        id="qso-pin-dok"
                        name="dok"
                        type="text"
                        class="input mono uppercase"
                        placeholder="B12"
                        bind:value={dok}
                      />
                    </div>
                  {/if}
                  {#if pinnedFields.sig}
                    <div class="field">
                      <label for="qso-pin-sig">SIG</label>
                      <input
                        id="qso-pin-sig"
                        name="sig"
                        type="text"
                        class="input mono uppercase"
                        placeholder="GMA / BOTA"
                        bind:value={sig}
                      />
                    </div>
                    <div class="field">
                      <label for="qso-pin-sig-info">SIG info</label>
                      <input
                        id="qso-pin-sig-info"
                        name="sig_info"
                        type="text"
                        class="input"
                        placeholder="Reference or details"
                        bind:value={sigInfo}
                      />
                    </div>
                  {/if}
                </div>
              {/if}
            </div>
      </div>

      <!-- Secondary sub-tabs below pinned core QSO fields -->
      <div class="px-4 pt-2 bg-subtle border-t border-border-muted">
        <TabBar
          tabs={entryTabs}
          active={activeTab}
          compact={true}
          ariaLabel="Additional QSO details"
          onSelect={(id) => (activeTab = id)}
        />
      </div>

      <div class="p-4 flex flex-col gap-3">
        {#if activeTab === 'station'}
          <div id="panel-station" role="tabpanel" aria-labelledby="tab-station" class="flex flex-col gap-3">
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
              <span class="field-hint">
                Snapshotted onto this QSO at log time so later location edits never rewrite history.
              </span>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-radio">Saved radio preset</label>
                <select
                  id="qso-radio"
                  name="radio_id"
                  class="select"
                  value={radioSelection}
                  onchange={(event) => {
                    const next = event.currentTarget.value;
                    radioSelection = next;
                    if (next && next !== '__custom__') {
                      const found = radios.find((r) => String(r.id) === next);
                      customMyRig = found?.name || '';
                    } else if (!next) {
                      customMyRig = '';
                    }
                    equipmentTouched = true;
                  }}
                >
                  <option value="">None</option>
                  {#if clubRadios.length > 0}
                    <optgroup label="Club gear">
                      {#each clubRadios as r (r.id)}
                        <option value={String(r.id)}>{r.name}</option>
                      {/each}
                    </optgroup>
                  {/if}
                  {#if personalRadios.length > 0}
                    <optgroup label="Personal gear">
                      {#each personalRadios as r (r.id)}
                        <option value={String(r.id)}>{r.name}</option>
                      {/each}
                    </optgroup>
                  {/if}
                  <option value="__custom__">Custom / borrowed...</option>
                </select>
              </div>

              <div class="field">
                <label for="qso-custom-rig">Radio (MY_RIG)</label>
                <input
                  id="qso-custom-rig"
                  name="my_rig"
                  type="text"
                  class="input"
                  maxlength="128"
                  placeholder="Any rig (e.g. borrowed FT-991A)"
                  value={radioSelection === '__custom__' ? customMyRig : selectedRadio?.name || customMyRig}
                  oninput={(event) => {
                    customMyRig = event.currentTarget.value;
                    radioSelection = customMyRig.trim() ? '__custom__' : '';
                    equipmentTouched = true;
                  }}
                />
              </div>

              <div class="field">
                <label for="qso-antenna">Saved antenna preset</label>
                <select
                  id="qso-antenna"
                  name="antenna_id"
                  class="select"
                  value={antennaSelection}
                  onchange={(event) => {
                    const next = event.currentTarget.value;
                    antennaSelection = next;
                    if (next && next !== '__custom__') {
                      const found = antennas.find((a) => String(a.id) === next);
                      customMyAntenna = found?.name || '';
                    } else if (!next) {
                      customMyAntenna = '';
                    }
                    equipmentTouched = true;
                  }}
                >
                  <option value="">None</option>
                  {#if clubAntennas.length > 0}
                    <optgroup label="Club gear">
                      {#each clubAntennas as a (a.id)}
                        <option value={String(a.id)}>{a.name}</option>
                      {/each}
                    </optgroup>
                  {/if}
                  {#if personalAntennas.length > 0}
                    <optgroup label="Personal gear">
                      {#each personalAntennas as a (a.id)}
                        <option value={String(a.id)}>{a.name}</option>
                      {/each}
                    </optgroup>
                  {/if}
                  <option value="__custom__">Custom / borrowed...</option>
                </select>
              </div>

              <div class="field">
                <label for="qso-custom-antenna">Antenna (MY_ANTENNA)</label>
                <input
                  id="qso-custom-antenna"
                  name="my_antenna"
                  type="text"
                  class="input"
                  maxlength="128"
                  placeholder="Any antenna (e.g. club 3-el Yagi)"
                  value={antennaSelection === '__custom__' ? customMyAntenna : selectedAntenna?.name || customMyAntenna}
                  oninput={(event) => {
                    customMyAntenna = event.currentTarget.value;
                    antennaSelection = customMyAntenna.trim() ? '__custom__' : '';
                    equipmentTouched = true;
                  }}
                />
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-tx-pwr">Power (W)</label>
                <input
                  id="qso-tx-pwr"
                  name="tx_pwr"
                  type="number"
                  step="any"
                  min="0"
                  class="input mono"
                  placeholder="100"
                  value={txPwr}
                  oninput={(event) => {
                    txPwr = event.currentTarget.value;
                    equipmentTouched = true;
                  }}
                />
              </div>

              <div class="field">
                <label for="qso-operator-override">Operator callsign</label>
                <input
                  id="qso-operator-override"
                  name="operator"
                  type="text"
                  class="input mono uppercase"
                  placeholder={operatorCallsign || effectiveStationCallsign}
                  bind:value={operatorOverride}
                />
              </div>
            </div>

            <div class="grid grid-cols-2 gap-2.5 pt-2 border-t border-border-muted">
              <div class="field">
                <label for="qso-station-rx-band">RX band (split / cross-band)</label>
                <select id="qso-station-rx-band" class="select mono" bind:value={rxBand}>
                  <option value="">Same as TX</option>
                  {#each BAND_GROUPS as group}
                    <optgroup label={group.label}>
                      {#each group.bands as item}
                        <option value={item.name}>{item.name}</option>
                      {/each}
                    </optgroup>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="qso-station-rx-freq">RX frequency (MHz)</label>
                <input
                  id="qso-station-rx-freq"
                  type="text"
                  inputmode="decimal"
                  class="input mono"
                  placeholder="Optional"
                  value={rxFreqMHz}
                  oninput={handleRxFreqInput}
                />
              </div>
            </div>

            <div class="rounded-md border border-border-muted bg-subtle p-3">
              <div class="text-xs font-semibold text-muted mb-2">
                Station snapshot preview (MY_* ADIF fields)
              </div>
              <dl class="m-0 grid grid-cols-2 gap-x-4 gap-y-2 text-sm">
                <div class="flex flex-col">
                  <dt class="text-xs text-muted">Station callsign</dt>
                  <dd class="m-0 mono font-semibold text-ink">{effectiveStationCallsign}</dd>
                </div>
                <div class="flex flex-col">
                  <dt class="text-xs text-muted">Operator</dt>
                  <dd class="m-0 mono font-semibold text-ink">{effectiveOperator}</dd>
                </div>
                <div class="flex flex-col">
                  <dt class="text-xs text-muted">My gridsquare</dt>
                  <dd class="m-0 mono text-ink">{selectedLocationGrid || '--'}</dd>
                </div>
                <div class="flex flex-col">
                  <dt class="text-xs text-muted">My state</dt>
                  <dd class="m-0 mono text-ink">{selectedLocationState || '--'}</dd>
                </div>
                <div class="flex flex-col">
                  <dt class="text-xs text-muted">My POTA</dt>
                  <dd class="m-0 mono text-ink">{selectedLocationPota || '--'}</dd>
                </div>
                <div class="flex flex-col">
                  <dt class="text-xs text-muted">My SOTA</dt>
                  <dd class="m-0 mono text-ink">{selectedLocationSota || '--'}</dd>
                </div>
                {#if selectedLocationIota}
                  <div class="flex flex-col">
                    <dt class="text-xs text-muted">My IOTA</dt>
                    <dd class="m-0 mono text-ink">{selectedLocationIota}</dd>
                  </div>
                {/if}
                {#if selectedLocationWwff}
                  <div class="flex flex-col">
                    <dt class="text-xs text-muted">My WWFF</dt>
                    <dd class="m-0 mono text-ink">{selectedLocationWwff}</dd>
                  </div>
                {/if}
                {#if effectiveMyRig}
                  <div class="flex flex-col">
                    <dt class="text-xs text-muted">Radio (MY_RIG)</dt>
                    <dd class="m-0 text-ink">{effectiveMyRig}</dd>
                  </div>
                {/if}
                {#if effectiveMyAntenna}
                  <div class="flex flex-col">
                    <dt class="text-xs text-muted">Antenna (MY_ANTENNA)</dt>
                    <dd class="m-0 text-ink">{effectiveMyAntenna}</dd>
                  </div>
                {/if}
                {#if effectiveTxPwr > 0}
                  <div class="flex flex-col">
                    <dt class="text-xs text-muted">Power (TX_PWR)</dt>
                    <dd class="m-0 mono text-ink">{effectiveTxPwr} W</dd>
                  </div>
                {/if}
              </dl>
            </div>
          </div>
        {:else if activeTab === 'details'}
          <div id="panel-details" role="tabpanel" aria-labelledby="tab-details" class="flex flex-col gap-3">
            <div class="field">
              <label for="qso-country">Country</label>
              <input
                id="qso-country"
                name="country"
                type="text"
                class="input"
                placeholder="Australia"
                bind:value={country}
              />
            </div>

            <div class="grid grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-state">State</label>
                <input
                  id="qso-state"
                  name="state"
                  type="text"
                  class="input mono uppercase"
                  placeholder="MN"
                  bind:value={stateCode}
                />
              </div>

              <div class="field">
                <label for="qso-county">County</label>
                <input
                  id="qso-county"
                  name="county"
                  type="text"
                  class="input"
                  placeholder="Hennepin"
                  bind:value={county}
                />
              </div>
            </div>

            <div class="grid grid-cols-4 gap-2.5">
              <div class="field col-span-2">
                <label for="qso-dxcc">DXCC</label>
                <DxccSelect
                  id="qso-dxcc"
                  name="dxcc"
                  bind:value={dxcc}
                  allowEmpty={true}
                  emptyLabel="Select DXCC entity"
                />
              </div>

              <div class="field">
                <label for="qso-cq">CQ zone</label>
                <input
                  id="qso-cq"
                  name="cq_zone"
                  type="text"
                  inputmode="numeric"
                  class="input mono"
                  placeholder="4"
                  bind:value={cqZone}
                />
              </div>

              <div class="field">
                <label for="qso-itu">ITU zone</label>
                <input
                  id="qso-itu"
                  name="itu_zone"
                  type="text"
                  inputmode="numeric"
                  class="input mono"
                  placeholder="7"
                  bind:value={ituZone}
                />
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-ant-path">Antenna path</label>
                <select id="qso-ant-path" name="ant_path" class="select" bind:value={antPath}>
                  {#each ANT_PATH_OPTIONS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="qso-email">Partner email</label>
                <input
                  id="qso-email"
                  name="email"
                  type="email"
                  class="input"
                  placeholder="operator@example.com"
                  bind:value={partnerEmail}
                />
              </div>
            </div>
          </div>
        {:else if activeTab === 'satellite'}
          <div id="panel-satellite" role="tabpanel" aria-labelledby="tab-satellite" class="flex flex-col gap-3">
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

            <div class="grid grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-sat-name">Satellite name</label>
                <input
                  id="qso-sat-name"
                  name="sat_name"
                  type="text"
                  list="sat-name-options"
                  class="input mono uppercase"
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
                  <option value="">Select mode</option>
                  {#each SAT_MODES as sm}
                    <option value={sm}>{sm}</option>
                  {/each}
                </select>
              </div>
            </div>

            <div class="grid grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-rx-band">RX band</label>
                <select id="qso-rx-band" name="rx_band" class="select mono" bind:value={rxBand}>
                  <option value="">Same as TX</option>
                  {#each BAND_GROUPS as group}
                    <optgroup label={group.label}>
                      {#each group.bands as item}
                        <option value={item.name}>{item.name}</option>
                      {/each}
                    </optgroup>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="qso-rx-freq">RX frequency (MHz)</label>
                <input
                  id="qso-rx-freq"
                  name="rx_freq_mhz"
                  type="text"
                  inputmode="decimal"
                  class="input mono"
                  placeholder="145.960"
                  value={rxFreqMHz}
                  oninput={handleRxFreqInput}
                  aria-invalid={fieldErrors.rxFreqMHz ? 'true' : undefined}
                />
                {#if fieldErrors.rxFreqMHz}
                  <span class="field-error">{fieldErrors.rxFreqMHz}</span>
                {/if}
              </div>

              <div class="field">
                <label for="qso-ant-az">Antenna azimuth (°)</label>
                <input
                  id="qso-ant-az"
                  name="ant_az"
                  type="number"
                  min="0"
                  max="360"
                  step="any"
                  class="input mono"
                  placeholder="0–360"
                  bind:value={antAz}
                />
              </div>

              <div class="field">
                <label for="qso-ant-el">Antenna elevation (°)</label>
                <input
                  id="qso-ant-el"
                  name="ant_el"
                  type="number"
                  min="-90"
                  max="90"
                  step="any"
                  class="input mono"
                  placeholder="0–90"
                  bind:value={antEl}
                />
              </div>
            </div>
          </div>
        {:else}
          <div id="panel-qsl-notes" role="tabpanel" aria-labelledby="tab-qsl-notes" class="flex flex-col gap-3">
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div class="field">
                <label for="qso-qsl-sent">Paper QSL sent</label>
                <select id="qso-qsl-sent" name="qsl_sent" class="select" bind:value={qslSent}>
                  {#each PAPER_QSL_SENT_OPTIONS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="qso-qsl-sent-via">Paper QSL sent via</label>
                <select id="qso-qsl-sent-via" name="qsl_sent_via" class="select" bind:value={qslSentVia}>
                  {#each QSL_VIA_METHOD_OPTIONS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>
            </div>

            <div class="field">
              <label for="qso-qsl-via">QSL via / manager</label>
              <input
                id="qso-qsl-via"
                name="qsl_via"
                type="text"
                class="input"
                placeholder="LoTW, Direct, Bureau, or QSL manager callsign"
                bind:value={qslVia}
              />
            </div>

            <div class="field">
              <div class="flex items-center justify-between gap-2">
                <label for="qso-qsl-msg">QSL message</label>
                <span class="text-xs mono text-muted">
                  {qslMsgSent.length} / {QSL_MSG_MAX_LEN}
                </span>
              </div>
              <textarea
                id="qso-qsl-msg"
                name="qsl_msg_sent"
                class="textarea min-h-[76px]"
                maxlength={QSL_MSG_MAX_LEN}
                placeholder="TNX QSO 73, printed on outgoing QSL card or label"
                bind:value={qslMsgSent}
              ></textarea>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 pt-2 border-t border-border-muted">
              <div class="field">
                <label for="qso-lotw-sent">LoTW queue status</label>
                <select id="qso-lotw-sent" name="lotw_qsl_sent" class="select" bind:value={lotwQslSent}>
                  {#each SERVICE_QSL_QUEUE_OPTIONS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="qso-eqsl-sent">eQSL queue status</label>
                <select id="qso-eqsl-sent" name="eqsl_qsl_sent" class="select" bind:value={eqslQslSent}>
                  {#each SERVICE_QSL_QUEUE_OPTIONS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>
            </div>

            <div class="pt-3 border-t border-border-muted flex flex-col gap-3">
              <div class="field">
                <label for="qso-comment">Comment (exported to ADIF)</label>
                <textarea
                  id="qso-comment"
                  name="comment"
                  class="textarea"
                  placeholder="Rig, antenna, power, or QSO remarks"
                  bind:value={comment}
                ></textarea>
              </div>

              <div class="field">
                <label for="qso-notes">Private notes</label>
                <textarea
                  id="qso-notes"
                  name="notes"
                  class="textarea"
                  placeholder="Private logbook notes"
                  bind:value={notes}
                ></textarea>
              </div>
            </div>
          </div>
        {/if}

        {#if submitSuccess}
          <div class="alert alert-info py-2 px-3 text-xs" role="status">
            <p>{submitSuccess}</p>
          </div>
        {/if}

        {#if submitError}
          <div class="alert alert-error py-2 px-3 text-xs" role="alert">
            <p>{submitError}</p>
          </div>
        {/if}
      </div>

      <div class="card-footer justify-between rounded-b-[10px]">
        <div class="inline-flex items-center gap-2">
          <button
            type="button"
            class="btn"
            title="Clear contact fields while keeping frequency, mode, and station (Esc)"
            onclick={clearContact}
            disabled={submitting}
          >
            Clear contact
          </button>
          <button
            type="button"
            class="btn btn-ghost text-muted"
            title="Reset all fields including band, frequency, mode, and QSL defaults"
            onclick={resetForm}
            disabled={submitting}
          >
            Reset all
          </button>
        </div>
        <button
          type="submit"
          class="btn btn-primary"
          title="Save QSO to logbook (Enter)"
          disabled={submitting}
        >
          {submitting ? 'Saving QSO...' : 'Save QSO'}
        </button>
      </div>
    </form>

    <!-- Right column (7/12): Live Context Stack -->
    <div class="xl:col-span-7 flex flex-col gap-4">
      <!-- Compact 220px QSO Map Card -->
      <section class="card overflow-hidden" aria-labelledby="workbench-map-heading">
        <div class="px-4 py-2.5 border-b border-border-muted flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <h2 id="workbench-map-heading" class="text-sm font-semibold text-ink">Station map</h2>
            {#if mapHome?.grid}
              <span class="mono text-xs text-muted">{mapHome.grid}</span>
            {/if}
          </div>
          <div class="inline-flex items-center gap-3 text-xs text-muted">
            <span class="inline-flex items-center gap-1">
              <span class="w-2.5 h-2.5 rounded-full bg-confirmed inline-block" aria-hidden="true"></span>
              <span>Confirmed</span>
            </span>
            <span class="inline-flex items-center gap-1">
              <span class="w-2.5 h-2.5 rounded-full bg-worked inline-block" aria-hidden="true"></span>
              <span>Worked</span>
            </span>
          </div>
        </div>
        <div class="p-2.5">
          {#if mapError}
            <StateBox
              state="error"
              title="Map unavailable"
              message={mapError}
              onRetry={() => loadMapContext(activeLogbook?.id || '')}
            />
          {:else}
            <LeafletMap
              mode="qso"
              home={mapHome}
              points={mapPoints}
              tileUrl={tileUrl || mapData?.map_tile_url || undefined}
              attribution={attribution || mapData?.map_attribution || undefined}
              subdomains={subdomains || mapData?.map_subdomains || mapData?.tile_config?.subdomains || ''}
              units={displayPrefs?.units || 'km'}
              selectedCall={cleanTypedCall}
              height="220px"
            />
          {/if}
        </div>
      </section>

      <!-- Callbook Lookup Card (always visible alongside previous contacts) -->
      <section class="card overflow-hidden" aria-labelledby="workbench-callbook-heading">
        <div class="px-4 py-2.5 bg-subtle border-b border-border-muted flex flex-wrap items-center justify-between gap-2">
          <div class="inline-flex items-center gap-2">
            <h2 id="workbench-callbook-heading" class="text-sm font-semibold text-ink">Callbook</h2>
            {#if liveCallbook?.source}
              <span class="text-xs text-muted">({liveCallbook.source})</span>
            {/if}
          </div>
          <div class="inline-flex items-center gap-2">
            {#if liveCallbook}
              <button
                type="button"
                class="btn btn-sm"
                onclick={() => applyCallbookFields(liveCallbook)}
              >
                Fill empty fields
              </button>
            {:else if cleanTypedCall.length >= 3}
              <button
                type="button"
                class="btn btn-sm"
                onclick={() => lookupCallbook(call, { populate: true })}
                disabled={callbookLoading}
              >
                {callbookLoading ? 'Looking up...' : 'Lookup'}
              </button>
            {/if}
          </div>
        </div>

        <div class="p-4 flex flex-col gap-3">
          {#if callbookError}
            <div class="alert alert-warning py-2 px-3 text-xs" role="status">
              <p>{callbookError}</p>
            </div>
            {#if callbookWarnings.length > 0}
              <div class="p-2.5 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink flex flex-col gap-1" role="alert">
                {#each callbookWarnings as warn}
                  <p class="m-0">{warn}</p>
                {/each}
              </div>
            {/if}
          {:else if callbookLoading && !liveCallbook}
            <p class="text-sm text-muted">Looking up {cleanTypedCall}...</p>
          {:else if liveCallbook}
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="inline-flex items-center gap-2">
                <FlagIcon code={liveCallbook.country_code} name={liveCallbook.country} />
                <span class="callsign text-base text-ink">{liveCallbook.callsign}</span>
                <span class="text-sm text-muted">{liveCallbook.country || '--'}</span>
              </div>
              <div class="inline-flex items-center gap-1.5">
                <ActivityIndicator
                  service="LoTW"
                  lastSeen={activityForCall.lotw_last_upload}
                  showDate={true}
                />
                <ActivityIndicator
                  service="eQSL"
                  lastSeen={activityForCall.eqsl_last_upload}
                  ag={Boolean(activityForCall.eqsl_ag)}
                  showDate={true}
                />
              </div>
            </div>

            {#if liveCallbook.warnings?.length > 0}
              <div class="p-2.5 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink flex flex-col gap-1" role="alert">
                {#each liveCallbook.warnings as warn}
                  <p class="m-0">{warn}</p>
                {/each}
              </div>
            {/if}

            <dl class="m-0 pt-2.5 border-t border-border-muted grid grid-cols-2 sm:grid-cols-3 gap-x-4 gap-y-2 text-sm">
              <div>
                <dt class="text-xs text-muted">Name</dt>
                <dd class="m-0 font-medium text-ink">{liveCallbook.name || '--'}</dd>
              </div>
              <div>
                <dt class="text-xs text-muted">QTH</dt>
                <dd class="m-0 font-medium text-ink">
                  {[liveCallbook.qth, liveCallbook.state].filter(Boolean).join(', ') || '--'}
                </dd>
              </div>
              <div>
                <dt class="text-xs text-muted">Grid</dt>
                <dd class="m-0 mono font-medium text-ink">{liveCallbook.grid || '--'}</dd>
              </div>
              <div>
                <dt class="text-xs text-muted">DXCC / CQ / ITU</dt>
                <dd class="m-0 mono font-medium text-ink">
                  {liveCallbook.dxcc || '--'} / {liveCallbook.cq_zone || '--'} / {liveCallbook.itu_zone || '--'}
                </dd>
              </div>
              {#if liveCallbook.iota}
                <div>
                  <dt class="text-xs text-muted">IOTA</dt>
                  <dd class="m-0 mono font-medium text-ink">{liveCallbook.iota}</dd>
                </div>
              {/if}
              {#if liveCallbook.dok}
                <div>
                  <dt class="text-xs text-muted">DOK</dt>
                  <dd class="m-0 mono font-medium text-ink">{liveCallbook.dok}</dd>
                </div>
              {/if}
              {#if liveCallbook.qsl_info}
                <div class="col-span-2">
                  <dt class="text-xs text-muted">QSL info</dt>
                  <dd class="m-0 text-ink">{liveCallbook.qsl_info}</dd>
                </div>
              {/if}
            </dl>
          {:else if cleanTypedCall.length >= 3 && callbookPreview}
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="inline-flex items-center gap-2">
                <FlagIcon code={callbookPreview.country_code} name={callbookPreview.country} />
                <span class="callsign text-base text-ink">{cleanTypedCall}</span>
                <span class="text-sm text-muted">{callbookPreview.country || '--'}</span>
              </div>
              <button
                type="button"
                class="btn btn-sm"
                onclick={() => lookupCallbook(call, { populate: true })}
                disabled={callbookLoading}
              >
                Run live lookup
              </button>
            </div>
            <dl class="m-0 pt-2.5 border-t border-border-muted grid grid-cols-2 sm:grid-cols-3 gap-x-4 gap-y-2 text-sm">
              <div>
                <dt class="text-xs text-muted">Name</dt>
                <dd class="m-0 font-medium text-ink">{callbookPreview.name || '--'}</dd>
              </div>
              <div>
                <dt class="text-xs text-muted">Grid</dt>
                <dd class="m-0 mono font-medium text-ink">{callbookPreview.grid || '--'}</dd>
              </div>
              <div>
                <dt class="text-xs text-muted">DXCC / CQ / ITU</dt>
                <dd class="m-0 mono font-medium text-ink">
                  {callbookPreview.dxcc || '--'} / {callbookPreview.cq_zone || '--'} / {callbookPreview.itu_zone || '--'}
                </dd>
              </div>
            </dl>
          {:else}
            <p class="text-xs text-muted m-0">
              Enter a callsign and click Lookup (or enable Auto) to view operator details here.
            </p>
          {/if}
        </div>
      </section>

      <!-- Recent & Worked-Before Contacts Card -->
      <section class="card overflow-hidden" aria-labelledby="workbench-recent-heading">
        <div class="px-4 py-2.5 bg-subtle border-b border-border-muted flex flex-wrap items-center justify-between gap-2">
          <div class="inline-flex items-center gap-2">
            <h2 id="workbench-recent-heading" class="text-sm font-semibold text-ink">
              {exactWorkedRows.length > 0 ? `Previous contacts with ${cleanTypedCall}` : 'Recent contacts'}
            </h2>
            <span class="text-xs mono text-muted">({displayRecentRows.length})</span>
          </div>
          {#if exactWorkedRows.length > 0}
            <StatusBadge
              variant="worked"
              label={`${exactWorkedRows.length} worked before`}
            />
          {/if}
        </div>

        {#if recentLoading && recentQsos.length === 0}
          <div class="p-4">
            <StateBox
              state="loading"
              title="Loading recent contacts"
              message="Fetching the latest logged QSOs for this logbook."
            />
          </div>
        {:else if recentError}
          <div class="p-4">
            <StateBox
              state="error"
              title="Could not load recent contacts"
              message={recentError}
              onRetry={() => loadRecentQsos(activeLogbook?.id || '')}
            />
          </div>
        {:else if displayRecentRows.length === 0}
          <div class="p-4">
            <StateBox
              state="empty"
              title="No contacts logged yet"
              message="Save your first QSO on the left and it will appear here right away."
            />
          </div>
        {:else}
          <div class="overflow-x-auto">
            <table class="data-table text-xs">
              <thead>
                <tr>
                  <th scope="col">UTC</th>
                  <th scope="col">Callsign</th>
                  <th scope="col">Band / Mode</th>
                  <th scope="col" class="hidden sm:table-cell">RST S/R</th>
                  <th scope="col" class="hidden md:table-cell">Grid</th>
                  <th scope="col" class="hidden lg:table-cell">Entity</th>
                </tr>
              </thead>
              <tbody>
                {#each displayRecentRows as entry (entry.qso.id)}
                  {@const item = entry.qso}
                  <tr class={entry.matched ? 'bg-worked-bg/60' : ''}>
                    <td class="mono whitespace-nowrap text-muted">
                      {formatUtcCompact(item.qso_start)}
                    </td>
                    <td>
                      <div class="inline-flex items-center gap-1.5">
                        <span class="callsign text-ink">{item.call}</span>
                        {#if entry.matched}
                          <span class="px-1.5 py-0.5 rounded bg-worked-bg text-worked border border-worked/35 text-[11px] font-semibold">
                            Worked
                          </span>
                        {/if}
                      </div>
                    </td>
                    <td class="mono whitespace-nowrap">
                      <span class="font-medium text-ink">{item.band}</span>
                      <span class="text-muted ml-1">{item.submode || item.mode}</span>
                    </td>
                    <td class="mono hidden sm:table-cell whitespace-nowrap">
                      {item.rst_sent || '--'} / {item.rst_rcvd || '--'}
                    </td>
                    <td class="mono hidden md:table-cell whitespace-nowrap text-muted">
                      {item.grid || '--'}
                    </td>
                    <td class="hidden lg:table-cell">
                      <span class="inline-flex items-center gap-1.5 whitespace-nowrap">
                        <FlagIcon code={item.country_code} name={item.country} />
                        <span class="truncate max-w-[140px]">{item.country || '--'}</span>
                      </span>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </section>
    </div>
  </div>
</div>
