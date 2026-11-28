<script>
  import { api, ApiError } from '../lib/api.js';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    bootstrap = null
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

  let activeTab = $state('profile'); // 'profile' | 'logbooks' | 'locations' | 'providers'

  // Section feedback
  let savingSection = $state('');
  let sectionMessage = $state('');
  let sectionError = $state('');

  // Profile & Callsigns state
  let displayName = $state('Alex Morgan');
  let activeCallsign = $state('KF0ACN');
  let email = $state('kf0acn@example.org');
  let homeGrid = $state('EN34');
  let timezone = $state('UTC');
  let priorCallsigns = $state(['N0QKG']);
  let newPriorCallsign = $state('');

  // Logbooks & Club Roles state
  let logbooksList = $state([]);
  let newLogbookName = $state('');
  let newLogbookCallsign = $state('');
  let newLogbookKind = $state('personal');

  // Station Locations state
  let locationsList = $state([]);
  let selectedLocationId = $state('');
  let locName = $state('');
  let locCallsign = $state('');
  let locGrid = $state('');
  let locDxcc = $state('291');
  let locState = $state('');
  let locCounty = $state('');
  let locIota = $state('');
  let locSota = $state('');
  let locPota = $state('');
  let locWwff = $state('');
  let locQrzKey = $state('');
  let locHrdlogCode = $state('');
  let locEqslNickname = $state('');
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

  // Sync local state from bootstrap prop
  $effect(() => {
    if (!bootstrap) return;
    if (bootstrap.operator) {
      displayName = bootstrap.operator.display_name || 'Alex Morgan';
      activeCallsign = bootstrap.operator.callsign || 'KF0ACN';
      email = bootstrap.operator.email || 'kf0acn@example.org';
      homeGrid = bootstrap.operator.grid || 'EN34';
      timezone = bootstrap.operator.timezone || 'UTC';
      priorCallsigns = Array.isArray(bootstrap.operator.prior_callsigns)
        ? [...bootstrap.operator.prior_callsigns]
        : ['N0QKG'];
    }
    if (Array.isArray(bootstrap.logbooks)) {
      logbooksList = bootstrap.logbooks;
    }
    if (Array.isArray(bootstrap.station_locations)) {
      locationsList = bootstrap.station_locations;
      if (locationsList.length > 0 && !selectedLocationId) {
        selectLocation(locationsList[0]);
      }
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

  function addPriorCallsign() {
    const cleaned = newPriorCallsign.trim().toUpperCase();
    if (!cleaned) return;
    if (!priorCallsigns.includes(cleaned)) {
      priorCallsigns = [...priorCallsigns, cleaned];
    }
    newPriorCallsign = '';
  }

  function removePriorCallsign(call) {
    priorCallsigns = priorCallsigns.filter((c) => c !== call);
  }

  function selectLocation(loc) {
    selectedLocationId = String(loc.id);
    locName = loc.name || '';
    locCallsign = loc.station_callsign || '';
    locGrid = loc.my_gridsquare || '';
    locDxcc = String(loc.my_dxcc ?? '');
    locState = loc.my_state || '';
    locCounty = loc.my_county || '';
    locIota = loc.my_iota || '';
    locSota = loc.my_sota_ref || '';
    locPota = loc.my_pota_ref || '';
    locWwff = loc.my_wwff_ref || '';
    locQrzKey = '';
    locHrdlogCode = '';
    locEqslNickname = loc.name || '';
    showReapplyConfirm = false;
    reapplyConfirmed = false;
    clearFeedback();
  }

  function roleMeta(role) {
    const key = String(role || 'viewer').toLowerCase();
    return ROLE_BADGE_MAP[key] || { variant: 'unworked', label: role || 'Viewer' };
  }

  async function saveSettings(section, payload, onSuccess) {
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
    const cleanedCall = activeCallsign.trim().toUpperCase();
    if (!cleanedCall) {
      sectionError = 'Active operator callsign is required.';
      return;
    }
    activeCallsign = cleanedCall;
    await saveSettings('profile', {
      display_name: displayName.trim(),
      callsign: cleanedCall,
      prior_callsigns: priorCallsigns,
      email: email.trim(),
      grid: homeGrid.trim().toUpperCase(),
      timezone
    });
  }

  async function handleCreateLogbook(event) {
    event.preventDefault();
    const name = newLogbookName.trim();
    const call = newLogbookCallsign.trim().toUpperCase();
    if (!name || !call) {
      sectionError = 'Enter both a logbook name and a station callsign.';
      return;
    }

    await saveSettings(
      'logbooks',
      {
        action: 'create',
        name,
        station_callsign: call,
        kind: newLogbookKind
      },
      () => {
        logbooksList = [
          ...logbooksList,
          {
            id: `lb-demo-${Date.now()}`,
            name,
            station_callsign: call,
            kind: newLogbookKind,
            role: 'officer',
            member_count: 1,
            roles: newLogbookKind === 'club' ? ['officer', 'editor', 'operator', 'viewer'] : undefined,
            qso_count: 0
          }
        ];
        newLogbookName = '';
        newLogbookCallsign = '';
        newLogbookKind = 'personal';
      }
    );
  }

  async function handleSaveLocation(event) {
    event.preventDefault();
    if (!locName.trim() || !locCallsign.trim()) {
      sectionError = 'Location name and station callsign are required.';
      return;
    }
    await saveSettings('locations', {
      action: 'update',
      id: selectedLocationId,
      name: locName.trim(),
      station_callsign: locCallsign.trim().toUpperCase(),
      my_gridsquare: locGrid.trim().toUpperCase(),
      my_dxcc: Number(locDxcc) || 0,
      my_state: locState.trim().toUpperCase(),
      my_county: locCounty.trim(),
      my_iota: locIota.trim().toUpperCase(),
      my_sota_ref: locSota.trim().toUpperCase(),
      my_pota_ref: locPota.trim().toUpperCase(),
      my_wwff_ref: locWwff.trim().toUpperCase(),
      qrz_api_key: locQrzKey.trim(),
      hrdlog_upload_code: locHrdlogCode.trim(),
      eqsl_qth_nickname: locEqslNickname.trim()
    });
  }

  async function handleReapplyLocation() {
    if (!reapplyConfirmed || !selectedLocationId) {
      sectionError = 'Confirm that you want to update historical QSO snapshots before proceeding.';
      return;
    }
    await saveSettings(
      'locations',
      {
        action: 'reapply_to_qsos',
        location_id: selectedLocationId
      },
      () => {
        showReapplyConfirm = false;
        reapplyConfirmed = false;
      }
    );
  }

  async function handleSaveProviders(event) {
    event.preventDefault();
    await saveSettings('providers', {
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
    await saveSettings('lotw-cert', {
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
    await saveSettings('lotw-cert', {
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
    await saveSettings(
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
      class="card"
    >
      <div class="card-header">
        <div>
          <h2 class="card-title">Operator profile and callsigns</h2>
          <p class="card-subtitle">
            Your active callsign is recorded as the operator on every QSO you log.
          </p>
        </div>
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
            <label for="profile-display-name">Display name</label>
            <input
              id="profile-display-name"
              type="text"
              class="input"
              bind:value={displayName}
            />
          </div>

          <div class="field">
            <label for="profile-grid">Home gridsquare</label>
            <input
              id="profile-grid"
              type="text"
              class="input mono"
              bind:value={homeGrid}
              placeholder="EN34"
            />
          </div>
        </div>

        <div class="form-row">
          <div class="field">
            <label for="profile-email">Email address</label>
            <input
              id="profile-email"
              type="email"
              class="input"
              bind:value={email}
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
              Database timestamps are always stored in UTC. Conversion happens only at display.
            </span>
          </div>
        </div>

        <div class="field">
          <label for="new-prior-callsign">Prior callsigns</label>
          <div class="prior-row">
            <input
              id="new-prior-callsign"
              type="text"
              class="input mono"
              bind:value={newPriorCallsign}
              placeholder="Add previous callsign (for example N0QKG)"
            />
            <button type="button" class="btn" onclick={addPriorCallsign}>
              Add callsign
            </button>
          </div>
          {#if priorCallsigns.length > 0}
            <ul class="chip-list" aria-label="Prior callsigns">
              {#each priorCallsigns as prior}
                <li class="call-chip">
                  <span class="mono">{prior}</span>
                  <button
                    type="button"
                    class="chip-remove"
                    aria-label={`Remove prior callsign ${prior}`}
                    onclick={() => removePriorCallsign(prior)}
                  >
                    Remove
                  </button>
                </li>
              {/each}
            </ul>
          {:else}
            <span class="field-hint">No prior callsigns recorded.</span>
          {/if}
        </div>

        <div class="form-actions">
          <button type="submit" class="btn btn-primary" disabled={savingSection === 'profile'}>
            {savingSection === 'profile' ? 'Saving...' : 'Save profile'}
          </button>
        </div>
      </form>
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
                  <th>Available roles</th>
                  <th class="num">Members</th>
                  <th class="num">QSOs</th>
                </tr>
              </thead>
              <tbody>
                {#each logbooksList as lb}
                  {@const badge = roleMeta(lb.role)}
                  <tr>
                    <td><strong>{lb.name}</strong></td>
                    <td><span class="callsign">{lb.station_callsign || lb.callsign}</span></td>
                    <td>{lb.kind === 'club' ? 'Club station' : 'Personal'}</td>
                    <td>
                      <StatusBadge variant={badge.variant} label={badge.label} />
                    </td>
                    <td>
                      <div class="role-badges">
                        {#if lb.roles && lb.roles.length > 0}
                          {#each lb.roles as role}
                            {@const rm = roleMeta(role)}
                            <StatusBadge variant={rm.variant} label={rm.label} />
                          {/each}
                        {:else}
                          <StatusBadge variant="confirmed" label="Officer" />
                        {/if}
                      </div>
                    </td>
                    <td class="num">{lb.member_count ?? 1}</td>
                    <td class="num">{lb.qso_count ?? 0}</td>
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
            <p class="card-subtitle">Select a location to edit defaults and per-location upload keys.</p>
          </div>
        </div>

        <div class="card-body location-list">
          {#each locationsList as loc}
            <button
              type="button"
              class="location-item"
              class:selected={String(loc.id) === String(selectedLocationId)}
              onclick={() => selectLocation(loc)}
            >
              <div class="location-item-head">
                <strong>{loc.name}</strong>
                <span class="callsign">{loc.station_callsign}</span>
              </div>
              <div class="location-item-meta">
                <span class="mono">{loc.my_gridsquare}</span>
                <span>DXCC <span class="mono">{loc.my_dxcc}</span></span>
                {#if loc.my_state}
                  <span>{loc.my_state}{loc.my_county ? `, ${loc.my_county}` : ''}</span>
                {/if}
                {#if loc.my_pota_ref}
                  <span class="mono">POTA {loc.my_pota_ref}</span>
                {/if}
                {#if loc.my_iota}
                  <span class="mono">IOTA {loc.my_iota}</span>
                {/if}
              </div>
            </button>
          {/each}
        </div>
      </section>

      <div class="split-stack">
        <section class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">Location details and scoped upload keys</h2>
              <p class="card-subtitle">
                QRZ Logbook API key, HRDlog upload code, and eQSL QTH nickname stay scoped to this station location.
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
                <input id="loc-grid" type="text" class="input mono" bind:value={locGrid} />
              </div>
            </div>

            <div class="form-row">
              <div class="field">
                <label for="loc-dxcc">DXCC entity</label>
                <input id="loc-dxcc" type="text" class="input mono" bind:value={locDxcc} />
              </div>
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

            <div class="subdivider">
              <h3>Per-location sync credentials</h3>
            </div>

            <div class="form-row">
              <div class="field">
                <label for="loc-qrz-key">QRZ Logbook API key</label>
                <input
                  id="loc-qrz-key"
                  type="password"
                  class="input mono"
                  bind:value={locQrzKey}
                  placeholder="Enter new key to update"
                  autocomplete="off"
                />
              </div>
              <div class="field">
                <label for="loc-hrdlog-code">HRDlog upload code</label>
                <input
                  id="loc-hrdlog-code"
                  type="password"
                  class="input mono"
                  bind:value={locHrdlogCode}
                  placeholder="Enter new code to update"
                  autocomplete="off"
                />
              </div>
              <div class="field">
                <label for="loc-eqsl-nick">eQSL QTH nickname</label>
                <input
                  id="loc-eqsl-nick"
                  type="text"
                  class="input"
                  bind:value={locEqslNickname}
                />
              </div>
            </div>

            <div class="form-actions">
              <button type="submit" class="btn btn-primary" disabled={savingSection === 'locations'}>
                {savingSection === 'locations' ? 'Saving...' : 'Save station location'}
              </button>
            </div>
          </form>
        </section>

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

  .chip-remove {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font-size: 0.75rem;
    font-weight: 500;
    cursor: pointer;
    padding: 0 0.125rem;
  }

  .chip-remove:hover {
    color: var(--status-alert);
  }

  .role-badges {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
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
