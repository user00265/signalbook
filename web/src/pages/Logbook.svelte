<script>
  import { api } from '../lib/api.js';
  import { defaultRst, formatHzToMHz, parseMHzToHz } from '../lib/rst.js';
  import ActivityIndicator from '../lib/components/ActivityIndicator.svelte';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  const FILTER_BANDS = ['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m', '6m', '2m', '70cm', '13cm'];
  const FILTER_MODES = ['FT8', 'FT4', 'CW', 'SSB', 'FM', 'MSK144', 'RTTY', 'PSK31', 'AM', 'MFSK'];

  const QSL_TABS = [
    { key: 'paper', label: 'QSL Card', supportsImage: true, supportsRcvd: true, supportsMsg: true },
    { key: 'lotw', label: 'LoTW', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'eqsl', label: 'eQSL', supportsImage: true, supportsRcvd: true, supportsMsg: false },
    { key: 'qrz', label: 'QRZ.com', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'clublog', label: 'ClubLog', supportsImage: false, supportsRcvd: true, supportsMsg: false },
    { key: 'hrdlog', label: 'HRDlog', supportsImage: false, supportsRcvd: false, supportsMsg: false },
    { key: 'dcl', label: 'DCL', supportsImage: false, supportsRcvd: true, supportsMsg: false }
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
  let qslActiveTab = $state('paper');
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
  let editFreqMHz = $state('');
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

  function toDateInput(iso) {
    if (!iso) return '';
    return String(iso).slice(0, 10);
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
    qslActiveTab = 'paper';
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
    editDraft = {
      ...qso,
      call: qso.call || '',
      band: qso.band || '20m',
      mode: qso.mode || 'FT8',
      submode: qso.submode || '',
      rst_sent: qso.rst_sent || '',
      rst_rcvd: qso.rst_rcvd || '',
      grid: qso.grid || '',
      state: qso.state || '',
      sota_ref: qso.sota_ref || '',
      pota_ref: qso.pota_ref || '',
      iota: qso.iota || '',
      comment: qso.comment || ''
    };
    editFreqMHz = qso.freq_hz ? formatHzToMHz(qso.freq_hz) : '';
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
      return;
    }
    const parsedHz = editFreqMHz.trim() ? parseMHzToHz(editFreqMHz) : editTarget.freq_hz || 0;
    if (editFreqMHz.trim() && (parsedHz === null || parsedHz <= 0)) {
      editModalError = 'Enter a valid frequency in MHz, such as 14.074.';
      return;
    }

    editSaving = true;
    editModalError = '';
    actionNotice = '';
    actionError = '';

    const payload = {
      ...editDraft,
      call: cleanCall,
      freq_hz: parsedHz,
      grid: editDraft.grid.trim().toUpperCase(),
      state: editDraft.state.trim().toUpperCase(),
      sota_ref: editDraft.sota_ref.trim().toUpperCase(),
      pota_ref: editDraft.pota_ref.trim().toUpperCase(),
      iota: editDraft.iota.trim().toUpperCase(),
      comment: editDraft.comment.trim()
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

<div class="logbook-stack">
  <section class="card" aria-label="Search and filter contacts">
    <div class="card-body filter-bar">
      <div class="field filter-search">
        <label for="logbook-search">Search callsign, entity, or grid</label>
        <input
          id="logbook-search"
          type="search"
          class="input mono"
          placeholder="VK2BKM, Japan, JO62"
          bind:value={searchQuery}
        />
      </div>

      <div class="field">
        <label for="logbook-band">Band</label>
        <select id="logbook-band" class="select mono" bind:value={bandFilter}>
          <option value="">All bands</option>
          {#each FILTER_BANDS as b}
            <option value={b}>{b}</option>
          {/each}
        </select>
      </div>

      <div class="field">
        <label for="logbook-mode">Mode</label>
        <select id="logbook-mode" class="select mono" bind:value={modeFilter}>
          <option value="">All modes</option>
          {#each FILTER_MODES as m}
            <option value={m}>{m}</option>
          {/each}
        </select>
      </div>

      <div class="field">
        <label for="logbook-qsl">QSL status</label>
        <select id="logbook-qsl" class="select" bind:value={qslFilter}>
          <option value="all">All contacts</option>
          <option value="confirmed">Confirmed</option>
          <option value="unconfirmed">Unconfirmed</option>
          <option value="queued">Queued</option>
        </select>
      </div>

      <div class="filter-actions">
        {#if hasActiveFilters}
          <button type="button" class="btn btn-sm" onclick={clearFilters}>
            Clear filters
          </button>
        {/if}
      </div>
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
    <section class="card" aria-labelledby="logbook-table-heading">
      <div class="card-header">
        <div>
          <h2 id="logbook-table-heading" class="card-title">Logged contacts</h2>
          <p class="card-subtitle">
            Showing <span class="mono">{filteredQsos.length}</span>
            {filteredQsos.length === 1 ? 'contact' : 'contacts'}
          </p>
        </div>
      </div>

      <div class="table-wrap table-flush">
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">UTC</th>
              <th scope="col">Callsign</th>
              <th scope="col">Entity</th>
              <th scope="col">Frequency</th>
              <th scope="col">Mode</th>
              <th scope="col">RST S/R</th>
              <th scope="col">Grid</th>
              <th scope="col">Activity</th>
              <th scope="col">QSL</th>
              <th scope="col">Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each filteredQsos as qso (qso.id)}
              {@const qslSummary = summarizeQsl(qso)}
              {@const club = isClubQso(qso)}
              <tr>
                <td class="mono utc-col">{formatUtc(qso.qso_start)}</td>
                <td>
                  <div class="call-cell">
                    <span class="callsign">{qso.call}</span>
                    {#if club}
                      <span
                        class="club-tag mono"
                        title={`Station ${qso.station_callsign} operated by ${qso.operator}`}
                      >
                        Stn {qso.station_callsign} / Op {qso.operator}
                      </span>
                    {/if}
                  </div>
                </td>
                <td>
                  <span class="country-cell">
                    <FlagIcon code={qso.country_code} name={qso.country} />
                    <span>{qso.country || '--'}</span>
                  </span>
                </td>
                <td class="mono">
                  <div>{qso.freq_hz ? `${formatHzToMHz(qso.freq_hz)} MHz` : '--'}</div>
                  <div class="muted">{qso.band}</div>
                </td>
                <td class="mono">
                  <div>{qso.submode || qso.mode}</div>
                  {#if qso.prop_mode === 'SAT' && qso.sat_name}
                    <div class="muted">SAT {qso.sat_name}</div>
                  {:else if qso.prop_mode}
                    <div class="muted">{qso.prop_mode}</div>
                  {/if}
                </td>
                <td class="mono">{qso.rst_sent || '--'} / {qso.rst_rcvd || '--'}</td>
                <td class="mono">
                  <div>{qso.grid || '--'}</div>
                  {#if qso.distance_km}
                    <div class="muted">{qso.distance_km.toLocaleString('en-US')} km</div>
                  {/if}
                </td>
                <td>
                  <div class="activity-pair">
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
                    <div class="row-actions">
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
                    <div class="row-actions">
                      <button type="button" class="btn btn-sm" onclick={() => openQslModal(qso)}>
                        QSL
                      </button>
                      <button type="button" class="btn btn-sm" onclick={() => openEditModal(qso)}>
                        Edit
                      </button>
                      <button
                        type="button"
                        class="btn btn-ghost btn-sm delete-trigger"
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
        <div class="card-footer load-more-footer">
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
  class="sb-dialog qsl-dialog m-auto"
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
    <form class="dialog-shell" onsubmit={saveQslChanges}>
      <div class="card-header">
        <div>
          <h2 id="qsl-modal-title" class="card-title">
            QSL status for <span class="callsign">{qslTarget.call}</span>
          </h2>
          <p class="card-subtitle">
            <span class="mono">{formatUtc(qslTarget.qso_start)}</span>
            <span class="mono">{qslTarget.band}</span>
            <span class="mono">{qslTarget.submode || qslTarget.mode}</span>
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

      <div class="qsl-tabs-bar">
        <div class="tabs" role="tablist" aria-label="QSL services">
          {#each QSL_TABS as tab}
            {@const tabState = qslDraft[tab.key]}
            <button
              type="button"
              role="tab"
              id={`qsl-tab-${tab.key}`}
              class="tab-btn"
              aria-selected={qslActiveTab === tab.key}
              aria-controls={`qsl-panel-${tab.key}`}
              onclick={() => (qslActiveTab = tab.key)}
            >
              <span>{tab.label}</span>
              {#if tabState?.rcvd === 'Y'}
                <span class="tab-dot dot-confirmed" aria-label="Confirmed"></span>
              {:else if tabState?.sent === 'Q'}
                <span class="tab-dot dot-queued" aria-label="Queued"></span>
              {:else if tabState?.sent === 'Y' || tabState?.sent === 'R'}
                <span class="tab-dot dot-sent" aria-label="Sent"></span>
              {/if}
            </button>
          {/each}
        </div>
      </div>

      <div class="modal-body form-grid">
        {#if qslModalError}
          <div class="alert alert-error" role="alert">
            <p>{qslModalError}</p>
          </div>
        {/if}

        {#each QSL_TABS as tab}
          {#if qslActiveTab === tab.key}
            {@const current = qslDraft[tab.key]}
            <div
              id={`qsl-panel-${tab.key}`}
              role="tabpanel"
              aria-labelledby={`qsl-tab-${tab.key}`}
              class="form-grid"
            >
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
                <div class="qsl-image-box">
                  <div class="qsl-image-header">
                    <div>
                      <h3 class="card-title">{tab.label} images</h3>
                      <p class="field-hint">
                        {tab.key === 'paper'
                          ? 'Upload JPEG, PNG, GIF, or WebP scans of the front or back of the paper QSL card.'
                          : 'Pull the electronic card image from eQSL.cc or refresh stored images.'}
                      </p>
                    </div>
                    <div class="qsl-image-actions">
                      {#if tab.key === 'paper'}
                        <select
                          class="select select-compact"
                          aria-label="QSL card side"
                          bind:value={qslImageSide}
                          disabled={qslImageUploading}
                        >
                          <option value="front">Front</option>
                          <option value="back">Back</option>
                        </select>
                        <label class="btn btn-sm file-trigger" class:is-disabled={qslImageUploading}>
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
                    <div class="alert alert-info" role="status">
                      <p>{qslImageNotice}</p>
                    </div>
                  {/if}

                  {#if qslImagesLoading && tabImages.length === 0}
                    <div class="qsl-image-empty">
                      <span>Loading QSL images...</span>
                    </div>
                  {:else if tabImages.length > 0}
                    <div class="qsl-image-grid">
                      {#each tabImages as img (img.id)}
                        <div class="qsl-image-preview">
                          <img
                            src={qslImageUrl(img)}
                            alt={`${tab.label} ${img.side || 'front'} image for ${qslTarget.call}`}
                            loading="lazy"
                          />
                          <div class="qsl-image-meta">
                            <span class="mono">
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
                    <div class="qsl-image-empty">
                      <span>
                        {tab.key === 'paper'
                          ? 'No paper QSL card images uploaded yet.'
                          : 'No eQSL card image fetched yet.'}
                      </span>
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

<!-- Edit QSO modal -->
<dialog
  bind:this={editDialogEl}
  class="sb-dialog m-auto"
  aria-labelledby="edit-modal-title"
  onclick={handleEditBackdropClick}
  oncancel={() => {
    editTarget = null;
    editDraft = null;
    editModalError = '';
  }}
>
  {#if editTarget && editDraft}
    <form class="dialog-shell" onsubmit={saveEditChanges}>
      <div class="card-header">
        <div>
          <h2 id="edit-modal-title" class="card-title">
            Edit contact <span class="callsign">{editTarget.call}</span>
          </h2>
          <p class="card-subtitle">
            Logged <span class="mono">{formatUtc(editTarget.qso_start)}</span>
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

      <div class="modal-body form-grid">
        {#if editModalError}
          <div class="alert alert-error" role="alert">
            <p>{editModalError}</p>
          </div>
        {/if}

        <div class="form-row">
          <div class="field">
            <label for="edit-call">Callsign</label>
            <input
              id="edit-call"
              type="text"
              class="input mono"
              bind:value={editDraft.call}
              required
            />
          </div>

          <div class="field">
            <label for="edit-band">Band</label>
            <select id="edit-band" class="select mono" bind:value={editDraft.band}>
              {#each FILTER_BANDS as b}
                <option value={b}>{b}</option>
              {/each}
            </select>
          </div>

          <div class="field">
            <label for="edit-freq">Frequency (MHz)</label>
            <input
              id="edit-freq"
              type="text"
              inputmode="decimal"
              class="input mono"
              bind:value={editFreqMHz}
            />
          </div>
        </div>

        <div class="form-row">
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
            <label for="edit-rst-sent">RST sent</label>
            <input id="edit-rst-sent" type="text" class="input mono" bind:value={editDraft.rst_sent} />
          </div>

          <div class="field">
            <label for="edit-rst-rcvd">RST received</label>
            <input id="edit-rst-rcvd" type="text" class="input mono" bind:value={editDraft.rst_rcvd} />
          </div>
        </div>

        <div class="form-row">
          <div class="field">
            <label for="edit-grid">Grid square</label>
            <input id="edit-grid" type="text" class="input mono" bind:value={editDraft.grid} />
          </div>

          <div class="field">
            <label for="edit-state">State</label>
            <input id="edit-state" type="text" class="input mono" bind:value={editDraft.state} />
          </div>

          <div class="field">
            <label for="edit-pota">POTA reference</label>
            <input id="edit-pota" type="text" class="input mono" bind:value={editDraft.pota_ref} />
          </div>
        </div>

        <div class="field">
          <label for="edit-comment">Notes</label>
          <textarea id="edit-comment" class="textarea" bind:value={editDraft.comment}></textarea>
        </div>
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

<style>
  .logbook-stack {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .filter-bar {
    display: grid;
    grid-template-columns: minmax(220px, 1.8fr) repeat(3, minmax(130px, 1fr)) auto;
    gap: var(--space-3);
    align-items: end;
  }

  .filter-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    min-height: 36px;
  }

  .table-flush {
    border: none;
    border-radius: 0 0 var(--radius-lg) var(--radius-lg);
  }

  .load-more-footer {
    justify-content: center;
  }

  .utc-col {
    white-space: nowrap;
  }

  .call-cell {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .club-tag {
    display: inline-block;
    width: fit-content;
    padding: 0.0625rem 0.375rem;
    border-radius: var(--radius-sm);
    background-color: var(--status-queued-bg);
    color: var(--status-queued);
    border: 1px solid color-mix(in srgb, var(--status-queued) 30%, transparent);
    font-size: 0.6875rem;
    font-weight: 600;
  }

  .country-cell {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    white-space: nowrap;
  }

  .activity-pair {
    display: inline-flex;
    align-items: center;
    gap: 0.375rem;
  }

  .row-actions {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
    white-space: nowrap;
  }

  .delete-trigger {
    color: var(--status-alert);
  }

  .sb-dialog {
    padding: 0;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
    background-color: var(--bg-surface);
    color: var(--text-primary);
    box-shadow: var(--shadow-lg);
    width: min(640px, calc(100vw - 2rem));
    max-height: 90vh;
    overflow: hidden;
  }

  .qsl-dialog {
    width: min(720px, calc(100vw - 2rem));
  }

  .sb-dialog::backdrop {
    background-color: var(--overlay-backdrop);
  }

  .dialog-shell {
    display: flex;
    flex-direction: column;
    max-height: 90vh;
  }

  .qsl-tabs-bar {
    padding: 0 var(--space-5);
    background-color: var(--bg-subtle);
    border-bottom: 1px solid var(--border-default);
  }

  .qsl-tabs-bar .tabs {
    border-bottom: none;
  }

  .tab-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    display: inline-block;
  }

  .dot-confirmed {
    background-color: var(--status-confirmed);
  }

  .dot-queued {
    background-color: var(--status-queued);
  }

  .dot-sent {
    background-color: var(--status-worked);
  }

  .qsl-image-box {
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    padding: var(--space-4);
    background-color: var(--bg-subtle);
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .qsl-image-header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .file-trigger {
    position: relative;
    cursor: pointer;
  }

  .file-trigger.is-disabled {
    opacity: 0.6;
    pointer-events: none;
  }

  .qsl-image-actions {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .select-compact {
    width: auto;
    min-height: 30px;
    padding: 0.25rem 0.5rem;
    font-size: 0.8125rem;
  }

  .qsl-image-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: var(--space-3);
  }

  .qsl-image-preview {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .qsl-image-preview img {
    max-width: 100%;
    max-height: 220px;
    object-fit: contain;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-default);
    background-color: var(--bg-surface);
  }

  .qsl-image-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .qsl-image-empty {
    padding: var(--space-4);
    border: 1px dashed var(--border-default);
    border-radius: var(--radius-sm);
    text-align: center;
    font-size: 0.8125rem;
    color: var(--text-secondary);
    background-color: var(--bg-surface);
  }

  @media (max-width: 1080px) {
    .filter-bar {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .filter-search {
      grid-column: 1 / -1;
    }

    .filter-actions {
      grid-column: 1 / -1;
    }
  }

  @media (max-width: 560px) {
    .filter-bar {
      grid-template-columns: 1fr;
    }
  }
</style>
