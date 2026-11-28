<script>
  import { api, ApiError } from '../lib/api.js';
  import StateBox from '../lib/components/StateBox.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let loading = $state(true);
  let error = $state('');
  let instances = $state([]);
  let tasks = $state([]);
  let jobs = $state([]);

  let runningTask = $state('');
  let runNotice = $state('');
  let runError = $state('');

  let frontendCount = $derived(
    instances.filter((inst) => (inst.Role || inst.role) === 'frontend').length
  );
  let workerCount = $derived(
    instances.filter((inst) => (inst.Role || inst.role) === 'worker').length
  );
  let enabledTaskCount = $derived(
    tasks.filter((task) => task.enabled).length
  );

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
          summary: res?.message || 'Queued manually from System Tasks'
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

{#if loading}
  <StateBox
    state="loading"
    title="Loading system status"
    message="Fetching live instances, scheduled reference feeds, and recent background jobs."
  />
{:else if error}
  <StateBox
    state="error"
    title="Could not load system tasks"
    message={error}
    onRetry={() => loadSystem()}
  />
{:else}
  <div class="system-stack">
    <section class="card" aria-labelledby="instances-heading">
      <div class="card-header">
        <div>
          <h2 id="instances-heading" class="card-title">Live instances</h2>
          <p class="card-subtitle">
            Active frontend and worker heartbeats registered across this deployment.
          </p>
        </div>
        <div class="header-actions">
          <StatusBadge variant="confirmed" label={`${frontendCount} frontend`} />
          <StatusBadge variant="queued" label={`${workerCount} worker`} />
          <button type="button" class="btn btn-sm" onclick={() => loadSystem()}>
            Refresh
          </button>
        </div>
      </div>

      <div class="card-body">
        {#if instances.length === 0}
          <StateBox
            state="empty"
            title="No active instances"
            message="No frontend or worker heartbeats are currently registered."
          />
        {:else}
          <div class="instance-grid">
            {#each instances as raw}
              {@const inst = instanceFields(raw)}
              <article class="instance-card">
                <div class="instance-head">
                  <span class="mono instance-id">{inst.id}</span>
                  <StatusBadge
                    variant={inst.online ? 'confirmed' : 'alert'}
                    label={inst.online ? 'Online' : 'Stale'}
                  />
                </div>
                <dl class="instance-meta">
                  <div>
                    <dt>Role</dt>
                    <dd>{inst.role}</dd>
                  </div>
                  <div>
                    <dt>Version</dt>
                    <dd class="mono">{inst.version}</dd>
                  </div>
                  <div>
                    <dt>Hostname</dt>
                    <dd class="mono">{inst.hostname}</dd>
                  </div>
                  <div>
                    <dt>Last seen</dt>
                    <dd class="mono">{formatUtc(inst.lastSeenAt)}</dd>
                  </div>
                </dl>
              </article>
            {/each}
          </div>
        {/if}
      </div>
    </section>

    <section class="card" aria-labelledby="scheduled-tasks-heading">
      <div class="card-header">
        <div>
          <h2 id="scheduled-tasks-heading" class="card-title">Scheduled reference tasks</h2>
          <p class="card-subtitle">
            Worker schedules run behind a lease lock so each feed updates once across replicas.
            HamQSL solar fetches are capped at once per hour.
          </p>
        </div>
        <StatusBadge
          variant="confirmed"
          label={`${enabledTaskCount} of ${tasks.length} enabled`}
        />
      </div>

      <div class="card-body task-body">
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
            message="No reference data schedules are registered."
          />
        {:else}
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>Feed</th>
                  <th>State</th>
                  <th>Cadence</th>
                  <th>Last run (UTC)</th>
                  <th>Last result</th>
                  <th class="num">Action</th>
                </tr>
              </thead>
              <tbody>
                {#each tasks as task}
                  <tr>
                    <td>
                      <div class="task-name-cell">
                        <strong>{task.label}</strong>
                        <span class="mono muted task-key">{task.name}</span>
                      </div>
                    </td>
                    <td>
                      <StatusBadge
                        variant={task.enabled ? 'confirmed' : 'unworked'}
                        label={task.enabled ? 'Enabled' : 'Disabled'}
                      />
                    </td>
                    <td>{task.cadence}</td>
                    <td class="mono nowrap">{formatUtc(task.last_run)}</td>
                    <td>{task.last_result || 'Pending'}</td>
                    <td class="num">
                      <button
                        type="button"
                        class="btn btn-sm"
                        disabled={runningTask === task.name}
                        onclick={() => handleRunTask(task)}
                      >
                        {runningTask === task.name ? 'Queuing...' : 'Run now'}
                      </button>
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
                {#each jobs as rawJob}
                  {@const job = jobFields(rawJob)}
                  {@const status = jobStatusMeta(job.status)}
                  <tr>
                    <td class="mono nowrap" title={job.id}>{shortId(job.id)}</td>
                    <td class="mono nowrap">{job.taskType}</td>
                    <td>
                      <StatusBadge variant={status.variant} label={status.label} />
                    </td>
                    <td class="num">
                      {job.attempts}/{job.maxAttempts}
                    </td>
                    <td class="mono nowrap">{formatUtc(job.createdAt)}</td>
                    <td class="mono nowrap">
                      {job.completedAt ? formatUtc(job.completedAt) : 'In progress'}
                    </td>
                    <td>{job.summary}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </div>
    </section>
  </div>
{/if}

<style>
  .system-stack {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .header-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .instance-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
    gap: var(--space-4);
  }

  .instance-card {
    padding: var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .instance-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .instance-id {
    font-weight: 600;
    font-size: 0.875rem;
    word-break: break-all;
  }

  .instance-meta {
    margin: 0;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-2) var(--space-4);
    font-size: 0.8125rem;
  }

  .instance-meta dt {
    color: var(--text-secondary);
    font-weight: 500;
  }

  .instance-meta dd {
    margin: 0.125rem 0 0;
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }

  .task-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .task-name-cell {
    display: flex;
    flex-direction: column;
    gap: 0.125rem;
  }

  .task-key {
    font-size: 0.75rem;
  }

  .nowrap {
    white-space: nowrap;
  }
</style>
