<script>
  import { BookOpen, Check, Copy, Download, ExternalLink, FolderInput, Image, ListFilter, Mail, Pencil, Plus, RefreshCw, Search, SlidersHorizontal, Trash2, Undo2, X } from '@lucide/svelte';
  import { api } from '../lib/api.js';
  import { formatDateTime, formatDistance } from '../lib/format.js';
  import { gridPathInfo, gridToLatLon } from '../lib/geo.js';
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

  const DATE_PRESETS = [
    { id: 'all', label: 'All' },
    { id: 'today', label: 'Today' },
    { id: 'yesterday', label: 'Yesterday' },
    { id: 'last7', label: 'Last 7d' },
    { id: 'last30', label: 'Last 30d' },
    { id: 'month', label: 'This month' },
    { id: 'year', label: 'This year' }
  ];

  const VIEW_FILTER_PILLS = [
    { id: 'all', label: 'All QSOs' },
    { id: 'confirmed', label: 'Confirmed' },
    { id: 'paper', label: 'QSL cards' },
    { id: 'queued', label: 'Pending sync' }
  ];

  const ROW_QSL_SERVICES = [
    { key: 'paper', short: 'P', label: 'Paper QSL' },
    { key: 'lotw', short: 'L', label: 'LoTW' },
    { key: 'eqsl', short: 'E', label: 'eQSL' },
    { key: 'qrz', short: 'Q', label: 'QRZ.com' },
    { key: 'clublog', short: 'C', label: 'ClubLog' }
  ];

  const DETAIL_TABS = [
    { id: 'detail-qsl', label: 'QSL & Sync' },
    { id: 'detail-station', label: 'Station snapshot' },
    { id: 'detail-notes', label: 'Notes' },
    { id: 'detail-cards', label: 'QSL Cards' }
  ];

  const QSL_CODE_LABELS = {
    Y: 'Yes',
    N: 'No',
    R: 'Requested',
    Q: 'Queued',
    I: 'Invalid',
    V: 'Verified'
  };

  const QSL_SENT_VIA_OPTIONS = [
    { value: '', label: 'Unspecified' },
    { value: 'D', label: 'D — Direct' },
    { value: 'B', label: 'B — Bureau' },
    { value: 'E', label: 'E — Electronic' },
    { value: 'M', label: 'M — Manager' }
  ];

  const QSL_SENT_VIA_LABELS = {
    D: 'Direct',
    B: 'Bureau',
    E: 'Electronic',
    M: 'Manager'
  };

  const ANT_PATH_OPTIONS = [
    { value: '', label: 'Unspecified' },
    { value: 'G', label: 'G — Grayline' },
    { value: 'O', label: 'O — Other' },
    { value: 'S', label: 'S — Short path' },
    { value: 'L', label: 'L — Long path' }
  ];

  const EXTRA_ADIF_KEYS = [
    'CONTEST_ID',
    'STX',
    'SRX',
    'STX_STRING',
    'SRX_STRING',
    'ANT_PATH',
    'ANT_AZ',
    'ANT_EL',
    'SIG',
    'SIG_INFO',
    'EMAIL'
  ];

  const EXTRA_ADIF_LABELS = {
    CONTEST_ID: 'Contest ID',
    STX: 'Sent serial (STX)',
    SRX: 'Rcvd serial (SRX)',
    STX_STRING: 'Sent exchange',
    SRX_STRING: 'Rcvd exchange',
    ANT_PATH: 'Antenna path',
    ANT_AZ: 'Antenna azimuth',
    ANT_EL: 'Antenna elevation',
    SIG: 'Special interest (SIG)',
    SIG_INFO: 'SIG info',
    EMAIL: 'Email'
  };

  const FILTER_BANDS = ['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m', '6m', '2m', '70cm', '23cm', '13cm'];
  const FILTER_MODES = ['FT8', 'FT4', 'CW', 'SSB', 'FM', 'MSK144', 'RTTY', 'PSK31', 'PSK63', 'AM', 'MFSK', 'JT65', 'JT9', 'FSK441', 'SSTV', 'ATV'];

  const MODE_SUBMODES = {
    SSB: ['USB', 'LSB'],
    MFSK: ['FT4', 'JS8'],
    JT65: ['JT65B', 'JT6C'],
    JT9: ['JT9-1']
  };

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
  const SAT_MODES = ['', 'FM', 'Linear', 'V/U', 'U/V', 'NB', 'CW/SSB'];

  const QSL_TABS = [
    { key: 'paper', label: 'QSL Card', supportsImage: true, supportsRcvd: true, supportsMsg: true },
    { key: 'lotw', label: 'LoTW', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'eqsl', label: 'eQSL', supportsImage: true, supportsRcvd: true, supportsMsg: true },
    { key: 'qrz', label: 'QRZ.com', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'clublog', label: 'ClubLog', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'hrdlog', label: 'HRDlog', supportsImage: false, supportsRcvd: false, supportsMsg: false },
    { key: 'dcl', label: 'DCL', supportsImage: false, supportsRcvd: true, supportsMsg: false }
  ];

  const EDIT_TABS = [
    { id: 'edit-qso', label: 'QSO' },
    { id: 'edit-awards', label: 'Awards & QTH' },
    { id: 'edit-satellite', label: 'Satellite' },
    { id: 'edit-notes', label: 'Notes' },
    { id: 'edit-station', label: 'Station & Gear' },
    { id: 'edit-extra', label: 'Contest & Extra' }
  ];

  const ADIF_SENT_OPTIONS = [
    { value: 'N', label: 'N — No' },
    { value: 'Y', label: 'Y — Yes' },
    { value: 'R', label: 'R — Requested' },
    { value: 'Q', label: 'Q — Queued' },
    { value: 'I', label: 'I — Invalid (Ignore)' }
  ];

  const ADIF_RCVD_OPTIONS = [
    { value: 'N', label: 'N — No' },
    { value: 'Y', label: 'Y — Yes' },
    { value: 'R', label: 'R — Requested' },
    { value: 'I', label: 'I — Invalid (Ignore)' }
  ];

  let {
    activeLogbook = null,
    activeLocation = null,
    logbooks = [],
    onRefresh = null,
    initialSearch = '',
    initialQslFilter = 'all',
    navigationNonce = 0,
    displayPrefs = { units: 'km', dateFormat: 'YYYY-MM-DD', timezone: 'UTC', showDashboardMap: true },
    enabledModes = [],
    enableDcl = true
  } = $props();

  let status = $state('loading'); // 'loading' | 'ready' | 'error'
  let errorMessage = $state('');
  let qsos = $state([]);
  let hasMore = $state(false);
  let nextCursorTime = $state('');
  let nextCursorId = $state('');
  let loadingMore = $state(false);
  let actionNotice = $state('');
  let actionError = $state('');

  // Search & filter state
  let filtersOpen = $state(false);
  let searchQuery = $state('');
  let bandFilter = $state('');
  let modeFilter = $state('');
  let qslFilter = $state('all'); // 'all' | 'confirmed' | 'paper' | 'queued' | 'unconfirmed'
  let datePreset = $state('all'); // 'all' | 'today' | 'yesterday' | 'last7' | 'last30' | 'month' | 'year'

  // Row selection & bulk actions state
  let selectedIds = $state([]);
  let bulkBusy = $state(false);
  let bulkConfirmDelete = $state(false);

  // QSO Detail modal state
  let detailDialogEl = $state(null);
  let detailTarget = $state(null);
  let detailActiveTab = $state('detail-qsl');
  let detailImages = $state([]);
  let detailImagesLoading = $state(false);
  let detailImagesLoaded = $state(false);
  let detailImagesError = $state('');
  let detailCopied = $state(false);
  let detailCopyTimer = null;

  $effect(() => {
    const _n = navigationNonce;
    searchQuery = initialSearch;
    qslFilter = initialQslFilter || 'all';
    if (initialSearch || (initialQslFilter && initialQslFilter !== 'all')) {
      filtersOpen = true;
    }
  });

  // Clear row selection when switching logbooks.
  $effect(() => {
    const _lbId = activeLogbook?.id || '';
    selectedIds = [];
    bulkConfirmDelete = false;
  });

  // Bulk edit modal state
  let bulkEditModalOpen = $state(false);
  let bulkStationId = $state('');
  let bulkReapplyStation = $state(true);
  let bulkRadioPreset = $state('');
  let bulkRadioId = $state('');
  let bulkMyRig = $state('');
  let bulkAntennaPreset = $state('');
  let bulkAntennaId = $state('');
  let bulkMyAntenna = $state('');
  let bulkPowerWatts = $state('');
  let bulkPropMode = $state('');
  let bulkContestId = $state('');
  let bulkMyPotaRef = $state('');
  let bulkMySotaRef = $state('');
  let bulkMyWwffRef = $state('');
  let bulkEditError = $state('');
  let bulkEditSubmitting = $state(false);
  let bulkQslActionValue = $state('');
  let bulkCallbookProgress = $state('');
  let bulkCallbookModalOpen = $state(false);

  // Delete confirmation state
  let pendingDeleteId = $state('');
  let deletingId = $state('');

  // QSL Modal state
  let qslDialogEl = $state(null);
  let qslTarget = $state(null);
  let qslDraft = $state(null);
  let qslActiveTab = $state('qsl-paper');
  let qslSaving = $state(false);
  let qslModalError = $state('');
  let qslImages = $state([]);
  let qslImagesLoading = $state(false);
  let qslImageUploading = $state(false);
  let qslImageSide = $state('front');
  let qslFetchingEqsl = $state(false);
  let qslDeletingImageId = $state('');
  let qslImageNotice = $state('');

  // Edit Modal state
  let editDialogEl = $state(null);
  let editTarget = $state(null);
  let editDraft = $state(null);
  let editActiveTab = $state('edit-qso');
  let editDate = $state('');
  let editTime = $state('');
  let editEndTime = $state('');
  let editFreqMHz = $state('');
  let editRxFreqMHz = $state('');
  let editRadioId = $state('');
  let editMyRig = $state('');
  let editAntennaId = $state('');
  let editMyAntenna = $state('');
  let editTxPwr = $state('');
  let editExtra = $state({
    CONTEST_ID: '',
    STX: '',
    SRX: '',
    STX_STRING: '',
    SRX_STRING: '',
    ANT_PATH: '',
    ANT_AZ: '',
    ANT_EL: '',
    SIG: '',
    SIG_INFO: '',
    EMAIL: ''
  });
  let editSaving = $state(false);
  let editConfirmDelete = $state(false);
  let editDeleting = $state(false);
  let editModalError = $state('');

  // Equipment catalogs for active logbook
  let radios = $state([]);
  let antennas = $state([]);

  // Half-open UTC range [startMs, endMs) for client-side date preset filtering.
  function datePresetRange(preset) {
    if (!preset || preset === 'all') return null;
    const now = new Date();
    const startOfToday = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
    const dayMs = 86400000;
    if (preset === 'today') {
      return { start: startOfToday, end: startOfToday + dayMs };
    }
    if (preset === 'yesterday') {
      return { start: startOfToday - dayMs, end: startOfToday };
    }
    if (preset === 'last7') {
      return { start: startOfToday - 6 * dayMs, end: startOfToday + dayMs };
    }
    if (preset === 'last30') {
      return { start: startOfToday - 29 * dayMs, end: startOfToday + dayMs };
    }
    if (preset === 'month') {
      const startOfMonth = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1);
      const startOfNextMonth = Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 1);
      return { start: startOfMonth, end: startOfNextMonth };
    }
    if (preset === 'year') {
      const startOfYear = Date.UTC(now.getUTCFullYear(), 0, 1);
      const startOfNextYear = Date.UTC(now.getUTCFullYear() + 1, 0, 1);
      return { start: startOfYear, end: startOfNextYear };
    }
    return null;
  }

  let filteredQsos = $derived.by(() => {
    const range = datePresetRange(datePreset);
    return qsos.filter((qso) => {
      if (range) {
        const ts = Date.parse(qso?.qso_start || '');
        if (!Number.isFinite(ts) || ts < range.start || ts >= range.end) {
          return false;
        }
      }
      if (qslFilter === 'all' || qslFilter === 'confirmed') return true;
      if (qslFilter === 'paper') {
        const paper = normalizeQslSet(qso).paper;
        return (
          paper.sent === 'Y' ||
          paper.sent === 'R' ||
          paper.sent === 'Q' ||
          paper.rcvd === 'Y' ||
          paper.rcvd === 'R' ||
          paper.rcvd === 'V'
        );
      }
      const summary = summarizeQsl(qso);
      if (qslFilter === 'queued') return summary.variant === 'queued';
      if (qslFilter === 'unconfirmed') return summary.variant !== 'confirmed';
      return true;
    });
  });

  let activeFilterCount = $derived.by(() => {
    let count = 0;
    if (searchQuery.trim()) count += 1;
    if (bandFilter) count += 1;
    if (modeFilter) count += 1;
    if (qslFilter !== 'all') count += 1;
    if (datePreset !== 'all') count += 1;
    return count;
  });

  let hasActiveFilters = $derived(activeFilterCount > 0);

  let visibleIds = $derived(filteredQsos.map((q) => q.id));

  let selectedIdSet = $derived(new Set(selectedIds));

  let selectedVisibleQsos = $derived(
    filteredQsos.filter((q) => selectedIdSet.has(q.id))
  );

  let allVisibleSelected = $derived(
    visibleIds.length > 0 && visibleIds.every((id) => selectedIdSet.has(id))
  );

  let someVisibleSelected = $derived(
    visibleIds.some((id) => selectedIdSet.has(id)) && !allVisibleSelected
  );

  let detailPathInfo = $derived.by(() => {
    if (!detailTarget) return null;
    const fromGrid = detailTarget.my_gridsquare || '';
    const toGrid = detailTarget.grid || '';
    return gridPathInfo(fromGrid, toGrid);
  });

  let detailMapHome = $derived.by(() => {
    if (!detailTarget) return null;
    const hasMyCoords =
      Number.isFinite(Number(detailTarget.my_lat)) &&
      Number.isFinite(Number(detailTarget.my_lon)) &&
      (Number(detailTarget.my_lat) !== 0 || Number(detailTarget.my_lon) !== 0);
    if (hasMyCoords) {
      return {
        lat: Number(detailTarget.my_lat),
        lon: Number(detailTarget.my_lon),
        callsign: detailTarget.station_callsign || activeLogbook?.callsign || 'Station',
        grid: detailTarget.my_gridsquare || ''
      };
    }
    const fromGrid = gridToLatLon(detailTarget.my_gridsquare);
    if (fromGrid) {
      return {
        lat: fromGrid.lat,
        lon: fromGrid.lon,
        callsign: detailTarget.station_callsign || activeLogbook?.callsign || 'Station',
        grid: detailTarget.my_gridsquare || ''
      };
    }
    return null;
  });

  let detailMapPoints = $derived.by(() => {
    if (!detailTarget) return [];
    const hasCoords =
      Number.isFinite(Number(detailTarget.lat)) &&
      Number.isFinite(Number(detailTarget.lon)) &&
      (Number(detailTarget.lat) !== 0 || Number(detailTarget.lon) !== 0);
    const coords = hasCoords
      ? { lat: Number(detailTarget.lat), lon: Number(detailTarget.lon) }
      : gridToLatLon(detailTarget.grid);
    if (!coords) return [];
    const summary = summarizeQsl(detailTarget);
    return [
      {
        id: detailTarget.id,
        call: detailTarget.call,
        lat: coords.lat,
        lon: coords.lon,
        my_lat: detailMapHome?.lat,
        my_lon: detailMapHome?.lon,
        band: detailTarget.band,
        mode: detailTarget.submode || detailTarget.mode,
        grid: detailTarget.grid || '',
        distance_km: detailTarget.distance_km || detailPathInfo?.distanceKm || 0,
        confirmed: summary.variant === 'confirmed'
      }
    ];
  });

  let visibleQslTabs = $derived(
    enableDcl ? QSL_TABS : QSL_TABS.filter((tab) => tab.key !== 'dcl')
  );

  let modeOptions = $derived(
    Array.isArray(enabledModes) && enabledModes.length > 0 ? enabledModes : FILTER_MODES
  );

  let editModeOptions = $derived.by(() => {
    const current = editDraft?.mode;
    if (current && !modeOptions.includes(current)) {
      return [current, ...modeOptions];
    }
    return modeOptions;
  });

  let qslTabItems = $derived.by(() => {
    return visibleQslTabs.map((tab) => {
      const tabState = qslDraft?.[tab.key];
      let dotVariant = 'unworked';
      if (tabState?.rcvd === 'Y' || tabState?.rcvd === 'V') {
        dotVariant = 'confirmed';
      } else if (tabState?.sent === 'Q') {
        dotVariant = 'queued';
      } else if (tabState?.sent === 'Y' || tabState?.sent === 'M' || tabState?.sent === 'R') {
        dotVariant = 'worked';
      }
      return {
        id: `qsl-${tab.key}`,
        label: tab.label,
        dotVariant
      };
    });
  });

  let editAvailableSubmodes = $derived.by(() => {
    if (!editDraft?.mode) return [];
    return MODE_SUBMODES[editDraft.mode] || [];
  });

  let clubRadios = $derived(radios.filter((r) => r.owner_type === 'logbook'));
  let personalRadios = $derived(radios.filter((r) => r.owner_type !== 'logbook'));
  let clubAntennas = $derived(antennas.filter((a) => a.owner_type === 'logbook'));
  let personalAntennas = $derived(antennas.filter((a) => a.owner_type !== 'logbook'));

  let editPreservedRadio = $derived.by(() => {
    const id = editTarget?.radio_id ? String(editTarget.radio_id) : '';
    if (!id || radios.some((r) => String(r.id) === id)) return null;
    return {
      id,
      label: `${editTarget.my_rig || 'Original operator radio'} (original)`
    };
  });

  let editPreservedAntenna = $derived.by(() => {
    const id = editTarget?.antenna_id ? String(editTarget.antenna_id) : '';
    if (!id || antennas.some((a) => String(a.id) === id)) return null;
    return {
      id,
      label: `${editTarget.my_antenna || 'Original operator antenna'} (original)`
    };
  });

  $effect(() => {
    const lbId = activeLogbook?.id || '';
    const controller = new AbortController();
    loadEquipment(lbId, controller.signal);
    return () => controller.abort();
  });

  async function loadEquipment(logbookId = activeLogbook?.id || '', signal = undefined) {
    const query = logbookId ? { logbook_id: logbookId } : undefined;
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

  $effect(() => {
    const lbId = activeLogbook?.id || '';
    const locId = activeLocation?.id || '';
    const search = searchQuery.trim();
    const band = bandFilter;
    const mode = modeFilter;
    const qslConfirmed = qslFilter === 'confirmed' ? 'true' : '';
    const controller = new AbortController();
    loadQsos(
      lbId,
      { search, band, mode, qsl_confirmed: qslConfirmed, station_location_id: locId },
      { append: false, signal: controller.signal }
    );
    return () => controller.abort();
  });

  async function loadQsos(logbookId, params = {}, { append = false, signal = undefined } = {}) {
    if (!logbookId) {
      qsos = [];
      hasMore = false;
      nextCursorTime = '';
      nextCursorId = '';
      status = 'ready';
      return;
    }

    if (append) {
      loadingMore = true;
      actionError = '';
    } else {
      status = 'loading';
      errorMessage = '';
      hasMore = false;
      nextCursorTime = '';
      nextCursorId = '';
    }

    try {
      const data = await api.get(
        `/logbooks/${encodeURIComponent(logbookId)}/qsos`,
        { query: params, signal }
      );
      const items = Array.isArray(data?.items) ? data.items : [];
      if (append) {
        const seen = new Set(qsos.map((item) => item.id));
        const merged = [...qsos];
        for (const item of items) {
          if (!seen.has(item.id)) {
            merged.push(item);
            seen.add(item.id);
          }
        }
        qsos = merged;
      } else {
        qsos = items;
      }
      hasMore = Boolean(data?.has_more);
      nextCursorTime = data?.next_cursor_time || '';
      nextCursorId = data?.next_cursor_id || '';
      status = 'ready';
    } catch (err) {
      if (err?.name === 'AbortError') return;
      const msg = err instanceof Error
        ? err.message
        : 'Unable to load contacts from the server. Try again.';
      if (append) {
        actionError = msg;
      } else {
        errorMessage = msg;
        status = 'error';
      }
    } finally {
      if (append) {
        loadingMore = false;
      }
    }
  }

  // Bulk move to logbook modal state
  let moveModalOpen = $state(false);
  let moveTargetLogbookId = $state('');
  let moveError = $state('');
  let moveSubmitting = $state(false);
  let moveShowCreateForm = $state(false);
  let moveNewLbName = $state('');
  let moveNewLbCallsign = $state('');
  let moveNewLbDescription = $state('');
  let moveCreatingLb = $state(false);
  let moveExtraLogbooks = $state([]);

  let availableMoveTargets = $derived.by(() => {
    const merged = [...(Array.isArray(logbooks) ? logbooks : [])];
    for (const extra of moveExtraLogbooks) {
      if (!merged.some((lb) => String(lb.id) === String(extra.id))) {
        merged.push(extra);
      }
    }
    return merged.filter((lb) => String(lb.id) !== String(activeLogbook?.id || ''));
  });

  function openMoveModal() {
    if (selectedVisibleQsos.length === 0) return;
    moveError = '';
    moveShowCreateForm = availableMoveTargets.length === 0;
    moveTargetLogbookId = availableMoveTargets[0] ? String(availableMoveTargets[0].id) : '';
    moveNewLbName = '';
    moveNewLbCallsign = activeLogbook?.callsign || activeLogbook?.station_callsign || '';
    moveNewLbDescription = '';
    moveModalOpen = true;
  }

  function closeMoveModal() {
    if (moveSubmitting || moveCreatingLb) return;
    moveModalOpen = false;
    moveError = '';
  }

  async function handleCreateMoveTargetLogbook(event) {
    event.preventDefault();
    moveError = '';
    const name = moveNewLbName.trim();
    const callsign = moveNewLbCallsign.trim().toUpperCase();
    if (!name || !callsign) {
      moveError = 'Enter both a logbook name and station callsign.';
      return;
    }

    moveCreatingLb = true;
    try {
      const res = await api.post('/logbooks', {
        name,
        callsign,
        description: moveNewLbDescription.trim()
      });
      const created = res?.logbook;
      if (created?.id) {
        moveExtraLogbooks = [...moveExtraLogbooks, created];
        moveTargetLogbookId = String(created.id);
        moveShowCreateForm = false;
        moveNewLbName = '';
        moveNewLbDescription = '';
      }
      if (typeof onRefresh === 'function') {
        await onRefresh();
      }
    } catch (err) {
      moveError = err instanceof Error ? err.message : 'Could not create logbook. Try again.';
    } finally {
      moveCreatingLb = false;
    }
  }

  async function runBulkMove() {
    if (!activeLogbook?.id || selectedVisibleQsos.length === 0) return;
    if (!moveTargetLogbookId) {
      moveError = 'Select a destination logbook or create a new one.';
      return;
    }

    moveError = '';
    moveSubmitting = true;
    actionNotice = '';
    actionError = '';

    const idsToMove = selectedVisibleQsos.map((q) => q.id);
    const targetLb = availableMoveTargets.find((lb) => String(lb.id) === String(moveTargetLogbookId));
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/move`, {
        qso_ids: idsToMove,
        target_logbook_id: moveTargetLogbookId
      });
      const movedCount = Number(res?.moved ?? idsToMove.length);
      const movedSet = new Set(idsToMove);
      qsos = qsos.filter((q) => !movedSet.has(q.id));
      selectedIds = [];
      moveModalOpen = false;
      const targetLabel = targetLb ? `"${targetLb.name}" (${targetLb.callsign})` : 'the selected logbook';
      actionNotice = `Moved ${movedCount} ${movedCount === 1 ? 'contact' : 'contacts'} to ${targetLabel}.`;
      if (typeof onRefresh === 'function') {
        await onRefresh();
      }
    } catch (err) {
      moveError = err instanceof Error ? err.message : 'Unable to move selected contacts. Try again.';
    } finally {
      moveSubmitting = false;
    }
  }

  function handleLoadMore() {
    if (!activeLogbook?.id || !hasMore || loadingMore) return;
    loadQsos(
      activeLogbook.id,
      {
        search: searchQuery.trim(),
        band: bandFilter,
        mode: modeFilter,
        qsl_confirmed: qslFilter === 'confirmed' ? 'true' : '',
        station_location_id: activeLocation?.id || '',
        cursor_time: nextCursorTime,
        cursor_id: nextCursorId
      },
      { append: true }
    );
  }

  function clearFilters() {
    searchQuery = '';
    bandFilter = '';
    modeFilter = '';
    qslFilter = 'all';
    datePreset = 'all';
  }

  function qslGlyphClass(code) {
    if (code === 'Y' || code === 'V') return 'text-confirmed';
    if (code === 'Q') return 'text-queued';
    if (code === 'R') return 'text-worked';
    return 'text-muted/35';
  }

  function qslServiceTooltip(label, statusObj) {
    const sentLabel = QSL_CODE_LABELS[statusObj?.sent] || 'No';
    const rcvdLabel = QSL_CODE_LABELS[statusObj?.rcvd] || 'No';
    return `${label}: Sent ${sentLabel}, Received ${rcvdLabel}`;
  }

  function toggleRowSelection(id) {
    if (selectedIdSet.has(id)) {
      selectedIds = selectedIds.filter((item) => item !== id);
    } else {
      selectedIds = [...selectedIds, id];
    }
    bulkConfirmDelete = false;
  }

  function toggleSelectAllVisible() {
    if (allVisibleSelected) {
      const visibleSet = new Set(visibleIds);
      selectedIds = selectedIds.filter((id) => !visibleSet.has(id));
    } else {
      const merged = new Set([...selectedIds, ...visibleIds]);
      selectedIds = Array.from(merged);
    }
    bulkConfirmDelete = false;
  }

  function clearSelection() {
    selectedIds = [];
    bulkConfirmDelete = false;
  }

  function quickFilterSelectedCallsign() {
    const first = selectedVisibleQsos[0];
    if (!first?.call) return;
    searchQuery = first.call;
    filtersOpen = true;
    clearSelection();
  }

  function currentBulkReloadParams() {
    return {
      search: searchQuery.trim(),
      band: bandFilter,
      mode: modeFilter,
      qsl_confirmed: qslFilter === 'confirmed' ? 'true' : '',
      station_location_id: activeLocation?.id || ''
    };
  }

  function openBulkEditModal() {
    if (!activeLogbook?.id || selectedVisibleQsos.length === 0 || bulkBusy) return;
    bulkStationId = '';
    bulkReapplyStation = true;
    bulkRadioPreset = '';
    bulkRadioId = '';
    bulkMyRig = '';
    bulkAntennaPreset = '';
    bulkAntennaId = '';
    bulkMyAntenna = '';
    bulkPowerWatts = '';
    bulkPropMode = '';
    bulkContestId = '';
    bulkMyPotaRef = '';
    bulkMySotaRef = '';
    bulkMyWwffRef = '';
    bulkEditError = '';
    bulkEditModalOpen = true;
  }

  function handleBulkRadioPresetChange(event) {
    const val = event.currentTarget.value;
    bulkRadioPreset = val;
    if (val === '' || val === '__clear__') {
      bulkRadioId = '';
      bulkMyRig = '';
    } else if (val === '__custom__') {
      bulkRadioId = '';
    } else {
      bulkRadioId = val;
      const matched = radios.find((r) => String(r.id) === val);
      bulkMyRig = matched ? matched.name : '';
    }
  }

  function handleBulkMyRigInput(event) {
    const val = event.currentTarget.value;
    bulkMyRig = val;
    bulkRadioId = '';
    if (val.trim() !== '') {
      bulkRadioPreset = '__custom__';
    } else if (bulkRadioPreset === '__custom__') {
      bulkRadioPreset = '';
    }
  }

  function handleBulkAntennaPresetChange(event) {
    const val = event.currentTarget.value;
    bulkAntennaPreset = val;
    if (val === '' || val === '__clear__') {
      bulkAntennaId = '';
      bulkMyAntenna = '';
    } else if (val === '__custom__') {
      bulkAntennaId = '';
    } else {
      bulkAntennaId = val;
      const matched = antennas.find((a) => String(a.id) === val);
      bulkMyAntenna = matched ? matched.name : '';
    }
  }

  function handleBulkMyAntennaInput(event) {
    const val = event.currentTarget.value;
    bulkMyAntenna = val;
    bulkAntennaId = '';
    if (val.trim() !== '') {
      bulkAntennaPreset = '__custom__';
    } else if (bulkAntennaPreset === '__custom__') {
      bulkAntennaPreset = '';
    }
  }

  function closeBulkEditModal() {
    if (bulkEditSubmitting) return;
    bulkEditModalOpen = false;
    bulkEditError = '';
  }

  async function handleBulkEditSubmit(event) {
    event?.preventDefault();
    if (!activeLogbook?.id || selectedVisibleQsos.length === 0 || bulkEditSubmitting) return;

    const payload = {
      qso_ids: selectedVisibleQsos.map((q) => q.id)
    };
    let hasChanges = false;

    if (bulkStationId) {
      payload.station_location_id = bulkStationId;
      payload.reapply_station_snapshot = bulkReapplyStation;
      hasChanges = true;
    }
    if (bulkRadioPreset === '__clear__') {
      payload.set_radio = true;
      payload.radio_id = null;
      payload.my_rig = '';
      hasChanges = true;
    } else if (bulkRadioId) {
      payload.set_radio = true;
      payload.radio_id = bulkRadioId;
      payload.my_rig = bulkMyRig.trim();
      hasChanges = true;
    } else if (bulkMyRig.trim() !== '') {
      payload.set_radio = true;
      payload.radio_id = null;
      payload.my_rig = bulkMyRig.trim();
      hasChanges = true;
    }
    if (bulkAntennaPreset === '__clear__') {
      payload.set_antenna = true;
      payload.antenna_id = null;
      payload.my_antenna = '';
      hasChanges = true;
    } else if (bulkAntennaId) {
      payload.set_antenna = true;
      payload.antenna_id = bulkAntennaId;
      payload.my_antenna = bulkMyAntenna.trim();
      hasChanges = true;
    } else if (bulkMyAntenna.trim() !== '') {
      payload.set_antenna = true;
      payload.antenna_id = null;
      payload.my_antenna = bulkMyAntenna.trim();
      hasChanges = true;
    }
    if (bulkPowerWatts.trim() !== '') {
      const pwr = Number(bulkPowerWatts);
      if (Number.isNaN(pwr) || pwr < 0) {
        bulkEditError = 'TX power must be zero or a positive number.';
        return;
      }
      payload.power_watts = pwr;
      hasChanges = true;
    }
    if (bulkPropMode.trim() !== '') {
      payload.prop_mode = bulkPropMode.trim().toUpperCase();
      hasChanges = true;
    }
    if (bulkContestId.trim() !== '') {
      payload.contest_id = bulkContestId.trim();
      hasChanges = true;
    }
    if (bulkMyPotaRef.trim() !== '') {
      payload.my_pota_ref = bulkMyPotaRef.trim().toUpperCase();
      hasChanges = true;
    }
    if (bulkMySotaRef.trim() !== '') {
      payload.my_sota_ref = bulkMySotaRef.trim().toUpperCase();
      hasChanges = true;
    }
    if (bulkMyWwffRef.trim() !== '') {
      payload.my_wwff_ref = bulkMyWwffRef.trim().toUpperCase();
      hasChanges = true;
    }

    if (!hasChanges) {
      bulkEditError = 'Choose at least one field to update.';
      return;
    }

    bulkEditSubmitting = true;
    bulkEditError = '';
    actionNotice = '';
    actionError = '';
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/bulk`, payload);
      const count = Number(res?.updated ?? selectedVisibleQsos.length);
      bulkEditModalOpen = false;
      clearSelection();
      actionNotice = `Updated ${count} ${count === 1 ? 'contact' : 'contacts'}.`;
      await loadQsos(activeLogbook.id, currentBulkReloadParams(), { append: false });
    } catch (err) {
      bulkEditError = err instanceof Error ? err.message : 'Unable to update selected contacts.';
    } finally {
      bulkEditSubmitting = false;
    }
  }

  function openBulkCallbookModal() {
    if (!activeLogbook?.id || selectedVisibleQsos.length === 0 || bulkBusy) return;
    bulkCallbookModalOpen = true;
  }

  function closeBulkCallbookModal() {
    if (bulkBusy) return;
    bulkCallbookModalOpen = false;
  }

  async function runBulkCallbookUpdate(forceOverwrite = false) {
    bulkCallbookModalOpen = false;
    if (!activeLogbook?.id || selectedVisibleQsos.length === 0 || bulkBusy) return;
    bulkBusy = true;
    bulkConfirmDelete = false;
    actionNotice = '';
    actionError = '';

    const uniqueCalls = [...new Set(
      selectedVisibleQsos
        .map((q) => String(q.call || '').trim().toUpperCase())
        .filter(Boolean)
    )];

    const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
    const lookupCache = new Map();
    let lookupFailed = 0;

    const lookupWarnings = new Set();
    const recordWarnings = (res) => {
      if (Array.isArray(res?.warnings)) {
        for (const w of res.warnings) {
          if (w) lookupWarnings.add(String(w));
        }
      }
    };

    for (let i = 0; i < uniqueCalls.length; i += 1) {
      const call = uniqueCalls[i];
      bulkCallbookProgress = `Looking up ${i + 1}/${uniqueCalls.length} unique calls (${call})...`;
      if (i > 0) {
        await sleep(350);
      }
      const lookupURL = `/callbook/${encodeURIComponent(call)}${forceOverwrite ? '?force=1' : ''}`;
      try {
        const res = await api.get(lookupURL);
        if (res && typeof res === 'object') {
          lookupCache.set(call, res);
          recordWarnings(res);
        }
      } catch (err) {
        recordWarnings(err?.data);
        if (err?.status === 429) {
          await sleep(1500);
          try {
            const retryRes = await api.get(lookupURL);
            if (retryRes && typeof retryRes === 'object') {
              lookupCache.set(call, retryRes);
              recordWarnings(retryRes);
              continue;
            }
          } catch (retryErr) {
            recordWarnings(retryErr?.data);
            // Fall through to failed count.
          }
        }
        lookupFailed += 1;
      }
    }

    let updatedCount = 0;
    let skippedCount = 0;
    let failedCount = 0;
    const updatedMap = new Map();

    for (const qso of selectedVisibleQsos) {
      const call = String(qso.call || '').trim().toUpperCase();
      const info = lookupCache.get(call);
      if (!info) {
        skippedCount += 1;
        continue;
      }

      const incomingGrid = String(info.grid || info.gridsquare || '').trim().toUpperCase();
      const incomingName = String(info.name || '').trim();
      const incomingQth = String(info.qth || '').trim();
      const incomingState = String(info.state || '').trim().toUpperCase();
      const incomingCounty = String(info.county || '').trim();
      const incomingIota = String(info.iota || '').trim().toUpperCase();
      const incomingCountry = String(info.country || '').trim();
      const incomingCq = Number(info.cq_zone) > 0 ? Number(info.cq_zone) : 0;
      const incomingItu = Number(info.itu_zone) > 0 ? Number(info.itu_zone) : 0;
      const incomingDxcc = Number(info.dxcc) > 0 ? Number(info.dxcc) : 0;

      const normalizeCountryKey = (val) =>
        String(val || '')
          .toLowerCase()
          .replace(/&/g, ' and ')
          .replace(/[^a-z0-9]+/g, ' ')
          .trim();
      const countriesEquivalent = (a, b) =>
        Boolean(a) && Boolean(b) && normalizeCountryKey(a) === normalizeCountryKey(b);

      const patch = {};
      const shouldSetStr = (cur, next) =>
        Boolean(next) && (forceOverwrite ? String(cur || '').trim() !== next : !String(cur || '').trim());
      const shouldSetNum = (cur, next) =>
        next > 0 && (forceOverwrite ? Number(cur || 0) !== next : !Number(cur || 0));

      if (shouldSetStr(qso.name, incomingName)) patch.name = incomingName;
      if (shouldSetStr(qso.qth, incomingQth)) patch.qth = incomingQth;
      if (shouldSetStr(qso.grid, incomingGrid)) patch.grid = incomingGrid;
      if (shouldSetStr(qso.state, incomingState)) patch.state = incomingState;
      if (shouldSetStr(qso.county, incomingCounty)) patch.county = incomingCounty;
      if (shouldSetStr(qso.iota, incomingIota)) patch.iota = incomingIota;
      if (shouldSetNum(qso.cq_zone, incomingCq)) patch.cq_zone = incomingCq;
      if (shouldSetNum(qso.itu_zone, incomingItu)) patch.itu_zone = incomingItu;
      if (shouldSetStr(qso.country, incomingCountry) && !countriesEquivalent(qso.country, incomingCountry)) {
        patch.country = incomingCountry;
      }
      if (shouldSetNum(qso.dxcc, incomingDxcc)) patch.dxcc = incomingDxcc;

      if (Object.keys(patch).length === 0) {
        skippedCount += 1;
        continue;
      }

      try {
        const res = await api.put(
          `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qso.id)}`,
          { ...qso, ...patch }
        );
        updatedMap.set(qso.id, res?.qso ? { ...qso, ...res.qso } : { ...qso, ...patch });
        updatedCount += 1;
      } catch {
        failedCount += 1;
      }
    }

    if (updatedMap.size > 0) {
      qsos = qsos.map((item) => updatedMap.get(item.id) || item);
    }

    bulkCallbookProgress = '';
    bulkBusy = false;
    const lookupFailNote = lookupFailed > 0 ? `, ${lookupFailed} callbook lookups failed` : '';
    const warningNote = lookupWarnings.size > 0 ? Array.from(lookupWarnings).join(' ') : '';
    if (failedCount > 0) {
      actionError = `Updated ${updatedCount} contacts from callbook; ${failedCount} failed, ${skippedCount} unchanged${lookupFailNote}.${warningNote ? ` ${warningNote}` : ''}`;
    } else {
      if (warningNote) {
        actionError = warningNote;
      }
      if (updatedCount === 0) {
        actionNotice = `No ${forceOverwrite ? 'fields changed' : 'empty fields to fill'} across ${selectedVisibleQsos.length} selected ${selectedVisibleQsos.length === 1 ? 'contact' : 'contacts'}${lookupFailNote}.`;
      } else {
        actionNotice = `Updated ${updatedCount} ${updatedCount === 1 ? 'contact' : 'contacts'} from callbook (${skippedCount} already complete or not found${lookupFailNote}).`;
        clearSelection();
      }
    }
  }

  const BULK_QSL_LABELS = {
    paper_sent: 'Marked Paper QSL sent',
    paper_rcvd: 'Marked Paper QSL received',
    lotw_queued: 'Marked LoTW queued',
    lotw_sent: 'Marked LoTW sent',
    qrz_queued: 'Marked QRZ queued',
    eqsl_queued: 'Marked eQSL queued',
    clublog_queued: 'Marked ClubLog queued'
  };

  async function runBulkQslUpdate(kind) {
    bulkQslActionValue = '';
    if (!kind || !activeLogbook?.id || selectedVisibleQsos.length === 0 || bulkBusy) return;
    bulkBusy = true;
    bulkConfirmDelete = false;
    actionNotice = '';
    actionError = '';

    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/bulk`, {
        qso_ids: selectedVisibleQsos.map((q) => q.id),
        qsl_action: kind
      });
      const count = Number(res?.updated ?? selectedVisibleQsos.length);
      const label = BULK_QSL_LABELS[kind] || 'Updated QSL status';
      actionNotice = `${label} for ${count} ${count === 1 ? 'contact' : 'contacts'}.`;
      clearSelection();
      await loadQsos(activeLogbook.id, currentBulkReloadParams(), { append: false });
    } catch (err) {
      actionError = err instanceof Error ? err.message : 'Unable to update QSL status for selected contacts.';
    } finally {
      bulkBusy = false;
    }
  }

  async function runBulkExportAdif() {
    if (!activeLogbook?.id || selectedVisibleQsos.length === 0 || bulkBusy) return;
    bulkBusy = true;
    actionNotice = '';
    actionError = '';
    try {
      const resp = await fetch(`/api/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/export-adif`, {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ qso_ids: selectedVisibleQsos.map((q) => q.id) })
      });
      if (!resp.ok) {
        const text = await resp.text();
        throw new Error(text || `Export failed (HTTP ${resp.status})`);
      }
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      const safeCall = String(activeLogbook.callsign || 'logbook').replace(/[^A-Za-z0-9_-]+/g, '_');
      a.download = `${safeCall}-selected-${selectedVisibleQsos.length}.adi`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      actionNotice = `Exported ${selectedVisibleQsos.length} selected ${selectedVisibleQsos.length === 1 ? 'contact' : 'contacts'} as ADIF.`;
    } catch (err) {
      actionError = err instanceof Error ? err.message : 'Unable to export selected contacts.';
    } finally {
      bulkBusy = false;
    }
  }

  async function runBulkDelete() {
    if (!activeLogbook?.id || selectedVisibleQsos.length === 0 || bulkBusy) return;
    bulkBusy = true;
    actionNotice = '';
    actionError = '';

    const deletedSet = new Set();
    let failedCount = 0;

    for (const qso of selectedVisibleQsos) {
      try {
        await api.delete(
          `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qso.id)}`
        );
        deletedSet.add(qso.id);
      } catch {
        failedCount += 1;
      }
    }

    if (deletedSet.size > 0) {
      qsos = qsos.filter((item) => !deletedSet.has(item.id));
      if (typeof onRefresh === 'function') {
        await onRefresh();
      }
    }

    if (failedCount === 0) {
      actionNotice = `Deleted ${deletedSet.size} ${deletedSet.size === 1 ? 'contact' : 'contacts'}.`;
      clearSelection();
    } else {
      selectedIds = selectedIds.filter((id) => !deletedSet.has(id));
      bulkConfirmDelete = false;
      actionError = `Deleted ${deletedSet.size} contacts; ${failedCount} could not be deleted.`;
    }
    bulkBusy = false;
  }

  function parseExtraAdif(raw) {
    if (!raw || typeof raw !== 'string') return {};
    try {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        return parsed;
      }
    } catch {
      // Ignore malformed JSON
    }
    return {};
  }

  function readExtraAdifKey(obj, key) {
    if (!obj || typeof obj !== 'object') return '';
    if (obj[key] !== undefined && obj[key] !== null) return String(obj[key]);
    const upper = key.toUpperCase();
    for (const [k, v] of Object.entries(obj)) {
      if (k.toUpperCase() === upper && v !== undefined && v !== null) {
        return String(v);
      }
    }
    return '';
  }

  function splitCommaRefs(raw) {
    return String(raw || '')
      .split(',')
      .map((item) => item.trim().toUpperCase())
      .filter(Boolean);
  }

  function resolveStationLocationName(locationId) {
    if (!locationId || !Array.isArray(activeLogbook?.locations)) return '';
    const match = activeLogbook.locations.find((loc) => String(loc.id) === String(locationId));
    return match?.name || '';
  }

  function detailExtraEntries(qso) {
    const parsed = parseExtraAdif(qso?.extra_adif);
    const entries = [];
    for (const key of EXTRA_ADIF_KEYS) {
      const val = readExtraAdifKey(parsed, key).trim();
      if (val) {
        entries.push({
          key,
          label: EXTRA_ADIF_LABELS[key] || key,
          value: key === 'ANT_PATH' ? (ANT_PATH_OPTIONS.find((o) => o.value === val.toUpperCase())?.label || val) : val
        });
      }
    }
    return entries;
  }

  function resetDetailImagesState() {
    detailImages = [];
    detailImagesLoading = false;
    detailImagesLoaded = false;
    detailImagesError = '';
  }

  async function loadDetailImages(logbookId, qsoId) {
    if (!logbookId || !qsoId || detailImagesLoading) return;
    detailImagesLoading = true;
    detailImagesError = '';
    try {
      const res = await api.get(
        `/logbooks/${encodeURIComponent(logbookId)}/qsos/${encodeURIComponent(qsoId)}/qsl-images`
      );
      if (detailTarget?.id === qsoId) {
        detailImages = Array.isArray(res?.images) ? res.images : [];
        detailImagesLoaded = true;
      }
    } catch (err) {
      if (detailTarget?.id === qsoId) {
        detailImagesError = err instanceof Error
          ? err.message
          : 'Could not load QSL card images. Try again.';
      }
    } finally {
      if (detailTarget?.id === qsoId || !detailTarget) {
        detailImagesLoading = false;
      }
    }
  }

  function detailImageUrl(img) {
    if (!activeLogbook?.id || !detailTarget?.id || !img?.id) return '';
    return `/api/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(detailTarget.id)}/qsl-images/${encodeURIComponent(img.id)}`;
  }

  function selectDetailTab(tabId) {
    detailActiveTab = tabId;
    if (tabId === 'detail-cards' && detailTarget?.id && activeLogbook?.id && !detailImagesLoaded && !detailImagesLoading) {
      loadDetailImages(activeLogbook.id, detailTarget.id);
    }
  }

  function openDetailModal(qso) {
    detailTarget = qso;
    detailActiveTab = 'detail-qsl';
    resetDetailImagesState();
    detailCopied = false;
    if (detailCopyTimer) {
      clearTimeout(detailCopyTimer);
      detailCopyTimer = null;
    }
    if (detailDialogEl && !detailDialogEl.open) {
      detailDialogEl.showModal();
    }
  }

  function closeDetailModal() {
    if (detailDialogEl?.open) {
      detailDialogEl.close();
    }
    detailTarget = null;
    resetDetailImagesState();
    detailCopied = false;
    if (detailCopyTimer) {
      clearTimeout(detailCopyTimer);
      detailCopyTimer = null;
    }
  }

  function handleDetailBackdropClick(event) {
    if (event.target === detailDialogEl) {
      closeDetailModal();
    }
  }

  function openEditFromDetail() {
    const target = detailTarget;
    if (!target) return;
    closeDetailModal();
    openEditModal(target);
  }

  function openQslFromDetail() {
    const target = detailTarget;
    if (!target) return;
    closeDetailModal();
    openQslModal(target);
  }

  function moreQsosFromDetail() {
    const call = detailTarget?.call;
    if (!call) return;
    searchQuery = call;
    filtersOpen = true;
    closeDetailModal();
  }

  async function copyDetailSummary() {
    if (!detailTarget) return;
    const parts = [
      detailTarget.call,
      formatUtc(detailTarget.qso_start),
      `${detailTarget.band || ''} ${detailTarget.submode || detailTarget.mode || ''}`.trim()
    ];
    if (detailTarget.freq_hz) {
      parts.push(`${formatHzToMHz(detailTarget.freq_hz)} MHz`);
    }
    if (detailTarget.rst_sent || detailTarget.rst_rcvd) {
      parts.push(`RST ${detailTarget.rst_sent || '--'}/${detailTarget.rst_rcvd || '--'}`);
    }
    if (detailTarget.grid) {
      parts.push(detailTarget.grid);
    }
    if (detailTarget.country) {
      parts.push(detailTarget.country);
    }
    const text = parts.filter(Boolean).join(' | ');
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
      } else {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        ta.remove();
      }
      detailCopied = true;
      if (detailCopyTimer) clearTimeout(detailCopyTimer);
      detailCopyTimer = setTimeout(() => {
        detailCopied = false;
        detailCopyTimer = null;
      }, 2200);
    } catch {
      actionError = 'Could not copy summary to clipboard.';
    }
  }

  function todayUtcDate() {
    return new Date().toISOString().slice(0, 10);
  }

  function toDateInput(iso) {
    if (!iso) return '';
    return String(iso).slice(0, 10);
  }

  function toTimeInput(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return d.toISOString().slice(11, 19);
  }

  function fromDateInput(yyyyMmDd) {
    const clean = String(yyyyMmDd || '').trim();
    if (!clean) return null;
    return `${clean}T00:00:00Z`;
  }

  function formatUtc(iso) {
    return formatDateTime(iso, displayPrefs);
  }

  function normalizeQslSet(qso = {}) {
    const nested = qso?.qsl || {};
    const sharedMsgSent = qso?.qsl_msg_sent || nested.paper?.msg_sent || nested.eqsl?.msg_sent || '';
    const sharedMsgRcvd = qso?.qsl_msg_rcvd || nested.paper?.msg_rcvd || nested.eqsl?.msg_rcvd || '';
    return {
      msg_sent: sharedMsgSent,
      msg_rcvd: sharedMsgRcvd,
      paper: {
        sent: qso?.qsl_sent || nested.paper?.sent || 'N',
        sent_via: qso?.qsl_sent_via || nested.paper?.sent_via || '',
        rcvd: qso?.qsl_rcvd || nested.paper?.rcvd || 'N',
        sent_date: toDateInput(qso?.qsl_sent_date || nested.paper?.sent_date),
        rcvd_date: toDateInput(qso?.qsl_rcvd_date || nested.paper?.rcvd_date),
        msg_sent: sharedMsgSent,
        msg_rcvd: sharedMsgRcvd
      },
      lotw: {
        sent: qso?.lotw_qsl_sent || nested.lotw?.sent || 'N',
        rcvd: qso?.lotw_qsl_rcvd || nested.lotw?.rcvd || 'N',
        sent_date: toDateInput(qso?.lotw_qsl_sent_date || nested.lotw?.sent_date),
        rcvd_date: toDateInput(qso?.lotw_qsl_rcvd_date || nested.lotw?.rcvd_date),
        msg_sent: '',
        msg_rcvd: ''
      },
      eqsl: {
        sent: qso?.eqsl_qsl_sent || nested.eqsl?.sent || 'N',
        rcvd: qso?.eqsl_qsl_rcvd || nested.eqsl?.rcvd || 'N',
        sent_date: toDateInput(qso?.eqsl_qsl_sent_date || nested.eqsl?.sent_date),
        rcvd_date: toDateInput(qso?.eqsl_qsl_rcvd_date || nested.eqsl?.rcvd_date),
        msg_sent: sharedMsgSent,
        msg_rcvd: sharedMsgRcvd
      },
      qrz: {
        sent: qso?.qrz_upload_status || nested.qrz?.sent || 'N',
        rcvd: qso?.qrz_qsl_rcvd || nested.qrz?.rcvd || 'N',
        sent_date: toDateInput(qso?.qrz_upload_date || nested.qrz?.sent_date),
        rcvd_date: toDateInput(qso?.qrz_qsl_rcvd_date || nested.qrz?.rcvd_date),
        msg_sent: '',
        msg_rcvd: ''
      },
      clublog: {
        sent: qso?.clublog_upload_status || nested.clublog?.sent || 'N',
        rcvd: qso?.clublog_qsl_rcvd || nested.clublog?.rcvd || 'N',
        sent_date: toDateInput(qso?.clublog_upload_date || nested.clublog?.sent_date),
        rcvd_date: toDateInput(qso?.clublog_qsl_rcvd_date || nested.clublog?.rcvd_date),
        msg_sent: '',
        msg_rcvd: ''
      },
      hrdlog: {
        sent: qso?.hrdlog_upload_status || nested.hrdlog?.sent || 'N',
        rcvd: 'N',
        sent_date: toDateInput(qso?.hrdlog_upload_date || nested.hrdlog?.sent_date),
        rcvd_date: '',
        msg_sent: '',
        msg_rcvd: ''
      },
      dcl: {
        sent: qso?.dcl_qsl_sent || nested.dcl?.sent || 'N',
        rcvd: qso?.dcl_qsl_rcvd || nested.dcl?.rcvd || 'N',
        sent_date: toDateInput(qso?.dcl_qsl_sent_date || nested.dcl?.sent_date),
        rcvd_date: toDateInput(qso?.dcl_qsl_rcvd_date || nested.dcl?.rcvd_date),
        msg_sent: '',
        msg_rcvd: ''
      }
    };
  }

  function qslDraftToModelFields(draft) {
    return {
      qsl_sent: draft.paper.sent || 'N',
      qsl_sent_via: draft.paper.sent_via || '',
      qsl_rcvd: draft.paper.rcvd || 'N',
      qsl_sent_date: fromDateInput(draft.paper.sent_date),
      qsl_rcvd_date: fromDateInput(draft.paper.rcvd_date),
      qsl_msg_sent: draft.msg_sent || '',
      qsl_msg_rcvd: draft.msg_rcvd || '',
      lotw_qsl_sent: draft.lotw.sent || 'N',
      lotw_qsl_rcvd: draft.lotw.rcvd || 'N',
      lotw_qsl_sent_date: fromDateInput(draft.lotw.sent_date),
      lotw_qsl_rcvd_date: fromDateInput(draft.lotw.rcvd_date),
      eqsl_qsl_sent: draft.eqsl.sent || 'N',
      eqsl_qsl_rcvd: draft.eqsl.rcvd || 'N',
      eqsl_qsl_sent_date: fromDateInput(draft.eqsl.sent_date),
      eqsl_qsl_rcvd_date: fromDateInput(draft.eqsl.rcvd_date),
      qrz_upload_status: draft.qrz.sent || 'N',
      qrz_upload_date: fromDateInput(draft.qrz.sent_date),
      qrz_qsl_rcvd: draft.qrz.rcvd || 'N',
      qrz_qsl_rcvd_date: fromDateInput(draft.qrz.rcvd_date),
      clublog_upload_status: draft.clublog.sent || 'N',
      clublog_upload_date: fromDateInput(draft.clublog.sent_date),
      clublog_qsl_rcvd: draft.clublog.rcvd || 'N',
      clublog_qsl_rcvd_date: fromDateInput(draft.clublog.rcvd_date),
      hrdlog_upload_status: draft.hrdlog.sent || 'N',
      hrdlog_upload_date: fromDateInput(draft.hrdlog.sent_date),
      dcl_qsl_sent: draft.dcl.sent || 'N',
      dcl_qsl_rcvd: draft.dcl.rcvd || 'N',
      dcl_qsl_sent_date: fromDateInput(draft.dcl.sent_date),
      dcl_qsl_rcvd_date: fromDateInput(draft.dcl.rcvd_date)
    };
  }

  function summarizeQsl(qso) {
    const qsl = normalizeQslSet(qso);
    const confirmed = QSL_TABS.filter((t) => qsl[t.key].rcvd === 'Y' || qsl[t.key].rcvd === 'V').map((t) => t.label);
    if (confirmed.length > 0) {
      return {
        variant: 'confirmed',
        label: confirmed.length === 1 ? confirmed[0] : `${confirmed.length} confirmed`,
        title: `Confirmed via ${confirmed.join(', ')}`
      };
    }
    const queued = QSL_TABS.filter((t) => qsl[t.key].sent === 'Q').map((t) => t.label);
    if (queued.length > 0) {
      return {
        variant: 'queued',
        label: 'Queued',
        title: `Queued for ${queued.join(', ')}`
      };
    }
    const sent = QSL_TABS.filter((t) => qsl[t.key].sent === 'Y' || qsl[t.key].sent === 'M' || qsl[t.key].sent === 'R').map((t) => t.label);
    if (sent.length > 0) {
      return {
        variant: 'worked',
        label: 'Sent',
        title: `Sent to ${sent.join(', ')}, awaiting confirmation`
      };
    }
    return {
      variant: 'unworked',
      label: 'Unconfirmed',
      title: 'No QSL sent or confirmed'
    };
  }

  function isClubQso(qso) {
    return (
      Boolean(qso?.station_callsign) &&
      Boolean(qso?.operator) &&
      qso.station_callsign.toUpperCase() !== qso.operator.toUpperCase()
    );
  }

  function openQslModal(qso) {
    qslTarget = qso;
    qslDraft = normalizeQslSet(qso);
    qslActiveTab = 'qsl-paper';
    qslModalError = '';
    qslImageNotice = '';
    qslImageSide = 'front';
    qslImages = [];
    if (qslDialogEl && !qslDialogEl.open) {
      qslDialogEl.showModal();
    }
    if (activeLogbook?.id && qso?.id) {
      loadQslImages(activeLogbook.id, qso.id);
    }
  }

  function closeQslModal() {
    if (qslDialogEl?.open) {
      qslDialogEl.close();
    }
    qslTarget = null;
    qslDraft = null;
    qslModalError = '';
    qslImageNotice = '';
    qslImages = [];
  }

  function handleQslBackdropClick(event) {
    if (event.target === qslDialogEl) {
      closeQslModal();
    }
  }

  function applyQuickPaperStatus(action) {
    if (!qslDraft?.paper) return;
    const today = todayUtcDate();
    if (action === 'received') {
      qslDraft.paper.rcvd = 'Y';
      if (!qslDraft.paper.rcvd_date) qslDraft.paper.rcvd_date = today;
    } else if (action === 'sent') {
      qslDraft.paper.sent = 'Y';
      if (!qslDraft.paper.sent_date) qslDraft.paper.sent_date = today;
    } else if (action === 'requested') {
      qslDraft.paper.sent = 'R';
      if (!qslDraft.paper.sent_date) qslDraft.paper.sent_date = today;
    }
  }

  function imagesForTab(tabKey) {
    if (tabKey === 'eqsl') {
      return qslImages.filter((img) => String(img.source || '').toLowerCase() === 'eqsl');
    }
    return qslImages.filter((img) => String(img.source || '').toLowerCase() !== 'eqsl');
  }

  function qslImageUrl(img) {
    if (!activeLogbook?.id || !qslTarget?.id || !img?.id) return '';
    return `/api/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qslTarget.id)}/qsl-images/${encodeURIComponent(img.id)}`;
  }

  async function loadQslImages(logbookId, qsoId) {
    if (!logbookId || !qsoId) return;
    qslImagesLoading = true;
    try {
      const res = await api.get(
        `/logbooks/${encodeURIComponent(logbookId)}/qsos/${encodeURIComponent(qsoId)}/qsl-images`
      );
      if (qslTarget?.id === qsoId) {
        qslImages = Array.isArray(res?.images) ? res.images : [];
      }
    } catch (err) {
      if (qslTarget?.id === qsoId) {
        qslModalError = err instanceof Error
          ? err.message
          : 'Could not load QSL card images. Try again.';
      }
    } finally {
      qslImagesLoading = false;
    }
  }

  async function handleCardImageUpload(event) {
    const inputEl = event.currentTarget;
    const file = inputEl.files?.[0];
    inputEl.value = '';
    if (!file || !activeLogbook?.id || !qslTarget?.id) return;

    qslImageUploading = true;
    qslModalError = '';
    qslImageNotice = '';

    const form = new FormData();
    form.append('file', file);
    form.append('side', qslImageSide);

    try {
      const res = await api.post(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qslTarget.id)}/qsl-images`,
        form
      );
      if (res?.image) {
        qslImages = [...qslImages, res.image];
      } else {
        await loadQslImages(activeLogbook.id, qslTarget.id);
      }
      qslImageNotice = `Uploaded ${file.name} (${qslImageSide}).`;
    } catch (err) {
      qslModalError = err instanceof Error
        ? err.message
        : 'Could not upload QSL card image. Try again.';
    } finally {
      qslImageUploading = false;
    }
  }

  async function handleFetchEqslImage() {
    if (!activeLogbook?.id || !qslTarget?.id) return;
    qslFetchingEqsl = true;
    qslModalError = '';
    qslImageNotice = '';

    try {
      const res = await api.post(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qslTarget.id)}/qsl-images/eqsl`
      );
      const jobSuffix = res?.job_id ? ` (job ${res.job_id})` : '';
      qslImageNotice = `Queued eQSL card image download${jobSuffix}. Refresh in a moment to view it.`;
    } catch (err) {
      qslModalError = err instanceof Error
        ? err.message
        : 'Could not enqueue eQSL card image download. Try again.';
    } finally {
      qslFetchingEqsl = false;
    }
  }

  async function handleDeleteQslImage(img) {
    if (!activeLogbook?.id || !qslTarget?.id || !img?.id) return;
    qslDeletingImageId = img.id;
    qslModalError = '';
    qslImageNotice = '';

    try {
      await api.delete(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qslTarget.id)}/qsl-images/${encodeURIComponent(img.id)}`
      );
      qslImages = qslImages.filter((item) => item.id !== img.id);
      qslImageNotice = `Deleted QSL image ${img.filename || img.id}.`;
    } catch (err) {
      qslModalError = err instanceof Error
        ? err.message
        : 'Could not delete QSL image. Try again.';
    } finally {
      qslDeletingImageId = '';
    }
  }

  async function saveQslChanges(event) {
    event.preventDefault();
    if (!qslTarget || !qslDraft || !activeLogbook?.id) return;

    qslSaving = true;
    qslModalError = '';
    actionNotice = '';
    actionError = '';

    const updatedPayload = {
      ...qslTarget,
      ...qslDraftToModelFields(qslDraft)
    };

    try {
      const res = await api.put(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qslTarget.id)}`,
        updatedPayload
      );
      const saved = res?.qso || updatedPayload;
      qsos = qsos.map((item) => (item.id === qslTarget.id ? { ...item, ...saved } : item));
      actionNotice = `Saved QSL status for ${qslTarget.call}.`;
      closeQslModal();
    } catch (err) {
      qslModalError = err instanceof Error
        ? err.message
        : 'Could not save QSL status. Try again.';
    } finally {
      qslSaving = false;
    }
  }

  function openEditModal(qso) {
    editTarget = qso;
    editActiveTab = 'edit-qso';
    editDraft = {
      ...qso,
      call: qso.call || '',
      band: qso.band || '20m',
      rx_band: qso.rx_band || '',
      mode: qso.mode || 'FT8',
      submode: qso.submode || '',
      rst_sent: qso.rst_sent || '',
      rst_rcvd: qso.rst_rcvd || '',
      name: qso.name || '',
      qth: qso.qth || '',
      grid: qso.grid || '',
      country: qso.country || '',
      dxcc: qso.dxcc ? String(qso.dxcc) : '',
      cq_zone: qso.cq_zone ? String(qso.cq_zone) : '',
      itu_zone: qso.itu_zone ? String(qso.itu_zone) : '',
      state: qso.state || '',
      county: qso.county || '',
      iota: qso.iota || '',
      sota_ref: qso.sota_ref || '',
      pota_ref: qso.pota_ref || '',
      wwff_ref: qso.wwff_ref || '',
      dok: qso.dok || '',
      station_location_id: qso.station_location_id ? String(qso.station_location_id) : '',
      operator: qso.operator || '',
      prop_mode: qso.prop_mode || '',
      sat_name: qso.sat_name || '',
      sat_mode: qso.sat_mode || '',
      comment: qso.comment || '',
      notes: qso.notes || ''
    };
    editDate = toDateInput(qso.qso_start);
    editTime = toTimeInput(qso.qso_start);
    editEndTime = qso.qso_end ? toTimeInput(qso.qso_end) : '';
    editFreqMHz = qso.freq_hz ? formatHzToMHz(qso.freq_hz) : '';
    editRxFreqMHz = qso.rx_freq_hz ? formatHzToMHz(qso.rx_freq_hz) : '';
    if (qso.radio_id) {
      editRadioId = String(qso.radio_id);
      const matchedRadio = radios.find((r) => String(r.id) === String(qso.radio_id));
      editMyRig = qso.my_rig || matchedRadio?.name || '';
    } else {
      editRadioId = '';
      editMyRig = qso.my_rig || '';
    }
    if (qso.antenna_id) {
      editAntennaId = String(qso.antenna_id);
      const matchedAntenna = antennas.find((a) => String(a.id) === String(qso.antenna_id));
      editMyAntenna = qso.my_antenna || matchedAntenna?.name || '';
    } else {
      editAntennaId = '';
      editMyAntenna = qso.my_antenna || '';
    }
    editTxPwr = Number(qso.tx_pwr) > 0 ? String(qso.tx_pwr) : '';
    const parsedExtra = parseExtraAdif(qso.extra_adif);
    editExtra = {
      CONTEST_ID: readExtraAdifKey(parsedExtra, 'CONTEST_ID'),
      STX: readExtraAdifKey(parsedExtra, 'STX'),
      SRX: readExtraAdifKey(parsedExtra, 'SRX'),
      STX_STRING: readExtraAdifKey(parsedExtra, 'STX_STRING'),
      SRX_STRING: readExtraAdifKey(parsedExtra, 'SRX_STRING'),
      ANT_PATH: readExtraAdifKey(parsedExtra, 'ANT_PATH').toUpperCase(),
      ANT_AZ: readExtraAdifKey(parsedExtra, 'ANT_AZ'),
      ANT_EL: readExtraAdifKey(parsedExtra, 'ANT_EL'),
      SIG: readExtraAdifKey(parsedExtra, 'SIG'),
      SIG_INFO: readExtraAdifKey(parsedExtra, 'SIG_INFO'),
      EMAIL: readExtraAdifKey(parsedExtra, 'EMAIL')
    };
    editModalError = '';
    editConfirmDelete = false;
    editDeleting = false;
    callbookUndoMap = {};
    callbookUpdateNotice = '';
    callbookUpdateWarnings = [];
    callbookUpdating = false;
    if (editDialogEl && !editDialogEl.open) {
      editDialogEl.showModal();
    }
  }

  function handleEditRadioPresetChange(event) {
    const val = event.currentTarget.value;
    if (val === '__custom__') {
      editRadioId = '';
    } else if (val === '') {
      editRadioId = '';
      editMyRig = '';
    } else {
      editRadioId = val;
      const matched = radios.find((r) => String(r.id) === val);
      if (matched) {
        editMyRig = matched.name;
      } else if (editTarget?.radio_id && String(editTarget.radio_id) === val) {
        editMyRig = editTarget.my_rig || '';
      }
    }
  }

  function handleEditMyRigInput(event) {
    editMyRig = event.currentTarget.value;
    editRadioId = '';
  }

  function handleEditAntennaPresetChange(event) {
    const val = event.currentTarget.value;
    if (val === '__custom__') {
      editAntennaId = '';
    } else if (val === '') {
      editAntennaId = '';
      editMyAntenna = '';
    } else {
      editAntennaId = val;
      const matched = antennas.find((a) => String(a.id) === val);
      if (matched) {
        editMyAntenna = matched.name;
      } else if (editTarget?.antenna_id && String(editTarget.antenna_id) === val) {
        editMyAntenna = editTarget.my_antenna || '';
      }
    }
  }

  function handleEditMyAntennaInput(event) {
    editMyAntenna = event.currentTarget.value;
    editAntennaId = '';
  }

  function openQslFromEdit() {
    const target = editTarget;
    if (!target) return;
    closeEditModal();
    openQslModal(target);
  }

  async function deleteFromEdit() {
    if (!activeLogbook?.id || !editTarget || editDeleting) return;
    editDeleting = true;
    editModalError = '';
    actionNotice = '';
    actionError = '';
    const target = editTarget;
    try {
      await api.delete(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(target.id)}`
      );
      qsos = qsos.filter((item) => item.id !== target.id);
      actionNotice = `Deleted contact ${target.call} (${formatUtc(target.qso_start)}).`;
      closeEditModal();
    } catch (err) {
      editModalError = err instanceof Error
        ? err.message
        : `Could not delete ${target.call}. Try again.`;
    } finally {
      editDeleting = false;
    }
  }

  let callbookUpdating = $state(false);
  let callbookUpdateNotice = $state('');
  let callbookUpdateWarnings = $state([]);
  let callbookUndoMap = $state({}); // fieldKey -> previous value before callbook update

  function isCallbookChanged(field) {
    return Object.prototype.hasOwnProperty.call(callbookUndoMap, field);
  }

  function undoCallbookField(field) {
    if (!editDraft || !isCallbookChanged(field)) return;
    editDraft[field] = callbookUndoMap[field];
    const next = { ...callbookUndoMap };
    delete next[field];
    callbookUndoMap = next;
  }

  async function handleUpdateEditFromCallbook() {
    if (!editDraft) return;
    const call = String(editDraft.call || editTarget?.call || '').trim().toUpperCase();
    if (call.length < 3) {
      editModalError = 'Enter a valid callsign before looking up the callbook.';
      return;
    }

    editModalError = '';
    callbookUpdateNotice = '';
    callbookUpdateWarnings = [];
    callbookUpdating = true;
    try {
      const data = await api.get(`/callbook/${encodeURIComponent(call)}`);
      if (!editDraft) return;
      callbookUpdateWarnings = Array.isArray(data?.warnings) ? data.warnings.filter(Boolean) : [];

      const candidates = {
        name: String(data?.name || '').trim(),
        qth: String(data?.qth || '').trim(),
        grid: String(data?.grid || data?.gridsquare || '').trim().toUpperCase(),
        dxcc: Number(data?.dxcc) > 0 ? String(data.dxcc) : '',
        country: String(data?.country || '').trim(),
        cq_zone: Number(data?.cq_zone) > 0 ? String(data.cq_zone) : '',
        itu_zone: Number(data?.itu_zone) > 0 ? String(data.itu_zone) : '',
        state: String(data?.state || '').trim().toUpperCase(),
        county: String(data?.county || '').trim(),
        iota: String(data?.iota || '').trim().toUpperCase()
      };

      const nextUndo = { ...callbookUndoMap };
      let changedCount = 0;

      const normalizeCountryKey = (val) =>
        String(val || '')
          .toLowerCase()
          .replace(/&/g, ' and ')
          .replace(/[^a-z0-9]+/g, ' ')
          .trim();

      for (const [field, incoming] of Object.entries(candidates)) {
        if (!incoming) continue;
        const current = String(editDraft[field] ?? '').trim();
        if (field === 'country' && current && normalizeCountryKey(current) === normalizeCountryKey(incoming)) {
          continue;
        }
        if (current !== incoming) {
          if (!Object.prototype.hasOwnProperty.call(nextUndo, field)) {
            nextUndo[field] = editDraft[field] ?? '';
          }
          editDraft[field] = incoming;
          changedCount += 1;
        }
      }

      callbookUndoMap = nextUndo;
      const source = data?.provider || data?.source ? ` (${data.provider || data.source})` : '';
      if (changedCount > 0) {
        editActiveTab = 'edit-awards';
        callbookUpdateNotice = `Updated ${changedCount} ${changedCount === 1 ? 'field' : 'fields'} from callbook${source}. Highlighted fields can be undone individually.`;
      } else {
        callbookUpdateNotice = `Callbook${source} matched existing contact details (no fields changed).`;
      }
    } catch (err) {
      if (Array.isArray(err?.data?.warnings)) {
        callbookUpdateWarnings = err.data.warnings.filter(Boolean);
      }
      editModalError =
        err instanceof Error ? err.message : 'Unable to look up callsign from callbook.';
    } finally {
      callbookUpdating = false;
    }
  }

  function closeEditModal() {
    if (editDialogEl?.open) {
      editDialogEl.close();
    }
    editTarget = null;
    editDraft = null;
    editModalError = '';
    editConfirmDelete = false;
    editDeleting = false;
    callbookUndoMap = {};
    callbookUpdateNotice = '';
    callbookUpdateWarnings = [];
    callbookUpdating = false;
  }

  function handleEditBackdropClick(event) {
    if (event.target === editDialogEl) {
      closeEditModal();
    }
  }

  async function handleEditGridBlur() {
    if (!editDraft) return;
    const trimmed = String(editDraft.grid || '').trim();
    if (trimmed.length < 4) return;
    const info = await lookupGrid(trimmed);
    if (!info || !editDraft) return;
    if (info.dxcc && !String(editDraft.dxcc || '').trim()) {
      editDraft.dxcc = String(info.dxcc);
    }
    if (info.cq_zone && !String(editDraft.cq_zone || '').trim()) {
      editDraft.cq_zone = String(info.cq_zone);
    }
    if (info.itu_zone && !String(editDraft.itu_zone || '').trim()) {
      editDraft.itu_zone = String(info.itu_zone);
    }
    if (info.state && !String(editDraft.state || '').trim()) {
      editDraft.state = info.state;
    }
    if (info.county && !String(editDraft.county || '').trim()) {
      editDraft.county = info.county;
    }
  }

  function handleEditModeChange(event) {
    if (!editDraft) return;
    const nextMode = event.currentTarget.value;
    editDraft.mode = nextMode;
    const subs = MODE_SUBMODES[nextMode] || [];
    editDraft.submode = subs.length > 0 ? subs[0] : '';
    const nextRst = defaultRst(nextMode, editDraft.submode, editDraft.prop_mode);
    editDraft.rst_sent = nextRst;
    editDraft.rst_rcvd = nextRst;
  }

  async function saveEditChanges(event) {
    event.preventDefault();
    if (!editTarget || !editDraft) return;

    const cleanCall = editDraft.call.trim().toUpperCase();
    if (!cleanCall) {
      editModalError = 'Callsign is required.';
      editActiveTab = 'edit-qso';
      return;
    }

    if (editDate && !/^\d{4}-\d{2}-\d{2}$/.test(editDate)) {
      editModalError = 'Enter a valid UTC date (YYYY-MM-DD).';
      editActiveTab = 'edit-qso';
      return;
    }
    if (editTime && !/^\d{2}:\d{2}(:\d{2})?$/.test(editTime)) {
      editModalError = 'Enter a valid UTC time (HH:MM or HH:MM:SS).';
      editActiveTab = 'edit-qso';
      return;
    }
    const cleanEndTime = editEndTime.trim();
    if (cleanEndTime && !/^\d{2}:\d{2}(:\d{2})?$/.test(cleanEndTime)) {
      editModalError = 'Enter a valid End UTC time (HH:MM or HH:MM:SS), or leave blank.';
      editActiveTab = 'edit-qso';
      return;
    }

    const parsedHz = editFreqMHz.trim() ? parseMHzToHz(editFreqMHz) : editTarget.freq_hz || 0;
    if (editFreqMHz.trim() && (parsedHz === null || parsedHz <= 0)) {
      editModalError = 'Enter a valid frequency in MHz, such as 14.074.';
      editActiveTab = 'edit-qso';
      return;
    }

    let parsedRxHz = 0;
    if (editRxFreqMHz.trim()) {
      const rxHz = parseMHzToHz(editRxFreqMHz);
      if (rxHz === null || rxHz <= 0) {
        editModalError = 'Enter a valid RX frequency in MHz, or leave blank.';
        editActiveTab = 'edit-qso';
        return;
      }
      parsedRxHz = rxHz;
    }

    let qsoStartIso = editTarget.qso_start;
    if (editDate && editTime) {
      const timeNormalized = editTime.length === 5 ? `${editTime}:00` : editTime;
      qsoStartIso = `${editDate}T${timeNormalized}Z`;
    }

    let qsoEndIso = null;
    if (cleanEndTime) {
      const endNorm = cleanEndTime.length === 5 ? `${cleanEndTime}:00` : cleanEndTime;
      const baseDate = editDate || toDateInput(editTarget.qso_start);
      if (baseDate) {
        let candidate = new Date(`${baseDate}T${endNorm}Z`);
        const startMs = Date.parse(qsoStartIso);
        if (Number.isFinite(startMs) && Number.isFinite(candidate.getTime()) && candidate.getTime() < startMs) {
          candidate = new Date(candidate.getTime() + 86400000);
        }
        if (Number.isFinite(candidate.getTime())) {
          qsoEndIso = candidate.toISOString();
        }
      }
    }

    editSaving = true;
    editModalError = '';
    actionNotice = '';
    actionError = '';

    const resolvedRadioId = editRadioId ? editRadioId : null;
    const resolvedMyRig = editMyRig.trim();
    const resolvedAntennaId = editAntennaId ? editAntennaId : null;
    const resolvedMyAntenna = editMyAntenna.trim();

    const parsedTxPwr = Number(editTxPwr);
    const resolvedTxPwr = Number.isFinite(parsedTxPwr) && parsedTxPwr > 0 ? parsedTxPwr : 0;

    // Merge edited Contest & Extra fields back into existing extra_adif without clobbering APP_* tags.
    const mergedExtra = { ...parseExtraAdif(editTarget.extra_adif) };
    let extraTouched = false;
    for (const key of EXTRA_ADIF_KEYS) {
      const rawVal = String(editExtra[key] ?? '').trim();
      const normalizedVal = key === 'ANT_PATH' ? rawVal.toUpperCase() : rawVal;
      // Remove any differently-cased duplicate before writing canonical uppercase key.
      for (const existingKey of Object.keys(mergedExtra)) {
        if (existingKey.toUpperCase() === key && existingKey !== key) {
          delete mergedExtra[existingKey];
          extraTouched = true;
        }
      }
      const prevVal = String(mergedExtra[key] ?? '').trim();
      if (normalizedVal) {
        if (prevVal !== normalizedVal) {
          mergedExtra[key] = normalizedVal;
          extraTouched = true;
        }
      } else if (Object.prototype.hasOwnProperty.call(mergedExtra, key)) {
        delete mergedExtra[key];
        extraTouched = true;
      }
    }
    const resolvedExtraAdif = extraTouched
      ? JSON.stringify(mergedExtra)
      : (editTarget.extra_adif || '');

    const payload = {
      ...editDraft,
      call: cleanCall,
      qso_start: qsoStartIso,
      qso_end: qsoEndIso,
      freq_hz: parsedHz,
      rx_band: editDraft.rx_band || '',
      rx_freq_hz: parsedRxHz,
      station_location_id: editDraft.station_location_id || editTarget.station_location_id,
      operator: editDraft.operator.trim().toUpperCase(),
      radio_id: resolvedRadioId,
      my_rig: resolvedMyRig,
      antenna_id: resolvedAntennaId,
      my_antenna: resolvedMyAntenna,
      tx_pwr: resolvedTxPwr,
      name: editDraft.name.trim(),
      qth: editDraft.qth.trim(),
      grid: editDraft.grid.trim().toUpperCase(),
      country: editDraft.country.trim(),
      dxcc: Number(editDraft.dxcc) || 0,
      cq_zone: Number(editDraft.cq_zone) || 0,
      itu_zone: Number(editDraft.itu_zone) || 0,
      state: editDraft.state.trim().toUpperCase(),
      county: editDraft.county.trim(),
      iota: editDraft.iota.trim().toUpperCase(),
      sota_ref: editDraft.sota_ref.trim().toUpperCase(),
      pota_ref: editDraft.pota_ref.trim().toUpperCase(),
      wwff_ref: editDraft.wwff_ref.trim().toUpperCase(),
      dok: editDraft.dok.trim().toUpperCase(),
      prop_mode: editDraft.prop_mode || '',
      sat_name: editDraft.prop_mode === 'SAT' ? editDraft.sat_name.trim().toUpperCase() : '',
      sat_mode: editDraft.prop_mode === 'SAT' ? editDraft.sat_mode : '',
      comment: editDraft.comment.trim(),
      notes: editDraft.notes.trim(),
      extra_adif: resolvedExtraAdif
    };

    try {
      const res = await api.put(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(editTarget.id)}`,
        payload
      );
      const saved = res?.qso || payload;
      qsos = qsos.map((item) => (item.id === editTarget.id ? { ...item, ...saved } : item));
      actionNotice = `Updated contact ${saved.call}.`;
      closeEditModal();
    } catch (err) {
      editModalError = err instanceof Error
        ? err.message
        : 'Could not update the contact. Try again.';
    } finally {
      editSaving = false;
    }
  }

  async function confirmDelete(qso) {
    if (!activeLogbook?.id) return;
    deletingId = qso.id;
    actionNotice = '';
    actionError = '';
    try {
      await api.delete(
        `/logbooks/${encodeURIComponent(activeLogbook.id)}/qsos/${encodeURIComponent(qso.id)}`
      );
      qsos = qsos.filter((item) => item.id !== qso.id);
      pendingDeleteId = '';
      actionNotice = `Deleted contact ${qso.call} (${formatUtc(qso.qso_start)}).`;
    } catch (err) {
      actionError = err instanceof Error
        ? err.message
        : `Could not delete ${qso.call}. Try again.`;
    } finally {
      deletingId = '';
    }
  }
</script>

<div class="flex flex-col gap-4">
  <!-- Compact page header -->
  <div class="flex flex-wrap items-baseline justify-between gap-2">
    <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Logbook</h1>
      {#if activeLogbook}
        <span class="text-sm text-muted">
          Station <span class="mono font-medium text-ink">{activeLocation?.station_callsign || activeLogbook.callsign}</span>{#if activeLocation?.name}{' '}({activeLocation.name}){/if}
          <span class="mx-1">/</span>
          Logbook <span class="font-medium text-ink">{activeLogbook.name}</span>
        </span>
      {/if}
    </div>
    {#if status === 'ready'}
      <span class="text-xs text-muted mono">
        Showing {filteredQsos.length} {filteredQsos.length === 1 ? 'contact' : 'contacts'}
      </span>
    {/if}
  </div>

  <!-- Collapsible Multi-Filter & Date Presets toolbar -->
  <section class="card overflow-hidden" aria-label="Search and filter contacts">
    <div class="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex flex-wrap items-center gap-2 min-w-0">
        <div
          class="inline-flex flex-wrap items-center gap-1 p-0.5 rounded-md border border-border bg-subtle"
          role="group"
          aria-label="Logbook views"
        >
          {#each VIEW_FILTER_PILLS as pill (pill.id)}
            {@const isActive = qslFilter === pill.id}
            <button
              type="button"
              class="px-2.5 py-1 rounded text-xs font-medium cursor-pointer border-0 transition-colors whitespace-nowrap {isActive
                ? 'bg-accent text-accent-contrast shadow-[var(--shadow-sm)]'
                : 'bg-transparent text-muted hover:text-ink'}"
              aria-pressed={isActive}
              onclick={() => (qslFilter = pill.id)}
            >
              {pill.label}
            </button>
          {/each}
        </div>

        <button
          type="button"
          class="btn btn-sm inline-flex items-center gap-1.5 {hasActiveFilters
            ? 'border-accent bg-confirmed-bg text-confirmed font-semibold'
            : ''}"
          aria-expanded={filtersOpen}
          aria-controls="logbook-filters-panel"
          onclick={() => (filtersOpen = !filtersOpen)}
        >
          <ListFilter class="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
          <span>Filters</span>
          {#if activeFilterCount > 0}
            <span class="inline-flex items-center justify-center min-w-[18px] h-[18px] px-1 rounded-full bg-accent text-accent-contrast text-[11px] font-bold mono leading-none">
              {activeFilterCount}
            </span>
          {/if}
        </button>

        {#if !filtersOpen && hasActiveFilters}
          <div class="flex flex-wrap items-center gap-1.5 text-xs text-muted">
            {#if datePreset !== 'all'}
              <span class="px-2 py-0.5 rounded bg-subtle border border-border text-ink">
                {DATE_PRESETS.find((p) => p.id === datePreset)?.label}
              </span>
            {/if}
            {#if searchQuery.trim()}
              <span class="px-2 py-0.5 rounded bg-subtle border border-border mono text-ink">
                {searchQuery.trim()}
              </span>
            {/if}
            {#if bandFilter}
              <span class="px-2 py-0.5 rounded bg-subtle border border-border mono text-ink">{bandFilter}</span>
            {/if}
            {#if modeFilter}
              <span class="px-2 py-0.5 rounded bg-subtle border border-border mono text-ink">{modeFilter}</span>
            {/if}
            {#if qslFilter === 'unconfirmed'}
              <span class="px-2 py-0.5 rounded bg-subtle border border-border text-ink">Unconfirmed</span>
            {/if}
          </div>
        {/if}
      </div>

      {#if hasActiveFilters}
        <button type="button" class="btn btn-ghost btn-sm text-muted hover:text-ink" onclick={clearFilters}>
          Clear filters
        </button>
      {/if}
    </div>

    {#if filtersOpen}
      <div id="logbook-filters-panel" class="px-3.5 pb-3.5 pt-2.5 border-t border-border-muted flex flex-col gap-3 bg-subtle/40">
        <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Date presets">
          <span class="text-xs font-medium text-muted mr-1">Date:</span>
          {#each DATE_PRESETS as preset (preset.id)}
            {@const isActive = datePreset === preset.id}
            <button
              type="button"
              class="px-2.5 py-1 rounded-md border text-xs font-medium cursor-pointer transition-colors {isActive
                ? 'bg-accent text-accent-contrast border-accent'
                : 'bg-surface border-border text-muted hover:text-ink'}"
              aria-pressed={isActive}
              onclick={() => (datePreset = preset.id)}
            >
              {preset.label}
            </button>
          {/each}
        </div>

        <div class="flex flex-wrap items-end gap-2.5">
          <div class="field flex-1 min-w-[200px]">
            <label for="logbook-search">Search callsign, entity, or grid</label>
            <input
              id="logbook-search"
              type="search"
              class="input mono"
              placeholder="VK2BKM, Japan, JO62"
              bind:value={searchQuery}
            />
          </div>

          <div class="field w-32">
            <label for="logbook-band">Band</label>
            <select id="logbook-band" class="select mono" bind:value={bandFilter}>
              <option value="">All bands</option>
              {#each FILTER_BANDS as b}
                <option value={b}>{b}</option>
              {/each}
            </select>
          </div>

          <div class="field w-32">
            <label for="logbook-mode">Mode</label>
            <select id="logbook-mode" class="select mono" bind:value={modeFilter}>
              <option value="">All modes</option>
              {#each modeOptions as m}
                <option value={m}>{m}</option>
              {/each}
            </select>
          </div>

          <div class="field w-40">
            <label for="logbook-qsl">QSL status</label>
            <select id="logbook-qsl" class="select" bind:value={qslFilter}>
              <option value="all">All QSOs</option>
              <option value="confirmed">Confirmed</option>
              <option value="paper">QSL cards</option>
              <option value="queued">Pending sync</option>
              <option value="unconfirmed">Unconfirmed</option>
            </select>
          </div>
        </div>
      </div>
    {/if}
  </section>

  {#if selectedVisibleQsos.length > 0}
    <section
      class="card px-3.5 py-2.5 border-accent/40 bg-confirmed-bg/40 flex flex-wrap items-center justify-between gap-2.5"
      aria-label="Bulk actions"
    >
      <div class="inline-flex items-center gap-2 text-xs font-semibold text-ink">
        <span class="mono">{selectedVisibleQsos.length} selected</span>
        <button
          type="button"
          class="text-xs font-medium text-muted hover:text-ink underline bg-transparent border-0 p-0 cursor-pointer"
          onclick={clearSelection}
          disabled={bulkBusy}
        >
          Clear
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          class="btn btn-sm"
          disabled={bulkBusy}
          onclick={openBulkEditModal}
        >
          <SlidersHorizontal class="w-3.5 h-3.5" aria-hidden="true" />
          <span>Bulk edit</span>
        </button>

        <button
          type="button"
          class="btn btn-sm"
          disabled={bulkBusy}
          onclick={openBulkCallbookModal}
        >
          <RefreshCw class="w-3.5 h-3.5 {bulkCallbookProgress ? 'animate-spin' : ''}" aria-hidden="true" />
          <span>{bulkCallbookProgress || 'Update from Callbook'}</span>
        </button>

        <select
          class="select !w-auto !h-8 !min-h-8 !py-0 !pl-2.5 !pr-7 text-xs"
          aria-label="Bulk set QSL status"
          disabled={bulkBusy}
          bind:value={bulkQslActionValue}
          onchange={(e) => runBulkQslUpdate(e.currentTarget.value)}
        >
          <option value="">QSL status...</option>
          <option value="paper_sent">Mark Paper QSL Sent</option>
          <option value="paper_rcvd">Mark Paper QSL Rcvd</option>
          <option value="lotw_queued">Mark LoTW Queued</option>
          <option value="lotw_sent">Mark LoTW Sent</option>
          <option value="qrz_queued">Mark QRZ Queued</option>
          <option value="eqsl_queued">Mark eQSL Queued</option>
          <option value="clublog_queued">Mark ClubLog Queued</option>
        </select>

        <button
          type="button"
          class="btn btn-sm"
          disabled={bulkBusy}
          onclick={runBulkExportAdif}
        >
          <Download class="w-3.5 h-3.5" aria-hidden="true" />
          <span>Export ADIF</span>
        </button>

        <button
          type="button"
          class="btn btn-sm"
          disabled={bulkBusy}
          onclick={openMoveModal}
        >
          <FolderInput class="w-3.5 h-3.5" aria-hidden="true" />
          <span>Move to logbook</span>
        </button>

        {#if bulkConfirmDelete}
          <button
            type="button"
            class="btn btn-danger btn-sm"
            disabled={bulkBusy}
            onclick={runBulkDelete}
          >
            {bulkBusy ? 'Deleting...' : `Confirm delete (${selectedVisibleQsos.length})`}
          </button>
          <button
            type="button"
            class="btn btn-sm"
            disabled={bulkBusy}
            onclick={() => (bulkConfirmDelete = false)}
          >
            Cancel
          </button>
        {:else}
          <button
            type="button"
            class="btn btn-danger btn-sm"
            disabled={bulkBusy}
            onclick={() => (bulkConfirmDelete = true)}
          >
            <Trash2 class="w-3.5 h-3.5" aria-hidden="true" />
            <span>Delete</span>
          </button>
        {/if}
      </div>
    </section>
  {/if}

  {#if actionNotice}
    <div class="alert alert-info" role="status">
      <p>{actionNotice}</p>
    </div>
  {/if}

  {#if actionError}
    <div class="alert alert-error" role="alert">
      <p>{actionError}</p>
    </div>
  {/if}

  {#if status === 'loading'}
    <StateBox
      state="loading"
      title="Loading logbook"
      message="Fetching matching contacts and QSL confirmation states."
    />
  {:else if status === 'error'}
    <StateBox
      state="error"
      title="Could not load logbook"
      message={errorMessage}
      onRetry={() => loadQsos(activeLogbook?.id || '', {
        search: searchQuery.trim(),
        band: bandFilter,
        mode: modeFilter,
        qsl_confirmed: qslFilter === 'confirmed' ? 'true' : ''
      })}
    />
  {:else if filteredQsos.length === 0}
    <StateBox
      state="empty"
      title="No matching contacts"
      message={hasActiveFilters
        ? 'No QSOs match the active search or filter criteria.'
        : 'No contacts have been logged in this logbook yet.'}
      retryLabel="Clear filters"
      onRetry={hasActiveFilters ? clearFilters : null}
    />
  {:else}
    <section class="card overflow-hidden" aria-label="Logged contacts">
      <div class="overflow-x-auto">
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col" class="w-9 pr-0">
                <input
                  type="checkbox"
                  class="accent-[var(--accent)] cursor-pointer align-middle"
                  aria-label="Select all visible contacts"
                  checked={allVisibleSelected}
                  indeterminate={someVisibleSelected}
                  onchange={toggleSelectAllVisible}
                />
              </th>
              <th scope="col" class="hidden sm:table-cell">UTC</th>
              <th scope="col">Callsign</th>
              <th scope="col" class="hidden md:table-cell">Entity</th>
              <th scope="col">Band / Mode</th>
              <th scope="col" class="hidden lg:table-cell">Frequency</th>
              <th scope="col" class="hidden md:table-cell">RST S/R</th>
              <th scope="col" class="hidden lg:table-cell">Grid</th>
              <th scope="col" class="hidden xl:table-cell">Activity</th>
              <th scope="col">QSL</th>
              <th scope="col">Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each filteredQsos as qso (qso.id)}
              {@const qslSet = normalizeQslSet(qso)}
              {@const club = isClubQso(qso)}
              {@const isSelected = selectedIdSet.has(qso.id)}
              <tr class={isSelected ? 'bg-confirmed-bg/35' : ''}>
                <td class="w-9 pr-0">
                  <input
                    type="checkbox"
                    class="accent-[var(--accent)] cursor-pointer align-middle"
                    aria-label={`Select ${qso.call}`}
                    checked={isSelected}
                    onchange={() => toggleRowSelection(qso.id)}
                  />
                </td>
                <td class="mono whitespace-nowrap text-xs text-muted hidden sm:table-cell">
                  {formatUtc(qso.qso_start)}
                </td>
                <td>
                  <div class="flex flex-col gap-0.5">
                    <button
                      type="button"
                      class="callsign text-accent hover:underline bg-transparent border-0 p-0 cursor-pointer text-left w-fit"
                      title={`View details for ${qso.call}`}
                      onclick={() => openDetailModal(qso)}
                    >
                      {qso.call}
                    </button>
                    <span class="mono text-[11px] text-muted sm:hidden">
                      {formatUtc(qso.qso_start)}
                    </span>
                    {#if club}
                      <span
                        class="inline-block w-fit px-1.5 py-0.5 rounded bg-queued-bg text-queued border border-queued/30 text-[11px] font-semibold mono"
                        title={`Station ${qso.station_callsign} operated by ${qso.operator}`}
                      >
                        Stn {qso.station_callsign} / Op {qso.operator}
                      </span>
                    {/if}
                  </div>
                </td>
                <td class="hidden md:table-cell">
                  <span class="inline-flex items-center gap-1.5 whitespace-nowrap">
                    <FlagIcon code={qso.country_code} name={qso.country} />
                    <span class="truncate max-w-[160px]">{qso.country || '--'}</span>
                  </span>
                </td>
                <td class="mono whitespace-nowrap">
                  <div class="font-medium text-ink">
                    {qso.band} <span class="text-muted font-normal">{qso.submode || qso.mode}</span>
                  </div>
                  {#if qso.prop_mode === 'SAT' && qso.sat_name}
                    <div class="text-xs text-muted">SAT {qso.sat_name}</div>
                  {:else if qso.prop_mode}
                    <div class="text-xs text-muted">{qso.prop_mode}</div>
                  {/if}
                </td>
                <td class="mono whitespace-nowrap hidden lg:table-cell text-xs">
                  {qso.freq_hz ? `${formatHzToMHz(qso.freq_hz)} MHz` : '--'}
                </td>
                <td class="mono whitespace-nowrap hidden md:table-cell text-xs">
                  {qso.rst_sent || '--'} / {qso.rst_rcvd || '--'}
                </td>
                <td class="mono hidden lg:table-cell text-xs">
                  <div>{qso.grid || '--'}</div>
                  {#if qso.distance_km}
                    <div class="text-muted">{formatDistance(qso.distance_km, displayPrefs?.units)}</div>
                  {/if}
                </td>
                <td class="hidden xl:table-cell">
                  <div class="inline-flex items-center gap-1.5">
                    <ActivityIndicator service="LoTW" lastSeen={qso.activity?.lotw_last_upload} />
                    <ActivityIndicator service="eQSL" lastSeen={qso.activity?.eqsl_last_upload} ag={Boolean(qso.activity?.eqsl_ag)} />
                  </div>
                </td>
                <td>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 bg-transparent border-0 p-0 cursor-pointer"
                    aria-label={`Manage QSL status for ${qso.call}`}
                    onclick={() => openQslModal(qso)}
                  >
                    {#each ROW_QSL_SERVICES as svc (svc.key)}
                      {@const svcState = qslSet[svc.key]}
                      {@const tip = qslServiceTooltip(svc.label, svcState)}
                      <span
                        class="inline-flex items-center gap-0.5 px-1 py-0.5 rounded border border-border-muted bg-subtle/70 text-[10px] mono leading-none"
                        title={tip}
                        aria-label={tip}
                      >
                        <span class="font-semibold text-muted">{svc.short}</span>
                        <span class={qslGlyphClass(svcState?.sent)} aria-hidden="true">▲</span>
                        <span class={qslGlyphClass(svcState?.rcvd)} aria-hidden="true">▼</span>
                      </span>
                    {/each}
                  </button>
                </td>
                <td>
                  {#if pendingDeleteId === qso.id}
                    <div class="inline-flex items-center gap-1 whitespace-nowrap">
                      <button
                        type="button"
                        class="btn btn-danger btn-sm"
                        disabled={deletingId === qso.id}
                        onclick={() => confirmDelete(qso)}
                      >
                        {deletingId === qso.id ? 'Deleting...' : 'Confirm'}
                      </button>
                      <button
                        type="button"
                        class="btn btn-sm"
                        disabled={deletingId === qso.id}
                        onclick={() => (pendingDeleteId = '')}
                      >
                        Cancel
                      </button>
                    </div>
                  {:else}
                    <div class="inline-flex items-center gap-1 whitespace-nowrap">
                      <button
                        type="button"
                        class="btn btn-sm btn-icon-sm"
                        title={`Manage QSL for ${qso.call}`}
                        aria-label={`Manage QSL for ${qso.call}`}
                        onclick={() => openQslModal(qso)}
                      >
                        <Mail class="w-3.5 h-3.5" aria-hidden="true" />
                      </button>
                      <button
                        type="button"
                        class="btn btn-sm btn-icon-sm"
                        title={`Edit QSO with ${qso.call}`}
                        aria-label={`Edit QSO with ${qso.call}`}
                        onclick={() => openEditModal(qso)}
                      >
                        <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
                      </button>
                      <button
                        type="button"
                        class="btn btn-danger btn-sm btn-icon-sm"
                        title={`Delete QSO with ${qso.call}`}
                        aria-label={`Delete QSO with ${qso.call}`}
                        onclick={() => (pendingDeleteId = qso.id)}
                      >
                        <Trash2 class="w-3.5 h-3.5" aria-hidden="true" />
                      </button>
                    </div>
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>

      {#if hasMore}
        <div class="card-footer justify-center">
          <button
            type="button"
            class="btn"
            disabled={loadingMore}
            onclick={handleLoadMore}
          >
            {loadingMore ? 'Loading more contacts...' : 'Load more'}
          </button>
        </div>
      {/if}
    </section>
  {/if}
</div>

{#if bulkCallbookModalOpen}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeBulkCallbookModal();
    }}
  >
    <div
      class="card w-full max-w-md"
      role="dialog"
      aria-modal="true"
      aria-labelledby="bulk-callbook-modal-title"
    >
      <div class="card-header">
        <div>
          <h2 id="bulk-callbook-modal-title" class="card-title">Update from Callbook</h2>
        </div>
      </div>
      <div class="card-body flex flex-col gap-3">
        <p class="text-sm text-ink">
          Do you want to update {selectedVisibleQsos.length} selected {selectedVisibleQsos.length === 1 ? 'contact' : 'contacts'} from the configured callbook(s)?
        </p>
        <ul class="text-xs text-muted list-disc pl-4 space-y-1 m-0">
          <li><strong>Yes</strong> fills only empty fields and leaves existing values untouched.</li>
          <li><strong>Force</strong> overwrites existing name, QTH, grid, state, county, IOTA, zones, and DXCC fields with callbook values.</li>
        </ul>
        <div class="flex flex-wrap items-center justify-end gap-2 pt-2 border-t border-border-muted">
          <button type="button" class="btn" onclick={closeBulkCallbookModal}>
            Cancel
          </button>
          <button type="button" class="btn btn-primary" onclick={() => runBulkCallbookUpdate(false)}>
            Yes
          </button>
          <button type="button" class="btn btn-danger" onclick={() => runBulkCallbookUpdate(true)}>
            Force
          </button>
        </div>
      </div>
    </div>
  </div>
{/if}

{#if bulkEditModalOpen}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeBulkEditModal();
    }}
  >
    <div
      class="card w-full max-w-xl max-h-[90vh] overflow-y-auto"
      role="dialog"
      aria-modal="true"
      aria-labelledby="bulk-edit-modal-title"
    >
      <div class="card-header">
        <div>
          <h2 id="bulk-edit-modal-title" class="card-title">
            Bulk edit {selectedVisibleQsos.length} {selectedVisibleQsos.length === 1 ? 'contact' : 'contacts'}
          </h2>
          <p class="card-subtitle">
            Only fields you set below will be changed; leave anything blank to keep its current value.
          </p>
        </div>
      </div>

      <form class="card-body flex flex-col gap-4" onsubmit={handleBulkEditSubmit} novalidate>
        {#if bulkEditError}
          <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink" role="alert">
            {bulkEditError}
          </div>
        {/if}

        <div class="field">
          <label for="bulk-station-location">Station location</label>
          <select id="bulk-station-location" class="select" bind:value={bulkStationId}>
            <option value="">Keep unchanged</option>
            {#each Array.isArray(activeLogbook?.locations) ? activeLogbook.locations : [] as loc (loc.id)}
              <option value={String(loc.id)}>
                {loc.name} ({loc.station_callsign}{loc.gridsquare ? ` · ${loc.gridsquare}` : ''})
              </option>
            {/each}
          </select>
          {#if bulkStationId}
            <label class="inline-flex items-center gap-2 text-xs text-ink mt-1.5 cursor-pointer">
              <input type="checkbox" class="accent-[var(--accent)]" bind:checked={bulkReapplyStation} />
              <span>Also reapply this station location's MY_* snapshot fields</span>
            </label>
          {/if}
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div class="flex flex-col gap-2">
            <div class="field">
              <label for="bulk-radio-preset">Radio preset</label>
              <select
                id="bulk-radio-preset"
                class="select"
                value={bulkRadioPreset}
                onchange={handleBulkRadioPresetChange}
              >
                <option value="">Keep unchanged</option>
                <option value="__clear__">Clear radio</option>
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
                <option value="__custom__">Custom / other</option>
              </select>
            </div>
            <div class="field">
              <label for="bulk-my-rig">Radio (MY_RIG)</label>
              <input
                id="bulk-my-rig"
                type="text"
                class="input"
                maxlength="128"
                placeholder="Type any custom or borrowed rig"
                disabled={bulkRadioPreset === '__clear__'}
                value={bulkMyRig}
                oninput={handleBulkMyRigInput}
              />
            </div>
          </div>

          <div class="flex flex-col gap-2">
            <div class="field">
              <label for="bulk-antenna-preset">Antenna preset</label>
              <select
                id="bulk-antenna-preset"
                class="select"
                value={bulkAntennaPreset}
                onchange={handleBulkAntennaPresetChange}
              >
                <option value="">Keep unchanged</option>
                <option value="__clear__">Clear antenna</option>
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
                <option value="__custom__">Custom / other</option>
              </select>
            </div>
            <div class="field">
              <label for="bulk-my-antenna">Antenna (MY_ANTENNA)</label>
              <input
                id="bulk-my-antenna"
                type="text"
                class="input"
                maxlength="128"
                placeholder="Type any custom or portable antenna"
                disabled={bulkAntennaPreset === '__clear__'}
                value={bulkMyAntenna}
                oninput={handleBulkMyAntennaInput}
              />
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div class="field">
            <label for="bulk-tx-pwr">TX power (W)</label>
            <input
              id="bulk-tx-pwr"
              type="text"
              inputmode="decimal"
              class="input mono"
              bind:value={bulkPowerWatts}
              placeholder="Leave blank"
            />
          </div>
          <div class="field">
            <label for="bulk-prop-mode">Propagation mode</label>
            <input
              id="bulk-prop-mode"
              type="text"
              class="input mono"
              bind:value={bulkPropMode}
              placeholder="e.g. SAT, F2"
            />
          </div>
          <div class="field">
            <label for="bulk-contest-id">Contest ID</label>
            <input
              id="bulk-contest-id"
              type="text"
              class="input mono"
              bind:value={bulkContestId}
              placeholder="e.g. ARRL-FD"
            />
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div class="field">
            <label for="bulk-my-pota">My POTA ref</label>
            <AwardRefInput id="bulk-my-pota" program="pota" bind:value={bulkMyPotaRef} placeholder="US-1234" />
          </div>
          <div class="field">
            <label for="bulk-my-sota">My SOTA ref</label>
            <AwardRefInput id="bulk-my-sota" program="sota" bind:value={bulkMySotaRef} placeholder="W0C/FR-001" />
          </div>
          <div class="field">
            <label for="bulk-my-wwff">My WWFF ref</label>
            <AwardRefInput id="bulk-my-wwff" program="wwff" bind:value={bulkMyWwffRef} placeholder="KFF-1234" />
          </div>
        </div>

        <div class="flex justify-end gap-2 pt-2 border-t border-border-muted">
          <button type="button" class="btn" disabled={bulkEditSubmitting} onclick={closeBulkEditModal}>
            Cancel
          </button>
          <button type="submit" class="btn btn-primary" disabled={bulkEditSubmitting}>
            {bulkEditSubmitting
              ? 'Applying...'
              : `Apply to ${selectedVisibleQsos.length} ${selectedVisibleQsos.length === 1 ? 'contact' : 'contacts'}`}
          </button>
        </div>
      </form>
    </div>
  </div>
{/if}

{#if moveModalOpen}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeMoveModal();
    }}
  >
    <div
      class="w-full max-w-lg rounded-xl border border-border bg-surface shadow-[var(--shadow-lg)] overflow-hidden flex flex-col max-h-[90vh]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="move-qso-modal-title"
    >
      <div class="px-5 py-3.5 border-b border-border flex items-center justify-between gap-3">
        <div>
          <h2 id="move-qso-modal-title" class="text-base font-semibold text-ink">
            Move {selectedVisibleQsos.length} {selectedVisibleQsos.length === 1 ? 'contact' : 'contacts'} to another logbook
          </h2>
          <p class="text-xs text-muted mt-0.5">
            Historical station snapshots stay intact on each QSO after moving.
          </p>
        </div>
      </div>

      <div class="p-5 overflow-y-auto flex flex-col gap-4">
        {#if moveError}
          <div class="px-3 py-2 rounded-md border border-alert/40 bg-alert-bg text-alert text-sm" role="alert">
            {moveError}
          </div>
        {/if}

        <div class="field">
          <div class="flex items-center justify-between gap-2">
            <label for="move-target-logbook">Destination logbook</label>
            <button
              type="button"
              class="btn btn-sm"
              onclick={() => {
                moveShowCreateForm = !moveShowCreateForm;
                moveError = '';
              }}
            >
              <Plus class="w-3.5 h-3.5" aria-hidden="true" />
              <span>{moveShowCreateForm ? 'Hide new logbook form' : 'Create new logbook'}</span>
            </button>
          </div>
          {#if availableMoveTargets.length === 0}
            <p class="text-sm text-muted">
              No other logbooks exist yet. Create one below to move these contacts into it.
            </p>
          {:else}
            <select
              id="move-target-logbook"
              class="select"
              bind:value={moveTargetLogbookId}
            >
              {#each availableMoveTargets as lb (lb.id)}
                <option value={String(lb.id)}>
                  {lb.name} ({lb.callsign || lb.station_callsign})
                </option>
              {/each}
            </select>
          {/if}
        </div>

        {#if moveShowCreateForm}
          <form
            class="p-4 rounded-lg border border-border-muted bg-subtle flex flex-col gap-3"
            onsubmit={handleCreateMoveTargetLogbook}
            novalidate
          >
            <h3 class="text-sm font-semibold text-ink">New logbook</h3>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div class="field">
                <label for="move-new-lb-name">Name</label>
                <input
                  id="move-new-lb-name"
                  type="text"
                  class="input"
                  bind:value={moveNewLbName}
                  placeholder="POTA / Portable"
                  required
                />
              </div>
              <div class="field">
                <label for="move-new-lb-call">Station callsign</label>
                <input
                  id="move-new-lb-call"
                  type="text"
                  class="input mono uppercase"
                  bind:value={moveNewLbCallsign}
                  placeholder="KF0ACN"
                  required
                />
              </div>
            </div>
            <div class="field">
              <label for="move-new-lb-desc">Description (optional)</label>
              <input
                id="move-new-lb-desc"
                type="text"
                class="input"
                bind:value={moveNewLbDescription}
                placeholder="Portable activations"
              />
            </div>
            <div class="flex justify-end">
              <button
                type="submit"
                class="btn btn-sm btn-primary"
                disabled={moveCreatingLb}
              >
                {moveCreatingLb ? 'Creating...' : 'Create & select logbook'}
              </button>
            </div>
          </form>
        {/if}
      </div>

      <div class="px-5 py-3 border-t border-border bg-subtle/50 flex items-center justify-end gap-2">
        <button type="button" class="btn" disabled={moveSubmitting} onclick={closeMoveModal}>
          Cancel
        </button>
        <button
          type="button"
          class="btn btn-primary"
          disabled={moveSubmitting || !moveTargetLogbookId}
          onclick={runBulkMove}
        >
          <FolderInput class="w-4 h-4" aria-hidden="true" />
          <span>
            {moveSubmitting
              ? 'Moving...'
              : `Move ${selectedVisibleQsos.length} ${selectedVisibleQsos.length === 1 ? 'contact' : 'contacts'}`}
          </span>
        </button>
      </div>
    </div>
  </div>
{/if}

<!-- Wavelog-style QSL management modal -->
<dialog
  bind:this={qslDialogEl}
  class="sb-dialog m-auto w-[min(740px,calc(100vw-2rem))]"
  aria-labelledby="qsl-modal-title"
  onclick={handleQslBackdropClick}
  oncancel={() => {
    qslTarget = null;
    qslDraft = null;
    qslModalError = '';
    qslImageNotice = '';
    qslImages = [];
  }}
>
  {#if qslTarget && qslDraft}
    <form class="flex flex-col max-h-[90vh]" onsubmit={saveQslChanges}>
      <div class="card-header">
        <div>
          <h2 id="qsl-modal-title" class="card-title">
            QSL status for <span class="callsign">{qslTarget.call}</span>
          </h2>
          <p class="card-subtitle flex flex-wrap gap-2 mono text-xs">
            <span>{formatUtc(qslTarget.qso_start)}</span>
            <span>{qslTarget.band}</span>
            <span>{qslTarget.submode || qslTarget.mode}</span>
          </p>
        </div>
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          aria-label="Close QSL dialog"
          onclick={closeQslModal}
        >
          <X class="w-4 h-4" aria-hidden="true" />
        </button>
      </div>

      <div class="px-5 pt-2 bg-subtle border-b border-border-muted">
        <TabBar
          tabs={qslTabItems}
          active={qslActiveTab}
          compact={true}
          ariaLabel="QSL services"
          onSelect={(id) => (qslActiveTab = id)}
        />
      </div>

      <div class="modal-body form-grid">
        {#if qslModalError}
          <div class="alert alert-error" role="alert">
            <p>{qslModalError}</p>
          </div>
        {/if}

        {#each visibleQslTabs as tab}
          {#if qslActiveTab === `qsl-${tab.key}`}
            {@const current = qslDraft[tab.key]}
            <div
              id={`panel-qsl-${tab.key}`}
              role="tabpanel"
              aria-labelledby={`tab-qsl-${tab.key}`}
              class="form-grid"
            >
              {#if tab.key === 'paper'}
                <div class="flex flex-wrap items-center gap-2 pb-1">
                  <span class="text-xs font-medium text-muted">Quick actions:</span>
                  <button
                    type="button"
                    class="btn btn-sm"
                    onclick={() => applyQuickPaperStatus('received')}
                  >
                    Mark received
                  </button>
                  <button
                    type="button"
                    class="btn btn-sm"
                    onclick={() => applyQuickPaperStatus('sent')}
                  >
                    Mark sent
                  </button>
                  <button
                    type="button"
                    class="btn btn-sm"
                    onclick={() => applyQuickPaperStatus('requested')}
                  >
                    Mark requested
                  </button>
                </div>
              {/if}

              <div class="form-row">
                <div class="field">
                  <label for={`qsl-sent-${tab.key}`}>Sent status (ADIF)</label>
                  <select
                    id={`qsl-sent-${tab.key}`}
                    class="select"
                    bind:value={current.sent}
                  >
                    {#each ADIF_SENT_OPTIONS as opt}
                      <option value={opt.value}>{opt.label}</option>
                    {/each}
                  </select>
                </div>

                {#if tab.supportsRcvd}
                  <div class="field">
                    <label for={`qsl-rcvd-${tab.key}`}>Received status (ADIF)</label>
                    <select
                      id={`qsl-rcvd-${tab.key}`}
                      class="select"
                      bind:value={current.rcvd}
                    >
                      {#each ADIF_RCVD_OPTIONS as opt}
                        <option value={opt.value}>{opt.label}</option>
                      {/each}
                    </select>
                  </div>
                {/if}
              </div>

              {#if tab.key === 'paper'}
                <div class="field">
                  <label for="qsl-sent-via-paper">Sent method (QSL_SENT_VIA)</label>
                  <select
                    id="qsl-sent-via-paper"
                    class="select"
                    bind:value={current.sent_via}
                  >
                    {#each QSL_SENT_VIA_OPTIONS as opt}
                      <option value={opt.value}>{opt.label}</option>
                    {/each}
                  </select>
                </div>
              {/if}

              <div class="form-row">
                <div class="field">
                  <label for={`qsl-sent-date-${tab.key}`}>Sent date (UTC)</label>
                  <input
                    id={`qsl-sent-date-${tab.key}`}
                    type="date"
                    class="input mono"
                    bind:value={current.sent_date}
                  />
                </div>

                {#if tab.supportsRcvd}
                  <div class="field">
                    <label for={`qsl-rcvd-date-${tab.key}`}>Received date (UTC)</label>
                    <input
                      id={`qsl-rcvd-date-${tab.key}`}
                      type="date"
                      class="input mono"
                      bind:value={current.rcvd_date}
                    />
                  </div>
                {/if}
              </div>

              {#if tab.supportsMsg}
                <div class="form-row">
                  <div class="field">
                    <label for={`qsl-msg-sent-${tab.key}`}>QSL Msg (S)</label>
                    <input
                      id={`qsl-msg-sent-${tab.key}`}
                      type="text"
                      class="input"
                      placeholder="TNX QSO 73"
                      bind:value={qslDraft.msg_sent}
                    />
                  </div>

                  <div class="field">
                    <label for={`qsl-msg-rcvd-${tab.key}`}>QSL Msg (R)</label>
                    <input
                      id={`qsl-msg-rcvd-${tab.key}`}
                      type="text"
                      class="input"
                      placeholder={tab.key === 'eqsl' ? 'eQSL message received' : 'Confirmed via bureau'}
                      bind:value={qslDraft.msg_rcvd}
                    />
                  </div>
                </div>
              {/if}

              {#if tab.supportsImage}
                {@const tabImages = imagesForTab(tab.key)}
                <div class="rounded-md border border-border bg-subtle p-4 flex flex-col gap-3">
                  <div class="flex flex-wrap items-center justify-between gap-3">
                    <div>
                      <h3 class="text-sm font-semibold text-ink">{tab.label} images</h3>
                      <p class="field-hint">
                        {tab.key === 'paper'
                          ? 'Upload JPEG, PNG, GIF, or WebP scans of the front or back of the paper QSL card.'
                          : 'Pull the electronic card image from eQSL.cc or refresh stored images.'}
                      </p>
                    </div>
                    <div class="inline-flex flex-wrap items-center gap-2">
                      {#if tab.key === 'paper'}
                        <select
                          class="select w-auto min-h-[30px] py-1 px-2 text-xs"
                          aria-label="QSL card side"
                          bind:value={qslImageSide}
                          disabled={qslImageUploading}
                        >
                          <option value="front">Front</option>
                          <option value="back">Back</option>
                        </select>
                        <label
                          class="btn btn-sm relative cursor-pointer {qslImageUploading
                            ? 'opacity-60 pointer-events-none'
                            : ''}"
                        >
                          <span>{qslImageUploading ? 'Uploading...' : 'Upload image'}</span>
                          <input
                            type="file"
                            accept="image/jpeg,image/png,image/gif,image/webp"
                            class="sr-only"
                            disabled={qslImageUploading}
                            onchange={handleCardImageUpload}
                          />
                        </label>
                      {:else}
                        <button
                          type="button"
                          class="btn btn-sm"
                          disabled={qslFetchingEqsl}
                          onclick={handleFetchEqslImage}
                        >
                          {qslFetchingEqsl ? 'Queuing...' : 'Pull from eQSL'}
                        </button>
                        <button
                          type="button"
                          class="btn btn-sm"
                          disabled={qslImagesLoading}
                          onclick={() => loadQslImages(activeLogbook?.id, qslTarget?.id)}
                        >
                          {qslImagesLoading ? 'Refreshing...' : 'Refresh'}
                        </button>
                      {/if}
                    </div>
                  </div>

                  {#if qslImageNotice}
                    <div class="alert alert-info py-2 px-3 text-xs" role="status">
                      <p>{qslImageNotice}</p>
                    </div>
                  {/if}

                  {#if qslImagesLoading && tabImages.length === 0}
                    <div class="p-4 border border-dashed border-border rounded text-center text-xs text-muted bg-surface">
                      Loading QSL images...
                    </div>
                  {:else if tabImages.length > 0}
                    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                      {#each tabImages as img (img.id)}
                        <div class="flex flex-col gap-2">
                          <img
                            src={qslImageUrl(img)}
                            alt={`${tab.label} ${img.side || 'front'} image for ${qslTarget.call}`}
                            loading="lazy"
                            class="max-w-full max-h-[220px] object-contain rounded border border-border bg-surface"
                          />
                          <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
                            <span class="mono truncate">
                              {img.filename || img.id}
                              {#if img.side}
                                ({img.side})
                              {/if}
                              {#if img.size}
                                {Math.max(1, Math.round(img.size / 1024))} KB
                              {/if}
                            </span>
                            <button
                              type="button"
                              class="btn btn-danger btn-sm"
                              disabled={qslDeletingImageId === img.id}
                              onclick={() => handleDeleteQslImage(img)}
                            >
                              {qslDeletingImageId === img.id ? 'Deleting...' : 'Delete'}
                            </button>
                          </div>
                        </div>
                      {/each}
                    </div>
                  {:else}
                    <div class="p-4 border border-dashed border-border rounded text-center text-xs text-muted bg-surface">
                      {tab.key === 'paper'
                        ? 'No paper QSL card images uploaded yet.'
                        : 'No eQSL card image fetched yet.'}
                    </div>
                  {/if}
                </div>
              {/if}
            </div>
          {/if}
        {/each}
      </div>

      <div class="card-footer">
        <button type="button" class="btn" onclick={closeQslModal} disabled={qslSaving}>
          Cancel
        </button>
        <button type="submit" class="btn btn-primary" disabled={qslSaving}>
          {qslSaving ? 'Saving...' : 'Save QSL changes'}
        </button>
      </div>
    </form>
  {/if}
</dialog>

<!-- 6-tab Edit QSO modal -->
<dialog
  bind:this={editDialogEl}
  class="sb-dialog m-auto w-[min(740px,calc(100vw-2rem))]"
  aria-labelledby="edit-modal-title"
  onclick={handleEditBackdropClick}
  oncancel={() => {
    editTarget = null;
    editDraft = null;
    editModalError = '';
    editConfirmDelete = false;
    editDeleting = false;
  }}
>
  {#if editTarget && editDraft}
    <form class="flex flex-col max-h-[90vh]" onsubmit={saveEditChanges}>
      <div class="card-header">
        <div>
          <h2 id="edit-modal-title" class="card-title">
            Edit contact <span class="callsign">{editTarget.call}</span>
          </h2>
          <p class="card-subtitle mono text-xs">
            Logged {formatUtc(editTarget.qso_start)}
          </p>
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-sm"
            disabled={callbookUpdating || editSaving || editDeleting}
            onclick={handleUpdateEditFromCallbook}
          >
            <BookOpen class="w-3.5 h-3.5" aria-hidden="true" />
            <span>{callbookUpdating ? 'Looking up...' : 'Update from Callbook'}</span>
          </button>
        </div>
      </div>

      <div class="px-5 pt-2 bg-subtle border-b border-border-muted">
        <TabBar
          tabs={EDIT_TABS}
          active={editActiveTab}
          compact={true}
          ariaLabel="Edit QSO sections"
          onSelect={(id) => (editActiveTab = id)}
        />
      </div>

      <div class="modal-body form-grid">
        {#if editModalError}
          <div class="alert alert-error" role="alert">
            <p>{editModalError}</p>
          </div>
        {/if}
        {#if callbookUpdateNotice}
          <div class="px-3 py-2 rounded-md border border-worked/40 bg-worked-bg text-ink text-xs" role="status">
            {callbookUpdateNotice}
          </div>
        {/if}
        {#if callbookUpdateWarnings.length > 0}
          <div class="alert alert-error text-xs flex flex-col gap-1" role="alert">
            {#each callbookUpdateWarnings as warn}
              <p class="m-0">{warn}</p>
            {/each}
          </div>
        {/if}

        {#if editActiveTab === 'edit-qso'}
          <div id="panel-edit-qso" role="tabpanel" aria-labelledby="tab-edit-qso" class="form-grid">
            <div class="grid grid-cols-1 sm:grid-cols-4 gap-3">
              <div class="field">
                <label for="edit-call">Callsign</label>
                <input
                  id="edit-call"
                  type="text"
                  class="input mono uppercase font-semibold"
                  bind:value={editDraft.call}
                  required
                />
              </div>

              <div class="field">
                <label for="edit-date">UTC date</label>
                <input id="edit-date" type="date" class="input mono" bind:value={editDate} />
              </div>

              <div class="field">
                <label for="edit-time">Start UTC</label>
                <input
                  id="edit-time"
                  type="text"
                  class="input mono"
                  placeholder="14:30:00"
                  bind:value={editTime}
                />
              </div>

              <div class="field">
                <label for="edit-end-time">End UTC (optional)</label>
                <input
                  id="edit-end-time"
                  type="text"
                  class="input mono"
                  placeholder="14:35:00"
                  bind:value={editEndTime}
                />
              </div>
            </div>

            <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <div class="field">
                <label for="edit-band">Band</label>
                <select id="edit-band" class="select mono" bind:value={editDraft.band}>
                  {#each FILTER_BANDS as b}
                    <option value={b}>{b}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="edit-freq">Freq (MHz)</label>
                <input
                  id="edit-freq"
                  type="text"
                  inputmode="decimal"
                  class="input mono"
                  bind:value={editFreqMHz}
                />
              </div>

              <div class="field">
                <label for="edit-mode">Mode</label>
                <select
                  id="edit-mode"
                  class="select mono"
                  value={editDraft.mode}
                  onchange={handleEditModeChange}
                >
                  {#each editModeOptions as m}
                    <option value={m}>{m}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="edit-submode">Submode</label>
                {#if editAvailableSubmodes.length > 0}
                  <select id="edit-submode" class="select mono" bind:value={editDraft.submode}>
                    <option value="">None</option>
                    {#each editAvailableSubmodes as sub}
                      <option value={sub}>{sub}</option>
                    {/each}
                  </select>
                {:else}
                  <input
                    id="edit-submode"
                    type="text"
                    class="input mono"
                    placeholder="Optional"
                    bind:value={editDraft.submode}
                  />
                {/if}
              </div>
            </div>

            <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <div class="field">
                <label for="edit-rx-band">RX band</label>
                <select id="edit-rx-band" class="select mono" bind:value={editDraft.rx_band}>
                  <option value="">Same as TX</option>
                  {#each FILTER_BANDS as b}
                    <option value={b}>{b}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="edit-rx-freq">RX freq (MHz)</label>
                <input
                  id="edit-rx-freq"
                  type="text"
                  inputmode="decimal"
                  class="input mono"
                  placeholder="Optional"
                  bind:value={editRxFreqMHz}
                />
              </div>

              <div class="field">
                <label for="edit-rst-sent">RST sent</label>
                <input id="edit-rst-sent" type="text" class="input mono" bind:value={editDraft.rst_sent} />
              </div>

              <div class="field">
                <label for="edit-rst-rcvd">RST received</label>
                <input id="edit-rst-rcvd" type="text" class="input mono" bind:value={editDraft.rst_rcvd} />
              </div>
            </div>
          </div>
        {:else if editActiveTab === 'edit-awards'}
          <div id="panel-edit-awards" role="tabpanel" aria-labelledby="tab-edit-awards" class="form-grid">
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div class="field {isCallbookChanged('name') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-name">Operator name</label>
                  {#if isCallbookChanged('name')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.name || '(empty)'}"`} onclick={() => undoCallbookField('name')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input id="edit-name" type="text" class="input" bind:value={editDraft.name} />
              </div>

              <div class="field {isCallbookChanged('qth') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-qth">QTH</label>
                  {#if isCallbookChanged('qth')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.qth || '(empty)'}"`} onclick={() => undoCallbookField('qth')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input id="edit-qth" type="text" class="input" bind:value={editDraft.qth} />
              </div>

              <div class="field {isCallbookChanged('grid') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-grid">Grid square</label>
                  {#if isCallbookChanged('grid')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.grid || '(empty)'}"`} onclick={() => undoCallbookField('grid')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input
                  id="edit-grid"
                  type="text"
                  class="input mono uppercase"
                  bind:value={editDraft.grid}
                  onblur={handleEditGridBlur}
                />
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-4 gap-3">
              <div class="field sm:col-span-2 {isCallbookChanged('dxcc') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-dxcc">DXCC</label>
                  {#if isCallbookChanged('dxcc')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.dxcc || '(empty)'}"`} onclick={() => undoCallbookField('dxcc')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <DxccSelect
                  id="edit-dxcc"
                  bind:value={editDraft.dxcc}
                  allowEmpty={true}
                  emptyLabel="Select DXCC entity"
                />
              </div>

              <div class="field {isCallbookChanged('cq_zone') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-cq">CQ zone</label>
                  {#if isCallbookChanged('cq_zone')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.cq_zone || '(empty)'}"`} onclick={() => undoCallbookField('cq_zone')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input id="edit-cq" type="text" inputmode="numeric" class="input mono" bind:value={editDraft.cq_zone} />
              </div>

              <div class="field {isCallbookChanged('itu_zone') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-itu">ITU zone</label>
                  {#if isCallbookChanged('itu_zone')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.itu_zone || '(empty)'}"`} onclick={() => undoCallbookField('itu_zone')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input id="edit-itu" type="text" inputmode="numeric" class="input mono" bind:value={editDraft.itu_zone} />
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div class="field {isCallbookChanged('country') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-country">Country</label>
                  {#if isCallbookChanged('country')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.country || '(empty)'}"`} onclick={() => undoCallbookField('country')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input id="edit-country" type="text" class="input" bind:value={editDraft.country} />
              </div>

              <div class="field {isCallbookChanged('state') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-state">State</label>
                  {#if isCallbookChanged('state')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.state || '(empty)'}"`} onclick={() => undoCallbookField('state')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input id="edit-state" type="text" class="input mono uppercase" bind:value={editDraft.state} />
              </div>

              <div class="field {isCallbookChanged('county') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-county">County</label>
                  {#if isCallbookChanged('county')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.county || '(empty)'}"`} onclick={() => undoCallbookField('county')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <input id="edit-county" type="text" class="input" bind:value={editDraft.county} />
              </div>
            </div>

            <div class="grid grid-cols-2 sm:grid-cols-5 gap-3">
              <div class="field {isCallbookChanged('iota') ? 'rounded-md p-2 -m-1 bg-worked-bg/70 ring-1 ring-worked/50' : ''}">
                <div class="flex items-center justify-between gap-1">
                  <label for="edit-iota">IOTA</label>
                  {#if isCallbookChanged('iota')}
                    <button type="button" class="btn btn-ghost btn-sm h-6 min-h-0 px-1.5 text-xs text-worked" title={`Revert to "${callbookUndoMap.iota || '(empty)'}"`} onclick={() => undoCallbookField('iota')}>
                      <Undo2 class="w-3 h-3" aria-hidden="true" />
                      <span>Undo</span>
                    </button>
                  {/if}
                </div>
                <AwardRefInput id="edit-iota" program="iota" bind:value={editDraft.iota} placeholder="NA-099" />
              </div>

              <div class="field">
                <label for="edit-sota">SOTA</label>
                <AwardRefInput id="edit-sota" program="sota" bind:value={editDraft.sota_ref} placeholder="W0C/FR-004" />
              </div>

              <div class="field">
                <label for="edit-pota">POTA</label>
                <AwardRefInput id="edit-pota" program="pota" bind:value={editDraft.pota_ref} placeholder="US-2485" />
              </div>

              <div class="field">
                <label for="edit-wwff">WWFF</label>
                <AwardRefInput id="edit-wwff" program="wwff" bind:value={editDraft.wwff_ref} placeholder="KFF-2485" />
              </div>

              <div class="field">
                <label for="edit-dok">DOK</label>
                <AwardRefInput id="edit-dok" program="dok" bind:value={editDraft.dok} placeholder="A01" />
              </div>
            </div>
          </div>
        {:else if editActiveTab === 'edit-satellite'}
          <div id="panel-edit-satellite" role="tabpanel" aria-labelledby="tab-edit-satellite" class="form-grid">
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div class="field">
                <label for="edit-prop-mode">Propagation mode</label>
                <select id="edit-prop-mode" class="select" bind:value={editDraft.prop_mode}>
                  {#each PROP_MODES as pm}
                    <option value={pm.value}>{pm.label}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="edit-sat-name">Satellite name</label>
                <input
                  id="edit-sat-name"
                  type="text"
                  list="edit-sat-options"
                  class="input mono uppercase"
                  placeholder="AO-91"
                  bind:value={editDraft.sat_name}
                />
                <datalist id="edit-sat-options">
                  {#each SATELLITES as sat}
                    <option value={sat}></option>
                  {/each}
                </datalist>
              </div>

              <div class="field">
                <label for="edit-sat-mode">Satellite mode</label>
                <select id="edit-sat-mode" class="select mono" bind:value={editDraft.sat_mode}>
                  {#each SAT_MODES as sm}
                    <option value={sm}>{sm || 'None'}</option>
                  {/each}
                </select>
              </div>
            </div>
            <p class="text-xs text-muted m-0">
              Split RX band and RX frequency are editable directly on the QSO tab.
            </p>
          </div>
        {:else if editActiveTab === 'edit-notes'}
          <div id="panel-edit-notes" role="tabpanel" aria-labelledby="tab-edit-notes" class="form-grid">
            <div class="field">
              <label for="edit-comment">Comment (exported to ADIF)</label>
              <textarea
                id="edit-comment"
                class="textarea"
                placeholder="Rig, antenna, power, or public QSO remarks"
                bind:value={editDraft.comment}
              ></textarea>
            </div>

            <div class="field">
              <label for="edit-notes">Private notes</label>
              <textarea
                id="edit-notes"
                class="textarea"
                placeholder="Private logbook notes"
                bind:value={editDraft.notes}
              ></textarea>
            </div>
          </div>
        {:else if editActiveTab === 'edit-station'}
          <div id="panel-edit-station" role="tabpanel" aria-labelledby="tab-edit-station" class="form-grid">
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div class="field">
                <label for="edit-station-location">Station location</label>
                <select
                  id="edit-station-location"
                  class="select"
                  bind:value={editDraft.station_location_id}
                >
                  {#if editDraft.station_location_id && !(Array.isArray(activeLogbook?.locations) && activeLogbook.locations.some((loc) => String(loc.id) === String(editDraft.station_location_id)))}
                    <option value={editDraft.station_location_id}>
                      {editTarget.station_callsign || 'Original station location'} (original)
                    </option>
                  {/if}
                  {#each Array.isArray(activeLogbook?.locations) ? activeLogbook.locations : [] as loc (loc.id)}
                    <option value={String(loc.id)}>
                      {loc.name} ({loc.station_callsign}{loc.gridsquare ? ` / ${loc.gridsquare}` : ''})
                    </option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="edit-operator">Operator callsign</label>
                <input
                  id="edit-operator"
                  type="text"
                  class="input mono uppercase"
                  placeholder="Operator callsign"
                  bind:value={editDraft.operator}
                />
              </div>
            </div>

            <div class="pt-3 border-t border-border-muted grid grid-cols-1 sm:grid-cols-2 gap-4">
              <div class="flex flex-col gap-2">
                <div class="field">
                  <label for="edit-radio-preset">Radio preset</label>
                  <select
                    id="edit-radio-preset"
                    class="select"
                    value={editRadioId || (editMyRig.trim() ? '__custom__' : '')}
                    onchange={handleEditRadioPresetChange}
                  >
                    <option value="">None</option>
                    {#if editPreservedRadio}
                      <option value={editPreservedRadio.id}>{editPreservedRadio.label}</option>
                    {/if}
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
                    <option value="__custom__">Custom / other</option>
                  </select>
                </div>

                <div class="field">
                  <label for="edit-my-rig">Radio (MY_RIG)</label>
                  <input
                    id="edit-my-rig"
                    type="text"
                    class="input"
                    maxlength="128"
                    placeholder="e.g. Yaesu FT-991A or Icom IC-7300"
                    value={editMyRig}
                    oninput={handleEditMyRigInput}
                  />
                  <span class="field-hint">
                    Pick a saved radio above or type any borrowed or custom rig directly.
                  </span>
                </div>
              </div>

              <div class="flex flex-col gap-2">
                <div class="field">
                  <label for="edit-antenna-preset">Antenna preset</label>
                  <select
                    id="edit-antenna-preset"
                    class="select"
                    value={editAntennaId || (editMyAntenna.trim() ? '__custom__' : '')}
                    onchange={handleEditAntennaPresetChange}
                  >
                    <option value="">None</option>
                    {#if editPreservedAntenna}
                      <option value={editPreservedAntenna.id}>{editPreservedAntenna.label}</option>
                    {/if}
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
                    <option value="__custom__">Custom / other</option>
                  </select>
                </div>

                <div class="field">
                  <label for="edit-my-antenna">Antenna (MY_ANTENNA)</label>
                  <input
                    id="edit-my-antenna"
                    type="text"
                    class="input"
                    maxlength="128"
                    placeholder="e.g. 40-10m EFHW or portable dipole"
                    value={editMyAntenna}
                    oninput={handleEditMyAntennaInput}
                  />
                  <span class="field-hint">
                    Pick a saved antenna above or type any custom or portable antenna directly.
                  </span>
                </div>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div class="field">
                <label for="edit-tx-pwr">TX power (W)</label>
                <input
                  id="edit-tx-pwr"
                  type="number"
                  step="any"
                  min="0"
                  class="input mono"
                  placeholder="100"
                  bind:value={editTxPwr}
                />
              </div>
            </div>
          </div>
        {:else}
          <div id="panel-edit-extra" role="tabpanel" aria-labelledby="tab-edit-extra" class="form-grid">
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div class="field">
                <label for="edit-extra-contest">Contest ID</label>
                <input
                  id="edit-extra-contest"
                  type="text"
                  class="input mono uppercase"
                  placeholder="ARRL-FD"
                  bind:value={editExtra.CONTEST_ID}
                />
              </div>
              <div class="field">
                <label for="edit-extra-stx">Sent serial (STX)</label>
                <input
                  id="edit-extra-stx"
                  type="text"
                  class="input mono"
                  placeholder="001"
                  bind:value={editExtra.STX}
                />
              </div>
              <div class="field">
                <label for="edit-extra-srx">Rcvd serial (SRX)</label>
                <input
                  id="edit-extra-srx"
                  type="text"
                  class="input mono"
                  placeholder="042"
                  bind:value={editExtra.SRX}
                />
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div class="field">
                <label for="edit-extra-stx-str">Sent exchange (STX_STRING)</label>
                <input
                  id="edit-extra-stx-str"
                  type="text"
                  class="input mono"
                  placeholder="2A CO"
                  bind:value={editExtra.STX_STRING}
                />
              </div>
              <div class="field">
                <label for="edit-extra-srx-str">Rcvd exchange (SRX_STRING)</label>
                <input
                  id="edit-extra-srx-str"
                  type="text"
                  class="input mono"
                  placeholder="3A CT"
                  bind:value={editExtra.SRX_STRING}
                />
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-2 border-t border-border-muted">
              <div class="field">
                <label for="edit-extra-ant-path">Antenna path (ANT_PATH)</label>
                <select id="edit-extra-ant-path" class="select" bind:value={editExtra.ANT_PATH}>
                  {#each ANT_PATH_OPTIONS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>
              <div class="field">
                <label for="edit-extra-ant-az">Azimuth deg (ANT_AZ)</label>
                <input
                  id="edit-extra-ant-az"
                  type="text"
                  inputmode="decimal"
                  class="input mono"
                  placeholder="045"
                  bind:value={editExtra.ANT_AZ}
                />
              </div>
              <div class="field">
                <label for="edit-extra-ant-el">Elevation deg (ANT_EL)</label>
                <input
                  id="edit-extra-ant-el"
                  type="text"
                  inputmode="decimal"
                  class="input mono"
                  placeholder="18"
                  bind:value={editExtra.ANT_EL}
                />
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-2 border-t border-border-muted">
              <div class="field">
                <label for="edit-extra-sig">Special interest (SIG)</label>
                <input
                  id="edit-extra-sig"
                  type="text"
                  class="input"
                  placeholder="POTA / GMA / Lighthouse"
                  bind:value={editExtra.SIG}
                />
              </div>
              <div class="field">
                <label for="edit-extra-sig-info">SIG info (SIG_INFO)</label>
                <input
                  id="edit-extra-sig-info"
                  type="text"
                  class="input mono"
                  placeholder="US-0001"
                  bind:value={editExtra.SIG_INFO}
                />
              </div>
              <div class="field">
                <label for="edit-extra-email">Email (EMAIL)</label>
                <input
                  id="edit-extra-email"
                  type="email"
                  class="input"
                  placeholder="operator@example.com"
                  bind:value={editExtra.EMAIL}
                />
              </div>
            </div>
          </div>
        {/if}
      </div>

      <div class="card-footer flex-wrap justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="btn btn-sm"
            disabled={editSaving || editDeleting}
            onclick={openQslFromEdit}
          >
            <Mail class="w-3.5 h-3.5" aria-hidden="true" />
            <span>Manage QSL</span>
          </button>

          {#if editConfirmDelete}
            <button
              type="button"
              class="btn btn-danger btn-sm"
              disabled={editDeleting || editSaving}
              onclick={deleteFromEdit}
            >
              {editDeleting ? 'Deleting...' : 'Confirm delete'}
            </button>
            <button
              type="button"
              class="btn btn-sm"
              disabled={editDeleting}
              onclick={() => (editConfirmDelete = false)}
            >
              Keep
            </button>
          {:else}
            <button
              type="button"
              class="btn btn-danger btn-sm"
              disabled={editSaving || editDeleting}
              onclick={() => (editConfirmDelete = true)}
            >
              <Trash2 class="w-3.5 h-3.5" aria-hidden="true" />
              <span>Delete QSO</span>
            </button>
          {/if}
        </div>

        <div class="flex items-center gap-2">
          <button type="button" class="btn" onclick={closeEditModal} disabled={editSaving || editDeleting}>
            Cancel
          </button>
          <button type="submit" class="btn btn-primary" disabled={editSaving || editDeleting}>
            {editSaving ? 'Saving...' : 'Save changes'}
          </button>
        </div>
      </div>
    </form>
  {/if}
</dialog>

<!-- Rich Read-only QSO Detail modal (Wavelog view_log/qso.php style) -->
<dialog
  bind:this={detailDialogEl}
  class="sb-dialog m-auto w-[min(900px,calc(100vw-2rem))]"
  aria-labelledby="detail-modal-title"
  onclick={handleDetailBackdropClick}
  oncancel={() => {
    detailTarget = null;
    resetDetailImagesState();
    detailCopied = false;
  }}
>
  {#if detailTarget}
    {@const detailQsl = summarizeQsl(detailTarget)}
    {@const detailQslSet = normalizeQslSet(detailTarget)}
    {@const detailDist = detailTarget.distance_km || detailPathInfo?.distanceKm || 0}
    {@const detailLocationName = resolveStationLocationName(detailTarget.station_location_id)}
    {@const detailExtras = detailExtraEntries(detailTarget)}
    {@const detailPotaRefs = splitCommaRefs(detailTarget.pota_ref)}
    {@const detailClubLogStation = detailTarget.station_callsign || activeLogbook?.callsign || ''}
    {@const detailClubLogUrl = detailClubLogStation
      ? `https://clublog.org/logsearch/${encodeURIComponent(detailClubLogStation)}/${encodeURIComponent(detailTarget.call)}`
      : `https://clublog.org/logsearch/${encodeURIComponent(detailTarget.call)}`}
    {@const detailHasEnd = Boolean(detailTarget.qso_end && detailTarget.qso_end !== detailTarget.qso_start)}
    {@const detailHasRx = Boolean(detailTarget.rx_band || detailTarget.rx_freq_hz)}
    <div class="flex flex-col max-h-[90vh]">
      <div class="card-header">
        <div class="flex flex-wrap items-center gap-2.5 min-w-0">
          <FlagIcon code={detailTarget.country_code} name={detailTarget.country} />
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <h2 id="detail-modal-title" class="card-title callsign text-lg">
                {detailTarget.call}
              </h2>
              <StatusBadge
                variant={detailQsl.variant}
                label={detailQsl.label}
                title={detailQsl.title}
              />
            </div>
            <p class="card-subtitle mono text-xs flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
              <span>
                {formatUtc(detailTarget.qso_start)}{#if detailHasEnd}{' '}to {formatUtc(detailTarget.qso_end)}{/if}
              </span>
              <span>
                {#if detailHasRx}TX {/if}{detailTarget.band}
                {#if detailTarget.freq_hz}
                  ({formatHzToMHz(detailTarget.freq_hz)} MHz)
                {/if}
              </span>
              {#if detailHasRx}
                <span class="text-ink">
                  RX {detailTarget.rx_band || detailTarget.band}
                  {#if detailTarget.rx_freq_hz}
                    ({formatHzToMHz(detailTarget.rx_freq_hz)} MHz)
                  {/if}
                </span>
              {/if}
              <span>{detailTarget.submode || detailTarget.mode}</span>
            </p>
          </div>
        </div>
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          aria-label="Close QSO detail dialog"
          onclick={closeDetailModal}
        >
          <X class="w-4 h-4" aria-hidden="true" />
        </button>
      </div>

      <div class="modal-body flex flex-col gap-4">
        <div class="grid grid-cols-1 md:grid-cols-12 gap-4 items-start">
          <!-- Left column: QSO metadata + award links + external lookup links -->
          <div class="md:col-span-6 flex flex-col gap-3">
            <dl class="m-0 grid grid-cols-2 gap-x-4 gap-y-2.5 text-sm">
              <div>
                <dt class="text-xs text-muted">Entity</dt>
                <dd class="m-0 font-medium text-ink">{detailTarget.country || '--'}</dd>
              </div>
              <div>
                <dt class="text-xs text-muted">DXCC / CQ / ITU</dt>
                <dd class="m-0 mono text-ink">
                  {detailTarget.dxcc || '--'} / {detailTarget.cq_zone || '--'} / {detailTarget.itu_zone || '--'}
                </dd>
              </div>
              <div>
                <dt class="text-xs text-muted">RST sent / rcvd</dt>
                <dd class="m-0 mono font-medium text-ink">
                  {detailTarget.rst_sent || '--'} / {detailTarget.rst_rcvd || '--'}
                </dd>
              </div>
              <div>
                <dt class="text-xs text-muted">Gridsquare</dt>
                <dd class="m-0 mono font-medium text-ink">{detailTarget.grid || '--'}</dd>
              </div>
              <div>
                <dt class="text-xs text-muted">Name</dt>
                <dd class="m-0 text-ink">{detailTarget.name || '--'}</dd>
              </div>
              <div>
                <dt class="text-xs text-muted">QTH</dt>
                <dd class="m-0 text-ink">
                  {[detailTarget.qth, detailTarget.state, detailTarget.county].filter(Boolean).join(', ') || '--'}
                </dd>
              </div>
              <div>
                <dt class="text-xs text-muted">Distance & bearing</dt>
                <dd class="m-0 mono text-xs text-ink">
                  {#if detailDist > 0}
                    {formatDistance(detailDist, displayPrefs?.units)}
                    {#if detailPathInfo}
                      (SP {detailPathInfo.shortPathDeg}° / LP {detailPathInfo.longPathDeg}°)
                    {/if}
                  {:else}
                    --
                  {/if}
                </dd>
              </div>
              <div>
                <dt class="text-xs text-muted">Propagation</dt>
                <dd class="m-0 mono text-xs text-ink">
                  {#if detailTarget.prop_mode === 'SAT'}
                    <span>SAT</span>
                    {#if detailTarget.sat_name}
                      {' '}
                      <a
                        href={`https://db.satnogs.org/search/?q=${encodeURIComponent(detailTarget.sat_name)}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        class="text-accent hover:underline inline-flex items-center gap-0.5"
                      >
                        <span>{detailTarget.sat_name}</span>
                        <ExternalLink class="w-3 h-3" aria-hidden="true" />
                      </a>
                    {/if}
                    {#if detailTarget.sat_mode}{' '}{detailTarget.sat_mode}{/if}
                  {:else}
                    {detailTarget.prop_mode || 'Standard'}
                  {/if}
                </dd>
              </div>
              {#if detailTarget.iota || detailTarget.sota_ref || detailPotaRefs.length > 0 || detailTarget.wwff_ref || detailTarget.dok}
                <div class="col-span-2">
                  <dt class="text-xs text-muted">Award references</dt>
                  <dd class="m-0 mt-1 flex flex-wrap gap-1.5 mono text-xs">
                    {#if detailTarget.iota}
                      <a
                        href={`https://www.iota-world.org/iotamaps/?gr=${encodeURIComponent(detailTarget.iota)}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-subtle border border-border text-accent hover:border-accent"
                      >
                        <span>IOTA {detailTarget.iota}</span>
                        <ExternalLink class="w-3 h-3" aria-hidden="true" />
                      </a>
                    {/if}
                    {#if detailTarget.sota_ref}
                      <a
                        href={`https://sotl.as/summits/${encodeURIComponent(detailTarget.sota_ref)}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-subtle border border-border text-accent hover:border-accent"
                      >
                        <span>SOTA {detailTarget.sota_ref}</span>
                        <ExternalLink class="w-3 h-3" aria-hidden="true" />
                      </a>
                    {/if}
                    {#each detailPotaRefs as parkRef (parkRef)}
                      <a
                        href={`https://pota.app/#/park/${encodeURIComponent(parkRef)}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-subtle border border-border text-accent hover:border-accent"
                      >
                        <span>POTA {parkRef}</span>
                        <ExternalLink class="w-3 h-3" aria-hidden="true" />
                      </a>
                    {/each}
                    {#if detailTarget.wwff_ref}
                      <a
                        href={`https://wwff.co/directory/?showRef=${encodeURIComponent(detailTarget.wwff_ref)}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-subtle border border-border text-accent hover:border-accent"
                      >
                        <span>WWFF {detailTarget.wwff_ref}</span>
                        <ExternalLink class="w-3 h-3" aria-hidden="true" />
                      </a>
                    {/if}
                    {#if detailTarget.dok}
                      <a
                        href={`https://www.darc.de/${encodeURIComponent(detailTarget.dok.toLowerCase())}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-subtle border border-border text-accent hover:border-accent"
                      >
                        <span>DOK {detailTarget.dok}</span>
                        <ExternalLink class="w-3 h-3" aria-hidden="true" />
                      </a>
                    {/if}
                  </dd>
                </div>
              {/if}
            </dl>

            <div class="pt-2.5 border-t border-border-muted flex flex-wrap items-center gap-1.5">
              <span class="text-xs text-muted mr-0.5">Lookup:</span>
              <a
                class="btn btn-sm"
                href={`https://www.qrz.com/db/${encodeURIComponent(detailTarget.call)}`}
                target="_blank"
                rel="noopener noreferrer"
              >
                <span>QRZ.com</span>
                <ExternalLink class="w-3 h-3" aria-hidden="true" />
              </a>
              <a
                class="btn btn-sm"
                href={`https://www.hamqth.com/${encodeURIComponent(detailTarget.call)}`}
                target="_blank"
                rel="noopener noreferrer"
              >
                <span>HamQTH</span>
                <ExternalLink class="w-3 h-3" aria-hidden="true" />
              </a>
              <a
                class="btn btn-sm"
                href={`https://www.eqsl.cc/Member.cfm?${encodeURIComponent(detailTarget.call)}`}
                target="_blank"
                rel="noopener noreferrer"
              >
                <span>eQSL.cc</span>
                <ExternalLink class="w-3 h-3" aria-hidden="true" />
              </a>
              <a
                class="btn btn-sm"
                href={detailClubLogUrl}
                target="_blank"
                rel="noopener noreferrer"
              >
                <span>ClubLog</span>
                <ExternalLink class="w-3 h-3" aria-hidden="true" />
              </a>
            </div>
          </div>

          <!-- Right column: 220px LeafletMap + QSL summary strip -->
          <div class="md:col-span-6 flex flex-col gap-3">
            <div class="rounded-md border border-border overflow-hidden bg-subtle">
              {#if detailMapPoints.length > 0}
                <LeafletMap
                  mode="qso"
                  home={detailMapHome}
                  points={detailMapPoints}
                  selectedCall={detailTarget.call}
                  units={displayPrefs?.units || 'km'}
                  height="220px"
                />
              {:else}
                <div class="h-[220px] flex items-center justify-center p-4 text-center text-xs text-muted">
                  No coordinates or gridsquare recorded for this contact.
                </div>
              {/if}
            </div>

            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="inline-flex flex-wrap items-center gap-1">
                {#each ROW_QSL_SERVICES as svc (svc.key)}
                  {@const svcState = detailQslSet[svc.key]}
                  {@const tip = qslServiceTooltip(svc.label, svcState)}
                  <span
                    class="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded border border-border-muted bg-subtle text-[11px] mono leading-none"
                    title={tip}
                    aria-label={tip}
                  >
                    <span class="font-semibold text-muted">{svc.short}</span>
                    <span class={qslGlyphClass(svcState?.sent)} aria-hidden="true">▲</span>
                    <span class={qslGlyphClass(svcState?.rcvd)} aria-hidden="true">▼</span>
                  </span>
                {/each}
              </div>

              <div class="inline-flex items-center gap-1.5">
                <ActivityIndicator service="LoTW" lastSeen={detailTarget.activity?.lotw_last_upload} />
                <ActivityIndicator service="eQSL" lastSeen={detailTarget.activity?.eqsl_last_upload} ag={Boolean(detailTarget.activity?.eqsl_ag)} />
              </div>
            </div>
          </div>
        </div>

        <!-- 4-tab detail section: QSL & Sync | Station snapshot | Notes | QSL Cards -->
        <div class="border border-border-muted rounded-md overflow-hidden">
          <div class="px-3 pt-1.5 bg-subtle border-b border-border-muted">
            <TabBar
              tabs={DETAIL_TABS}
              active={detailActiveTab}
              compact={true}
              ariaLabel="QSO detail sections"
              onSelect={selectDetailTab}
            />
          </div>

          <div class="p-3.5 bg-surface">
            {#if detailActiveTab === 'detail-qsl'}
              <div id="panel-detail-qsl" role="tabpanel" aria-labelledby="tab-detail-qsl" class="flex flex-col gap-3">
                <div class="overflow-x-auto">
                  <table class="data-table text-xs">
                    <thead>
                      <tr>
                        <th scope="col">Service</th>
                        <th scope="col">Sent</th>
                        <th scope="col">Sent date (UTC)</th>
                        <th scope="col">Received</th>
                        <th scope="col">Received date (UTC)</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each visibleQslTabs as tab (tab.key)}
                        {@const svc = detailQslSet[tab.key]}
                        <tr>
                          <td class="font-medium text-ink whitespace-nowrap">
                            {tab.key === 'paper' ? 'Paper QSL' : tab.label}
                            {#if tab.key === 'paper' && svc.sent_via}
                              <span class="ml-1.5 px-1.5 py-0.5 rounded bg-subtle border border-border-muted text-[11px] font-normal text-muted">
                                {QSL_SENT_VIA_LABELS[svc.sent_via] || svc.sent_via}
                              </span>
                            {/if}
                          </td>
                          <td class="mono whitespace-nowrap">
                            <span class={qslGlyphClass(svc.sent)}>
                              {QSL_CODE_LABELS[svc.sent] || svc.sent || 'No'}
                            </span>
                          </td>
                          <td class="mono text-muted whitespace-nowrap">
                            {svc.sent_date || '--'}
                          </td>
                          <td class="mono whitespace-nowrap">
                            {#if tab.supportsRcvd}
                              <span class={qslGlyphClass(svc.rcvd)}>
                                {QSL_CODE_LABELS[svc.rcvd] || svc.rcvd || 'No'}
                              </span>
                            {:else}
                              <span class="text-muted">N/A</span>
                            {/if}
                          </td>
                          <td class="mono text-muted whitespace-nowrap">
                            {#if tab.supportsRcvd}
                              {svc.rcvd_date || '--'}
                            {:else}
                              --
                            {/if}
                          </td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>

                <div class="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-border-muted text-xs">
                  <div class="flex flex-wrap items-center gap-3">
                    <span class="inline-flex items-center gap-1.5 text-muted">
                      <ActivityIndicator service="LoTW" lastSeen={detailTarget.activity?.lotw_last_upload} />
                      <span>
                        LoTW last upload:
                        <span class="mono text-ink">
                          {detailTarget.activity?.lotw_last_upload ? toDateInput(detailTarget.activity.lotw_last_upload) : 'Never seen'}
                        </span>
                      </span>
                    </span>
                    <span class="inline-flex items-center gap-1.5 text-muted">
                      <ActivityIndicator service="eQSL" lastSeen={detailTarget.activity?.eqsl_last_upload} ag={Boolean(detailTarget.activity?.eqsl_ag)} />
                      <span>
                        eQSL last upload:
                        <span class="mono text-ink">
                          {detailTarget.activity?.eqsl_last_upload ? toDateInput(detailTarget.activity.eqsl_last_upload) : 'Never seen'}
                        </span>
                      </span>
                    </span>
                  </div>
                </div>
              </div>
            {:else if detailActiveTab === 'detail-station'}
              <div id="panel-detail-station" role="tabpanel" aria-labelledby="tab-detail-station">
                <dl class="m-0 grid grid-cols-2 sm:grid-cols-4 gap-x-4 gap-y-2.5 text-sm">
                  {#if detailLocationName}
                    <div class="col-span-2 sm:col-span-2">
                      <dt class="text-xs text-muted">Station location</dt>
                      <dd class="m-0 font-medium text-ink">{detailLocationName}</dd>
                    </div>
                  {/if}
                  <div>
                    <dt class="text-xs text-muted">Station callsign</dt>
                    <dd class="m-0 mono font-semibold text-ink">{detailTarget.station_callsign || '--'}</dd>
                  </div>
                  <div>
                    <dt class="text-xs text-muted">Operator</dt>
                    <dd class="m-0 mono font-semibold text-ink">{detailTarget.operator || '--'}</dd>
                  </div>
                  <div>
                    <dt class="text-xs text-muted">My gridsquare</dt>
                    <dd class="m-0 mono text-ink">{detailTarget.my_gridsquare || '--'}</dd>
                  </div>
                  <div>
                    <dt class="text-xs text-muted">My DXCC</dt>
                    <dd class="m-0 mono text-ink">{detailTarget.my_dxcc || '--'}</dd>
                  </div>
                  <div>
                    <dt class="text-xs text-muted">My state / county</dt>
                    <dd class="m-0 text-ink">
                      {[detailTarget.my_state, detailTarget.my_county].filter(Boolean).join(', ') || '--'}
                    </dd>
                  </div>
                  <div>
                    <dt class="text-xs text-muted">Radio (MY_RIG)</dt>
                    <dd class="m-0 text-ink">{detailTarget.my_rig || '--'}</dd>
                  </div>
                  <div>
                    <dt class="text-xs text-muted">Antenna (MY_ANTENNA)</dt>
                    <dd class="m-0 text-ink">{detailTarget.my_antenna || '--'}</dd>
                  </div>
                  <div>
                    <dt class="text-xs text-muted">Power (TX_PWR)</dt>
                    <dd class="m-0 mono text-ink">
                      {Number(detailTarget.tx_pwr) > 0 ? `${detailTarget.tx_pwr} W` : '--'}
                    </dd>
                  </div>
                  {#if detailTarget.my_iota || detailTarget.my_sota_ref || detailTarget.my_pota_ref || detailTarget.my_wwff_ref}
                    <div class="col-span-2 sm:col-span-4">
                      <dt class="text-xs text-muted">My activation references</dt>
                      <dd class="m-0 mt-0.5 flex flex-wrap gap-1.5 mono text-xs">
                        {#if detailTarget.my_iota}
                          <span class="px-1.5 py-0.5 rounded bg-subtle border border-border text-ink">IOTA {detailTarget.my_iota}</span>
                        {/if}
                        {#if detailTarget.my_sota_ref}
                          <span class="px-1.5 py-0.5 rounded bg-subtle border border-border text-ink">SOTA {detailTarget.my_sota_ref}</span>
                        {/if}
                        {#if detailTarget.my_pota_ref}
                          <span class="px-1.5 py-0.5 rounded bg-subtle border border-border text-ink">POTA {detailTarget.my_pota_ref}</span>
                        {/if}
                        {#if detailTarget.my_wwff_ref}
                          <span class="px-1.5 py-0.5 rounded bg-subtle border border-border text-ink">WWFF {detailTarget.my_wwff_ref}</span>
                        {/if}
                      </dd>
                    </div>
                  {/if}
                </dl>
              </div>
            {:else if detailActiveTab === 'detail-notes'}
              <div id="panel-detail-notes" role="tabpanel" aria-labelledby="tab-detail-notes" class="flex flex-col gap-3 text-sm">
                {#if detailTarget.comment}
                  <div>
                    <div class="text-xs text-muted mb-0.5">Comment (ADIF)</div>
                    <p class="m-0 text-ink whitespace-pre-wrap">{detailTarget.comment}</p>
                  </div>
                {/if}
                {#if detailTarget.notes}
                  <div>
                    <div class="text-xs text-muted mb-0.5">Private notes</div>
                    <p class="m-0 text-ink whitespace-pre-wrap">{detailTarget.notes}</p>
                  </div>
                {/if}
                {#if detailQslSet.msg_sent || detailQslSet.msg_rcvd}
                  <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-2 border-t border-border-muted">
                    <div>
                      <div class="text-xs text-muted mb-0.5">QSL message sent</div>
                      <p class="m-0 text-ink">{detailQslSet.msg_sent || '--'}</p>
                    </div>
                    <div>
                      <div class="text-xs text-muted mb-0.5">QSL message received</div>
                      <p class="m-0 text-ink">{detailQslSet.msg_rcvd || '--'}</p>
                    </div>
                  </div>
                {/if}
                {#if detailExtras.length > 0}
                  <div class="pt-2 border-t border-border-muted">
                    <div class="text-xs text-muted mb-1.5">Contest & extra ADIF fields</div>
                    <dl class="m-0 grid grid-cols-2 sm:grid-cols-3 gap-x-4 gap-y-2 text-xs">
                      {#each detailExtras as item (item.key)}
                        <div>
                          <dt class="text-muted">{item.label}</dt>
                          <dd class="m-0 mono text-ink">{item.value}</dd>
                        </div>
                      {/each}
                    </dl>
                  </div>
                {/if}
                {#if !detailTarget.comment && !detailTarget.notes && !detailQslSet.msg_sent && !detailQslSet.msg_rcvd && detailExtras.length === 0}
                  <p class="m-0 text-xs text-muted">No comments, notes, QSL messages, or extra ADIF fields recorded for this contact.</p>
                {/if}
              </div>
            {:else}
              <div id="panel-detail-cards" role="tabpanel" aria-labelledby="tab-detail-cards" class="flex flex-col gap-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="text-xs text-muted">
                    Uploaded paper QSL card scans and downloaded eQSL card images.
                  </span>
                  <button type="button" class="btn btn-sm" onclick={openQslFromDetail}>
                    <Mail class="w-3.5 h-3.5" aria-hidden="true" />
                    <span>Manage QSL</span>
                  </button>
                </div>

                {#if detailImagesError}
                  <div class="alert alert-error text-xs" role="alert">
                    <p>{detailImagesError}</p>
                  </div>
                {:else if detailImagesLoading}
                  <div class="p-4 border border-dashed border-border rounded text-center text-xs text-muted bg-subtle/40">
                    Loading QSL card images...
                  </div>
                {:else if detailImages.length > 0}
                  <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    {#each detailImages as img (img.id)}
                      {@const url = detailImageUrl(img)}
                      {@const isEqsl = String(img.source || '').toLowerCase() === 'eqsl'}
                      <div class="rounded-md border border-border bg-subtle/40 p-2.5 flex flex-col gap-2">
                        <a
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                          class="block rounded overflow-hidden border border-border bg-surface hover:border-accent transition-colors"
                          title="Open full-size QSL image in a new tab"
                        >
                          <img
                            src={url}
                            alt={`${isEqsl ? 'eQSL' : 'Paper QSL'} ${img.side || 'front'} card for ${detailTarget.call}`}
                            loading="lazy"
                            class="w-full max-h-[220px] object-contain"
                          />
                        </a>
                        <div class="flex items-center justify-between gap-2 text-xs text-muted">
                          <span class="mono truncate">
                            {isEqsl ? 'eQSL' : `Paper (${img.side || 'front'})`}
                            {#if img.filename}
                              / {img.filename}
                            {/if}
                          </span>
                          <a
                            href={url}
                            target="_blank"
                            rel="noopener noreferrer"
                            class="text-accent hover:underline inline-flex items-center gap-0.5 shrink-0"
                          >
                            <span>Full size</span>
                            <ExternalLink class="w-3 h-3" aria-hidden="true" />
                          </a>
                        </div>
                      </div>
                    {/each}
                  </div>
                {:else}
                  <div class="p-4 border border-dashed border-border rounded text-center text-xs text-muted bg-subtle/40 flex flex-col items-center gap-1.5">
                    <Image class="w-5 h-5 text-muted/70" aria-hidden="true" />
                    <span>No paper QSL scans or eQSL card images stored for this contact yet.</span>
                  </div>
                {/if}
              </div>
            {/if}
          </div>
        </div>
      </div>

      <div class="card-footer flex-wrap justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="btn btn-sm" onclick={moreQsosFromDetail}>
            <Search class="w-3.5 h-3.5" aria-hidden="true" />
            <span>More QSOs</span>
          </button>
          <button type="button" class="btn btn-sm" onclick={copyDetailSummary}>
            {#if detailCopied}
              <Check class="w-3.5 h-3.5 text-confirmed" aria-hidden="true" />
              <span>Copied</span>
            {:else}
              <Copy class="w-3.5 h-3.5" aria-hidden="true" />
              <span>Copy summary</span>
            {/if}
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="btn btn-sm" onclick={openQslFromDetail}>
            <Mail class="w-3.5 h-3.5" aria-hidden="true" />
            <span>Manage QSL</span>
          </button>
          <button type="button" class="btn btn-primary btn-sm" onclick={openEditFromDetail}>
            <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
            <span>Edit QSO</span>
          </button>
          <button type="button" class="btn btn-sm" onclick={closeDetailModal}>
            Close
          </button>
        </div>
      </div>
    </div>
  {/if}
</dialog>
