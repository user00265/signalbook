<script>
  import { api, ApiError } from '../lib/api.js';
  import { formatNumber } from '../lib/format.js';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  let {
    activeLogbook = null,
    activeLocation = null,
    stationLocations = [],
    allStationLocations = [],
    stationCallsigns = [],
    logbooks = [],
    initialTab = 'adif',
    navigationNonce = 0,
    displayPrefs = null,
    onNavigate = null
  } = $props();

  const MAIN_TABS = [
    { id: 'adif', label: 'ADIF import' },
    { id: 'simplefle', label: 'SimpleFLE import' },
    { id: 'export', label: 'Export' },
    { id: 'zone-checker', label: 'Zone Checker' }
  ];

  const EXPORT_FORMATS = [
    {
      id: 'adif',
      label: 'ADIF',
      detail: 'ADIF 3.1.8 standard logbook interchange file'
    },
    {
      id: 'csv',
      label: 'CSV (Spreadsheet or SOTA)',
      detail: 'Tabular export for spreadsheets or SOTA database uploads'
    },
    {
      id: 'kml',
      label: 'KML (Google Earth)',
      detail: 'Station pins and great-circle contact paths'
    },
    {
      id: 'qsl_labels',
      label: 'QSL labels or postcards (PDF/CSV)',
      detail: 'Printable QSL label sheets or postcard mail merge'
    },
    {
      id: 'cabrillo',
      label: 'Cabrillo 3.0',
      detail: 'Contest log format for adjudication submission'
    }
  ];

  const MARK_UPLOADED_SERVICES = [
    { key: 'lotw', label: 'ARRL LoTW' },
    { key: 'qrz', label: 'QRZ.com' },
    { key: 'clublog', label: 'ClubLog' },
    { key: 'eqsl', label: 'eQSL.cc' },
    { key: 'hrdlog', label: 'HRDlog' },
    { key: 'dcl', label: 'DARC DCL' }
  ];

  const FLE_BANDS = new Set([
    '2190m', '630m', '560m', '160m', '80m', '60m', '40m', '30m', '20m',
    '17m', '15m', '12m', '10m', '8m', '6m', '5m', '4m', '2m', '1.25m',
    '70cm', '33cm', '23cm', '13cm', '9cm', '6cm', '3cm'
  ]);

  const FLE_MODES = new Set([
    'CW', 'SSB', 'USB', 'LSB', 'FM', 'AM', 'FT8', 'FT4', 'RTTY', 'PSK',
    'PSK31', 'PSK63', 'JS8', 'JT65', 'JT9', 'DIGI', 'SSTV', 'MFSK', 'OLIVIA'
  ]);

  let activeTab = $state('adif'); // 'adif' | 'simplefle' | 'export'
  let selectedLocationId = $state('');

  $effect(() => {
    const _n = navigationNonce;
    if (initialTab === 'adif' || initialTab === 'simplefle' || initialTab === 'export') {
      activeTab = initialTab;
    }
  });

  // ADIF import state
  let adifFile = $state(null);
  let adifFileName = $state('');
  let adifFileSize = $state(0);
  let adifUseWorker = $state(true);
  let adifIgnoreDuplicates = $state(true);
  let markUploaded = $state({
    lotw: false,
    qrz: false,
    clublog: false,
    eqsl: false,
    hrdlog: false,
    dcl: false
  });

  // SimpleFLE import state
  let simpleFleText = $state('');
  let simpleFleDefaultDate = $state(new Date().toISOString().slice(0, 10));

  // Import submission state
  let importSubmitting = $state(false);
  let importError = $state('');
  let importResult = $state(null);

  // Export form state
  let exportFormat = $state('adif');
  let csvVariant = $state('spreadsheet'); // 'spreadsheet' | 'sota'
  let qslOutputFormat = $state('pdf'); // 'pdf' | 'csv'
  let cabrilloContest = $state('');
  let cabrilloCategoryBand = $state('ALL');
  let cabrilloCategoryPower = $state('LOW');
  let cabrilloCategoryMode = $state('MIXED');
  let exportScope = $state('active'); // 'active' | 'all_personal' | logbook.id
  let exportStationLocationId = $state('');
  let exportStationCallsign = $state('');
  let exportStartUtc = $state('');
  let exportEndUtc = $state('');
  let exportSubmitting = $state(false);
  let exportError = $state('');
  let exportResult = $state(null);

  let activeCallsign = $derived(
    activeLogbook?.station_callsign || activeLogbook?.callsign || 'KF0ACN'
  );

  let activeLogbookName = $derived(
    activeLogbook?.name || 'General'
  );

  let availableLogbooks = $derived(
    Array.isArray(logbooks) && logbooks.length > 0
      ? logbooks
      : activeLogbook
        ? [activeLogbook]
        : []
  );

  let exportAvailableLocations = $derived.by(() => {
    const dedupe = (list) => {
      const seen = new Map();
      for (const loc of list || []) {
        if (!loc || !loc.id) continue;
        const key = String(loc.id);
        if (!seen.has(key)) seen.set(key, loc);
      }
      return Array.from(seen.values());
    };

    if (exportScope === 'all_personal') {
      const personalLbs = availableLogbooks.filter((lb) => !lb.is_club);
      const fromPersonalLbs = personalLbs.flatMap((lb) => (Array.isArray(lb.locations) ? lb.locations : []));
      if (fromPersonalLbs.length > 0) {
        return dedupe(fromPersonalLbs);
      }
      const personalIds = new Set(personalLbs.map((lb) => String(lb.id)));
      const pool = Array.isArray(allStationLocations) && allStationLocations.length > 0
        ? allStationLocations
        : stationLocations;
      return dedupe(
        (pool || []).filter((loc) => {
          if (loc.owner_type === 'logbook') return false;
          if (Array.isArray(loc.logbook_ids) && loc.logbook_ids.length > 0) {
            return loc.logbook_ids.some((id) => personalIds.has(String(id)));
          }
          return !loc.logbook_id || personalIds.has(String(loc.logbook_id));
        })
      );
    }

    const targetLb =
      exportScope === 'active'
        ? activeLogbook
        : availableLogbooks.find((lb) => String(lb.id) === String(exportScope)) || activeLogbook;
    if (!targetLb) return [];
    if (Array.isArray(targetLb.locations) && targetLb.locations.length > 0) {
      return dedupe(targetLb.locations);
    }
    const targetId = String(targetLb.id);
    const pool = Array.isArray(allStationLocations) && allStationLocations.length > 0
      ? allStationLocations
      : stationLocations;
    return dedupe(
      (pool || []).filter((loc) => {
        if (Array.isArray(loc.logbook_ids) && loc.logbook_ids.length > 0) {
          return loc.logbook_ids.some((id) => String(id) === targetId);
        }
        return String(loc.logbook_id) === targetId;
      })
    );
  });

  $effect(() => {
    if (
      exportStationLocationId &&
      !exportAvailableLocations.some((loc) => String(loc.id) === String(exportStationLocationId))
    ) {
      exportStationLocationId = '';
    }
  });

  let exportAvailableCallsigns = $derived.by(() => {
    const seen = new Set();
    const add = (val) => {
      const c = String(val || '').trim().toUpperCase();
      if (c) seen.add(c);
    };
    for (const c of Array.isArray(stationCallsigns) ? stationCallsigns : []) add(c);
    for (const lb of availableLogbooks) {
      add(lb?.callsign);
      add(lb?.station_callsign);
    }
    for (const loc of exportAvailableLocations) {
      add(loc?.station_callsign);
    }
    return Array.from(seen).sort();
  });

  $effect(() => {
    const locations = Array.isArray(stationLocations) ? stationLocations : [];
    if (locations.length === 0) {
      selectedLocationId = '';
      return;
    }
    if (activeLocation?.id && locations.some((loc) => String(loc.id) === String(activeLocation.id))) {
      return String(activeLocation.id);
    }
    const defaultId = activeLogbook?.default_location_id;
    const hasCurrent = locations.some((loc) => String(loc.id) === String(selectedLocationId));
    if (!hasCurrent) {
      const preferred = locations.find((loc) => String(loc.id) === String(defaultId)) || locations[0];
      selectedLocationId = String(preferred.id);
    }
  });

  function formatBytes(bytes) {
    if (!bytes || bytes < 1024) return `${bytes || 0} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  }

  function handleAdifFileChange(event) {
    const file = event.currentTarget.files?.[0] || null;
    adifFile = file;
    adifFileName = file ? file.name : '';
    adifFileSize = file ? file.size : 0;
    importError = '';
  }

  function toUtcIso(localDateTime) {
    if (!localDateTime) return '';
    return `${localDateTime}:00Z`;
  }

  function selectTab(nextTab) {
    if (nextTab === 'zone-checker') {
      onNavigate?.('zone-checker');
      return;
    }
    activeTab = nextTab;
    importError = '';
    exportError = '';
  }

  let allMarkUploadedSelected = $derived(
    MARK_UPLOADED_SERVICES.every((svc) => markUploaded[svc.key])
  );

  function toggleAllMarkUploaded() {
    const next = !allMarkUploadedSelected;
    markUploaded = {
      lotw: next,
      qrz: next,
      clublog: next,
      eqsl: next,
      hrdlog: next,
      dcl: next
    };
  }

  function defaultRstForMode(mode) {
    const m = String(mode || '').toUpperCase();
    if (['FT8', 'FT4', 'JS8', 'JT65', 'JT9'].includes(m)) return '-05';
    if (['CW', 'RTTY', 'PSK', 'PSK31', 'PSK63'].includes(m)) return '599';
    if (m === 'SSTV') return '595';
    return '59';
  }

  function freqMhzToBand(mhz) {
    if (mhz >= 1.8 && mhz <= 2.0) return '160m';
    if (mhz >= 3.5 && mhz <= 4.0) return '80m';
    if (mhz >= 5.0 && mhz <= 5.5) return '60m';
    if (mhz >= 7.0 && mhz <= 7.3) return '40m';
    if (mhz >= 10.1 && mhz <= 10.15) return '30m';
    if (mhz >= 14.0 && mhz <= 14.35) return '20m';
    if (mhz >= 18.068 && mhz <= 18.168) return '17m';
    if (mhz >= 21.0 && mhz <= 21.45) return '15m';
    if (mhz >= 24.89 && mhz <= 24.99) return '12m';
    if (mhz >= 28.0 && mhz <= 29.7) return '10m';
    if (mhz >= 50.0 && mhz <= 54.0) return '6m';
    if (mhz >= 144.0 && mhz <= 148.0) return '2m';
    if (mhz >= 420.0 && mhz <= 450.0) return '70cm';
    return '';
  }

  function isLikelyCallsign(token) {
    const t = token.toUpperCase();
    if (t.length < 3 || t.length > 15) return false;
    if (!/[A-Z]/.test(t) || !/[0-9]/.test(t)) return false;
    return /^[A-Z0-9/]+$/.test(t);
  }

  function isLikelyGrid(token) {
    return /^[A-Ra-r]{2}[0-9]{2}([A-Xa-x]{2})?$/.test(token);
  }

  function isLikelyRst(token) {
    return /^([+-]\d{2}|[1-5][1-9][1-9A]?)$/.test(token);
  }

  let parsedFleQsos = $derived.by(() => {
    const text = simpleFleText || '';
    if (!text.trim()) return [];
    const lines = text.split(/\r?\n/);
    const rows = [];
    let currentDate = simpleFleDefaultDate || new Date().toISOString().slice(0, 10);
    let currentBand = '';
    let currentMode = '';
    let lastTime = '';

    for (const rawLine of lines) {
      const line = rawLine.trim();
      if (!line) continue;

      // Split inline comment (# ...)
      let mainPart = line;
      let comment = '';
      const hashIdx = line.indexOf('#');
      if (hashIdx >= 0) {
        mainPart = line.slice(0, hashIdx).trim();
        comment = line.slice(hashIdx + 1).trim();
      }
      if (!mainPart) continue;

      const lowerMain = mainPart.toLowerCase();
      if (
        lowerMain.startsWith('mycall ') ||
        lowerMain.startsWith('mygrid ') ||
        lowerMain.startsWith('mywwff ') ||
        lowerMain.startsWith('mypota ') ||
        lowerMain.startsWith('mysota ') ||
        lowerMain.startsWith('operator ') ||
        lowerMain.startsWith('nickname ') ||
        lowerMain.startsWith('qslmsg ')
      ) {
        continue;
      }

      if (lowerMain.startsWith('date ')) {
        const val = mainPart.slice(5).trim();
        if (val) currentDate = val;
        continue;
      }

      if (lowerMain.startsWith('day ')) {
        const plusCount = (mainPart.match(/\+/g) || []).length;
        if (plusCount > 0 && currentDate) {
          const d = new Date(`${currentDate}T00:00:00Z`);
          if (!Number.isNaN(d.getTime())) {
            d.setUTCDate(d.getUTCDate() + plusCount);
            currentDate = d.toISOString().slice(0, 10);
          }
        }
        continue;
      }

      const tokens = mainPart.split(/\s+/);
      let timeStr = '';
      let call = '';
      let rstSent = '';
      let rstRcvd = '';
      let grid = '';
      const refs = [];

      for (const tok of tokens) {
        const lower = tok.toLowerCase();
        const upper = tok.toUpperCase();

        if (FLE_BANDS.has(lower)) {
          currentBand = lower;
          continue;
        }
        if (FLE_MODES.has(upper)) {
          currentMode = upper;
          continue;
        }
        if (/^\d+\.\d+$/.test(tok)) {
          const b = freqMhzToBand(Number(tok));
          if (b) currentBand = b;
          continue;
        }
        if (!call && /^\d{4}$/.test(tok)) {
          timeStr = `${tok.slice(0, 2)}:${tok.slice(2, 4)}`;
          lastTime = timeStr;
          continue;
        }
        if (!call && /^\d{1,2}$/.test(tok) && lastTime) {
          const hh = lastTime.slice(0, 2);
          timeStr = `${hh}:${tok.padStart(2, '0')}`;
          lastTime = timeStr;
          continue;
        }
        if (tok.startsWith('<') && tok.endsWith('>')) {
          const inner = tok.slice(1, -1).trim();
          if (isLikelyGrid(inner)) grid = inner.toUpperCase();
          else if (inner) refs.push(inner);
          continue;
        }
        if (!call && isLikelyCallsign(tok)) {
          call = upper;
          continue;
        }
        if (call && isLikelyGrid(tok) && !grid) {
          grid = upper;
          continue;
        }
        if (call && isLikelyRst(tok)) {
          if (!rstSent) rstSent = tok;
          else if (!rstRcvd) rstRcvd = tok;
          continue;
        }
        if (call && /^[A-Z0-9]{1,5}-[0-9]{3,5}$/i.test(tok)) {
          refs.push(upper);
        }
      }

      if (comment) {
        const gridInComment = comment.match(/\b([A-Ra-r]{2}[0-9]{2}(?:[A-Xa-x]{2})?)\b/);
        if (!grid && gridInComment) {
          grid = gridInComment[1].toUpperCase();
        }
        refs.push(comment);
      }

      if (call) {
        const fallbackRst = defaultRstForMode(currentMode);
        rows.push({
          date: currentDate,
          time: timeStr || lastTime || '--:--',
          call,
          band: currentBand || '-',
          mode: currentMode || '-',
          rstSent: rstSent || fallbackRst,
          rstRcvd: rstRcvd || fallbackRst,
          grid: grid || '-',
          refs: refs.join(', ') || '-'
        });
      }
    }
    return rows;
  });

  function insertSimpleFleSample() {
    const today = simpleFleDefaultDate || new Date().toISOString().slice(0, 10);
    simpleFleText = [
      `mycall ${activeCallsign}`,
      'mygrid EN34ab',
      `date ${today}`,
      '20m cw',
      '1412 DL1ABC 599 579 JO31',
      '1418 VE3VIG 599 599 # POTA CA-2485',
      '40m ssb',
      '1504 K0POTA 59 59 EN34 # POTA US-2485'
    ].join('\n');
    importError = '';
  }

  function clearSimpleFle() {
    simpleFleText = '';
    importError = '';
    importResult = null;
  }

  function applyExportPreset(preset) {
    const now = new Date();
    const pad = (n) => String(n).padStart(2, '0');
    const toLocalUtcInput = (d) =>
      `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}T${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;

    if (preset === 'all') {
      exportStartUtc = '';
      exportEndUtc = '';
      return;
    }
    if (preset === '30d') {
      const start = new Date(now.getTime() - 30 * 86400000);
      exportStartUtc = toLocalUtcInput(start);
      exportEndUtc = toLocalUtcInput(now);
      return;
    }
    if (preset === 'year') {
      const start = new Date(Date.UTC(now.getUTCFullYear(), 0, 1, 0, 0, 0));
      exportStartUtc = toLocalUtcInput(start);
      exportEndUtc = toLocalUtcInput(now);
    }
  }

  async function handleImportSubmit(event) {
    event.preventDefault();
    importError = '';
    importResult = null;

    if (!activeLogbook?.id) {
      importError =
        activeTab === 'adif'
          ? 'Select a logbook before importing an ADIF file.'
          : 'Select a logbook before importing SimpleFLE text.';
      return;
    }

    if (activeTab === 'adif') {
      if (!adifFile) {
        importError = 'Choose an ADIF file (.adi or .adif) before queuing an import.';
        return;
      }
    } else if (!simpleFleText.trim()) {
      importError = 'Paste SimpleFLE log lines before importing.';
      return;
    }

    importSubmitting = true;
    try {
      if (activeTab === 'adif') {
        const formData = new FormData();
        formData.append('file', adifFile);
        if (selectedLocationId) {
          formData.append('station_location_id', selectedLocationId);
        }
        formData.append('mode', adifUseWorker ? 'async' : 'sync');
        formData.append('ignore_duplicates', adifIgnoreDuplicates ? 'true' : 'false');
        const marked = MARK_UPLOADED_SERVICES.filter((svc) => markUploaded[svc.key]).map(
          (svc) => svc.key
        );
        if (marked.length > 0) {
          formData.append('mark_uploaded', marked.join(','));
        }
        const data = await api.post(
          `/logbooks/${encodeURIComponent(activeLogbook.id)}/import/adif`,
          formData
        );
        importResult = data?.job_id
          ? {
              mode: 'queued',
              status: data.status || 'pending',
              job_id: data.job_id,
              message: 'ADIF import queued for background processing.'
            }
          : {
              mode: 'sync',
              status: 'completed',
              added: data?.added ?? 0,
              merged: data?.merged ?? 0,
              skipped: data?.skipped ?? 0,
              errors: Array.isArray(data?.errors) ? data.errors : [],
              message: 'ADIF import completed.'
            };
      } else {
        const data = await api.post(
          `/logbooks/${encodeURIComponent(activeLogbook.id)}/import/simplefle`,
          {
            text: simpleFleText.trim(),
            station_location_id: selectedLocationId,
            default_date: simpleFleDefaultDate || undefined
          }
        );
        importResult = {
          mode: 'sync',
          status: 'completed',
          added: data?.added ?? 0,
          merged: data?.merged ?? 0,
          skipped: data?.skipped ?? 0,
          errors: Array.isArray(data?.errors) ? data.errors : [],
          message: 'SimpleFLE import completed.'
        };
      }
    } catch (err) {
      importError =
        err instanceof ApiError
          ? err.message
          : 'Could not import the file. Try again.';
    } finally {
      importSubmitting = false;
    }
  }

  function extractFilename(contentDisposition, fallback) {
    if (!contentDisposition) return fallback;
    const match = /filename\*?=(?:UTF-8''|")?([^";\n]+)"?/i.exec(contentDisposition);
    return match && match[1] ? match[1].trim() : fallback;
  }

  async function downloadExportFile(url, fallbackFilename, successMessage) {
    const res = await fetch(url, { credentials: 'same-origin' });
    if (!res.ok) {
      let message = 'Could not download the export. Try again.';
      try {
        const errBody = await res.json();
        if (errBody && typeof errBody.error === 'string' && errBody.error.trim()) {
          message = errBody.error.trim();
        }
      } catch {
        // Fall back to default message.
      }
      exportError = message;
      return;
    }

    const blob = await res.blob();
    const filename = extractFilename(
      res.headers.get('content-disposition'),
      fallbackFilename
    );
    const objectUrl = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = objectUrl;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(objectUrl);

    exportResult = {
      status: 'Downloaded',
      message: successMessage,
      filename
    };
  }

  function resolveExportTarget() {
    if (exportScope === 'active' || exportScope === 'all_personal') {
      return {
        logbook: activeLogbook,
        scopeParam: exportScope === 'all_personal' ? 'all_personal' : ''
      };
    }
    const matched = availableLogbooks.find((lb) => String(lb.id) === String(exportScope));
    return {
      logbook: matched || activeLogbook,
      scopeParam: ''
    };
  }

  async function handleExportSubmit(event) {
    event.preventDefault();
    exportError = '';
    exportResult = null;

    if (exportStartUtc && exportEndUtc && exportEndUtc <= exportStartUtc) {
      exportError = 'End UTC must be later than Start UTC for a half-open range.';
      return;
    }

    const { logbook: targetLogbook, scopeParam } = resolveExportTarget();
    if (!targetLogbook?.id) {
      exportError = 'Select a logbook before exporting.';
      return;
    }

    exportSubmitting = true;
    try {
      const params = new URLSearchParams();
      if (exportStartUtc) params.set('start', toUtcIso(exportStartUtc));
      if (exportEndUtc) params.set('end', toUtcIso(exportEndUtc));
      if (scopeParam) {
        params.set('scope', scopeParam);
        params.set('personal_scope', 'true');
      }
      if (exportStationLocationId) {
        params.set('station_location_id', exportStationLocationId);
      }
      if (exportStationCallsign) {
        params.set('station_callsign', exportStationCallsign);
      }

      const base = `/api/logbooks/${encodeURIComponent(targetLogbook.id)}/export`;
      const callPrefix =
        exportStationCallsign ||
        (scopeParam === 'all_personal'
          ? 'personal-logbooks'
          : targetLogbook.station_callsign || targetLogbook.callsign || activeCallsign || 'signalbook');

      if (exportFormat === 'adif') {
        const qs = params.toString();
        await downloadExportFile(
          `${base}/adif${qs ? `?${qs}` : ''}`,
          `${callPrefix}.adi`,
          'ADIF export downloaded.'
        );
        return;
      }
      if (exportFormat === 'csv') {
        const variant = csvVariant === 'sota' ? 'sota' : 'standard';
        params.set('variant', variant);
        await downloadExportFile(
          `${base}/csv?${params.toString()}`,
          variant === 'sota' ? `${callPrefix}-sota.csv` : `${callPrefix}.csv`,
          variant === 'sota' ? 'SOTA CSV export downloaded.' : 'CSV export downloaded.'
        );
        return;
      }
      if (exportFormat === 'kml') {
        const qs = params.toString();
        await downloadExportFile(
          `${base}/kml${qs ? `?${qs}` : ''}`,
          `${callPrefix}.kml`,
          'KML export downloaded.'
        );
        return;
      }
      if (exportFormat === 'qsl_labels') {
        const fmt = qslOutputFormat === 'csv' ? 'csv' : 'pdf';
        params.set('format', fmt);
        await downloadExportFile(
          `${base}/qsl-labels?${params.toString()}`,
          `signalbook-qsl-labels.${fmt}`,
          fmt === 'csv'
            ? 'QSL labels CSV export downloaded.'
            : 'QSL labels PDF export downloaded.'
        );
        return;
      }
      if (exportFormat === 'cabrillo') {
        if (cabrilloContest.trim()) params.set('contest', cabrilloContest.trim().toUpperCase());
        if (cabrilloCategoryBand) params.set('category_band', cabrilloCategoryBand);
        if (cabrilloCategoryPower) params.set('category_power', cabrilloCategoryPower);
        if (cabrilloCategoryMode) params.set('category_mode', cabrilloCategoryMode);
        const qs = params.toString();
        await downloadExportFile(
          `${base}/cabrillo${qs ? `?${qs}` : ''}`,
          `${callPrefix}.cbr`,
          'Cabrillo 3.0 log downloaded.'
        );
        return;
      }
    } catch (err) {
      exportError =
        err instanceof ApiError
          ? err.message
          : 'Could not prepare the export. Try again.';
    } finally {
      exportSubmitting = false;
    }
  }
</script>

<div class="flex flex-col gap-5">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h1 class="text-xl font-semibold tracking-tight text-ink">Import and export</h1>
    <StatusBadge variant="confirmed" label={activeCallsign} />
  </div>

  <section class="card" aria-label="Import and export tools">
    <div class="px-5 pt-3">
      <TabBar
        tabs={MAIN_TABS}
        active={activeTab}
        ariaLabel="Import and export mode"
        onSelect={selectTab}
      />
    </div>

    <div class="card-body">
      {#if activeTab === 'adif'}
        <div
          id="panel-adif"
          role="tabpanel"
          aria-labelledby="tab-adif"
        >
        <form
          class="flex flex-col gap-5 max-w-4xl"
          onsubmit={handleImportSubmit}
          novalidate
        >
          <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div class="field">
              <label for="import-target-logbook">Target logbook</label>
              <input
                id="import-target-logbook"
                type="text"
                class="input bg-subtle"
                value={`${activeLogbookName} (${activeCallsign})`}
                readonly
              />
            </div>

            <div class="field">
              <label for="import-station-location">Station location snapshot</label>
              <select
                id="import-station-location"
                class="select"
                bind:value={selectedLocationId}
                disabled={!stationLocations || stationLocations.length === 0}
              >
                {#if !stationLocations || stationLocations.length === 0}
                  <option value="">No station locations configured</option>
                {:else}
                  {#each stationLocations as loc}
                    {@const locGrid = loc.gridsquare || loc.my_gridsquare}
                    <option value={String(loc.id)}>
                      {loc.name}{locGrid ? ` (${locGrid})` : ''}
                    </option>
                  {/each}
                {/if}
              </select>
              <span class="field-hint">
                Imported contacts snapshot station location fields at import time.
              </span>
            </div>
          </div>

          <div class="field">
            <label for="adif-file-input">ADIF file</label>
            <input
              id="adif-file-input"
              type="file"
              class="input py-1.5 px-2"
              accept=".adi,.adif,.ADI,.ADIF"
              onchange={handleAdifFileChange}
            />
            {#if adifFileName}
              <span class="field-hint">
                Selected <span class="mono text-ink">{adifFileName}</span> ({formatBytes(adifFileSize)})
              </span>
            {:else}
              <span class="field-hint">
                Accepts ADIF 3.1.8 files (<span class="mono">.adi</span> or <span class="mono">.adif</span>).
              </span>
            {/if}
          </div>

          <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
            <!-- Sub-card 1: Import behavior & safety -->
            <div class="p-4 border border-border rounded-md bg-subtle flex flex-col gap-3">
              <div>
                <h3 class="text-sm font-semibold text-ink">Import behavior & safety</h3>
                <p class="text-xs text-muted mt-1 leading-relaxed">
                  Deduplicates on callsign, band, normalized main mode, station callsign, and satellite
                  fields within ±15 minutes. Matching records merge empty fields and QSL confirmations
                  only. Never overwrites operator-entered fields.
                </p>
              </div>
              <label class="inline-flex items-start gap-2 text-sm text-ink cursor-pointer pt-1 border-t border-border-muted">
                <input
                  type="checkbox"
                  class="mt-0.5 accent-[var(--accent)]"
                  bind:checked={adifUseWorker}
                />
                <span class="flex flex-col">
                  <span class="font-medium">Queue in background worker</span>
                  <span class="text-xs text-muted">
                    Recommended for multi-hundred QSO logs; uncheck for small synchronous imports.
                  </span>
                </span>
              </label>

              <label class="inline-flex items-start gap-2.5 text-sm text-ink cursor-pointer pt-2 border-t border-border-muted">
                <input
                  type="checkbox"
                  class="mt-0.5 accent-[var(--accent)]"
                  bind:checked={adifIgnoreDuplicates}
                />
                <span class="flex flex-col">
                  <span class="font-medium">Ignore duplicate contacts</span>
                  <span class="text-xs text-muted">
                    Merges or skips contacts within ±15 minutes of an existing QSO. Uncheck to import the log as-is.
                  </span>
                </span>
              </label>
            </div>

            <!-- Sub-card 2: Mark as already uploaded -->
            <div class="p-4 border border-border rounded-md bg-subtle flex flex-col gap-3">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <h3 class="text-sm font-semibold text-ink">Mark as already uploaded (does not upload)</h3>
                <button
                  type="button"
                  class="btn btn-sm"
                  onclick={toggleAllMarkUploaded}
                >
                  {allMarkUploadedSelected ? 'Clear all' : 'Toggle all'}
                </button>
              </div>
              <p class="text-xs text-muted leading-relaxed">
                Sets the QSL sent flag on imported contacts without contacting external services.
                Useful when migrating an existing logbook that was already uploaded.
              </p>
              <div class="grid grid-cols-2 sm:grid-cols-3 gap-2 pt-1 border-t border-border-muted">
                {#each MARK_UPLOADED_SERVICES as svc (svc.key)}
                  <label class="inline-flex items-center gap-2 text-xs font-medium text-ink cursor-pointer">
                    <input
                      type="checkbox"
                      class="accent-[var(--accent)]"
                      bind:checked={markUploaded[svc.key]}
                    />
                    <span>{svc.label}</span>
                  </label>
                {/each}
              </div>
            </div>
          </div>

          {#if importError}
            <div class="alert alert-error" role="alert">
              <span>{importError}</span>
            </div>
          {/if}

          {#if importResult}
            <div class="alert alert-info" role="status" aria-live="polite">
              <div class="flex flex-col gap-2 w-full">
                <div class="flex flex-wrap items-center gap-2">
                  <StatusBadge
                    variant={importResult.mode === 'sync' ? 'confirmed' : 'queued'}
                    label={importResult.status || 'Queued'}
                  />
                  <strong>{importResult.message || 'Import queued'}</strong>
                </div>
                <div class="flex flex-wrap gap-4 text-xs text-muted">
                  {#if importResult.job_id}
                    <span>Job ID <code class="mono text-ink">{importResult.job_id}</code></span>
                  {/if}
                  {#if importResult.mode !== 'queued'}
                    <span>Added <strong class="mono text-ink">{formatNumber(importResult.added ?? 0, displayPrefs?.units)}</strong></span>
                    <span>Merged <strong class="mono text-ink">{formatNumber(importResult.merged ?? 0, displayPrefs?.units)}</strong></span>
                    <span>Skipped <strong class="mono text-ink">{formatNumber(importResult.skipped ?? 0, displayPrefs?.units)}</strong></span>
                  {/if}
                </div>
                {#if Array.isArray(importResult.errors) && importResult.errors.length > 0}
                  <p class="text-xs text-muted">
                    {importResult.errors.length} record{importResult.errors.length === 1 ? '' : 's'} reported errors: {importResult.errors[0]}
                  </p>
                {/if}
              </div>
            </div>
          {/if}

          <div class="flex justify-end gap-2 pt-1">
            <button type="submit" class="btn btn-primary" disabled={importSubmitting}>
              {#if importSubmitting}
                Importing...
              {:else if adifUseWorker}
                Queue ADIF import
              {:else}
                Import ADIF now
              {/if}
            </button>
          </div>
        </form>
        </div>
      {:else if activeTab === 'simplefle'}
        <div
          id="panel-simplefle"
          role="tabpanel"
          aria-labelledby="tab-simplefle"
        >
        <form
          class="flex flex-col gap-4"
          onsubmit={handleImportSubmit}
          novalidate
        >
          <div class="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
            <!-- Left: FLE editor & metadata -->
            <div class="lg:col-span-5 flex flex-col gap-3 p-4 border border-border rounded-md bg-subtle">
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="field">
                  <label for="fle-target-logbook">Target logbook</label>
                  <input
                    id="fle-target-logbook"
                    type="text"
                    class="input bg-surface"
                    value={`${activeLogbookName} (${activeCallsign})`}
                    readonly
                  />
                </div>
                <div class="field">
                  <label for="fle-default-date">Default UTC date</label>
                  <input
                    id="fle-default-date"
                    type="date"
                    class="input mono"
                    bind:value={simpleFleDefaultDate}
                  />
                </div>
              </div>

              <div class="field">
                <label for="fle-station-location">Station location snapshot</label>
                <select
                  id="fle-station-location"
                  class="select"
                  bind:value={selectedLocationId}
                  disabled={!stationLocations || stationLocations.length === 0}
                >
                  {#if !stationLocations || stationLocations.length === 0}
                    <option value="">No station locations configured</option>
                  {:else}
                    {#each stationLocations as loc}
                      {@const locGrid = loc.gridsquare || loc.my_gridsquare}
                      <option value={String(loc.id)}>
                        {loc.name}{locGrid ? ` (${locGrid})` : ''}
                      </option>
                    {/each}
                  {/if}
                </select>
              </div>

              <div class="field">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <label for="simplefle-input">Fast Log Entry text</label>
                  <div class="flex items-center gap-1.5">
                    <button type="button" class="btn btn-sm" onclick={insertSimpleFleSample}>
                      Insert sample
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm"
                      disabled={!simpleFleText}
                      onclick={clearSimpleFle}
                    >
                      Clear
                    </button>
                  </div>
                </div>
                <textarea
                  id="simplefle-input"
                  class="textarea mono min-h-[260px] leading-relaxed bg-surface"
                  rows="11"
                  bind:value={simpleFleText}
                  placeholder={`mycall ${activeCallsign}\nmygrid EN34ab\ndate ${simpleFleDefaultDate}\n20m cw\n1412 DL1ABC 599 579 JO31\n1418 VE3VIG 599 599 # POTA US-2485`}
                ></textarea>
                <span class="field-hint">
                  Directives: <code class="mono">date YYYY-MM-DD</code>, band + mode (<code class="mono">20m cw</code>),
                  time + callsign + RST + grid, and <code class="mono"># POTA / SOTA</code> comments. Times are UTC.
                </span>
              </div>
            </div>

            <!-- Right: Live parsed QSO preview table -->
            <div class="lg:col-span-7 flex flex-col gap-3 p-4 border border-border rounded-md bg-surface">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h3 class="text-sm font-semibold text-ink">Live parsed QSO preview</h3>
                  <p class="text-xs text-muted mt-0.5">
                    Updates as you type so you can verify bands, modes, and reports before importing.
                  </p>
                </div>
                <StatusBadge
                  variant={parsedFleQsos.length > 0 ? 'confirmed' : 'unworked'}
                  label={`Total: ${parsedFleQsos.length} ${parsedFleQsos.length === 1 ? 'QSO' : 'QSOs'} parsed`}
                />
              </div>

              {#if parsedFleQsos.length === 0}
                <div class="p-6 border border-dashed border-border rounded-md bg-subtle text-center text-sm text-muted">
                  Enter SimpleFLE lines on the left or click <strong class="text-ink">Insert sample</strong> to preview parsed contacts.
                </div>
              {:else}
                <div class="table-wrap max-h-[380px] overflow-y-auto">
                  <table class="data-table">
                    <thead>
                      <tr>
                        <th>Date</th>
                        <th>Time</th>
                        <th>Call</th>
                        <th>Band</th>
                        <th>Mode</th>
                        <th>RST S/R</th>
                        <th>Grid</th>
                        <th>Refs</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each parsedFleQsos as row, idx (idx)}
                        <tr>
                          <td class="mono whitespace-nowrap text-xs">{row.date}</td>
                          <td class="mono whitespace-nowrap text-xs">{row.time}</td>
                          <td><span class="callsign">{row.call}</span></td>
                          <td class="mono text-xs">{row.band}</td>
                          <td class="mono text-xs">{row.mode}</td>
                          <td class="mono whitespace-nowrap text-xs">{row.rstSent}/{row.rstRcvd}</td>
                          <td class="mono text-xs">{row.grid}</td>
                          <td class="text-xs text-muted">{row.refs}</td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>
              {/if}
            </div>
          </div>

          {#if importError}
            <div class="alert alert-error" role="alert">
              <span>{importError}</span>
            </div>
          {/if}

          {#if importResult}
            <div class="alert alert-info" role="status" aria-live="polite">
              <div class="flex flex-col gap-2 w-full">
                <div class="flex flex-wrap items-center gap-2">
                  <StatusBadge
                    variant={importResult.mode === 'sync' ? 'confirmed' : 'queued'}
                    label={importResult.status || 'Queued'}
                  />
                  <strong>{importResult.message || 'Import completed'}</strong>
                </div>
                <div class="flex flex-wrap gap-4 text-xs text-muted">
                  {#if importResult.job_id}
                    <span>Job ID <code class="mono text-ink">{importResult.job_id}</code></span>
                  {/if}
                  {#if importResult.mode !== 'queued'}
                    <span>Added <strong class="mono text-ink">{formatNumber(importResult.added ?? 0, displayPrefs?.units)}</strong></span>
                    <span>Merged <strong class="mono text-ink">{formatNumber(importResult.merged ?? 0, displayPrefs?.units)}</strong></span>
                    <span>Skipped <strong class="mono text-ink">{formatNumber(importResult.skipped ?? 0, displayPrefs?.units)}</strong></span>
                  {/if}
                </div>
                {#if Array.isArray(importResult.errors) && importResult.errors.length > 0}
                  <p class="text-xs text-muted">
                    {importResult.errors.length} record{importResult.errors.length === 1 ? '' : 's'} reported errors: {importResult.errors[0]}
                  </p>
                {/if}
              </div>
            </div>
          {/if}

          <div class="flex justify-end gap-2 pt-1">
            <button type="submit" class="btn btn-primary" disabled={importSubmitting}>
              {importSubmitting ? 'Importing...' : 'Import SimpleFLE'}
            </button>
          </div>
        </form>
        </div>
      {:else}
        <div
          id="panel-export"
          role="tabpanel"
          aria-labelledby="tab-export"
        >
        <form
          class="flex flex-col gap-5 max-w-3xl"
          onsubmit={handleExportSubmit}
          novalidate
        >
          <fieldset class="border-0 m-0 p-0 flex flex-col gap-2">
            <legend class="text-sm font-medium text-ink mb-1 p-0">Export format</legend>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              {#each EXPORT_FORMATS as fmt (fmt.id)}
                <label
                  class="flex items-start gap-3 p-3 border rounded-md cursor-pointer transition-colors {exportFormat === fmt.id
                    ? 'border-accent bg-confirmed-bg'
                    : 'border-border bg-surface hover:bg-subtle'}"
                >
                  <input
                    type="radio"
                    name="export-format"
                    class="mt-1 accent-[var(--accent)]"
                    value={fmt.id}
                    bind:group={exportFormat}
                  />
                  <span class="flex flex-col gap-0.5">
                    <span class="text-sm font-semibold text-ink">{fmt.label}</span>
                    <span class="text-xs text-muted">{fmt.detail}</span>
                  </span>
                </label>
              {/each}
            </div>
          </fieldset>

          {#if exportFormat === 'csv'}
            <div class="field">
              <label for="csv-variant">CSV layout</label>
              <select id="csv-variant" class="select" bind:value={csvVariant}>
                <option value="spreadsheet">Spreadsheet CSV (all core columns)</option>
                <option value="sota">SOTA CSV (summit activator or chaser format)</option>
              </select>
            </div>
          {:else if exportFormat === 'qsl_labels'}
            <div class="field">
              <label for="qsl-output-format">Label and postcard output</label>
              <select id="qsl-output-format" class="select" bind:value={qslOutputFormat}>
                <option value="pdf">PDF printable label sheet</option>
                <option value="csv">CSV mail-merge export</option>
              </select>
            </div>
          {:else if exportFormat === 'cabrillo'}
            <div class="p-4 border border-border-muted rounded-md bg-subtle grid grid-cols-1 sm:grid-cols-2 gap-4">
              <div class="field">
                <label for="cabrillo-contest">Contest identifier</label>
                <input
                  id="cabrillo-contest"
                  type="text"
                  class="input mono"
                  bind:value={cabrilloContest}
                  placeholder="CQ-WW-CW"
                />
              </div>
              <div class="field">
                <label for="cabrillo-band">Category band</label>
                <select id="cabrillo-band" class="select mono" bind:value={cabrilloCategoryBand}>
                  <option value="ALL">ALL</option>
                  <option value="160M">160M</option>
                  <option value="80M">80M</option>
                  <option value="40M">40M</option>
                  <option value="20M">20M</option>
                  <option value="15M">15M</option>
                  <option value="10M">10M</option>
                  <option value="6M">6M</option>
                  <option value="2M">2M</option>
                </select>
              </div>
              <div class="field">
                <label for="cabrillo-power">Category power</label>
                <select id="cabrillo-power" class="select mono" bind:value={cabrilloCategoryPower}>
                  <option value="HIGH">HIGH</option>
                  <option value="LOW">LOW</option>
                  <option value="QRP">QRP</option>
                </select>
              </div>
              <div class="field">
                <label for="cabrillo-mode">Category mode</label>
                <select id="cabrillo-mode" class="select mono" bind:value={cabrilloCategoryMode}>
                  <option value="MIXED">MIXED</option>
                  <option value="CW">CW</option>
                  <option value="SSB">SSB</option>
                  <option value="RTTY">RTTY</option>
                  <option value="DIGI">DIGI</option>
                  <option value="FM">FM</option>
                </select>
              </div>
            </div>
          {/if}

          <div class="flex flex-col gap-3">
            <span class="text-sm font-medium text-ink">Export scope</span>
            <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
              <div class="field">
                <label for="export-logbook-scope">Logbook</label>
                <select id="export-logbook-scope" class="select" bind:value={exportScope}>
                  <option value="active">
                    Active logbook ({activeLogbookName}, {activeCallsign}{activeLogbook?.is_club ? ', club' : ''})
                  </option>
                  {#if availableLogbooks.length > 1}
                    {#each availableLogbooks as lb (lb.id)}
                      {#if String(lb.id) !== String(activeLogbook?.id)}
                        <option value={String(lb.id)}>
                          {lb.name} ({lb.station_callsign || lb.callsign}{lb.is_club ? ', club' : ''})
                        </option>
                      {/if}
                    {/each}
                  {/if}
                  <option value="all_personal">All personal logbooks</option>
                </select>
              </div>

              <div class="field">
                <label for="export-station-location">Station location</label>
                <select
                  id="export-station-location"
                  class="select"
                  bind:value={exportStationLocationId}
                  disabled={exportAvailableLocations.length === 0}
                >
                  <option value="">All stations</option>
                  {#each exportAvailableLocations as loc (loc.id)}
                    {@const locGrid = loc.gridsquare || loc.my_gridsquare}
                    <option value={String(loc.id)}>
                      {loc.name}{loc.station_callsign ? ` — ${loc.station_callsign}` : ''}{locGrid ? ` (${locGrid})` : ''}
                    </option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="export-station-callsign">Station callsign</label>
                <select
                  id="export-station-callsign"
                  class="select mono"
                  bind:value={exportStationCallsign}
                >
                  <option value="">All station callsigns</option>
                  {#each exportAvailableCallsigns as call (call)}
                    <option value={call}>{call}</option>
                  {/each}
                </select>
              </div>
            </div>
            <p class="field-hint">
              Combine any logbook, station location, and station callsign. All personal logbooks excludes club stations; select a club logbook individually to export it.
            </p>
          </div>

          <div class="flex flex-col gap-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="text-sm font-medium text-ink">Date range (UTC)</span>
              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  class="btn btn-sm"
                  onclick={() => applyExportPreset('30d')}
                >
                  Last 30d
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  onclick={() => applyExportPreset('year')}
                >
                  This year
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  onclick={() => applyExportPreset('all')}
                >
                  All time
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <div class="field">
                <label for="export-start-utc">Start time (UTC, inclusive)</label>
                <input
                  id="export-start-utc"
                  type="datetime-local"
                  class="input mono"
                  bind:value={exportStartUtc}
                />
              </div>

              <div class="field">
                <label for="export-end-utc">End time (UTC, exclusive)</label>
                <input
                  id="export-end-utc"
                  type="datetime-local"
                  class="input mono"
                  bind:value={exportEndUtc}
                />
              </div>
            </div>
            <p class="field-hint">
              Date ranges use half-open UTC bounds: Start is included and End is excluded. Leave both blank to export all matching contacts.
            </p>
          </div>

          <div class="p-3 border border-border-muted rounded-md bg-subtle text-xs text-muted flex flex-wrap items-center justify-between gap-2">
            <span>
              <strong class="text-ink">Satellite-only quick filter:</strong> ADIF exports preserve
              <code class="mono text-ink">PROP_MODE=SAT</code>, <code class="mono text-ink">SAT_NAME</code>, and
              <code class="mono text-ink">SAT_MODE</code> fields. For satellite-only subsets, filter by satellite in the Logbook view or import into a dedicated satellite logbook.
            </span>
          </div>

          {#if exportError}
            <div class="alert alert-error" role="alert">
              <span>{exportError}</span>
            </div>
          {/if}

          {#if exportResult}
            <div class="alert alert-info" role="status" aria-live="polite">
              <div class="flex flex-col gap-2 w-full">
                <div class="flex flex-wrap items-center gap-2">
                  <StatusBadge variant="confirmed" label={exportResult.status || 'Ready'} />
                  <strong>{exportResult.message || 'Export prepared'}</strong>
                </div>
                <div class="flex flex-wrap gap-4 text-xs text-muted">
                  {#if exportResult.filename}
                    <span>File <code class="mono text-ink">{exportResult.filename}</code></span>
                  {/if}
                  {#if exportResult.record_count !== undefined}
                    <span>Records <strong class="mono text-ink">{exportResult.record_count}</strong></span>
                  {/if}
                  {#if exportResult.job_id}
                    <span>Job ID <code class="mono text-ink">{exportResult.job_id}</code></span>
                  {/if}
                </div>
              </div>
            </div>
          {/if}

          <div class="flex justify-end gap-2 pt-1">
            <button type="submit" class="btn btn-primary" disabled={exportSubmitting}>
              {exportSubmitting ? 'Preparing export...' : 'Download export'}
            </button>
          </div>
        </form>
        </div>
      {/if}
    </div>
  </section>
</div>
