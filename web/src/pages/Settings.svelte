<script>
  import { AlertTriangle, Copy, Pencil, Plus, RefreshCw, Save, Star, Trash2, X } from '@lucide/svelte';
  import { api, ApiError } from '../lib/api.js';
  import { formatNumber, formatNumbersInText } from '../lib/format.js';
  import { lookupGrid } from '../lib/refdata.js';
  import AwardRefInput from '../lib/components/AwardRefInput.svelte';
  import BandCheckboxMatrix from '../lib/components/BandCheckboxMatrix.svelte';
  import CallbookOrderList from '../lib/components/CallbookOrderList.svelte';
  import DxccSelect from '../lib/components/DxccSelect.svelte';
  import StatusBadge from '../lib/components/StatusBadge.svelte';
  import TabBar from '../lib/components/TabBar.svelte';

  let {
    bootstrap = null,
    activeLogbook = null,
    onRefresh = null,
    initialTab = 'profile',
    navigationNonce = 0,
    displayPrefs = null
  } = $props();

  const MAIN_TABS = [
    { id: 'profile', label: 'Profile & Callsigns' },
    { id: 'preferences', label: 'Preferences' },
    { id: 'logbooks', label: 'Logbooks' },
    { id: 'locations', label: 'Station Locations' },
    { id: 'radios', label: 'Radios' },
    { id: 'antennas', label: 'Antennas' },
    { id: 'lotw-certs', label: 'LoTW Certificates' },
    { id: 'api-keys', label: 'API Keys' }
  ];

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

  const ROLE_OPTIONS = [
    { value: 'officer', label: 'Officer' },
    { value: 'editor', label: 'Editor' },
    { value: 'operator', label: 'Operator' },
    { value: 'viewer', label: 'Viewer' }
  ];

  const ROLE_BADGE_MAP = {
    officer: { variant: 'confirmed', label: 'Officer' },
    editor: { variant: 'queued', label: 'Editor' },
    operator: { variant: 'worked', label: 'Operator' },
    viewer: { variant: 'unworked', label: 'Viewer' }
  };

  const ANTENNA_TYPE_SUGGESTIONS = [
    'Dipole',
    'EFHW',
    'Yagi',
    'Vertical',
    'Loop',
    'Hexbeam',
    'Beam',
    'Wire',
    'Whip',
    'Magnetic Loop'
  ];

  function mapInitialTab(tab) {
    if (tab === 'logbooks' || tab === 'providers') return 'logbooks';
    if (tab === 'locations' || tab === 'station') return 'locations';
    if (tab === 'radios' || tab === 'equipment') return 'radios';
    if (tab === 'antennas') return 'antennas';
    if (tab === 'profile' || tab === 'preferences' || tab === 'api-keys' || tab === 'lotw-certs') return tab;
    return 'profile';
  }

  let activeTab = $state('profile'); // 'profile' | 'preferences' | 'logbooks' | 'locations' | 'radios' | 'antennas' | 'providers' | 'lotw-certs' | 'api-keys'

  // User preferences state
  let prefPalette = $state('');
  let prefUnits = $state('');
  let prefDateFormat = $state('');
  let prefCallbookCustom = $state(false);
  let prefCallbookOrder = $state(['qrz', 'hamqth', 'qrzru', 'callook']);
  let prefRadioTimeoutSec = $state(180);
  let prefShowDashboardMap = $state('inherit'); // 'inherit' | 'true' | 'false'
  let prefEmailFailedLogin = $state(true);
  let prefEmailQSLDigest = $state(false);
  let prefEmailContestReminders = $state(false);
  let prefWatchedContests = $state([]);

  // Per-logbook edit & OQRS state
  let editLogbookName = $state('');
  let editLogbookCallsign = $state('');
  let editLogbookDescription = $state('');
  let oqrsEnabled = $state(false);
  let oqrsNotifyEmail = $state(true);
  let oqrsNote = $state('');
  let oqrsAllowBureau = $state(true);
  let oqrsAllowDirect = $state(true);
  let oqrsAllowElectronic = $state(false);
  let oqrsAutoMatch = $state(true);
  let oqrsAutoMatchDirect = $state(true);
  let oqrsLinkCopied = $state(false);

  let availableContests = $derived(Array.isArray(bootstrap?.contests) ? bootstrap.contests : []);
  let instanceDefaults = $derived(bootstrap?.app_defaults || {});

  $effect(() => {
    const p = bootstrap?.preferences;
    if (!p) return;
    prefPalette = p.palette || '';
    prefUnits = p.units || '';
    prefDateFormat = p.date_format || '';
    prefCallbookCustom = Array.isArray(p.callbook_order) && p.callbook_order.length > 0;
    prefCallbookOrder = prefCallbookCustom
      ? [...p.callbook_order]
      : [...(instanceDefaults.callbook_order || ['qrz', 'hamqth', 'qrzru', 'callook'])];
    prefRadioTimeoutSec = Number(p.radio_timeout_sec) || 180;
    prefShowDashboardMap =
      p.show_dashboard_map === true ? 'true' : p.show_dashboard_map === false ? 'false' : 'inherit';
    prefEmailFailedLogin = p.email_failed_login !== false;
    prefEmailQSLDigest = Boolean(p.email_qsl_digest);
    prefEmailContestReminders = Boolean(p.email_contest_reminders);
    prefWatchedContests = Array.isArray(p.watched_contests) ? [...p.watched_contests] : [];
  });

  $effect(() => {
    const lb = selectedMembersLogbook;
    if (!lb) return;
    editLogbookName = lb.name || '';
    editLogbookCallsign = lb.callsign || lb.station_callsign || '';
    editLogbookDescription = lb.description || '';
    oqrsEnabled = Boolean(lb.oqrs_enabled);
    oqrsNotifyEmail = lb.oqrs_notify_email !== false;
    oqrsNote = lb.oqrs_note || '';
    oqrsAllowBureau = lb.oqrs_allow_bureau !== false;
    oqrsAllowDirect = lb.oqrs_allow_direct !== false;
    oqrsAllowElectronic = Boolean(lb.oqrs_allow_electronic);
    oqrsAutoMatch = lb.oqrs_auto_match !== false;
    oqrsAutoMatchDirect = lb.oqrs_auto_match_direct !== false;
    oqrsLinkCopied = false;
  });

  function toggleWatchedContest(name) {
    if (prefWatchedContests.includes(name)) {
      prefWatchedContests = prefWatchedContests.filter((c) => c !== name);
    } else {
      prefWatchedContests = [...prefWatchedContests, name];
    }
  }

  async function handleSavePreferences(event) {
    event.preventDefault();
    clearFeedback();
    savingSection = 'preferences';
    try {
      const preferences = {
        palette: prefPalette,
        units: prefUnits,
        date_format: prefDateFormat,
        callbook_order: prefCallbookCustom ? prefCallbookOrder : [],
        radio_timeout_sec: Number(prefRadioTimeoutSec) || 180,
        show_dashboard_map:
          prefShowDashboardMap === 'true' ? true : prefShowDashboardMap === 'false' ? false : null,
        email_failed_login: prefEmailFailedLogin,
        email_qsl_digest: prefEmailQSLDigest,
        email_contest_reminders: prefEmailContestReminders,
        watched_contests: prefWatchedContests
      };
      await api.put('/me', { preferences });
      sectionMessage = 'User preferences saved.';
      await refreshParent();
    } catch (err) {
      sectionError = err instanceof ApiError ? err.message : 'Could not save preferences.';
    } finally {
      savingSection = '';
    }
  }

  async function handleCopyOQRSLink() {
    const lb = selectedMembersLogbook;
    const call = (lb?.callsign || lb?.station_callsign || '').trim().toUpperCase();
    if (!call || typeof window === 'undefined') return;
    const fullUrl = `${window.location.origin}/oqrs/${encodeURIComponent(call)}`;
    try {
      await navigator.clipboard.writeText(fullUrl);
      oqrsLinkCopied = true;
      window.setTimeout(() => {
        oqrsLinkCopied = false;
      }, 2500);
    } catch {
      sectionError = `Could not copy to clipboard. Share ${fullUrl} manually.`;
    }
  }

  async function handleUpdateLogbookDetails(event) {
    event.preventDefault();
    clearFeedback();
    const lb = selectedMembersLogbook;
    if (!lb?.id) return;
    const name = editLogbookName.trim();
    const call = editLogbookCallsign.trim().toUpperCase();
    if (!name || !call) {
      sectionError = 'Enter both a logbook name and a station callsign.';
      return;
    }

    editLogbookCallsign = call;
    savingSection = 'logbook-edit';
    try {
      await api.put(`/logbooks/${encodeURIComponent(lb.id)}`, {
        name,
        callsign: call,
        is_club: lb.kind === 'club' || Boolean(lb.is_club),
        description: editLogbookDescription.trim()
      });
      sectionMessage = `Updated logbook "${name}" (${call}).`;
      await refreshParent();
    } catch (err) {
      sectionError = err instanceof ApiError ? err.message : 'Could not update logbook details.';
    } finally {
      savingSection = '';
    }
  }

  async function handleSaveLogbookOQRS(event) {
    event.preventDefault();
    clearFeedback();
    const lb = selectedMembersLogbook;
    if (!lb?.id) return;
    savingSection = 'oqrs';
    try {
      await api.put(`/logbooks/${encodeURIComponent(lb.id)}`, {
        name: lb.name,
        callsign: lb.callsign || lb.station_callsign,
        is_club: lb.kind === 'club' || Boolean(lb.is_club),
        description: lb.description || '',
        oqrs_enabled: oqrsEnabled,
        oqrs_notify_email: oqrsNotifyEmail,
        oqrs_note: oqrsNote.trim(),
        oqrs_allow_bureau: oqrsAllowBureau,
        oqrs_allow_direct: oqrsAllowDirect,
        oqrs_allow_electronic: oqrsAllowElectronic,
        oqrs_auto_match: oqrsAutoMatch,
        oqrs_auto_match_direct: oqrsAutoMatch ? oqrsAutoMatchDirect : false
      });
      sectionMessage = `Saved OQRS settings for "${lb.name}".`;
      await refreshParent();
    } catch (err) {
      sectionError = err instanceof ApiError ? err.message : 'Could not save OQRS settings.';
    } finally {
      savingSection = '';
    }
  }

  $effect(() => {
    const _n = navigationNonce;
    activeTab = mapInitialTab(initialTab);
  });

  // Sticky section feedback
  let savingSection = $state('');
  let sectionMessage = $state('');
  let sectionError = $state('');

  // Profile & Callsigns state
  let username = $state('');
  let operatorName = $state('');
  let nickname = $state('');
  let activeCallsign = $state('');
  let email = $state('');
  let timezone = $state('UTC');
  let currentPassword = $state('');
  let newPassword = $state('');
  let callsignsList = $state([]);
  let newCallsign = $state('');
  let newCallsignActive = $state(false);
  let editingCallsignId = $state('');
  let editCallsignValue = $state('');
  let deletingCallsignId = $state('');

  // API Keys state
  let apiKeys = $state([]);
  let apiKeysLoading = $state(false);
  let apiKeysLoaded = $state(false);
  let newKeyName = $state('');
  const API_KEY_SCOPE_OPTIONS = [
    { id: 'read', label: 'Read', hint: 'Read QSOs, logbooks, stats, and awards' },
    { id: 'write', label: 'Write', hint: 'Log, edit, and delete QSOs' },
    { id: 'import', label: 'Import', hint: 'Upload ADIF and SimpleFLE logs' },
    { id: 'export', label: 'Export', hint: 'Download ADIF, CSV, KML, and Cabrillo' },
    { id: 'sync', label: 'Sync', hint: 'Trigger LoTW and external logbook syncs' }
  ];

  let newKeyScopes = $state(['read', 'write']);

  function toggleNewKeyScope(scopeId) {
    if (newKeyScopes.includes(scopeId)) {
      newKeyScopes = newKeyScopes.filter((s) => s !== scopeId);
    } else {
      newKeyScopes = [...newKeyScopes, scopeId];
    }
  }
  let newKeyExpires = $state('');
  let createdRawKey = $state('');
  let revokingKeyId = $state('');

  // Logbooks & Club Roles state
  let logbooksList = $state([]);
  let newLogbookName = $state('');
  let newLogbookCallsign = $state('');
  let newLogbookKind = $state('personal');
  let newLogbookDescription = $state('');

  // Club Member / Role Manager state
  let membersLogbookId = $state('');
  let logbookMembers = $state([]);
  let membersLoading = $state(false);
  let newMemberUsername = $state('');
  let newMemberRole = $state('operator');
  let updatingMemberUserId = $state('');
  let removingMemberUserId = $state('');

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
  let allLocationsList = $state([]);
  let allLocationsLoaded = $state(false);
  let locOwnerType = $state('user');
  let locOwnerId = $state('');
  let locDefaultRadioId = $state('');
  let locDefaultAntennaId = $state('');
  let locIsDefault = $state(false);
  let locLinkedLogbookIds = $state([]);
  let locDefaultLogbookIds = $state([]);
  let locTagPickerValue = $state('');
  let personalManageableLogbooks = $derived(
    logbooksList.filter((lb) => !lb.is_club && lb.kind !== 'club')
  );
  let locatingGrid = $state(false);
  let lookingUpLocGrid = $state(false);
  let showReapplyConfirm = $state(false);
  let reapplyConfirmed = $state(false);
  let confirmingDeleteLocation = $state(false);
  let deletingLocation = $state(false);

  // Radios & Antennas state
  let radiosList = $state([]);
  let antennasList = $state([]);
  let equipmentLoading = $state(false);
  let equipmentLoaded = $state(false);

  let editingRadioId = $state('');
  let radioName = $state('');
  let radioManufacturer = $state('');
  let radioModel = $state('');
  let radioSerialNumber = $state('');
  let radioMaxPower = $state('');
  let radioPurchaseDate = $state('');
  let radioEnabled = $state(true);
  let radioBands = $state([]);
  let radioNotes = $state('');
  let radioOwner = $state('user'); // 'user' | 'logbook:<id>'
  let togglingRadioId = $state('');
  let deletingRadioId = $state('');

  let editingAntennaId = $state('');
  let antennaName = $state('');
  let antennaType = $state('');
  let antennaMaxPower = $state('');
  let antennaPurchaseDate = $state('');
  let antennaEnabled = $state(true);
  let antennaBands = $state([]);
  let antennaNotes = $state('');
  let antennaOwner = $state('user'); // 'user' | 'logbook:<id>'
  let togglingAntennaId = $state('');
  let deletingAntennaId = $state('');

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
    { value: 'qrz_logbook', label: 'QRZ.com Logbook', userLabel: 'Callsign (optional)', secretLabel: 'Logbook API key', supportsEndpoint: false, supportsRealtime: true },
    { value: 'clublog', label: 'ClubLog (Realtime)', userLabel: 'Note (uses linked ClubLog account)', hideSecret: true, supportsEndpoint: false, supportsRealtime: true },
    { value: 'hrdlog', label: 'HRDlog', userLabel: 'Callsign', secretLabel: 'Upload code', supportsEndpoint: false, supportsRealtime: true },
    {
      value: 'eqsl_qth',
      label: 'eQSL.cc QTH Nickname',
      userLabel: 'QTH Nickname',
      userPlaceholder: 'e.g. Home, Portable',
      hideSecret: true,
      supportsEndpoint: false,
      supportsRealtime: false,
      hint: 'Matches the QTH Nickname configured on eQSL.cc (sent as APP_EQSL_QTH_NICKNAME on upload and QTHNickname on download). Uses your linked eQSL.cc account credentials.'
    },
    { value: 'webadif', label: 'WebADIF / QO-100', userLabel: 'Station ID (optional)', secretLabel: 'API key', supportsEndpoint: true, supportsRealtime: true },
    {
      value: 'potacat',
      label: 'POTACAT',
      userLabel: 'Username (optional)',
      secretLabel: 'API token',
      supportsEndpoint: true,
      supportsRealtime: true,
      hint: 'Uploads all QSOs from this location. Defaults to https://api.potacat.com/v1/contacts.'
    },
    {
      value: 'dxqso',
      label: 'DxQSO',
      userLabel: 'Username (optional)',
      secretLabel: 'Station token or API key',
      supportsEndpoint: true,
      hint: 'Enter your DxQSO station token or account API key without the "Bearer " prefix. Defaults to https://api.dxqso.net/upload.'
    },
    { value: 'dcl', label: 'DARC DCL', userLabel: 'Username (optional)', secretLabel: 'API key', supportsEndpoint: true },
    {
      value: 'hamqth',
      label: 'HamQTH',
      userLabel: 'Username (optional for API key)',
      secretLabel: 'API key (hqk_...) or password',
      supportsEndpoint: false,
      hint: 'An hqk_... API key is recommended (leave username blank). Password login requires a username.'
    }
  ];

  const EXTERNAL_SYNC_PROVIDERS = [
    { value: 'qrz', aliases: ['qrz', 'qrz_logbook'], label: 'QRZ.com Logbook', scope: 'Station location API key or linked account', supportsDownload: true },
    { value: 'clublog', aliases: ['clublog'], label: 'ClubLog', scope: 'Linked account', supportsDownload: true, hint: 'Uses your operator callsign and a ClubLog v1 API token (cl_...).' },
    { value: 'eqsl', aliases: ['eqsl', 'eqsl_qth'], label: 'eQSL.cc', scope: 'Linked account + optional QTH Nickname per station location', supportsDownload: true },
    { value: 'hrdlog', aliases: ['hrdlog'], label: 'HRDlog', scope: 'Station location upload code or linked account', supportsDownload: false },
    { value: 'hamqth', aliases: ['hamqth'], label: 'HamQTH', scope: 'Linked account or station location', supportsDownload: false },
    { value: 'dxqso', aliases: ['dxqso'], label: 'DxQSO', scope: 'Station location or linked account', supportsDownload: false },
    { value: 'potacat', aliases: ['potacat'], label: 'POTACAT', scope: 'Station location or linked account', supportsDownload: false },
    { value: 'dcl', aliases: ['dcl'], label: 'DARC DCL', scope: 'Station location or linked account', supportsDownload: false },
    { value: 'webadif', aliases: ['webadif'], label: 'WebADIF / QO-100', scope: 'Station location API key', supportsDownload: false }
  ];

  let clubStationsEnabled = $derived(instanceDefaults.enable_club_stations !== false);
  let oqrsFeatureEnabled = $derived(instanceDefaults.enable_oqrs !== false);
  let dclEnabled = $derived(instanceDefaults.enable_dcl !== false);

  const CALLBOOK_PROVIDERS = [
    { value: 'qrz_xml', label: 'QRZ.com XML Callbook' },
    { value: 'qrzru_xml', label: 'QRZ.ru XML Callbook' },
    { value: 'hamqth', label: 'HamQTH' }
  ];

  const CALLBOOK_PROVIDER_SET = new Set(['qrz_xml', 'qrzru_xml', 'hamqth']);

  const LOGBOOK_SYNC_PROVIDERS = [
    {
      value: 'lotw',
      label: 'ARRL LoTW',
      supportsDownload: true,
      supportsEditDelete: false,
      hint: 'Uploads use callsign certificates; account is used for confirmation downloads.'
    },
    {
      value: 'qrz',
      label: 'QRZ.com Logbook',
      supportsDownload: true,
      supportsEditDelete: true,
      hint: ''
    },
    {
      value: 'clublog',
      label: 'ClubLog',
      supportsDownload: true,
      supportsEditDelete: true,
      hint: 'Uses your operator callsign and a ClubLog v1 API token (cl_...).'
    },
    {
      value: 'eqsl',
      label: 'eQSL.cc',
      supportsDownload: true,
      supportsEditDelete: false,
      hint: 'For multiple eQSL accounts/locations, set each station location’s QTH Nickname under Station Locations → Location credentials → eQSL.cc QTH Nickname.'
    },
    { value: 'hrdlog', label: 'HRDlog', supportsDownload: false, supportsEditDelete: true, hint: '' },
    { value: 'hamqth', label: 'HamQTH', supportsDownload: false, supportsEditDelete: true, hint: '' },
    { value: 'dxqso', label: 'DxQSO', supportsDownload: false, supportsEditDelete: true, hint: '' },
    { value: 'potacat', label: 'POTACAT', supportsDownload: false, supportsEditDelete: true, hint: '' },
    { value: 'dcl', label: 'DARC DCL', supportsDownload: false, supportsEditDelete: false, hint: '' },
    {
      value: 'webadif',
      label: 'WebADIF / QO-100',
      supportsDownload: false,
      supportsEditDelete: false,
      hint: ''
    }
  ];

  let visibleLogbookSyncProviders = $derived(
    dclEnabled ? LOGBOOK_SYNC_PROVIDERS : LOGBOOK_SYNC_PROVIDERS.filter((opt) => opt.value !== 'dcl')
  );

  // User-scoped callbook credentials (Preferences tab)
  let newCallbookProvider = $state('qrz_xml');
  let newCallbookLabel = $state('');
  let newCallbookUsername = $state('');
  let newCallbookSecret = $state('');

  let callbookAccounts = $derived(
    providerAccounts.filter(
      (acct) =>
        String(acct.owner_type || 'user') === 'user' &&
        CALLBOOK_PROVIDER_SET.has(String(acct.provider || '').toLowerCase())
    )
  );

  // Reusable logbook sync accounts (Logbooks tab)
  let newSyncProvider = $state('lotw');
  let newSyncLabel = $state('');
  let newSyncUsername = $state('');
  let newSyncSecret = $state('');
  let logbookProviderLinks = $state([]);
  let logbookSyncLoading = $state(false);
  let logbookSyncDrafts = $state({});
  let savingLogbookSyncProvider = $state('');
  let reconcilingSyncProvider = $state('');
  let hamqthReplaceModalOpen = $state(false);
  let hamqthReplacing = $state(false);
  let hamqthReplaceError = $state('');

  let reusableSyncAccounts = $derived(
    providerAccounts.filter((acct) => {
      const p = String(acct.provider || '').toLowerCase();
      if (p === 'qrz_xml' || p === 'qrzru_xml') return false;
      if (!dclEnabled && p === 'dcl') return false;
      return true;
    })
  );

  function syncAccountsForProvider(provider) {
    const key = String(provider || '').toLowerCase();
    return reusableSyncAccounts.filter((acct) => String(acct.provider || '').toLowerCase() === key);
  }

  let visibleProviderOptions = $derived(
    dclEnabled ? PROVIDER_OPTIONS : PROVIDER_OPTIONS.filter((opt) => opt.value !== 'dcl')
  );

  let visibleLocationCredProviders = $derived(
    dclEnabled ? LOCATION_CRED_PROVIDERS : LOCATION_CRED_PROVIDERS.filter((opt) => opt.value !== 'dcl')
  );

  let visibleScheduleProviders = $derived(
    dclEnabled ? SCHEDULE_PROVIDERS : SCHEDULE_PROVIDERS.filter((opt) => opt.value !== 'dcl')
  );

  let configuredExternalSyncProviders = $derived.by(() => {
    const saved = new Set();
    for (const acct of providerAccounts) {
      if (acct?.provider) saved.add(String(acct.provider).toLowerCase());
    }
    for (const cred of syncLocationCreds) {
      if (cred?.provider) saved.add(String(cred.provider).toLowerCase());
    }
    return EXTERNAL_SYNC_PROVIDERS.filter(
      (svc) => (dclEnabled || svc.value !== 'dcl') && svc.aliases.some((alias) => saved.has(alias))
    );
  });

  // Station-location credentials state
  let locationCreds = $state([]);
  let syncLocationCreds = $state([]);
  let locationCredsLoading = $state(false);
  let locCredProvider = $state('qrz_logbook');
  let locCredUsername = $state('');
  let locCredSecret = $state('');
  let showLocCredSecret = $state(false);
  let locCredEndpoint = $state('');
  let locCredRealtime = $state(false);
  let deletingLocCredProvider = $state('');

  // Sync Providers & LoTW state
  let providersLoading = $state(false);
  let providersLoaded = $state(false);
  let providersError = $state('');
  let lotwCertsLoading = $state(false);
  let lotwCertsLoaded = $state(false);
  let callbookFeedback = $state('');
  let callbookError = $state('');
  let providerAccounts = $state([]);
  let newProviderType = $state('lotw');
  let newProviderLabel = $state('');
  let newProviderUsername = $state('');
  let newProviderSecret = $state('');
  let deletingAccountId = $state('');

  // LoTW & External Logbook Sync state
  let syncLogbookId = $state('');
  let linkAccountId = $state('');
  let downloadSinceDate = $state('');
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
  let pendingCertRequests = $state([]);
  let newReqCallsign = $state('');
  let newReqDXCC = $state('291');
  let newReqName = $state('');
  let newReqEmail = $state('');
  let newReqAddress1 = $state('');
  let newReqCity = $state('');
  let newReqState = $state('');
  let newReqPostal = $state('');
  let newReqCountry = $state('United States');
  let newReqQsoStart = $state('');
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

  let selectedMembersLogbook = $derived(
    logbooksList.find((lb) => String(lb.id) === String(membersLogbookId)) ||
      activeLogbook ||
      logbooksList[0] ||
      null
  );

  let canManageSelectedMembers = $derived(
    String(selectedMembersLogbook?.role || '').toLowerCase() === 'officer'
  );

  let selectedSyncLogbook = $derived(
    logbooksList.find((lb) => String(lb.id) === String(syncLogbookId)) ||
      activeLogbook ||
      logbooksList[0] ||
      null
  );

  let syncLogbookLocations = $derived.by(() => {
    if (!selectedSyncLogbook?.id) return [];
    if (Array.isArray(selectedSyncLogbook.locations) && selectedSyncLogbook.locations.length > 0) {
      return selectedSyncLogbook.locations;
    }
    return locationsList.filter(
      (loc) => String(loc.logbook_id) === String(selectedSyncLogbook.id)
    );
  });

  let lotwProviderAccounts = $derived(
    providerAccounts.filter((acct) => String(acct.provider).toLowerCase() === 'lotw')
  );

  let renewingCert = $derived(
    lotwCerts.find((c) => String(c.id) === String(renewingCertId)) || null
  );

  let unifiedLocations = $derived.by(() => {
    let base;
    if (allLocationsLoaded) {
      base = allLocationsList;
    } else {
      const seen = new Map();
      for (const lb of logbooksList) {
        for (const loc of Array.isArray(lb.locations) ? lb.locations : []) {
          if (!seen.has(String(loc.id))) {
            seen.set(String(loc.id), loc);
          }
        }
      }
      for (const loc of locationsList) {
        if (!seen.has(String(loc.id))) {
          seen.set(String(loc.id), loc);
        }
      }
      base = Array.from(seen.values());
    }
    if (!clubStationsEnabled) {
      return base.filter((loc) => loc.owner_type !== 'logbook');
    }
    return base;
  });

  let selectedLocationObj = $derived(
    unifiedLocations.find((loc) => String(loc.id) === String(selectedLocationId)) || null
  );

  let isEditingClubLocation = $derived(
    creatingLocation
      ? locOwnerType === 'logbook'
      : selectedLocationObj?.owner_type === 'logbook'
  );

  let editingClubLogbookId = $derived(
    creatingLocation
      ? (locOwnerType === 'logbook' ? String(locOwnerId) : '')
      : (selectedLocationObj?.owner_type === 'logbook' ? String(selectedLocationObj.owner_id || selectedLocationObj.logbook_id || '') : '')
  );

  let selectedLocationPrimaryLogbookId = $derived.by(() => {
    if (creatingLocation || !selectedLocationObj) return '';
    if (selectedLocationObj.owner_type === 'logbook') {
      return String(selectedLocationObj.owner_id || selectedLocationObj.logbook_id || '');
    }
    if (Array.isArray(selectedLocationObj.logbook_ids) && selectedLocationObj.logbook_ids.length > 0) {
      return String(selectedLocationObj.logbook_ids[0]);
    }
    return selectedLocationObj.logbook_id ? String(selectedLocationObj.logbook_id) : '';
  });

  let unlinkedPersonalLogbooks = $derived(
    personalManageableLogbooks.filter((lb) => !locLinkedLogbookIds.includes(String(lb.id)))
  );

  let manageableClubLogbooks = $derived(
    clubStationsEnabled
      ? logbooksList.filter(
          (lb) =>
            (lb.is_club || lb.kind === 'club') &&
            (String(lb.role || '').toLowerCase() === 'officer' ||
              String(lb.role || '').toLowerCase() === 'editor')
        )
      : []
  );

  let visibleRadios = $derived(
    clubStationsEnabled
      ? radiosList
      : radiosList.filter((item) => item.owner_type !== 'logbook')
  );

  let visibleAntennas = $derived(
    clubStationsEnabled
      ? antennasList
      : antennasList.filter((item) => item.owner_type !== 'logbook')
  );

  let locationEligibleRadios = $derived.by(() => {
    let pool;
    if (isEditingClubLocation && editingClubLogbookId) {
      if (!clubStationsEnabled) return [];
      pool = radiosList.filter(
        (r) => r.owner_type === 'logbook' && String(r.owner_id) === editingClubLogbookId
      );
    } else {
      pool = radiosList.filter((r) => r.owner_type === 'user');
    }
    return pool.filter(
      (r) =>
        r.enabled !== false ||
        (locDefaultRadioId && String(r.id) === String(locDefaultRadioId))
    );
  });

  let locationEligibleAntennas = $derived.by(() => {
    let pool;
    if (isEditingClubLocation && editingClubLogbookId) {
      if (!clubStationsEnabled) return [];
      pool = antennasList.filter(
        (a) => a.owner_type === 'logbook' && String(a.owner_id) === editingClubLogbookId
      );
    } else {
      pool = antennasList.filter((a) => a.owner_type === 'user');
    }
    return pool.filter(
      (a) =>
        a.enabled !== false ||
        (locDefaultAntennaId && String(a.id) === String(locDefaultAntennaId))
    );
  });

  // Sync local state from bootstrap prop
  $effect(() => {
    if (!bootstrap) return;
    const user = bootstrap.user || bootstrap.operator;
    if (user) {
      username = user.username || '';
      operatorName = user.operator_name || '';
      nickname = user.nickname || '';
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
        !logbooksList.some((lb) => String(lb.id) === String(membersLogbookId))
      ) {
        membersLogbookId = String(activeLogbook?.id || logbooksList[0].id);
      }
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

  async function loadAllLocations() {
    try {
      const res = await api.get('/locations');
      allLocationsList = Array.isArray(res?.locations) ? res.locations : [];
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not load station locations. Try again.';
    } finally {
      allLocationsLoaded = true;
    }
  }

  $effect(() => {
    if (activeTab === 'locations' && !allLocationsLoaded) {
      loadAllLocations();
    }
  });

  $effect(() => {
    if (creatingLocation) return;
    if (unifiedLocations.length === 0) {
      selectedLocationId = '';
      locDefaultRadioId = '';
      locDefaultAntennaId = '';
      return;
    }
    if (!unifiedLocations.some((loc) => String(loc.id) === String(selectedLocationId))) {
      populateLocationForm(unifiedLocations[0]);
    }
  });

  let selectedLocCredSpec = $derived(
    LOCATION_CRED_PROVIDERS.find((p) => p.value === locCredProvider) || LOCATION_CRED_PROVIDERS[0]
  );

  let logbooksRefreshedForTab = $state(false);

  $effect(() => {
    if (activeTab === 'logbooks') {
      if (!logbooksRefreshedForTab) {
        logbooksRefreshedForTab = true;
        refreshParent();
      }
    } else {
      logbooksRefreshedForTab = false;
    }
  });

  $effect(() => {
    if (activeTab === 'logbooks' && selectedMembersLogbook?.id) {
      loadLogbookMembers(selectedMembersLogbook.id);
    } else if (!selectedMembersLogbook?.id) {
      logbookMembers = [];
    }
  });

  $effect(() => {
    if (activeTab === 'locations' && !creatingLocation && selectedLocationPrimaryLogbookId && selectedLocationId) {
      loadLocationCredentials(selectedLocationPrimaryLogbookId, selectedLocationId);
    } else if (creatingLocation || !selectedLocationId || !selectedLocationPrimaryLogbookId) {
      locationCreds = [];
    }
  });

  $effect(() => {
    if (activeTab === 'api-keys' && !apiKeysLoaded && !apiKeysLoading) {
      loadApiKeys();
    }
  });

  $effect(() => {
    if (
      (activeTab === 'radios' || activeTab === 'antennas' || activeTab === 'locations') &&
      !equipmentLoaded &&
      !equipmentLoading
    ) {
      loadEquipment();
    }
  });

  $effect(() => {
    if (
      (activeTab === 'preferences' || activeTab === 'logbooks' || activeTab === 'lotw-certs') &&
      !providersLoaded &&
      !providersLoading
    ) {
      loadProviderAccounts();
    }
  });

  $effect(() => {
    if (activeTab === 'lotw-certs' && !lotwCertsLoaded && !lotwCertsLoading) {
      loadLoTWCerts();
    }
  });

  $effect(() => {
    if (activeTab === 'logbooks' && selectedMembersLogbook?.id) {
      loadLogbookSyncState(selectedMembersLogbook.id);
    } else if (!selectedMembersLogbook?.id) {
      logbookProviderLinks = [];
      syncSchedules = [];
      logbookSyncDrafts = {};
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
    locOwnerType = loc.owner_type === 'logbook' ? 'logbook' : 'user';
    locOwnerId = loc.owner_type === 'logbook' ? String(loc.owner_id || loc.logbook_id || '') : '';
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
    locDefaultRadioId = loc.default_radio_id || '';
    locDefaultAntennaId = loc.default_antenna_id || '';
    const linked = Array.isArray(loc.logbook_ids)
      ? loc.logbook_ids.map(String)
      : (loc.logbook_id ? [String(loc.logbook_id)] : []);
    const defaults = Array.isArray(loc.default_logbook_ids)
      ? loc.default_logbook_ids.map(String)
      : (loc.is_default && loc.logbook_id ? [String(loc.logbook_id)] : []);
    locLinkedLogbookIds = linked;
    locDefaultLogbookIds = defaults;
    locIsDefault = loc.owner_type === 'logbook'
      ? defaults.includes(String(loc.owner_id || loc.logbook_id || '')) || Boolean(loc.is_default)
      : defaults.length > 0;
    locTagPickerValue = '';
    showReapplyConfirm = false;
    reapplyConfirmed = false;
    confirmingDeleteLocation = false;
  }

  function selectLocation(loc) {
    populateLocationForm(loc);
    clearFeedback();
  }

  function startNewLocation() {
    creatingLocation = true;
    selectedLocationId = '';
    locOwnerType = 'user';
    locOwnerId = '';
    locName = '';
    locCallsign = activeLogbook?.callsign || activeCallsign || '';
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
    locDefaultRadioId = '';
    locDefaultAntennaId = '';
    const defaultPersonalId =
      activeLogbook && !activeLogbook.is_club && activeLogbook.kind !== 'club'
        ? String(activeLogbook.id)
        : (personalManageableLogbooks[0] ? String(personalManageableLogbooks[0].id) : '');
    locLinkedLogbookIds = defaultPersonalId ? [defaultPersonalId] : [];
    locDefaultLogbookIds =
      unifiedLocations.length === 0 && defaultPersonalId ? [defaultPersonalId] : [];
    locIsDefault = locDefaultLogbookIds.length > 0;
    locTagPickerValue = '';
    showReapplyConfirm = false;
    reapplyConfirmed = false;
    confirmingDeleteLocation = false;
    clearFeedback();
  }

  function addLocLinkedLogbook(lbId) {
    const key = String(lbId || '').trim();
    if (!key) return;
    if (!locLinkedLogbookIds.includes(key)) {
      locLinkedLogbookIds = [...locLinkedLogbookIds, key];
    }
    locTagPickerValue = '';
  }

  function removeLocLinkedLogbook(lbId) {
    const key = String(lbId);
    locLinkedLogbookIds = locLinkedLogbookIds.filter((id) => id !== key);
    locDefaultLogbookIds = locDefaultLogbookIds.filter((id) => id !== key);
  }

  function toggleLocDefaultLogbook(lbId) {
    const key = String(lbId);
    if (!locLinkedLogbookIds.includes(key)) {
      locLinkedLogbookIds = [...locLinkedLogbookIds, key];
    }
    if (locDefaultLogbookIds.includes(key)) {
      locDefaultLogbookIds = locDefaultLogbookIds.filter((id) => id !== key);
    } else {
      locDefaultLogbookIds = [...locDefaultLogbookIds, key];
    }
  }

  function logbookLabelById(lbId) {
    const lb = logbooksList.find((entry) => String(entry.id) === String(lbId));
    if (!lb) return String(lbId);
    return `${lb.callsign || lb.station_callsign || ''} — ${lb.name}`;
  }

  function latLonToMaidenhead(lat, lon) {
    const clampedLat = Math.max(-89.9999, Math.min(89.9999, lat));
    const adjLon = lon + 180;
    const adjLat = clampedLat + 90;

    const fieldLon = Math.floor(adjLon / 20);
    const fieldLat = Math.floor(adjLat / 10);
    const squareLon = Math.floor((adjLon % 20) / 2);
    const squareLat = Math.floor(adjLat % 10);
    const subLon = Math.floor(((adjLon % 2) * 60) / 5);
    const subLat = Math.floor(((adjLat % 1) * 60) / 2.5);

    const A = 'A'.charCodeAt(0);
    const a = 'a'.charCodeAt(0);
    return (
      String.fromCharCode(A + fieldLon) +
      String.fromCharCode(A + fieldLat) +
      String(squareLon) +
      String(squareLat) +
      String.fromCharCode(a + subLon) +
      String.fromCharCode(a + subLat)
    );
  }

  function handleUseBrowserLocation() {
    clearFeedback();
    if (typeof navigator === 'undefined' || !navigator.geolocation) {
      sectionError = 'Browser geolocation is not available in this environment.';
      return;
    }
    locatingGrid = true;
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        locatingGrid = false;
        const grid = latLonToMaidenhead(pos.coords.latitude, pos.coords.longitude);
        locGrid = grid;
        sectionMessage = `Set Maidenhead grid to ${grid} from browser location.`;
        handleLocationGridLookup(false);
      },
      (err) => {
        locatingGrid = false;
        sectionError =
          err?.code === 1
            ? 'Location permission was denied. Allow location access or enter the grid manually.'
            : 'Could not read browser location. Enter your Maidenhead grid manually.';
      },
      { enableHighAccuracy: true, timeout: 10000, maximumAge: 60000 }
    );
  }

  async function handleLocationGridLookup(force = false) {
    const trimmed = locGrid.trim();
    if (trimmed.length < 4) return;
    lookingUpLocGrid = true;
    try {
      const info = await lookupGrid(trimmed);
      if (!info) return;
      if (info.dxcc && (force || !String(locDxcc).trim())) {
        locDxcc = String(info.dxcc);
      }
      if (info.cq_zone && (force || !String(locCqZone).trim())) {
        locCqZone = String(info.cq_zone);
      }
      if (info.itu_zone && (force || !String(locItuZone).trim())) {
        locItuZone = String(info.itu_zone);
      }
      if (info.state && (force || !locState.trim())) {
        locState = info.state;
      }
      if (info.county && (force || !locCounty.trim())) {
        locCounty = info.county;
      }
    } finally {
      lookingUpLocGrid = false;
    }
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
        operator_name: operatorName.trim(),
        nickname: nickname.trim(),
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

  function startEditCallsign(item) {
    clearFeedback();
    editingCallsignId = String(item.id || '');
    editCallsignValue = item.callsign || '';
  }

  function cancelEditCallsign() {
    editingCallsignId = '';
    editCallsignValue = '';
  }

  async function handleSaveEditCallsign(item) {
    clearFeedback();
    const cleaned = editCallsignValue.trim().toUpperCase();
    if (!cleaned) {
      sectionError = 'Enter a valid callsign.';
      return;
    }
    if (!item?.id) return;

    savingSection = 'callsigns';
    try {
      const res = await api.put(`/me/callsigns/${encodeURIComponent(item.id)}`, {
        callsign: cleaned
      });
      if (Array.isArray(res?.callsigns)) {
        callsignsList = res.callsigns;
      }
      if (res?.active_callsign) {
        activeCallsign = res.active_callsign;
      }
      editingCallsignId = '';
      editCallsignValue = '';
      sectionMessage = `Updated callsign to ${cleaned}.`;
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not update callsign. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleDeleteCallsign(item) {
    clearFeedback();
    if (!item?.id) return;
    deletingCallsignId = String(item.id);
    try {
      const res = await api.delete(`/me/callsigns/${encodeURIComponent(item.id)}`);
      if (Array.isArray(res?.callsigns)) {
        callsignsList = res.callsigns;
      }
      if (res?.active_callsign) {
        activeCallsign = res.active_callsign;
      }
      if (String(editingCallsignId) === String(item.id)) {
        editingCallsignId = '';
        editCallsignValue = '';
      }
      sectionMessage = `Removed callsign ${item.callsign}.`;
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not remove callsign. Try again.';
    } finally {
      deletingCallsignId = '';
    }
  }

  async function loadApiKeys() {
    apiKeysLoading = true;
    try {
      const res = await api.get('/api-keys');
      apiKeys = Array.isArray(res?.api_keys) ? res.api_keys : [];
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not load API keys. Try again.';
    } finally {
      apiKeysLoaded = true;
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

    if (newKeyScopes.length === 0) {
      sectionError = 'Select at least one scope for the API key.';
      return;
    }

    const payload = {
      name,
      scopes: newKeyScopes.join(',')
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
        is_club: clubStationsEnabled && newLogbookKind === 'club',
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
        membersLogbookId = String(created.id);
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

  let logbookDangerMode = $state(''); // '' | 'clear' | 'delete'
  let logbookDangerTarget = $state(null);
  let logbookDangerConfirmText = $state('');
  let logbookDangerBusy = $state(false);
  let logbookDangerError = $state('');

  let personalLogbookCount = $derived(
    logbooksList.filter((lb) => !(lb.is_club || lb.kind === 'club')).length
  );

  function openLogbookDangerModal(mode, lb) {
    logbookDangerMode = mode;
    logbookDangerTarget = lb;
    logbookDangerConfirmText = '';
    logbookDangerError = '';
  }

  function closeLogbookDangerModal() {
    if (logbookDangerBusy) return;
    logbookDangerMode = '';
    logbookDangerTarget = null;
    logbookDangerConfirmText = '';
    logbookDangerError = '';
  }

  async function handleConfirmLogbookDangerAction(event) {
    event.preventDefault();
    if (!logbookDangerTarget || !logbookDangerMode) return;
    const expectedName = String(logbookDangerTarget.name || '').trim();
    if (logbookDangerConfirmText.trim() !== expectedName) {
      logbookDangerError = `Type "${expectedName}" to confirm.`;
      return;
    }

    logbookDangerBusy = true;
    logbookDangerError = '';
    clearFeedback();
    const targetId = logbookDangerTarget.id;
    const targetName = logbookDangerTarget.name;
    const mode = logbookDangerMode;

    try {
      if (mode === 'clear') {
        const res = await api.delete(`/logbooks/${encodeURIComponent(targetId)}/qsos`);
        const count = Number(res?.deleted_qsos || 0);
        logbooksList = logbooksList.map((item) =>
          String(item.id) === String(targetId) ? { ...item, qso_count: 0 } : item
        );
        sectionMessage = `Cleared ${formatNumber(count, displayPrefs)} ${count === 1 ? 'QSO' : 'QSOs'} from "${targetName}".`;
      } else if (mode === 'delete') {
        const res = await api.delete(`/logbooks/${encodeURIComponent(targetId)}`);
        const count = Number(res?.deleted_qsos || 0);
        logbooksList = logbooksList.filter((item) => String(item.id) !== String(targetId));
        if (String(membersLogbookId) === String(targetId)) {
          membersLogbookId = logbooksList[0] ? String(logbooksList[0].id) : '';
        }
        sectionMessage = `Deleted logbook "${targetName}" (${formatNumber(count, displayPrefs)} ${count === 1 ? 'QSO' : 'QSOs'} removed).`;
      }
      logbookDangerMode = '';
      logbookDangerTarget = null;
      logbookDangerConfirmText = '';
      await refreshParent();
    } catch (err) {
      logbookDangerError =
        err instanceof ApiError
          ? err.message
          : mode === 'clear'
            ? 'Could not clear logbook QSOs. Try again.'
            : 'Could not delete logbook. Try again.';
    } finally {
      logbookDangerBusy = false;
    }
  }

  async function loadLogbookMembers(lbId) {
    if (!lbId) return;
    membersLoading = true;
    try {
      const res = await api.get(`/logbooks/${encodeURIComponent(lbId)}/members`);
      if (String(selectedMembersLogbook?.id) === String(lbId)) {
        logbookMembers = Array.isArray(res?.members) ? res.members : [];
      }
    } catch (err) {
      if (String(selectedMembersLogbook?.id) === String(lbId)) {
        logbookMembers = [];
        sectionError =
          err instanceof ApiError ? err.message : 'Could not load logbook members. Try again.';
      }
    } finally {
      membersLoading = false;
    }
  }

  async function handleAddMember(event) {
    event.preventDefault();
    clearFeedback();
    const lbId = selectedMembersLogbook?.id;
    if (!lbId) {
      sectionError = 'Select a logbook before managing members.';
      return;
    }
    const targetUsername = newMemberUsername.trim();
    if (!targetUsername) {
      sectionError = 'Enter a username to add or update.';
      return;
    }

    savingSection = 'members';
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(lbId)}/members`, {
        username: targetUsername,
        role: newMemberRole
      });
      if (res?.member) {
        logbookMembers = [
          ...logbookMembers.filter((m) => String(m.user_id) !== String(res.member.user_id)),
          res.member
        ];
      } else {
        await loadLogbookMembers(lbId);
      }
      newMemberUsername = '';
      sectionMessage = `Saved ${targetUsername} as ${roleMeta(newMemberRole).label.toLowerCase()} for "${selectedMembersLogbook.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not save member role. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleUpdateMemberRole(member, nextRole) {
    clearFeedback();
    const lbId = selectedMembersLogbook?.id;
    if (!lbId || !member?.user_id || member.role === nextRole) return;

    updatingMemberUserId = member.user_id;
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(lbId)}/members`, {
        user_id: member.user_id,
        role: nextRole
      });
      if (res?.member) {
        logbookMembers = logbookMembers.map((m) =>
          String(m.user_id) === String(member.user_id) ? res.member : m
        );
      } else {
        await loadLogbookMembers(lbId);
      }
      sectionMessage = `Updated ${member.username || member.user_id} to ${roleMeta(nextRole).label.toLowerCase()}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not update member role. Try again.';
    } finally {
      updatingMemberUserId = '';
    }
  }

  async function handleRemoveMember(member) {
    clearFeedback();
    const lbId = selectedMembersLogbook?.id;
    if (!lbId || !member?.user_id) return;

    removingMemberUserId = member.user_id;
    try {
      await api.delete(
        `/logbooks/${encodeURIComponent(lbId)}/members/${encodeURIComponent(member.user_id)}`
      );
      logbookMembers = logbookMembers.filter((m) => String(m.user_id) !== String(member.user_id));
      sectionMessage = `Removed ${member.username || member.user_id} from "${selectedMembersLogbook.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not remove member. Try again.';
    } finally {
      removingMemberUserId = '';
    }
  }

  async function handleSaveLocation(event) {
    event.preventDefault();
    clearFeedback();
    if (!locName.trim() || !locCallsign.trim()) {
      sectionError = 'Location name and station callsign are required.';
      return;
    }

    const isClubLoc = isEditingClubLocation;
    if (isClubLoc && !editingClubLogbookId) {
      sectionError = 'Select a club logbook for this club station location.';
      return;
    }

    const linkedIds = isClubLoc ? [editingClubLogbookId] : [...locLinkedLogbookIds];
    const defaultIds = isClubLoc
      ? (locIsDefault ? [editingClubLogbookId] : [])
      : locDefaultLogbookIds.filter((id) => linkedIds.includes(id));

    const payload = {
      owner_type: isClubLoc ? 'logbook' : 'user',
      owner_id: isClubLoc ? editingClubLogbookId : '',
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
      default_radio_id: locDefaultRadioId || null,
      default_antenna_id: locDefaultAntennaId || null,
      is_default: isClubLoc ? locIsDefault : defaultIds.length > 0,
      logbook_ids: linkedIds,
      default_logbook_ids: defaultIds
    };

    savingSection = 'locations';
    try {
      if (creatingLocation || !selectedLocationId) {
        const res = await api.post('/locations', payload);
        const created = res?.location;
        if (created) {
          creatingLocation = false;
          selectedLocationId = String(created.id);
        }
        sectionMessage = `Created station location "${payload.name}".`;
      } else {
        await api.put(`/locations/${encodeURIComponent(selectedLocationId)}`, payload);
        sectionMessage = `Updated station location "${payload.name}".`;
      }
      await loadAllLocations();
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not save station location. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleDeleteLocation() {
    clearFeedback();
    const locId = selectedLocationId;
    const deletedName = locName.trim() || 'station location';
    if (!locId) return;

    deletingLocation = true;
    try {
      await api.delete(`/locations/${encodeURIComponent(locId)}`);
      confirmingDeleteLocation = false;
      selectedLocationId = '';
      creatingLocation = false;
      await loadAllLocations();
      await refreshParent();
      sectionMessage = `Deleted station location "${deletedName}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not delete station location. Try again.';
    } finally {
      deletingLocation = false;
    }
  }

  async function handleReapplyLocation() {
    clearFeedback();
    const targetLogbookIds = isEditingClubLocation
      ? (editingClubLogbookId ? [editingClubLogbookId] : [])
      : (locLinkedLogbookIds.length > 0
          ? locLinkedLogbookIds
          : (selectedLocationPrimaryLogbookId ? [selectedLocationPrimaryLogbookId] : []));
    if (!reapplyConfirmed || !selectedLocationId || targetLogbookIds.length === 0) {
      sectionError = 'Confirm that you want to update historical QSO snapshots before proceeding.';
      return;
    }

    savingSection = 'locations';
    try {
      let totalCount = 0;
      for (const lbId of targetLogbookIds) {
        const res = await api.post(
          `/logbooks/${encodeURIComponent(lbId)}/locations/${encodeURIComponent(selectedLocationId)}/reapply`
        );
        totalCount += res?.updated ?? 0;
      }
      showReapplyConfirm = false;
      reapplyConfirmed = false;
      sectionMessage = `Reapplied station location snapshot to ${totalCount} existing ${totalCount === 1 ? 'QSO' : 'QSOs'}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not reapply station location. Try again.';
    } finally {
      savingSection = '';
    }
  }

  function sortEquipmentItems(items) {
    return [...items].sort((a, b) => {
      const typeCmp = String(a.owner_type || '').localeCompare(String(b.owner_type || ''));
      if (typeCmp !== 0) return typeCmp;
      return String(a.name || '').localeCompare(String(b.name || ''));
    });
  }

  function equipmentOwnerMeta(item) {
    if (item?.owner_type === 'logbook') {
      const lb = logbooksList.find((entry) => String(entry.id) === String(item.owner_id));
      const label = lb
        ? `${lb.name} (${lb.callsign || lb.station_callsign})`
        : 'Club station';
      return { variant: 'queued', label };
    }
    return { variant: 'confirmed', label: 'Personal' };
  }

  function parseOwnerSelection(value) {
    if (
      clubStationsEnabled &&
      manageableClubLogbooks.length > 0 &&
      typeof value === 'string' &&
      value.startsWith('logbook:')
    ) {
      return { owner_type: 'logbook', owner_id: value.slice('logbook:'.length) };
    }
    return { owner_type: 'user', owner_id: '' };
  }

  function radioNameById(radioId) {
    if (!radioId) return '';
    const found = radiosList.find((r) => String(r.id) === String(radioId));
    return found ? found.name : '';
  }

  function antennaNameById(antennaId) {
    if (!antennaId) return '';
    const found = antennasList.find((a) => String(a.id) === String(antennaId));
    return found ? found.name : '';
  }

  async function loadEquipment() {
    equipmentLoading = true;
    try {
      const [radiosRes, antennasRes] = await Promise.all([
        api.get('/radios'),
        api.get('/antennas')
      ]);
      radiosList = Array.isArray(radiosRes?.items) ? radiosRes.items : [];
      antennasList = Array.isArray(antennasRes?.items) ? antennasRes.items : [];
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not load radios and antennas. Try again.';
    } finally {
      equipmentLoaded = true;
      equipmentLoading = false;
    }
  }

  function normalizeBandsArray(raw) {
    if (Array.isArray(raw)) {
      return raw.map((b) => String(b || '').trim().toLowerCase()).filter(Boolean);
    }
    if (typeof raw === 'string' && raw.trim()) {
      return raw
        .split(',')
        .map((b) => b.trim().toLowerCase())
        .filter(Boolean);
    }
    return [];
  }

  function resetRadioForm() {
    editingRadioId = '';
    radioName = '';
    radioManufacturer = '';
    radioModel = '';
    radioSerialNumber = '';
    radioMaxPower = '';
    radioPurchaseDate = '';
    radioEnabled = true;
    radioBands = [];
    radioNotes = '';
    radioOwner = 'user';
  }

  function startEditRadio(radio) {
    clearFeedback();
    editingRadioId = String(radio.id);
    radioName = radio.name || '';
    radioManufacturer = radio.manufacturer || '';
    radioModel = radio.model || '';
    radioSerialNumber = radio.serial_number || '';
    radioMaxPower = radio.max_power_watts ? String(radio.max_power_watts) : '';
    radioPurchaseDate = radio.purchase_date || '';
    radioEnabled = radio.enabled !== false;
    radioBands = normalizeBandsArray(radio.bands);
    radioNotes = radio.notes || '';
    radioOwner =
      radio.owner_type === 'logbook' && radio.owner_id ? `logbook:${radio.owner_id}` : 'user';
  }

  async function handleSaveRadio(event) {
    event.preventDefault();
    clearFeedback();
    const name = radioName.trim();
    if (!name) {
      sectionError = 'Radio name is required.';
      return;
    }
    const maxPower = radioMaxPower === '' ? 0 : Number(radioMaxPower);
    if (!Number.isFinite(maxPower) || maxPower < 0) {
      sectionError = 'Max power must be zero or a positive number of watts.';
      return;
    }

    const payload = {
      name,
      manufacturer: radioManufacturer.trim(),
      model: radioModel.trim(),
      serial_number: radioSerialNumber.trim(),
      max_power_watts: Math.round(maxPower),
      purchase_date: radioPurchaseDate.trim(),
      enabled: radioEnabled,
      bands: radioBands,
      notes: radioNotes.trim()
    };

    savingSection = 'radios';
    try {
      if (editingRadioId) {
        const res = await api.put(`/radios/${encodeURIComponent(editingRadioId)}`, payload);
        if (res?.radio) {
          radiosList = sortEquipmentItems(
            radiosList.map((item) => (String(item.id) === String(res.radio.id) ? res.radio : item))
          );
        } else {
          await loadEquipment();
        }
        resetRadioForm();
        sectionMessage = `Updated radio "${name}".`;
      } else {
        const owner = parseOwnerSelection(radioOwner);
        const res = await api.post('/radios', { ...payload, ...owner });
        if (res?.radio) {
          radiosList = sortEquipmentItems([...radiosList, res.radio]);
        } else {
          await loadEquipment();
        }
        resetRadioForm();
        sectionMessage = `Added radio "${name}".`;
      }
    } catch (err) {
      sectionError = err instanceof ApiError ? err.message : 'Could not save radio. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleToggleRadioEnabled(radio) {
    clearFeedback();
    const nextEnabled = radio.enabled === false;
    togglingRadioId = String(radio.id);
    try {
      const res = await api.put(`/radios/${encodeURIComponent(radio.id)}`, {
        enabled: nextEnabled
      });
      if (res?.radio) {
        radiosList = sortEquipmentItems(
          radiosList.map((item) => (String(item.id) === String(res.radio.id) ? res.radio : item))
        );
      } else {
        radiosList = radiosList.map((item) =>
          String(item.id) === String(radio.id) ? { ...item, enabled: nextEnabled } : item
        );
      }
      if (String(editingRadioId) === String(radio.id)) {
        radioEnabled = nextEnabled;
      }
      sectionMessage = nextEnabled
        ? `Activated radio "${radio.name}".`
        : `Deactivated radio "${radio.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not update radio status. Try again.';
    } finally {
      togglingRadioId = '';
    }
  }

  async function handleDeleteRadio(radio) {
    clearFeedback();
    deletingRadioId = String(radio.id);
    try {
      await api.delete(`/radios/${encodeURIComponent(radio.id)}`);
      radiosList = radiosList.filter((item) => String(item.id) !== String(radio.id));
      if (String(editingRadioId) === String(radio.id)) {
        resetRadioForm();
      }
      if (String(locDefaultRadioId) === String(radio.id)) {
        locDefaultRadioId = '';
      }
      sectionMessage = `Deleted radio "${radio.name}". Historical QSO snapshots were preserved.`;
      await refreshParent();
    } catch (err) {
      sectionError = err instanceof ApiError ? err.message : 'Could not delete radio. Try again.';
    } finally {
      deletingRadioId = '';
    }
  }

  function resetAntennaForm() {
    editingAntennaId = '';
    antennaName = '';
    antennaType = '';
    antennaMaxPower = '';
    antennaPurchaseDate = '';
    antennaEnabled = true;
    antennaBands = [];
    antennaNotes = '';
    antennaOwner = 'user';
  }

  function startEditAntenna(antenna) {
    clearFeedback();
    editingAntennaId = String(antenna.id);
    antennaName = antenna.name || '';
    antennaType = antenna.antenna_type || '';
    antennaMaxPower = antenna.max_power_watts ? String(antenna.max_power_watts) : '';
    antennaPurchaseDate = antenna.purchase_date || '';
    antennaEnabled = antenna.enabled !== false;
    antennaBands = normalizeBandsArray(antenna.bands);
    antennaNotes = antenna.notes || '';
    antennaOwner =
      antenna.owner_type === 'logbook' && antenna.owner_id
        ? `logbook:${antenna.owner_id}`
        : 'user';
  }

  async function handleSaveAntenna(event) {
    event.preventDefault();
    clearFeedback();
    const name = antennaName.trim();
    if (!name) {
      sectionError = 'Antenna name is required.';
      return;
    }
    const maxPower = antennaMaxPower === '' ? 0 : Number(antennaMaxPower);
    if (!Number.isFinite(maxPower) || maxPower < 0) {
      sectionError = 'Max power must be zero or a positive number of watts.';
      return;
    }

    const payload = {
      name,
      antenna_type: antennaType.trim(),
      max_power_watts: Math.round(maxPower),
      purchase_date: antennaPurchaseDate.trim(),
      enabled: antennaEnabled,
      bands: antennaBands,
      notes: antennaNotes.trim()
    };

    savingSection = 'antennas';
    try {
      if (editingAntennaId) {
        const res = await api.put(`/antennas/${encodeURIComponent(editingAntennaId)}`, payload);
        if (res?.antenna) {
          antennasList = sortEquipmentItems(
            antennasList.map((item) =>
              String(item.id) === String(res.antenna.id) ? res.antenna : item
            )
          );
        } else {
          await loadEquipment();
        }
        resetAntennaForm();
        sectionMessage = `Updated antenna "${name}".`;
      } else {
        const owner = parseOwnerSelection(antennaOwner);
        const res = await api.post('/antennas', { ...payload, ...owner });
        if (res?.antenna) {
          antennasList = sortEquipmentItems([...antennasList, res.antenna]);
        } else {
          await loadEquipment();
        }
        resetAntennaForm();
        sectionMessage = `Added antenna "${name}".`;
      }
    } catch (err) {
      sectionError = err instanceof ApiError ? err.message : 'Could not save antenna. Try again.';
    } finally {
      savingSection = '';
    }
  }

  async function handleToggleAntennaEnabled(antenna) {
    clearFeedback();
    const nextEnabled = antenna.enabled === false;
    togglingAntennaId = String(antenna.id);
    try {
      const res = await api.put(`/antennas/${encodeURIComponent(antenna.id)}`, {
        enabled: nextEnabled
      });
      if (res?.antenna) {
        antennasList = sortEquipmentItems(
          antennasList.map((item) =>
            String(item.id) === String(res.antenna.id) ? res.antenna : item
          )
        );
      } else {
        antennasList = antennasList.map((item) =>
          String(item.id) === String(antenna.id) ? { ...item, enabled: nextEnabled } : item
        );
      }
      if (String(editingAntennaId) === String(antenna.id)) {
        antennaEnabled = nextEnabled;
      }
      sectionMessage = nextEnabled
        ? `Activated antenna "${antenna.name}".`
        : `Deactivated antenna "${antenna.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not update antenna status. Try again.';
    } finally {
      togglingAntennaId = '';
    }
  }

  async function handleDeleteAntenna(antenna) {
    clearFeedback();
    deletingAntennaId = String(antenna.id);
    try {
      await api.delete(`/antennas/${encodeURIComponent(antenna.id)}`);
      antennasList = antennasList.filter((item) => String(item.id) !== String(antenna.id));
      if (String(editingAntennaId) === String(antenna.id)) {
        resetAntennaForm();
      }
      if (String(locDefaultAntennaId) === String(antenna.id)) {
        locDefaultAntennaId = '';
      }
      sectionMessage = `Deleted antenna "${antenna.name}". Historical QSO snapshots were preserved.`;
      await refreshParent();
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not delete antenna. Try again.';
    } finally {
      deletingAntennaId = '';
    }
  }

  function locationCredProviderLabel(code) {
    const key = String(code || '').toLowerCase();
    const match = LOCATION_CRED_PROVIDERS.find((opt) => opt.value === key);
    return match ? match.label : code || 'Unknown';
  }

  async function loadSyncLocationCredentials(lbId, locIds) {
    if (!lbId || !Array.isArray(locIds) || locIds.length === 0) {
      syncLocationCreds = [];
      return;
    }
    try {
      const results = await Promise.all(
        locIds.map((locId) =>
          api
            .get(
              `/logbooks/${encodeURIComponent(lbId)}/locations/${encodeURIComponent(locId)}/credentials`
            )
            .then((res) => (Array.isArray(res?.credentials) ? res.credentials : []))
            .catch(() => [])
        )
      );
      if (String(selectedSyncLogbook?.id) === String(lbId)) {
        syncLocationCreds = results.flat();
      }
    } catch {
      if (String(selectedSyncLogbook?.id) === String(lbId)) {
        syncLocationCreds = [];
      }
    }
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
    const lbId = selectedLocationPrimaryLogbookId;
    const locId = selectedLocationId;
    if (!lbId || !locId) {
      sectionError = 'Link this station location to at least one logbook before adding credentials.';
      return;
    }

    const provider = locCredProvider.trim().toLowerCase();
    const existing = locationCreds.find((c) => c.provider === provider);
    if (provider !== 'clublog' && !locCredUsername.trim() && !locCredSecret && !existing) {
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
    const lbId = selectedLocationPrimaryLogbookId;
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
      const payload =
        direction === 'download' && downloadSinceDate ? { since: downloadSinceDate } : undefined;
      const res = await api.post(
        `/logbooks/${encodeURIComponent(lbId)}/sync/${encodeURIComponent(provider)}/${encodeURIComponent(direction)}`,
        payload
      );
      const jobSuffix = res?.job_id ? ` (job ${res.job_id})` : '';
      const sinceSuffix =
        direction === 'download' && downloadSinceDate ? ` from ${downloadSinceDate}` : '';
      const verb = direction === 'download' ? 'confirmation download' : 'upload';
      sectionMessage = `Queued ${providerLabel(provider)} ${verb}${sinceSuffix} for "${selectedSyncLogbook.name}"${jobSuffix}.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : `Could not enqueue ${providerLabel(provider)} ${direction}. Try again.`;
    } finally {
      syncingProviderAction = '';
    }
  }

  async function loadLogbookSyncState(lbId) {
    if (!lbId) return;
    logbookSyncLoading = true;
    try {
      const [linksRes, schedRes] = await Promise.all([
        api.get(`/logbooks/${encodeURIComponent(lbId)}/providers`),
        api.get(`/logbooks/${encodeURIComponent(lbId)}/schedules`)
      ]);
      if (String(selectedMembersLogbook?.id) !== String(lbId)) return;
      const links = Array.isArray(linksRes?.links) ? linksRes.links : [];
      const schedules = Array.isArray(schedRes?.schedules) ? schedRes.schedules : [];
      logbookProviderLinks = links;
      syncSchedules = schedules;

      const drafts = {};
      for (const spec of LOGBOOK_SYNC_PROVIDERS) {
        const link = links.find((l) => String(l.provider || '').toLowerCase() === spec.value);
        const sched = schedules.find((s) => String(s.provider || '').toLowerCase() === spec.value);
        let direction = 'none';
        if (sched && sched.enabled) {
          const rawDir = String(sched.direction || '').toLowerCase();
          if (rawDir === 'upload' || rawDir === 'download' || rawDir === 'both') {
            direction = rawDir;
          }
        }
        drafts[spec.value] = {
          accountId: link?.provider_account_id ? String(link.provider_account_id) : '',
          direction,
          realtimeEnabled: Boolean(link?.realtime_enabled)
        };
      }
      logbookSyncDrafts = drafts;
    } catch (err) {
      if (String(selectedMembersLogbook?.id) === String(lbId)) {
        sectionError =
          err instanceof ApiError
            ? err.message
            : 'Could not load logbook sync settings. Try again.';
      }
    } finally {
      logbookSyncLoading = false;
    }
  }

  async function handleSaveLogbookSyncRow(provider) {
    clearFeedback();
    const lb = selectedMembersLogbook;
    if (!lb?.id) return;
    const draft = logbookSyncDrafts[provider] || {
      accountId: '',
      direction: 'none',
      realtimeEnabled: false
    };
    const dir = draft.direction || 'none';
    const enabled = dir !== 'none';
    const uploadEnabled = dir === 'upload' || dir === 'both';
    const downloadEnabled = dir === 'download' || dir === 'both';

    savingLogbookSyncProvider = provider;
    try {
      if (draft.accountId) {
        await api.post(`/logbooks/${encodeURIComponent(lb.id)}/providers`, {
          provider,
          provider_account_id: draft.accountId,
          upload_enabled: uploadEnabled,
          download_enabled: downloadEnabled,
          realtime_enabled: Boolean(draft.realtimeEnabled)
        });
      } else {
        await api.delete(
          `/logbooks/${encodeURIComponent(lb.id)}/providers/${encodeURIComponent(provider)}`
        );
      }

      await api.put(`/logbooks/${encodeURIComponent(lb.id)}/schedules`, {
        provider,
        enabled,
        direction: dir
      });

      await loadLogbookSyncState(lb.id);
      sectionMessage = `Saved ${providerLabel(provider)} sync settings for "${lb.name}".`;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : `Could not save ${providerLabel(provider)} sync settings. Try again.`;
    } finally {
      savingLogbookSyncProvider = '';
    }
  }

  async function handleReconcileLogbookSync(provider) {
    clearFeedback();
    const lb = selectedMembersLogbook;
    if (!lb?.id) return;
    reconcilingSyncProvider = provider;
    try {
      const path =
        provider === 'lotw'
          ? `/logbooks/${encodeURIComponent(lb.id)}/lotw/download`
          : `/logbooks/${encodeURIComponent(lb.id)}/sync/${encodeURIComponent(provider)}/download`;
      await api.post(path, { full_reconcile: true });
      sectionMessage = `Queued one-time ${providerLabel(provider)} QSL reconciliation for "${lb.name}" (bounded to your earliest QSO date).`;
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : `Could not queue ${providerLabel(provider)} reconciliation.`;
    } finally {
      reconcilingSyncProvider = '';
    }
  }

  function openHamqthReplaceModal() {
    clearFeedback();
    hamqthReplaceError = '';
    hamqthReplaceModalOpen = true;
  }

  function closeHamqthReplaceModal() {
    if (hamqthReplacing) return;
    hamqthReplaceModalOpen = false;
    hamqthReplaceError = '';
  }

  async function handleConfirmHamqthFullReplace() {
    const lb = selectedMembersLogbook;
    if (!lb?.id) return;
    hamqthReplaceError = '';
    hamqthReplacing = true;
    try {
      const res = await api.post(`/logbooks/${encodeURIComponent(lb.id)}/sync/hamqth/upload`, {
        full_replace: true
      });
      const jobSuffix = res?.job_id ? ` (job ${res.job_id})` : '';
      hamqthReplaceModalOpen = false;
      sectionMessage = `Queued HamQTH full remote logbook replacement for "${lb.name}"${jobSuffix}.`;
    } catch (err) {
      hamqthReplaceError =
        err instanceof ApiError
          ? err.message
          : 'Could not queue HamQTH remote logbook replacement. Try again.';
    } finally {
      hamqthReplacing = false;
    }
  }

  async function handleCreateCallbookAccount(event) {
    event.preventDefault();
    clearFeedback();
    callbookFeedback = '';
    callbookError = '';
    const username = newCallbookUsername.trim();
    const secret = newCallbookSecret;
    if (newCallbookProvider === 'hamqth') {
      const isApiKey = secret.trim().startsWith('hqk_');
      if (!secret.trim()) {
        callbookError = 'Enter a HamQTH API key (hqk_...) or password.';
        sectionError = callbookError;
        return;
      }
      if (!username && !isApiKey) {
        callbookError = 'Enter a username when using a HamQTH password, or provide an hqk_... API key.';
        sectionError = callbookError;
        return;
      }
    } else if (!username && !secret) {
      callbookError = 'Enter a username or password / API key for the callbook account.';
      sectionError = callbookError;
      return;
    }

    savingSection = 'callbook-accounts';
    try {
      const res = await api.post('/provider-accounts', {
        owner_type: 'user',
        provider: newCallbookProvider,
        label: newCallbookLabel.trim() || providerLabel(newCallbookProvider),
        username,
        secret
      });
      if (res?.account) {
        providerAccounts = [...providerAccounts, res.account];
      } else {
        await loadProviderAccounts();
      }
      newCallbookLabel = '';
      newCallbookUsername = '';
      newCallbookSecret = '';
      callbookFeedback = `Saved ${providerLabel(newCallbookProvider)} callbook credentials.`;
      sectionMessage = callbookFeedback;
    } catch (err) {
      callbookError =
        err instanceof ApiError ? err.message : 'Could not save callbook credentials. Try again.';
      sectionError = callbookError;
    } finally {
      savingSection = '';
    }
  }

  async function handleCreateLogbookSyncAccount(event) {
    event.preventDefault();
    clearFeedback();
    const lb = selectedMembersLogbook;
    if (!lb?.id) {
      sectionError = 'Select a logbook before adding a sync account.';
      return;
    }
    const username = newSyncUsername.trim();
    const secret = newSyncSecret;
    if (newSyncProvider === 'clublog') {
      if (!username) {
        sectionError = 'Enter your ClubLog operator callsign.';
        return;
      }
      if (username.includes('@')) {
        sectionError = 'ClubLog requires your operator callsign, not an email address.';
        return;
      }
      if (!secret.trim()) {
        sectionError = 'Enter your ClubLog v1 API token (cl_...).';
        return;
      }
    } else if (newSyncProvider === 'hamqth') {
      const isApiKey = secret.trim().startsWith('hqk_');
      if (!secret.trim()) {
        sectionError = 'Enter a HamQTH API key (hqk_...) or password.';
        return;
      }
      if (!username && !isApiKey) {
        sectionError = 'Enter a username when using a HamQTH password, or provide an hqk_... API key.';
        return;
      }
    } else if (!username && !secret) {
      sectionError = 'Enter a username or password / API key for the sync account.';
      return;
    }

    savingSection = 'logbook-sync-accounts';
    try {
      const res = await api.post('/provider-accounts', {
        owner_type: 'logbook',
        owner_id: lb.id,
        provider: newSyncProvider,
        label: newSyncLabel.trim() || `${providerLabel(newSyncProvider)} (${lb.callsign || lb.name})`,
        username,
        secret
      });
      if (res?.account) {
        providerAccounts = [...providerAccounts, res.account];
      } else {
        await loadProvidersAndCerts();
      }
      newSyncLabel = '';
      newSyncUsername = '';
      newSyncSecret = '';
      sectionMessage = `Saved reusable ${providerLabel(newSyncProvider)} account.`;
    } catch (err) {
      sectionError =
        err instanceof ApiError ? err.message : 'Could not save sync account. Try again.';
    } finally {
      savingSection = '';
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

  function isCertSuperseded(cert) {
    return Boolean(
      cert?.superseded || String(cert?.status || '').toLowerCase() === 'superseded'
    );
  }

  function certBadge(cert) {
    if (isCertSuperseded(cert)) {
      return { variant: 'unworked', label: 'Superseded' };
    }
    if (cert.expired) {
      return { variant: 'alert', label: 'Cert expired' };
    }
    if (cert.expiring_soon) {
      return { variant: 'worked', label: `Cert expires in ${cert.days_until_expiry}d` };
    }
    return { variant: 'confirmed', label: `${cert.days_until_expiry}d left` };
  }

  function certQsoEndBadge(cert) {
    const raw = cert?.qso_end_date;
    if (!raw) return null;
    const endMs = new Date(raw).getTime();
    if (Number.isNaN(endMs)) return null;
    const days = Math.ceil((endMs - Date.now()) / 86400000);
    if (days < 0) {
      return { variant: 'alert', label: 'QSO window ended' };
    }
    if (days <= 30) {
      return { variant: 'worked', label: `QSO end in ${days}d` };
    }
    return null;
  }

  function uploadStatusBadge(status) {
    const text = String(status || '').trim();
    if (!text) return null;
    const lower = text.toLowerCase();
    if (
      lower.includes('ok') ||
      lower.includes('success') ||
      lower.includes('accept') ||
      lower.includes('complet')
    ) {
      return { variant: 'confirmed', label: text };
    }
    if (lower.includes('queue') || lower.includes('pend') || lower.includes('run')) {
      return { variant: 'queued', label: text };
    }
    if (lower.includes('fail') || lower.includes('err') || lower.includes('reject')) {
      return { variant: 'alert', label: text };
    }
    return { variant: 'worked', label: text };
  }

  async function loadProviderAccounts() {
    providersLoading = true;
    providersError = '';
    try {
      const accountsRes = await api.get('/provider-accounts');
      providerAccounts = Array.isArray(accountsRes?.accounts) ? accountsRes.accounts : [];
    } catch (err) {
      providersError =
        err instanceof ApiError
          ? err.message
          : 'Could not load provider accounts. Try again.';
      sectionError = providersError;
    } finally {
      providersLoaded = true;
      providersLoading = false;
    }
  }

  async function loadLoTWCerts() {
    lotwCertsLoading = true;
    try {
      const certsRes = await api.get('/lotw/certs');
      lotwCerts = Array.isArray(certsRes?.certs) ? certsRes.certs : [];
      pendingCertRequests = Array.isArray(certsRes?.pending_requests) ? certsRes.pending_requests : [];
      lotwRenewalWarning =
        typeof certsRes?.renewal_warning === 'string' ? certsRes.renewal_warning : '';
    } catch (err) {
      sectionError =
        err instanceof ApiError
          ? err.message
          : 'Could not load LoTW certificates. Try again.';
    } finally {
      lotwCertsLoaded = true;
      lotwCertsLoading = false;
    }
  }

  async function loadProvidersAndCerts() {
    await Promise.allSettled([loadProviderAccounts(), loadLoTWCerts()]);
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

  let editingProviderAccount = $state(null);
  let editProviderLabel = $state('');
  let editProviderUsername = $state('');
  let editProviderSecret = $state('');
  let editProviderSaving = $state(false);
  let editProviderError = $state('');
  let reenablingAccountId = $state('');

  function openEditProviderAccount(account) {
    editingProviderAccount = account;
    editProviderLabel = account.label || '';
    editProviderUsername = account.username || '';
    editProviderSecret = '';
    editProviderError = '';
  }

  function closeEditProviderAccount() {
    editingProviderAccount = null;
    editProviderLabel = '';
    editProviderUsername = '';
    editProviderSecret = '';
    editProviderError = '';
  }

  async function handleSaveProviderAccountEdit(event) {
    event.preventDefault();
    if (!editingProviderAccount) return;
    editProviderError = '';

    const editProvider = String(editingProviderAccount.provider || '').toLowerCase();
    const label = editProviderLabel.trim() || providerLabel(editingProviderAccount.provider);
    const username = editProviderUsername.trim();
    const nextSecret = editProviderSecret.trim();
    if (editProvider === 'clublog') {
      if (!username) {
        editProviderError = 'Operator callsign is required for ClubLog.';
        return;
      }
      if (username.includes('@')) {
        editProviderError = 'ClubLog requires your operator callsign, not an email address.';
        return;
      }
    } else if (editProvider === 'hamqth') {
      const isApiKey =
        nextSecret.startsWith('hqk_') ||
        (!nextSecret && !editingProviderAccount.username && Boolean(editingProviderAccount.has_secret));
      if (!username && !isApiKey) {
        editProviderError = 'Enter a username when using a HamQTH password, or provide an hqk_... API key.';
        return;
      }
    } else if (!username) {
      editProviderError = 'Username / callsign is required.';
      return;
    }

    const payload = {
      label,
      username
    };
    if (editProviderSecret.trim()) {
      payload.secret = editProviderSecret;
    }
    if (editingProviderAccount.disabled) {
      payload.disabled = false;
    }

    editProviderSaving = true;
    try {
      const res = await api.put(
        `/provider-accounts/${encodeURIComponent(editingProviderAccount.id)}`,
        payload
      );
      const updated = res?.account;
      if (updated) {
        providerAccounts = providerAccounts.map((item) =>
          item.id === updated.id ? updated : item
        );
      }
      const msg = `Updated ${providerLabel(editingProviderAccount.provider)} account.`;
      if (CALLBOOK_PROVIDER_SET.has(editingProviderAccount.provider)) {
        callbookFeedback = msg;
      } else {
        sectionMessage = msg;
      }
      closeEditProviderAccount();
    } catch (err) {
      editProviderError =
        err instanceof ApiError ? err.message : 'Could not update provider account. Try again.';
    } finally {
      editProviderSaving = false;
    }
  }

  async function handleReenableProviderAccount(account) {
    clearFeedback();
    callbookError = '';
    callbookFeedback = '';
    reenablingAccountId = account.id;
    try {
      const res = await api.put(`/provider-accounts/${encodeURIComponent(account.id)}`, {
        disabled: false
      });
      const updated = res?.account;
      if (updated) {
        providerAccounts = providerAccounts.map((item) =>
          item.id === updated.id ? updated : item
        );
      }
      const msg = `Re-enabled ${providerLabel(account.provider)} account.`;
      if (CALLBOOK_PROVIDER_SET.has(account.provider)) {
        callbookFeedback = msg;
      } else {
        sectionMessage = msg;
      }
    } catch (err) {
      const errMsg =
        err instanceof ApiError ? err.message : 'Could not re-enable provider account. Try again.';
      if (CALLBOOK_PROVIDER_SET.has(account.provider)) {
        callbookError = errMsg;
      } else {
        sectionError = errMsg;
      }
    } finally {
      reenablingAccountId = '';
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
      const payload = downloadSinceDate ? { since: downloadSinceDate } : undefined;
      const res = await api.post(
        `/logbooks/${encodeURIComponent(lbId)}/lotw/download`,
        payload
      );
      const jobId = res?.job_id ? ` (job ${res.job_id})` : '';
      const sinceSuffix = downloadSinceDate ? ` from ${downloadSinceDate}` : '';
      sectionMessage = `LoTW confirmation download${sinceSuffix} queued for "${selectedSyncLogbook.name}"${jobId}.`;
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
      }
      await loadProvidersAndCerts();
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

  async function handleCreateCertRequest(event) {
    event.preventDefault();
    clearFeedback();
    const call = (newReqCallsign || activeCallsign).trim().toUpperCase();
    const dxccNum = Number(newReqDXCC);
    if (!call || !dxccNum || !newReqName.trim() || !(newReqEmail || email).trim()) {
      sectionError = 'Enter callsign, DXCC entity number, full name, and email.';
      return;
    }
    savingSection = 'lotw-create';
    try {
      const res = await api.post('/lotw/certs/request', {
        callsign: call,
        dxcc: dxccNum,
        name: newReqName.trim(),
        email: (newReqEmail || email).trim(),
        address1: newReqAddress1.trim(),
        city: newReqCity.trim(),
        state: newReqState.trim(),
        postal: newReqPostal.trim(),
        country: newReqCountry.trim(),
        qso_not_before: newReqQsoStart.trim()
      });
      if (res?.pending) {
        pendingCertRequests = [res.pending, ...pendingCertRequests];
      } else {
        await loadProvidersAndCerts();
      }
      sectionMessage = res?.message || `Submitted certificate request for ${call} to ARRL LoTW.`;
      newReqCallsign = '';
      newReqName = '';
      newReqAddress1 = '';
      newReqCity = '';
      newReqState = '';
      newReqPostal = '';
      newReqQsoStart = '';
    } catch (err) {
      sectionError = err instanceof ApiError ? err.message : 'Could not submit LoTW certificate request.';
    } finally {
      savingSection = '';
    }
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

  function formatBlockedUntil(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    if (d.getTime() <= Date.now()) {
      return 'Block expired — ready to re-enable';
    }
    return `Blocked until ${formatIsoDate(iso)}`;
  }
</script>

<div class="flex flex-col gap-5">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <h1 class="text-xl font-semibold tracking-tight text-ink">Settings</h1>
    {#if activeCallsign}
      <StatusBadge variant="confirmed" label={activeCallsign} />
    {/if}
  </div>

  <div class="bg-surface border border-border rounded-lg px-3 pt-1">
    <TabBar
      tabs={MAIN_TABS}
      active={activeTab}
      ariaLabel="Settings sections"
      onSelect={switchTab}
    />
  </div>

  {#if sectionError || sectionMessage}
    <div class="sticky top-16 z-20 flex flex-col gap-2">
      {#if sectionError}
        <div
          class="alert alert-error justify-between items-center shadow-[var(--shadow-md)]"
          role="alert"
        >
          <span>{sectionError}</span>
          <button
            type="button"
            class="btn btn-ghost btn-sm shrink-0"
            aria-label="Dismiss error"
            onclick={() => {
              sectionError = '';
            }}
          >
            Dismiss
          </button>
        </div>
      {/if}

      {#if sectionMessage}
        <div
          class="alert alert-info justify-between items-center shadow-[var(--shadow-md)]"
          role="status"
          aria-live="polite"
        >
          <span>{sectionMessage}</span>
          <button
            type="button"
            class="btn btn-ghost btn-sm shrink-0"
            aria-label="Dismiss notice"
            onclick={() => {
              sectionMessage = '';
            }}
          >
            Dismiss
          </button>
        </div>
      {/if}
    </div>
  {/if}

  {#if activeTab === 'profile'}
    <div
      id="panel-profile"
      role="tabpanel"
      aria-labelledby="tab-profile"
      class="grid grid-cols-1 lg:grid-cols-2 gap-4 items-start"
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
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div class="field">
              <label for="profile-operator-name">Operator name</label>
              <input
                id="profile-operator-name"
                type="text"
                class="input"
                placeholder="Jane Doe"
                autocomplete="name"
                maxlength="128"
                bind:value={operatorName}
              />
            </div>

            <div class="field">
              <label for="profile-nickname">Nickname</label>
              <input
                id="profile-nickname"
                type="text"
                class="input"
                placeholder="Jane"
                autocomplete="nickname"
                maxlength="64"
                bind:value={nickname}
              />
              <span class="field-hint">
                Displayed in the navigation bar and operator menu.
              </span>
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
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

          <div class="border-t border-border-muted pt-4 flex flex-col gap-3">
            <h3 class="text-sm font-semibold text-ink">Change password (optional)</h3>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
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
          </div>

          <div class="flex justify-end gap-2">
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
          <div class="flex flex-wrap items-center gap-2">
            <input
              id="new-prior-callsign"
              type="text"
              class="input mono flex-1 min-w-[180px]"
              aria-label="New callsign"
              bind:value={newCallsign}
              placeholder="Add callsign (for example N0QKG)"
            />
            <label class="inline-flex items-center gap-2 text-sm font-medium text-ink cursor-pointer">
              <input type="checkbox" class="accent-[var(--accent)]" bind:checked={newCallsignActive} />
              <span>Set as active</span>
            </label>
            <button type="submit" class="btn" disabled={savingSection === 'callsigns'}>
              {savingSection === 'callsigns' ? 'Saving...' : 'Add callsign'}
            </button>
          </div>

          {#if callsignsList.length > 0}
            <div class="table-wrap">
              <table class="data-table" aria-label="Recorded callsigns">
                <thead>
                  <tr>
                    <th>Callsign</th>
                    <th>Status</th>
                    <th class="num">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each callsignsList as item (item.id || item.callsign)}
                    {@const isEditing = Boolean(item.id) && String(editingCallsignId) === String(item.id)}
                    {@const isSoleActive = Boolean(item.is_active) && callsignsList.length <= 1}
                    <tr>
                      <td>
                        {#if isEditing}
                          <input
                            type="text"
                            class="input mono max-w-[200px]"
                            aria-label="Edit callsign"
                            bind:value={editCallsignValue}
                            onkeydown={(e) => {
                              if (e.key === 'Enter') {
                                e.preventDefault();
                                handleSaveEditCallsign(item);
                              } else if (e.key === 'Escape') {
                                cancelEditCallsign();
                              }
                            }}
                          />
                        {:else}
                          <span class="mono font-semibold text-ink">{item.callsign}</span>
                        {/if}
                      </td>
                      <td>
                        {#if item.is_active}
                          <StatusBadge variant="confirmed" label="Active" />
                        {:else}
                          <button
                            type="button"
                            class="btn btn-sm"
                            disabled={savingSection === 'callsigns' || Boolean(deletingCallsignId)}
                            onclick={() => handleActivateCallsign(item.callsign)}
                          >
                            Make active
                          </button>
                        {/if}
                      </td>
                      <td class="num">
                        <div class="inline-flex items-center justify-end gap-1.5">
                          {#if isEditing}
                            <button
                              type="button"
                              class="btn btn-sm btn-primary"
                              disabled={savingSection === 'callsigns'}
                              onclick={() => handleSaveEditCallsign(item)}
                            >
                              <Save class="w-3.5 h-3.5" aria-hidden="true" />
                              <span>Save</span>
                            </button>
                            <button
                              type="button"
                              class="btn btn-sm"
                              disabled={savingSection === 'callsigns'}
                              onclick={cancelEditCallsign}
                            >
                              Cancel
                            </button>
                          {:else if item.id}
                            <button
                              type="button"
                              class="btn btn-icon-sm"
                              title="Edit callsign"
                              aria-label="Edit {item.callsign}"
                              disabled={savingSection === 'callsigns' || Boolean(deletingCallsignId)}
                              onclick={() => startEditCallsign(item)}
                            >
                              <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
                            </button>
                            <button
                              type="button"
                              class="btn btn-danger btn-icon-sm"
                              title={isSoleActive
                                ? 'Edit this callsign or add another before deleting'
                                : `Delete ${item.callsign}`}
                              aria-label="Delete {item.callsign}"
                              disabled={isSoleActive ||
                                savingSection === 'callsigns' ||
                                String(deletingCallsignId) === String(item.id)}
                              onclick={() => handleDeleteCallsign(item)}
                            >
                              <Trash2 class="w-3.5 h-3.5" aria-hidden="true" />
                            </button>
                          {/if}
                        </div>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {:else}
            <span class="field-hint">No callsigns recorded yet.</span>
          {/if}
        </form>
      </section>
    </div>
  {:else if activeTab === 'preferences'}
    <div id="panel-preferences" role="tabpanel" aria-labelledby="tab-preferences">
      <form class="card" onsubmit={handleSavePreferences}>
      <div class="card-header">
        <div>
          <h2 class="card-title">Personal preferences</h2>
          <p class="card-subtitle">
            Override instance defaults for appearance, units, date format, callbook lookup order, radio timeout, and email alerts.
          </p>
        </div>
      </div>
      <div class="card-body space-y-5">
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div class="field">
            <label for="pref-palette">Color palette</label>
            <select id="pref-palette" class="select" bind:value={prefPalette}>
              <option value="">Instance default ({instanceDefaults.default_palette || 'primer'})</option>
              <option value="primer">Primer</option>
              <option value="slate">Slate</option>
              <option value="amber">Amber</option>
              <option value="high-contrast">High contrast (WCAG AAA)</option>
            </select>
          </div>
          <div class="field">
            <label for="pref-units">Measurement units</label>
            <select id="pref-units" class="select" bind:value={prefUnits}>
              <option value="">Instance default: {instanceDefaults.default_units === 'mi' ? 'Imperial' : 'Metric'}</option>
              <option value="km">Metric (km / kmh)</option>
              <option value="mi">Imperial (mi / mph)</option>
            </select>
          </div>
          <div class="field">
            <label for="pref-date-fmt">Date format</label>
            <select id="pref-date-fmt" class="select" bind:value={prefDateFormat}>
              <option value="">Instance default ({instanceDefaults.default_date_format || 'YYYY-MM-DD'})</option>
              <option value="YYYY-MM-DD">YYYY-MM-DD</option>
              <option value="DD/MM/YYYY">DD/MM/YYYY</option>
              <option value="MM/DD/YYYY">MM/DD/YYYY</option>
            </select>
          </div>
          <div class="field">
            <label for="pref-dash-map">Dashboard QSO map</label>
            <select id="pref-dash-map" class="select" bind:value={prefShowDashboardMap}>
              <option value="inherit">Instance default ({instanceDefaults.show_dashboard_map === false ? 'hidden' : 'shown'})</option>
              <option value="true">Always show</option>
              <option value="false">Hide</option>
            </select>
          </div>
          <div class="field">
            <span class="label">Callbook lookup order</span>
            <label class="flex items-center gap-2 text-xs text-muted mb-1">
              <input type="checkbox" bind:checked={prefCallbookCustom} />
              <span>Override instance default order</span>
            </label>
            <CallbookOrderList bind:order={prefCallbookOrder} disabled={!prefCallbookCustom} />
          </div>
          <div class="field">
            <label for="pref-radio-timeout">CAT radio timeout warning (seconds)</label>
            <input
              id="pref-radio-timeout"
              type="number"
              min="10"
              max="3600"
              class="input"
              bind:value={prefRadioTimeoutSec}
            />
          </div>
        </div>

        <div class="border-t border-border-muted pt-4 space-y-3">
          <h3 class="text-sm font-semibold text-ink">Email notifications</h3>
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" bind:checked={prefEmailFailedLogin} />
            <span>Notify me on failed sign-in attempts</span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" bind:checked={prefEmailQSLDigest} />
            <span>Send daily batch digest of new QSL confirmations</span>
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" bind:checked={prefEmailContestReminders} />
            <span>Notify me when watched contests are coming up</span>
          </label>

          {#if prefEmailContestReminders && availableContests.length > 0}
            <div class="pl-6 pt-2">
              <p class="text-xs text-muted mb-2">Select contests to watch for upcoming reminders:</p>
              <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-1.5 max-h-48 overflow-y-auto p-2 border border-border-muted rounded-md bg-subtle">
                {#each availableContests.filter((c) => c.enabled !== false) as c}
                  <label class="flex items-center gap-2 text-xs cursor-pointer">
                    <input
                      type="checkbox"
                      checked={prefWatchedContests.includes(c.name)}
                      onchange={() => toggleWatchedContest(c.name)}
                    />
                    <span>{c.name}</span>
                  </label>
                {/each}
              </div>
            </div>
          {/if}
        </div>

        <div class="flex justify-end">
          <button type="submit" class="btn btn-primary" disabled={savingSection === 'preferences'}>
            {savingSection === 'preferences' ? 'Saving...' : 'Save preferences'}
          </button>
        </div>
      </div>
      </form>

      <!-- Callbook credentials (user-scoped) -->
      <section class="card mt-5">
        <div class="card-header">
          <div>
            <h2 class="card-title">Callbook credentials</h2>
            <p class="card-subtitle">
              Encrypted logins used for callsign lookups when logging QSOs.
            </p>
          </div>
          <StatusBadge variant="confirmed" label="Encrypted at rest" />
        </div>

        <div class="card-body flex flex-col gap-4">
          {#if callbookError}
            <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink" role="alert">
              {callbookError}
            </div>
          {/if}
          {#if callbookFeedback}
            <div class="p-3 border border-confirmed/40 bg-confirmed-bg/40 rounded-md text-xs text-ink" role="status">
              {callbookFeedback}
            </div>
          {/if}
          {#if providersLoading}
            <p class="text-sm text-muted">Loading callbook accounts...</p>
          {:else if providersError}
            <div class="flex flex-wrap items-center justify-between gap-2 p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink" role="alert">
              <span>{providersError}</span>
              <button type="button" class="btn btn-sm" onclick={loadProviderAccounts}>
                Retry
              </button>
            </div>
          {:else if callbookAccounts.length === 0}
            <p class="text-sm text-muted">
              No callbook logins saved yet. Callook.info is used as a keyless fallback for US calls.
            </p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Provider</th>
                    <th>Label</th>
                    <th>Username</th>
                    <th>Status</th>
                    <th>Secret</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each callbookAccounts as acct (acct.id)}
                    <tr>
                      <td><strong>{providerLabel(acct.provider)}</strong></td>
                      <td>{acct.label || '--'}</td>
                      <td class="mono">{acct.username || '--'}</td>
                      <td>
                        <div class="flex flex-col gap-1">
                          <div>
                            <StatusBadge
                              variant={acct.disabled ? 'alert' : 'confirmed'}
                              label={acct.disabled ? 'Disabled' : 'Active'}
                            />
                          </div>
                          {#if acct.disabled && acct.disabled_reason}
                            <span class="text-xs text-alert max-w-xs break-words">
                              {acct.disabled_reason}
                            </span>
                          {/if}
                          {#if acct.disabled && acct.blocked_until}
                            <span class="text-xs text-muted mono">
                              {formatBlockedUntil(acct.blocked_until)}
                            </span>
                          {/if}
                        </div>
                      </td>
                      <td>
                        <StatusBadge
                          variant={acct.has_secret ? 'confirmed' : 'unworked'}
                          label={acct.has_secret ? 'Encrypted' : 'None'}
                        />
                      </td>
                      <td>
                        <div class="flex items-center gap-1.5">
                          {#if acct.disabled}
                            <button
                              type="button"
                              class="btn btn-sm"
                              disabled={reenablingAccountId === acct.id}
                              onclick={() => handleReenableProviderAccount(acct)}
                            >
                              {reenablingAccountId === acct.id ? 'Enabling...' : 'Re-enable'}
                            </button>
                          {/if}
                          <button
                            type="button"
                            class="btn btn-sm btn-icon-sm"
                            title={`Edit ${acct.label || providerLabel(acct.provider)}`}
                            aria-label={`Edit ${acct.label || providerLabel(acct.provider)}`}
                            onclick={() => openEditProviderAccount(acct)}
                          >
                            <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
                          </button>
                          <button
                            type="button"
                            class="btn btn-sm btn-danger btn-icon-sm"
                            disabled={deletingAccountId === acct.id}
                            title={`Remove ${acct.label || providerLabel(acct.provider)}`}
                            aria-label={`Remove ${acct.label || providerLabel(acct.provider)}`}
                            onclick={() => handleDeleteProviderAccount(acct)}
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
          {/if}

          <form
            class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3"
            onsubmit={handleCreateCallbookAccount}
            novalidate
          >
            <h3 class="text-sm font-semibold text-ink">Add callbook login</h3>
            <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
              <div class="field">
                <label for="callbook-provider">Service</label>
                <select id="callbook-provider" class="select" bind:value={newCallbookProvider}>
                  {#each CALLBOOK_PROVIDERS as opt}
                    <option value={opt.value}>{opt.label}</option>
                  {/each}
                </select>
              </div>
              <div class="field">
                <label for="callbook-label">Label</label>
                <input
                  id="callbook-label"
                  type="text"
                  class="input"
                  bind:value={newCallbookLabel}
                  placeholder="Personal XML"
                />
              </div>
              <div class="field">
                <label for="callbook-username">
                  {newCallbookProvider === 'hamqth' ? 'Username (optional for API key)' : 'Username / Callsign'}
                </label>
                <input
                  id="callbook-username"
                  type="text"
                  class="input mono"
                  bind:value={newCallbookUsername}
                  placeholder={newCallbookProvider === 'hamqth' ? 'Leave blank for hqk_... API key' : 'W1AW'}
                  autocomplete="username"
                />
              </div>
              <div class="field">
                <label for="callbook-secret">
                  {newCallbookProvider === 'hamqth' ? 'API key (hqk_...) or password' : 'Password / API key'}
                </label>
                <input
                  id="callbook-secret"
                  type="password"
                  class="input"
                  bind:value={newCallbookSecret}
                  placeholder={newCallbookProvider === 'hamqth' ? 'hqk_... or password' : 'Encrypted at rest'}
                  autocomplete="off"
                />
              </div>
            </div>
            <div class="flex justify-end">
              <button
                type="submit"
                class="btn btn-primary"
                disabled={savingSection === 'callbook-accounts'}
              >
                {savingSection === 'callbook-accounts' ? 'Saving...' : 'Add callbook login'}
              </button>
            </div>
          </form>
        </div>
      </section>
    </div>

  {:else if activeTab === 'api-keys'}
    <div
      id="panel-api-keys"
      role="tabpanel"
      aria-labelledby="tab-api-keys"
      class="grid grid-cols-1 lg:grid-cols-2 gap-4 items-start"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Create API key</h2>
            <p class="card-subtitle">
              Generate a scoped bearer token for CLI tools, scripts, or remote station agents.
            </p>
          </div>
        </div>

        <form class="card-body form-grid" onsubmit={handleCreateApiKey} novalidate>
          {#if createdRawKey}
            <div class="alert alert-warning" role="status">
              <div class="flex flex-col gap-2 w-full">
                <strong>Copy your new API key now</strong>
                <p class="text-sm text-muted">This token is hashed before storage and cannot be viewed again.</p>
                <code class="mono block px-3 py-2 border border-border rounded-sm bg-surface break-all select-all text-xs">
                  {createdRawKey}
                </code>
              </div>
            </div>
          {/if}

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
            <span class="label">Scopes</span>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 p-3 border border-border rounded-md bg-subtle">
              {#each API_KEY_SCOPE_OPTIONS as scope}
                <label class="flex items-start gap-2 text-sm cursor-pointer">
                  <input
                    type="checkbox"
                    class="mt-0.5"
                    checked={newKeyScopes.includes(scope.id)}
                    onchange={() => toggleNewKeyScope(scope.id)}
                  />
                  <span>
                    <strong class="block font-medium leading-tight">{scope.label}</strong>
                    <span class="text-xs text-muted">{scope.hint}</span>
                  </span>
                </label>
              {/each}
            </div>
          </div>

          <div class="field max-w-xs">
            <label for="api-key-expires">Expiration date (UTC, optional)</label>
            <input
              id="api-key-expires"
              type="date"
              class="input mono"
              bind:value={newKeyExpires}
            />
          </div>

          <div class="flex justify-end gap-2">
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
            <p class="text-sm text-muted">Loading API keys...</p>
          {:else if apiKeys.length === 0}
            <p class="text-sm text-muted">No API keys created yet.</p>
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
                      <td class="mono whitespace-nowrap">{formatIsoDate(key.created_at)}</td>
                      <td class="mono whitespace-nowrap">{formatIsoDate(key.last_used_at)}</td>
                      <td class="mono whitespace-nowrap">{key.expires_at ? formatIsoDate(key.expires_at) : 'Never'}</td>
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
      id="panel-logbooks"
      role="tabpanel"
      aria-labelledby="tab-logbooks"
      class="flex flex-col gap-5"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Logbooks</h2>
            <p class="card-subtitle">
              {#if clubStationsEnabled && oqrsFeatureEnabled}
                Each logbook is tied to a station callsign and owns its QSOs, station locations, OQRS settings, and club membership.
              {:else if oqrsFeatureEnabled}
                Each logbook is tied to a station callsign and owns its QSOs, station locations, and OQRS settings.
              {:else if clubStationsEnabled}
                Each logbook is tied to a station callsign and owns its QSOs, station locations, and club membership.
              {:else}
                Each logbook is tied to a station callsign and owns its QSOs and station locations.
              {/if}
            </p>
          </div>
        </div>

        <div class="card-body flex flex-col gap-5">
          {#if logbooksList.length === 0}
            <p class="text-sm text-muted">No logbooks created yet.</p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Logbook</th>
                    <th>Station callsign</th>
                    {#if clubStationsEnabled}
                      <th>Type</th>
                    {/if}
                    <th class="num">QSOs</th>
                    <th class="num">Action</th>
                  </tr>
                </thead>
                <tbody>
                  {#each logbooksList as lb (lb.id)}
                    {@const isActiveLb = activeLogbook && String(lb.id) === String(activeLogbook.id)}
                    {@const isSelected = String(lb.id) === String(selectedMembersLogbook?.id)}
                    <tr class={isActiveLb ? 'bg-confirmed-bg/35' : isSelected ? 'bg-subtle' : ''}>
                      <td>
                        <div class="flex flex-wrap items-center gap-2">
                          <strong>{lb.name}</strong>
                          {#if isActiveLb}
                            <StatusBadge variant="confirmed" label="Active" />
                          {/if}
                        </div>
                        {#if lb.description}
                          <div class="text-xs text-muted">{lb.description}</div>
                        {/if}
                      </td>
                      <td><span class="callsign">{lb.callsign || lb.station_callsign}</span></td>
                      {#if clubStationsEnabled}
                        <td>{lb.is_club || lb.kind === 'club' ? 'Club station' : 'Personal'}</td>
                      {/if}
                      <td class="num mono">{formatNumber(lb.qso_count ?? 0, displayPrefs)}</td>
                      <td class="num">
                        <button
                          type="button"
                          class="btn btn-sm {isSelected ? 'btn-primary' : ''}"
                          onclick={() => {
                            membersLogbookId = String(lb.id);
                            clearFeedback();
                          }}
                        >
                          {isSelected ? 'Selected' : 'Manage'}
                        </button>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}

          <div class="grid grid-cols-1 lg:grid-cols-2 gap-4 items-start">
            <div class="flex flex-col gap-4">
              {#if selectedMembersLogbook}
                <!-- Edit Selected Logbook Details -->
                <form
                  class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3"
                  onsubmit={handleUpdateLogbookDetails}
                  novalidate
                >
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <h3 class="text-sm font-semibold text-ink">
                        Logbook details: {selectedMembersLogbook.name}
                      </h3>
                      <p class="text-xs text-muted mt-0.5">
                        Update the name, station callsign, or description for this logbook.
                      </p>
                    </div>
                    <span class="callsign text-xs">
                      {selectedMembersLogbook.callsign || selectedMembersLogbook.station_callsign}
                    </span>
                  </div>

                  {#if canManageSelectedMembers}
                    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                      <div class="field">
                        <label for="edit-lb-name">Logbook name</label>
                        <input
                          id="edit-lb-name"
                          type="text"
                          class="input"
                          bind:value={editLogbookName}
                          required
                        />
                      </div>

                      <div class="field">
                        <label for="edit-lb-call">Station callsign</label>
                        <input
                          id="edit-lb-call"
                          type="text"
                          class="input mono uppercase"
                          bind:value={editLogbookCallsign}
                          placeholder="W1AW"
                          required
                        />
                      </div>
                    </div>

                    <div class="field">
                      <label for="edit-lb-desc">Description (optional)</label>
                      <input
                        id="edit-lb-desc"
                        type="text"
                        class="input"
                        bind:value={editLogbookDescription}
                        placeholder="Primary HF and VHF log"
                      />
                    </div>

                    <div class="flex justify-end">
                      <button
                        type="submit"
                        class="btn btn-primary btn-sm"
                        disabled={savingSection === 'logbook-edit'}
                      >
                        {savingSection === 'logbook-edit' ? 'Saving...' : 'Save logbook details'}
                      </button>
                    </div>
                  {:else}
                    <p class="text-xs text-muted">
                      Only logbook officers can edit logbook details.
                    </p>
                  {/if}
                </form>

                {#if selectedMembersLogbook.role === 'officer' || !selectedMembersLogbook.role}
                  {@const isLastPersonal = !(selectedMembersLogbook.is_club || selectedMembersLogbook.kind === 'club') && personalLogbookCount <= 1}
                  <div class="p-4 border border-alert/40 rounded-md bg-alert/5 flex flex-col gap-3">
                    <div>
                      <h3 class="text-sm font-semibold text-alert">Danger zone</h3>
                      <p class="text-xs text-muted mt-0.5">
                        Clear all contacts in <strong>{selectedMembersLogbook.name}</strong> or permanently delete the logbook.
                      </p>
                    </div>
                    <div class="flex flex-wrap items-center justify-between gap-2 pt-1 border-t border-alert/20">
                      <div class="text-xs text-ink">
                        <div class="font-medium">Clear all QSOs</div>
                        <div class="text-muted">Deletes every QSO and QSL card image in this logbook, keeping settings and locations.</div>
                      </div>
                      <button
                        type="button"
                        class="btn btn-sm btn-danger"
                        onclick={() => openLogbookDangerModal('clear', selectedMembersLogbook)}
                      >
                        Clear QSOs
                      </button>
                    </div>
                    <div class="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-alert/20">
                      <div class="text-xs text-ink">
                        <div class="font-medium">Delete logbook</div>
                        <div class="text-muted">
                          {#if isLastPersonal}
                            You cannot delete your last personal logbook. Clear its QSOs or create another logbook first.
                          {:else}
                            Permanently removes this logbook, its QSOs, provider links, and schedules. Shared personal locations are kept.
                          {/if}
                        </div>
                      </div>
                      <button
                        type="button"
                        class="btn btn-sm btn-danger"
                        disabled={isLastPersonal}
                        onclick={() => openLogbookDangerModal('delete', selectedMembersLogbook)}
                      >
                        Delete logbook
                      </button>
                    </div>
                  </div>
                {/if}
              {/if}

              {#if clubStationsEnabled && selectedMembersLogbook && (selectedMembersLogbook.kind === 'club' || selectedMembersLogbook.is_club)}
                <!-- Club Member / Role Manager (club logbooks only) -->
                <div class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3">
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <h3 class="text-sm font-semibold text-ink">
                        Club members and roles: {selectedMembersLogbook.name}
                      </h3>
                      <p class="text-xs text-muted mt-0.5">
                        Assign officer, editor, operator, or viewer permissions on this club logbook.
                      </p>
                    </div>
                    <span class="callsign text-xs">
                      {selectedMembersLogbook.callsign || selectedMembersLogbook.station_callsign}
                    </span>
                  </div>

                  {#if membersLoading}
                    <p class="text-sm text-muted">Loading members...</p>
                  {:else if logbookMembers.length === 0}
                    <p class="text-sm text-muted">No members returned for this logbook.</p>
                  {:else}
                    <div class="table-wrap">
                      <table class="data-table">
                        <thead>
                          <tr>
                            <th>Member</th>
                            <th>Role</th>
                            <th class="num">Actions</th>
                          </tr>
                        </thead>
                        <tbody>
                          {#each logbookMembers as member (member.user_id || member.id)}
                            {@const badge = roleMeta(member.role)}
                            <tr>
                              <td>
                                <strong class="text-ink">{member.username || member.user_id}</strong>
                                {#if member.active_callsign}
                                  <div class="mono text-xs text-muted">{member.active_callsign}</div>
                                {/if}
                              </td>
                              <td>
                                {#if canManageSelectedMembers}
                                  <select
                                    class="select py-1 text-xs min-h-[30px]"
                                    aria-label={`Role for ${member.username || member.user_id}`}
                                    value={member.role}
                                    disabled={updatingMemberUserId === member.user_id}
                                    onchange={(e) => handleUpdateMemberRole(member, e.currentTarget.value)}
                                  >
                                    {#each ROLE_OPTIONS as opt}
                                      <option value={opt.value}>{opt.label}</option>
                                    {/each}
                                  </select>
                                {:else}
                                  <StatusBadge variant={badge.variant} label={badge.label} />
                                {/if}
                              </td>
                              <td class="num">
                                {#if canManageSelectedMembers}
                                  <button
                                    type="button"
                                    class="btn btn-danger btn-sm"
                                    disabled={removingMemberUserId === member.user_id}
                                    onclick={() => handleRemoveMember(member)}
                                  >
                                    {removingMemberUserId === member.user_id ? 'Removing...' : 'Remove'}
                                  </button>
                                {:else}
                                  <span class="text-xs text-muted">Read only</span>
                                {/if}
                              </td>
                            </tr>
                          {/each}
                        </tbody>
                      </table>
                    </div>
                  {/if}

                  {#if canManageSelectedMembers}
                    <form class="flex flex-wrap items-end gap-2 pt-1" onsubmit={handleAddMember} novalidate>
                      <div class="field flex-1 min-w-[150px]">
                        <label for="member-username">Username</label>
                        <input
                          id="member-username"
                          type="text"
                          class="input"
                          bind:value={newMemberUsername}
                          placeholder="k6wx"
                          required
                        />
                      </div>
                      <div class="field w-32">
                        <label for="member-role">Role</label>
                        <select id="member-role" class="select" bind:value={newMemberRole}>
                          {#each ROLE_OPTIONS as opt}
                            <option value={opt.value}>{opt.label}</option>
                          {/each}
                        </select>
                      </div>
                      <button
                        type="submit"
                        class="btn btn-primary"
                        disabled={savingSection === 'members'}
                      >
                        {savingSection === 'members' ? 'Saving...' : 'Add member'}
                      </button>
                    </form>
                  {:else}
                    <p class="text-xs text-muted">
                      Only logbook officers can add, change, or remove members.
                    </p>
                  {/if}
                </div>
              {/if}

              <!-- Separate Per-Logbook OQRS Settings Card -->
              {#if oqrsFeatureEnabled && selectedMembersLogbook}
                {@const oqrsCallsign = (selectedMembersLogbook.callsign || selectedMembersLogbook.station_callsign || '').trim().toUpperCase()}
                {@const oqrsPublicPath = oqrsCallsign ? `/oqrs/${encodeURIComponent(oqrsCallsign)}` : '/oqrs'}
                <form
                  class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3.5"
                  onsubmit={handleSaveLogbookOQRS}
                >
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <h3 class="text-sm font-semibold text-ink">OQRS: {selectedMembersLogbook.name}</h3>
                      <p class="text-xs text-muted mt-0.5">
                        Online QSL Request System settings for this logbook.
                      </p>
                    </div>
                    <span class="callsign text-xs">
                      {oqrsCallsign}
                    </span>
                  </div>

                  {#if canManageSelectedMembers}
                    <label class="flex items-center gap-2 text-sm">
                      <input type="checkbox" bind:checked={oqrsEnabled} />
                      <span>Enable OQRS requests for this logbook</span>
                    </label>

                    {#if oqrsEnabled}
                      {#if oqrsCallsign}
                        <div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-md border border-border bg-surface">
                          <div class="min-w-0 flex flex-col gap-0.5">
                            <span class="text-xs text-muted">Public OQRS link</span>
                            <a
                              href={oqrsPublicPath}
                              target="_blank"
                              rel="noopener noreferrer"
                              class="mono text-xs truncate"
                            >
                              {oqrsPublicPath}
                            </a>
                          </div>
                          <button
                            type="button"
                            class="btn btn-sm shrink-0"
                            onclick={handleCopyOQRSLink}
                          >
                            {oqrsLinkCopied ? 'Copied' : 'Copy link'}
                          </button>
                        </div>
                      {/if}

                      <label class="flex items-center gap-2 text-sm">
                        <input type="checkbox" bind:checked={oqrsNotifyEmail} />
                        <span>Email logbook officers on new OQRS requests</span>
                      </label>

                      <fieldset class="border-0 p-0 m-0 flex flex-col gap-2 pt-2 border-t border-border-muted">
                        <legend class="text-xs font-semibold text-muted mb-1">Allowed delivery methods</legend>
                        <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
                          <label class="flex items-center gap-2 text-sm">
                            <input type="checkbox" bind:checked={oqrsAllowBureau} />
                            <span>Bureau (B)</span>
                          </label>
                          <label class="flex items-center gap-2 text-sm">
                            <input type="checkbox" bind:checked={oqrsAllowDirect} />
                            <span>Direct (D)</span>
                          </label>
                          <label class="flex items-center gap-2 text-sm">
                            <input type="checkbox" bind:checked={oqrsAllowElectronic} />
                            <span>Electronic (LoTW / eQSL)</span>
                          </label>
                        </div>
                      </fieldset>

                      <fieldset class="border-0 p-0 m-0 flex flex-col gap-2 pt-2 border-t border-border-muted">
                        <legend class="text-xs font-semibold text-muted mb-1">Automatic matching</legend>
                        <label class="flex items-center gap-2 text-sm">
                          <input type="checkbox" bind:checked={oqrsAutoMatch} />
                          <span>Auto-match Bureau and Electronic requests (±50 min)</span>
                        </label>
                        <label class="flex items-center gap-2 text-sm {oqrsAutoMatch ? '' : 'opacity-60'}">
                          <input
                            type="checkbox"
                            bind:checked={oqrsAutoMatchDirect}
                            disabled={!oqrsAutoMatch}
                          />
                          <span>Auto-match Direct requests (±50 min)</span>
                        </label>
                      </fieldset>

                      <div class="field">
                        <label for="oqrs-note">OQRS instructions / QSL manager note</label>
                        <textarea id="oqrs-note" rows="2" class="textarea" bind:value={oqrsNote} placeholder="Direct QSL via bureau or SASE..."></textarea>
                      </div>
                    {/if}

                    <div class="flex justify-end">
                      <button type="submit" class="btn btn-primary btn-sm" disabled={savingSection === 'oqrs'}>
                        {savingSection === 'oqrs' ? 'Saving...' : 'Save OQRS settings'}
                      </button>
                    </div>
                  {:else}
                    {#if oqrsEnabled && oqrsCallsign}
                      <div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-md border border-border bg-surface">
                        <div class="min-w-0 flex flex-col gap-0.5">
                          <span class="text-xs text-muted">Public OQRS link</span>
                          <a
                            href={oqrsPublicPath}
                            target="_blank"
                            rel="noopener noreferrer"
                            class="mono text-xs truncate"
                          >
                            {oqrsPublicPath}
                          </a>
                        </div>
                        <button
                          type="button"
                          class="btn btn-sm shrink-0"
                          onclick={handleCopyOQRSLink}
                        >
                          {oqrsLinkCopied ? 'Copied' : 'Copy link'}
                        </button>
                      </div>
                    {/if}
                    <p class="text-xs text-muted">
                      Only logbook officers can change OQRS settings for this logbook.
                    </p>
                  {/if}
                </form>
              {/if}
            </div>

            <!-- Create Logbook Form -->
            <form
              class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3"
              onsubmit={handleCreateLogbook}
              novalidate
            >
              <div>
                <h3 class="text-sm font-semibold text-ink">Create logbook</h3>
                <p class="text-xs text-muted mt-0.5">
                  {clubStationsEnabled
                    ? 'Start a personal logbook under your callsign or a shared club station logbook.'
                    : 'Start a personal logbook under your callsign.'}
                </p>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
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
              </div>

              <div class="grid grid-cols-1 {clubStationsEnabled ? 'sm:grid-cols-2' : ''} gap-3">
                {#if clubStationsEnabled}
                  <div class="field">
                    <label for="new-lb-kind">Ownership type</label>
                    <select id="new-lb-kind" class="select" bind:value={newLogbookKind}>
                      <option value="personal">Personal logbook</option>
                      <option value="club">Club station logbook</option>
                    </select>
                  </div>
                {/if}

                <div class="field">
                  <label for="new-lb-desc">Description (optional)</label>
                  <input
                    id="new-lb-desc"
                    type="text"
                    class="input"
                    bind:value={newLogbookDescription}
                    placeholder="Portable activations"
                  />
                </div>
              </div>

              <div class="flex justify-end pt-1">
                <button type="submit" class="btn btn-primary" disabled={savingSection === 'logbooks'}>
                  {savingSection === 'logbooks' ? 'Creating...' : 'Create logbook'}
                </button>
              </div>
            </form>
          </div>
        </div>
      </section>

      {#if selectedMembersLogbook}
        <section class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">Logbook sync</h2>
              <p class="card-subtitle">
                Choose an account and sync direction for {selectedMembersLogbook.name}. Sync cadence is managed automatically by the worker.
              </p>
            </div>
            <span class="callsign">
              {selectedMembersLogbook.callsign || selectedMembersLogbook.station_callsign}
            </span>
          </div>

          <div class="card-body flex flex-col gap-5">
            {#if logbookSyncLoading}
              <p class="text-sm text-muted">Loading logbook sync settings...</p>
            {:else}
              <div class="table-wrap">
                <table class="data-table">
                  <thead>
                    <tr>
                      <th>Service</th>
                      <th>Account</th>
                      <th>Sync direction</th>
                      <th
                        title="Push newly logged QSOs immediately (and propagate edits/deletes where supported). Bulk imports still use scheduled sync."
                      >
                        Real-time
                      </th>
                      <th>Last sync</th>
                      <th>Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each visibleLogbookSyncProviders as spec (spec.value)}
                      {@const draft = logbookSyncDrafts[spec.value] || {
                        accountId: '',
                        direction: 'none',
                        realtimeEnabled: false
                      }}
                      {@const accts = syncAccountsForProvider(spec.value)}
                      {@const sched = syncSchedules.find((s) => String(s.provider || '').toLowerCase() === spec.value)}
                      {@const link = logbookProviderLinks.find((l) => String(l.provider || '').toLowerCase() === spec.value)}
                      <tr>
                        <td>
                          <strong>{spec.label}</strong>
                          {#if spec.hint}
                            <div class="text-xs text-muted mt-0.5">{spec.hint}</div>
                          {/if}
                          {#if sched?.last_result || link?.last_sync_result}
                            <div class="text-xs text-muted mt-0.5">
                              {formatNumbersInText(sched?.last_result || link?.last_sync_result, displayPrefs?.units)}
                            </div>
                          {/if}
                        </td>
                        <td>
                          <select
                            class="select min-w-[200px]"
                            aria-label={`${spec.label} account`}
                            value={draft.accountId}
                            onchange={(e) => {
                              const nextAccountId = e.currentTarget.value;
                              logbookSyncDrafts = {
                                ...logbookSyncDrafts,
                                [spec.value]: {
                                  ...draft,
                                  accountId: nextAccountId,
                                  realtimeEnabled: nextAccountId ? Boolean(draft.realtimeEnabled) : false
                                }
                              };
                            }}
                          >
                            <option value="">-- None --</option>
                            {#each accts as acct (acct.id)}
                              <option value={String(acct.id)}>
                                {acct.label || spec.label}{acct.username ? ` (${acct.username})` : ''}
                              </option>
                            {/each}
                          </select>
                        </td>
                        <td>
                          <select
                            class="select min-w-[180px]"
                            aria-label={`${spec.label} sync direction`}
                            value={draft.direction}
                            onchange={(e) => {
                              logbookSyncDrafts = {
                                ...logbookSyncDrafts,
                                [spec.value]: { ...draft, direction: e.currentTarget.value }
                              };
                            }}
                          >
                            <option value="none">None</option>
                            <option value="upload">Sync to service (upload)</option>
                            {#if spec.supportsDownload}
                              <option value="download">Sync from service (download)</option>
                              <option value="both">Both (upload &amp; download)</option>
                            {/if}
                          </select>
                        </td>
                        <td>
                          <label
                            class="inline-flex items-center gap-2 text-xs text-ink whitespace-nowrap"
                            class:cursor-pointer={Boolean(draft.accountId)}
                            class:cursor-not-allowed={!draft.accountId}
                            class:opacity-60={!draft.accountId}
                            title="Push newly logged QSOs immediately (and propagate edits/deletes where supported). Bulk imports still use scheduled sync."
                          >
                            <input
                              type="checkbox"
                              class="accent-[var(--accent)]"
                              aria-label={`Real-time sync for ${spec.label}`}
                              checked={Boolean(draft.realtimeEnabled)}
                              disabled={!draft.accountId}
                              onchange={(e) => {
                                logbookSyncDrafts = {
                                  ...logbookSyncDrafts,
                                  [spec.value]: {
                                    ...draft,
                                    realtimeEnabled: e.currentTarget.checked
                                  }
                                };
                              }}
                            />
                            <span class="text-muted">
                              {spec.supportsEditDelete ? 'Add, edit, delete' : 'Add only'}
                            </span>
                          </label>
                        </td>
                        <td class="mono text-xs whitespace-nowrap text-muted">
                          {formatIsoDate(sched?.last_run_at || link?.last_sync_at)}
                        </td>
                        <td>
                          <div class="flex flex-wrap items-center gap-1.5">
                            <button
                              type="button"
                              class="btn btn-sm btn-primary"
                              disabled={savingLogbookSyncProvider === spec.value}
                              onclick={() => handleSaveLogbookSyncRow(spec.value)}
                            >
                              <Save class="w-3.5 h-3.5" aria-hidden="true" />
                              <span>{savingLogbookSyncProvider === spec.value ? 'Saving...' : 'Save'}</span>
                            </button>
                            {#if spec.value === 'lotw' || spec.value === 'qrz'}
                              <button
                                type="button"
                                class="btn btn-sm"
                                title="One-time bounded sync from your earliest QSO date to mark already-uploaded QSOs as sent"
                                disabled={reconcilingSyncProvider === spec.value}
                                onclick={() => handleReconcileLogbookSync(spec.value)}
                              >
                                <RefreshCw class="w-3.5 h-3.5" aria-hidden="true" />
                                <span>{reconcilingSyncProvider === spec.value ? 'Queuing...' : 'Reconcile'}</span>
                              </button>
                            {/if}
                            {#if spec.value === 'hamqth'}
                              <button
                                type="button"
                                class="btn btn-sm"
                                title="Replace your entire HamQTH remote logbook with this Signal Book logbook"
                                disabled={hamqthReplacing}
                                onclick={openHamqthReplaceModal}
                              >
                                <AlertTriangle class="w-3.5 h-3.5 text-alert" aria-hidden="true" />
                                <span>Replace remote log</span>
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

            <div class="border-t border-border-muted pt-4 flex flex-col gap-4">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h3 class="text-sm font-semibold text-ink">Sync accounts</h3>
                  <p class="text-xs text-muted mt-0.5">
                    Encrypted credentials stored here can be reused across any logbook you manage.
                  </p>
                </div>
                <StatusBadge variant="confirmed" label="Encrypted at rest" />
              </div>

              {#if reusableSyncAccounts.length === 0}
                <p class="text-sm text-muted">
                  No sync accounts saved yet. Add one below, then select it for any logbook above.
                </p>
              {:else}
                <div class="table-wrap">
                  <table class="data-table">
                    <thead>
                      <tr>
                        <th>Service</th>
                        <th>Label</th>
                        <th>Username / Callsign</th>
                        <th>Status</th>
                        <th>Secret</th>
                        <th>Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each reusableSyncAccounts as acct (acct.id)}
                        <tr>
                          <td><strong>{providerLabel(acct.provider)}</strong></td>
                          <td>{acct.label || '--'}</td>
                          <td class="mono">{acct.username || '--'}</td>
                          <td>
                            <div class="flex flex-col gap-1">
                              <div>
                                <StatusBadge
                                  variant={acct.disabled ? 'alert' : 'confirmed'}
                                  label={acct.disabled ? 'Disabled' : 'Active'}
                                />
                              </div>
                              {#if acct.disabled && acct.disabled_reason}
                                <span class="text-xs text-alert max-w-xs break-words">
                                  {acct.disabled_reason}
                                </span>
                              {/if}
                              {#if acct.disabled && acct.blocked_until}
                                <span class="text-xs text-muted mono">
                                  {formatBlockedUntil(acct.blocked_until)}
                                </span>
                              {/if}
                            </div>
                          </td>
                          <td>
                            <StatusBadge
                              variant={acct.has_secret ? 'confirmed' : 'unworked'}
                              label={acct.has_secret ? 'Encrypted' : 'None'}
                            />
                          </td>
                          <td>
                            <div class="flex items-center gap-1.5">
                              {#if acct.disabled}
                                <button
                                  type="button"
                                  class="btn btn-sm"
                                  disabled={reenablingAccountId === acct.id}
                                  onclick={() => handleReenableProviderAccount(acct)}
                                >
                                  {reenablingAccountId === acct.id ? 'Enabling...' : 'Re-enable'}
                                </button>
                              {/if}
                              <button
                                type="button"
                                class="btn btn-sm btn-icon-sm"
                                title={`Edit ${acct.label || providerLabel(acct.provider)}`}
                                aria-label={`Edit ${acct.label || providerLabel(acct.provider)}`}
                                onclick={() => openEditProviderAccount(acct)}
                              >
                                <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
                              </button>
                              <button
                                type="button"
                                class="btn btn-sm btn-danger btn-icon-sm"
                                disabled={deletingAccountId === acct.id}
                                title={`Remove ${acct.label || providerLabel(acct.provider)}`}
                                aria-label={`Remove ${acct.label || providerLabel(acct.provider)}`}
                                onclick={() => handleDeleteProviderAccount(acct)}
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
              {/if}

              <form
                class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3"
                onsubmit={handleCreateLogbookSyncAccount}
                novalidate
              >
                <h4 class="text-sm font-semibold text-ink">Add sync account</h4>
                <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
                  <div class="field">
                    <label for="sync-acct-provider">Service</label>
                    <select id="sync-acct-provider" class="select" bind:value={newSyncProvider}>
                      {#each visibleLogbookSyncProviders as opt}
                        <option value={opt.value}>{opt.label}</option>
                      {/each}
                    </select>
                  </div>
                  <div class="field">
                    <label for="sync-acct-label">Label</label>
                    <input
                      id="sync-acct-label"
                      type="text"
                      class="input"
                      bind:value={newSyncLabel}
                      placeholder="Primary login"
                    />
                  </div>
                  <div class="field">
                    <label for="sync-acct-username">
                      {newSyncProvider === 'clublog'
                        ? 'Operator callsign'
                        : newSyncProvider === 'hamqth'
                          ? 'Username (optional for API key)'
                          : 'Username / Callsign'}
                    </label>
                    <input
                      id="sync-acct-username"
                      type="text"
                      class="input mono"
                      bind:value={newSyncUsername}
                      placeholder={newSyncProvider === 'clublog'
                        ? 'W1AW'
                        : newSyncProvider === 'hamqth'
                          ? 'Leave blank for hqk_... API key'
                          : 'W1AW'}
                      autocomplete="username"
                    />
                  </div>
                  <div class="field">
                    <label for="sync-acct-secret">
                      {newSyncProvider === 'clublog'
                        ? 'ClubLog API token'
                        : newSyncProvider === 'hamqth'
                          ? 'API key (hqk_...) or password'
                          : 'Password / API key'}
                    </label>
                    <input
                      id="sync-acct-secret"
                      type="password"
                      class="input"
                      bind:value={newSyncSecret}
                      placeholder={newSyncProvider === 'clublog'
                        ? 'cl_...'
                        : newSyncProvider === 'hamqth'
                          ? 'hqk_... or password'
                          : 'Encrypted at rest'}
                      autocomplete="off"
                    />
                  </div>
                </div>
                <div class="flex justify-end">
                  <button
                    type="submit"
                    class="btn btn-primary"
                    disabled={savingSection === 'logbook-sync-accounts'}
                  >
                    {savingSection === 'logbook-sync-accounts' ? 'Saving...' : 'Add sync account'}
                  </button>
                </div>
              </form>
            </div>
          </div>
        </section>
      {/if}
    </div>
  {:else if activeTab === 'locations'}
    <div
      id="panel-locations"
      role="tabpanel"
      aria-labelledby="tab-locations"
      class="flex flex-col gap-5"
    >
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Station locations</h2>
            <p class="card-subtitle">
              Snapshotted onto every QSO logged or imported under the selected operating site.
            </p>
          </div>
          <button type="button" class="btn btn-sm" onclick={startNewLocation}>
            <Plus class="w-3.5 h-3.5" aria-hidden="true" />
            <span>New location</span>
          </button>
        </div>

        <div class="card-body grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
          <!-- Left: Unified Station Locations List -->
          <div class="lg:col-span-4 flex flex-col gap-3">
            {#if unifiedLocations.length === 0}
              <p class="text-sm text-muted">No station locations configured yet.</p>
            {:else}
              <div class="flex flex-col gap-2">
                {#each unifiedLocations as loc (loc.id)}
                  {@const g = loc.gridsquare || loc.my_gridsquare}
                  {@const d = loc.dxcc ?? loc.my_dxcc}
                  {@const st = loc.state || loc.my_state}
                  {@const cty = loc.county || loc.my_county}
                  {@const pota = loc.pota_ref || loc.my_pota_ref}
                  {@const iota = loc.iota || loc.my_iota}
                  {@const defaultRadioName = radioNameById(loc.default_radio_id)}
                  {@const defaultAntennaName = antennaNameById(loc.default_antenna_id)}
                  {@const locLbIds = Array.isArray(loc.logbook_ids) ? loc.logbook_ids.map(String) : (loc.logbook_id ? [String(loc.logbook_id)] : [])}
                  {@const locDefIds = Array.isArray(loc.default_logbook_ids) ? loc.default_logbook_ids.map(String) : []}
                  {@const isSelected = !creatingLocation && String(loc.id) === String(selectedLocationId)}
                  <button
                    type="button"
                    class="flex flex-col gap-1.5 w-full p-3 border rounded-md text-left cursor-pointer transition-colors {isSelected
                      ? 'border-accent bg-confirmed-bg/35 text-ink'
                      : 'border-border bg-surface hover:bg-subtle text-ink'}"
                    onclick={() => selectLocation(loc)}
                  >
                    <div class="flex flex-wrap items-center justify-between gap-2">
                      <span class="flex flex-wrap items-center gap-1.5">
                        <strong class="text-sm">{loc.name}</strong>
                        {#if loc.owner_type === 'logbook'}
                          <StatusBadge variant="neutral" label="Club" />
                        {/if}
                      </span>
                      <span class="callsign text-xs">{loc.station_callsign}</span>
                    </div>
                    <div class="flex flex-wrap gap-x-2.5 gap-y-0.5 text-xs text-muted">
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
                    {#if defaultRadioName || defaultAntennaName || loc.power_watts}
                      <div class="flex flex-wrap gap-x-2.5 gap-y-0.5 text-xs text-muted">
                        {#if defaultRadioName}
                          <span>Radio: <span class="text-ink">{defaultRadioName}</span></span>
                        {/if}
                        {#if defaultAntennaName}
                          <span>Antenna: <span class="text-ink">{defaultAntennaName}</span></span>
                        {/if}
                        {#if loc.power_watts}
                          <span class="mono">{loc.power_watts} W</span>
                        {/if}
                      </div>
                    {/if}
                    <div class="flex flex-wrap items-center gap-1 pt-1">
                      {#if locLbIds.length === 0}
                        <span class="text-[11px] text-muted italic">Not linked to any logbook</span>
                      {:else}
                        {#each locLbIds as lbId (lbId)}
                          <span class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-border-muted bg-canvas text-[11px] text-ink">
                            {#if locDefIds.includes(lbId)}
                              <Star class="w-2.5 h-2.5 text-warning fill-current shrink-0" aria-hidden="true" />
                            {/if}
                            <span class="truncate max-w-[180px]">{logbookLabelById(lbId)}</span>
                          </span>
                        {/each}
                      {/if}
                    </div>
                  </button>
                {/each}
              </div>
            {/if}
          </div>

          <!-- Right: Location Editor + Credentials + Bulk Reapply -->
          <div class="lg:col-span-8 flex flex-col gap-4">
            <form
              class="flex flex-col gap-4"
              onsubmit={handleSaveLocation}
              novalidate
            >
              <!-- Sub-card 1: Identity & Callsign -->
              <div class="p-4 border border-border rounded-md bg-surface flex flex-col gap-3">
                <div>
                  <h3 class="text-sm font-semibold text-ink">
                    {creatingLocation || !selectedLocationId ? 'New location: identity & callsign' : 'Identity & callsign'}
                  </h3>
                  <p class="text-xs text-muted mt-0.5">
                    Changes apply to future QSOs. Existing contacts keep their original snapshot unless you reapply below.
                  </p>
                </div>

                {#if creatingLocation && manageableClubLogbooks.length > 0}
                  <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div class="field">
                      <label for="loc-owner-scope">Location scope</label>
                      <select
                        id="loc-owner-scope"
                        class="select"
                        value={locOwnerType === 'logbook' ? `club:${locOwnerId}` : 'user'}
                        onchange={(e) => {
                          const val = e.currentTarget.value;
                          if (val.startsWith('club:')) {
                            locOwnerType = 'logbook';
                            locOwnerId = val.slice(5);
                            const clubLb = manageableClubLogbooks.find((lb) => String(lb.id) === locOwnerId);
                            if (clubLb?.callsign) locCallsign = clubLb.callsign;
                            locLinkedLogbookIds = [locOwnerId];
                            locDefaultLogbookIds = [];
                            locIsDefault = false;
                          } else {
                            locOwnerType = 'user';
                            locOwnerId = '';
                            locIsDefault = false;
                          }
                          locDefaultRadioId = '';
                          locDefaultAntennaId = '';
                        }}
                      >
                        <option value="user">Personal (shareable across personal logbooks)</option>
                        {#each manageableClubLogbooks as clubLb (clubLb.id)}
                          <option value="club:{clubLb.id}">Club: {clubLb.name} ({clubLb.callsign})</option>
                        {/each}
                      </select>
                    </div>
                  </div>
                {/if}

                <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div class="field">
                    <label for="loc-name">Location name</label>
                    <input id="loc-name" type="text" class="input" bind:value={locName} required />
                  </div>
                  <div class="field">
                    <label for="loc-callsign">Station callsign</label>
                    <input id="loc-callsign" type="text" class="input mono" bind:value={locCallsign} required />
                  </div>
                </div>

                <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div class="field">
                    <label for="loc-default-radio">Default radio</label>
                    <select id="loc-default-radio" class="select" bind:value={locDefaultRadioId}>
                      <option value="">None</option>
                      {#each locationEligibleRadios as radio (radio.id)}
                        <option value={String(radio.id)}>
                          {radio.name}{radio.enabled === false ? ' (Disabled)' : ''}
                        </option>
                      {/each}
                    </select>
                  </div>
                  <div class="field">
                    <label for="loc-default-antenna">Default antenna</label>
                    <select id="loc-default-antenna" class="select" bind:value={locDefaultAntennaId}>
                      <option value="">None</option>
                      {#each locationEligibleAntennas as antenna (antenna.id)}
                        <option value={String(antenna.id)}>
                          {antenna.name}{antenna.enabled === false ? ' (Disabled)' : ''}
                        </option>
                      {/each}
                    </select>
                  </div>
                  <div class="field">
                    <label for="loc-power">Power (watts)</label>
                    <input id="loc-power" type="text" inputmode="numeric" class="input mono" bind:value={locPowerWatts} />
                  </div>
                </div>

                {#if isEditingClubLocation}
                  <div class="flex flex-col gap-1.5 pt-2 border-t border-border-muted">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="text-xs font-semibold text-ink">Club logbook</span>
                      <span class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full border border-border bg-canvas text-xs text-ink">
                        <span class="font-medium">{logbookLabelById(editingClubLogbookId)}</span>
                      </span>
                    </div>
                    <label class="inline-flex items-center gap-2 text-sm font-medium text-ink cursor-pointer">
                      <input type="checkbox" class="accent-[var(--accent)]" bind:checked={locIsDefault} />
                      <span>Default station location for this club logbook</span>
                    </label>
                    <p class="text-xs text-muted">
                      Club station locations belong exclusively to this club logbook.
                    </p>
                  </div>
                {:else}
                  <div class="flex flex-col gap-2 pt-2 border-t border-border-muted">
                    <div>
                      <label for="loc-logbook-tag-picker" class="text-xs font-semibold text-ink">
                        Used in logbooks
                      </label>
                      <p class="text-xs text-muted mt-0.5">
                        Add any personal logbooks that operate from this location. Click the star on a logbook tag to set it as default for that logbook.
                      </p>
                    </div>
                    <div class="flex flex-wrap items-center gap-1.5 min-h-[42px] px-2.5 py-2 border border-border rounded-md bg-canvas focus-within:border-accent">
                      {#each locLinkedLogbookIds as lbKey (lbKey)}
                        {@const isDef = locDefaultLogbookIds.includes(lbKey)}
                        <span class="inline-flex items-center gap-1.5 pl-2 pr-1 py-1 rounded-full border text-xs {isDef
                          ? 'border-accent/60 bg-accent-subtle/50 text-ink'
                          : 'border-border bg-surface text-ink'}">
                          <button
                            type="button"
                            class="inline-flex items-center justify-center p-0.5 rounded-full bg-transparent border-0 cursor-pointer {isDef
                              ? 'text-warning'
                              : 'text-muted hover:text-ink'}"
                            title={isDef ? 'Default for this logbook (click to unset)' : 'Set as default for this logbook'}
                            aria-label={isDef ? `Unset default for ${logbookLabelById(lbKey)}` : `Set as default for ${logbookLabelById(lbKey)}`}
                            onclick={() => toggleLocDefaultLogbook(lbKey)}
                          >
                            <Star class="w-3.5 h-3.5 {isDef ? 'fill-current' : ''}" aria-hidden="true" />
                          </button>
                          <span class="font-medium">{logbookLabelById(lbKey)}</span>
                          <button
                            type="button"
                            class="inline-flex items-center justify-center p-0.5 rounded-full bg-transparent border-0 text-muted hover:text-ink cursor-pointer"
                            title="Remove logbook"
                            aria-label="Remove {logbookLabelById(lbKey)}"
                            onclick={() => removeLocLinkedLogbook(lbKey)}
                          >
                            <X class="w-3.5 h-3.5" aria-hidden="true" />
                          </button>
                        </span>
                      {/each}
                      {#if unlinkedPersonalLogbooks.length > 0}
                        <select
                          id="loc-logbook-tag-picker"
                          class="text-xs bg-transparent border-0 text-ink focus:outline-none py-1 pr-2 cursor-pointer"
                          bind:value={locTagPickerValue}
                          onchange={(e) => addLocLinkedLogbook(e.currentTarget.value)}
                        >
                          <option value="">+ Add logbook...</option>
                          {#each unlinkedPersonalLogbooks as lb (lb.id)}
                            <option value={String(lb.id)}>{lb.callsign} — {lb.name}</option>
                          {/each}
                        </select>
                      {:else if locLinkedLogbookIds.length === 0}
                        <span class="text-xs text-muted">No personal logbooks available.</span>
                      {/if}
                    </div>
                  </div>
                {/if}
              </div>

              <!-- Sub-card 2: Location & Grid -->
              <div class="p-4 border border-border rounded-md bg-surface flex flex-col gap-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 class="text-sm font-semibold text-ink">Location & grid</h3>
                    <p class="text-xs text-muted mt-0.5">
                      Maidenhead locator, DXCC entity, zones, and administrative subdivision.
                    </p>
                  </div>
                  <div class="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      class="btn btn-sm"
                      disabled={lookingUpLocGrid || locGrid.trim().length < 4}
                      onclick={() => handleLocationGridLookup(true)}
                    >
                      {lookingUpLocGrid ? 'Looking up...' : 'Fill from grid'}
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm"
                      disabled={locatingGrid}
                      onclick={handleUseBrowserLocation}
                    >
                      {locatingGrid ? 'Locating...' : 'Use browser location'}
                    </button>
                  </div>
                </div>

                <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
                  <div class="field">
                    <label for="loc-grid">Maidenhead grid</label>
                    <input
                      id="loc-grid"
                      type="text"
                      class="input mono"
                      bind:value={locGrid}
                      onblur={() => handleLocationGridLookup(false)}
                      placeholder="EN34ab"
                    />
                  </div>
                  <div class="field">
                    <label for="loc-dxcc">DXCC entity</label>
                    <DxccSelect
                      id="loc-dxcc"
                      bind:value={locDxcc}
                      allowEmpty={true}
                      emptyLabel="Select DXCC entity"
                    />
                  </div>
                  <div class="field">
                    <label for="loc-cq">CQ zone</label>
                    <input id="loc-cq" type="text" inputmode="numeric" class="input mono" bind:value={locCqZone} />
                  </div>
                  <div class="field">
                    <label for="loc-itu">ITU zone</label>
                    <input id="loc-itu" type="text" inputmode="numeric" class="input mono" bind:value={locItuZone} />
                  </div>
                </div>

                <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div class="field">
                    <label for="loc-state">State / primary subdivision</label>
                    <input id="loc-state" type="text" class="input mono" bind:value={locState} />
                  </div>
                  <div class="field">
                    <label for="loc-county">County</label>
                    <input id="loc-county" type="text" class="input" bind:value={locCounty} />
                  </div>
                </div>
              </div>

              <!-- Sub-card 3: Award References -->
              <div class="p-4 border border-border rounded-md bg-surface flex flex-col gap-3">
                <div>
                  <h3 class="text-sm font-semibold text-ink">Award references</h3>
                  <p class="text-xs text-muted mt-0.5">
                    Snapshotted as MY_POTA_REF, MY_SOTA_REF, MY_IOTA, and MY_WWFF_REF on logged QSOs.
                  </p>
                </div>

                <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
                  <div class="field">
                    <label for="loc-pota">POTA reference</label>
                    <AwardRefInput id="loc-pota" program="pota" bind:value={locPota} placeholder="US-2485" />
                  </div>
                  <div class="field">
                    <label for="loc-sota">SOTA reference</label>
                    <AwardRefInput id="loc-sota" program="sota" bind:value={locSota} placeholder="W0M/..." />
                  </div>
                  <div class="field">
                    <label for="loc-iota">IOTA reference</label>
                    <AwardRefInput id="loc-iota" program="iota" bind:value={locIota} placeholder="NA-099" />
                  </div>
                  <div class="field">
                    <label for="loc-wwff">WWFF reference</label>
                    <AwardRefInput id="loc-wwff" program="wwff" bind:value={locWwff} placeholder="KFF-2485" />
                  </div>
                </div>
              </div>

              <div class="flex flex-wrap items-center justify-end gap-2">
                {#if creatingLocation && unifiedLocations.length > 0}
                  <button
                    type="button"
                    class="btn"
                    onclick={() => selectLocation(unifiedLocations[0])}
                  >
                    Cancel
                  </button>
                {/if}
                <button
                  type="submit"
                  class="btn btn-primary"
                  disabled={savingSection === 'locations' || deletingLocation}
                >
                  {#if savingSection === 'locations'}
                    Saving...
                  {:else if creatingLocation || !selectedLocationId}
                    Create station location
                  {:else}
                    Save station location
                  {/if}
                </button>
                {#if !creatingLocation && selectedLocationId}
                  <button
                    type="button"
                    class="btn btn-danger"
                    disabled={savingSection === 'locations' || deletingLocation}
                    onclick={() => {
                      confirmingDeleteLocation = !confirmingDeleteLocation;
                      clearFeedback();
                    }}
                  >
                    <Trash2 class="w-4 h-4" aria-hidden="true" />
                    <span>Delete location</span>
                  </button>
                {/if}
              </div>

              {#if confirmingDeleteLocation && !creatingLocation && selectedLocationId}
                <div class="p-3 border border-alert/40 bg-alert/10 rounded-md flex flex-wrap items-center justify-between gap-3">
                  <p class="text-xs text-ink">
                    Delete <strong>{locName || 'this location'}</strong> and any stored location sync credentials? Existing QSOs keep their snapshotted station details.
                  </p>
                  <div class="flex items-center gap-2">
                    <button
                      type="button"
                      class="btn btn-sm"
                      disabled={deletingLocation}
                      onclick={() => (confirmingDeleteLocation = false)}
                    >
                      Cancel
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm btn-danger"
                      disabled={deletingLocation}
                      onclick={handleDeleteLocation}
                    >
                      <Trash2 class="w-3.5 h-3.5" aria-hidden="true" />
                      <span>{deletingLocation ? 'Deleting...' : 'Confirm delete'}</span>
                    </button>
                  </div>
                </div>
              {/if}
            </form>

            {#if !creatingLocation && selectedLocationId}
              <div class="p-4 border border-border rounded-md bg-surface flex flex-col gap-4">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 class="text-sm font-semibold text-ink">Station-location sync credentials</h3>
                    <p class="text-xs text-muted mt-0.5">
                      Scope QRZ Logbook API keys, HRDlog upload codes, eQSL QTH nicknames, and real-time endpoints to this location.
                    </p>
                  </div>
                  <StatusBadge variant="confirmed" label="Encrypted at rest" />
                </div>

                {#if locationCredsLoading}
                  <p class="text-sm text-muted">Loading station-location credentials...</p>
                {:else if locationCreds.length === 0}
                  <p class="text-sm text-muted">No provider credentials configured for this station location yet.</p>
                {:else}
                  <div class="table-wrap">
                    <table class="data-table">
                      <thead>
                        <tr>
                          <th>Provider</th>
                          <th>Username / QTH</th>
                          <th>Status</th>
                          <th>Secret</th>
                          <th>Real-time</th>
                          <th>Last sync</th>
                          <th>Actions</th>
                        </tr>
                      </thead>
                      <tbody>
                        {#each locationCreds as cred (cred.id || cred.provider)}
                          <tr>
                            <td>
                              <strong>{locationCredProviderLabel(cred.provider)}</strong>
                              {#if cred.endpoint_url}
                                <div class="text-xs text-muted mono">{cred.endpoint_url}</div>
                              {/if}
                            </td>
                            <td class="mono">{cred.username || '-'}</td>
                            <td>
                              <div class="flex flex-col gap-1">
                                <div>
                                  <StatusBadge
                                    variant={cred.disabled ? 'alert' : 'confirmed'}
                                    label={cred.disabled ? 'Disabled' : 'Active'}
                                  />
                                </div>
                                {#if cred.disabled && cred.disabled_reason}
                                  <span class="text-xs text-alert max-w-xs break-words">
                                    {cred.disabled_reason}
                                  </span>
                                {/if}
                              </div>
                            </td>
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
                              {#if cred.last_sync_at || cred.last_sync_result}
                                <div class="flex flex-col gap-0.5 max-w-xs">
                                  {#if cred.last_sync_at}
                                    <span class="mono text-xs whitespace-nowrap text-muted">
                                      {formatIsoDate(cred.last_sync_at)}
                                    </span>
                                  {/if}
                                  {#if cred.last_sync_result}
                                    <span class="text-xs text-muted break-words">
                                      {formatNumbersInText(cred.last_sync_result, displayPrefs?.units)}
                                    </span>
                                  {/if}
                                </div>
                              {:else}
                                <span class="text-xs text-muted">--</span>
                              {/if}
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

                <form
                  class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3"
                  onsubmit={handleSaveLocationCredential}
                  novalidate
                >
                  <h4 class="text-sm font-semibold text-ink">Save location credential</h4>
                  {#if selectedLocCredSpec?.hint}
                    <p class="field-hint">{selectedLocCredSpec.hint}</p>
                  {/if}
                  <div class={`grid grid-cols-1 ${selectedLocCredSpec?.hideSecret ? 'sm:grid-cols-2' : 'sm:grid-cols-3'} gap-3`}>
                    <div class="field">
                      <label for="loc-cred-provider">Provider</label>
                      <select id="loc-cred-provider" class="select" bind:value={locCredProvider}>
                        {#each visibleLocationCredProviders as opt}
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
                        placeholder={selectedLocCredSpec.userPlaceholder || locCallsign || activeCallsign || 'KF0ACN'}
                        autocomplete="off"
                      />
                    </div>
                    {#if !selectedLocCredSpec?.hideSecret}
                      <div class="field">
                        <label for="loc-cred-secret">{selectedLocCredSpec.secretLabel}</label>
                        <div class="flex items-center gap-1.5">
                          <input
                            id="loc-cred-secret"
                            type={showLocCredSecret ? 'text' : 'password'}
                            class="input flex-1"
                            bind:value={locCredSecret}
                            placeholder="Encrypted at rest"
                            autocomplete="off"
                          />
                          <button
                            type="button"
                            class="btn btn-sm shrink-0"
                            aria-pressed={showLocCredSecret}
                            onclick={() => {
                              showLocCredSecret = !showLocCredSecret;
                            }}
                          >
                            {showLocCredSecret ? 'Hide' : 'Show'}
                          </button>
                        </div>
                      </div>
                    {/if}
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

                  {#if selectedLocCredSpec.supportsRealtime !== false}
                    <label class="inline-flex items-center gap-2 text-sm font-medium text-ink cursor-pointer">
                      <input type="checkbox" class="accent-[var(--accent)]" bind:checked={locCredRealtime} />
                      <span>Enable real-time QSO push for this location</span>
                    </label>
                  {/if}

                  <div class="flex justify-end">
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

              <div class="p-4 border border-border rounded-md bg-surface flex flex-col gap-3">
                <div>
                  <h3 class="text-sm font-semibold text-ink">Reapply station location to existing QSOs</h3>
                  <p class="text-xs text-muted mt-0.5">
                    Editing a station location never rewrites historical contacts automatically. Use this action to refresh snapshotted MY_* fields on existing QSOs linked to this location.
                  </p>
                </div>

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
                    <div class="flex flex-col gap-3 w-full">
                      <strong>Confirm bulk snapshot update</strong>
                      <p class="text-sm text-muted">
                        This updates snapshotted station callsign, gridsquare, DXCC, state, county, and
                        POTA/SOTA/IOTA/WWFF fields on every existing QSO linked to
                        <strong class="text-ink">{locName || 'this location'}</strong>.
                      </p>
                      <label class="inline-flex items-center gap-2 text-sm font-medium text-ink cursor-pointer">
                        <input type="checkbox" class="accent-[var(--accent)]" bind:checked={reapplyConfirmed} />
                        <span>I want to update historical QSO snapshots for this station location.</span>
                      </label>
                      <div class="flex flex-wrap gap-2">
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
            {/if}
          </div>
        </div>
      </section>
    </div>
  {:else if activeTab === 'radios'}
    <div
      id="panel-radios"
      role="tabpanel"
      aria-labelledby="tab-radios"
      class="flex flex-col gap-5"
    >
      <!-- Radios List Card -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Radios</h2>
            <p class="card-subtitle">
              Transceivers and rigs snapshotted as MY_RIG on logged QSOs and ADIF exports.
            </p>
          </div>
          <StatusBadge
            variant={visibleRadios.length > 0 ? 'confirmed' : 'unworked'}
            label={`${visibleRadios.length} ${visibleRadios.length === 1 ? 'radio' : 'radios'}`}
          />
        </div>

        <div class="card-body">
          {#if equipmentLoading && !equipmentLoaded}
            <p class="text-sm text-muted">Loading radios...</p>
          {:else if visibleRadios.length === 0}
            <p class="text-sm text-muted">
              No radios added yet. Add a transceiver below to assign station defaults or select it while logging.
            </p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Radio</th>
                    <th>Status</th>
                    {#if clubStationsEnabled}
                      <th>Owner</th>
                    {/if}
                    <th>Manufacturer / Model</th>
                    <th>Serial number</th>
                    <th class="num">Max power</th>
                    <th>Purchase date</th>
                    <th>Supported bands</th>
                    <th class="num">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each visibleRadios as radio (radio.id)}
                    {@const ownerMeta = equipmentOwnerMeta(radio)}
                    {@const isEditing = String(editingRadioId) === String(radio.id)}
                    {@const isEnabled = radio.enabled !== false}
                    {@const modelSummary = [radio.manufacturer, radio.model].filter(Boolean).join(' ')}
                    {@const bands = normalizeBandsArray(radio.bands)}
                    <tr class={isEditing ? 'bg-confirmed-bg/35' : !isEnabled ? 'opacity-75' : ''}>
                      <td>
                        <strong class="text-ink">{radio.name}</strong>
                        {#if radio.notes}
                          <div class="text-xs text-muted mt-0.5">{radio.notes}</div>
                        {/if}
                      </td>
                      <td>
                        <StatusBadge
                          variant={isEnabled ? 'confirmed' : 'unworked'}
                          label={isEnabled ? 'Active' : 'Disabled'}
                        />
                      </td>
                      {#if clubStationsEnabled}
                        <td>
                          <StatusBadge variant={ownerMeta.variant} label={ownerMeta.label} />
                        </td>
                      {/if}
                      <td class="text-muted">{modelSummary || '-'}</td>
                      <td class="mono whitespace-nowrap text-muted">{radio.serial_number || '-'}</td>
                      <td class="num mono whitespace-nowrap">
                        {radio.max_power_watts ? `${radio.max_power_watts} W` : '-'}
                      </td>
                      <td class="mono whitespace-nowrap text-muted">{radio.purchase_date || '-'}</td>
                      <td>
                        {#if bands.length > 0}
                          <div class="flex flex-wrap gap-1 max-w-[260px]">
                            {#each bands as band (band)}
                              <span class="mono text-[11px] px-1.5 py-0.5 rounded border border-border-muted bg-subtle text-ink leading-none">
                                {band}
                              </span>
                            {/each}
                          </div>
                        {:else}
                          <span class="text-muted">-</span>
                        {/if}
                      </td>
                      <td class="num">
                        <div class="flex flex-wrap justify-end gap-1.5">
                          <button
                            type="button"
                            class="btn btn-sm"
                            disabled={togglingRadioId === String(radio.id)}
                            onclick={() => handleToggleRadioEnabled(radio)}
                          >
                            {#if togglingRadioId === String(radio.id)}
                              Updating...
                            {:else if isEnabled}
                              Deactivate
                            {:else}
                              Activate
                            {/if}
                          </button>
                          <button
                            type="button"
                            class="btn btn-sm btn-icon-sm"
                            title={`Edit ${radio.name}`}
                            aria-label={`Edit ${radio.name}`}
                            onclick={() => startEditRadio(radio)}
                          >
                            <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
                          </button>
                          <button
                            type="button"
                            class="btn btn-danger btn-sm btn-icon-sm"
                            disabled={deletingRadioId === String(radio.id)}
                            title={`Delete ${radio.name}`}
                            aria-label={`Delete ${radio.name}`}
                            onclick={() => handleDeleteRadio(radio)}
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
          {/if}
        </div>
      </section>

      <!-- Add / Edit Radio Form Card -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">
              {editingRadioId ? `Edit radio: ${radioName || 'selected'}` : 'Add radio'}
            </h2>
            <p class="card-subtitle">
              Record transceiver specifications, serial number, purchase date, and supported bands.
            </p>
          </div>
        </div>

        <form class="card-body flex flex-col gap-4" onsubmit={handleSaveRadio} novalidate>
          <div class="grid grid-cols-1 {clubStationsEnabled && manageableClubLogbooks.length > 0 ? 'md:grid-cols-2' : ''} gap-4">
            <div class="field">
              <label for="radio-name">Name</label>
              <input
                id="radio-name"
                type="text"
                class="input"
                maxlength="128"
                bind:value={radioName}
                placeholder="Icom IC-7300"
                required
              />
            </div>

            {#if clubStationsEnabled && manageableClubLogbooks.length > 0}
              <div class="field">
                <label for="radio-owner">Owner</label>
                <select
                  id="radio-owner"
                  class="select"
                  bind:value={radioOwner}
                  disabled={Boolean(editingRadioId)}
                >
                  <option value="user">Personal</option>
                  {#each manageableClubLogbooks as lb (lb.id)}
                    <option value={`logbook:${lb.id}`}>
                      {lb.name} ({lb.callsign || lb.station_callsign})
                    </option>
                  {/each}
                </select>
              </div>
            {/if}
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-4">
            <div class="field">
              <label for="radio-manufacturer">Manufacturer</label>
              <input
                id="radio-manufacturer"
                type="text"
                class="input"
                maxlength="64"
                bind:value={radioManufacturer}
                placeholder="Icom"
              />
            </div>
            <div class="field">
              <label for="radio-model">Model</label>
              <input
                id="radio-model"
                type="text"
                class="input"
                maxlength="64"
                bind:value={radioModel}
                placeholder="IC-7300"
              />
            </div>
            <div class="field">
              <label for="radio-serial">Serial number</label>
              <input
                id="radio-serial"
                type="text"
                class="input mono"
                maxlength="128"
                bind:value={radioSerialNumber}
                placeholder="IC7300-02104819"
              />
            </div>
            <div class="field">
              <label for="radio-max-power">Max power (W)</label>
              <input
                id="radio-max-power"
                type="number"
                min="0"
                step="1"
                class="input mono"
                bind:value={radioMaxPower}
                placeholder="100"
              />
            </div>
            <div class="field">
              <label for="radio-purchase-date">Purchase date</label>
              <input
                id="radio-purchase-date"
                type="date"
                class="input mono"
                bind:value={radioPurchaseDate}
              />
            </div>
          </div>

          <div class="field">
            <span class="label">Supported bands</span>
            <BandCheckboxMatrix bind:selected={radioBands} idPrefix="radio-bands" />
          </div>

          <label class="inline-flex items-center gap-2 text-sm font-medium text-ink cursor-pointer">
            <input
              id="radio-enabled"
              type="checkbox"
              class="accent-[var(--accent)]"
              bind:checked={radioEnabled}
            />
            <span>Active / enabled</span>
          </label>

          <div class="field">
            <label for="radio-notes">Notes (optional)</label>
            <textarea
              id="radio-notes"
              rows="2"
              class="textarea"
              bind:value={radioNotes}
              placeholder="Primary HF and 6m base transceiver"
            ></textarea>
          </div>

          <div class="flex justify-end gap-2">
            {#if editingRadioId}
              <button type="button" class="btn" onclick={resetRadioForm}>
                Cancel
              </button>
            {/if}
            <button type="submit" class="btn btn-primary" disabled={savingSection === 'radios'}>
              {#if savingSection === 'radios'}
                Saving...
              {:else if editingRadioId}
                Save radio
              {:else}
                Add radio
              {/if}
            </button>
          </div>
        </form>
      </section>
    </div>
  {:else if activeTab === 'antennas'}
    <div
      id="panel-antennas"
      role="tabpanel"
      aria-labelledby="tab-antennas"
      class="flex flex-col gap-5"
    >
      <!-- Antennas List Card -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">Antennas</h2>
            <p class="card-subtitle">
              Antennas snapshotted as MY_ANTENNA on logged QSOs and ADIF exports.
            </p>
          </div>
          <StatusBadge
            variant={visibleAntennas.length > 0 ? 'confirmed' : 'unworked'}
            label={`${visibleAntennas.length} ${visibleAntennas.length === 1 ? 'antenna' : 'antennas'}`}
          />
        </div>

        <div class="card-body">
          {#if equipmentLoading && !equipmentLoaded}
            <p class="text-sm text-muted">Loading antennas...</p>
          {:else if visibleAntennas.length === 0}
            <p class="text-sm text-muted">
              No antennas added yet. Add an antenna below to assign station defaults or select it while logging.
            </p>
          {:else}
            <div class="table-wrap">
              <table class="data-table">
                <thead>
                  <tr>
                    <th>Antenna</th>
                    <th>Status</th>
                    {#if clubStationsEnabled}
                      <th>Owner</th>
                    {/if}
                    <th>Type</th>
                    <th class="num">Max power</th>
                    <th>Purchase date</th>
                    <th>Supported bands</th>
                    <th class="num">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {#each visibleAntennas as antenna (antenna.id)}
                    {@const ownerMeta = equipmentOwnerMeta(antenna)}
                    {@const isEditing = String(editingAntennaId) === String(antenna.id)}
                    {@const isEnabled = antenna.enabled !== false}
                    {@const bands = normalizeBandsArray(antenna.bands)}
                    <tr class={isEditing ? 'bg-confirmed-bg/35' : !isEnabled ? 'opacity-75' : ''}>
                      <td>
                        <strong class="text-ink">{antenna.name}</strong>
                        {#if antenna.notes}
                          <div class="text-xs text-muted mt-0.5">{antenna.notes}</div>
                        {/if}
                      </td>
                      <td>
                        <StatusBadge
                          variant={isEnabled ? 'confirmed' : 'unworked'}
                          label={isEnabled ? 'Active' : 'Disabled'}
                        />
                      </td>
                      {#if clubStationsEnabled}
                        <td>
                          <StatusBadge variant={ownerMeta.variant} label={ownerMeta.label} />
                        </td>
                      {/if}
                      <td class="text-muted">{antenna.antenna_type || '-'}</td>
                      <td class="num mono whitespace-nowrap">
                        {antenna.max_power_watts ? `${antenna.max_power_watts} W` : '-'}
                      </td>
                      <td class="mono whitespace-nowrap text-muted">{antenna.purchase_date || '-'}</td>
                      <td>
                        {#if bands.length > 0}
                          <div class="flex flex-wrap gap-1 max-w-[260px]">
                            {#each bands as band (band)}
                              <span class="mono text-[11px] px-1.5 py-0.5 rounded border border-border-muted bg-subtle text-ink leading-none">
                                {band}
                              </span>
                            {/each}
                          </div>
                        {:else}
                          <span class="text-muted">-</span>
                        {/if}
                      </td>
                      <td class="num">
                        <div class="flex flex-wrap justify-end gap-1.5">
                          <button
                            type="button"
                            class="btn btn-sm"
                            disabled={togglingAntennaId === String(antenna.id)}
                            onclick={() => handleToggleAntennaEnabled(antenna)}
                          >
                            {#if togglingAntennaId === String(antenna.id)}
                              Updating...
                            {:else if isEnabled}
                              Deactivate
                            {:else}
                              Activate
                            {/if}
                          </button>
                          <button
                            type="button"
                            class="btn btn-sm btn-icon-sm"
                            title={`Edit ${antenna.name}`}
                            aria-label={`Edit ${antenna.name}`}
                            onclick={() => startEditAntenna(antenna)}
                          >
                            <Pencil class="w-3.5 h-3.5" aria-hidden="true" />
                          </button>
                          <button
                            type="button"
                            class="btn btn-danger btn-sm btn-icon-sm"
                            disabled={deletingAntennaId === String(antenna.id)}
                            title={`Delete ${antenna.name}`}
                            aria-label={`Delete ${antenna.name}`}
                            onclick={() => handleDeleteAntenna(antenna)}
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
          {/if}
        </div>
      </section>

      <!-- Add / Edit Antenna Form Card -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">
              {editingAntennaId ? `Edit antenna: ${antennaName || 'selected'}` : 'Add antenna'}
            </h2>
            <p class="card-subtitle">
              Record antenna type, power rating, purchase date, and supported bands.
            </p>
          </div>
        </div>

        <form class="card-body flex flex-col gap-4" onsubmit={handleSaveAntenna} novalidate>
          <div class="grid grid-cols-1 {clubStationsEnabled && manageableClubLogbooks.length > 0 ? 'md:grid-cols-2' : ''} gap-4">
            <div class="field">
              <label for="antenna-name">Name</label>
              <input
                id="antenna-name"
                type="text"
                class="input"
                maxlength="128"
                bind:value={antennaName}
                placeholder="40-10m EFHW @ 10m"
                required
              />
            </div>

            {#if clubStationsEnabled && manageableClubLogbooks.length > 0}
              <div class="field">
                <label for="antenna-owner">Owner</label>
                <select
                  id="antenna-owner"
                  class="select"
                  bind:value={antennaOwner}
                  disabled={Boolean(editingAntennaId)}
                >
                  <option value="user">Personal</option>
                  {#each manageableClubLogbooks as lb (lb.id)}
                    <option value={`logbook:${lb.id}`}>
                      {lb.name} ({lb.callsign || lb.station_callsign})
                    </option>
                  {/each}
                </select>
              </div>
            {/if}
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <div class="field">
              <label for="antenna-type">Antenna type</label>
              <input
                id="antenna-type"
                type="text"
                class="input"
                maxlength="64"
                list="antenna-type-suggestions"
                bind:value={antennaType}
                placeholder="EFHW"
              />
              <datalist id="antenna-type-suggestions">
                {#each ANTENNA_TYPE_SUGGESTIONS as suggestion}
                  <option value={suggestion}></option>
                {/each}
              </datalist>
            </div>
            <div class="field">
              <label for="antenna-max-power">Max power (W)</label>
              <input
                id="antenna-max-power"
                type="number"
                min="0"
                step="1"
                class="input mono"
                bind:value={antennaMaxPower}
                placeholder="250"
              />
            </div>
            <div class="field">
              <label for="antenna-purchase-date">Purchase date</label>
              <input
                id="antenna-purchase-date"
                type="date"
                class="input mono"
                bind:value={antennaPurchaseDate}
              />
            </div>
          </div>

          <div class="field">
            <span class="label">Supported bands</span>
            <BandCheckboxMatrix bind:selected={antennaBands} idPrefix="antenna-bands" />
          </div>

          <label class="inline-flex items-center gap-2 text-sm font-medium text-ink cursor-pointer">
            <input
              id="antenna-enabled"
              type="checkbox"
              class="accent-[var(--accent)]"
              bind:checked={antennaEnabled}
            />
            <span>Active / enabled</span>
          </label>

          <div class="field">
            <label for="antenna-notes">Notes (optional)</label>
            <textarea
              id="antenna-notes"
              rows="2"
              class="textarea"
              bind:value={antennaNotes}
              placeholder="Sloper at 10m feedpoint"
            ></textarea>
          </div>

          <div class="flex justify-end gap-2">
            {#if editingAntennaId}
              <button type="button" class="btn" onclick={resetAntennaForm}>
                Cancel
              </button>
            {/if}
            <button type="submit" class="btn btn-primary" disabled={savingSection === 'antennas'}>
              {#if savingSection === 'antennas'}
                Saving...
              {:else if editingAntennaId}
                Save antenna
              {:else}
                Add antenna
              {/if}
            </button>
          </div>
        </form>
      </section>
    </div>
  {:else if activeTab === 'lotw-certs'}
    <div
      id="panel-lotw-certs"
      role="tabpanel"
      aria-labelledby="tab-lotw-certs"
    >
      <section class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">LoTW Certificates</h2>
              <p class="card-subtitle">
                Certificates attach by callsign and serve every logbook under it. Signing and renewals run in pure Go with no TQSL binary required.
              </p>
            </div>
            <StatusBadge
              variant={lotwCerts.length > 0 ? 'confirmed' : 'unworked'}
              label={`${lotwCerts.length} ${lotwCerts.length === 1 ? 'certificate' : 'certificates'}`}
            />
          </div>

          <div class="card-body flex flex-col gap-5">
            {#if lotwCertsLoading}
              <p class="text-sm text-muted">Loading LoTW certificates...</p>
            {:else if lotwCerts.length === 0}
              <p class="text-sm text-muted">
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
                      <th>QSO end date</th>
                      <th>Certificate expiry</th>
                      <th>Last upload</th>
                      <th>Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each lotwCerts as cert (cert.id)}
                      {@const badge = certBadge(cert)}
                      {@const qsoEndWarn = certQsoEndBadge(cert)}
                      {@const uploadBadge = uploadStatusBadge(cert.last_upload_status)}
                      {@const superseded = isCertSuperseded(cert)}
                      <tr class={superseded ? 'opacity-70 bg-subtle/60' : ''}>
                        <td>
                          <div class="flex flex-wrap items-center gap-1.5">
                            <span class="callsign">{cert.callsign}</span>
                            {#if superseded}
                              <StatusBadge variant="unworked" label="Superseded" />
                            {/if}
                          </div>
                          {#if cert.dxcc}
                            <div class="text-xs text-muted mono">DXCC {cert.dxcc}</div>
                          {/if}
                        </td>
                        <td class="mono">{cert.serial || '-'}</td>
                        <td>
                          <StatusBadge variant={badge.variant} label={badge.label} />
                        </td>
                        <td>
                          <div class="flex flex-col gap-1">
                            <span class="mono whitespace-nowrap text-xs">
                              {formatDateOnly(cert.qso_start_date)} to {cert.qso_end_date ? formatDateOnly(cert.qso_end_date) : formatDateOnly(cert.not_after)}
                            </span>
                            {#if qsoEndWarn && !superseded}
                              <div>
                                <StatusBadge variant={qsoEndWarn.variant} label={qsoEndWarn.label} />
                              </div>
                            {/if}
                          </div>
                        </td>
                        <td>
                          <div class="flex flex-col gap-1">
                            <span class="mono whitespace-nowrap">{formatIsoDate(cert.not_after)}</span>
                            {#if !superseded && (cert.expired || cert.expiring_soon)}
                              <div>
                                <StatusBadge
                                  variant={cert.expired ? 'alert' : 'worked'}
                                  label={cert.expired ? 'NotAfter passed' : `NotAfter in ${cert.days_until_expiry}d`}
                                />
                              </div>
                            {/if}
                          </div>
                        </td>
                        <td>
                          <div class="flex flex-col gap-1">
                            <span class="mono whitespace-nowrap">{formatIsoDate(cert.last_upload_at)}</span>
                            {#if uploadBadge}
                              <div>
                                <StatusBadge variant={uploadBadge.variant} label={uploadBadge.label} />
                              </div>
                            {:else if !cert.last_upload_at}
                              <div>
                                <StatusBadge variant="unworked" label="Never uploaded" />
                              </div>
                            {/if}
                          </div>
                        </td>
                        <td>
                          <div class="flex flex-wrap gap-2">
                            <button
                              type="button"
                              class="btn btn-sm"
                              disabled={cert.expired || superseded || savingSection === 'lotw-renew'}
                              title={superseded ? 'Superseded certificates cannot be renewed' : cert.expired ? 'Expired certificates cannot be renewed' : 'Request certificate renewal'}
                              onclick={() => startRenewalConfirm(cert)}
                            >
                              <RefreshCw class="w-3.5 h-3.5" aria-hidden="true" />
                              <span>Renew (.tq5)</span>
                            </button>
                            <button
                              type="button"
                              class="btn btn-danger btn-sm btn-icon-sm"
                              disabled={deletingCertId === cert.id}
                              title={`Delete certificate for ${cert.callsign}`}
                              aria-label={`Delete certificate for ${cert.callsign}`}
                              onclick={() => handleDeleteLoTWCert(cert)}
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
            {/if}

            {#if renewingCert}
              <form
                class="alert alert-error"
                role="alert"
                onsubmit={handleRequestRenewal}
                novalidate
              >
                <div class="flex flex-col gap-3 w-full">
                  <strong>
                    Confirm certificate renewal for <span class="callsign">{renewingCert.callsign}</span>
                  </strong>
                  <p class="whitespace-pre-line text-sm">
                    {lotwRenewalWarning || 'Requesting a renewal immediately invalidates your current certificate.'}
                  </p>
                  <div class="field max-w-md">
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
                  <label class="inline-flex items-center gap-2 text-sm font-medium text-ink cursor-pointer">
                    <input type="checkbox" class="accent-[var(--accent)]" bind:checked={renewalAcknowledged} />
                    <span>
                      I understand that requesting a renewal immediately invalidates my current certificate.
                    </span>
                  </label>
                  <div class="flex flex-wrap gap-2">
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

            <div class="grid grid-cols-1 lg:grid-cols-3 gap-4 items-start">
              <!-- 1. Upload (.p12) -->
              <form
                class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3"
                onsubmit={handleUploadP12}
                novalidate
              >
                <h3 class="text-sm font-semibold text-ink">Upload (.p12)</h3>
                <p class="field-hint">
                  Import an existing callsign certificate exported from TQSL.
                </p>
                <div class="field">
                  <label for="lotw-p12-file">PKCS#12 certificate file</label>
                  <input
                    id="lotw-p12-file"
                    type="file"
                    class="input py-1.5 px-2"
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
                    placeholder="Leave blank if unencrypted"
                    autocomplete="off"
                  />
                </div>
                <div class="flex flex-wrap gap-2 pt-1">
                  <button
                    type="submit"
                    class="btn btn-primary"
                    disabled={!p12File || savingSection === 'lotw-p12'}
                  >
                    {savingSection === 'lotw-p12' ? 'Uploading...' : 'Upload .p12 certificate'}
                  </button>
                </div>
              </form>

              <!-- 2. Pair (.tq6) — enabled only when a pending CSR with stored private key exists -->
              <form
                class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3 {pendingCertRequests.length === 0 ? 'opacity-65' : ''}"
                onsubmit={handleUploadTq6}
                novalidate
              >
                <div class="flex items-center justify-between gap-2">
                  <h3 class="text-sm font-semibold text-ink">Pair (.tq6)</h3>
                  <StatusBadge
                    variant={pendingCertRequests.length > 0 ? 'queued' : 'unworked'}
                    label={pendingCertRequests.length > 0 ? `${pendingCertRequests.length} pending CSR` : 'No pending CSR'}
                  />
                </div>
                <p class="field-hint">
                  {#if pendingCertRequests.length > 0}
                    Awaiting signed response for: {pendingCertRequests.map((p) => p.callsign).join(', ')}. Upload the .tq6 file emailed by ARRL to pair it with your stored private key.
                  {:else}
                    Available once you create a new certificate request or start a renewal with a stored private key.
                  {/if}
                </p>
                <div class="field">
                  <label for="lotw-tq6-file">Signed certificate file (.tq6)</label>
                  <input
                    id="lotw-tq6-file"
                    type="file"
                    class="input py-1.5 px-2"
                    accept=".tq6"
                    disabled={pendingCertRequests.length === 0}
                    bind:this={tq6InputEl}
                    onchange={(e) => {
                      tq6File = e.currentTarget.files?.[0] || null;
                    }}
                  />
                </div>
                <div class="flex flex-wrap gap-2 pt-1">
                  <button
                    type="submit"
                    class="btn btn-primary"
                    disabled={pendingCertRequests.length === 0 || !tq6File || savingSection === 'lotw-tq6'}
                  >
                    {savingSection === 'lotw-tq6' ? 'Pairing...' : 'Pair signed response'}
                  </button>
                </div>
              </form>

              <!-- 3. Create (new .tq5 CSR submitted to ARRL LoTW) -->
              <form
                class="p-4 border border-border-muted rounded-md bg-subtle flex flex-col gap-3"
                onsubmit={handleCreateCertRequest}
                novalidate
              >
                <h3 class="text-sm font-semibold text-ink">Create (.tq5 request)</h3>
                <p class="field-hint">
                  Generate a new RSA key pair and submit a certificate request directly to ARRL LoTW.
                </p>
                <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <div class="field">
                    <label for="lotw-req-call">Callsign</label>
                    <input id="lotw-req-call" type="text" class="input mono uppercase" bind:value={newReqCallsign} placeholder={activeCallsign || 'KF0ACN'} required />
                  </div>
                  <div class="field">
                    <label for="lotw-req-dxcc">DXCC entity</label>
                    <DxccSelect id="lotw-req-dxcc" bind:value={newReqDXCC} allowEmpty={false} required />
                  </div>
                </div>
                <div class="field">
                  <label for="lotw-req-name">Full name</label>
                  <input id="lotw-req-name" type="text" class="input" bind:value={newReqName} placeholder="Jane Operator" required />
                </div>
                <div class="field">
                  <label for="lotw-req-email">Email</label>
                  <input id="lotw-req-email" type="email" class="input" bind:value={newReqEmail} placeholder={email || 'you@example.org'} required />
                </div>
                <div class="field">
                  <label for="lotw-req-addr">Street address</label>
                  <input id="lotw-req-addr" type="text" class="input" bind:value={newReqAddress1} placeholder="123 Main St" />
                </div>
                <div class="grid grid-cols-3 gap-2">
                  <div class="field">
                    <label for="lotw-req-city">City</label>
                    <input id="lotw-req-city" type="text" class="input" bind:value={newReqCity} />
                  </div>
                  <div class="field">
                    <label for="lotw-req-state">State</label>
                    <input id="lotw-req-state" type="text" class="input" bind:value={newReqState} />
                  </div>
                  <div class="field">
                    <label for="lotw-req-postal">Postal</label>
                    <input id="lotw-req-postal" type="text" class="input mono" bind:value={newReqPostal} />
                  </div>
                </div>
                <div class="grid grid-cols-2 gap-2">
                  <div class="field">
                    <label for="lotw-req-country">Country</label>
                    <input id="lotw-req-country" type="text" class="input" bind:value={newReqCountry} />
                  </div>
                  <div class="field">
                    <label for="lotw-req-start">QSO start date</label>
                    <input id="lotw-req-start" type="date" class="input mono" bind:value={newReqQsoStart} />
                  </div>
                </div>
                <div class="flex flex-wrap gap-2 pt-1">
                  <button
                    type="submit"
                    class="btn btn-primary"
                    disabled={savingSection === 'lotw-create'}
                  >
                    {savingSection === 'lotw-create' ? 'Submitting...' : 'Create & submit request'}
                  </button>
                </div>
              </form>
            </div>
          </div>
          </section>
        </div>
  {/if}

  {#if editingProviderAccount}
    {@const editProv = String(editingProviderAccount.provider || '').toLowerCase()}
    <div
      class="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="edit-provider-account-title"
    >
      <div class="card w-full max-w-md shadow-xl">
        <div class="card-header">
          <h2 id="edit-provider-account-title" class="card-title">
            Edit {providerLabel(editingProviderAccount.provider)} account
          </h2>
        </div>
        <form class="p-4 flex flex-col gap-3" onsubmit={handleSaveProviderAccountEdit} novalidate>
          {#if editingProviderAccount.disabled}
            <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink" role="alert">
              <p class="font-semibold">Account disabled after authentication failure</p>
              {#if editingProviderAccount.disabled_reason}
                <p class="mt-1 break-words">{editingProviderAccount.disabled_reason}</p>
              {/if}
              {#if editingProviderAccount.blocked_until}
                <p class="mt-1 mono text-muted">{formatBlockedUntil(editingProviderAccount.blocked_until)}</p>
              {/if}
              <p class="mt-1 text-muted">Saving changes will clear the disabled flag and re-enable this account.</p>
            </div>
          {/if}
          {#if editProviderError}
            <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-alert" role="alert">
              {editProviderError}
            </div>
          {/if}
          <div class="field">
            <label for="edit-provider-label">Label</label>
            <input
              id="edit-provider-label"
              type="text"
              class="input"
              bind:value={editProviderLabel}
              placeholder={providerLabel(editingProviderAccount.provider)}
            />
          </div>
          <div class="field">
            <label for="edit-provider-username">
              {editProv === 'clublog'
                ? 'Operator callsign'
                : editProv === 'hamqth'
                  ? 'Username (optional for API key)'
                  : 'Username / Callsign'}
            </label>
            <input
              id="edit-provider-username"
              type="text"
              class="input mono"
              bind:value={editProviderUsername}
              placeholder={editProv === 'clublog'
                ? 'W1AW'
                : editProv === 'hamqth'
                  ? 'Leave blank for hqk_... API key'
                  : ''}
              autocomplete="username"
            />
          </div>
          <div class="field">
            <label for="edit-provider-secret">
              {editProv === 'clublog'
                ? 'ClubLog API token'
                : editProv === 'hamqth'
                  ? 'API key (hqk_...) or password'
                  : 'Password / API key'}
            </label>
            <input
              id="edit-provider-secret"
              type="password"
              class="input"
              bind:value={editProviderSecret}
              placeholder={editProv === 'clublog'
                ? 'Leave empty to keep current API token'
                : editProv === 'hamqth'
                  ? 'Leave empty to keep current API key or password'
                  : 'Leave empty to keep current password'}
              autocomplete="new-password"
            />
          </div>
          <div class="flex justify-end gap-2 pt-2">
            <button
              type="button"
              class="btn"
              disabled={editProviderSaving}
              onclick={closeEditProviderAccount}
            >
              Cancel
            </button>
            <button
              type="submit"
              class="btn btn-primary"
              disabled={editProviderSaving}
            >
              {editProviderSaving ? 'Saving...' : editingProviderAccount.disabled ? 'Save & re-enable' : 'Save changes'}
            </button>
          </div>
        </form>
      </div>
    </div>
  {/if}

  {#if hamqthReplaceModalOpen && selectedMembersLogbook}
    <div
      class="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="hamqth-replace-modal-title"
    >
      <div class="card w-full max-w-md shadow-xl">
        <div class="card-header">
          <div class="flex items-center gap-2">
            <AlertTriangle class="w-4 h-4 text-alert shrink-0" aria-hidden="true" />
            <h2 id="hamqth-replace-modal-title" class="card-title">
              Replace remote HamQTH logbook
            </h2>
          </div>
        </div>
        <div class="p-4 flex flex-col gap-3">
          <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink" role="alert">
            <p class="font-semibold">Destructive remote overwrite</p>
            <p class="mt-1">
              HamQTH's <span class="mono">/api/v2/log/uploads</span> endpoint replaces your entire remote HamQTH logbook with the contacts in
              <strong>{selectedMembersLogbook.name}</strong> ({selectedMembersLogbook.callsign || selectedMembersLogbook.station_callsign}).
              Any remote QSOs on HamQTH that are not present in this Signal Book logbook will be permanently deleted.
            </p>
          </div>
          {#if hamqthReplaceError}
            <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-alert" role="alert">
              {hamqthReplaceError}
            </div>
          {/if}
          <div class="flex justify-end gap-2 pt-2 border-t border-border-muted">
            <button
              type="button"
              class="btn"
              disabled={hamqthReplacing}
              onclick={closeHamqthReplaceModal}
            >
              Cancel
            </button>
            <button
              type="button"
              class="btn btn-danger"
              disabled={hamqthReplacing}
              onclick={handleConfirmHamqthFullReplace}
            >
              {hamqthReplacing ? 'Queuing...' : 'Replace remote log'}
            </button>
          </div>
        </div>
      </div>
    </div>
  {/if}

  {#if logbookDangerMode && logbookDangerTarget}
    <div
      class="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="logbook-danger-modal-title"
    >
      <div class="card w-full max-w-md shadow-xl">
        <div class="card-header">
          <h2 id="logbook-danger-modal-title" class="card-title">
            {logbookDangerMode === 'clear' ? 'Clear all QSOs' : 'Delete logbook'}
          </h2>
        </div>
        <form class="p-4 flex flex-col gap-3" onsubmit={handleConfirmLogbookDangerAction} novalidate>
          <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-ink" role="alert">
            {#if logbookDangerMode === 'clear'}
              <p class="font-semibold">This action cannot be undone</p>
              <p class="mt-1">
                All <strong>{formatNumber(logbookDangerTarget.qso_count ?? 0, displayPrefs)}</strong> QSOs and QSL card images in
                <strong>{logbookDangerTarget.name}</strong> ({logbookDangerTarget.callsign || logbookDangerTarget.station_callsign})
                will be permanently deleted, and sync watermarks will be reset.
              </p>
            {:else}
              <p class="font-semibold">This action cannot be undone</p>
              <p class="mt-1">
                Logbook <strong>{logbookDangerTarget.name}</strong> ({logbookDangerTarget.callsign || logbookDangerTarget.station_callsign}),
                all <strong>{formatNumber(logbookDangerTarget.qso_count ?? 0, displayPrefs)}</strong> QSOs, QSL card images,
                provider links, and sync schedules will be permanently deleted. Shared personal station locations will not be removed.
              </p>
            {/if}
          </div>
          {#if logbookDangerError}
            <div class="p-3 border border-alert/40 bg-alert/10 rounded-md text-xs text-alert" role="alert">
              {logbookDangerError}
            </div>
          {/if}
          <div class="field">
            <label for="logbook-danger-confirm">
              Type <strong class="mono">{logbookDangerTarget.name}</strong> to confirm
            </label>
            <input
              id="logbook-danger-confirm"
              type="text"
              class="input"
              bind:value={logbookDangerConfirmText}
              placeholder={logbookDangerTarget.name}
              autocomplete="off"
            />
          </div>
          <div class="flex justify-end gap-2 pt-2 border-t border-border-muted">
            <button
              type="button"
              class="btn"
              disabled={logbookDangerBusy}
              onclick={closeLogbookDangerModal}
            >
              Cancel
            </button>
            <button
              type="submit"
              class="btn btn-danger"
              disabled={logbookDangerBusy || logbookDangerConfirmText.trim() !== String(logbookDangerTarget.name || '').trim()}
            >
              {#if logbookDangerBusy}
                {logbookDangerMode === 'clear' ? 'Clearing...' : 'Deleting...'}
              {:else}
                {logbookDangerMode === 'clear' ? 'Clear all QSOs' : 'Delete logbook'}
              {/if}
            </button>
          </div>
        </form>
      </div>
    </div>
  {/if}
</div>
