<script>
  import { Check, CircleCheck, Compass, LoaderCircle, SearchCheck, TriangleAlert, X } from '@lucide/svelte';
  import { api, ApiError } from '../lib/api.js';
  import { formatDateTime, formatNumber } from '../lib/format.js';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  let {
    logbooks = [],
    activeLogbook = null,
    locations = [],
    displayPrefs = { units: 'km', dateFormat: 'YYYY-MM-DD', timezone: 'UTC' },
    onNavigate = null
  } = $props();

  const DATA_TABS = [
    { id: 'adif', label: 'ADIF import' },
    { id: 'simplefle', label: 'SimpleFLE import' },
    { id: 'export', label: 'Export' },
    { id: 'zone-checker', label: 'Zone Checker' }
  ];

  function handleDataNav(id) {
    if (id === 'zone-checker') return;
    onNavigate?.('import-export', { importTab: id });
  }

  let zoneType = $state('cq'); // 'cq' | 'itu'
  let selectedLogbookId = $state('');
  let logbookFilterTouched = $state(false);
  let selectedLocationId = $state('');

  let checking = $state(false);
  let applying = $state(false);
  let applyingRowId = $state('');
  let errorMessage = $state('');
  let statusNotice = $state('');
  let result = $state(null); // { ready, zone_type, checked, mismatches, message }
  let selectedIds = $state(new Set());

  $effect(() => {
    if (!logbookFilterTouched && activeLogbook?.id) {
      selectedLogbookId = String(activeLogbook.id);
    }
  });

  let availableLocations = $derived.by(() => {
    if (!selectedLogbookId) return [];
    const lb = logbooks.find((item) => String(item.id) === String(selectedLogbookId));
    if (lb && Array.isArray(lb.locations) && lb.locations.length > 0) {
      return lb.locations;
    }
    return locations.filter((loc) => String(loc.logbook_id) === String(selectedLogbookId));
  });

  $effect(() => {
    if (
      selectedLocationId &&
      !availableLocations.some((loc) => String(loc.id) === String(selectedLocationId))
    ) {
      selectedLocationId = '';
    }
  });

  let mismatches = $derived(Array.isArray(result?.mismatches) ? result.mismatches : []);
  let resultZoneType = $derived(result?.zone_type === 'itu' ? 'itu' : 'cq');
  let resultZoneLabel = $derived(resultZoneType === 'itu' ? 'ITU zone' : 'CQ zone');
  let resultZoneShort = $derived(resultZoneType === 'itu' ? 'ITU' : 'CQ');
  let selectedCount = $derived(selectedIds.size);
  let allSelected = $derived(mismatches.length > 0 && selectedCount === mismatches.length);
  let someSelected = $derived(selectedCount > 0 && selectedCount < mismatches.length);

  function handleLogbookChange(event) {
    logbookFilterTouched = true;
    selectedLogbookId = event.currentTarget.value;
    selectedLocationId = '';
  }

  function handleZoneTypeSelect(nextType) {
    if (nextType === zoneType) return;
    zoneType = nextType;
  }

  function toggleRowSelection(id) {
    const next = new Set(selectedIds);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    selectedIds = next;
  }

  function selectAllMismatches() {
    selectedIds = new Set(mismatches.map((row) => row.id));
  }

  function clearSelection() {
    selectedIds = new Set();
  }

  function toggleAllSelection() {
    if (allSelected) {
      clearSelection();
    } else {
      selectAllMismatches();
    }
  }

  function formatUtcTimestamp(iso) {
    return formatDateTime(iso, {
      dateFormat: displayPrefs?.dateFormat || 'YYYY-MM-DD',
      timezone: 'UTC'
    });
  }

  async function runCheck(event) {
    if (event) event.preventDefault();
    checking = true;
    errorMessage = '';
    statusNotice = '';
    selectedIds = new Set();

    const query = { zone_type: zoneType };
    if (selectedLogbookId) {
      query.logbook_id = selectedLogbookId;
    }
    if (selectedLogbookId && selectedLocationId) {
      query.station_location_id = selectedLocationId;
    }

    try {
      const data = await api.get('/tools/zone-checker', { query });
      result = {
        ready: data?.ready !== false,
        zone_type: data?.zone_type === 'itu' ? 'itu' : 'cq',
        checked: Number(data?.checked) || 0,
        mismatches: Array.isArray(data?.mismatches) ? data.mismatches : [],
        message: typeof data?.message === 'string' ? data.message : ''
      };
    } catch (err) {
      errorMessage =
        err instanceof ApiError
          ? err.message
          : 'Could not run the zone check. Try again in a moment.';
    } finally {
      checking = false;
    }
  }

  async function applyUpdates(rows) {
    if (!result || !Array.isArray(rows) || rows.length === 0) return;

    const singleId = rows.length === 1 ? rows[0].id : '';
    applying = true;
    applyingRowId = singleId;
    errorMessage = '';
    statusNotice = '';

    const payload = {
      zone_type: resultZoneType,
      updates: rows.map((row) => ({
        id: row.id,
        logbook_id: row.logbook_id,
        zone: row.expected_zone
      }))
    };

    try {
      const res = await api.post('/tools/zone-checker/apply', payload);
      const appliedIds = new Set(rows.map((row) => row.id));
      result = {
        ...result,
        mismatches: mismatches.filter((row) => !appliedIds.has(row.id))
      };

      const nextSelected = new Set(selectedIds);
      for (const id of appliedIds) {
        nextSelected.delete(id);
      }
      selectedIds = nextSelected;

      const updatedCount = Number(res?.updated ?? rows.length);
      statusNotice = `Updated ${formatNumber(updatedCount, displayPrefs?.units)} ${updatedCount === 1 ? 'contact' : 'contacts'}.`;
    } catch (err) {
      errorMessage =
        err instanceof ApiError
          ? err.message
          : 'Could not apply zone updates. Check your logbook permissions and try again.';
    } finally {
      applying = false;
      applyingRowId = '';
    }
  }

  function applySelected() {
    const rows = mismatches.filter((row) => selectedIds.has(row.id));
    applyUpdates(rows);
  }
</script>

<div class="flex flex-col gap-4">
  <TabBar
    tabs={DATA_TABS}
    active="zone-checker"
    ariaLabel="Data tools"
    compact={true}
    onSelect={handleDataNav}
  />

  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-baseline gap-2.5 min-w-0">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Zone Checker</h1>
      {#if result && result.ready && !checking}
        <span class="text-sm text-muted mono">
          {formatNumber(result.checked, displayPrefs?.units)} checked,
          {formatNumber(mismatches.length, displayPrefs?.units)} {mismatches.length === 1 ? 'mismatch' : 'mismatches'}
        </span>
      {/if}
    </div>
  </div>

  <section class="card" aria-labelledby="zone-checker-controls-heading">
    <div class="card-header">
      <div>
        <h2 id="zone-checker-controls-heading" class="card-title">Verification scope</h2>
        <p class="card-subtitle">
          Compare stored CQ or ITU zones against synced GeoJSON boundaries using 6+ character Maidenhead gridsquares.
        </p>
      </div>
    </div>

    <div class="card-body">
      <form class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-[auto_1fr_1fr_auto] gap-4 items-end" onsubmit={runCheck}>
        <div class="field">
          <span id="zone-type-label" class="label">Zone type</span>
          <div
            class="inline-flex rounded-md border border-border bg-subtle p-0.5 gap-0.5 h-9"
            role="group"
            aria-labelledby="zone-type-label"
          >
            <button
              type="button"
              class="px-3 rounded-[4px] text-sm font-medium transition-colors cursor-pointer border-0 whitespace-nowrap {zoneType === 'cq'
                ? 'bg-surface text-ink shadow-[var(--shadow-sm)] font-semibold'
                : 'bg-transparent text-muted hover:text-ink'}"
              aria-pressed={zoneType === 'cq'}
              onclick={() => handleZoneTypeSelect('cq')}
              disabled={checking}
            >
              CQ Zone
            </button>
            <button
              type="button"
              class="px-3 rounded-[4px] text-sm font-medium transition-colors cursor-pointer border-0 whitespace-nowrap {zoneType === 'itu'
                ? 'bg-surface text-ink shadow-[var(--shadow-sm)] font-semibold'
                : 'bg-transparent text-muted hover:text-ink'}"
              aria-pressed={zoneType === 'itu'}
              onclick={() => handleZoneTypeSelect('itu')}
              disabled={checking}
            >
              ITU Zone
            </button>
          </div>
        </div>

        <div class="field">
          <label for="zone-checker-logbook">Logbook</label>
          <select
            id="zone-checker-logbook"
            class="select"
            value={selectedLogbookId}
            onchange={handleLogbookChange}
            disabled={checking}
          >
            <option value="">All logbooks</option>
            {#each logbooks as lb (lb.id)}
              <option value={String(lb.id)}>
                {lb.callsign} — {lb.name}
              </option>
            {/each}
          </select>
        </div>

        <div class="field">
          <label for="zone-checker-location">Station location</label>
          <select
            id="zone-checker-location"
            class="select"
            bind:value={selectedLocationId}
            disabled={checking || !selectedLogbookId || availableLocations.length === 0}
          >
            <option value="">All locations</option>
            {#each availableLocations as loc (loc.id)}
              <option value={String(loc.id)}>
                {loc.station_callsign} — {loc.name}{loc.gridsquare ? ` (${loc.gridsquare})` : ''}
              </option>
            {/each}
          </select>
        </div>

        <div>
          <button
            type="submit"
            class="btn btn-primary w-full xl:w-auto"
            disabled={checking || applying}
          >
            {#if checking}
              <LoaderCircle class="w-4 h-4 animate-spin" aria-hidden="true" />
              <span>Checking...</span>
            {:else}
              <SearchCheck class="w-4 h-4" aria-hidden="true" />
              <span>Check zones</span>
            {/if}
          </button>
        </div>
      </form>
    </div>
  </section>

  {#if errorMessage}
    <div class="alert alert-error items-center justify-between" role="alert">
      <div class="flex items-start gap-2.5 min-w-0">
        <TriangleAlert class="w-4 h-4 text-alert shrink-0 mt-0.5" aria-hidden="true" />
        <p>{errorMessage}</p>
      </div>
      <button
        type="button"
        class="btn btn-ghost btn-icon-sm shrink-0"
        aria-label="Dismiss error"
        onclick={() => {
          errorMessage = '';
        }}
      >
        <X class="w-4 h-4" aria-hidden="true" />
      </button>
    </div>
  {/if}

  {#if statusNotice}
    <div class="alert alert-info items-center justify-between" role="status" aria-live="polite">
      <div class="flex items-start gap-2.5 min-w-0">
        <CircleCheck class="w-4 h-4 text-confirmed shrink-0 mt-0.5" aria-hidden="true" />
        <p>{statusNotice}</p>
      </div>
      <button
        type="button"
        class="btn btn-ghost btn-icon-sm shrink-0"
        aria-label="Dismiss notice"
        onclick={() => {
          statusNotice = '';
        }}
      >
        <X class="w-4 h-4" aria-hidden="true" />
      </button>
    </div>
  {/if}

  {#if checking}
    <StateBox
      state="loading"
      title="Checking QSOs..."
      message="Comparing 6+ character Maidenhead gridsquares against synced CQ/ITU GeoJSON boundaries."
    />
  {:else if result === null}
    <section class="card" aria-label="Zone Checker overview">
      <div class="card-body flex flex-col items-center text-center gap-3 py-10">
        <div
          class="w-10 h-10 rounded-lg border border-border bg-subtle inline-flex items-center justify-center text-muted"
          aria-hidden="true"
        >
          <Compass class="w-5 h-5" />
        </div>
        <div class="flex flex-col gap-1 max-w-[54ch]">
          <h2 class="text-base font-semibold text-ink">Verify CQ and ITU zones</h2>
          <p class="text-sm text-muted">
            Zone Checker inspects contacts with 6+ character Maidenhead gridsquares against synced CQ and ITU GeoJSON boundaries, then lets you review and apply corrections individually or in bulk.
          </p>
        </div>
      </div>
    </section>
  {:else if result.ready === false}
    <section class="card border-worked" aria-label="Zone boundary data unavailable">
      <div class="card-body">
        <div class="alert alert-warning" role="status">
          <TriangleAlert class="w-5 h-5 text-worked shrink-0 mt-0.5" aria-hidden="true" />
          <div class="flex flex-col gap-1">
            <p class="font-semibold text-ink">Zone boundary data not synced yet</p>
            <p class="text-sm text-ink">
              {result.message ||
                'CQ/ITU zone GeoJSON data is not synced yet. Wait for the scheduled sync or run it from Admin → System tasks.'}
            </p>
          </div>
        </div>
      </div>
    </section>
  {:else if mismatches.length === 0}
    <section class="card" aria-label="All zones match">
      <div class="card-body flex flex-col items-center text-center gap-3 py-10">
        <div
          class="w-10 h-10 rounded-full border border-confirmed/30 bg-confirmed-bg inline-flex items-center justify-center text-confirmed"
          aria-hidden="true"
        >
          <CircleCheck class="w-5 h-5" />
        </div>
        <div class="flex flex-col gap-1 max-w-[54ch]">
          <h2 class="text-base font-semibold text-ink">All {resultZoneLabel}s match</h2>
          <p class="text-sm text-muted">
            Checked {formatNumber(result.checked, displayPrefs?.units)} {result.checked === 1 ? 'contact' : 'contacts'} with 6+ character grids — all {resultZoneLabel}s match.
          </p>
        </div>
      </div>
    </section>
  {:else}
    <section class="card overflow-hidden" aria-labelledby="mismatches-heading">
      <div class="card-header">
        <div>
          <h2 id="mismatches-heading" class="card-title">
            Checked {formatNumber(result.checked, displayPrefs?.units)} {result.checked === 1 ? 'contact' : 'contacts'} · {formatNumber(mismatches.length, displayPrefs?.units)} {mismatches.length === 1 ? 'mismatch' : 'mismatches'} found
          </h2>
          <p class="card-subtitle">
            Review each contact before applying the expected {resultZoneLabel} from its gridsquare.
          </p>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="btn btn-sm"
            onclick={allSelected ? clearSelection : selectAllMismatches}
            disabled={applying}
          >
            {allSelected ? 'Clear' : 'Select all'}
          </button>
          {#if selectedCount > 0 && !allSelected}
            <button
              type="button"
              class="btn btn-sm"
              onclick={clearSelection}
              disabled={applying}
            >
              Clear
            </button>
          {/if}
          <button
            type="button"
            class="btn btn-primary btn-sm"
            onclick={applySelected}
            disabled={selectedCount === 0 || applying}
          >
            {#if applying && !applyingRowId}
              <LoaderCircle class="w-3.5 h-3.5 animate-spin" aria-hidden="true" />
              <span>Applying...</span>
            {:else}
              <Check class="w-3.5 h-3.5" aria-hidden="true" />
              <span>Apply selected ({formatNumber(selectedCount, displayPrefs?.units)})</span>
            {/if}
          </button>
        </div>
      </div>

      <div class="table-wrap rounded-none border-0">
        <table class="data-table">
          <thead>
            <tr>
              <th class="w-10">
                <input
                  type="checkbox"
                  checked={allSelected}
                  indeterminate={someSelected}
                  onchange={toggleAllSelection}
                  disabled={applying}
                  aria-label="Select all mismatches"
                  class="cursor-pointer"
                />
              </th>
              <th>Date / Time (UTC)</th>
              <th>Callsign</th>
              <th>Band / Mode</th>
              <th>Grid</th>
              <th>Station / Logbook</th>
              <th>Stored {resultZoneShort}</th>
              <th>Expected {resultZoneShort}</th>
              <th class="text-right">Action</th>
            </tr>
          </thead>
          <tbody>
            {#each mismatches as row (row.id)}
              {@const isSelected = selectedIds.has(row.id)}
              {@const isRowApplying = applying && applyingRowId === row.id}
              <tr class={isSelected ? 'bg-subtle/70' : ''}>
                <td>
                  <input
                    type="checkbox"
                    checked={isSelected}
                    onchange={() => toggleRowSelection(row.id)}
                    disabled={applying}
                    aria-label={`Select ${row.call} on ${formatUtcTimestamp(row.qso_start)}`}
                    class="cursor-pointer"
                  />
                </td>
                <td class="mono whitespace-nowrap text-xs text-muted">
                  {formatUtcTimestamp(row.qso_start)}
                </td>
                <td>
                  <span class="callsign text-ink">{row.call}</span>
                </td>
                <td class="mono whitespace-nowrap">
                  <span>{row.band || '--'}</span>
                  {#if row.mode}
                    <span class="text-muted"> / {row.mode}</span>
                  {/if}
                </td>
                <td class="mono whitespace-nowrap">{row.grid}</td>
                <td>
                  <div class="flex flex-col leading-tight">
                    {#if row.station_name}
                      <span class="text-ink font-medium">{row.station_name}</span>
                    {/if}
                    <span class={row.station_name ? 'text-xs text-muted' : 'text-ink'}>
                      {row.logbook_name || '--'}
                    </span>
                  </div>
                </td>
                <td>
                  {#if row.current_zone > 0}
                    <StatusBadge
                      variant="alert"
                      label={String(row.current_zone)}
                      title={`Stored ${resultZoneLabel}: ${row.current_zone}`}
                    />
                  {:else}
                    <StatusBadge
                      variant="unworked"
                      label="Not set"
                      title={`No ${resultZoneLabel} stored`}
                    />
                  {/if}
                </td>
                <td>
                  <StatusBadge
                    variant="confirmed"
                    label={String(row.expected_zone)}
                    title={`Expected ${resultZoneLabel}: ${row.expected_zone}`}
                  />
                </td>
                <td class="text-right whitespace-nowrap">
                  <button
                    type="button"
                    class="btn btn-sm"
                    onclick={() => applyUpdates([row])}
                    disabled={applying}
                    aria-label={`Apply ${resultZoneLabel} ${row.expected_zone} to ${row.call}`}
                  >
                    {#if isRowApplying}
                      <LoaderCircle class="w-3.5 h-3.5 animate-spin" aria-hidden="true" />
                      <span>Applying...</span>
                    {:else}
                      <Check class="w-3.5 h-3.5" aria-hidden="true" />
                      <span>Apply</span>
                    {/if}
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>
  {/if}
</div>
