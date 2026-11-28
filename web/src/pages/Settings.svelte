<script>
  import { api, ApiError } from '../lib/api.js';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    bootstrap = null,
    activeLogbook = null,
    onRefresh = null
  } = $props();

  const TIMEZONES = [
    'UTC',
    'America/New_York',
    'America/Chicago',
    'America/Denver',
    'America/Los_Angeles',
    'America/Anchorage',
    'Pacific/Honolulu',
    'Europe/London',
    'Europe/Berlin',
    'Asia/Tokyo',
    'Australia/Sydney'
  ];

  const ROLE_BADGE_MAP = {
    officer: { variant: 'confirmed', label: 'Officer' },
    editor: { variant: 'queued', label: 'Editor' },
    operator: { variant: 'worked', label: 'Operator' },
    viewer: { variant: 'unworked', label: 'Viewer' }
  };

  let activeTab = $state('profile'); // 'profile' | 'api-keys' | 'logbooks' | 'locations' | 'providers'

  // Section feedback
  let savingSection = $state('');
  let sectionMessage = $state('');
  let sectionError = $state('');

  // Profile & Callsigns state
  let username = $state('');
  let activeCallsign = $state('');
  let email = $state('');
  let timezone = $state('UTC');
  let currentPassword = $state('');
  let newPassword = $state('');
  let callsignsList = $state([]);
  let newCallsign = $state('');
  let newCallsignActive = $state(false);

  // API Keys state
  let apiKeys = $state([]);
  let apiKeysLoading = $state(false);
  let apiKeysLoaded = $state(false);
  let newKeyName = $state('');
  let newKeyScopes = $state('read,write');
  let newKeyExpires = $state('');
  let createdRawKey = $state('');
  let revokingKeyId = $state('');

  // Logbooks & Club Roles state
  let logbooksList = $state([]);
  let newLogbookName = $state('');
  let newLogbookCallsign = $state('');
  let newLogbookKind = $state('personal');
  let newLogbookDescription = $state('');

  // Station Locations state
  let locationsLogbookId = $state('');
  let locationsList = $state([]);
  let selectedLocationId = $state('');
  let creatingLocation = $state(false);
  let locName = $state('');
  let locCallsign = $state('');
  let locGrid = $state('');
  let locDxcc = $state('');
  let locCqZone = $state('');
  let locItuZone = $state('');
  let locState = $state('');
  let locCounty = $state('');
  let locIota = $state('');
  let locSota = $state('');
  let locPota = $state('');
  let locWwff = $state('');
  let locPowerWatts = $state('');
  let locIsDefault = $state(false);
  let showReapplyConfirm = $state(false);
  let reapplyConfirmed = $state(false);

  // Sync Providers (Account-scoped) state
  let lotwDownloadEnabled = $state(true);
  let lotwUsername = $state('KF0ACN');
  let lotwPassword = $state('');
  let clublogEmail = $state('kf0acn@example.org');
  let clublogCallsign = $state('KF0ACN');
  let clublogPassword = $state('');
  let eqslUsername = $state('KF0ACN');
  let eqslPassword = $state('');
  let eqslPullCards = $state(true);
  let callbookProvider = $state('qrz'); // 'qrz' | 'hamqth'
  let callbookUsername = $state('KF0ACN');
  let callbookPassword = $state('');
  let callookFallback = $state(true);

  // LoTW Certificate Lifecycle (Callsign-scoped) state
  let p12FileName = $state('');
  let p12Passphrase = $state('');
  let tq6FileName = $state('');
  let showRenewalConfirm = $state(false);
  let renewalAcknowledged = $state(false);

  const certExpiryDate = '2027-04-15T23:59:59Z';
  let certDaysRemaining = $derived.by(() => {
    const diffMs = new Date(certExpiryDate).getTime() - Date.now();
    return Math.max(0, Math.ceil(diffMs / 86400000));
  });
  let certVariant = $derived(
    certDaysRemaining <= 30 ? 'alert' : certDaysRemaining <= 90 ? 'worked' : 'confirmed'
  );

  let selectedLocationsLogbook = $derived(
    logbooksList.find((lb) => String(lb.id) === String(locationsLogbookId)) ||
      activeLogbook ||
      logbooksList[0] ||
      null
  );

  let scopedLocations = $derived.by(() => {
    if (!selectedLocationsLogbook?.id) return locationsList;
    if (Array.isArray(selectedLocationsLogbook.locations) && selectedLocationsLogbook.locations.length > 0) {
      return selectedLocationsLogbook.locations;
    }
    return locationsList.filter(
      (loc) => String(loc.logbook_id) === String(selectedLocationsLogbook.id)
    );
  });

  // Sync local state from bootstrap prop
  $effect(() => {
    if (!bootstrap) return;
    const user = bootstrap.user || bootstrap.operator;
    if (user) {
      username = user.username || '';
      activeCallsign = user.active_callsign || user.callsign || '';
      email = user.email || '';
      timezone = user.timezone || 'UTC';
    }
    if (Array.isArray(bootstrap.callsigns)) {
      callsignsList = bootstrap.callsigns;
    } else if (Array.isArray(bootstrap.operator?.prior_callsigns)) {
      callsignsList = bootstrap.operator.prior_callsigns.map((c) => ({
        id: c,
        callsign: c,
        is_active: false
      }));
    }
    if (Array.isArray(bootstrap.logbooks)) {
      logbooksList = bootstrap.logbooks;
      if (
        logbooksList.length > 0 &&
        !logbooksList.some((lb) => String(lb.id) === String(locationsLogbookId))
      ) {
        locationsLogbookId = String(activeLogbook?.id || logbooksList[0].id);
      }
    }
    const locs = Array.isArray(bootstrap.locations)
      ? bootstrap.locations
      : Array.isArray(bootstrap.station_locations)
        ? bootstrap.station_locations
        : [];
    locationsList = locs;
  });

  $effect(() => {
    if (creatingLocation) return;
    if (scopedLocations.length === 0) {
      selectedLocationId = '';
      return;
    }
    if (!scopedLocations.some((loc) => String(loc.id) === String(selectedLocationId))) {
      populateLocationForm(scopedLocations[0]);
    }
  });

  $effect(() => {
    if (activeTab === 'api-keys' && !apiKeysLoaded && !apiKeysLoading) {
      loadApiKeys();
    }
  });

  function clearFeedback() {
    sectionMessage = '';
    sectionError = '';
  }

  function switchTab(nextTab) {
    activeTab = nextTab;
    clearFeedback();
  }

  function populateLocationForm(loc) {
    creatingLocation = false;
    selectedLocationId = String(loc.id);
    locName = loc.name || '';
    locCallsign = loc.station_callsign || '';
    locGrid = loc.gridsquare || loc.my_gridsquare || '';
    locDxcc = loc.dxcc || loc.my_dxcc ? String(loc.dxcc ?? loc.my_dxcc) : '';
    locCqZone = loc.cq_zone ? String(loc.cq_zone) : '';
    locItuZone = loc.itu_zone ? String(loc.itu_zone) : '';
    locState = loc.state || loc.my_state || '';
    locCounty = loc.county || loc.my_county || '';
    locIota = loc.iota || loc.my_iota || '';
    locSota = loc.sota_ref || loc.my_sota_ref || '';
    locPota = loc.pota_ref || loc.my_pota_ref || '';
    locWwff = loc.wwff_ref || loc.my_wwff_ref || '';
    locPowerWatts = loc.power_watts ? String(loc.power_watts) : '';
    locIsDefault = Boolean(loc.is_default);
    showReapplyConfirm = false;
    reapplyConfirmed = false;
  }

  function selectLocation(loc) {
    populateLocationForm(loc);
    clearFeedback();
  }

  function startNewLocation() {
    creatingLocation = true;
    selectedLocationId = '';
    locName = '';
    locCallsign = selectedLocationsLogbook?.callsign || activeCallsign || '';
    locGrid = '';
    locDxcc = '';
    locCqZone = '';
    locItuZone = '';
    locState = '';
    locCounty = '';
    locIota = '';
    locSota = '';
    locPota = '';
    locWwff = '';
    locPowerWatts = '';
    locIsDefault = scopedLocations.length === 0;
    showReapplyConfirm = false;
    reapplyConfirmed = false;
    clearFeedback();
  }

  function roleMeta(role) {
    const key = String(role || 'viewer').toLowerCase();
    return ROLE_BADGE_MAP[key] || { variant: 'unworked', label: role || 'Viewer' };
  }

  async function refreshParent() {
    if (typeof onRefresh === 'function') {
      await onRefresh();
    }
  }

  async function saveDemoSettings(section, payload, onSuccess) {
    clearFeedback();
    savingSection = section;
    try {
      const res = await api.post(`/demo/settings/${encodeURIComponent(section)}`, payload);
      sectionMessage = res?.message || 'Settings saved.';
      if (onSuccess) onSuccess(res);
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not save settings. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleSaveProfile(event) {
    event.preventDefault();
    clearFeedback();
    const cleanedCall = activeCallsign.trim().toUpperCase();
    const cleanedEmail = email.trim();
    if (!cleanedCall) {
      sectionError = 'Active operator callsign is required.';
      return;
    }
    if (!cleanedEmail) {
      sectionError = 'Email address is required.';
      return;
    }
    if (newPassword && !currentPassword) {
      sectionError = 'Enter your current password to set a new password.';
      return;
    }

    activeCallsign = cleanedCall;
    savingSection = 'profile';
    try {
      const payload = {
        email: cleanedEmail,
        timezone,
        active_callsign: cleanedCall
      };
      if (newPassword) {
        payload.current_password = currentPassword;
        payload.new_password = newPassword;
      }
      await api.put('/me', payload);
      currentPassword = '';
      newPassword = '';
      sectionMessage = 'Operator profile updated.';
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not update your profile. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleAddCallsign(event) {
    event?.preventDefault();
    clearFeedback();
    const cleaned = newCallsign.trim().toUpperCase();
    if (!cleaned) {
      sectionError = 'Enter a callsign to add.';
      return;
    }

    savingSection = 'callsigns';
    try {
      const res = await api.post('/me/callsigns', {
        callsign: cleaned,
        is_active: newCallsignActive
      });
      if (Array.isArray(res?.callsigns)) {
        callsignsList = res.callsigns;
      }
      if (newCallsignActive) {
        activeCallsign = cleaned;
      }
      newCallsign = '';
      newCallsignActive = false;
      sectionMessage = `Saved callsign ${cleaned}.`;
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not add callsign. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleActivateCallsign(callsign) {
    clearFeedback();
    savingSection = 'callsigns';
    try {
      const res = await api.post('/me/callsigns', {
        callsign,
        is_active: true
      });
      if (Array.isArray(res?.callsigns)) {
        callsignsList = res.callsigns;
      }
      activeCallsign = callsign;
      sectionMessage = `Active callsign switched to ${callsign}.`;
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not activate callsign. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function loadApiKeys() {
    apiKeysLoading = true;
    try {
      const res = await api.get('/api-keys');
      apiKeys = Array.isArray(res?.api_keys) ? res.api_keys : [];
      apiKeysLoaded = true;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not load API keys. Try again.';
    } finally {
      apiKeysLoading = false;
    }
  }

  async function handleCreateApiKey(event) {
    event.preventDefault();
    clearFeedback();
    createdRawKey = '';

    const name = newKeyName.trim();
    if (!name) {
      sectionError = 'Enter a descriptive name for the API key.';
      return;
    }

    const payload = {
      name,
      scopes: newKeyScopes.trim() || 'read,write'
    };
    if (newKeyExpires) {
      payload.expires_at = `${newKeyExpires}T23:59:59Z`;
    }

    savingSection = 'api-keys';
    try {
      const res = await api.post('/api-keys', payload);
      if (res?.api_key) {
        apiKeys = [res.api_key, ...apiKeys];
      }
      if (res?.key) {
        createdRawKey = res.key;
      }
      newKeyName = '';
      newKeyExpires = '';
      sectionMessage = `Created API key "${name}". Copy the token now; it will not be shown again.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not create API key. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleDeleteApiKey(key) {
    clearFeedback();
    revokingKeyId = key.id;
    try {
      await api.delete(`/api-keys/${encodeURIComponent(key.id)}`);
      apiKeys = apiKeys.filter((item) => item.id !== key.id);
      sectionMessage = `Revoked API key "${key.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not revoke API key. Try again.';
    } finally {
      revokingKeyId = '';
    }
  }

  async function handleCreateLogbook(event) {
    event.preventDefault();
    clearFeedback();
    const name = newLogbookName.trim();
    const call = newLogbookCallsign.trim().toUpperCase();
    if (!name || !call) {
      sectionError = 'Enter both a logbook name and a station callsign.';
      return;
    }

    savingSection = 'logbooks';
    try {
      const res = await api.post('/logbooks', {
        name,
        callsign: call,
        is_club: newLogbookKind === 'club',
        description: newLogbookDescription.trim()
      });
      if (res?.logbook) {
        const created = {
          ...res.logbook,
          station_callsign: res.logbook.callsign,
          kind: res.logbook.is_club ? 'club' : 'personal',
          role: res.role || 'officer',
          locations: Array.isArray(res.locations) ? res.locations : []
        };
        logbooksList = [...logbooksList, created];
      }
      newLogbookName = '';
      newLogbookCallsign = '';
      newLogbookKind = 'personal';
      newLogbookDescription = '';
      sectionMessage = `Created logbook "${name}" (${call}).`;
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not create logbook. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleSaveLocation(event) {
    event.preventDefault();
    clearFeedback();
    const lbId = selectedLocationsLogbook?.id;
    if (!lbId) {
      sectionError = 'Select a logbook before saving a station location.';
      return;
    }
    if (!locName.trim() || !locCallsign.trim()) {
      sectionError = 'Location name and station callsign are required.';
      return;
    }

    const payload = {
      name: locName.trim(),
      station_callsign: locCallsign.trim().toUpperCase(),
      gridsquare: locGrid.trim().toUpperCase(),
      dxcc: Number(locDxcc) || 0,
      cq_zone: Number(locCqZone) || 0,
      itu_zone: Number(locItuZone) || 0,
      state: locState.trim().toUpperCase(),
      county: locCounty.trim(),
      iota: locIota.trim().toUpperCase(),
      sota_ref: locSota.trim().toUpperCase(),
      pota_ref: locPota.trim().toUpperCase(),
      wwff_ref: locWwff.trim().toUpperCase(),
      power_watts: Number(locPowerWatts) || 0,
      is_default: locIsDefault
    };

    savingSection = 'locations';
    try {
      if (creatingLocation || !selectedLocationId) {
        const res = await api.post(
          `/logbooks/${encodeURIComponent(lbId)}/locations`,
          payload
        );
        const created = res?.location;
        if (created) {
          creatingLocation = false;
          selectedLocationId = String(created.id);
        }
        sectionMessage = `Created station location "${payload.name}".`;
      } else {
        await api.put(
          `/logbooks/${encodeURIComponent(lbId)}/locations/${encodeURIComponent(selectedLocationId)}`,
          payload
        );
        sectionMessage = `Updated station location "${payload.name}".`;
      }
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not save station location. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleReapplyLocation() {
    clearFeedback();
    const lbId = selectedLocationsLogbook?.id;
    if (!reapplyConfirmed || !selectedLocationId || !lbId) {
      sectionError = 'Confirm that you want to update historical QSO snapshots before proceeding.';
      return;
    }

    savingSection = 'locations';
    try {
      const res = await api.post(
        `/logbooks/${encodeURIComponent(lbId)}/locations/${encodeURIComponent(selectedLocationId)}/reapply`
      );
      const count = res?.updated ?? 0;
      showReapplyConfirm = false;
      reapplyConfirmed = false;
      sectionMessage = `Reapplied station location snapshot to ${count} existing ${count === 1 ? 'QSO' : 'QSOs'}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not reapply station location. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleSaveProviders(event) {
    event.preventDefault();
    await saveDemoSettings('providers', {
      lotw_download: {
        enabled: lotwDownloadEnabled,
        username: lotwUsername.trim(),
        password_updated: Boolean(lotwPassword)
      },
      clublog: {
        email: clublogEmail.trim(),
        callsign: clublogCallsign.trim().toUpperCase(),
        password_updated: Boolean(clublogPassword)
      },
      eqsl: {
        username: eqslUsername.trim(),
        pull_card_images: eqslPullCards,
        password_updated: Boolean(eqslPassword)
      },
      callbook: {
        provider: callbookProvider,
        username: callbookUsername.trim(),
        password_updated: Boolean(callbookPassword),
        callook_fallback: callookFallback
      }
    });
  }

  async function handleUploadP12(event) {
    event.preventDefault();
    if (!p12FileName) {
      sectionError = 'Choose a .p12 callsign certificate exported from TQSL.';
      return;
    }
    await saveDemoSettings('lotw-cert', {
      action: 'upload_p12',
      callsign: activeCallsign,
      filename: p12FileName,
      has_passphrase: Boolean(p12Passphrase)
    });
  }

  async function handleUploadTq6(event) {
    event.preventDefault();
    if (!tq6FileName) {
      sectionError = 'Choose the .tq6 file received from ARRL.';
      return;
    }
    await saveDemoSettings('lotw-cert', {
      action: 'upload_tq6',
      callsign: activeCallsign,
      filename: tq6FileName
    });
  }

  async function handleRequestRenewal() {
    if (!renewalAcknowledged) {
      sectionError = 'Acknowledge that requesting a renewal immediately invalidates your current certificate.';
      return;
    }
    await saveDemoSettings(
      'lotw-cert',
      {
        action: 'request_renewal_tq5',
        callsign: activeCallsign
      },
      () => {
        showRenewalConfirm = false;
        renewalAcknowledged = false;
      }
    );
  }

  function formatIsoDate(iso) {
    if (!iso) return 'Never';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    return `${d.toISOString().slice(0, 10)} ${d.toISOString().slice(11, 16)}Z`;
  }
</script>

<div class="settings-wrap">
  <div class="tabs settings-tabs" role="tablist" aria-label="Settings sections">
    <button
      type="button"
      role="tab"
      id="settings-tab-profile"
      aria-selected={activeTab === 'profile'}
      aria-controls="settings-panel-profile"
      class="tab-btn"
      onclick={() => switchTab('profile')}
    >
      Profile & callsigns
    </button>
    <button
      type="button"
      role="tab"
      id="settings-tab-api-keys"
      aria-selected={activeTab === 'api-keys'}
      aria-controls="settings-panel-api-keys"
      class="tab-btn"
      onclick={() => switchTab('api-keys')}
    >
      API keys
    </button>
    <button
      type="button"
      role="tab"
      id="settings-tab-logbooks"
      aria-selected={activeTab === 'logbooks'}
      aria-controls="settings-panel-logbooks"
      class="tab-btn"
      onclick={() => switchTab('logbooks')}
    >
      Logbooks & club roles
    </button>
    <button
      type="button"
      role="tab"
      id="settings-tab-locations"
      aria-selected={activeTab === 'locations'}
      aria-controls="settings-panel-locations"
      class="tab-btn"
      onclick={() => switchTab('locations')}
    >
      Station locations
    </button>
    <button
      type="button"
      role="tab"
      id="settings-tab-providers"
      aria-selected={activeTab === 'providers'}
      aria-controls="settings-panel-providers"
      class="tab-btn"
      onclick={() => switchTab('providers')}
    >
      Sync providers & LoTW
    </button>
  </div>

  {#if sectionError}
    <div class="alert alert-error" role="alert">
      <span>{sectionError}</span>
    </div>
  {/if}

  {#if sectionMessage}
    <div class="alert alert-info" role="status" aria-live="polite">
      <span>{sectionMessage}</span>
    </div>
  {/if}

  {#if activeTab === 'profile'}
    <div
      id="settings-panel-profile"
      role="tabpanel"
      aria-labelledby="settings-tab-profile"
      class="split-stack"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Operator profile</h2>
            <p class="card-subtitle">
              Your active callsign is recorded as the operator on every QSO you log.
            </p>
          </div>
          {#if username}
            <StatusBadge variant="confirmed" label={username} />
          {/if}
        </div>

        <form class="card-body form-grid" onsubmit={handleSaveProfile} novalidate>
          <div class="form-row">
            <div class="field">
              <label for="profile-callsign">Active operator callsign</label>
              <input
                id="profile-callsign"
                type="text"
                class="input mono"
                bind:value={activeCallsign}
                required
              />
            </div>

            <div class="field">
              <label for="profile-email">Email address</label>
              <input
                id="profile-email"
                type="email"
                class="input"
                bind:value={email}
                required
              />
              <span class="field-hint">Encrypted at rest in the database.</span>
            </div>

            <div class="field">
              <label for="profile-timezone">Display time zone</label>
              <select id="profile-timezone" class="select mono" bind:value={timezone}>
                {#each TIMEZONES as tz}
                  <option value={tz}>{tz}</option>
                {/each}
              </select>
              <span class="field-hint">
                Database timestamps stay in UTC; conversion happens at display.
              </span>
            </div>
          </div>

          <div class="subdivider">
            <h3>Change password (optional)</h3>
          </div>

          <div class="form-row">
            <div class="field">
              <label for="profile-current-password">Current password</label>
              <input
                id="profile-current-password"
                type="password"
                class="input"
                autocomplete="current-password"
                bind:value={currentPassword}
              />
            </div>

            <div class="field">
              <label for="profile-new-password">New password</label>
              <input
                id="profile-new-password"
                type="password"
                class="input"
                autocomplete="new-password"
                bind:value={newPassword}
              />
              <span class="field-hint">At least 8 characters. Leave blank to keep current password.</span>
            </div>
          </div>

          <div class="form-actions">
            <button type="submit" class="btn btn-primary" disabled={savingSection === 'profile'}>
              {savingSection === 'profile' ? 'Saving...' : 'Save profile'}
            </button>
          </div>
        </form>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Callsign history</h2>
            <p class="card-subtitle">
              Track your active and prior personal callsigns.
            </p>
          </div>
        </div>

        <form class="card-body form-grid" onsubmit={handleAddCallsign} novalidate>
          <div class="prior-row">
            <input
              id="new-prior-callsign"
              type="text"
              class="input mono"
              aria-label="New callsign"
              bind:value={newCallsign}
              placeholder="Add callsign (for example N0QKG)"
            />
            <label class="checkbox-row">
              <input type="checkbox" bind:checked={newCallsignActive} />
              <span>Set as active</span>
            </label>
            <button type="submit" class="btn" disabled={savingSection === 'callsigns'}>
              {savingSection === 'callsigns' ? 'Saving...' : 'Add callsign'}
            </button>
          </div>

          {#if callsignsList.length > 0}
            <ul class="chip-list" aria-label="Recorded callsigns">
              {#each callsignsList as item (item.id || item.callsign)}
                <li class="call-chip">
                  <span class="mono">{item.callsign}</span>
                  {#if item.is_active}
                    <StatusBadge variant="confirmed" label="Active" />
                  {:else}
                    <button
                      type="button"
                      class="chip-action"
                      disabled={savingSection === 'callsigns'}
                      onclick={() => handleActivateCallsign(item.callsign)}
                    >
                      Make active
                    </button>
                  {/if}
                </li>
              {/each}
            </ul>
          {:else}
            <span class="field-hint">No callsigns recorded yet.</span>
          {/if}
        </form>
      </section>
    </div>
  {:else if activeTab === 'api-keys'}
    <div
      id="settings-panel-api-keys"
      role="tabpanel"
      aria-labelledby="settings-tab-api-keys"
      class="split-stack"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Create API key</h2>
            <p class="card-subtitle">
              Generate a scoped bearer token for CLI tools, scripts, or future remote station agents.
            </p>
          </div>
        </div>

        <form class="card-body form-grid" onsubmit={handleCreateApiKey} novalidate>
          {#if createdRawKey}
            <div class="alert alert-warning" role="status">
              <div class="form-grid" style="width: 100%;">
                <strong>Copy your new API key now</strong>
                <p>This token is hashed before storage and cannot be viewed again.</p>
                <code class="mono key-reveal">{createdRawKey}</code>
              </div>
            </div>
          {/if}

          <div class="form-row">
            <div class="field">
              <label for="api-key-name">Key name</label>
              <input
                id="api-key-name"
                type="text"
                class="input"
                bind:value={newKeyName}
                placeholder="Shack logger script"
                required
              />
            </div>

            <div class="field">
              <label for="api-key-scopes">Scopes</label>
              <input
                id="api-key-scopes"
                type="text"
                class="input mono"
                bind:value={newKeyScopes}
                placeholder="read,write"
              />
            </div>

            <div class="field">
              <label for="api-key-expires">Expiration date (UTC, optional)</label>
              <input
                id="api-key-expires"
                type="date"
                class="input mono"
                bind:value={newKeyExpires}
              />
            </div>
          </div>

          <div class="form-actions">
            <button type="submit" class="btn btn-primary" disabled={savingSection === 'api-keys'}>
              {savingSection === 'api-keys' ? 'Creating...' : 'Create API key'}
            </button>
          </div>
        </form>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Active API keys</h2>
            <p class="card-subtitle">Revoke keys that are no longer needed.</p>
          </div>
        </div>

        <div class="card-body">
          {#if apiKeysLoading}
            <p class="muted">Loading API keys...</p>
          {:else if apiKeys.length === 0}
            <p class="muted">No API keys created yet.</p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Scopes</th>
                    <th>Created</th>
                    <th>Last used</th>
                    <th>Expires</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each apiKeys as key (key.id)}
                    <tr>
                      <td><strong>{key.name}</strong></td>
                      <td class="mono">{key.scopes}</td>
                      <td class="mono">{formatIsoDate(key.created_at)}</td>
                      <td class="mono">{formatIsoDate(key.last_used_at)}</td>
                      <td class="mono">{key.expires_at ? formatIsoDate(key.expires_at) : 'Never'}</td>
                      <td>
                        <button
                          type="button"
                          class="btn btn-danger btn-sm"
                          disabled={revokingKeyId === key.id}
                          onclick={() => handleDeleteApiKey(key)}
                        >
                          {revokingKeyId === key.id ? 'Revoking...' : 'Revoke'}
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
    </div>
  {:else if activeTab === 'logbooks'}
    <div
      id="settings-panel-logbooks"
      role="tabpanel"
      aria-labelledby="settings-tab-logbooks"
      class="split-stack"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Personal and club logbooks</h2>
            <p class="card-subtitle">
              Each logbook is tied 1:1 to a station callsign and owns its QSOs, station locations, and member roles.
            </p>
          </div>
        </div>

        <div class="card-body">
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>Logbook</th>
                  <th>Station callsign</th>
                  <th>Type</th>
                  <th>Your role</th>
                  <th>Locations</th>
                </tr>
              </thead>
              <tbody>
                {#each logbooksList as lb (lb.id)}
                  {@const badge = roleMeta(lb.role)}
                  <tr>
                    <td>
                      <strong>{lb.name}</strong>
                      {#if lb.description}
                        <div class="muted">{lb.description}</div>
                      {/if}
                    </td>
                    <td><span class="callsign">{lb.callsign || lb.station_callsign}</span></td>
                    <td>{lb.is_club || lb.kind === 'club' ? 'Club station' : 'Personal'}</td>
                    <td>
                      <StatusBadge variant={badge.variant} label={badge.label} />
                    </td>
                    <td class="mono">{Array.isArray(lb.locations) ? lb.locations.length : 0}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Create logbook</h2>
            <p class="card-subtitle">
              Create a new personal logbook under your callsign or a shared club station logbook.
            </p>
          </div>
        </div>

        <form class="card-body form-grid" onsubmit={handleCreateLogbook} novalidate>
          <div class="form-row">
            <div class="field">
              <label for="new-lb-name">Logbook name</label>
              <input
                id="new-lb-name"
                type="text"
                class="input"
                bind:value={newLogbookName}
                placeholder="Portable POTA"
                required
              />
            </div>

            <div class="field">
              <label for="new-lb-call">Station callsign</label>
              <input
                id="new-lb-call"
                type="text"
                class="input mono"
                bind:value={newLogbookCallsign}
                placeholder="KF0ACN"
                required
              />
            </div>

            <div class="field">
              <label for="new-lb-kind">Ownership type</label>
              <select id="new-lb-kind" class="select" bind:value={newLogbookKind}>
                <option value="personal">Personal logbook</option>
                <option value="club">Club station logbook</option>
              </select>
            </div>
          </div>

          <div class="field">
            <label for="new-lb-desc">Description (optional)</label>
            <input
              id="new-lb-desc"
              type="text"
              class="input"
              bind:value={newLogbookDescription}
              placeholder="Portable activations and field operations"
            />
          </div>

          <div class="form-actions">
            <button type="submit" class="btn btn-primary" disabled={savingSection === 'logbooks'}>
              {savingSection === 'logbooks' ? 'Creating...' : 'Create logbook'}
            </button>
          </div>
        </form>
      </section>
    </div>
  {:else if activeTab === 'locations'}
    <div
      id="settings-panel-locations"
      role="tabpanel"
      aria-labelledby="settings-tab-locations"
      class="locations-grid"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Station locations</h2>
            <p class="card-subtitle">Select a location to edit or add a new operating site.</p>
          </div>
          <button type="button" class="btn btn-sm" onclick={startNewLocation}>
            New location
          </button>
        </div>

        <div class="card-body location-list">
          {#if logbooksList.length > 1}
            <div class="field">
              <label for="loc-logbook-select">Logbook</label>
              <select
                id="loc-logbook-select"
                class="select"
                bind:value={locationsLogbookId}
                onchange={() => {
                  creatingLocation = false;
                  selectedLocationId = '';
                }}
              >
                {#each logbooksList as lb}
                  <option value={String(lb.id)}>{lb.name} ({lb.callsign})</option>
                {/each}
              </select>
            </div>
          {/if}

          {#if scopedLocations.length === 0}
            <p class="muted">No station locations configured for this logbook yet.</p>
          {:else}
            {#each scopedLocations as loc (loc.id)}
              {@const g = loc.gridsquare || loc.my_gridsquare}
              {@const d = loc.dxcc ?? loc.my_dxcc}
              {@const st = loc.state || loc.my_state}
              {@const cty = loc.county || loc.my_county}
              {@const pota = loc.pota_ref || loc.my_pota_ref}
              {@const iota = loc.iota || loc.my_iota}
              <button
                type="button"
                class="location-item"
                class:selected={!creatingLocation && String(loc.id) === String(selectedLocationId)}
                onclick={() => selectLocation(loc)}
              >
                <div class="location-item-head">
                  <strong>{loc.name}{loc.is_default ? ' (Default)' : ''}</strong>
                  <span class="callsign">{loc.station_callsign}</span>
                </div>
                <div class="location-item-meta">
                  {#if g}
                    <span class="mono">{g}</span>
                  {/if}
                  {#if d}
                    <span>DXCC <span class="mono">{d}</span></span>
                  {/if}
                  {#if st}
                    <span>{st}{cty ? `, ${cty}` : ''}</span>
                  {/if}
                  {#if pota}
                    <span class="mono">POTA {pota}</span>
                  {/if}
                  {#if iota}
                    <span class="mono">IOTA {iota}</span>
                  {/if}
                </div>
              </button>
            {/each}
          {/if}
        </div>
      </section>

      <div class="split-stack">
        <section class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">
                {creatingLocation || !selectedLocationId ? 'New station location' : 'Location details'}
              </h2>
              <p class="card-subtitle">
                Snapshotted onto every QSO logged or imported under this station location.
              </p>
            </div>
          </div>

          <form class="card-body form-grid" onsubmit={handleSaveLocation} novalidate>
            <div class="form-row">
              <div class="field">
                <label for="loc-name">Location name</label>
                <input id="loc-name" type="text" class="input" bind:value={locName} required />
              </div>
              <div class="field">
                <label for="loc-callsign">Station callsign</label>
                <input id="loc-callsign" type="text" class="input mono" bind:value={locCallsign} required />
              </div>
              <div class="field">
                <label for="loc-grid">Maidenhead grid</label>
                <input id="loc-grid" type="text" class="input mono" bind:value={locGrid} placeholder="EN34" />
              </div>
            </div>

            <div class="form-row">
              <div class="field">
                <label for="loc-dxcc">DXCC entity</label>
                <input id="loc-dxcc" type="text" inputmode="numeric" class="input mono" bind:value={locDxcc} placeholder="291" />
              </div>
              <div class="field">
                <label for="loc-cq">CQ zone</label>
                <input id="loc-cq" type="text" inputmode="numeric" class="input mono" bind:value={locCqZone} />
              </div>
              <div class="field">
                <label for="loc-itu">ITU zone</label>
                <input id="loc-itu" type="text" inputmode="numeric" class="input mono" bind:value={locItuZone} />
              </div>
              <div class="field">
                <label for="loc-power">Power (watts)</label>
                <input id="loc-power" type="text" inputmode="numeric" class="input mono" bind:value={locPowerWatts} />
              </div>
            </div>

            <div class="form-row">
              <div class="field">
                <label for="loc-state">State / primary subdivision</label>
                <input id="loc-state" type="text" class="input mono" bind:value={locState} />
              </div>
              <div class="field">
                <label for="loc-county">County</label>
                <input id="loc-county" type="text" class="input" bind:value={locCounty} />
              </div>
            </div>

            <div class="form-row">
              <div class="field">
                <label for="loc-pota">POTA reference</label>
                <input id="loc-pota" type="text" class="input mono" bind:value={locPota} placeholder="US-2485" />
              </div>
              <div class="field">
                <label for="loc-sota">SOTA reference</label>
                <input id="loc-sota" type="text" class="input mono" bind:value={locSota} placeholder="W0M/..." />
              </div>
              <div class="field">
                <label for="loc-iota">IOTA reference</label>
                <input id="loc-iota" type="text" class="input mono" bind:value={locIota} placeholder="NA-099" />
              </div>
              <div class="field">
                <label for="loc-wwff">WWFF reference</label>
                <input id="loc-wwff" type="text" class="input mono" bind:value={locWwff} placeholder="KFF-2485" />
              </div>
            </div>

            <label class="checkbox-row">
              <input type="checkbox" bind:checked={locIsDefault} />
              <span>Default station location for this logbook</span>
            </label>

            <div class="form-actions">
              {#if creatingLocation && scopedLocations.length > 0}
                <button
                  type="button"
                  class="btn"
                  onclick={() => selectLocation(scopedLocations[0])}
                >
                  Cancel
                </button>
              {/if}
              <button type="submit" class="btn btn-primary" disabled={savingSection === 'locations'}>
                {#if savingSection === 'locations'}
                  Saving...
                {:else if creatingLocation || !selectedLocationId}
                  Create station location
                {:else}
                  Save station location
                {/if}
              </button>
            </div>
          </form>
        </section>

        {#if !creatingLocation && selectedLocationId}
          <section class="card">
            <div class="card-header">
              <div>
                <h2 class="card-title">Reapply station location to existing QSOs</h2>
                <p class="card-subtitle">
                  Editing a station location never rewrites historical contacts automatically. Use this action to refresh snapshotted MY_* fields on existing QSOs linked to this location.
                </p>
              </div>
            </div>

            <div class="card-body form-grid">
              {#if !showReapplyConfirm}
                <div>
                  <button
                    type="button"
                    class="btn"
                    onclick={() => {
                      showReapplyConfirm = true;
                      reapplyConfirmed = false;
                    }}
                  >
                    Reapply station location to existing QSOs
                  </button>
                </div>
              {:else}
                <div class="alert alert-warning" role="note">
                  <div class="form-grid">
                    <strong>Confirm bulk snapshot update</strong>
                    <p>
                      This updates snapshotted station callsign, gridsquare, DXCC, state, county, and
                      POTA/SOTA/IOTA/WWFF fields on every existing QSO linked to
                      <strong>{locName || 'this location'}</strong>.
                    </p>
                    <label class="checkbox-row">
                      <input type="checkbox" bind:checked={reapplyConfirmed} />
                      <span>I want to update historical QSO snapshots for this station location.</span>
                    </label>
                    <div class="inline-actions">
                      <button
                        type="button"
                        class="btn btn-primary"
                        disabled={!reapplyConfirmed || savingSection === 'locations'}
                        onclick={handleReapplyLocation}
                      >
                        Confirm reapply
                      </button>
                      <button
                        type="button"
                        class="btn"
                        onclick={() => {
                          showReapplyConfirm = false;
                          reapplyConfirmed = false;
                        }}
                      >
                        Cancel
                      </button>
                    </div>
                  </div>
                </div>
              {/if}
            </div>
          </section>
        {/if}
      </div>
    </div>
  {:else}
    <div
      id="settings-panel-providers"
      role="tabpanel"
      aria-labelledby="settings-tab-providers"
      class="split-stack"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Account-scoped sync providers</h2>
            <p class="card-subtitle">
              Stored in encrypted provider accounts and linked explicitly to each logbook.
            </p>
          </div>
          <StatusBadge variant="confirmed" label="Encrypted at rest" />
        </div>

        <form class="card-body form-grid" onsubmit={handleSaveProviders} novalidate>
          <div class="provider-block">
            <div class="provider-head">
              <h3>LoTW confirmation download</h3>
              <label class="checkbox-row">
                <input type="checkbox" bind:checked={lotwDownloadEnabled} />
                <span>Enable confirmation downloads</span>
              </label>
            </div>
            <p class="field-hint">
              Independent from signing and uploading logs. Disable if you already pull LoTW confirmations through QRZ.com or HRDlog.
            </p>
            <div class="form-row">
              <div class="field">
                <label for="lotw-dl-user">LoTW username</label>
                <input id="lotw-dl-user" type="text" class="input mono" bind:value={lotwUsername} disabled={!lotwDownloadEnabled} />
              </div>
              <div class="field">
                <label for="lotw-dl-pass">LoTW password</label>
                <input
                  id="lotw-dl-pass"
                  type="password"
                  class="input"
                  bind:value={lotwPassword}
                  placeholder="Leave blank to keep stored password"
                  disabled={!lotwDownloadEnabled}
                  autocomplete="off"
                />
              </div>
            </div>
          </div>

          <div class="provider-block">
            <h3>ClubLog</h3>
            <p class="field-hint">
              Uses per-provider rate limiting and automatic backoff on 429 or 5xx responses.
            </p>
            <div class="form-row">
              <div class="field">
                <label for="clublog-email">ClubLog email</label>
                <input id="clublog-email" type="email" class="input" bind:value={clublogEmail} />
              </div>
              <div class="field">
                <label for="clublog-call">ClubLog callsign</label>
                <input id="clublog-call" type="text" class="input mono" bind:value={clublogCallsign} />
              </div>
              <div class="field">
                <label for="clublog-pass">Application password</label>
                <input
                  id="clublog-pass"
                  type="password"
                  class="input"
                  bind:value={clublogPassword}
                  placeholder="Leave blank to keep stored password"
                  autocomplete="off"
                />
              </div>
            </div>
          </div>

          <div class="provider-block">
            <div class="provider-head">
              <h3>eQSL.cc</h3>
              <label class="checkbox-row">
                <input type="checkbox" bind:checked={eqslPullCards} />
                <span>Fetch QSL card images</span>
              </label>
            </div>
            <div class="form-row">
              <div class="field">
                <label for="eqsl-user">eQSL username</label>
                <input id="eqsl-user" type="text" class="input mono" bind:value={eqslUsername} />
              </div>
              <div class="field">
                <label for="eqsl-pass">eQSL password</label>
                <input
                  id="eqsl-pass"
                  type="password"
                  class="input"
                  bind:value={eqslPassword}
                  placeholder="Leave blank to keep stored password"
                  autocomplete="off"
                />
              </div>
            </div>
          </div>

          <div class="provider-block">
            <div class="provider-head">
              <h3>Callbook XML lookup</h3>
              <label class="checkbox-row">
                <input type="checkbox" bind:checked={callookFallback} />
                <span>Use Callook.info as keyless US FCC fallback</span>
              </label>
            </div>
            <div class="form-row">
              <div class="field">
                <label for="callbook-provider">Primary XML provider</label>
                <select id="callbook-provider" class="select" bind:value={callbookProvider}>
                  <option value="qrz">QRZ.com XML API</option>
                  <option value="hamqth">HamQTH XML API</option>
                </select>
              </div>
              <div class="field">
                <label for="callbook-user">Callbook username</label>
                <input id="callbook-user" type="text" class="input mono" bind:value={callbookUsername} />
              </div>
              <div class="field">
                <label for="callbook-pass">Callbook password</label>
                <input
                  id="callbook-pass"
                  type="password"
                  class="input"
                  bind:value={callbookPassword}
                  placeholder="Leave blank to keep stored password"
                  autocomplete="off"
                />
              </div>
            </div>
          </div>

          <div class="form-actions">
            <button type="submit" class="btn btn-primary" disabled={savingSection === 'providers'}>
              {savingSection === 'providers' ? 'Saving...' : 'Save provider accounts'}
            </button>
          </div>
        </form>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Callsign-scoped LoTW certificate lifecycle</h2>
            <p class="card-subtitle">
              Certificates attach to callsign <span class="callsign">{activeCallsign}</span> and serve every logbook under it. Signing and renewals run in pure Go with no TQSL binary required.
            </p>
          </div>
          <StatusBadge
            variant={certVariant}
            label={`${certDaysRemaining} days remaining`}
          />
        </div>

        <div class="card-body form-grid">
          <div class="cert-summary">
            <div>
              <span class="muted">Active certificate callsign</span>
              <div class="callsign">{activeCallsign}</div>
            </div>
            <div>
              <span class="muted">QSO date range</span>
              <div class="mono">2021-06-01 to 2027-04-15</div>
            </div>
            <div>
              <span class="muted">Expires (UTC)</span>
              <div class="mono">2027-04-15 23:59:59 UTC</div>
            </div>
            <div>
              <span class="muted">Pending renewal key</span>
              <div>None</div>
            </div>
          </div>

          <div class="cert-forms">
            <form class="provider-block form-grid" onsubmit={handleUploadP12} novalidate>
              <h3>Upload callsign certificate (.p12)</h3>
              <div class="field">
                <label for="lotw-p12-file">PKCS#12 certificate file</label>
                <input
                  id="lotw-p12-file"
                  type="file"
                  class="input file-input"
                  accept=".p12,.pfx"
                  onchange={(e) => {
                    p12FileName = e.currentTarget.files?.[0]?.name || '';
                  }}
                />
              </div>
              <div class="field">
                <label for="lotw-p12-pass">Certificate passphrase (optional)</label>
                <input
                  id="lotw-p12-pass"
                  type="password"
                  class="input"
                  bind:value={p12Passphrase}
                  placeholder="Leave blank for unencrypted .p12 exports"
                  autocomplete="off"
                />
              </div>
              <div class="inline-actions">
                <button type="submit" class="btn" disabled={savingSection === 'lotw-cert'}>
                  Upload .p12 certificate
                </button>
              </div>
            </form>

            <form class="provider-block form-grid" onsubmit={handleUploadTq6} novalidate>
              <h3>Pair signed response (.tq6)</h3>
              <p class="field-hint">
                After ARRL emails your renewed certificate, upload the .tq6 file here to pair it with your stored encrypted private key.
              </p>
              <div class="field">
                <label for="lotw-tq6-file">Signed certificate file (.tq6)</label>
                <input
                  id="lotw-tq6-file"
                  type="file"
                  class="input file-input"
                  accept=".tq6"
                  onchange={(e) => {
                    tq6FileName = e.currentTarget.files?.[0]?.name || '';
                  }}
                />
              </div>
              <div class="inline-actions">
                <button type="submit" class="btn" disabled={savingSection === 'lotw-cert'}>
                  Upload .tq6 response
                </button>
              </div>
            </form>
          </div>

          <div class="provider-block">
            <div class="provider-head">
              <div>
                <h3>Renew callsign certificate (.tq5)</h3>
                <p class="field-hint">
                  Generates a new private key (stored encrypted) and uploads a signed renewal request to ARRL.
                </p>
              </div>
              {#if !showRenewalConfirm}
                <button
                  type="button"
                  class="btn btn-danger"
                  onclick={() => {
                    showRenewalConfirm = true;
                    renewalAcknowledged = false;
                    clearFeedback();
                  }}
                >
                  Request renewal (.tq5)
                </button>
              {/if}
            </div>

            {#if showRenewalConfirm}
              <div class="alert alert-error renewal-box" role="alert">
                <div class="form-grid">
                  <strong>Warning: requesting a renewal immediately invalidates your current certificate</strong>
                  <p>
                    Once submitted, your existing LoTW certificate for <span class="callsign">{activeCallsign}</span>
                    stops working immediately. You cannot sign or upload logs until ARRL emails your
                    new <span class="mono">.tq6</span> file (usually within one business day) and you
                    pair it above. An expired certificate cannot be renewed and requires a new request.
                  </p>
                  <label class="checkbox-row">
                    <input type="checkbox" bind:checked={renewalAcknowledged} />
                    <span>I understand that requesting a renewal immediately invalidates my current certificate.</span>
                  </label>
                  <div class="inline-actions">
                    <button
                      type="button"
                      class="btn btn-danger"
                      disabled={!renewalAcknowledged || savingSection === 'lotw-cert'}
                      onclick={handleRequestRenewal}
                    >
                      Confirm renewal request (.tq5)
                    </button>
                    <button
                      type="button"
                      class="btn"
                      onclick={() => {
                        showRenewalConfirm = false;
                        renewalAcknowledged = false;
                      }}
                    >
                      Cancel
                    </button>
                  </div>
                </div>
              </div>
            {/if}
          </div>
        </div>
      </section>
    </div>
  {/if}
</div>

<style>
  .settings-wrap {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .settings-tabs {
    background-color: var(--bg-surface);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
    padding: 0 var(--space-3);
  }

  .split-stack {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .prior-row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .prior-row .input {
    flex: 1 1 240px;
  }

  .chip-list {
    list-style: none;
    margin: var(--space-1) 0 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .call-chip {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    padding: 0.25rem 0.625rem;
    border: 1px solid var(--border-default);
    border-radius: 999px;
    background-color: var(--bg-subtle);
    font-size: 0.8125rem;
  }

  .chip-action {
    border: none;
    background: transparent;
    color: var(--accent);
    font-size: 0.75rem;
    font-weight: 500;
    cursor: pointer;
    padding: 0 0.125rem;
  }

  .chip-action:hover {
    text-decoration: underline;
  }

  .key-reveal {
    display: block;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    background-color: var(--bg-surface);
    word-break: break-all;
    user-select: all;
  }

  .locations-grid {
    display: grid;
    grid-template-columns: minmax(260px, 340px) minmax(0, 1fr);
    gap: var(--space-5);
    align-items: start;
  }

  .location-list {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .location-item {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    width: 100%;
    padding: var(--space-3);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    color: var(--text-primary);
    text-align: left;
    cursor: pointer;
    transition: border-color var(--transition-fast), background-color var(--transition-fast);
  }

  .location-item:hover {
    background-color: var(--bg-subtle);
  }

  .location-item.selected {
    border-color: var(--accent);
    background-color: var(--status-confirmed-bg);
  }

  .location-item-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .location-item-meta {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .subdivider {
    border-top: 1px solid var(--border-muted);
    padding-top: var(--space-4);
  }

  .provider-block {
    padding: var(--space-4);
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .provider-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .checkbox-row {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: 0.875rem;
    font-weight: 500;
    cursor: pointer;
  }

  .checkbox-row input {
    accent-color: var(--accent);
  }

  .cert-summary {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: var(--space-4);
    padding: var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    font-size: 0.875rem;
  }

  .cert-forms {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
    gap: var(--space-4);
  }

  .file-input {
    padding: 0.375rem 0.5rem;
  }

  .renewal-box {
    margin-top: var(--space-2);
  }

  .form-actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .inline-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  @media (max-width: 960px) {
    .locations-grid {
      grid-template-columns: 1fr;
    }
  }
</style>
