<script>
  import { api, ApiError } from '../lib/api.js';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    bootstrap = null,
    activeLogbook = null,
    onRefresh = null,
    initialTab = 'profile',
    navigationNonce = 0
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

  $effect(() => {
    const _n = navigationNonce;
    if (['profile', 'api-keys', 'logbooks', 'locations', 'providers'].includes(initialTab)) {
      activeTab = initialTab;
    }
  });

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

  const PROVIDER_OPTIONS = [
    { value: 'lotw', label: 'ARRL LoTW' },
    { value: 'clublog', label: 'ClubLog' },
    { value: 'eqsl', label: 'eQSL.cc' },
    { value: 'qrz', label: 'QRZ.com Logbook' },
    { value: 'qrz_xml', label: 'QRZ.com XML Callbook' },
    { value: 'qrzru_xml', label: 'QRZ.ru XML Callbook' },
    { value: 'hamqth', label: 'HamQTH' },
    { value: 'hrdlog', label: 'HRDlog' },
    { value: 'dxqso', label: 'DxQSO' },
    { value: 'potacat', label: 'POTACAT' },
    { value: 'dcl', label: 'DARC DCL' },
    { value: 'webadif', label: 'WebADIF / QO-100' }
  ];

  const LOCATION_CRED_PROVIDERS = [
    { value: 'qrz_logbook', label: 'QRZ.com Logbook', userLabel: 'Callsign (optional)', secretLabel: 'Logbook API key', supportsEndpoint: false },
    { value: 'hrdlog', label: 'HRDlog', userLabel: 'Callsign', secretLabel: 'Upload code', supportsEndpoint: false },
    { value: 'eqsl_qth', label: 'eQSL.cc QTH', userLabel: 'QTH nickname', secretLabel: 'Password override (optional)', supportsEndpoint: false },
    { value: 'webadif', label: 'WebADIF / QO-100', userLabel: 'Station ID (optional)', secretLabel: 'API key', supportsEndpoint: true },
    { value: 'potacat', label: 'POTACAT', userLabel: 'Username (optional)', secretLabel: 'API token', supportsEndpoint: true },
    { value: 'dxqso', label: 'DxQSO', userLabel: 'Username (optional)', secretLabel: 'API token', supportsEndpoint: true },
    { value: 'dcl', label: 'DARC DCL', userLabel: 'Username (optional)', secretLabel: 'API key', supportsEndpoint: true },
    { value: 'hamqth', label: 'HamQTH', userLabel: 'Username', secretLabel: 'Password', supportsEndpoint: false }
  ];

  const EXTERNAL_SYNC_PROVIDERS = [
    { value: 'qrz', label: 'QRZ.com Logbook', scope: 'Station location API key', supportsDownload: true },
    { value: 'clublog', label: 'ClubLog', scope: 'Linked account', supportsDownload: false },
    { value: 'eqsl', label: 'eQSL.cc', scope: 'Linked account + optional QTH nickname', supportsDownload: true },
    { value: 'hrdlog', label: 'HRDlog', scope: 'Station location upload code', supportsDownload: false },
    { value: 'hamqth', label: 'HamQTH', scope: 'Linked account or station location', supportsDownload: false },
    { value: 'dxqso', label: 'DxQSO', scope: 'Station location or linked account', supportsDownload: false },
    { value: 'potacat', label: 'POTACAT', scope: 'Station location or linked account', supportsDownload: false },
    { value: 'dcl', label: 'DARC DCL', scope: 'Station location or linked account', supportsDownload: false },
    { value: 'webadif', label: 'WebADIF / QO-100', scope: 'Station location API key', supportsDownload: false }
  ];

  // Station-location credentials state
  let locationCreds = $state([]);
  let locationCredsLoading = $state(false);
  let locCredProvider = $state('qrz_logbook');
  let locCredUsername = $state('');
  let locCredSecret = $state('');
  let locCredEndpoint = $state('');
  let locCredRealtime = $state(false);
  let deletingLocCredProvider = $state('');

  // Sync Providers & LoTW state
  let providersLoading = $state(false);
  let providersLoaded = $state(false);
  let providerAccounts = $state([]);
  let newProviderType = $state('lotw');
  let newProviderLabel = $state('');
  let newProviderUsername = $state('');
  let newProviderSecret = $state('');
  let deletingAccountId = $state('');

  // LoTW & External Logbook Sync state
  let syncLogbookId = $state('');
  let linkAccountId = $state('');
  let syncingLoTWAction = $state(''); // 'upload' | 'download' | 'link' | ''
  let syncingProviderAction = $state(''); // '{provider}:{upload|download}' | ''

  // Scheduled Exports & Sync state
  const SCHEDULE_PROVIDERS = [
    { value: 'lotw', label: 'ARRL LoTW' },
    { value: 'qrz', label: 'QRZ.com Logbook' },
    { value: 'clublog', label: 'ClubLog' },
    { value: 'eqsl', label: 'eQSL.cc' },
    { value: 'hrdlog', label: 'HRDlog' },
    { value: 'hamqth', label: 'HamQTH' },
    { value: 'dxqso', label: 'DxQSO' },
    { value: 'potacat', label: 'POTACAT' },
    { value: 'dcl', label: 'DARC DCL' },
    { value: 'webadif', label: 'WebADIF / QO-100' }
  ];

  let syncSchedules = $state([]);
  let syncSchedulesLoading = $state(false);
  let schedProvider = $state('lotw');
  let schedEnabled = $state(true);
  let schedDirection = $state('upload');
  let schedIntervalMinutes = $state(60);

  // LoTW Certificate Lifecycle (Callsign-scoped) state
  let lotwCerts = $state([]);
  let lotwRenewalWarning = $state('');
  let p12File = $state(null);
  let p12Passphrase = $state('');
  let p12InputEl = $state(null);
  let tq6File = $state(null);
  let tq6InputEl = $state(null);
  let renewingCertId = $state('');
  let renewalEmail = $state('');
  let renewalAcknowledged = $state(false);
  let deletingCertId = $state('');

  let selectedSyncLogbook = $derived(
    logbooksList.find((lb) => String(lb.id) === String(syncLogbookId)) ||
      activeLogbook ||
      logbooksList[0] ||
      null
  );

  let lotwProviderAccounts = $derived(
    providerAccounts.filter((acct) => String(acct.provider).toLowerCase() === 'lotw')
  );

  let renewingCert = $derived(
    lotwCerts.find((c) => String(c.id) === String(renewingCertId)) || null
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
      if (
        logbooksList.length > 0 &&
        !logbooksList.some((lb) => String(lb.id) === String(syncLogbookId))
      ) {
        syncLogbookId = String(activeLogbook?.id || logbooksList[0].id);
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

  let selectedLocCredSpec = $derived(
    LOCATION_CRED_PROVIDERS.find((p) => p.value === locCredProvider) || LOCATION_CRED_PROVIDERS[0]
  );

  $effect(() => {
    if (activeTab === 'locations' && !creatingLocation && selectedLocationsLogbook?.id && selectedLocationId) {
      loadLocationCredentials(selectedLocationsLogbook.id, selectedLocationId);
    } else if (creatingLocation || !selectedLocationId) {
      locationCreds = [];
    }
  });

  $effect(() => {
    if (activeTab === 'api-keys' && !apiKeysLoaded && !apiKeysLoading) {
      loadApiKeys();
    }
  });

  $effect(() => {
    if (activeTab === 'providers' && !providersLoaded && !providersLoading) {
      loadProvidersAndCerts();
    }
  });

  $effect(() => {
    if (activeTab === 'providers' && selectedSyncLogbook?.id) {
      loadSyncSchedules(selectedSyncLogbook.id);
    } else if (!selectedSyncLogbook?.id) {
      syncSchedules = [];
    }
  });

  $effect(() => {
    if (
      lotwProviderAccounts.length > 0 &&
      !lotwProviderAccounts.some((acct) => String(acct.id) === String(linkAccountId))
    ) {
      linkAccountId = String(lotwProviderAccounts[0].id);
    } else if (lotwProviderAccounts.length === 0) {
      linkAccountId = '';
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

  function locationCredProviderLabel(code) {
    const key = String(code || '').toLowerCase();
    const match = LOCATION_CRED_PROVIDERS.find((opt) => opt.value === key);
    return match ? match.label : code || 'Unknown';
  }

  async function loadLocationCredentials(lbId, locId) {
    if (!lbId || !locId) return;
    locationCredsLoading = true;
    try {
      const res = await api.get(
        `/logbooks/${encodeURIComponent(lbId)}/locations/${encodeURIComponent(locId)}/credentials`
      );
      if (String(selectedLocationId) === String(locId)) {
        locationCreds = Array.isArray(res?.credentials) ? res.credentials : [];
      }
    } catch (err) {
      if (String(selectedLocationId) === String(locId)) {
        sectionError =
          err instanceof ApiError
            ? err.message
            : 'Could not load station-location credentials. Try again.';
      }
    } finally {
      locationCredsLoading = false;
    }
  }

  async function handleSaveLocationCredential(event) {
    event.preventDefault();
    clearFeedback();
    const lbId = selectedLocationsLogbook?.id;
    const locId = selectedLocationId;
    if (!lbId || !locId) {
      sectionError = 'Select a saved station location before adding credentials.';
      return;
    }

    const provider = locCredProvider.trim().toLowerCase();
    const existing = locationCreds.find((c) => c.provider === provider);
    if (!locCredUsername.trim() && !locCredSecret && !existing) {
      sectionError = 'Enter a username/QTH nickname or credential secret.';
      return;
    }

    savingSection = 'location-creds';
    try {
      const res = await api.put(
        `/logbooks/${encodeURIComponent(lbId)}/locations/${encodeURIComponent(locId)}/credentials`,
        {
          provider,
          username: locCredUsername.trim(),
          secret: locCredSecret,
          endpoint_url: locCredEndpoint.trim(),
          realtime_enabled: locCredRealtime
        }
      );
      if (res?.credential) {
        locationCreds = [
          ...locationCreds.filter((c) => c.provider !== res.credential.provider),
          res.credential
        ].sort((a, b) => a.provider.localeCompare(b.provider));
      } else {
        await loadLocationCredentials(lbId, locId);
      }
      locCredUsername = '';
      locCredSecret = '';
      locCredEndpoint = '';
      locCredRealtime = false;
      sectionMessage = `Saved ${locationCredProviderLabel(provider)} credential for "${locName || 'this location'}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : 'Could not save station-location credential. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleDeleteLocationCredential(cred) {
    clearFeedback();
    const lbId = selectedLocationsLogbook?.id;
    const locId = selectedLocationId;
    if (!lbId || !locId || !cred?.provider) return;

    deletingLocCredProvider = cred.provider;
    try {
      await api.delete(
        `/logbooks/${encodeURIComponent(lbId)}/locations/${encodeURIComponent(locId)}/credentials`,
        { query: { provider: cred.provider } }
      );
      locationCreds = locationCreds.filter((c) => c.provider !== cred.provider);
      sectionMessage = `Removed ${locationCredProviderLabel(cred.provider)} credential from "${locName || 'this location'}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : 'Could not remove station-location credential. Try again.';
    } finally {
      deletingLocCredProvider = '';
    }
  }

  async function handleTriggerProviderSync(provider, direction) {
    clearFeedback();
    const lbId = selectedSyncLogbook?.id;
    if (!lbId) {
      sectionError = 'Select a logbook before triggering sync.';
      return;
    }

    const actionKey = `${provider}:${direction}`;
    syncingProviderAction = actionKey;
    try {
      const res = await api.post(
        `/logbooks/${encodeURIComponent(lbId)}/sync/${encodeURIComponent(provider)}/${encodeURIComponent(direction)}`
      );
      const jobSuffix = res?.job_id ? ` (job ${res.job_id})` : '';
      const verb = direction === 'download' ? 'confirmation download' : 'upload';
      sectionMessage = `Queued ${providerLabel(provider)} ${verb} for "${selectedSyncLogbook.name}"${jobSuffix}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : `Could not enqueue ${providerLabel(provider)} ${direction}. Try again.`;
    } finally {
      syncingProviderAction = '';
    }
  }

  async function loadSyncSchedules(lbId) {
    if (!lbId) return;
    syncSchedulesLoading = true;
    try {
      const res = await api.get(`/logbooks/${encodeURIComponent(lbId)}/schedules`);
      if (String(selectedSyncLogbook?.id) === String(lbId)) {
        syncSchedules = Array.isArray(res?.schedules) ? res.schedules : [];
      }
    } catch (err) {
      if (String(selectedSyncLogbook?.id) === String(lbId)) {
        sectionError =
          err instanceof ApiError
            ? err.message
            : 'Could not load scheduled sync rules. Try again.';
      }
    } finally {
      syncSchedulesLoading = false;
    }
  }

  function populateScheduleForm(sched) {
    schedProvider = sched.provider || 'lotw';
    schedEnabled = Boolean(sched.enabled);
    schedDirection = sched.direction || 'upload';
    schedIntervalMinutes = Number(sched.interval_minutes) || 60;
    clearFeedback();
  }

  async function handleSaveSyncSchedule(event) {
    event.preventDefault();
    clearFeedback();
    const lbId = selectedSyncLogbook?.id;
    if (!lbId) {
      sectionError = 'Select a logbook before saving a sync schedule.';
      return;
    }

    const interval = Number(schedIntervalMinutes);
    if (!Number.isFinite(interval) || interval < 5 || interval > 10080) {
      sectionError = 'Interval must be between 5 and 10080 minutes.';
      return;
    }

    savingSection = 'sync-schedules';
    try {
      const res = await api.put(`/logbooks/${encodeURIComponent(lbId)}/schedules`, {
        provider: schedProvider,
        enabled: schedEnabled,
        direction: schedDirection,
        interval_minutes: Math.round(interval)
      });
      if (res?.schedule) {
        syncSchedules = [
          ...syncSchedules.filter((s) => s.provider !== res.schedule.provider),
          res.schedule
        ].sort((a, b) => a.provider.localeCompare(b.provider));
      } else {
        await loadSyncSchedules(lbId);
      }
      sectionMessage = `Saved ${providerLabel(schedProvider)} schedule for "${selectedSyncLogbook.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not save sync schedule. Try again.';
    } finally {
      savingSection = '';
    }
  }

  function formatIntervalMinutes(minutes) {
    const m = Number(minutes) || 0;
    if (m < 60) return `${m} min`;
    if (m % 1440 === 0) {
      const days = m / 1440;
      return `${days} ${days === 1 ? 'day' : 'days'}`;
    }
    if (m % 60 === 0) {
      const hours = m / 60;
      return `${hours} ${hours === 1 ? 'hour' : 'hours'}`;
    }
    return `${m} min`;
  }

  function providerLabel(code) {
    const key = String(code || '').toLowerCase();
    const match = PROVIDER_OPTIONS.find((opt) => opt.value === key);
    return match ? match.label : code || 'Unknown';
  }

  function certBadge(cert) {
    if (cert.expired) {
      return { variant: 'alert', label: 'Expired' };
    }
    if (cert.expiring_soon) {
      return { variant: 'worked', label: `Expires in ${cert.days_until_expiry}d` };
    }
    return { variant: 'confirmed', label: `${cert.days_until_expiry} days left` };
  }

  async function loadProvidersAndCerts() {
    providersLoading = true;
    try {
      const [accountsRes, certsRes] = await Promise.all([
        api.get('/provider-accounts'),
        api.get('/lotw/certs')
      ]);
      providerAccounts = Array.isArray(accountsRes?.accounts) ? accountsRes.accounts : [];
      lotwCerts = Array.isArray(certsRes?.certs) ? certsRes.certs : [];
      lotwRenewalWarning =
        typeof certsRes?.renewal_warning === 'string' ? certsRes.renewal_warning : '';
      providersLoaded = true;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : 'Could not load sync providers and LoTW certificates. Try again.';
    } finally {
      providersLoading = false;
    }
  }

  async function handleCreateProviderAccount(event) {
    event.preventDefault();
    clearFeedback();

    const provider = newProviderType.trim().toLowerCase();
    const label = newProviderLabel.trim();
    const acctUsername = newProviderUsername.trim();
    const secret = newProviderSecret;

    if (!provider) {
      sectionError = 'Choose a sync provider.';
      return;
    }
    if (!acctUsername && !secret) {
      sectionError = 'Enter a username or credential secret for the provider account.';
      return;
    }

    savingSection = 'providers';
    try {
      const res = await api.post('/provider-accounts', {
        owner_type: 'user',
        provider,
        label,
        username: acctUsername,
        secret
      });
      if (res?.account) {
        providerAccounts = [...providerAccounts, res.account];
      } else {
        await loadProvidersAndCerts();
      }
      newProviderLabel = '';
      newProviderUsername = '';
      newProviderSecret = '';
      sectionMessage = `Saved ${providerLabel(provider)} account.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not save provider account. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleDeleteProviderAccount(account) {
    clearFeedback();
    deletingAccountId = account.id;
    try {
      await api.delete(`/provider-accounts/${encodeURIComponent(account.id)}`);
      providerAccounts = providerAccounts.filter((item) => item.id !== account.id);
      sectionMessage = `Deleted provider account "${account.label || providerLabel(account.provider)}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not delete provider account. Try again.';
    } finally {
      deletingAccountId = '';
    }
  }

  async function handleLinkLoTWAccount(event) {
    event.preventDefault();
    clearFeedback();
    const lbId = selectedSyncLogbook?.id;
    if (!lbId) {
      sectionError = 'Select a logbook first.';
      return;
    }
    if (!linkAccountId) {
      sectionError = 'Add and select a LoTW provider account before linking.';
      return;
    }

    syncingLoTWAction = 'link';
    try {
      await api.post(`/logbooks/${encodeURIComponent(lbId)}/providers`, {
        provider: 'lotw',
        provider_account_id: linkAccountId,
        upload_enabled: true,
        download_enabled: true
      });
      sectionMessage = `Linked LoTW account to "${selectedSyncLogbook.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not link LoTW account. Try again.';
    } finally {
      syncingLoTWAction = '';
    }
  }

  async function handleTriggerLoTWUpload() {
    clearFeedback();
    const lbId = selectedSyncLogbook?.id;
    if (!lbId) {
      sectionError = 'Select a logbook before triggering a LoTW upload.';
      return;
    }

    syncingLoTWAction = 'upload';
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(lbId)}/lotw/upload`);
      const jobId = res?.job_id ? ` (job ${res.job_id})` : '';
      sectionMessage = `LoTW upload queued for "${selectedSyncLogbook.name}"${jobId}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not enqueue LoTW upload. Try again.';
    } finally {
      syncingLoTWAction = '';
    }
  }

  async function handleTriggerLoTWDownload() {
    clearFeedback();
    const lbId = selectedSyncLogbook?.id;
    if (!lbId) {
      sectionError = 'Select a logbook before downloading LoTW confirmations.';
      return;
    }

    syncingLoTWAction = 'download';
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(lbId)}/lotw/download`);
      const jobId = res?.job_id ? ` (job ${res.job_id})` : '';
      sectionMessage = `LoTW confirmation download queued for "${selectedSyncLogbook.name}"${jobId}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : 'Could not enqueue LoTW confirmation download. Try again.';
    } finally {
      syncingLoTWAction = '';
    }
  }

  async function handleUploadP12(event) {
    event.preventDefault();
    clearFeedback();
    if (!p12File) {
      sectionError = 'Choose a .p12 callsign certificate exported from TQSL.';
      return;
    }

    const form = new FormData();
    form.append('file', p12File);
    if (p12Passphrase) {
      form.append('password', p12Passphrase);
    }

    savingSection = 'lotw-p12';
    try {
      const res = await api.post('/lotw/certs/p12', form);
      const imported = res?.cert;
      if (imported) {
        lotwCerts = [imported, ...lotwCerts.filter((c) => c.id !== imported.id)];
      } else {
        await loadProvidersAndCerts();
      }
      p12File = null;
      p12Passphrase = '';
      if (p12InputEl) {
        p12InputEl.value = '';
      }
      sectionMessage = imported?.callsign
        ? `Imported LoTW certificate for ${imported.callsign}.`
        : 'Imported LoTW .p12 certificate.';
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not import .p12 certificate. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleUploadTq6(event) {
    event.preventDefault();
    clearFeedback();
    if (!tq6File) {
      sectionError = 'Choose the .tq6 file received from ARRL.';
      return;
    }

    const form = new FormData();
    form.append('file', tq6File);

    savingSection = 'lotw-tq6';
    try {
      const res = await api.post('/lotw/certs/tq6', form);
      const paired = res?.cert;
      if (paired) {
        lotwCerts = [paired, ...lotwCerts.filter((c) => c.id !== paired.id)];
      } else {
        await loadProvidersAndCerts();
      }
      tq6File = null;
      if (tq6InputEl) {
        tq6InputEl.value = '';
      }
      sectionMessage = paired?.callsign
        ? `Paired renewed LoTW certificate for ${paired.callsign}.`
        : 'Paired LoTW .tq6 certificate.';
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not pair .tq6 certificate. Try again.';
    } finally {
      savingSection = '';
    }
  }

  function startRenewalConfirm(cert) {
    clearFeedback();
    renewingCertId = String(cert.id);
    renewalAcknowledged = false;
    if (!renewalEmail) {
      renewalEmail = email || '';
    }
  }

  function cancelRenewalConfirm() {
    renewingCertId = '';
    renewalAcknowledged = false;
  }

  async function handleRequestRenewal(event) {
    event?.preventDefault();
    clearFeedback();
    if (!renewingCert) {
      sectionError = 'Select a certificate to renew.';
      return;
    }
    const cleanedEmail = renewalEmail.trim();
    if (!cleanedEmail) {
      sectionError = 'Enter the email address where ARRL should send the renewed .tq6 file.';
      return;
    }
    if (!renewalAcknowledged) {
      sectionError =
        'Acknowledge that requesting a renewal immediately invalidates your current certificate.';
      return;
    }

    savingSection = 'lotw-renew';
    try {
      await api.post(`/lotw/certs/${encodeURIComponent(renewingCert.id)}/renew`, {
        confirm_invalidate: true,
        email: cleanedEmail
      });
      const call = renewingCert.callsign;
      renewingCertId = '';
      renewalAcknowledged = false;
      sectionMessage = `Submitted LoTW renewal request (.tq5) for ${call}. Upload the .tq6 response once ARRL emails it.`;
      await loadProvidersAndCerts();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not submit renewal request. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleDeleteLoTWCert(cert) {
    clearFeedback();
    deletingCertId = cert.id;
    try {
      await api.delete(`/lotw/certs/${encodeURIComponent(cert.id)}`);
      lotwCerts = lotwCerts.filter((item) => item.id !== cert.id);
      if (String(renewingCertId) === String(cert.id)) {
        renewingCertId = '';
        renewalAcknowledged = false;
      }
      sectionMessage = `Deleted LoTW certificate for ${cert.callsign}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not delete LoTW certificate. Try again.';
    } finally {
      deletingCertId = '';
    }
  }

  function formatDateOnly(iso) {
    if (!iso) return 'None';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    return d.toISOString().slice(0, 10);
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
                <h2 class="card-title">Station-location sync credentials</h2>
                <p class="card-subtitle">
                  Scope QRZ Logbook API keys, HRDlog upload codes, eQSL QTH nicknames, and real-time endpoints to this specific location.
                </p>
              </div>
              <StatusBadge variant="confirmed" label="Encrypted at rest" />
            </div>

            <div class="card-body form-grid">
              {#if locationCredsLoading}
                <p class="muted">Loading station-location credentials...</p>
              {:else if locationCreds.length === 0}
                <p class="muted">No provider credentials configured for this station location yet.</p>
              {:else}
                <div class="table-wrap">
                  <table class="data-table">
                    <thead>
                      <tr>
                        <th>Provider</th>
                        <th>Username / QTH</th>
                        <th>Secret</th>
                        <th>Real-time</th>
                        <th>Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each locationCreds as cred (cred.id || cred.provider)}
                        <tr>
                          <td>
                            <strong>{locationCredProviderLabel(cred.provider)}</strong>
                            {#if cred.endpoint_url}
                              <div class="muted mono">{cred.endpoint_url}</div>
                            {/if}
                          </td>
                          <td class="mono">{cred.username || '-'}</td>
                          <td>
                            <StatusBadge
                              variant={cred.has_secret ? 'confirmed' : 'unworked'}
                              label={cred.has_secret ? 'Stored' : 'None'}
                            />
                          </td>
                          <td>
                            <StatusBadge
                              variant={cred.realtime_enabled ? 'confirmed' : 'unworked'}
                              label={cred.realtime_enabled ? 'Enabled' : 'Manual'}
                            />
                          </td>
                          <td>
                            <button
                              type="button"
                              class="btn btn-danger btn-sm"
                              disabled={deletingLocCredProvider === cred.provider}
                              onclick={() => handleDeleteLocationCredential(cred)}
                            >
                              {deletingLocCredProvider === cred.provider ? 'Removing...' : 'Remove'}
                            </button>
                          </td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>
              {/if}

              <form class="provider-block form-grid" onsubmit={handleSaveLocationCredential} novalidate>
                <h3>Save location credential</h3>
                <div class="form-row">
                  <div class="field">
                    <label for="loc-cred-provider">Provider</label>
                    <select id="loc-cred-provider" class="select" bind:value={locCredProvider}>
                      {#each LOCATION_CRED_PROVIDERS as opt}
                        <option value={opt.value}>{opt.label}</option>
                      {/each}
                    </select>
                  </div>
                  <div class="field">
                    <label for="loc-cred-username">{selectedLocCredSpec.userLabel}</label>
                    <input
                      id="loc-cred-username"
                      type="text"
                      class="input mono"
                      bind:value={locCredUsername}
                      placeholder={locCallsign || activeCallsign || 'KF0ACN'}
                      autocomplete="off"
                    />
                  </div>
                  <div class="field">
                    <label for="loc-cred-secret">{selectedLocCredSpec.secretLabel}</label>
                    <input
                      id="loc-cred-secret"
                      type="password"
                      class="input"
                      bind:value={locCredSecret}
                      placeholder="Encrypted at rest"
                      autocomplete="off"
                    />
                  </div>
                </div>

                {#if selectedLocCredSpec.supportsEndpoint}
                  <div class="field">
                    <label for="loc-cred-endpoint">Custom endpoint URL (optional)</label>
                    <input
                      id="loc-cred-endpoint"
                      type="url"
                      class="input mono"
                      bind:value={locCredEndpoint}
                      placeholder="Leave blank to use default service endpoint"
                    />
                  </div>
                {/if}

                <label class="checkbox-row">
                  <input type="checkbox" bind:checked={locCredRealtime} />
                  <span>Enable real-time QSO push for this location</span>
                </label>

                <div class="form-actions">
                  <button
                    type="submit"
                    class="btn btn-primary"
                    disabled={savingSection === 'location-creds'}
                  >
                    {savingSection === 'location-creds' ? 'Saving...' : 'Save location credential'}
                  </button>
                </div>
              </form>
            </div>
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
              Credentials are encrypted at rest and linked explicitly to each logbook.
            </p>
          </div>
          <StatusBadge variant="confirmed" label="Encrypted at rest" />
        </div>

        <div class="card-body form-grid">
          {#if providersLoading}
            <p class="muted">Loading provider accounts...</p>
          {:else if providerAccounts.length === 0}
            <p class="muted">No provider accounts configured yet.</p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Provider</th>
                    <th>Label</th>
                    <th>Username</th>
                    <th>Secret</th>
                    <th>Updated</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each providerAccounts as acct (acct.id)}
                    <tr>
                      <td>
                        <strong>{providerLabel(acct.provider)}</strong>
                        <span class="muted mono"> ({acct.provider})</span>
                      </td>
                      <td>{acct.label || providerLabel(acct.provider)}</td>
                      <td class="mono">{acct.username || '-'}</td>
                      <td>
                        <StatusBadge
                          variant={acct.has_secret ? 'confirmed' : 'unworked'}
                          label={acct.has_secret ? 'Stored' : 'None'}
                        />
                      </td>
                      <td class="mono">{formatIsoDate(acct.updated_at)}</td>
                      <td>
                        <button
                          type="button"
                          class="btn btn-danger btn-sm"
                          disabled={deletingAccountId === acct.id}
                          onclick={() => handleDeleteProviderAccount(acct)}
                        >
                          {deletingAccountId === acct.id ? 'Deleting...' : 'Delete'}
                        </button>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}

          <form class="provider-block form-grid" onsubmit={handleCreateProviderAccount} novalidate>
            <h3>Add provider account</h3>
            <div class="form-row">
              <div class="field">
                <label for="provider-type">Provider</label>
                <select id="provider-type" class="select" bind:value={newProviderType}>
                  {#each PROVIDER_OPTIONS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>
              <div class="field">
                <label for="provider-label">Label (optional)</label>
                <input
                  id="provider-label"
                  type="text"
                  class="input"
                  bind:value={newProviderLabel}
                  placeholder="Personal LoTW download"
                />
              </div>
              <div class="field">
                <label for="provider-username">Username / email</label>
                <input
                  id="provider-username"
                  type="text"
                  class="input mono"
                  bind:value={newProviderUsername}
                  placeholder={activeCallsign || 'KF0ACN'}
                  autocomplete="off"
                />
              </div>
              <div class="field">
                <label for="provider-secret">Password / API secret</label>
                <input
                  id="provider-secret"
                  type="password"
                  class="input"
                  bind:value={newProviderSecret}
                  placeholder="Encrypted at rest"
                  autocomplete="off"
                />
              </div>
            </div>
            <div class="form-actions">
              <button type="submit" class="btn btn-primary" disabled={savingSection === 'providers'}>
                {savingSection === 'providers' ? 'Saving...' : 'Add provider account'}
              </button>
            </div>
          </form>
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">LoTW logbook sync</h2>
            <p class="card-subtitle">
              Upload signed QSOs or download QSL confirmations for a logbook. Uploads use callsign certificates below; downloads use a linked LoTW account.
            </p>
          </div>
          {#if selectedSyncLogbook}
            <span class="callsign">{selectedSyncLogbook.callsign || selectedSyncLogbook.station_callsign}</span>
          {/if}
        </div>

        <div class="card-body form-grid">
          {#if logbooksList.length === 0}
            <p class="muted">Create a logbook before triggering LoTW sync jobs.</p>
          {:else}
            <div class="form-row">
              <div class="field">
                <label for="lotw-sync-logbook">Logbook</label>
                <select id="lotw-sync-logbook" class="select" bind:value={syncLogbookId}>
                  {#each logbooksList as lb}
                    <option value={String(lb.id)}>
                      {lb.name} ({lb.callsign || lb.station_callsign})
                    </option>
                  {/each}
                </select>
              </div>
            </div>

            <div class="inline-actions">
              <button
                type="button"
                class="btn btn-primary"
                disabled={syncingLoTWAction !== ''}
                onclick={handleTriggerLoTWUpload}
              >
                {syncingLoTWAction === 'upload' ? 'Queuing upload...' : 'Upload QSOs to LoTW'}
              </button>
              <button
                type="button"
                class="btn"
                disabled={syncingLoTWAction !== ''}
                onclick={handleTriggerLoTWDownload}
              >
                {syncingLoTWAction === 'download'
                  ? 'Queuing download...'
                  : 'Download LoTW confirmations'}
              </button>
            </div>

            {#if lotwProviderAccounts.length > 0}
              <form class="provider-block form-grid" onsubmit={handleLinkLoTWAccount} novalidate>
                <h3>Link LoTW download account to logbook</h3>
                <div class="prior-row">
                  <select
                    id="lotw-link-account"
                    class="select"
                    aria-label="LoTW provider account"
                    bind:value={linkAccountId}
                  >
                    {#each lotwProviderAccounts as acct (acct.id)}
                      <option value={String(acct.id)}>
                        {acct.label || 'ARRL LoTW'} ({acct.username || acct.id})
                      </option>
                    {/each}
                  </select>
                  <button type="submit" class="btn" disabled={syncingLoTWAction !== ''}>
                    {syncingLoTWAction === 'link' ? 'Linking...' : 'Link to logbook'}
                  </button>
                </div>
              </form>
            {/if}
          {/if}
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">External logbook sync</h2>
            <p class="card-subtitle">
              Queue background uploads or confirmation downloads for the selected logbook across external services.
            </p>
          </div>
          {#if selectedSyncLogbook}
            <span class="callsign">{selectedSyncLogbook.callsign || selectedSyncLogbook.station_callsign}</span>
          {/if}
        </div>

        <div class="card-body form-grid">
          {#if logbooksList.length === 0}
            <p class="muted">Create a logbook before triggering external sync jobs.</p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Provider</th>
                    <th>Credential scope</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each EXTERNAL_SYNC_PROVIDERS as svc (svc.value)}
                    <tr>
                      <td>
                        <strong>{svc.label}</strong>
                        <span class="muted mono"> ({svc.value})</span>
                      </td>
                      <td class="muted">{svc.scope}</td>
                      <td>
                        <div class="inline-actions">
                          <button
                            type="button"
                            class="btn btn-sm"
                            disabled={syncingProviderAction !== ''}
                            onclick={() => handleTriggerProviderSync(svc.value, 'upload')}
                          >
                            {syncingProviderAction === `${svc.value}:upload`
                              ? 'Queuing upload...'
                              : 'Upload'}
                          </button>
                          {#if svc.supportsDownload}
                            <button
                              type="button"
                              class="btn btn-sm"
                              disabled={syncingProviderAction !== ''}
                              onclick={() => handleTriggerProviderSync(svc.value, 'download')}
                            >
                              {syncingProviderAction === `${svc.value}:download`
                                ? 'Queuing download...'
                                : 'Download'}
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
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Scheduled exports & sync</h2>
            <p class="card-subtitle">
              Configure periodic background uploads and confirmation downloads for the selected logbook.
            </p>
          </div>
          {#if selectedSyncLogbook}
            <span class="callsign">{selectedSyncLogbook.callsign || selectedSyncLogbook.station_callsign}</span>
          {/if}
        </div>

        <div class="card-body form-grid">
          {#if logbooksList.length === 0}
            <p class="muted">Create a logbook before configuring scheduled sync jobs.</p>
          {:else}
            {#if syncSchedulesLoading}
              <p class="muted">Loading sync schedules...</p>
            {:else if syncSchedules.length === 0}
              <p class="muted">No scheduled sync rules configured for this logbook yet.</p>
            {:else}
              <div class="table-wrap">
                <table class="data-table">
                  <thead>
                    <tr>
                      <th>Provider</th>
                      <th>Status</th>
                      <th>Direction</th>
                      <th>Interval</th>
                      <th>Last run (UTC)</th>
                      <th>Last result</th>
                      <th>Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each syncSchedules as sched (sched.id || sched.provider)}
                      <tr>
                        <td>
                          <strong>{providerLabel(sched.provider)}</strong>
                          <span class="muted mono"> ({sched.provider})</span>
                        </td>
                        <td>
                          <StatusBadge
                            variant={sched.enabled ? 'confirmed' : 'unworked'}
                            label={sched.enabled ? 'Enabled' : 'Paused'}
                          />
                        </td>
                        <td class="mono">{sched.direction || 'upload'}</td>
                        <td class="mono">{formatIntervalMinutes(sched.interval_minutes)}</td>
                        <td class="mono">{formatIsoDate(sched.last_run_at)}</td>
                        <td class="muted">{sched.last_result || '-'}</td>
                        <td>
                          <button
                            type="button"
                            class="btn btn-sm"
                            onclick={() => populateScheduleForm(sched)}
                          >
                            Edit
                          </button>
                        </td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}

            <form class="provider-block form-grid" onsubmit={handleSaveSyncSchedule} novalidate>
              <h3>Save sync schedule</h3>
              <div class="form-row">
                <div class="field">
                  <label for="sched-provider">Provider</label>
                  <select id="sched-provider" class="select" bind:value={schedProvider}>
                    {#each SCHEDULE_PROVIDERS as opt}
                      <option value={opt.value}>{opt.label}</option>
                    {/each}
                  </select>
                </div>
                <div class="field">
                  <label for="sched-direction">Direction</label>
                  <select id="sched-direction" class="select" bind:value={schedDirection}>
                    <option value="upload">Upload QSOs</option>
                    <option value="download">Download confirmations</option>
                    <option value="both">Upload and download</option>
                  </select>
                </div>
                <div class="field">
                  <label for="sched-interval">Interval (minutes)</label>
                  <input
                    id="sched-interval"
                    type="number"
                    min="5"
                    max="10080"
                    step="5"
                    class="input mono"
                    bind:value={schedIntervalMinutes}
                    required
                  />
                  <span class="field-hint">5 to 10080 minutes (7 days).</span>
                </div>
              </div>

              <label class="checkbox-row">
                <input type="checkbox" bind:checked={schedEnabled} />
                <span>Enable automatic background sync for this provider</span>
              </label>

              <div class="form-actions">
                <button
                  type="submit"
                  class="btn btn-primary"
                  disabled={savingSection === 'sync-schedules'}
                >
                  {savingSection === 'sync-schedules' ? 'Saving...' : 'Save schedule'}
                </button>
              </div>
            </form>
          {/if}
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Callsign-scoped LoTW certificates</h2>
            <p class="card-subtitle">
              Certificates attach by callsign and serve every logbook under it. Signing and renewals run in pure Go with no TQSL binary required.
            </p>
          </div>
          <StatusBadge
            variant={lotwCerts.length > 0 ? 'confirmed' : 'unworked'}
            label={`${lotwCerts.length} ${lotwCerts.length === 1 ? 'certificate' : 'certificates'}`}
          />
        </div>

        <div class="card-body form-grid">
          {#if providersLoading}
            <p class="muted">Loading LoTW certificates...</p>
          {:else if lotwCerts.length === 0}
            <p class="muted">
              No LoTW callsign certificates uploaded yet. Export a .p12 file from TQSL and upload it below.
            </p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Callsign</th>
                    <th>Serial</th>
                    <th>Status</th>
                    <th>QSO date range</th>
                    <th>Expires (UTC)</th>
                    <th>Last upload</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each lotwCerts as cert (cert.id)}
                    {@const badge = certBadge(cert)}
                    <tr>
                      <td>
                        <span class="callsign">{cert.callsign}</span>
                        {#if cert.dxcc}
                          <div class="muted mono">DXCC {cert.dxcc}</div>
                        {/if}
                      </td>
                      <td class="mono">{cert.serial || '-'}</td>
                      <td>
                        <StatusBadge variant={badge.variant} label={badge.label} />
                      </td>
                      <td class="mono">
                        {formatDateOnly(cert.qso_start_date)} to {cert.qso_end_date ? formatDateOnly(cert.qso_end_date) : formatDateOnly(cert.not_after)}
                      </td>
                      <td class="mono">{formatIsoDate(cert.not_after)}</td>
                      <td>
                        <div class="mono">{formatIsoDate(cert.last_upload_at)}</div>
                        {#if cert.last_upload_status}
                          <div class="muted">{cert.last_upload_status}</div>
                        {/if}
                      </td>
                      <td>
                        <div class="inline-actions">
                          <button
                            type="button"
                            class="btn btn-sm"
                            disabled={cert.expired || savingSection === 'lotw-renew'}
                            title={cert.expired ? 'Expired certificates cannot be renewed' : 'Request certificate renewal'}
                            onclick={() => startRenewalConfirm(cert)}
                          >
                            Renew (.tq5)
                          </button>
                          <button
                            type="button"
                            class="btn btn-danger btn-sm"
                            disabled={deletingCertId === cert.id}
                            onclick={() => handleDeleteLoTWCert(cert)}
                          >
                            {deletingCertId === cert.id ? 'Deleting...' : 'Delete'}
                          </button>
                        </div>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}

          {#if renewingCert}
            <form class="alert alert-error renewal-box" role="alert" onsubmit={handleRequestRenewal} novalidate>
              <div class="form-grid" style="width: 100%;">
                <strong>
                  Confirm certificate renewal for <span class="callsign">{renewingCert.callsign}</span>
                </strong>
                <p class="renewal-warning-text">
                  {lotwRenewalWarning || 'Requesting a renewal immediately invalidates your current certificate.'}
                </p>
                <div class="field">
                  <label for="lotw-renewal-email">Email address for ARRL .tq6 delivery</label>
                  <input
                    id="lotw-renewal-email"
                    type="email"
                    class="input"
                    bind:value={renewalEmail}
                    placeholder="operator@example.org"
                    required
                  />
                </div>
                <label class="checkbox-row">
                  <input type="checkbox" bind:checked={renewalAcknowledged} />
                  <span>
                    I understand that requesting a renewal immediately invalidates my current certificate.
                  </span>
                </label>
                <div class="inline-actions">
                  <button
                    type="submit"
                    class="btn btn-danger"
                    disabled={!renewalAcknowledged || !renewalEmail.trim() || savingSection === 'lotw-renew'}
                  >
                    {savingSection === 'lotw-renew'
                      ? 'Submitting renewal...'
                      : 'Confirm renewal request (.tq5)'}
                  </button>
                  <button
                    type="button"
                    class="btn"
                    onclick={cancelRenewalConfirm}
                  >
                    Cancel
                  </button>
                </div>
              </div>
            </form>
          {/if}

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
                  bind:this={p12InputEl}
                  onchange={(e) => {
                    p12File = e.currentTarget.files?.[0] || null;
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
                <button
                  type="submit"
                  class="btn btn-primary"
                  disabled={!p12File || savingSection === 'lotw-p12'}
                >
                  {savingSection === 'lotw-p12' ? 'Uploading...' : 'Upload .p12 certificate'}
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
                  bind:this={tq6InputEl}
                  onchange={(e) => {
                    tq6File = e.currentTarget.files?.[0] || null;
                  }}
                />
              </div>
              <div class="inline-actions">
                <button
                  type="submit"
                  class="btn btn-primary"
                  disabled={!tq6File || savingSection === 'lotw-tq6'}
                >
                  {savingSection === 'lotw-tq6' ? 'Pairing...' : 'Upload .tq6 response'}
                </button>
              </div>
            </form>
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

  .prior-row .input,
  .prior-row .select {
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

  .renewal-warning-text {
    white-space: pre-line;
    margin: 0;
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
