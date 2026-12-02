<script>
  import { api } from '../lib/api.js';
  import { formatDate, formatNumber } from '../lib/format.js';
  import FlagIcon from '../lib/components/FlagIcon.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    displayPrefs = { units: 'km', dateFormat: 'YYYY-MM-DD', timezone: 'UTC' }
  } = $props();

  let status = $state('loading'); // 'loading' | 'ready' | 'error'
  let errorMessage = $state('');
  let items = $state([]);
  let searchQuery = $state('');

  let filteredItems = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return items;
    return items.filter((dxp) => {
      const hay = [
        dxp.call,
        dxp.entity,
        dxp.title,
        dxp.description,
        dxp.modes,
        dxp.qsl_via
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  });

  $effect(() => {
    const controller = new AbortController();
    loadDXpeditions(controller.signal);
    return () => controller.abort();
  });

  async function loadDXpeditions(signal = undefined) {
    status = 'loading';
    errorMessage = '';
    try {
      const data = await api.get('/refdata/dxpeditions', { signal });
      items = Array.isArray(data?.items) ? data.items : [];
      status = 'ready';
    } catch (err) {
      if (err?.name === 'AbortError') return;
      errorMessage = err instanceof Error ? err.message : 'Unable to load active DXpeditions.';
      status = 'error';
    }
  }

  function dxpeditionBadge(dxp) {
    if (dxp.confirmed) return { variant: 'confirmed', label: 'Confirmed' };
    if (dxp.worked) return { variant: 'worked', label: 'Worked' };
    return { variant: 'unworked', label: 'Needed' };
  }
</script>

<div class="flex flex-col gap-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-baseline gap-2.5 min-w-0">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Active DXpeditions</h1>
      {#if status === 'ready'}
        <span class="text-sm text-muted mono">
          {formatNumber(filteredItems.length, displayPrefs?.units)}
          {filteredItems.length === 1 ? 'operation' : 'operations'}
        </span>
      {/if}
    </div>

    <div class="flex items-center gap-2">
      <label for="dxp-search" class="sr-only">Filter DXpeditions</label>
      <input
        id="dxp-search"
        type="search"
        class="input w-56"
        placeholder="Filter callsign, entity, notes..."
        bind:value={searchQuery}
      />
      <button type="button" class="btn btn-sm" onclick={() => loadDXpeditions()}>
        Refresh
      </button>
    </div>
  </div>

  {#if status === 'loading'}
    <StateBox
      state="loading"
      title="Loading active DXpeditions"
      message="Fetching cached NG3K ADXO announcements."
    />
  {:else if status === 'error'}
    <StateBox
      state="error"
      title="Could not load active DXpeditions"
      message={errorMessage}
      onRetry={() => loadDXpeditions()}
    />
  {:else if filteredItems.length === 0}
    <StateBox
      state="empty"
      title={searchQuery.trim() ? 'No matching DXpeditions' : 'No active DXpeditions listed'}
      message={searchQuery.trim()
        ? 'Try clearing your filter to view all cached operations.'
        : 'Scheduled DXpedition updates from NG3K will appear here after the next refresh.'}
    />
  {:else}
    <section class="card overflow-hidden" aria-label="Active DXpeditions list">
      <div class="card-body">
        <ul class="list-none m-0 p-0 divide-y divide-border-muted">
          {#each filteredItems as dxp}
            {@const badge = dxpeditionBadge(dxp)}
            <li class="flex items-start justify-between gap-3 py-3 first:pt-0 last:pb-0">
              <div class="flex flex-col gap-1 min-w-0">
                <div class="flex flex-wrap items-center gap-2 text-[15px] font-semibold">
                  {#if dxp.country_code}
                    <FlagIcon code={dxp.country_code} name={dxp.entity || dxp.title} />
                  {/if}
                  {#if dxp.call}
                    <span class="callsign">{dxp.call}</span>
                    <span>{dxp.entity}</span>
                  {:else if dxp.link}
                    <a href={dxp.link} target="_blank" rel="noopener noreferrer">{dxp.title}</a>
                  {:else}
                    <span>{dxp.title}</span>
                  {/if}
                </div>
                <div class="flex flex-wrap items-center gap-3 text-[13px] text-muted">
                  {#if dxp.start_date || dxp.end_date}
                    <span class="mono">
                      {formatDate(dxp.start_date, displayPrefs)} to {formatDate(dxp.end_date, displayPrefs)}
                    </span>
                  {:else if dxp.pub_date}
                    <span class="mono">{dxp.pub_date}</span>
                  {/if}
                  {#if dxp.modes}
                    <span>Modes: {dxp.modes}</span>
                  {/if}
                  {#if dxp.qsl_via}
                    <span>QSL via <span class="mono">{dxp.qsl_via}</span></span>
                  {:else if dxp.description}
                    <span>{dxp.description}</span>
                  {/if}
                </div>
              </div>
              {#if dxp.call}
                <StatusBadge variant={badge.variant} label={badge.label} />
              {/if}
            </li>
          {/each}
        </ul>
      </div>
    </section>
  {/if}
</div>
