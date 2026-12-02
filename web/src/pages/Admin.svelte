<script>
  import { LockOpen, Pencil, Send, Trash2 } from '@lucide/svelte';
  import { api, ApiError } from '../lib/api.js';
  import CallbookOrderList from '../lib/components/CallbookOrderList.svelte';
  import StateBox from '../lib/components/StateBox.svelte';
  import TabBar from '../lib/components/TabBar.svelte';
  import SystemTasks from './SystemTasks.svelte';

  let {
    initialTab = 'general',
    navNonce = 0,
    currentUserId = '',
    onSettingsUpdated = () => {},
    displayPrefs = null
  } = $props();

  const ADMIN_TABS = [
    { id: 'general', label: 'General & security' },
    { id: 'appearance', label: 'Appearance' },
    { id: 'email', label: 'Email' },
    { id: 'maptiles', label: 'Maptiles' },
    { id: 'dxcluster', label: 'DXCluster' },
    { id: 'hon', label: 'Hams of Note' },
    { id: 'users', label: 'Users' },
    { id: 'modes-contests', label: 'Modes & contests' },
    { id: 'tasks', label: 'System tasks' }
  ];

  const PALETTE_OPTIONS = [
    {
      id: 'primer',
      name: 'Primer',
      summary: 'GitHub neutral paper and blue accent.',
      swatches: ['#F6F8FA', '#1F2328', '#0969DA', '#9A6700']
    },
    {
      id: 'slate',
      name: 'Slate',
      summary: 'Cool maritime steel surfaces with cobalt accent.',
      swatches: ['#F1F5F9', '#0F172A', '#1D4ED8', '#475569']
    },
    {
      id: 'amber',
      name: 'Amber',
      summary: 'Warm neutral canvas with shack-lamp amber accent.',
      swatches: ['#F8F7F4', '#1C1917', '#B45309', '#57534E']
    },
    {
      id: 'high-contrast',
      name: 'High contrast',
      summary: 'WCAG AAA contrast ratios with crisp borders.',
      swatches: ['#FFFFFF', '#000000', '#0033CC', '#A4000F']
    }
  ];

  const CONTINENTS = ['NA', 'SA', 'EU', 'AF', 'AS', 'OC', 'AN'];

  let activeTab = $state('general');
  let loading = $state(true);
  let loadError = $state('');
  let saving = $state(false);
  let notice = $state('');
  let errorMsg = $state('');
  let demoMode = $state(false);
  let versionCheck = $state(null);

  // Settings form state
  let settings = $state({
    open_registration: false,
    local_auth_enabled: true,
    max_login_attempts: 5,
    lockout_minutes: 15,
    default_units: 'km',
    default_date_format: 'YYYY-MM-DD',
    callbook_order: ['qrz', 'hamqth', 'qrzru', 'callook'],
    callbook_cache_ttl_sec: 86400,
    enable_dcl: true,
    enable_club_stations: true,
    enable_eqsl_massdownload: false,
    enable_version_check: true,
    enable_oqrs: true,
    default_palette: 'primer',
    show_dashboard_map: true,
    enable_public_maps: false,
    email_enabled: false,
    smtp_host: '',
    smtp_port: 587,
    smtp_encryption: 'starttls',
    smtp_username: '',
    smtp_password: '',
    smtp_password_set: false,
    email_from_name: 'Signal Book',
    email_from_address: '',
    map_tile_url: 'https://tile.openstreetmap.org/{z}/{x}/{y}.png',
    map_attribution: '© OpenStreetMap contributors',
    map_subdomains: 'abc',
    dxcache_url: '',
    dxcluster_maxage: 60,
    dxcluster_decont: 'NA',
    hams_of_note_url: 'https://ham2k.com/data/hams-of-note.txt'
  });

  let testEmailTo = $state('');
  let testingEmail = $state(false);

  // Users state
  let users = $state([]);
  let usersLoaded = $state(false);
  let newUsername = $state('');
  let newEmail = $state('');
  let newCallsign = $state('');
  let newPassword = $state('');
  let newIsAdmin = $state(false);
  let newSendInvite = $state(true);

  // Edit user modal state
  let editUserDialogEl = $state(null);
  let editingUser = $state(null);
  let editIsAdmin = $state(false);
  let editDisabled = $state(false);
  let editPassword = $state('');
  let editError = $state('');

  let activeAdminCount = $derived(
    users.filter((u) => u.is_admin && !u.disabled && !u.invite_pending).length
  );

  function isProtectedAdmin(u) {
    if (!u) return false;
    const isSelf = currentUserId && String(u.id) === String(currentUserId);
    const isSoleAdmin = u.is_admin && !u.disabled && activeAdminCount <= 1;
    return isSelf || isSoleAdmin;
  }

  function openEditUser(user) {
    editingUser = user;
    editIsAdmin = Boolean(user.is_admin);
    editDisabled = Boolean(user.disabled);
    editPassword = '';
    editError = '';
    if (editUserDialogEl && !editUserDialogEl.open) {
      editUserDialogEl.showModal();
    }
  }

  function closeEditUser() {
    if (editUserDialogEl?.open) {
      editUserDialogEl.close();
    }
    editingUser = null;
    editPassword = '';
    editError = '';
  }

  async function handleSaveEditUser(event) {
    event.preventDefault();
    if (!editingUser) return;
    editError = '';
    if (editPassword && editPassword.length < 8) {
      editError = 'New password must be at least 8 characters.';
      return;
    }
    saving = true;
    try {
      const payload = {
        is_admin: editIsAdmin,
        disabled: editDisabled
      };
      if (editPassword.trim()) {
        payload.password = editPassword;
      }
      const res = await api.put(`/admin/users/${encodeURIComponent(editingUser.id)}`, payload);
      notice = res?.message || `Updated user ${editingUser.username}.`;
      closeEditUser();
      await loadUsers();
    } catch (err) {
      editError = err instanceof ApiError ? err.message : 'Could not update user.';
    } finally {
      saving = false;
    }
  }

  // Modes & Contests state
  let modes = $state([]);
  let contests = $state([]);
  let modesLoaded = $state(false);
  let modeFilter = $state('');
  let newContestAdifId = $state('');
  let newContestName = $state('');

  $effect(() => {
    void navNonce;
    if (initialTab && ADMIN_TABS.some((t) => t.id === initialTab)) {
      activeTab = initialTab;
    }
  });

  $effect(() => {
    const controller = new AbortController();
    loadSettings();
    loadVersionCheck(controller.signal);
    return () => controller.abort();
  });

  $effect(() => {
    if (activeTab === 'users' && !usersLoaded) {
      loadUsers();
    }
    if (activeTab === 'modes-contests' && !modesLoaded) {
      loadModesAndContests();
    }
  });

  let filteredModes = $derived.by(() => {
    const q = modeFilter.trim().toUpperCase();
    if (!q) return modes;
    return modes.filter((m) => m.mode.includes(q) || (m.submode && m.submode.includes(q)));
  });

  function clearFeedback() {
    notice = '';
    errorMsg = '';
  }

  async function loadVersionCheck(signal = undefined) {
    try {
      const res = await api.get('/admin/version-check', { signal });
      if (res && typeof res === 'object') {
        versionCheck = res;
      }
    } catch {
      // Version check is advisory; ignore network or offline errors.
    }
  }

  async function loadSettings() {
    loading = true;
    loadError = '';
    try {
      const res = await api.get('/admin/settings');
      if (res?.settings) {
        settings = { ...settings, ...res.settings, smtp_password: '' };
      }
      demoMode = Boolean(res?.demo_mode);
    } catch (err) {
      loadError = err instanceof ApiError ? err.message : 'Could not load application settings.';
    } finally {
      loading = false;
    }
  }

  async function saveSettings(event) {
    if (event) event.preventDefault();
    clearFeedback();
    saving = true;
    try {
      const payload = {
        ...settings,
        max_login_attempts: Number(settings.max_login_attempts) || 0,
        lockout_minutes: Number(settings.lockout_minutes) || 15,
        callbook_cache_ttl_sec: Number(settings.callbook_cache_ttl_sec) || 0,
        smtp_port: Number(settings.smtp_port) || 587,
        dxcluster_maxage: Number(settings.dxcluster_maxage) || 60
      };
      const res = await api.put('/admin/settings', payload);
      if (res?.settings) {
        settings = { ...settings, ...res.settings, smtp_password: '' };
      }
      notice = res?.message || 'Application settings saved.';
      await onSettingsUpdated();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not save settings.';
    } finally {
      saving = false;
    }
  }

  async function handleResetMapTiles() {
    clearFeedback();
    saving = true;
    try {
      const res = await api.post('/admin/settings/maptiles/reset', {});
      if (res?.settings) {
        settings = { ...settings, ...res.settings, smtp_password: '' };
      }
      notice = res?.message || 'Map tile settings reset to defaults.';
      await onSettingsUpdated();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not reset map tile settings.';
    } finally {
      saving = false;
    }
  }

  async function handleSendTestEmail() {
    clearFeedback();
    testingEmail = true;
    try {
      const res = await api.post('/admin/settings/email/test', { to: testEmailTo.trim() });
      notice = res?.message || 'Test email sent.';
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Test email failed.';
    } finally {
      testingEmail = false;
    }
  }

  async function loadUsers() {
    try {
      const res = await api.get('/admin/users');
      users = Array.isArray(res?.users) ? res.users : [];
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not load user accounts.';
    } finally {
      usersLoaded = true;
    }
  }

  async function handleCreateUser(event) {
    event.preventDefault();
    clearFeedback();
    saving = true;
    try {
      const res = await api.post('/admin/users', {
        username: newUsername.trim(),
        email: newEmail.trim(),
        callsign: newCallsign.trim().toUpperCase(),
        password: newSendInvite ? '' : newPassword,
        is_admin: newIsAdmin,
        send_invite: newSendInvite
      });
      notice = res?.message || 'User created.';
      newUsername = '';
      newEmail = '';
      newCallsign = '';
      newPassword = '';
      newIsAdmin = false;
      await loadUsers();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not create user.';
    } finally {
      saving = false;
    }
  }

  async function handleUnlockUser(user) {
    clearFeedback();
    try {
      const res = await api.post(`/admin/users/${encodeURIComponent(user.id)}/unlock`, {});
      notice = res?.message || 'Account unlocked.';
      await loadUsers();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not unlock account.';
    }
  }

  async function handleResendInvite(user) {
    clearFeedback();
    try {
      const res = await api.post(`/admin/users/${encodeURIComponent(user.id)}/invite`, {});
      notice = res?.message || 'Invitation sent.';
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not send invitation.';
    }
  }

  async function handleDeleteUser(user) {
    clearFeedback();
    try {
      await api.delete(`/admin/users/${encodeURIComponent(user.id)}`);
      notice = `Deleted user ${user.username}.`;
      await loadUsers();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not delete user.';
    }
  }

  async function loadModesAndContests() {
    try {
      const [mRes, cRes] = await Promise.all([
        api.get('/admin/modes'),
        api.get('/admin/contests')
      ]);
      modes = Array.isArray(mRes?.modes) ? mRes.modes : [];
      contests = Array.isArray(cRes?.contests) ? cRes.contests : [];
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not load modes and contests.';
    } finally {
      modesLoaded = true;
    }
  }

  async function handleSaveModes() {
    clearFeedback();
    saving = true;
    try {
      const res = await api.put('/admin/modes', { modes });
      if (Array.isArray(res?.modes)) modes = res.modes;
      notice = res?.message || 'Mode settings saved.';
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not save modes.';
    } finally {
      saving = false;
    }
  }

  async function handleAddContest(event) {
    event.preventDefault();
    clearFeedback();
    saving = true;
    try {
      const res = await api.post('/admin/contests', {
        adif_id: newContestAdifId.trim().toUpperCase(),
        name: newContestName.trim(),
        enabled: true
      });
      notice = res?.message || 'Contest added.';
      newContestAdifId = '';
      newContestName = '';
      await loadModesAndContests();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not add contest.';
    } finally {
      saving = false;
    }
  }

  async function handleToggleContest(contest) {
    clearFeedback();
    try {
      await api.put(`/admin/contests/${encodeURIComponent(contest.id)}`, {
        adif_id: contest.adif_id,
        name: contest.name,
        enabled: !contest.enabled
      });
      await loadModesAndContests();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not update contest.';
    }
  }

  async function handleDeleteContest(contest) {
    clearFeedback();
    try {
      await api.delete(`/admin/contests/${encodeURIComponent(contest.id)}`);
      notice = `Deleted contest ${contest.name}.`;
      await loadModesAndContests();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Could not delete contest.';
    }
  }
</script>

<div class="space-y-4">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div>
      <h1 class="text-xl font-bold tracking-tight text-[var(--text-primary)]">Application settings</h1>
      <p class="text-xs text-[var(--text-secondary)]">
        Instance-wide security, appearance, email delivery, map tiles, users, modes, contests, and scheduled tasks.
      </p>
    </div>
    {#if demoMode}
      <span class="badge badge-worked">Demo preview</span>
    {/if}
  </div>

  {#if versionCheck?.enabled && versionCheck?.update_available}
    <div
      class="alert alert-info flex flex-wrap items-center justify-between gap-3"
      role="status"
      aria-live="polite"
    >
      <p class="m-0 text-sm">
        Signal Book <span class="mono font-semibold">{versionCheck.latest_version}</span> is available
        {#if versionCheck.current_version}
          (running <span class="mono">{versionCheck.current_version}</span>).
        {:else}
          for this instance.
        {/if}
      </p>
      {#if versionCheck.release_url}
        <a
          href={versionCheck.release_url}
          target="_blank"
          rel="noopener noreferrer"
          class="btn btn-sm no-underline shrink-0"
        >
          View release notes
        </a>
      {/if}
    </div>
  {/if}

  <TabBar tabs={ADMIN_TABS} active={activeTab} onSelect={(id) => { activeTab = id; clearFeedback(); }} />

  {#if notice}
    <div class="alert alert-success" role="status">{notice}</div>
  {/if}
  {#if errorMsg}
    <div class="alert alert-error" role="alert">{errorMsg}</div>
  {/if}

  {#if loading}
    <StateBox state="loading" title="Loading application settings" message="Reading instance configuration." />
  {:else if loadError}
    <StateBox state="error" title="Could not load settings" message={loadError} retryLabel="Retry" onRetry={loadSettings} />
  {:else if activeTab === 'general'}
    <form class="card" onsubmit={saveSettings}>
      <div class="card-header">
        <h2 class="text-sm font-semibold">General, security, and feature toggles</h2>
      </div>
      <div class="card-body space-y-5">
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <label class="flex items-start gap-2.5 text-sm">
            <input type="checkbox" bind:checked={settings.open_registration} class="mt-0.5" />
            <span>
              <strong class="block font-medium">Allow open self-registration</strong>
              <span class="text-xs text-[var(--text-secondary)]">Off by default (invite or admin-created accounts only).</span>
            </span>
          </label>
          <label class="flex items-start gap-2.5 text-sm">
            <input type="checkbox" bind:checked={settings.local_auth_enabled} class="mt-0.5" />
            <span>
              <strong class="block font-medium">Enable local password authentication</strong>
              <span class="text-xs text-[var(--text-secondary)]">Disable for OIDC-only instances; also disables password resets.</span>
            </span>
          </label>
          <div class="field">
            <label for="admin-max-attempts">Failed login lockout threshold (0 disables)</label>
            <input id="admin-max-attempts" type="number" min="0" max="100" bind:value={settings.max_login_attempts} />
          </div>
          <div class="field">
            <label for="admin-lockout-mins">Lockout duration (minutes)</label>
            <input id="admin-lockout-mins" type="number" min="1" max="1440" bind:value={settings.lockout_minutes} />
          </div>
          <div class="field">
            <label for="admin-units">Default measurement units</label>
            <select id="admin-units" bind:value={settings.default_units}>
              <option value="km">Metric (km / kmh)</option>
              <option value="mi">Imperial (mi / mph)</option>
            </select>
          </div>
          <div class="field">
            <label for="admin-date-fmt">Default date format</label>
            <select id="admin-date-fmt" bind:value={settings.default_date_format}>
              <option value="YYYY-MM-DD">YYYY-MM-DD</option>
              <option value="DD/MM/YYYY">DD/MM/YYYY</option>
              <option value="MM/DD/YYYY">MM/DD/YYYY</option>
            </select>
          </div>
          <div class="field">
            <span class="label">Default callbook lookup order</span>
            <CallbookOrderList bind:order={settings.callbook_order} />
            <span class="field-hint">Drag rows or use Up/Down to set lookup priority. Users can override this in Preferences.</span>
          </div>
          <div class="field">
            <label for="admin-callbook-ttl">Callbook cache TTL (seconds, 0 disables)</label>
            <input id="admin-callbook-ttl" type="number" min="0" max="2592000" bind:value={settings.callbook_cache_ttl_sec} />
          </div>
        </div>

        <div class="border-t border-[var(--border-muted)] pt-4">
          <h3 class="text-xs font-semibold text-[var(--text-secondary)] mb-3">Feature toggles</h3>
          <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" bind:checked={settings.enable_club_stations} />
              <span>Enable club station logbooks</span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" bind:checked={settings.enable_dcl} />
              <span>Enable DARC DCL interface</span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" bind:checked={settings.enable_eqsl_massdownload} />
              <span>Enable eQSL mass card download</span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" bind:checked={settings.enable_version_check} />
              <span>Check for newer Signal Book releases</span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" bind:checked={settings.enable_oqrs} />
              <span>Enable public OQRS</span>
            </label>
          </div>
        </div>

        <div class="flex justify-end">
          <button type="submit" class="btn btn-primary" disabled={saving}>
            {saving ? 'Saving...' : 'Save changes'}
          </button>
        </div>
      </div>
    </form>

  {:else if activeTab === 'appearance'}
    <form class="card" onsubmit={saveSettings}>
      <div class="card-header">
        <h2 class="text-sm font-semibold">Instance appearance & color palettes</h2>
      </div>
      <div class="card-body space-y-5">
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
          {#each PALETTE_OPTIONS as p}
            <button
              type="button"
              class="text-left p-3 rounded-md border transition-colors cursor-pointer {settings.default_palette === p.id ? 'border-[var(--accent)] bg-[var(--bg-subtle)]' : 'border-[var(--border-default)] bg-[var(--bg-surface)]'}"
              onclick={() => (settings.default_palette = p.id)}
            >
              <div class="flex items-center justify-between mb-2">
                <span class="font-semibold text-sm">{p.name}</span>
                {#if settings.default_palette === p.id}
                  <span class="badge badge-confirmed">Default</span>
                {/if}
              </div>
              <div class="flex gap-1.5 mb-2">
                {#each p.swatches as hex}
                  <span class="w-5 h-5 rounded-sm border border-black/15" style="background:{hex}"></span>
                {/each}
              </div>
              <p class="text-xs text-[var(--text-secondary)]">{p.summary}</p>
            </button>
          {/each}
        </div>

        <div class="grid grid-cols-1 md:grid-cols-2 gap-3 border-t border-[var(--border-muted)] pt-4">
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" bind:checked={settings.show_dashboard_map} />
            <span>Show QSO map on dashboard by default</span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" bind:checked={settings.enable_public_maps} />
            <span>Allow public logbook maps</span>
          </label>
        </div>

        <div class="flex justify-end">
          <button type="submit" class="btn btn-primary" disabled={saving}>
            {saving ? 'Saving...' : 'Save appearance'}
          </button>
        </div>
      </div>
    </form>

  {:else if activeTab === 'email'}
    <form class="card" onsubmit={saveSettings}>
      <div class="card-header">
        <h2 class="text-sm font-semibold">SMTP email configuration</h2>
      </div>
      <div class="card-body space-y-4">
        <label class="flex items-center gap-2 text-sm">
          <input type="checkbox" bind:checked={settings.email_enabled} />
          <span>Enable outgoing email notifications</span>
        </label>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div class="field">
            <label for="smtp-host">SMTP host</label>
            <input id="smtp-host" type="text" bind:value={settings.smtp_host} placeholder="smtp.example.com" />
          </div>
          <div class="field">
            <label for="smtp-port">SMTP port</label>
            <input id="smtp-port" type="number" min="1" max="65535" bind:value={settings.smtp_port} />
          </div>
          <div class="field">
            <label for="smtp-enc">Encryption</label>
            <select id="smtp-enc" bind:value={settings.smtp_encryption}>
              <option value="starttls">STARTTLS (port 587)</option>
              <option value="tls">Implicit TLS (port 465)</option>
              <option value="none">None (unencrypted)</option>
            </select>
          </div>
          <div class="field">
            <label for="smtp-user">SMTP username</label>
            <input id="smtp-user" type="text" bind:value={settings.smtp_username} autocomplete="off" />
          </div>
          <div class="field">
            <label for="smtp-pass">SMTP password</label>
            <input
              id="smtp-pass"
              type="password"
              bind:value={settings.smtp_password}
              placeholder={settings.smtp_password_set ? 'Saved (leave blank to keep)' : 'Enter SMTP password'}
              autocomplete="new-password"
            />
            <span class="field-hint">Stored encrypted at rest via envelope encryption.</span>
          </div>
          <div class="field">
            <label for="email-from-name">Sender name</label>
            <input id="email-from-name" type="text" bind:value={settings.email_from_name} />
          </div>
          <div class="field md:col-span-2">
            <label for="email-from-addr">Sender address</label>
            <input id="email-from-addr" type="email" bind:value={settings.email_from_address} placeholder="signalbook@example.com" />
          </div>
        </div>

        <div class="flex flex-wrap items-end justify-between gap-3 border-t border-[var(--border-muted)] pt-4">
          <div class="flex flex-wrap items-end gap-2">
            <div class="field">
              <label for="test-email-to">Send test email to (blank = your admin email)</label>
              <input id="test-email-to" type="email" bind:value={testEmailTo} placeholder="admin@example.com" />
            </div>
            <button type="button" class="btn" disabled={testingEmail} onclick={handleSendTestEmail}>
              {testingEmail ? 'Sending...' : 'Send test email'}
            </button>
          </div>
          <button type="submit" class="btn btn-primary" disabled={saving}>
            {saving ? 'Saving...' : 'Save email settings'}
          </button>
        </div>
      </div>
    </form>

  {:else if activeTab === 'maptiles'}
    <form class="card" onsubmit={saveSettings}>
      <div class="card-header">
        <h2 class="text-sm font-semibold">Map tile server</h2>
      </div>
      <div class="card-body space-y-4">
        <div class="field">
          <label for="map-tile-url">Tile URL template</label>
          <input id="map-tile-url" type="url" class="mono" bind:value={settings.map_tile_url} />
          <span class="field-hint">Supports {'{s}'}, {'{z}'}, {'{x}'}, {'{y}'} placeholders.</span>
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div class="field">
            <label for="map-subdomains">Subdomains</label>
            <input id="map-subdomains" type="text" class="mono" bind:value={settings.map_subdomains} placeholder="abc" />
          </div>
          <div class="field">
            <label for="map-attr">Attribution text</label>
            <input id="map-attr" type="text" bind:value={settings.map_attribution} />
          </div>
        </div>
        <div class="flex flex-wrap justify-between gap-2">
          <button type="button" class="btn" disabled={saving} onclick={handleResetMapTiles}>
            Reset to defaults
          </button>
          <button type="submit" class="btn btn-primary" disabled={saving}>
            {saving ? 'Saving...' : 'Save map tiles'}
          </button>
        </div>
      </div>
    </form>

  {:else if activeTab === 'dxcluster'}
    <form class="card" onsubmit={saveSettings}>
      <div class="card-header">
        <h2 class="text-sm font-semibold">DXCluster settings</h2>
      </div>
      <div class="card-body space-y-4">
        <p class="text-xs text-[var(--text-secondary)]">
          Stored instance-wide and ready for the DX cluster integration.
        </p>
        <div class="field">
          <label for="dxcache-url">DXCluster cache API URL</label>
          <input id="dxcache-url" type="url" class="mono" bind:value={settings.dxcache_url} placeholder="https://dxc.example.com" />
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div class="field">
            <label for="dx-maxage">Maximum spot age (minutes)</label>
            <input id="dx-maxage" type="number" min="1" max="1440" bind:value={settings.dxcluster_maxage} />
          </div>
          <div class="field">
            <label for="dx-decont">Default DE continent</label>
            <select id="dx-decont" bind:value={settings.dxcluster_decont}>
              {#each CONTINENTS as c}
                <option value={c}>{c}</option>
              {/each}
            </select>
          </div>
        </div>
        <div class="flex justify-end">
          <button type="submit" class="btn btn-primary" disabled={saving}>
            {saving ? 'Saving...' : 'Save DXCluster settings'}
          </button>
        </div>
      </div>
    </form>

  {:else if activeTab === 'hon'}
    <form class="card" onsubmit={saveSettings}>
      <div class="card-header">
        <h2 class="text-sm font-semibold">Hams of Note feed</h2>
      </div>
      <div class="card-body space-y-4">
        <div class="field">
          <label for="hon-url">Feed URL</label>
          <input id="hon-url" type="url" class="mono" bind:value={settings.hams_of_note_url} />
          <span class="field-hint">Default: https://ham2k.com/data/hams-of-note.txt. Used by the weekly refdata worker.</span>
        </div>
        <div class="flex justify-end">
          <button type="submit" class="btn btn-primary" disabled={saving}>
            {saving ? 'Saving...' : 'Save feed URL'}
          </button>
        </div>
      </div>
    </form>

  {:else if activeTab === 'users'}
    <div class="space-y-4">
      <div class="card">
        <div class="card-header">
          <h2 class="text-sm font-semibold">User accounts ({users.length})</h2>
        </div>
        <div class="overflow-x-auto">
          <table class="data-table">
            <thead>
              <tr>
                <th>Username</th>
                <th>Callsign</th>
                <th>Email</th>
                <th>Role</th>
                <th>Status</th>
                <th class="text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {#each users as u}
                <tr>
                  <td class="font-medium">{u.username}</td>
                  <td class="mono">{u.active_callsign}</td>
                  <td class="text-xs">{u.email}</td>
                  <td>
                    <span class="badge {u.is_admin ? 'badge-confirmed' : 'badge-unworked'}">
                      {u.is_admin ? 'Admin' : 'Operator'}
                    </span>
                  </td>
                  <td>
                    {#if u.invite_pending}
                      <span class="badge badge-queued">Invited (pending)</span>
                    {:else if u.disabled}
                      <span class="badge badge-alert">Disabled</span>
                    {:else if u.locked_until}
                      <span class="badge badge-worked">Locked ({u.failed_login_count})</span>
                    {:else}
                      <span class="badge badge-confirmed">Active</span>
                    {/if}
                  </td>
                  <td class="text-right">
                    <div class="inline-flex flex-wrap gap-1 justify-end">
                      {#if u.invite_pending}
                        <button type="button" class="btn btn-sm" onclick={() => handleResendInvite(u)}>
                          <Send class="w-3.5 h-3.5" aria-hidden="true" />
                          <span>Resend invite</span>
                        </button>
                      {:else}
                        {#if u.locked_until || u.failed_login_count > 0}
                          <button type="button" class="btn btn-sm" onclick={() => handleUnlockUser(u)}>
                            <LockOpen class="w-3.5 h-3.5" aria-hidden="true" />
                            <span>Unlock</span>
                          </button>
                        {/if}
                        <button
                          type="button"
                          class="btn btn-sm btn-icon-sm"
                          title={`Edit ${u.username}`}
                          aria-label={`Edit ${u.username}`}
                          onclick={() => openEditUser(u)}
                        >
                          <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
                        </button>
                      {/if}
                      <button
                        type="button"
                        class="btn btn-sm btn-danger btn-icon-sm"
                        disabled={isProtectedAdmin(u)}
                        title={isProtectedAdmin(u) ? 'Cannot delete your own account or the only active administrator' : `Delete ${u.username}`}
                        aria-label={`Delete ${u.username}`}
                        onclick={() => handleDeleteUser(u)}
                      >
                        <Trash2 class="w-3.5 h-3.5" aria-hidden="true" />
                      </button>
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>

      <form class="card" onsubmit={handleCreateUser}>
        <div class="card-header">
          <h2 class="text-sm font-semibold">Create or invite user</h2>
        </div>
        <div class="card-body space-y-4">
          <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
            <div class="field">
              <label for="new-u-name">Username</label>
              <input id="new-u-name" type="text" required bind:value={newUsername} />
            </div>
            <div class="field">
              <label for="new-u-call">Callsign</label>
              <input id="new-u-call" type="text" class="mono uppercase" required bind:value={newCallsign} />
            </div>
            <div class="field">
              <label for="new-u-email">Email</label>
              <input id="new-u-email" type="email" required bind:value={newEmail} />
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-5">
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" bind:checked={newSendInvite} />
              <span>Send invite email so user sets their own password</span>
            </label>
            <label class="flex items-center gap-2 text-sm">
              <input type="checkbox" bind:checked={newIsAdmin} />
              <span>Administrator</span>
            </label>
          </div>
          {#if !newSendInvite}
            <div class="field max-w-sm">
              <label for="new-u-pass">Initial password</label>
              <input id="new-u-pass" type="password" required minlength="8" bind:value={newPassword} />
            </div>
          {/if}
          <div class="flex justify-end">
            <button type="submit" class="btn btn-primary" disabled={saving}>
              {newSendInvite ? 'Create & send invite' : 'Create user'}
            </button>
          </div>
        </div>
      </form>
    </div>

  {:else if activeTab === 'modes-contests'}
    <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
      <div class="card">
        <div class="card-header flex items-center justify-between gap-2">
          <h2 class="text-sm font-semibold">ADIF modes ({modes.length})</h2>
          <button type="button" class="btn btn-sm btn-primary" disabled={saving} onclick={handleSaveModes}>
            Save modes
          </button>
        </div>
        <div class="card-body space-y-3">
          <input type="search" class="input" bind:value={modeFilter} placeholder="Filter modes (FT8, SSB, CW...)" />
          <div class="max-h-96 overflow-y-auto border border-[var(--border-muted)] rounded-md divide-y divide-[var(--border-muted)]">
            {#each filteredModes as m}
              <label class="flex items-center justify-between px-3 py-1.5 text-sm hover:bg-[var(--bg-subtle)] cursor-pointer">
                <span class="mono">
                  {m.mode}{#if m.submode} <span class="text-[var(--text-secondary)]">/ {m.submode}</span>{/if}
                </span>
                <input type="checkbox" bind:checked={m.enabled} />
              </label>
            {/each}
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <h2 class="text-sm font-semibold">Contests ({contests.length})</h2>
        </div>
        <div class="card-body space-y-4">
          <form class="flex flex-wrap items-end gap-2" onsubmit={handleAddContest}>
            <div class="field w-36">
              <label for="contest-adif">ADIF ID</label>
              <input id="contest-adif" type="text" class="mono uppercase" required bind:value={newContestAdifId} placeholder="CQ-WW-CW" />
            </div>
            <div class="field flex-1 min-w-40">
              <label for="contest-name">Contest name</label>
              <input id="contest-name" type="text" required bind:value={newContestName} placeholder="CQ World Wide CW" />
            </div>
            <button type="submit" class="btn btn-primary" disabled={saving}>Add</button>
          </form>

          <div class="max-h-96 overflow-y-auto border border-[var(--border-muted)] rounded-md divide-y divide-[var(--border-muted)]">
            {#each contests as c}
              <div class="flex items-center justify-between gap-2 px-3 py-2 text-sm">
                <div>
                  <span class="font-medium">{c.name}</span>
                  <span class="mono text-xs text-[var(--text-secondary)] ml-2">{c.adif_id}</span>
                </div>
                <div class="flex items-center gap-1.5">
                  <button type="button" class="btn btn-sm" onclick={() => handleToggleContest(c)}>
                    {c.enabled ? 'Enabled' : 'Disabled'}
                  </button>
                  <button
                    type="button"
                    class="btn btn-sm btn-danger btn-icon-sm"
                    title={`Delete ${c.name}`}
                    aria-label={`Delete ${c.name}`}
                    onclick={() => handleDeleteContest(c)}
                  >
                    <Trash2 class="w-3.5 h-3.5" aria-hidden="true" />
                  </button>
                </div>
              </div>
            {/each}
          </div>
        </div>
      </div>
    </div>

  {:else if activeTab === 'tasks'}
    <SystemTasks {displayPrefs} />
  {/if}
</div>

<dialog
  bind:this={editUserDialogEl}
  class="p-0 rounded-lg border border-border bg-surface text-ink shadow-[var(--shadow-lg)] w-full max-w-md backdrop:bg-[var(--overlay-backdrop)]"
  onclose={() => {
    editingUser = null;
    editPassword = '';
    editError = '';
  }}
>
  {#if editingUser}
    {@const lockedRole = isProtectedAdmin(editingUser)}
    <form class="flex flex-col" onsubmit={handleSaveEditUser}>
      <div class="card-header">
        <div>
          <h2 class="card-title">Edit user: {editingUser.username}</h2>
          <p class="card-subtitle mono">{editingUser.active_callsign} ({editingUser.email})</p>
        </div>
        <button type="button" class="btn btn-sm" onclick={closeEditUser}>Close</button>
      </div>
      <div class="card-body space-y-4">
        {#if editError}
          <div class="alert alert-error" role="alert">{editError}</div>
        {/if}

        <div class="field">
          <label for="edit-u-role">User level</label>
          <select
            id="edit-u-role"
            class="select"
            value={editIsAdmin ? 'admin' : 'operator'}
            disabled={lockedRole}
            onchange={(e) => (editIsAdmin = e.currentTarget.value === 'admin')}
          >
            <option value="operator">Operator</option>
            <option value="admin">Administrator</option>
          </select>
          {#if lockedRole}
            <span class="field-hint">
              Cannot change the role of your own account or the only active administrator.
            </span>
          {/if}
        </div>

        <label class="flex items-center gap-2 text-sm">
          <input type="checkbox" bind:checked={editDisabled} disabled={lockedRole} />
          <span>Disable account</span>
        </label>

        <div class="field">
          <label for="edit-u-pass">Reset password (optional)</label>
          <input
            id="edit-u-pass"
            type="password"
            class="input"
            minlength="8"
            bind:value={editPassword}
            placeholder="Leave blank to keep current password"
            autocomplete="new-password"
          />
        </div>
      </div>
      <div class="card-footer">
        <button type="button" class="btn" onclick={closeEditUser}>Cancel</button>
        <button type="submit" class="btn btn-primary" disabled={saving}>
          {saving ? 'Saving...' : 'Save changes'}
        </button>
      </div>
    </form>
  {/if}
</dialog>
