<script>
  import { api } from '../lib/api.js';
  import { defaultRst, formatHzToMHz, parseMHzToHz } from '../lib/rst.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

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
    { key: 'eqsl', label: 'eQSL', supportsImage: true, supportsRcvd: true, supportsMsg: false },
    { key: 'qrz', label: 'QRZ.com', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'clublog', label: 'ClubLog', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'hrdlog', label: 'HRDlog', supportsImage: false, supportsRcvd: false, supportsMsg: false },
    { key: 'dcl', label: 'DCL', supportsImage: false, supportsRcvd: true, supportsMsg: false }
  ];

  const EDIT_TABS = [
    { id: 'edit-qso', label: 'QSO' },
    { id: 'edit-awards', label: 'Awards & QTH' },
    { id: 'edit-satellite', label: 'Satellite' },
    { id: 'edit-notes', label: 'Notes' }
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
    initialSearch = '',
    initialQslFilter = 'all',
    navigationNonce = 0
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
  let searchQuery = $state('');
  let bandFilter = $state('');
  let modeFilter = $state('');
  let qslFilter = $state('all'); // 'all' | 'confirmed' | 'unconfirmed' | 'queued'

  $effect(() => {
    const _n = navigationNonce;
    searchQuery = initialSearch;
    qslFilter = initialQslFilter || 'all';
  });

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
  let editFreqMHz = $state('');
  let editRxFreqMHz = $state('');
  let editSaving = $state(false);
  let editModalError = $state('');

  let filteredQsos = $derived.by(() => {
    return qsos.filter((qso) => {
      if (qslFilter === 'all' || qslFilter === 'confirmed') return true;
      const summary = summarizeQsl(qso);
      if (qslFilter === 'queued') return summary.variant === 'queued';
      if (qslFilter === 'unconfirmed') return summary.variant !== 'confirmed';
      return true;
    });
  });

  let hasActiveFilters = $derived(
    Boolean(searchQuery.trim() || bandFilter || modeFilter || qslFilter !== 'all')
  );

  let qslTabItems = $derived.by(() => {
    return QSL_TABS.map((tab) => {
      const tabState = qslDraft?.[tab.key];
      let dotVariant = 'unworked';
      if (tabState?.rcvd === 'Y') {
        dotVariant = 'confirmed';
      } else if (tabState?.sent === 'Q') {
        dotVariant = 'queued';
      } else if (tabState?.sent === 'Y' || tabState?.sent === 'R') {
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

  $effect(() => {
    const lbId = activeLogbook?.id || '';
    const search = searchQuery.trim();
    const band = bandFilter;
    const mode = modeFilter;
    const qslConfirmed = qslFilter === 'confirmed' ? 'true' : '';
    const controller = new AbortController();
    loadQsos(lbId, { search, band, mode, qsl_confirmed: qslConfirmed }, { append: false, signal: controller.signal });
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

  function handleLoadMore() {
    if (!activeLogbook?.id || !hasMore || loadingMore) return;
    loadQsos(
      activeLogbook.id,
      {
        search: searchQuery.trim(),
        band: bandFilter,
        mode: modeFilter,
        qsl_confirmed: qslFilter === 'confirmed' ? 'true' : '',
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
    if (!iso) return '--';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    return `${d.toISOString().slice(0, 10)} ${d.toISOString().slice(11, 16)}Z`;
  }

  function normalizeQslSet(qso = {}) {
    const nested = qso?.qsl || {};
    return {
      paper: {
        sent: qso?.qsl_sent || nested.paper?.sent || 'N',
        rcvd: qso?.qsl_rcvd || nested.paper?.rcvd || 'N',
        sent_date: toDateInput(qso?.qsl_sent_date || nested.paper?.sent_date),
        rcvd_date: toDateInput(qso?.qsl_rcvd_date || nested.paper?.rcvd_date),
        msg_sent: qso?.qsl_msg_sent || nested.paper?.msg_sent || '',
        msg_rcvd: qso?.qsl_msg_rcvd || nested.paper?.msg_rcvd || ''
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
        msg_sent: '',
        msg_rcvd: ''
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
      qsl_rcvd: draft.paper.rcvd || 'N',
      qsl_sent_date: fromDateInput(draft.paper.sent_date),
      qsl_rcvd_date: fromDateInput(draft.paper.rcvd_date),
      qsl_msg_sent: draft.paper.msg_sent || '',
      qsl_msg_rcvd: draft.paper.msg_rcvd || '',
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
    const confirmed = QSL_TABS.filter((t) => qsl[t.key].rcvd === 'Y').map((t) => t.label);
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
    const sent = QSL_TABS.filter((t) => qsl[t.key].sent === 'Y' || qsl[t.key].sent === 'R').map((t) => t.label);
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
      state: qso.state || '',
      county: qso.county || '',
      iota: qso.iota || '',
      sota_ref: qso.sota_ref || '',
      pota_ref: qso.pota_ref || '',
      wwff_ref: qso.wwff_ref || '',
      prop_mode: qso.prop_mode || '',
      sat_name: qso.sat_name || '',
      sat_mode: qso.sat_mode || '',
      comment: qso.comment || '',
      notes: qso.notes || ''
    };
    editDate = toDateInput(qso.qso_start);
    editTime = toTimeInput(qso.qso_start);
    editFreqMHz = qso.freq_hz ? formatHzToMHz(qso.freq_hz) : '';
    editRxFreqMHz = qso.rx_freq_hz ? formatHzToMHz(qso.rx_freq_hz) : '';
    editModalError = '';
    if (editDialogEl && !editDialogEl.open) {
      editDialogEl.showModal();
    }
  }

  function closeEditModal() {
    if (editDialogEl?.open) {
      editDialogEl.close();
    }
    editTarget = null;
    editDraft = null;
    editModalError = '';
  }

  function handleEditBackdropClick(event) {
    if (event.target === editDialogEl) {
      closeEditModal();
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
        editActiveTab = 'edit-satellite';
        return;
      }
      parsedRxHz = rxHz;
    }

    let qsoStartIso = editTarget.qso_start;
    if (editDate && editTime) {
      const timeNormalized = editTime.length === 5 ? `${editTime}:00` : editTime;
      qsoStartIso = `${editDate}T${timeNormalized}Z`;
    }

    editSaving = true;
    editModalError = '';
    actionNotice = '';
    actionError = '';

    const payload = {
      ...editDraft,
      call: cleanCall,
      qso_start: qsoStartIso,
      freq_hz: parsedHz,
      rx_band: editDraft.rx_band || '',
      rx_freq_hz: parsedRxHz,
      name: editDraft.name.trim(),
      qth: editDraft.qth.trim(),
      grid: editDraft.grid.trim().toUpperCase(),
      country: editDraft.country.trim(),
      dxcc: Number(editDraft.dxcc) || 0,
      state: editDraft.state.trim().toUpperCase(),
      county: editDraft.county.trim(),
      iota: editDraft.iota.trim().toUpperCase(),
      sota_ref: editDraft.sota_ref.trim().toUpperCase(),
      pota_ref: editDraft.pota_ref.trim().toUpperCase(),
      wwff_ref: editDraft.wwff_ref.trim().toUpperCase(),
      prop_mode: editDraft.prop_mode || '',
      sat_name: editDraft.prop_mode === 'SAT' ? editDraft.sat_name.trim().toUpperCase() : '',
      sat_mode: editDraft.prop_mode === 'SAT' ? editDraft.sat_mode : '',
      comment: editDraft.comment.trim(),
      notes: editDraft.notes.trim()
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
          <span class="mono font-semibold text-ink">{activeLogbook.callsign}</span>
          {#if activeLogbook.name}
            <span class="ml-1">{activeLogbook.name}</span>
          {/if}
        </span>
      {/if}
    </div>
    {#if status === 'ready'}
      <span class="text-xs text-muted mono">
        Showing {filteredQsos.length} {filteredQsos.length === 1 ? 'contact' : 'contacts'}
      </span>
    {/if}
  </div>

  <!-- Search & filter toolbar -->
  <section class="card p-3.5" aria-label="Search and filter contacts">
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
          {#each FILTER_MODES as m}
            <option value={m}>{m}</option>
          {/each}
        </select>
      </div>

      <div class="field w-40">
        <label for="logbook-qsl">QSL status</label>
        <select id="logbook-qsl" class="select" bind:value={qslFilter}>
          <option value="all">All contacts</option>
          <option value="confirmed">Confirmed</option>
          <option value="unconfirmed">Unconfirmed</option>
          <option value="queued">Queued</option>
        </select>
      </div>

      {#if hasActiveFilters}
        <button type="button" class="btn btn-sm h-9" onclick={clearFilters}>
          Clear filters
        </button>
      {/if}
    </div>
  </section>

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
              {@const qslSummary = summarizeQsl(qso)}
              {@const club = isClubQso(qso)}
              <tr>
                <td class="mono whitespace-nowrap text-xs text-muted hidden sm:table-cell">
                  {formatUtc(qso.qso_start)}
                </td>
                <td>
                  <div class="flex flex-col gap-0.5">
                    <span class="callsign text-ink">{qso.call}</span>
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
                    <div class="text-muted">{qso.distance_km.toLocaleString('en-US')} km</div>
                  {/if}
                </td>
                <td class="hidden xl:table-cell">
                  <div class="inline-flex items-center gap-1.5">
                    <ActivityIndicator service="LoTW" lastSeen={qso.activity?.lotw_last_upload} />
                    <ActivityIndicator service="eQSL" lastSeen={qso.activity?.eqsl_last_upload} />
                  </div>
                </td>
                <td>
                  <StatusBadge
                    variant={qslSummary.variant}
                    label={qslSummary.label}
                    title={qslSummary.title}
                  />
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
                      <button type="button" class="btn btn-sm" onclick={() => openQslModal(qso)}>
                        QSL
                      </button>
                      <button type="button" class="btn btn-sm" onclick={() => openEditModal(qso)}>
                        Edit
                      </button>
                      <button
                        type="button"
                        class="btn btn-ghost btn-sm text-alert"
                        onclick={() => (pendingDeleteId = qso.id)}
                      >
                        Delete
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
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
            <path
              fill="currentColor"
              d="M3.72 3.72a.75.75 0 0 1 1.06 0L8 6.94l3.22-3.22a.75.75 0 1 1 1.06 1.06L9.06 8l3.22 3.22a.75.75 0 1 1-1.06 1.06L8 9.06l-3.22 3.22a.75.75 0 0 1-1.06-1.06L6.94 8 3.72 4.78a.75.75 0 0 1 0-1.06Z"
            />
          </svg>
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

        {#each QSL_TABS as tab}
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
                    <label for={`qsl-msg-sent-${tab.key}`}>Message sent</label>
                    <input
                      id={`qsl-msg-sent-${tab.key}`}
                      type="text"
                      class="input"
                      placeholder="TNX QSO 73"
                      bind:value={current.msg_sent}
                    />
                  </div>

                  <div class="field">
                    <label for={`qsl-msg-rcvd-${tab.key}`}>Message received</label>
                    <input
                      id={`qsl-msg-rcvd-${tab.key}`}
                      type="text"
                      class="input"
                      placeholder="Confirmed via bureau"
                      bind:value={current.msg_rcvd}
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

<!-- 4-tab Edit QSO modal -->
<dialog
  bind:this={editDialogEl}
  class="sb-dialog m-auto w-[min(680px,calc(100vw-2rem))]"
  aria-labelledby="edit-modal-title"
  onclick={handleEditBackdropClick}
  oncancel={() => {
    editTarget = null;
    editDraft = null;
    editModalError = '';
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
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          aria-label="Close edit dialog"
          onclick={closeEditModal}
        >
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
            <path
              fill="currentColor"
              d="M3.72 3.72a.75.75 0 0 1 1.06 0L8 6.94l3.22-3.22a.75.75 0 1 1 1.06 1.06L9.06 8l3.22 3.22a.75.75 0 1 1-1.06 1.06L8 9.06l-3.22 3.22a.75.75 0 0 1-1.06-1.06L6.94 8 3.72 4.78a.75.75 0 0 1 0-1.06Z"
            />
          </svg>
        </button>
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

        {#if editActiveTab === 'edit-qso'}
          <div id="panel-edit-qso" role="tabpanel" aria-labelledby="tab-edit-qso" class="form-grid">
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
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
                <label for="edit-time">UTC time</label>
                <input
                  id="edit-time"
                  type="text"
                  class="input mono"
                  placeholder="14:30:00"
                  bind:value={editTime}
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
                  {#each FILTER_MODES as m}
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

            <div class="grid grid-cols-2 gap-3">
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
              <div class="field">
                <label for="edit-name">Operator name</label>
                <input id="edit-name" type="text" class="input" bind:value={editDraft.name} />
              </div>

              <div class="field">
                <label for="edit-qth">QTH</label>
                <input id="edit-qth" type="text" class="input" bind:value={editDraft.qth} />
              </div>

              <div class="field">
                <label for="edit-grid">Grid square</label>
                <input id="edit-grid" type="text" class="input mono uppercase" bind:value={editDraft.grid} />
              </div>
            </div>

            <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <div class="field">
                <label for="edit-country">Country</label>
                <input id="edit-country" type="text" class="input" bind:value={editDraft.country} />
              </div>

              <div class="field">
                <label for="edit-dxcc">DXCC</label>
                <input id="edit-dxcc" type="text" inputmode="numeric" class="input mono" bind:value={editDraft.dxcc} />
              </div>

              <div class="field">
                <label for="edit-state">State</label>
                <input id="edit-state" type="text" class="input mono uppercase" bind:value={editDraft.state} />
              </div>

              <div class="field">
                <label for="edit-county">County</label>
                <input id="edit-county" type="text" class="input" bind:value={editDraft.county} />
              </div>
            </div>

            <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <div class="field">
                <label for="edit-iota">IOTA</label>
                <input id="edit-iota" type="text" class="input mono uppercase" bind:value={editDraft.iota} />
              </div>

              <div class="field">
                <label for="edit-sota">SOTA</label>
                <input id="edit-sota" type="text" class="input mono uppercase" bind:value={editDraft.sota_ref} />
              </div>

              <div class="field">
                <label for="edit-pota">POTA</label>
                <input id="edit-pota" type="text" class="input mono uppercase" bind:value={editDraft.pota_ref} />
              </div>

              <div class="field">
                <label for="edit-wwff">WWFF</label>
                <input id="edit-wwff" type="text" class="input mono uppercase" bind:value={editDraft.wwff_ref} />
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

            <div class="grid grid-cols-2 gap-3">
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
                <label for="edit-rx-freq">RX frequency (MHz)</label>
                <input
                  id="edit-rx-freq"
                  type="text"
                  inputmode="decimal"
                  class="input mono"
                  placeholder="145.960"
                  bind:value={editRxFreqMHz}
                />
              </div>
            </div>
          </div>
        {:else}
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
        {/if}
      </div>

      <div class="card-footer">
        <button type="button" class="btn" onclick={closeEditModal} disabled={editSaving}>
          Cancel
        </button>
        <button type="submit" class="btn btn-primary" disabled={editSaving}>
          {editSaving ? 'Saving...' : 'Save changes'}
        </button>
      </div>
    </form>
  {/if}
</dialog>
