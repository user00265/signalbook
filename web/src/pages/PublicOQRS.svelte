<script>
  import StateBox from '../lib/components/StateBox.svelte';

  let {
    initialStation = '',
    onSignIn = null
  } = $props();

  const NIL_BANDS = [
    '160m',
    '80m',
    '60m',
    '40m',
    '30m',
    '20m',
    '17m',
    '15m',
    '12m',
    '10m',
    '6m',
    '4m',
    '2m',
    '1.25m',
    '70cm',
    '33cm',
    '23cm',
    '13cm',
    'SAT'
  ];

  const NIL_MODES = [
    'SSB',
    'CW',
    'FT8',
    'FT4',
    'FM',
    'AM',
    'RTTY',
    'PSK31',
    'PSK63',
    'JS8',
    'JT65',
    'JT9',
    'MSK144',
    'MFSK',
    'Q65',
    'SSTV',
    'ATV',
    'FSK441'
  ];

  // Instance OQRS status
  let statusState = $state('loading'); // 'loading' | 'ready' | 'disabled' | 'error'
  let statusError = $state('');
  let instanceName = $state('Signal Book');

  // Step 1: Lookup inputs & results
  let stationInput = $state('');
  let callInput = $state('');
  let lookupLoading = $state(false);
  let lookupError = $state('');
  let lookupResult = $state(null);

  // Active sub-flow: 'results' | 'request' | 'nil'
  let activeFlow = $state('results');
  let selectedLogbook = $state(null);

  // Step 3a: Request QSL form state
  let requestRows = $state([]);
  let qslRoute = $state('B');
  let mailingAddress = $state('');
  let requesterEmail = $state('');
  let requestNote = $state('');
  let requestWebsiteHp = $state('');
  let requestSubmitting = $state(false);
  let requestError = $state('');
  let requestSuccess = $state(null);

  // Re-request (409 already_sent) state
  let rerequestRequired = $state(false);
  let rerequestMessage = $state('');
  let rerequestSlots = $state([]);
  let rerequestReason = $state('');

  // Step 3b: Not in log (NIL) form state
  let nilRows = $state([createEmptyNilRow()]);
  let nilEmail = $state('');
  let nilNote = $state('');
  let nilWebsiteHp = $state('');
  let nilSubmitting = $state(false);
  let nilError = $state('');
  let nilSuccess = $state(null);

  let lastInitialStation = '';
  $effect(() => {
    const next = initialStation ? String(initialStation).trim().toUpperCase() : '';
    if (next !== lastInitialStation) {
      lastInitialStation = next;
      if (next) {
        stationInput = next;
      }
    }
  });

  $effect(() => {
    loadStatus();
  });

  function createEmptyNilRow() {
    return {
      date: '',
      time: '',
      band: '20m',
      mode: 'SSB'
    };
  }

  function formatUtcTimeInput(raw) {
    const digits = String(raw || '').replace(/\D/g, '');
    if (digits.length === 4) {
      return `${digits.slice(0, 2)}:${digits.slice(2, 4)}`;
    }
    return String(raw || '').trim();
  }

  function enabledRoutesFor(lb) {
    if (!lb) return [];
    const routes = [];
    if (lb.allow_bureau) {
      routes.push({
        value: 'B',
        label: 'Bureau (B)',
        hint: 'Sent through your local QSL bureau.'
      });
    }
    if (lb.allow_direct) {
      routes.push({
        value: 'D',
        label: 'Direct (D)',
        hint: 'Mailed directly to the postal address you provide.'
      });
    }
    if (lb.allow_electronic) {
      routes.push({
        value: 'E',
        label: 'Electronic (LoTW / eQSL)',
        hint: 'Electronic confirmation only; no paper card mailed.'
      });
    }
    return routes;
  }

  function slotCount(lb, band, mode) {
    if (!lb || !Array.isArray(lb.slots)) return 0;
    const match = lb.slots.find((s) => s.band === band && s.mode === mode);
    return match ? match.count : 0;
  }

  async function publicFetchJSON(path, options = {}) {
    const headers = {
      Accept: 'application/json',
      ...(options.body ? { 'Content-Type': 'application/json' } : {}),
      ...(options.headers || {})
    };
    const response = await fetch(path, {
      ...options,
      headers
    });
    const contentType = response.headers.get('content-type') || '';
    let payload = null;
    if (contentType.includes('application/json')) {
      try {
        payload = await response.json();
      } catch {
        payload = null;
      }
    }
    return { response, payload };
  }

  async function loadStatus() {
    statusState = 'loading';
    statusError = '';
    try {
      const { response, payload } = await publicFetchJSON('/api/public/oqrs/status');
      if (!response.ok) {
        statusState = 'error';
        statusError = payload?.error || `Server returned ${response.status}.`;
        return;
      }
      if (payload?.instance_name) {
        instanceName = payload.instance_name;
      }
      statusState = payload?.enabled === false ? 'disabled' : 'ready';
    } catch {
      statusState = 'error';
      statusError = 'Could not reach the server to check OQRS availability.';
    }
  }

  async function handleLookup(event) {
    event.preventDefault();
    lookupError = '';

    const station = stationInput.trim().toUpperCase();
    const call = callInput.trim().toUpperCase();
    stationInput = station;
    callInput = call;

    if (!station) {
      lookupError = 'Enter the station callsign you worked.';
      return;
    }
    if (!call) {
      lookupError = 'Enter your callsign.';
      return;
    }

    lookupLoading = true;
    activeFlow = 'results';
    selectedLogbook = null;
    requestSuccess = null;
    nilSuccess = null;

    try {
      const params = new URLSearchParams({ station, call });
      const { response, payload } = await publicFetchJSON(`/api/public/oqrs/lookup?${params.toString()}`);
      if (!response.ok) {
        if (response.status === 404) {
          statusState = 'disabled';
          return;
        }
        lookupResult = null;
        lookupError = payload?.error || `Lookup failed (${response.status}). Try again.`;
        return;
      }
      lookupResult = payload;
    } catch {
      lookupResult = null;
      lookupError = 'Network error while searching the log. Check your connection and try again.';
    } finally {
      lookupLoading = false;
    }
  }

  function openRequestForm(lb) {
    selectedLogbook = lb;
    activeFlow = 'request';
    requestError = '';
    requestSuccess = null;
    rerequestRequired = false;
    rerequestMessage = '';
    rerequestSlots = [];
    rerequestReason = '';
    requestWebsiteHp = '';

    const routes = enabledRoutesFor(lb);
    qslRoute = routes.length > 0 ? routes[0].value : 'B';

    const rows = [];
    const slots = Array.isArray(lb.slots) ? lb.slots : [];
    for (const slot of slots) {
      const copies = Math.min(Math.max(Number(slot.count) || 1, 1), 10);
      for (let i = 0; i < copies; i += 1) {
        rows.push({
          band: slot.band,
          mode: slot.mode,
          slotCount: slot.count,
          slotIndex: i + 1,
          date: '',
          time: ''
        });
      }
    }
    requestRows = rows;
  }

  function openNilForm(lb) {
    selectedLogbook = lb;
    activeFlow = 'nil';
    nilError = '';
    nilSuccess = null;
    nilWebsiteHp = '';
    nilRows = [createEmptyNilRow()];
  }

  function backToResults() {
    activeFlow = 'results';
    selectedLogbook = null;
    requestError = '';
    nilError = '';
    rerequestRequired = false;
    rerequestMessage = '';
    rerequestSlots = [];
    rerequestReason = '';
  }

  function resetAll() {
    lookupResult = null;
    lookupError = '';
    activeFlow = 'results';
    selectedLogbook = null;
    requestSuccess = null;
    nilSuccess = null;
    callInput = '';
  }

  function addNilRow() {
    if (nilRows.length >= 50) return;
    nilRows = [...nilRows, createEmptyNilRow()];
  }

  function removeNilRow(index) {
    if (nilRows.length <= 1) return;
    nilRows = nilRows.filter((_, i) => i !== index);
  }

  async function handleRequestSubmit(event) {
    event.preventDefault();
    if (!selectedLogbook || !lookupResult) return;

    requestError = '';

    const filledQSOs = [];
    for (const row of requestRows) {
      const date = String(row.date || '').trim();
      const time = formatUtcTimeInput(row.time);
      row.time = time;
      if (!date && !time) continue;
      if (!date || !time) {
        requestError = `Enter both UTC date and UTC time for ${row.band} ${row.mode}, or leave both blank to skip that row.`;
        return;
      }
      filledQSOs.push({
        date,
        time,
        band: row.band,
        mode: row.mode
      });
    }

    if (filledQSOs.length === 0) {
      requestError = 'Enter the UTC date and time for at least one QSO to submit a QSL request.';
      return;
    }

    const email = requesterEmail.trim();
    if (!email) {
      requestError = 'Enter your email address so the station can follow up if needed.';
      return;
    }

    const addr = mailingAddress.trim();
    if (qslRoute === 'D' && !addr) {
      requestError = 'Enter your mailing address for a Direct QSL card.';
      return;
    }

    if (rerequestRequired && !rerequestReason.trim()) {
      requestError = 'Provide a reason for requesting another QSL card.';
      return;
    }

    requestSubmitting = true;
    try {
      const { response, payload } = await publicFetchJSON('/api/public/oqrs/requests', {
        method: 'POST',
        body: JSON.stringify({
          logbook_id: selectedLogbook.logbook_id,
          station_callsign: selectedLogbook.station_callsign || lookupResult.station,
          requester_callsign: lookupResult.call,
          qsl_route: qslRoute,
          requester_email: email,
          mailing_address: qslRoute === 'D' ? addr : '',
          note: requestNote.trim(),
          rerequest_reason: rerequestRequired ? rerequestReason.trim() : '',
          website: requestWebsiteHp,
          qsos: filledQSOs
        })
      });

      if (response.status === 409 && payload?.code === 'already_sent') {
        rerequestRequired = true;
        rerequestMessage =
          payload.error ||
          'A QSL card was already sent for the matched QSO. Provide a reason below to submit a re-request.';
        rerequestSlots = Array.isArray(payload.slots) ? payload.slots : [];
        return;
      }

      if (!response.ok) {
        requestError = payload?.error || `Could not submit request (${response.status}). Check your entries and try again.`;
        return;
      }

      requestSuccess = {
        created: Number(payload?.created) || 0,
        matched: Number(payload?.matched) || 0,
        skipped_duplicates: Number(payload?.skipped_duplicates) || 0,
        route: qslRoute
      };
      rerequestRequired = false;
      rerequestMessage = '';
      rerequestSlots = [];
      rerequestReason = '';
    } catch {
      requestError = 'Network error while submitting your request. Check your connection and try again.';
    } finally {
      requestSubmitting = false;
    }
  }

  async function handleNilSubmit(event) {
    event.preventDefault();
    if (!selectedLogbook || !lookupResult) return;

    nilError = '';

    const prepared = [];
    for (let i = 0; i < nilRows.length; i += 1) {
      const row = nilRows[i];
      const date = String(row.date || '').trim();
      const time = formatUtcTimeInput(row.time);
      row.time = time;
      const band = String(row.band || '').trim();
      const mode = String(row.mode || '').trim().toUpperCase();
      if (!date || !time || !band || !mode) {
        nilError = `Row ${i + 1}: enter UTC date, UTC time, band, and mode.`;
        return;
      }
      prepared.push({ date, time, band, mode });
    }

    const email = nilEmail.trim();
    if (!email) {
      nilError = 'Enter your email address so the station can reply.';
      return;
    }

    nilSubmitting = true;
    try {
      const { response, payload } = await publicFetchJSON('/api/public/oqrs/nil', {
        method: 'POST',
        body: JSON.stringify({
          logbook_id: selectedLogbook.logbook_id,
          station_callsign: selectedLogbook.station_callsign || lookupResult.station,
          requester_callsign: lookupResult.call,
          requester_email: email,
          note: nilNote.trim(),
          website: nilWebsiteHp,
          qsos: prepared
        })
      });

      if (!response.ok) {
        nilError = payload?.error || `Could not submit report (${response.status}). Check your entries and try again.`;
        return;
      }

      nilSuccess = {
        created: Number(payload?.created) || prepared.length
      };
    } catch {
      nilError = 'Network error while submitting your Not-in-Log report. Check your connection and try again.';
    } finally {
      nilSubmitting = false;
    }
  }
</script>

<div class="min-h-screen flex flex-col bg-canvas text-ink">
  <header class="sticky top-0 z-40 bg-surface border-b border-border shadow-[var(--shadow-sm)]">
    <div class="max-w-[920px] mx-auto px-4 sm:px-6 h-14 flex items-center justify-between gap-3">
      <div class="inline-flex items-center gap-2.5 min-w-0">
        <img src="/favicon.svg" alt="" class="w-7 h-7 rounded-md shrink-0" aria-hidden="true" />
        <span class="font-bold text-base text-ink truncate">{instanceName}</span>
        <span
          class="inline-flex items-center px-2 py-0.5 rounded-md border border-border bg-subtle text-xs font-semibold mono text-ink shrink-0"
        >
          OQRS
        </span>
      </div>

      {#if onSignIn}
        <button type="button" class="btn btn-sm" onclick={onSignIn}>
          Sign in
        </button>
      {:else}
        <a href="/" class="btn btn-sm no-underline">Sign in</a>
      {/if}
    </div>
  </header>

  <main id="main-content" class="flex-1 max-w-[920px] mx-auto w-full px-4 sm:px-6 py-8 flex flex-col gap-6">
    {#if statusState === 'loading'}
      <StateBox
        state="loading"
        title="Checking OQRS availability"
        message="Confirming whether public QSL requests are enabled on this instance."
      />
    {:else if statusState === 'error'}
      <StateBox
        state="error"
        title="Could not load OQRS"
        message={statusError}
        retryLabel="Try again"
        onRetry={loadStatus}
      />
    {:else if statusState === 'disabled'}
      <StateBox
        state="empty"
        title="OQRS is disabled"
        message="Public QSL requests are currently turned off on this instance. Contact the station operator directly if you need a QSL card."
      />
    {:else}
      <!-- Page heading & Step 1: Callsign lookup -->
      <section class="flex flex-col gap-2" aria-labelledby="oqrs-heading">
        <h1 id="oqrs-heading" class="text-2xl font-semibold tracking-tight text-ink">
          Online QSL Request
        </h1>
        <p class="text-sm text-muted max-w-[64ch]">
          Search a station log by callsign to check your worked bands and modes, then request a
          Bureau, Direct, or electronic QSL or report a missing QSO.
        </p>
      </section>

      <section class="card" aria-label="Callsign lookup">
        <form class="card-body flex flex-col gap-4" onsubmit={handleLookup} novalidate>
          <div class="grid grid-cols-1 sm:grid-cols-[1fr_1fr_auto] gap-3 items-end">
            <div class="field">
              <label for="oqrs-station">Station worked</label>
              <input
                id="oqrs-station"
                name="station"
                type="text"
                class="input mono uppercase"
                placeholder="W0NE"
                maxlength="32"
                autocomplete="off"
                spellcheck="false"
                bind:value={stationInput}
                required
              />
            </div>

            <div class="field">
              <label for="oqrs-call">Your callsign</label>
              <input
                id="oqrs-call"
                name="call"
                type="text"
                class="input mono uppercase"
                placeholder="K1ABC"
                maxlength="32"
                autocomplete="off"
                spellcheck="false"
                bind:value={callInput}
                required
              />
            </div>

            <button
              type="submit"
              class="btn btn-primary sm:self-end"
              disabled={lookupLoading}
            >
              {lookupLoading ? 'Searching...' : 'Search log'}
            </button>
          </div>

          {#if lookupError}
            <div class="alert alert-error" role="alert">
              <p>{lookupError}</p>
            </div>
          {/if}
        </form>
      </section>

      <!-- Step 2: Results & Band x Mode Matrix -->
      {#if lookupLoading}
        <StateBox
          state="loading"
          title="Searching logbook"
          message={`Checking QSOs between ${stationInput} and ${callInput}.`}
        />
      {:else if lookupResult && activeFlow === 'results'}
        {#if !lookupResult.station_found}
          <section class="card" aria-live="polite">
            <div class="card-body flex flex-col gap-2">
              <h2 class="text-base font-semibold text-ink">
                No OQRS logbook found for <span class="mono">{lookupResult.station}</span>
              </h2>
              <p class="text-sm text-muted">
                Either this station is not hosted on this instance or OQRS is not enabled for its
                logbook. Double-check the callsign and try again.
              </p>
            </div>
          </section>
        {:else}
          <section class="flex flex-col gap-4" aria-label="Logbook search results" aria-live="polite">
            {#each lookupResult.logbooks as lb (lb.logbook_id)}
              {@const routes = enabledRoutesFor(lb)}
              <article class="card">
                <div class="card-header">
                  <div class="flex flex-col gap-0.5 min-w-0">
                    <div class="flex flex-wrap items-center gap-2">
                      <h2 class="card-title truncate">{lb.name}</h2>
                      <span
                        class="inline-flex items-center px-2 py-0.5 rounded-md border border-border bg-subtle text-xs font-semibold mono text-ink"
                      >
                        {lb.station_callsign}
                      </span>
                    </div>
                    <p class="card-subtitle">
                      Lookup for <span class="mono font-semibold text-ink">{lookupResult.call}</span>
                    </p>
                  </div>

                  <span
                    class="inline-flex items-center px-2.5 py-1 rounded-md text-xs font-semibold mono {lb.total_qsos > 0
                      ? 'bg-confirmed-bg text-confirmed'
                      : 'bg-subtle text-muted'}"
                  >
                    {lb.total_qsos} {lb.total_qsos === 1 ? 'QSO' : 'QSOs'}
                  </span>
                </div>

                <div class="card-body flex flex-col gap-4">
                  {#if lb.oqrs_note}
                    <div class="alert alert-info">
                      <p class="whitespace-pre-line">{lb.oqrs_note}</p>
                    </div>
                  {/if}

                  {#if lb.total_qsos > 0 && lb.bands?.length > 0 && lb.modes?.length > 0}
                    <div class="table-wrap">
                      <table class="table">
                        <thead>
                          <tr>
                            <th scope="col">Band</th>
                            {#each lb.modes as mode}
                              <th scope="col" class="text-center mono">{mode}</th>
                            {/each}
                          </tr>
                        </thead>
                        <tbody>
                          {#each lb.bands as band}
                            <tr>
                              <th scope="row" class="mono font-semibold text-ink bg-subtle/40">
                                {band}
                              </th>
                              {#each lb.modes as mode}
                                {@const count = slotCount(lb, band, mode)}
                                <td class="text-center mono">
                                  {#if count > 0}
                                    <span
                                      class="inline-flex items-center justify-center px-2 py-0.5 rounded-md bg-confirmed-bg text-confirmed font-semibold text-xs"
                                      aria-label={`${count} ${count === 1 ? 'QSO' : 'QSOs'} on ${band} ${mode}`}
                                    >
                                      {count > 1 ? `✓ ×${count}` : '✓'}
                                    </span>
                                  {:else}
                                    <span class="text-muted" aria-label="No QSO">—</span>
                                  {/if}
                                </td>
                              {/each}
                            </tr>
                          {/each}
                        </tbody>
                      </table>
                    </div>
                  {:else}
                    <p class="text-sm text-muted">
                      No contacts were found for <span class="mono font-semibold text-ink">{lookupResult.call}</span>
                      in this logbook. If you believe you worked <span class="mono">{lb.station_callsign}</span>,
                      submit a Not in log inquiry below.
                    </p>
                  {/if}
                </div>

                <div class="card-footer justify-between">
                  <div class="text-xs text-muted">
                    {#if lb.total_qsos > 0 && routes.length === 0}
                      No QSL delivery methods are enabled for this logbook.
                    {:else if lb.total_qsos > 0}
                      Exact QSO dates and times are verified when you submit a request.
                    {/if}
                  </div>

                  <div class="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      class="btn"
                      onclick={() => openNilForm(lb)}
                    >
                      Not in log?
                    </button>

                    {#if lb.total_qsos > 0 && routes.length > 0}
                      <button
                        type="button"
                        class="btn btn-primary"
                        onclick={() => openRequestForm(lb)}
                      >
                        Request QSL
                      </button>
                    {/if}
                  </div>
                </div>
              </article>
            {/each}
          </section>
        {/if}
      {/if}

      <!-- Step 3a: Request QSL form -->
      {#if lookupResult && activeFlow === 'request' && selectedLogbook}
        {@const routes = enabledRoutesFor(selectedLogbook)}
        <section class="card" aria-labelledby="oqrs-request-heading">
          <div class="card-header">
            <div class="flex flex-col gap-0.5">
              <h2 id="oqrs-request-heading" class="card-title">
                Request QSL from {selectedLogbook.name}
              </h2>
              <p class="card-subtitle">
                Station <span class="mono font-semibold text-ink">{selectedLogbook.station_callsign}</span>
                for <span class="mono font-semibold text-ink">{lookupResult.call}</span>
              </p>
            </div>
            <button type="button" class="btn btn-sm" onclick={backToResults}>
              Back to results
            </button>
          </div>

          {#if requestSuccess}
            <div class="card-body flex flex-col gap-4">
              <div class="alert alert-info" role="status">
                <div class="flex flex-col gap-1">
                  <p class="font-semibold text-ink">QSL request submitted</p>
                  <p>
                    Created <span class="mono font-semibold">{requestSuccess.created}</span>
                    {requestSuccess.created === 1 ? 'request' : 'requests'},
                    matched <span class="mono font-semibold">{requestSuccess.matched}</span>
                    in the log{#if requestSuccess.skipped_duplicates > 0},
                    skipped <span class="mono font-semibold">{requestSuccess.skipped_duplicates}</span>
                    {requestSuccess.skipped_duplicates === 1 ? 'duplicate' : 'duplicates'}{/if}.
                  </p>
                </div>
              </div>

              <div class="flex flex-wrap items-center gap-2">
                <button type="button" class="btn" onclick={backToResults}>
                  Back to results
                </button>
                <button type="button" class="btn btn-primary" onclick={resetAll}>
                  Search another callsign
                </button>
              </div>
            </div>
          {:else}
            <form class="card-body flex flex-col gap-5" onsubmit={handleRequestSubmit} novalidate>
              {#if selectedLogbook.oqrs_note}
                <div class="alert alert-info">
                  <p class="whitespace-pre-line">{selectedLogbook.oqrs_note}</p>
                </div>
              {/if}

              <div class="flex flex-col gap-2">
                <div>
                  <h3 class="text-sm font-semibold text-ink">QSO dates and times (UTC)</h3>
                  <p class="field-hint">
                    Enter the UTC date and time for each QSO you want to request. Leave any row
                    blank to skip it. Four-digit times like 1430 format to 14:30 automatically.
                  </p>
                </div>

                <div class="table-wrap">
                  <table class="table">
                    <thead>
                      <tr>
                        <th scope="col">Band</th>
                        <th scope="col">Mode</th>
                        <th scope="col">UTC Date</th>
                        <th scope="col">UTC Time</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each requestRows as row, idx}
                        <tr>
                          <td class="mono font-semibold whitespace-nowrap">{row.band}</td>
                          <td class="mono whitespace-nowrap">
                            {row.mode}
                            {#if row.slotCount > 1}
                              <span class="text-xs text-muted ml-1">({row.slotIndex}/{row.slotCount})</span>
                            {/if}
                          </td>
                          <td>
                            <input
                              id={`oqrs-req-date-${idx}`}
                              type="date"
                              class="input mono"
                              aria-label={`UTC date for ${row.band} ${row.mode}`}
                              bind:value={row.date}
                            />
                          </td>
                          <td>
                            <input
                              id={`oqrs-req-time-${idx}`}
                              type="text"
                              class="input mono"
                              placeholder="HH:MM"
                              maxlength="5"
                              inputmode="numeric"
                              aria-label={`UTC time for ${row.band} ${row.mode}`}
                              bind:value={row.time}
                              onblur={() => {
                                row.time = formatUtcTimeInput(row.time);
                              }}
                            />
                          </td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>
              </div>

              <fieldset class="border-0 m-0 p-0 flex flex-col gap-2">
                <legend class="label mb-1">Delivery method</legend>
                <div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                  {#each routes as opt}
                    <label
                      class="flex items-start gap-2.5 p-3 rounded-md border cursor-pointer transition-colors {qslRoute === opt.value
                        ? 'border-accent bg-confirmed-bg/40'
                        : 'border-border bg-surface hover:bg-subtle'}"
                    >
                      <input
                        type="radio"
                        name="qsl_route"
                        value={opt.value}
                        bind:group={qslRoute}
                        class="mt-0.5 shrink-0"
                      />
                      <span class="flex flex-col gap-0.5">
                        <span class="text-sm font-medium text-ink">{opt.label}</span>
                        <span class="text-xs text-muted">{opt.hint}</span>
                      </span>
                    </label>
                  {/each}
                </div>
              </fieldset>

              {#if qslRoute === 'D'}
                <div class="field">
                  <label for="oqrs-mailing-address">Mailing address</label>
                  <textarea
                    id="oqrs-mailing-address"
                    name="mailing_address"
                    class="textarea"
                    rows="3"
                    placeholder="Full name, street address, city, postal code, and country"
                    bind:value={mailingAddress}
                    required
                  ></textarea>
                  <span class="field-hint">
                    Encrypted at rest and used only to address your Direct QSL card.
                  </span>
                </div>
              {/if}

              <div class="form-row">
                <div class="field">
                  <label for="oqrs-email">Your email</label>
                  <input
                    id="oqrs-email"
                    name="requester_email"
                    type="email"
                    class="input"
                    autocomplete="email"
                    placeholder="operator@example.com"
                    bind:value={requesterEmail}
                    required
                  />
                </div>
              </div>

              <div class="field">
                <label for="oqrs-note">Message or note (optional)</label>
                <textarea
                  id="oqrs-note"
                  name="note"
                  class="textarea"
                  rows="2"
                  placeholder="Optional note for the QSL manager"
                  bind:value={requestNote}
                ></textarea>
              </div>

              <!-- Hidden honeypot field -->
              <div class="oqrs-hp" aria-hidden="true">
                <label for="oqrs-req-website">Website</label>
                <input
                  id="oqrs-req-website"
                  name="website"
                  type="text"
                  tabindex="-1"
                  autocomplete="off"
                  bind:value={requestWebsiteHp}
                />
              </div>

              {#if rerequestRequired}
                <div class="alert alert-warning flex-col gap-2" role="alert">
                  <p class="font-semibold text-ink">QSL card already sent</p>
                  <p>{rerequestMessage}</p>
                  {#if rerequestSlots.length > 0}
                    <ul class="m-0 pl-5 text-xs mono flex flex-col gap-0.5">
                      {#each rerequestSlots as slot}
                        <li>{slot.date} {slot.time} UTC — {slot.band} {slot.mode}</li>
                      {/each}
                    </ul>
                  {/if}
                </div>

                <div class="field">
                  <label for="oqrs-rerequest-reason">Reason for re-request</label>
                  <textarea
                    id="oqrs-rerequest-reason"
                    name="rerequest_reason"
                    class="textarea"
                    rows="2"
                    placeholder="For example: lost in mail, damaged card, or switching from Bureau to Direct"
                    bind:value={rerequestReason}
                    required
                  ></textarea>
                </div>
              {/if}

              {#if requestError}
                <div class="alert alert-error" role="alert">
                  <p>{requestError}</p>
                </div>
              {/if}

              <div class="flex flex-wrap items-center justify-end gap-2 pt-2 border-t border-border-muted">
                <button type="button" class="btn" onclick={backToResults}>
                  Cancel
                </button>
                <button type="submit" class="btn btn-primary" disabled={requestSubmitting}>
                  {#if requestSubmitting}
                    Submitting...
                  {:else if rerequestRequired}
                    Submit re-request
                  {:else}
                    Submit QSL request
                  {/if}
                </button>
              </div>
            </form>
          {/if}
        </section>
      {/if}

      <!-- Step 3b: Not in log (NIL) form -->
      {#if lookupResult && activeFlow === 'nil' && selectedLogbook}
        <section class="card" aria-labelledby="oqrs-nil-heading">
          <div class="card-header">
            <div class="flex flex-col gap-0.5">
              <h2 id="oqrs-nil-heading" class="card-title">
                Not in log inquiry for {selectedLogbook.name}
              </h2>
              <p class="card-subtitle">
                Station <span class="mono font-semibold text-ink">{selectedLogbook.station_callsign}</span>
                for <span class="mono font-semibold text-ink">{lookupResult.call}</span>
              </p>
            </div>
            <button type="button" class="btn btn-sm" onclick={backToResults}>
              Back to results
            </button>
          </div>

          {#if nilSuccess}
            <div class="card-body flex flex-col gap-4">
              <div class="alert alert-info" role="status">
                <div class="flex flex-col gap-1">
                  <p class="font-semibold text-ink">Not in log inquiry submitted</p>
                  <p>
                    Recorded <span class="mono font-semibold">{nilSuccess.created}</span>
                    {nilSuccess.created === 1 ? 'QSO' : 'QSOs'} for the station operator to review.
                  </p>
                </div>
              </div>

              <div class="flex flex-wrap items-center gap-2">
                <button type="button" class="btn" onclick={backToResults}>
                  Back to results
                </button>
                <button type="button" class="btn btn-primary" onclick={resetAll}>
                  Search another callsign
                </button>
              </div>
            </div>
          {:else}
            <form class="card-body flex flex-col gap-5" onsubmit={handleNilSubmit} novalidate>
              <div class="flex flex-col gap-2">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 class="text-sm font-semibold text-ink">Missing QSO details (UTC)</h3>
                    <p class="field-hint">
                      Enter the UTC date, time, band, and mode of each missing contact so the
                      operator can check for a busted callsign or log gap.
                    </p>
                  </div>
                  <button
                    type="button"
                    class="btn btn-sm"
                    onclick={addNilRow}
                    disabled={nilRows.length >= 50}
                  >
                    Add row
                  </button>
                </div>

                <div class="table-wrap">
                  <table class="table">
                    <thead>
                      <tr>
                        <th scope="col">UTC Date</th>
                        <th scope="col">UTC Time</th>
                        <th scope="col">Band</th>
                        <th scope="col">Mode</th>
                        <th scope="col" class="w-20"><span class="sr-only">Actions</span></th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each nilRows as row, idx}
                        <tr>
                          <td>
                            <input
                              type="date"
                              class="input mono"
                              aria-label={`UTC date for row ${idx + 1}`}
                              bind:value={row.date}
                              required
                            />
                          </td>
                          <td>
                            <input
                              type="text"
                              class="input mono"
                              placeholder="HH:MM"
                              maxlength="5"
                              inputmode="numeric"
                              aria-label={`UTC time for row ${idx + 1}`}
                              bind:value={row.time}
                              onblur={() => {
                                row.time = formatUtcTimeInput(row.time);
                              }}
                              required
                            />
                          </td>
                          <td>
                            <select
                              class="select mono"
                              aria-label={`Band for row ${idx + 1}`}
                              bind:value={row.band}
                            >
                              {#each NIL_BANDS as band}
                                <option value={band}>{band}</option>
                              {/each}
                            </select>
                          </td>
                          <td>
                            <select
                              class="select mono"
                              aria-label={`Mode for row ${idx + 1}`}
                              bind:value={row.mode}
                            >
                              {#each NIL_MODES as mode}
                                <option value={mode}>{mode}</option>
                              {/each}
                            </select>
                          </td>
                          <td class="text-right">
                            <button
                              type="button"
                              class="btn btn-sm btn-ghost"
                              onclick={() => removeNilRow(idx)}
                              disabled={nilRows.length <= 1}
                            >
                              Remove
                            </button>
                          </td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>
              </div>

              <div class="form-row">
                <div class="field">
                  <label for="oqrs-nil-email">Your email</label>
                  <input
                    id="oqrs-nil-email"
                    name="requester_email"
                    type="email"
                    class="input"
                    autocomplete="email"
                    placeholder="operator@example.com"
                    bind:value={nilEmail}
                    required
                  />
                </div>
              </div>

              <div class="field">
                <label for="oqrs-nil-note">Message or note (optional)</label>
                <textarea
                  id="oqrs-nil-note"
                  name="note"
                  class="textarea"
                  rows="2"
                  placeholder="Optional details such as signal report, frequency, or possible callsign typo"
                  bind:value={nilNote}
                ></textarea>
              </div>

              <!-- Hidden honeypot field -->
              <div class="oqrs-hp" aria-hidden="true">
                <label for="oqrs-nil-website">Website</label>
                <input
                  id="oqrs-nil-website"
                  name="website"
                  type="text"
                  tabindex="-1"
                  autocomplete="off"
                  bind:value={nilWebsiteHp}
                />
              </div>

              {#if nilError}
                <div class="alert alert-error" role="alert">
                  <p>{nilError}</p>
                </div>
              {/if}

              <div class="flex flex-wrap items-center justify-end gap-2 pt-2 border-t border-border-muted">
                <button type="button" class="btn" onclick={backToResults}>
                  Cancel
                </button>
                <button type="submit" class="btn btn-primary" disabled={nilSubmitting}>
                  {nilSubmitting ? 'Submitting...' : 'Submit Not in log inquiry'}
                </button>
              </div>
            </form>
          {/if}
        </section>
      {/if}
    {/if}
  </main>
</div>

<style>
  .oqrs-hp {
    position: absolute;
    left: -10000px;
    top: auto;
    width: 1px;
    height: 1px;
    overflow: hidden;
  }
</style>
