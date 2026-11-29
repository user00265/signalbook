<script>
  import { api, ApiError } from '../lib/api.js';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    logbook = null,
    onCountChange = null
  } = $props();

  const STATUS_FILTERS = [
    { id: 'all', label: 'All', countKey: 'total' },
    { id: 'open', label: 'Open', countKey: 'open' },
    { id: 'nil', label: 'Not in log', countKey: 'nil' },
    { id: 'pending', label: 'Pending', countKey: 'pending' },
    { id: 'done', label: 'Done', countKey: 'done' },
    { id: 'rejected', label: 'Rejected', countKey: 'rejected' }
  ];

  const ROUTE_OPTIONS = [
    { value: 'all', label: 'All routes' },
    { value: 'B', label: 'Bureau (B)' },
    { value: 'D', label: 'Direct (D)' },
    { value: 'E', label: 'Electronic (E)' },
    { value: 'nil', label: 'NIL' }
  ];

  let statusFilter = $state('all');
  let routeFilter = $state('all');
  let callFilter = $state('');
  let limit = $state(100);

  let loading = $state(false);
  let loadError = $state('');
  let notice = $state('');
  let actionError = $state('');

  let items = $state([]);
  let counts = $state({
    open: 0,
    nil: 0,
    pending: 0,
    done: 0,
    rejected: 0,
    total: 0
  });
  let configuredServices = $state({ lotw: false, eqsl: false });

  let selectedIds = $state([]);
  let expandedIds = $state([]);
  let bulkBusy = $state(false);
  let confirmBulkDelete = $state(false);
  let rowBusyId = $state('');

  // Candidate QSO search modal state
  let candidateDialogEl = $state(null);
  let candidateTarget = $state(null);
  let candidateMode = $state('call'); // 'call' | 'window'
  let candidatesLoading = $state(false);
  let candidatesError = $state('');
  let candidates = $state([]);
  let matchingQsoId = $state('');

  // Electronic upload confirmation modal state
  let uploadDialogEl = $state(null);
  let uploadTarget = $state(null);
  let uploadProvider = $state('lotw'); // 'lotw' | 'eqsl'
  let markDoneOnConfirm = $state(true);
  let uploadSubmitting = $state(false);
  let uploadError = $state('');

  let logbookId = $derived(logbook?.id ? String(logbook.id) : '');
  let allVisibleSelected = $derived(
    items.length > 0 && items.every((item) => selectedIds.includes(item.id))
  );
  let selectedCount = $derived(selectedIds.length);

  $effect(() => {
    const id = logbookId;
    const status = statusFilter;
    const route = routeFilter;
    if (!id) {
      items = [];
      selectedIds = [];
      expandedIds = [];
      counts = { open: 0, nil: 0, pending: 0, done: 0, rejected: 0, total: 0 };
      onCountChange?.(0);
      return;
    }
    void status;
    void route;
    loadRequests();
  });

  function clearFeedback() {
    notice = '';
    actionError = '';
  }

  function formatUtcTimestamp(value) {
    if (!value) return '—';
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return String(value);
    const iso = d.toISOString();
    return `${iso.slice(0, 10)} ${iso.slice(11, 16)} UTC`;
  }

  function routeBadgeInfo(route) {
    if (route === 'B') return { label: 'Bureau', variant: 'unworked' };
    if (route === 'D') return { label: 'Direct', variant: 'worked' };
    if (route === 'E') return { label: 'Electronic', variant: 'queued' };
    return { label: 'NIL', variant: 'alert' };
  }

  function statusBadgeInfo(status) {
    if (status === 'open') return { label: 'Open', variant: 'worked' };
    if (status === 'nil') return { label: 'Not in log', variant: 'alert' };
    if (status === 'pending') return { label: 'Pending', variant: 'queued' };
    if (status === 'done') return { label: 'Done', variant: 'confirmed' };
    if (status === 'rejected') return { label: 'Rejected', variant: 'unworked' };
    return { label: status || 'Unknown', variant: 'unworked' };
  }

  function providerLabel(provider) {
    if (provider === 'lotw') return 'LoTW';
    if (provider === 'eqsl') return 'eQSL';
    return provider || '';
  }

  function qslChipClasses(code) {
    if (code === 'Y') {
      return 'border-confirmed/35 bg-confirmed-bg text-confirmed';
    }
    if (code === 'R' || code === 'Q') {
      return 'border-queued/35 bg-queued-bg text-queued';
    }
    if (code === 'I') {
      return 'border-alert/35 bg-alert-bg text-alert';
    }
    return 'border-border bg-subtle text-muted';
  }

  function qslCodeLabel(code) {
    return code || 'N';
  }

  async function loadRequests() {
    if (!logbookId) return;
    loading = true;
    loadError = '';
    confirmBulkDelete = false;
    try {
      const res = await api.get(`/logbooks/${encodeURIComponent(logbookId)}/oqrs/requests`, {
        query: {
          status: statusFilter,
          route: routeFilter,
          call: callFilter.trim().toUpperCase(),
          limit
        }
      });
      const nextItems = Array.isArray(res?.items) ? res.items : [];
      items = nextItems;
      const visibleIds = new Set(nextItems.map((i) => i.id));
      selectedIds = selectedIds.filter((id) => visibleIds.has(id));
      expandedIds = expandedIds.filter((id) => visibleIds.has(id));

      const nextCounts = {
        open: Number(res?.counts?.open) || 0,
        nil: Number(res?.counts?.nil) || 0,
        pending: Number(res?.counts?.pending) || 0,
        done: Number(res?.counts?.done) || 0,
        rejected: Number(res?.counts?.rejected) || 0,
        total: Number(res?.counts?.total) || 0
      };
      counts = nextCounts;
      configuredServices = {
        lotw: Boolean(res?.configured_electronic_services?.lotw),
        eqsl: Boolean(res?.configured_electronic_services?.eqsl)
      };
      onCountChange?.(nextCounts.open + nextCounts.nil);
    } catch (err) {
      loadError = err instanceof ApiError ? err.message : 'Could not load OQRS requests.';
    } finally {
      loading = false;
    }
  }

  function handleSearchSubmit(event) {
    event.preventDefault();
    loadRequests();
  }

  function toggleSelectAll() {
    confirmBulkDelete = false;
    if (allVisibleSelected) {
      selectedIds = [];
    } else {
      selectedIds = items.map((item) => item.id);
    }
  }

  function toggleSelectRow(id) {
    confirmBulkDelete = false;
    if (selectedIds.includes(id)) {
      selectedIds = selectedIds.filter((x) => x !== id);
    } else {
      selectedIds = [...selectedIds, id];
    }
  }

  function toggleExpandRow(id) {
    if (expandedIds.includes(id)) {
      expandedIds = expandedIds.filter((x) => x !== id);
    } else {
      expandedIds = [...expandedIds, id];
    }
  }

  async function runBulkAction(action) {
    if (!logbookId || selectedIds.length === 0) return;
    clearFeedback();
    bulkBusy = true;
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(logbookId)}/oqrs/requests/bulk`, {
        ids: selectedIds,
        action
      });
      const affected = Number(res?.affected) || 0;
      const labels = {
        queue: `Queued ${affected} matched request(s) for QSL dispatch.`,
        done: `Marked ${affected} request(s) as done.`,
        reject: `Rejected ${affected} request(s).`,
        delete: `Deleted ${affected} request(s).`
      };
      notice = labels[action] || `Updated ${affected} request(s).`;
      selectedIds = [];
      confirmBulkDelete = false;
      await loadRequests();
    } catch (err) {
      actionError = err instanceof ApiError ? err.message : 'Bulk update failed.';
    } finally {
      bulkBusy = false;
    }
  }

  async function handleUnmatch(item) {
    if (!logbookId || !item?.id) return;
    clearFeedback();
    rowBusyId = item.id;
    try {
      await api.delete(
        `/logbooks/${encodeURIComponent(logbookId)}/oqrs/requests/${encodeURIComponent(item.id)}/match`
      );
      notice = `Unmatched QSO from ${item.requester_callsign} request.`;
      await loadRequests();
    } catch (err) {
      actionError = err instanceof ApiError ? err.message : 'Could not unmatch QSO.';
    } finally {
      rowBusyId = '';
    }
  }

  async function openCandidateModal(item, mode) {
    candidateTarget = item;
    candidateMode = mode;
    candidates = [];
    candidatesError = '';
    matchingQsoId = '';
    if (candidateDialogEl && !candidateDialogEl.open) {
      candidateDialogEl.showModal();
    }
    await fetchCandidates(item.id, mode);
  }

  function closeCandidateModal() {
    if (candidateDialogEl?.open) {
      candidateDialogEl.close();
    }
    candidateTarget = null;
    candidates = [];
    candidatesError = '';
    matchingQsoId = '';
  }

  function handleCandidateBackdropClick(event) {
    if (event.target === candidateDialogEl) {
      closeCandidateModal();
    }
  }

  async function fetchCandidates(reqId, mode) {
    if (!logbookId || !reqId) return;
    candidateMode = mode;
    candidatesLoading = true;
    candidatesError = '';
    try {
      const res = await api.get(
        `/logbooks/${encodeURIComponent(logbookId)}/oqrs/requests/${encodeURIComponent(reqId)}/candidates`,
        { query: { mode } }
      );
      candidates = Array.isArray(res?.candidates) ? res.candidates : [];
    } catch (err) {
      candidatesError = err instanceof ApiError ? err.message : 'Could not search candidate QSOs.';
    } finally {
      candidatesLoading = false;
    }
  }

  async function matchCandidate(qsoId, queue) {
    if (!logbookId || !candidateTarget?.id || !qsoId) return;
    clearFeedback();
    candidatesError = '';
    matchingQsoId = qsoId;
    try {
      await api.post(
        `/logbooks/${encodeURIComponent(logbookId)}/oqrs/requests/${encodeURIComponent(candidateTarget.id)}/match`,
        { qso_id: qsoId, queue }
      );
      notice = queue
        ? `Matched ${candidateTarget.requester_callsign} and queued QSL dispatch.`
        : `Matched ${candidateTarget.requester_callsign} to the selected QSO.`;
      closeCandidateModal();
      await loadRequests();
    } catch (err) {
      candidatesError = err instanceof ApiError ? err.message : 'Could not match QSO.';
    } finally {
      matchingQsoId = '';
    }
  }

  function openUploadModal(item, provider) {
    uploadTarget = item;
    uploadProvider = provider;
    markDoneOnConfirm = true;
    uploadError = '';
    uploadSubmitting = false;
    if (uploadDialogEl && !uploadDialogEl.open) {
      uploadDialogEl.showModal();
    }
  }

  function closeUploadModal() {
    if (uploadDialogEl?.open) {
      uploadDialogEl.close();
    }
    uploadTarget = null;
    uploadError = '';
    uploadSubmitting = false;
  }

  function handleUploadBackdropClick(event) {
    if (event.target === uploadDialogEl) {
      closeUploadModal();
    }
  }

  async function handleConfirmElectronicUpload(event) {
    event.preventDefault();
    if (!logbookId || !uploadTarget?.id) return;
    clearFeedback();
    uploadError = '';
    uploadSubmitting = true;
    try {
      await api.post(
        `/logbooks/${encodeURIComponent(logbookId)}/oqrs/requests/${encodeURIComponent(uploadTarget.id)}/upload-electronic`,
        {
          provider: uploadProvider,
          mark_done_on_confirm: markDoneOnConfirm
        }
      );
      const svc = providerLabel(uploadProvider);
      notice = markDoneOnConfirm
        ? `Queued ${svc} upload for ${uploadTarget.requester_callsign}. Request will complete once ${svc} confirms acceptance.`
        : `Queued ${svc} upload for ${uploadTarget.requester_callsign}.`;
      closeUploadModal();
      await loadRequests();
    } catch (err) {
      uploadError = err instanceof ApiError ? err.message : 'Could not queue electronic upload.';
    } finally {
      uploadSubmitting = false;
    }
  }
</script>

<section class="flex flex-col gap-4" aria-labelledby="oqrs-page-title">
  <!-- Header -->
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <div class="flex flex-wrap items-center gap-2.5">
        <h1 id="oqrs-page-title">OQRS requests</h1>
        {#if logbook}
          <span class="px-2 py-0.5 rounded-md border border-border bg-subtle text-xs mono font-semibold text-ink">
            {logbook.callsign || logbook.station_callsign}
          </span>
          <span class="text-sm text-muted">{logbook.name}</span>
        {/if}
      </div>
      <p class="text-sm text-muted mt-1">
        Review incoming paper and electronic QSL requests, match contacts in this logbook, and dispatch cards or uploads.
      </p>
    </div>

    <div class="flex items-center gap-2">
      <button type="button" class="btn btn-sm" onclick={loadRequests} disabled={loading || !logbookId}>
        {loading ? 'Refreshing...' : 'Refresh'}
      </button>
    </div>
  </div>

  {#if !logbookId}
    <StateBox
      state="empty"
      title="No active logbook selected"
      message="Select a logbook where you hold an Officer or Editor role to manage OQRS requests."
    />
  {:else}
    {#if notice}
      <div class="alert alert-info" role="status">
        <p>{notice}</p>
      </div>
    {/if}

    {#if actionError}
      <div class="alert alert-error" role="alert">
        <p>{actionError}</p>
      </div>
    {/if}

    <!-- Status filter pills + Route & Callsign filters -->
    <div class="card">
      <div class="card-body flex flex-col gap-4">
        <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Filter by request status">
          {#each STATUS_FILTERS as sf}
            {@const isActive = statusFilter === sf.id}
            {@const countVal = counts[sf.countKey] ?? 0}
            <button
              type="button"
              class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md border text-xs font-medium cursor-pointer transition-colors {isActive
                ? 'border-accent bg-confirmed-bg text-confirmed font-semibold'
                : 'border-border bg-surface text-ink hover:bg-subtle'}"
              aria-pressed={isActive}
              onclick={() => {
                statusFilter = sf.id;
              }}
            >
              <span>{sf.label}</span>
              <span
                class="mono tabular-nums px-1.5 py-0.25 rounded-full text-[11px] {isActive
                  ? 'bg-surface/80 text-confirmed'
                  : 'bg-subtle text-muted'}"
              >
                {countVal}
              </span>
            </button>
          {/each}
        </div>

        <form class="flex flex-wrap items-end gap-3" onsubmit={handleSearchSubmit}>
          <div class="field w-full sm:w-44">
            <label for="oqrs-route-filter">Route</label>
            <select id="oqrs-route-filter" class="select" bind:value={routeFilter}>
              {#each ROUTE_OPTIONS as opt}
                <option value={opt.value}>{opt.label}</option>
              {/each}
            </select>
          </div>

          <div class="field flex-1 min-w-[180px] max-w-xs">
            <label for="oqrs-call-filter">Requester callsign</label>
            <input
              id="oqrs-call-filter"
              type="search"
              class="input mono uppercase"
              placeholder="Filter callsign..."
              bind:value={callFilter}
            />
          </div>

          <div class="flex items-center gap-2">
            <button type="submit" class="btn btn-primary btn-sm" disabled={loading}>
              Filter
            </button>
            {#if callFilter || routeFilter !== 'all' || statusFilter !== 'all'}
              <button
                type="button"
                class="btn btn-sm"
                onclick={() => {
                  statusFilter = 'all';
                  routeFilter = 'all';
                  callFilter = '';
                  loadRequests();
                }}
              >
                Reset
              </button>
            {/if}
          </div>
        </form>

        <!-- Bulk action bar -->
        <div
          class="flex flex-wrap items-center justify-between gap-2 pt-3 border-t border-border-muted"
          aria-label="Bulk request actions"
        >
          <span class="text-xs text-muted">
            {#if selectedCount > 0}
              <strong class="text-ink mono tabular-nums">{selectedCount}</strong>
              {selectedCount === 1 ? 'request selected' : 'requests selected'}
            {:else}
              Select one or more requests to run bulk actions.
            {/if}
          </span>

          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="btn btn-sm"
              disabled={selectedCount === 0 || bulkBusy}
              onclick={() => runBulkAction('queue')}
            >
              Add to QSL queue
            </button>
            <button
              type="button"
              class="btn btn-sm"
              disabled={selectedCount === 0 || bulkBusy}
              onclick={() => runBulkAction('done')}
            >
              Mark done
            </button>
            <button
              type="button"
              class="btn btn-sm"
              disabled={selectedCount === 0 || bulkBusy}
              onclick={() => runBulkAction('reject')}
            >
              Reject
            </button>
            {#if confirmBulkDelete}
              <button
                type="button"
                class="btn btn-danger btn-sm"
                disabled={selectedCount === 0 || bulkBusy}
                onclick={() => runBulkAction('delete')}
              >
                Confirm delete ({selectedCount})
              </button>
              <button
                type="button"
                class="btn btn-sm"
                disabled={bulkBusy}
                onclick={() => {
                  confirmBulkDelete = false;
                }}
              >
                Cancel
              </button>
            {:else}
              <button
                type="button"
                class="btn btn-danger btn-sm"
                disabled={selectedCount === 0 || bulkBusy}
                onclick={() => {
                  confirmBulkDelete = true;
                }}
              >
                Delete
              </button>
            {/if}
          </div>
        </div>
      </div>
    </div>

    <!-- Request table -->
    {#if loading && items.length === 0}
      <StateBox
        state="loading"
        title="Loading OQRS requests"
        message="Fetching requests and reconciling QSL dispatch status."
      />
    {:else if loadError}
      <StateBox
        state="error"
        title="Could not load OQRS requests"
        message={loadError}
        onRetry={loadRequests}
      />
    {:else if items.length === 0}
      <StateBox
        state="empty"
        title="No matching OQRS requests"
        message="No requests match the selected status, route, or callsign filter for this logbook."
      />
    {:else}
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th class="w-10">
                <input
                  type="checkbox"
                  aria-label="Select all visible OQRS requests"
                  checked={allVisibleSelected}
                  onchange={toggleSelectAll}
                />
              </th>
              <th>Requester</th>
              <th>UTC date / time</th>
              <th>Band / Mode</th>
              <th>Route</th>
              <th>Status</th>
              <th>Matched QSO</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each items as item (item.id)}
              {@const isChecked = selectedIds.includes(item.id)}
              {@const isExpanded = expandedIds.includes(item.id)}
              {@const routeInfo = routeBadgeInfo(item.qsl_route)}
              {@const statusInfo = statusBadgeInfo(item.status)}
              {@const canUploadElectronic =
                item.qsl_route === 'E' && Boolean(item.qso_id) && item.status === 'open'}
              {@const showLotwUpload =
                canUploadElectronic && configuredServices.lotw && item.qso?.lotw_qsl_sent !== 'Y'}
              {@const showEqslUpload =
                canUploadElectronic && configuredServices.eqsl && item.qso?.eqsl_qsl_sent !== 'Y'}
              <tr class={item.is_rerequest ? 'bg-alert-bg/45' : ''}>
                <td class={item.is_rerequest ? 'border-l-4 border-l-alert' : ''}>
                  <input
                    type="checkbox"
                    aria-label="Select request from {item.requester_callsign}"
                    checked={isChecked}
                    onchange={() => toggleSelectRow(item.id)}
                  />
                </td>

                <td>
                  <div class="flex flex-col gap-1">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="callsign text-ink">{item.requester_callsign}</span>
                      {#if item.is_rerequest}
                        <StatusBadge
                          variant="alert"
                          label="Re-request"
                          title="A QSL card was already marked sent for this QSO"
                        />
                      {/if}
                    </div>
                    {#if item.is_rerequest && item.rerequest_reason}
                      <p class="text-xs text-alert font-medium max-w-[260px] leading-snug">
                        {item.rerequest_reason}
                      </p>
                    {/if}
                  </div>
                </td>

                <td class="mono whitespace-nowrap">
                  <div>{item.qso_date}</div>
                  <div class="text-xs text-muted">{item.qso_time} UTC</div>
                </td>

                <td class="mono whitespace-nowrap">
                  <span class="font-medium text-ink">{item.band}</span>
                  <span class="text-muted ml-1.5">{item.mode}</span>
                </td>

                <td>
                  <StatusBadge variant={routeInfo.variant} label={routeInfo.label} />
                </td>

                <td>
                  <div class="flex flex-col items-start gap-1">
                    <StatusBadge variant={statusInfo.variant} label={statusInfo.label} />
                    {#if item.auto_complete_provider && item.status === 'open'}
                      <span class="text-[11px] text-queued font-medium">
                        Waiting for {providerLabel(item.auto_complete_provider)} acceptance
                      </span>
                    {/if}
                  </div>
                </td>

                <td>
                  {#if item.qso_id && item.qso}
                    <div class="flex flex-col gap-1.5">
                      <div class="flex flex-wrap items-center gap-1">
                        <span
                          class="inline-flex items-center px-1.5 py-0.5 rounded border text-[11px] mono font-semibold {qslChipClasses(item.qso.qsl_sent)}"
                          title="Paper QSL sent status{item.qso.qsl_sent_via ? ` via ${item.qso.qsl_sent_via}` : ''}"
                        >
                          QSL:{qslCodeLabel(item.qso.qsl_sent)}{item.qso.qsl_sent_via ? `/${item.qso.qsl_sent_via}` : ''}
                        </span>
                        <span
                          class="inline-flex items-center px-1.5 py-0.5 rounded border text-[11px] mono font-semibold {qslChipClasses(item.qso.lotw_qsl_sent)}"
                          title="LoTW sent status"
                        >
                          LoTW:{qslCodeLabel(item.qso.lotw_qsl_sent)}
                        </span>
                        <span
                          class="inline-flex items-center px-1.5 py-0.5 rounded border text-[11px] mono font-semibold {qslChipClasses(item.qso.eqsl_qsl_sent)}"
                          title="eQSL sent status"
                        >
                          eQSL:{qslCodeLabel(item.qso.eqsl_qsl_sent)}
                        </span>
                      </div>
                      <div class="flex items-center gap-2">
                        <span class="text-xs mono text-muted">{formatUtcTimestamp(item.qso.qso_start)}</span>
                        <button
                          type="button"
                          class="text-xs text-alert hover:underline bg-transparent border-0 p-0 cursor-pointer"
                          disabled={rowBusyId === item.id}
                          onclick={() => handleUnmatch(item)}
                        >
                          Unmatch
                        </button>
                      </div>
                    </div>
                  {:else if item.qso_id}
                    <div class="flex items-center gap-2">
                      <span class="text-xs text-muted">Matched</span>
                      <button
                        type="button"
                        class="text-xs text-alert hover:underline bg-transparent border-0 p-0 cursor-pointer"
                        disabled={rowBusyId === item.id}
                        onclick={() => handleUnmatch(item)}
                      >
                        Unmatch
                      </button>
                    </div>
                  {:else}
                    <span class="text-xs text-muted">Unmatched</span>
                  {/if}
                </td>

                <td>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <button
                      type="button"
                      class="btn btn-sm"
                      onclick={() => openCandidateModal(item, 'call')}
                    >
                      Search Call
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm"
                      onclick={() => openCandidateModal(item, 'window')}
                    >
                      Search ±50m
                    </button>
                    {#if showLotwUpload}
                      <button
                        type="button"
                        class="btn btn-primary btn-sm"
                        onclick={() => openUploadModal(item, 'lotw')}
                      >
                        Upload to LoTW
                      </button>
                    {/if}
                    {#if showEqslUpload}
                      <button
                        type="button"
                        class="btn btn-primary btn-sm"
                        onclick={() => openUploadModal(item, 'eqsl')}
                      >
                        Upload to eQSL
                      </button>
                    {/if}
                    <button
                      type="button"
                      class="btn btn-ghost btn-sm"
                      aria-expanded={isExpanded}
                      onclick={() => toggleExpandRow(item.id)}
                    >
                      {isExpanded ? 'Hide details' : 'Details'}
                    </button>
                  </div>
                </td>
              </tr>

              {#if isExpanded}
                <tr class="bg-subtle/60">
                  <td colspan="8" class="!py-3 !px-4">
                    <div class="grid grid-cols-1 md:grid-cols-3 gap-4 text-sm">
                      <div class="flex flex-col gap-1">
                        <span class="text-xs font-semibold text-muted">Requester contact</span>
                        {#if item.requester_email}
                          <a href={`mailto:${item.requester_email}`} class="mono text-xs break-all">
                            {item.requester_email}
                          </a>
                        {:else}
                          <span class="text-xs text-muted">No email provided</span>
                        {/if}
                        <span class="text-xs text-muted mt-1">
                          Submitted <span class="mono">{formatUtcTimestamp(item.created_at)}</span>
                        </span>
                        {#if item.auto_complete_provider && item.status === 'open'}
                          <span class="text-xs text-queued font-medium mt-1">
                            Waiting for {providerLabel(item.auto_complete_provider)} acceptance
                          </span>
                        {/if}
                      </div>

                      <div class="flex flex-col gap-1">
                        <span class="text-xs font-semibold text-muted">Mailing address</span>
                        {#if item.mailing_address}
                          <pre class="m-0 text-xs whitespace-pre-wrap text-ink font-sans">{item.mailing_address}</pre>
                        {:else}
                          <span class="text-xs text-muted">
                            {item.qsl_route === 'D' ? 'No mailing address provided' : 'Not required for this route'}
                          </span>
                        {/if}
                      </div>

                      <div class="flex flex-col gap-2">
                        {#if item.is_rerequest}
                          <div class="p-2.5 rounded-md border border-alert bg-alert-bg text-xs">
                            <div class="font-semibold text-alert">Re-request reason</div>
                            <p class="mt-0.5 text-ink">
                              {item.rerequest_reason || 'No reason provided.'}
                            </p>
                          </div>
                        {/if}
                        <div class="flex flex-col gap-1">
                          <span class="text-xs font-semibold text-muted">Operator note</span>
                          {#if item.note}
                            <p class="text-xs text-ink whitespace-pre-wrap">{item.note}</p>
                          {:else}
                            <span class="text-xs text-muted">No note attached.</span>
                          {/if}
                        </div>
                      </div>
                    </div>
                  </td>
                </tr>
              {/if}
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  {/if}
</section>

<!-- Candidate QSO Modal -->
<dialog
  bind:this={candidateDialogEl}
  class="sb-dialog m-auto w-[min(780px,calc(100vw-2rem))]"
  aria-labelledby="oqrs-candidates-title"
  onclick={handleCandidateBackdropClick}
  oncancel={() => {
    candidateTarget = null;
    candidates = [];
    candidatesError = '';
  }}
>
  {#if candidateTarget}
    <div class="flex flex-col max-h-[88vh]">
      <div class="card-header">
        <div>
          <h2 id="oqrs-candidates-title" class="card-title">
            Match QSO for <span class="callsign">{candidateTarget.requester_callsign}</span>
          </h2>
          <p class="card-subtitle mono text-xs">
            Requested {candidateTarget.qso_date} {candidateTarget.qso_time} UTC {candidateTarget.band} {candidateTarget.mode}
          </p>
        </div>
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          aria-label="Close candidate search dialog"
          onclick={closeCandidateModal}
        >
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
            <path
              fill="currentColor"
              d="M3.72 3.72a.75.75 0 0 1 1.06 0L8 6.94l3.22-3.22a.75.75 0 1 1 1.06 1.06L9.06 8l3.22 3.22a.75.75 0 1 1-1.06 1.06L8 9.06l-3.22 3.22a.75.75 0 0 1-1.06-1.06L6.94 8 3.72 4.78a.75.75 0 0 1 0-1.06Z"
            />
          </svg>
        </button>
      </div>

      <div class="px-5 py-3 bg-subtle border-b border-border-muted flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="btn btn-sm {candidateMode === 'call' ? 'btn-primary' : ''}"
          disabled={candidatesLoading}
          onclick={() => fetchCandidates(candidateTarget.id, 'call')}
        >
          Search by callsign
        </button>
        <button
          type="button"
          class="btn btn-sm {candidateMode === 'window' ? 'btn-primary' : ''}"
          disabled={candidatesLoading}
          onclick={() => fetchCandidates(candidateTarget.id, 'window')}
        >
          Search ±50m UTC window
        </button>
      </div>

      <div class="modal-body flex flex-col gap-3">
        {#if candidatesError}
          <div class="alert alert-error" role="alert">
            <p>{candidatesError}</p>
          </div>
        {/if}

        {#if candidatesLoading}
          <StateBox
            state="loading"
            title="Searching logbook"
            message="Looking for candidate QSOs in this logbook."
          />
        {:else if candidates.length === 0}
          <StateBox
            state="empty"
            title="No candidate QSOs found"
            message={candidateMode === 'call'
              ? 'Try searching the ±50 minute UTC window to find busted callsigns.'
              : 'No QSOs were logged within 50 minutes of the requested UTC time.'}
          />
        {:else}
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>UTC start</th>
                  <th>Callsign</th>
                  <th>Band / Mode</th>
                  <th>QSL status</th>
                  <th>Action</th>
                </tr>
              </thead>
              <tbody>
                {#each candidates as cand (cand.id)}
                  {@const busy = matchingQsoId === cand.id}
                  <tr>
                    <td class="mono whitespace-nowrap text-xs">{formatUtcTimestamp(cand.qso_start)}</td>
                    <td class="callsign">{cand.call}</td>
                    <td class="mono whitespace-nowrap">
                      {cand.band} {cand.submode || cand.mode}
                    </td>
                    <td>
                      <div class="flex flex-wrap items-center gap-1">
                        <span class="inline-flex items-center px-1.5 py-0.5 rounded border text-[11px] mono font-semibold {qslChipClasses(cand.qsl_sent)}">
                          QSL:{qslCodeLabel(cand.qsl_sent)}
                        </span>
                        <span class="inline-flex items-center px-1.5 py-0.5 rounded border text-[11px] mono font-semibold {qslChipClasses(cand.lotw_qsl_sent)}">
                          LoTW:{qslCodeLabel(cand.lotw_qsl_sent)}
                        </span>
                        <span class="inline-flex items-center px-1.5 py-0.5 rounded border text-[11px] mono font-semibold {qslChipClasses(cand.eqsl_qsl_sent)}">
                          eQSL:{qslCodeLabel(cand.eqsl_qsl_sent)}
                        </span>
                      </div>
                    </td>
                    <td>
                      <div class="flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          class="btn btn-sm"
                          disabled={Boolean(matchingQsoId)}
                          onclick={() => matchCandidate(cand.id, false)}
                        >
                          {busy ? 'Matching...' : 'Match'}
                        </button>
                        {#if candidateTarget.qsl_route === 'B' || candidateTarget.qsl_route === 'D'}
                          <button
                            type="button"
                            class="btn btn-primary btn-sm"
                            disabled={Boolean(matchingQsoId)}
                            onclick={() => matchCandidate(cand.id, true)}
                          >
                            Match & Queue
                          </button>
                        {/if}
                      </div>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </div>

      <div class="card-footer">
        <button type="button" class="btn btn-sm" onclick={closeCandidateModal}>
          Close
        </button>
      </div>
    </div>
  {/if}
</dialog>

<!-- Electronic Upload Confirmation Modal -->
<dialog
  bind:this={uploadDialogEl}
  class="sb-dialog m-auto w-[min(520px,calc(100vw-2rem))]"
  aria-labelledby="oqrs-upload-title"
  onclick={handleUploadBackdropClick}
  oncancel={() => {
    uploadTarget = null;
    uploadError = '';
  }}
>
  {#if uploadTarget}
    {@const svcName = providerLabel(uploadProvider)}
    <form class="flex flex-col" onsubmit={handleConfirmElectronicUpload}>
      <div class="card-header">
        <div>
          <h2 id="oqrs-upload-title" class="card-title">
            Upload to {svcName}
          </h2>
          <p class="card-subtitle mono text-xs">
            {uploadTarget.requester_callsign} {uploadTarget.qso_date} {uploadTarget.qso_time} UTC {uploadTarget.band} {uploadTarget.mode}
          </p>
        </div>
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          aria-label="Close upload dialog"
          onclick={closeUploadModal}
        >
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
            <path
              fill="currentColor"
              d="M3.72 3.72a.75.75 0 0 1 1.06 0L8 6.94l3.22-3.22a.75.75 0 1 1 1.06 1.06L9.06 8l3.22 3.22a.75.75 0 1 1-1.06 1.06L8 9.06l-3.22 3.22a.75.75 0 0 1-1.06-1.06L6.94 8 3.72 4.78a.75.75 0 0 1 0-1.06Z"
            />
          </svg>
        </button>
      </div>

      <div class="modal-body flex flex-col gap-4">
        {#if uploadError}
          <div class="alert alert-error" role="alert">
            <p>{uploadError}</p>
          </div>
        {/if}

        <p class="text-sm text-ink">
          This queues the matched QSO for background upload to {svcName} using this logbook's configured credentials.
        </p>

        <label class="flex items-start gap-2.5 text-sm cursor-pointer">
          <input type="checkbox" class="mt-0.5" bind:checked={markDoneOnConfirm} />
          <span class="flex flex-col gap-1">
            <span class="font-medium text-ink">
              Mark this OQRS request as done once the service confirms acceptance
            </span>
            <span class="text-xs text-muted">
              Electronic services can accept a file upload and still reject individual QSOs later. The request stays open until {svcName} confirms acceptance.
            </span>
          </span>
        </label>
      </div>

      <div class="card-footer">
        <button type="button" class="btn btn-sm" onclick={closeUploadModal} disabled={uploadSubmitting}>
          Cancel
        </button>
        <button type="submit" class="btn btn-primary btn-sm" disabled={uploadSubmitting}>
          {uploadSubmitting ? 'Queueing...' : `Queue ${svcName} upload`}
        </button>
      </div>
    </form>
  {/if}
</dialog>
