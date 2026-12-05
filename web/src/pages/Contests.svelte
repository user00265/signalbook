<script>
  import { RefreshCw } from '@lucide/svelte';
  import { api } from '../lib/api.js';
  import { formatDateTime, formatNumber } from '../lib/format.js';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  let {
    displayPrefs = { units: 'km', dateFormat: 'YYYY-MM-DD', timezone: 'UTC' },
    onNavigate = null
  } = $props();

  const ON_AIR_TABS = [
    { id: 'satellites', label: 'Satellites & passes' },
    { id: 'dxpeditions', label: 'DXpeditions' },
    { id: 'contests', label: 'Contests' }
  ];

  function handleOnAirNav(id) {
    if (id === 'contests') return;
    onNavigate?.(id);
  }

  let status = $state('loading'); // 'loading' | 'ready' | 'error'
  let errorMessage = $state('');
  let ongoing = $state([]);
  let upcoming = $state([]);
  let searchQuery = $state('');

  function matchesSearch(contest, q) {
    if (!q) return true;
    const hay = [contest.name, contest.title, contest.description, contest.mode]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    return hay.includes(q);
  }

  let filteredOngoing = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    return ongoing.filter((c) => matchesSearch(c, q));
  });

  let filteredUpcoming = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    return upcoming.filter((c) => matchesSearch(c, q));
  });

  let totalVisible = $derived(filteredOngoing.length + filteredUpcoming.length);

  $effect(() => {
    const controller = new AbortController();
    loadContests(controller.signal);
    return () => controller.abort();
  });

  async function loadContests(signal = undefined) {
    status = 'loading';
    errorMessage = '';
    try {
      const data = await api.get('/refdata/contests', { signal });
      ongoing = Array.isArray(data?.ongoing) ? data.ongoing : [];
      upcoming = Array.isArray(data?.upcoming) ? data.upcoming : [];
      status = 'ready';
    } catch (err) {
      if (err?.name === 'AbortError') return;
      errorMessage = err instanceof Error ? err.message : 'Unable to load contest calendar.';
      status = 'error';
    }
  }

  function formatWindow(startIso, endIso) {
    if (!startIso) return '';
    const start = formatDateTime(startIso, displayPrefs);
    if (!endIso) return start;
    return `${start} to ${formatDateTime(endIso, displayPrefs)}`;
  }
</script>

<div class="flex flex-col gap-4">
  <TabBar
    tabs={ON_AIR_TABS}
    active="contests"
    ariaLabel="On-Air tools"
    compact={true}
    onSelect={handleOnAirNav}
  />

  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex flex-wrap items-baseline gap-2.5 min-w-0">
      <h1 class="text-xl font-semibold tracking-tight text-ink">Contests</h1>
      {#if status === 'ready'}
        <span class="text-sm text-muted mono">
          {formatNumber(filteredOngoing.length, displayPrefs?.units)} ongoing,
          {formatNumber(filteredUpcoming.length, displayPrefs?.units)} upcoming
        </span>
      {/if}
    </div>

    <div class="flex items-center gap-2">
      <label for="contest-search" class="sr-only">Filter contests</label>
      <input
        id="contest-search"
        type="search"
        class="input w-56"
        placeholder="Filter contest name or mode..."
        bind:value={searchQuery}
      />
      <button type="button" class="btn btn-sm" onclick={() => loadContests()}>
        <RefreshCw class="w-3.5 h-3.5" aria-hidden="true" />
        <span>Refresh</span>
      </button>
    </div>
  </div>

  {#if status === 'loading'}
    <StateBox
      state="loading"
      title="Loading contest calendar"
      message="Fetching cached WA7BNM contest schedule."
    />
  {:else if status === 'error'}
    <StateBox
      state="error"
      title="Could not load contest calendar"
      message={errorMessage}
      onRetry={() => loadContests()}
    />
  {:else if totalVisible === 0}
    <StateBox
      state="empty"
      title={searchQuery.trim() ? 'No matching contests' : 'No contests listed'}
      message={searchQuery.trim()
        ? 'Try clearing your filter to view all contests.'
        : 'Contest calendar entries from WA7BNM will appear here after the next refresh.'}
    />
  {:else}
    {#if filteredOngoing.length > 0}
      <section class="card overflow-hidden" aria-labelledby="ongoing-contests-heading">
        <div class="card-header">
          <div>
            <h2 id="ongoing-contests-heading" class="card-title">Ongoing now</h2>
            <p class="card-subtitle">Contests currently on the air.</p>
          </div>
          <StatusBadge
            variant="confirmed"
            label={`${formatNumber(filteredOngoing.length, displayPrefs?.units)} active`}
          />
        </div>
        <div class="card-body">
          <ul class="list-none m-0 p-0 divide-y divide-border-muted">
            {#each filteredOngoing as contest}
              {@const contestName = contest.name || contest.title}
              {@const contestUrl = contest.url || contest.link}
              <li class="flex items-start justify-between gap-3 py-3 first:pt-0 last:pb-0">
                <div class="flex flex-col gap-1 min-w-0">
                  <div class="flex flex-wrap items-center gap-2 text-[15px] font-semibold">
                    {#if contestUrl}
                      <a href={contestUrl} target="_blank" rel="noopener noreferrer">{contestName}</a>
                    {:else}
                      <span>{contestName}</span>
                    {/if}
                  </div>
                  <div class="flex flex-wrap items-center gap-3 text-[13px] text-muted">
                    {#if contest.start_utc}
                      <span class="mono">{formatWindow(contest.start_utc, contest.end_utc)}</span>
                    {:else if contest.description}
                      <span>{contest.description}</span>
                    {/if}
                    {#if contest.mode}
                      <span class="px-1.5 py-0.5 rounded-sm border border-border bg-subtle text-ink text-xs mono">
                        {contest.mode}
                      </span>
                    {/if}
                  </div>
                </div>
                <StatusBadge variant="confirmed" label="Ongoing" />
              </li>
            {/each}
          </ul>
        </div>
      </section>
    {/if}

    <section class="card overflow-hidden" aria-labelledby="upcoming-contests-heading">
      <div class="card-header">
        <div>
          <h2 id="upcoming-contests-heading" class="card-title">Upcoming contests</h2>
          <p class="card-subtitle">Schedule from WA7BNM Contest Calendar.</p>
        </div>
      </div>
      <div class="card-body">
        {#if filteredUpcoming.length === 0}
          <p class="text-sm text-muted">No upcoming contests match your filter.</p>
        {:else}
          <ul class="list-none m-0 p-0 divide-y divide-border-muted">
            {#each filteredUpcoming as contest}
              {@const contestName = contest.name || contest.title}
              {@const contestUrl = contest.url || contest.link}
              <li class="flex items-start justify-between gap-3 py-3 first:pt-0 last:pb-0">
                <div class="flex flex-col gap-1 min-w-0">
                  <div class="flex flex-wrap items-center gap-2 text-[15px] font-semibold">
                    {#if contestUrl}
                      <a href={contestUrl} target="_blank" rel="noopener noreferrer">{contestName}</a>
                    {:else}
                      <span>{contestName}</span>
                    {/if}
                  </div>
                  <div class="flex flex-wrap items-center gap-3 text-[13px] text-muted">
                    {#if contest.start_utc}
                      <span class="mono">{formatWindow(contest.start_utc, contest.end_utc)}</span>
                    {:else if contest.description}
                      <span>{contest.description}</span>
                    {:else if contest.pub_date}
                      <span class="mono">{contest.pub_date}</span>
                    {/if}
                    {#if contest.mode}
                      <span class="px-1.5 py-0.5 rounded-sm border border-border bg-subtle text-ink text-xs mono">
                        {contest.mode}
                      </span>
                    {/if}
                  </div>
                </div>
                <StatusBadge variant="queued" label="Upcoming" />
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </section>
  {/if}
</div>
