<script>
  import { Play, Power, RefreshCw } from '@lucide/svelte';
  import { api, ApiError } from '../lib/api.js';
  import { formatNumbersInText } from '../lib/format.js';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let { displayPrefs = null } = $props();

  let loading = $state(true);
  let error = $state('');
  let instances = $state([]);
  let tasks = $state([]);
  let jobs = $state([]);
  let visibleJobsCount = $state(10);

  let runningTask = $state('');
  let togglingTask = $state('');
  let runNotice = $state('');
  let runError = $state('');

  const TASK_LABELS = {
    'adif.import': 'ADIF Import',
    'adif.export': 'ADIF Export',
    'maintenance.prune_blobs': 'Prune Expired Blobs',
    'maintenance.prune_jobs': 'Prune Completed & Failed Jobs',
    'maintenance.prune_orphaned_schedules': 'Prune Orphaned Sync Schedules',
    'lotw.upload': 'LoTW QSO Upload',
    'lotw.download': 'LoTW Download Confirmations',
    'lotw.download_confirmations': 'LoTW Download Confirmations',
    'sync.upload': 'External Logbook Upload',
    'sync.download': 'External Logbook Download',
    'sync.realtime_qso': 'Real-time QSO Push',
    'sync.update_qso': 'Real-time QSO Update',
    'sync.delete_qso': 'Real-time QSO Delete',
    'sync.scheduled_dispatch': 'Scheduled Sync Dispatch',
    'eqsl.fetch_image': 'eQSL Card Image Download',
    'notifications.daily_qsl_digest': 'Daily QSL Confirmation Digest',
    'notifications.contest_reminders': 'Upcoming Contest Reminders',
    'ref.hamqsl_solar': 'Ref HamQSL Solar',
    'refdata.dxcc': 'DXCC Entity & Prefix List',
    'refdata.solar': 'HamQSL Solar & Band Conditions',
    'refdata.tle': 'Satellite TLE Elements',
    'refdata.lotw_config': 'LoTW Configuration & Satellites',
    'refdata.norad': 'NORAD Satellite Mapping',
    'refdata.lotw_activity': 'LoTW User Activity',
    'refdata.eqsl_activity': 'eQSL Member Activity',
    'refdata.sota': 'SOTA Summits List',
    'refdata.wwff': 'WWFF Directory',
    'refdata.pota': 'POTA Parks Directory',
    'refdata.iota': 'IOTA Islands List',
    'refdata.dok': 'DARC DOK List',
    'refdata.rda': 'RDA Districts List',
    'refdata.scp': 'Super Check Partial Database',
    'refdata.vucc': 'VUCC Grid Squares',
    'refdata.hams_of_note': 'Hams of Note List',
    'refdata.contest_calendar': 'Contest Calendar',
    'refdata.contests': 'Contest Calendar',
    'refdata.dxpeditions': 'DXpeditions Calendar',
    'refdata.amsat_status': 'AMSAT Satellite Status',
    'refdata.cq_zones': 'CQ Zones GeoJSON Boundaries',
    'refdata.itu_zones': 'ITU Zones GeoJSON Boundaries',
    'refdata.admin1_boundaries': 'Admin-1 State & Province Boundaries'
  };

  const STYLIZED_WORDS = {
    adif: 'ADIF',
    amsat: 'AMSAT',
    clublog: 'ClubLog',
    cq: 'CQ',
    darc: 'DARC',
    dcl: 'DCL',
    dok: 'DOK',
    dxcc: 'DXCC',
    dxpeditions: 'DXpeditions',
    dxqso: 'DxQSO',
    eqsl: 'eQSL',
    geojson: 'GeoJSON',
    hamqsl: 'HamQSL',
    hamqth: 'HamQTH',
    hrdlog: 'HRDlog',
    iota: 'IOTA',
    itu: 'ITU',
    lotw: 'LoTW',
    norad: 'NORAD',
    oqrs: 'OQRS',
    pota: 'POTA',
    potacat: 'POTACAT',
    qrz: 'QRZ',
    qsl: 'QSL',
    qso: 'QSO',
    rda: 'RDA',
    scp: 'SCP',
    sota: 'SOTA',
    tle: 'TLE',
    vucc: 'VUCC',
    webadif: 'WebADIF',
    wwff: 'WWFF'
  };

  let workerInstances = $derived(
    instances
      .map(instanceFields)
      .filter((inst) => inst.role === 'worker')
  );
  let totalWorkers = $derived(workerInstances.length);
  let activeWorkers = $derived(workerInstances.filter((inst) => inst.online).length);
  let latestWorkerHeartbeat = $derived.by(() => {
    let latestMs = 0;
    let latestRaw = '';
    for (const inst of workerInstances) {
      if (!inst.lastSeenAt) continue;
      const ms = new Date(inst.lastSeenAt).getTime();
      if (!Number.isNaN(ms) && ms > latestMs) {
        latestMs = ms;
        latestRaw = inst.lastSeenAt;
      }
    }
    return latestRaw;
  });
  let enabledTaskCount = $derived(
    tasks.filter((task) => task.enabled).length
  );

  function humanizeTaskType(raw) {
    const key = String(raw || '').trim();
    if (!key) return 'Unknown Task';
    const match = tasks.find((t) => t.name === key || `refdata.${t.name}` === key);
    if (match?.label) return match.label;
    if (TASK_LABELS[key]) return TASK_LABELS[key];
    return key
      .replace(/^refdata\./, '')
      .split(/[._-]+/)
      .filter(Boolean)
      .map((part) => {
        const lower = part.toLowerCase();
        return STYLIZED_WORDS[lower] || (part.charAt(0).toUpperCase() + part.slice(1).toLowerCase());
      })
      .join(' ');
  }

  function taskHealthMeta(task) {
    if (!task?.enabled) {
      return { key: 'disabled', variant: 'unworked', label: 'Disabled' };
    }
    const errText = String(task.last_error || '').trim();
    if (errText) {
      return { key: 'failed', variant: 'alert', label: 'Failed' };
    }
    const result = String(task.last_result || '').trim().toLowerCase();
    if (
      result.includes('fail') ||
      result.includes('error') ||
      result.includes('err:') ||
      result.includes('stale')
    ) {
      return { key: 'failed', variant: 'alert', label: 'Failed' };
    }
    if (!task.last_run || !result || result === 'pending' || result === 'never') {
      return { key: 'pending', variant: 'queued', label: 'Pending' };
    }
    return { key: 'healthy', variant: 'confirmed', label: 'Healthy' };
  }

  let taskHealthCounts = $derived.by(() => {
    const counts = { healthy: 0, pending: 0, failed: 0, disabled: 0 };
    for (const task of tasks) {
      const h = taskHealthMeta(task);
      counts[h.key] += 1;
    }
    return counts;
  });

  let visibleJobs = $derived(jobs.slice(0, visibleJobsCount));

  let jobQueueCounts = $derived.by(() => {
    const counts = { pending: 0, running: 0, completed: 0, failed: 0 };
    for (const raw of jobs) {
      const st = String(raw.Status || raw.status || '').toLowerCase();
      if (st === 'completed' || st === 'ok' || st === 'success') {
        counts.completed += 1;
      } else if (st === 'running' || st === 'in_progress') {
        counts.running += 1;
      } else if (st === 'failed' || st === 'error') {
        counts.failed += 1;
      } else if (st === 'queued' || st === 'pending') {
        counts.pending += 1;
      }
    }
    return counts;
  });

  function formatUtc(value) {
    if (!value) return 'Never';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return String(value);
    return `${date.toISOString().replace('T', ' ').slice(0, 19)} UTC`;
  }

  function instanceFields(inst) {
    const id = inst.InstanceID || inst.instance_id || 'unknown';
    const role = inst.Role || inst.role || 'unknown';
    const version = inst.Version || inst.version || 'dev';
    const hostname = inst.Hostname || inst.hostname || 'unknown';
    const lastSeenAt = inst.LastSeenAt || inst.last_seen_at || '';
    const expiresAt = inst.ExpiresAt || inst.expires_at || '';
    const expiresMs = expiresAt ? new Date(expiresAt).getTime() : 0;
    const online = !expiresMs || expiresMs > Date.now();
    return { id, role, version, hostname, lastSeenAt, online };
  }

  function jobStatusMeta(status) {
    const normalized = String(status || '').toLowerCase();
    if (normalized === 'completed' || normalized === 'ok' || normalized === 'success') {
      return { variant: 'confirmed', label: 'Completed' };
    }
    if (normalized === 'running' || normalized === 'in_progress') {
      return { variant: 'worked', label: 'Running' };
    }
    if (normalized === 'queued' || normalized === 'pending') {
      return { variant: 'queued', label: 'Queued' };
    }
    if (normalized === 'failed' || normalized === 'error') {
      return { variant: 'alert', label: 'Failed' };
    }
    return { variant: 'unworked', label: status || 'Unknown' };
  }

  function jobFields(job) {
    return {
      id: job.ID || job.id || '',
      taskType: job.TaskType || job.task_type || '',
      status: job.Status || job.status || '',
      attempts: job.Attempts ?? job.attempts ?? 0,
      maxAttempts: job.MaxAttempts ?? job.max_attempts ?? 1,
      createdAt: job.CreatedAt || job.created_at || '',
      completedAt: job.CompletedAt || job.completed_at || '',
      summary: job.summary || job.LastError || job.last_error || ''
    };
  }

  function shortId(value) {
    const str = String(value || '');
    return str.length > 16 ? `${str.slice(0, 8)}...${str.slice(-6)}` : str;
  }

  async function loadSystem(signal) {
    loading = true;
    error = '';
    try {
      const data = await api.get('/system/tasks', { signal });
      instances = Array.isArray(data?.instances) ? data.instances : [];
      tasks = Array.isArray(data?.tasks) ? data.tasks : [];
      jobs = Array.isArray(data?.jobs) ? data.jobs : [];
    } catch (err) {
      if (err?.name === 'AbortError') return;
      error =
        err instanceof ApiError
          ? err.message
          : 'Could not load system status. Try refreshing.';
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const controller = new AbortController();
    loadSystem(controller.signal);
    return () => controller.abort();
  });

  async function handleToggleTask(task) {
    runNotice = '';
    runError = '';
    togglingTask = task.name;
    const nextEnabled = !task.enabled;
    try {
      const res = await api.put(`/admin/system/tasks/${encodeURIComponent(task.name)}`, {
        enabled: nextEnabled
      });
      const updated = res?.task;
      tasks = tasks.map((item) =>
        item.name === task.name
          ? {
              ...item,
              enabled: typeof updated?.enabled === 'boolean' ? updated.enabled : nextEnabled
            }
          : item
      );
      runNotice = `${task.label} ${nextEnabled ? 'enabled' : 'disabled'}.`;
    } catch (err) {
      runError =
        err instanceof ApiError
          ? err.message
          : `Could not update ${task.label}. Try again.`;
    } finally {
      togglingTask = '';
    }
  }

  async function handleRunTask(task) {
    runNotice = '';
    runError = '';
    runningTask = task.name;
    try {
      const res = await api.post(`/system/tasks/${encodeURIComponent(task.name)}/run`, {});
      const jobId = res?.job_id || '';
      runNotice = `${task.label} queued (job ${jobId}).`;

      jobs = [
        {
          id: jobId || `job-${Date.now()}`,
          task_type: task.name,
          status: res?.status || 'queued',
          attempts: 0,
          max_attempts: 3,
          created_at: new Date().toISOString(),
          completed_at: null,
          summary: res?.message || 'Queued manually from System tasks'
        },
        ...jobs
      ];
    } catch (err) {
      runError =
        err instanceof ApiError
          ? err.message
          : `Could not queue ${task.label}. Try again.`;
    } finally {
      runningTask = '';
    }
  }
</script>

<div class="flex flex-col gap-5">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h2 class="text-base font-semibold tracking-tight text-ink">Scheduled jobs & workers</h2>
    <div class="flex flex-wrap items-center gap-2">
      {#if !loading && !error}
        <StatusBadge
          variant={activeWorkers > 0 ? 'confirmed' : 'alert'}
          label={`${activeWorkers} of ${totalWorkers} active ${totalWorkers === 1 ? 'worker' : 'workers'}`}
        />
      {/if}
      <button type="button" class="btn btn-sm" disabled={loading} onclick={() => loadSystem()}>
        <RefreshCw class="w-3.5 h-3.5" aria-hidden="true" />
        <span>{loading ? 'Refreshing...' : 'Refresh'}</span>
      </button>
    </div>
  </div>

  {#if loading}
    <StateBox
      state="loading"
      title="Loading system status"
      message="Fetching live instances, scheduled tasks, and recent background jobs."
    />
  {:else if error}
    <StateBox
      state="error"
      title="Could not load system tasks"
      message={error}
      onRetry={() => loadSystem()}
    />
  {:else}
    <!-- 2-column Workers & Health Summary -->
    <section
      class="grid grid-cols-1 lg:grid-cols-2 gap-4"
      aria-label="Worker and job queue summary"
    >
      <div class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Workers</h2>
            <p class="card-subtitle">Background worker replicas and most recent heartbeat.</p>
          </div>
        </div>
        <div class="card-body grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div class="p-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-1">
            <span class="text-xs text-muted font-medium">Total workers</span>
            <span class="mono text-lg font-semibold text-ink">{totalWorkers}</span>
          </div>
          <div class="p-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-1">
            <span class="text-xs text-muted font-medium">Active workers</span>
            <span class="mono text-lg font-semibold text-ink">{activeWorkers}</span>
          </div>
          <div class="p-3 border border-border-muted rounded-md bg-subtle flex flex-col gap-1">
            <span class="text-xs text-muted font-medium">Latest heartbeat</span>
            <span class="mono text-xs font-semibold text-ink mt-1">{formatUtc(latestWorkerHeartbeat)}</span>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Tasks & job queue health</h2>
            <p class="card-subtitle">Scheduled tasks and recent background job totals.</p>
          </div>
        </div>
        <div class="card-body flex flex-col gap-3">
          <div class="flex flex-wrap items-center justify-between gap-2 pb-3 border-b border-border-muted">
            <span class="text-xs font-medium text-muted">Scheduled tasks</span>
            <div class="flex flex-wrap items-center gap-1.5">
              <StatusBadge variant="confirmed" label={`Healthy ${taskHealthCounts.healthy}`} />
              <StatusBadge variant="queued" label={`Pending ${taskHealthCounts.pending}`} />
              <StatusBadge variant="alert" label={`Failed ${taskHealthCounts.failed}`} />
              <StatusBadge variant="unworked" label={`Disabled ${taskHealthCounts.disabled}`} />
            </div>
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs font-medium text-muted">Job queue</span>
            <div class="flex flex-wrap items-center gap-1.5">
              <StatusBadge variant="queued" label={`Pending ${jobQueueCounts.pending}`} />
              <StatusBadge variant="worked" label={`Running ${jobQueueCounts.running}`} />
              <StatusBadge variant="confirmed" label={`Completed ${jobQueueCounts.completed}`} />
              <StatusBadge variant="alert" label={`Failed ${jobQueueCounts.failed}`} />
            </div>
          </div>
        </div>
      </div>
    </section>

    <section class="card" aria-labelledby="scheduled-tasks-heading">
      <div class="card-header">
        <div>
          <h2 id="scheduled-tasks-heading" class="card-title">Scheduled tasks</h2>
          <p class="card-subtitle">
            Reference data feeds and scheduled logbook syncs run behind a lease lock across worker
            replicas. HamQSL solar fetches are capped at once per hour.
          </p>
        </div>
        <StatusBadge
          variant="confirmed"
          label={`${enabledTaskCount} of ${tasks.length} enabled`}
        />
      </div>

      <div class="card-body flex flex-col gap-4">
        {#if runError}
          <div class="alert alert-error" role="alert">
            <span>{runError}</span>
          </div>
        {/if}

        {#if runNotice}
          <div class="alert alert-info" role="status" aria-live="polite">
            <span>{runNotice}</span>
          </div>
        {/if}

        {#if tasks.length === 0}
          <StateBox
            state="empty"
            title="No scheduled tasks"
            message="No scheduled tasks are registered."
          />
        {:else}
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>Task</th>
                  <th>State</th>
                  <th>Cadence</th>
                  <th>Last run (UTC)</th>
                  <th>Last result</th>
                  <th class="num">Actions</th>
                </tr>
              </thead>
              <tbody>
                {#each tasks as task (task.name)}
                  {@const health = taskHealthMeta(task)}
                  <tr>
                    <td>
                      <div class="flex flex-col gap-0.5">
                        <strong class="text-ink">{task.label}</strong>
                        <span class="mono text-xs text-muted">{task.name}</span>
                      </div>
                    </td>
                    <td>
                      <StatusBadge variant={health.variant} label={health.label} />
                    </td>
                    <td>{task.cadence}</td>
                    <td class="mono whitespace-nowrap">{formatUtc(task.last_run)}</td>
                    <td class={task.last_error ? 'text-alert' : 'text-muted'}>
                      {task.last_error
                        ? task.last_error
                        : task.last_result
                          ? formatNumbersInText(task.last_result, displayPrefs?.units)
                          : 'Pending'}
                    </td>
                    <td class="num">
                      <div class="inline-flex items-center justify-end gap-1.5 whitespace-nowrap">
                        <button
                          type="button"
                          class={`btn btn-sm btn-icon-sm ${
                            task.enabled
                              ? '!border-confirmed/45 !bg-confirmed-bg !text-confirmed hover:!bg-confirmed/15'
                              : '!border-alert/45 !bg-alert-bg !text-alert hover:!bg-alert/15'
                          }`}
                          disabled={togglingTask === task.name || runningTask === task.name}
                          aria-pressed={task.enabled}
                          title={task.enabled ? `Disable ${task.label}` : `Enable ${task.label}`}
                          aria-label={task.enabled ? `Disable ${task.label}` : `Enable ${task.label}`}
                          onclick={() => handleToggleTask(task)}
                        >
                          <Power class="w-3.5 h-3.5" aria-hidden="true" />
                        </button>
                        <button
                          type="button"
                          class="btn btn-sm btn-icon-sm"
                          disabled={!task.enabled || runningTask === task.name || togglingTask === task.name}
                          title={task.enabled ? `Run ${task.label} now` : 'Enable this task before running it'}
                          aria-label={`Run ${task.label} now`}
                          onclick={() => handleRunTask(task)}
                        >
                          <Play class="w-3.5 h-3.5" aria-hidden="true" />
                        </button>
                      </div>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </div>
    </section>

    <section class="card" aria-labelledby="recent-jobs-heading">
      <div class="card-header">
        <div>
          <h2 id="recent-jobs-heading" class="card-title">Recent background jobs</h2>
          <p class="card-subtitle">
            Imports, confirmation downloads, and scheduled worker runs.
          </p>
        </div>
      </div>

      <div class="card-body">
        {#if jobs.length === 0}
          <StateBox
            state="empty"
            title="No recent jobs"
            message="Background jobs appear here once queued or completed."
          />
        {:else}
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>Job ID</th>
                  <th>Task type</th>
                  <th>Status</th>
                  <th class="num">Attempts</th>
                  <th>Created (UTC)</th>
                  <th>Completed (UTC)</th>
                  <th>Summary</th>
                </tr>
              </thead>
              <tbody>
                {#each visibleJobs as rawJob}
                  {@const job = jobFields(rawJob)}
                  {@const status = jobStatusMeta(job.status)}
                  <tr>
                    <td class="mono whitespace-nowrap" title={job.id}>{shortId(job.id)}</td>
                    <td class="whitespace-nowrap font-medium text-ink" title={job.taskType}>{humanizeTaskType(job.taskType)}</td>
                    <td>
                      <StatusBadge variant={status.variant} label={status.label} />
                    </td>
                    <td class="num">
                      {job.attempts}/{job.maxAttempts}
                    </td>
                    <td class="mono whitespace-nowrap">{formatUtc(job.createdAt)}</td>
                    <td class="mono whitespace-nowrap">
                      {job.completedAt ? formatUtc(job.completedAt) : 'In progress'}
                    </td>
                    <td class="text-muted">{job.summary}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </div>

      {#if jobs.length > 0}
        <div class="card-footer justify-between">
          <span class="text-xs text-muted">
            Showing {visibleJobs.length} of {jobs.length} {jobs.length === 1 ? 'job' : 'jobs'}
          </span>
          {#if visibleJobsCount < jobs.length}
            <button
              type="button"
              class="btn btn-sm"
              onclick={() => {
                visibleJobsCount += 10;
              }}
            >
              Load more
            </button>
          {/if}
        </div>
      {/if}
    </section>
  {/if}
</div>
