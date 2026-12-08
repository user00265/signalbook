<script>
  import { ChevronDown, Menu, Moon, Plus, Radio, Search, Sun, User, X } from '@lucide/svelte';
  import { api, ApiError, subscribeProxyWarning, subscribeUnauthorized } from './lib/api.js';
  import { resolveDisplayPrefs } from './lib/format.js';
  import ProxyWarningBanner from './lib/components/ProxyWarningBanner.svelte';
  import StateBox from './lib/components/StateBox.svelte';
  import TabBar from './lib/components/TabBar.svelte';
  import Admin from './pages/Admin.svelte';
  import Awards from './pages/Awards.svelte';
  import Contests from './pages/Contests.svelte';
  import DXpeditions from './pages/DXpeditions.svelte';
  import Dashboard from './pages/Dashboard.svelte';
  import ImportExport from './pages/ImportExport.svelte';
  import LogQSO from './pages/LogQSO.svelte';
  import Logbook from './pages/Logbook.svelte';
  import Maps from './pages/Maps.svelte';
  import OQRS from './pages/OQRS.svelte';
  import PublicOQRS from './pages/PublicOQRS.svelte';
  import Satellites from './pages/Satellites.svelte';
  import Settings from './pages/Settings.svelte';
  import Statistics from './pages/Statistics.svelte';
  import ZoneChecker from './pages/ZoneChecker.svelte';

  const ALL_ROUTES = [
    { id: 'dashboard', path: '/', label: 'Dashboard', description: 'Recent contacts, band summary, and live solar conditions.' },
    { id: 'log-qso', path: '/log-qso', label: 'Log QSO', description: 'Record a new contact with mode-aware signal reports.' },
    { id: 'logbook', path: '/logbook', label: 'Logbook', description: 'Search, filter, edit, and manage QSL status for logged contacts.' },
    { id: 'oqrs-manage', path: '/logbook/oqrs', label: 'OQRS', description: 'Review incoming paper and electronic QSL requests for the active logbook.' },
    { id: 'maps', path: '/maps', label: 'Maps', description: 'Great-circle QSO paths and worked or confirmed Maidenhead grids.' },
    { id: 'statistics', path: '/statistics', label: 'Statistics', description: 'Contact totals by band, mode, year, and DXCC entity.' },
    { id: 'awards', path: '/awards', label: 'Awards', description: 'Progress toward DXCC, WAS, VUCC, IOTA, SOTA, POTA, and other awards.' },
    { id: 'satellites', path: '/satellites', label: 'Satellites', description: 'Pass predictions, TLE freshness, and AMSAT transponder reports.' },
    { id: 'dxpeditions', path: '/dxpeditions', label: 'DXpeditions', description: 'Ongoing and upcoming DXpeditions from NG3K.' },
    { id: 'contests', path: '/contests', label: 'Contests', description: 'Ongoing and upcoming contests from WA7BNM Contest Calendar.' },
    { id: 'zone-checker', path: '/zone-checker', label: 'Zone Checker', description: 'Verify QSO CQ and ITU zones against synced Maidenhead gridsquare boundaries.' },
    { id: 'import-export', path: '/import-export', label: 'Import & export', description: 'ADIF and SimpleFLE imports, exports, and QSL card batches.' },
    { id: 'settings', path: '/settings', label: 'Settings', description: 'Callsigns, preferences, station locations, logbook members, and sync providers.' },
    { id: 'admin', path: '/admin', label: 'Application settings', description: 'Instance-wide configuration, email, map tiles, users, modes, contests, and scheduled tasks.' },
    { id: 'system-tasks', path: '/system-tasks', label: 'System tasks', description: 'Live frontend and worker instances, schedules, and background jobs.' }
  ];

  const CORE_AWARD_SHORTCUTS = [
    { code: 'DXCC', label: 'DXCC' },
    { code: 'WAS', label: 'WAS' },
    { code: 'VUCC', label: 'VUCC' },
    { code: 'POTA', label: 'POTA' },
    { code: 'SOTA', label: 'SOTA' },
    { code: 'IOTA', label: 'IOTA' }
  ];

  const OPERATOR_MENU_GROUPS = [
    [
      { tab: 'profile', label: 'Profile & Callsigns' },
      { tab: 'preferences', label: 'Preferences' }
    ],
    [
      { tab: 'locations', label: 'Station Locations' },
      { tab: 'radios', label: 'Radios' },
      { tab: 'antennas', label: 'Antennas' }
    ],
    [
      { tab: 'logbooks', label: 'Logbooks & Sync' },
      { tab: 'accounts', label: 'Third-party Accounts' },
      { tab: 'lotw-certs', label: 'LoTW Certificates' },
      { tab: 'api-keys', label: 'API Keys' }
    ]
  ];

  const THEME_STORAGE_KEY = 'signalbook-theme';
  const ACTIVE_LOGBOOK_STORAGE_KEY = 'signalbook-active-logbook';
  const ACTIVE_LOCATION_STORAGE_KEY = 'signalbook-active-location';
  const ACTIVE_RADIO_STORAGE_KEY = 'signalbook-active-radio';
  const ALL_STATIONS_SENTINEL = '__all__';

  function readStorage(key) {
    if (typeof window === 'undefined') return '';
    try {
      return window.localStorage.getItem(key) || '';
    } catch {
      return '';
    }
  }

  function writeStorage(key, val) {
    if (typeof window === 'undefined') return;
    try {
      if (val) {
        window.localStorage.setItem(key, String(val));
      } else {
        window.localStorage.removeItem(key);
      }
    } catch {
      // ignore storage errors
    }
  }

  function routeFromPath(pathname) {
    const clean = pathname === '/' ? '/' : pathname.replace(/\/+$/, '');
    const match = ALL_ROUTES.find((item) => item.path === clean);
    return match ? match.id : 'dashboard';
  }

  function parsePublicOQRSPath(pathname) {
    if (!pathname) return null;
    const trimmed = pathname.replace(/\/+$/, '');
    if (trimmed.toLowerCase() === '/oqrs') {
      return { station: '' };
    }
    const match = /^\/oqrs\/(.+)$/i.exec(trimmed);
    if (match) {
      let decoded = match[1];
      try {
        decoded = decodeURIComponent(match[1]);
      } catch {
        // Keep raw segment if percent-encoding is malformed.
      }
      return { station: decoded.trim().toUpperCase() };
    }
    return null;
  }

  function initialTheme() {
    if (typeof window === 'undefined') return 'light';
    const saved = window.localStorage.getItem(THEME_STORAGE_KEY);
    if (saved === 'light' || saved === 'dark') return saved;
    if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
      return 'dark';
    }
    return 'light';
  }

  function formatUtcNow(date) {
    const iso = date.toISOString();
    return {
      date: iso.slice(0, 10),
      time: `${iso.slice(11, 19)} UTC`
    };
  }

  let theme = $state(initialTheme());
  let publicOQRS = $state(typeof window !== 'undefined' ? parsePublicOQRSPath(window.location.pathname) : null);
  let currentRoute = $state(typeof window !== 'undefined' ? routeFromPath(window.location.pathname) : 'dashboard');
  let openMenu = $state(''); // '' | 'qsl-sync' | 'analytics' | 'on-air' | 'station' | 'operator'
  let mobileNavOpen = $state(false);
  let utcNow = $state(formatUtcNow(new Date()));
  let headerEl = $state(null);

  // Navigation handoff state for sub-views and quick search
  let navNonce = $state(0);
  let quickSearchInput = $state('');
  let logbookInitialSearch = $state('');
  let logbookInitialQslFilter = $state('all');
  let mapInitialMode = $state('qso');
  let awardsInitialProgram = $state('DXCC');
  let importInitialTab = $state('adif');
  let settingsInitialTab = $state('profile');

  let proxyWarning = $state({ detected: false, docsUrl: '/documentation/reverse-proxy.md' });
  let appVersion = $state('');

  let authStatus = $state('checking'); // 'checking' | 'unauthenticated' | 'authenticated'
  let needsSetup = $state(false);
  let openRegistration = $state(false);
  let localAuthEnabled = $state(true);
  let defaultPalette = $state('primer');
  let oidcEnabled = $state(false);
  let oidcDisplayName = $state('Single sign-on');
  let currentUser = $state(null);
  let bootstrap = $state(null);
  let logbooks = $state([]);
  let stationLocations = $state([]);
  let stationCallsigns = $state([]);
  let activeLogbookId = $state(readStorage(ACTIVE_LOGBOOK_STORAGE_KEY));
  let activeLocationId = $state(readStorage(ACTIVE_LOCATION_STORAGE_KEY));
  let activeRadioId = $state(readStorage(ACTIVE_RADIO_STORAGE_KEY));
  let activeRadios = $state([]);
  let isDemoMode = $state(false);
  let oqrsOpenCount = $state(0);
  let awardsPersonalScope = $state(false);
  let adminInitialTab = $state('general');

  // Login, Registration, Forgot Password, and Invite/Reset Token form state
  let authTab = $state('login'); // 'login' | 'register' | 'forgot' | 'token'
  let setupShowLocalForm = $state(false);
  let authSubmitting = $state(false);
  let authError = $state('');
  let authNotice = $state('');
  let forgotIdentifier = $state('');
  let tokenPurpose = $state(''); // 'reset' | 'invite'
  let tokenValue = $state('');
  let tokenPassword = $state('');
  let tokenConfirmPassword = $state('');

  let loginUsername = $state('');
  let loginPassword = $state('');

  let regUsername = $state('');
  let regCallsign = $state('');
  let regEmail = $state('');
  let regPassword = $state('');
  let regConfirmPassword = $state('');

  let setupUsername = $state('');
  let setupEmail = $state('');
  let setupPassword = $state('');
  let setupConfirmPassword = $state('');

  // New-user setup state (fresh admins and OIDC users provisioned without a callsign)
  let onboardingOperatorName = $state('');
  let onboardingNickname = $state('');
  let onboardingCallsign = $state('');
  let onboardingLogbookName = $state('General');
  let onboardingGrid = $state('');
  let onboardingSubmitting = $state(false);
  let onboardingError = $state('');
  let onboardingFirstInputEl = $state(null);

  let needsCallsignOnboarding = $derived(
    authStatus === 'authenticated' && !isDemoMode && !currentUser?.active_callsign
  );

  $effect(() => {
    if (needsCallsignOnboarding && onboardingFirstInputEl) {
      onboardingFirstInputEl.focus();
    }
  });

  let authTabs = $derived.by(() => {
    if (openRegistration) {
      return [
        { id: 'login', label: 'Sign in' },
        { id: 'register', label: 'Create an account' }
      ];
    }
    return [];
  });

  let activeLogbook = $derived(
    logbooks.find((lb) => String(lb.id) === String(activeLogbookId)) || logbooks[0] || null
  );

  let activeStationLocations = $derived.by(() => {
    if (activeLogbook && Array.isArray(activeLogbook.locations) && activeLogbook.locations.length > 0) {
      return activeLogbook.locations;
    }
    if (activeLogbook?.id) {
      const scoped = stationLocations.filter(
        (loc) => String(loc.logbook_id) === String(activeLogbook.id)
      );
      if (scoped.length > 0) return scoped;
    }
    return stationLocations;
  });

  let activeLocation = $derived.by(() => {
    if (activeLocationId === ALL_STATIONS_SENTINEL) return null;
    if (activeStationLocations.length === 0) return null;
    if (activeLocationId) {
      const match = activeStationLocations.find(
        (loc) => String(loc.id) === String(activeLocationId)
      );
      if (match) return match;
    }
    if (activeLogbook?.default_location_id) {
      const def = activeStationLocations.find(
        (loc) => String(loc.id) === String(activeLogbook.default_location_id)
      );
      if (def) return def;
    }
    return activeStationLocations.find((loc) => loc.is_default) || activeStationLocations[0] || null;
  });

  let activeRadio = $derived.by(() => {
    if (!activeRadioId || activeRadios.length === 0) return null;
    return activeRadios.find((r) => String(r.id) === String(activeRadioId)) || null;
  });

  $effect(() => {
    if (authStatus !== 'authenticated' || !activeLogbook?.id) {
      activeRadios = [];
      return;
    }
    let cancelled = false;
    api
      .get('/radios', { query: { active_only: '1', logbook_id: activeLogbook.id } })
      .then((res) => {
        if (!cancelled) {
          activeRadios = Array.isArray(res?.items) ? res.items : [];
        }
      })
      .catch(() => {
        if (!cancelled) activeRadios = [];
      });
    return () => {
      cancelled = true;
    };
  });

  let operatorCallsign = $derived(
    currentUser?.active_callsign ||
      currentUser?.callsign ||
      bootstrap?.user?.active_callsign ||
      bootstrap?.operator?.callsign ||
      currentUser?.username ||
      'Operator'
  );

  let operatorDisplayName = $derived(
    currentUser?.nickname ||
      currentUser?.operator_name ||
      currentUser?.active_callsign ||
      currentUser?.username ||
      'Operator'
  );

  let stationContextCallsign = $derived(
    activeLocation?.station_callsign || activeLogbook?.callsign || operatorCallsign
  );

  let stationContextLocation = $derived(
    activeLocation
      ? activeLocation.name
      : activeLocationId === ALL_STATIONS_SENTINEL
        ? 'All stations'
        : activeLogbook?.name || ''
  );

  let mapTileUrl = $derived(bootstrap?.map_tile_url || '');
  let mapAttribution = $derived(bootstrap?.map_attribution || '');
  let mapSubdomains = $derived(bootstrap?.map_subdomains || '');
  let enabledModes = $derived(Array.isArray(bootstrap?.enabled_modes) ? bootstrap.enabled_modes : []);
  let enableDcl = $derived(bootstrap?.app_defaults?.enable_dcl !== false);
  let enableOQRS = $derived(bootstrap?.app_defaults?.enable_oqrs !== false);
  let displayPrefs = $derived(
    resolveDisplayPrefs(currentUser || bootstrap?.user, bootstrap?.preferences, bootstrap?.app_defaults)
  );
  let activePalette = $derived(
    bootstrap?.preferences?.palette || bootstrap?.app_defaults?.default_palette || defaultPalette || 'primer'
  );

  let canManageOQRS = $derived(
    Boolean(
      enableOQRS &&
        activeLogbook &&
        (isDemoMode || activeLogbook.role === 'officer' || activeLogbook.role === 'editor')
    )
  );

  function isNavGroupActive(groupId) {
    if (groupId === 'log-qso') return currentRoute === 'log-qso';
    if (groupId === 'logbook') {
      return currentRoute === 'logbook' && logbookInitialQslFilter !== 'confirmed';
    }
    if (groupId === 'qsl-sync') {
      return (
        (currentRoute === 'logbook' && logbookInitialQslFilter === 'confirmed') ||
        currentRoute === 'oqrs-manage' ||
        currentRoute === 'import-export' ||
        currentRoute === 'zone-checker'
      );
    }
    if (groupId === 'analytics') {
      return currentRoute === 'statistics' || currentRoute === 'maps' || currentRoute === 'awards';
    }
    if (groupId === 'on-air') {
      return (
        currentRoute === 'satellites' ||
        currentRoute === 'dxpeditions' ||
        currentRoute === 'contests'
      );
    }
    if (groupId === 'admin') return currentRoute === 'admin' || currentRoute === 'system-tasks';
    if (groupId === 'operator') return currentRoute === 'settings';
    return false;
  }

  $effect(() => {
    if (typeof document === 'undefined') return;
    if (publicOQRS) {
      document.title = 'OQRS — Signal Book';
      return;
    }
    const route = ALL_ROUTES.find((item) => item.id === currentRoute);
    document.title =
      route && route.id !== 'dashboard' ? `${route.label} — Signal Book` : 'Signal Book';
  });

  $effect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.dataset.palette = activePalette;
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      // Ignore storage errors in restricted browsing contexts.
    }
  });

  $effect(() => {
    const unsubscribe = subscribeProxyWarning((next) => {
      proxyWarning = next;
    });
    return unsubscribe;
  });

  $effect(() => {
    const unsubscribe = subscribeUnauthorized((message) => {
      if (authStatus !== 'authenticated') return;
      authStatus = 'unauthenticated';
      authTab = 'login';
      currentUser = null;
      bootstrap = null;
      logbooks = [];
      stationLocations = [];
      stationCallsigns = [];
      activeLogbookId = '';
      openMenu = '';
      mobileNavOpen = false;
      authError = '';
      authNotice = message || 'Your session has expired. Sign in again to continue.';
    });
    return unsubscribe;
  });

  $effect(() => {
    const timer = window.setInterval(() => {
      utcNow = formatUtcNow(new Date());
    }, 1000);
    return () => window.clearInterval(timer);
  });

  $effect(() => {
    function handlePopState() {
      const nextPublic = parsePublicOQRSPath(window.location.pathname);
      publicOQRS = nextPublic;
      if (!nextPublic) {
        currentRoute = routeFromPath(window.location.pathname);
      }
      openMenu = '';
      mobileNavOpen = false;
    }
    window.addEventListener('popstate', handlePopState);
    return () => window.removeEventListener('popstate', handlePopState);
  });

  $effect(() => {
    function handleKeydown(event) {
      if (event.key === 'Escape') {
        if (openMenu) openMenu = '';
        if (mobileNavOpen) mobileNavOpen = false;
      }
    }
    function handlePointerDown(event) {
      if (!openMenu) return;
      if (headerEl && !headerEl.contains(event.target)) {
        openMenu = '';
      }
    }
    window.addEventListener('keydown', handleKeydown);
    window.addEventListener('pointerdown', handlePointerDown);
    return () => {
      window.removeEventListener('keydown', handleKeydown);
      window.removeEventListener('pointerdown', handlePointerDown);
    };
  });

  let sessionBooted = false;
  $effect(() => {
    if (!sessionBooted) {
      sessionBooted = true;
      bootstrapSession();
    }
  });

  $effect(() => {
    if (authStatus !== 'authenticated' || !canManageOQRS || !activeLogbook?.id) {
      oqrsOpenCount = 0;
      return;
    }
    const lbId = String(activeLogbook.id);
    let cancelled = false;
    api
      .get(`/logbooks/${encodeURIComponent(lbId)}/oqrs/requests`, { query: { limit: 1 } })
      .then((res) => {
        if (cancelled) return;
        oqrsOpenCount = (Number(res?.counts?.open) || 0) + (Number(res?.counts?.nil) || 0);
      })
      .catch(() => {
        if (!cancelled) oqrsOpenCount = 0;
      });
    return () => {
      cancelled = true;
    };
  });

  function handlePublicOQRSSignIn() {
    if (typeof window !== 'undefined' && window.location.pathname !== '/') {
      window.history.pushState({}, '', '/');
    }
    currentRoute = 'dashboard';
    publicOQRS = null;
  }

  function normalizeLogbookEntry(entry) {
    if (!entry || typeof entry !== 'object') return null;
    if (entry.logbook && typeof entry.logbook === 'object') {
      const lb = entry.logbook;
      const locs = Array.isArray(entry.locations) ? entry.locations : [];
      const defaultLoc = locs.find((l) => l.is_default) || locs[0] || null;
      return {
        ...lb,
        station_callsign: lb.callsign || lb.station_callsign || '',
        callsign: lb.callsign || lb.station_callsign || '',
        kind: lb.is_club ? 'club' : 'personal',
        role: entry.role || 'viewer',
        locations: locs,
        qso_count: Number(entry.qso_count ?? lb.qso_count ?? 0),
        default_location_id: defaultLoc ? defaultLoc.id : ''
      };
    }
    const callsign = entry.callsign || entry.station_callsign || '';
    const locs = Array.isArray(entry.locations) ? entry.locations : [];
    const defaultLoc = locs.find((l) => l.is_default) || locs[0] || null;
    return {
      ...entry,
      callsign,
      station_callsign: callsign,
      is_club: Boolean(entry.is_club ?? entry.kind === 'club'),
      kind: entry.kind || (entry.is_club ? 'club' : 'personal'),
      locations: locs,
      qso_count: Number(entry.qso_count ?? 0),
      default_location_id: entry.default_location_id || (defaultLoc ? defaultLoc.id : '')
    };
  }

  function dedupeLocationsById(rawLocations) {
    const byId = new Map();
    for (const loc of rawLocations || []) {
      if (!loc || !loc.id) continue;
      const key = String(loc.id);
      if (!byId.has(key)) {
        byId.set(key, loc);
      }
    }
    return Array.from(byId.values());
  }

  function deriveStationCallsigns(rawFromApi, callsigns, normalizedLogbooks, allLocations) {
    const seen = new Set();
    const add = (val) => {
      const c = String(val || '').trim().toUpperCase();
      if (c) seen.add(c);
    };
    for (const c of Array.isArray(rawFromApi) ? rawFromApi : []) add(c);
    for (const uc of Array.isArray(callsigns) ? callsigns : []) add(uc?.callsign);
    for (const lb of Array.isArray(normalizedLogbooks) ? normalizedLogbooks : []) {
      add(lb?.callsign);
      add(lb?.station_callsign);
    }
    for (const loc of Array.isArray(allLocations) ? allLocations : []) {
      add(loc?.station_callsign);
    }
    return Array.from(seen).sort();
  }

  function applyMe(data) {
    if (!data || typeof data !== 'object') return;
    isDemoMode = false;
    const rawLogbooks = Array.isArray(data.logbooks) ? data.logbooks : [];
    const normalizedLogbooks = rawLogbooks.map(normalizeLogbookEntry).filter(Boolean);
    const allLocations = dedupeLocationsById(normalizedLogbooks.flatMap((lb) => lb.locations || []));
    const user = data.user || null;
    const callsigns = Array.isArray(data.callsigns) ? data.callsigns : [];
    const allStationCallsigns = deriveStationCallsigns(
      data.station_callsigns,
      callsigns,
      normalizedLogbooks,
      allLocations
    );

    bootstrap = {
      user,
      callsigns,
      station_callsigns: allStationCallsigns,
      logbooks: normalizedLogbooks,
      locations: allLocations,
      station_locations: allLocations,
      preferences: data.preferences && typeof data.preferences === 'object' ? data.preferences : {},
      app_defaults: data.app_defaults && typeof data.app_defaults === 'object' ? data.app_defaults : {},
      enabled_modes: Array.isArray(data.enabled_modes) ? data.enabled_modes : [],
      contests: Array.isArray(data.contests) ? data.contests : [],
      map_tile_url: typeof data.map_tile_url === 'string' ? data.map_tile_url : '',
      map_attribution: typeof data.map_attribution === 'string' ? data.map_attribution : '',
      map_subdomains: typeof data.map_subdomains === 'string' ? data.map_subdomains : '',
      untrusted_proxy_warning: Boolean(data.untrusted_proxy_warning),
      docs_url: data.docs_url || proxyWarning.docsUrl
    };
    currentUser = user;
    logbooks = normalizedLogbooks;
    stationLocations = allLocations;
    stationCallsigns = allStationCallsigns;

    if (
      normalizedLogbooks.length > 0 &&
      !normalizedLogbooks.some((lb) => String(lb.id) === String(activeLogbookId))
    ) {
      activeLogbookId = String(normalizedLogbooks[0].id);
    }

    if (data.untrusted_proxy_warning) {
      proxyWarning = {
        detected: true,
        docsUrl: data.docs_url || proxyWarning.docsUrl
      };
    }
  }

  function applyDemoBootstrap(data) {
    if (!data || typeof data !== 'object') return;
    isDemoMode = true;
    const rawLogbooks = Array.isArray(data.logbooks) ? data.logbooks : [];
    const normalizedLogbooks = rawLogbooks.map(normalizeLogbookEntry).filter(Boolean);
    const allLocations = dedupeLocationsById(
      Array.isArray(data.station_locations)
        ? data.station_locations
        : Array.isArray(data.locations)
          ? data.locations
          : []
    );
    const user = data.user || data.operator || null;
    const callsigns = Array.isArray(data.callsigns) ? data.callsigns : [];
    const allStationCallsigns = deriveStationCallsigns(
      data.station_callsigns,
      callsigns,
      normalizedLogbooks,
      allLocations
    );

    bootstrap = {
      ...data,
      user,
      callsigns,
      station_callsigns: allStationCallsigns,
      logbooks: normalizedLogbooks,
      locations: allLocations,
      station_locations: allLocations
    };
    if (typeof data.version === 'string' && data.version) {
      appVersion = data.version;
    }
    if (user) {
      currentUser = user;
    }
    logbooks = normalizedLogbooks;
    stationLocations = allLocations;
    stationCallsigns = allStationCallsigns;
    if (data.active_logbook_id && !activeLogbookId) {
      activeLogbookId = String(data.active_logbook_id);
    } else if (normalizedLogbooks.length > 0 && !activeLogbookId) {
      activeLogbookId = String(normalizedLogbooks[0].id);
    }
    if (data.untrusted_proxy_warning) {
      proxyWarning = {
        detected: true,
        docsUrl: data.docs_url || proxyWarning.docsUrl
      };
    }
  }

  async function loadSessionContext() {
    try {
      const me = await api.get('/me');
      applyMe(me);
      return true;
    } catch (err) {
      if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
        return false;
      }
      if (err instanceof ApiError && err.status === 503) {
        try {
          const demo = await api.get('/demo/bootstrap');
          applyDemoBootstrap(demo);
          return true;
        } catch {
          return false;
        }
      }
      return false;
    }
  }

  async function bootstrapSession() {
    authStatus = 'checking';

    const [healthResult, setupResult] = await Promise.allSettled([
      api.get('/health'),
      api.get('/setup/status')
    ]);

    if (healthResult.status === 'fulfilled' && typeof healthResult.value?.version === 'string') {
      appVersion = healthResult.value.version;
    }

    if (setupResult.status === 'fulfilled') {
      needsSetup = setupResult.value?.needs_setup === true;
      if (needsSetup) {
        setupShowLocalForm = false;
      }
      if (typeof setupResult.value?.local_auth_enabled === 'boolean') {
        localAuthEnabled = setupResult.value.local_auth_enabled;
      }
      openRegistration = setupResult.value?.open_registration === true;
      if (typeof setupResult.value?.default_palette === 'string' && setupResult.value.default_palette) {
        defaultPalette = setupResult.value.default_palette;
      }
      oidcEnabled = setupResult.value?.oidc_enabled === true;
      if (typeof setupResult.value?.oidc_display_name === 'string' && setupResult.value.oidc_display_name.trim()) {
        oidcDisplayName = setupResult.value.oidc_display_name.trim();
      }
    } else {
      needsSetup = false;
      oidcEnabled = false;
    }

    if (needsSetup) {
      authStatus = 'unauthenticated';
      return;
    }

    if (typeof window !== 'undefined') {
      const params = new URLSearchParams(window.location.search);
      const resetTok = params.get('reset_token');
      const inviteTok = params.get('invite_token');
      if (resetTok) {
        tokenPurpose = 'reset';
        tokenValue = resetTok;
        authTab = 'token';
      } else if (inviteTok) {
        tokenPurpose = 'invite';
        tokenValue = inviteTok;
        authTab = 'token';
      }
    }

    const ok = await loadSessionContext();
    authStatus = ok ? 'authenticated' : 'unauthenticated';
  }

  function navigateToRoute(routeId, options = {}) {
    const target = ALL_ROUTES.find((item) => item.id === routeId) || ALL_ROUTES[0];
    if (window.location.pathname !== target.path) {
      window.history.pushState({}, '', target.path);
    }
    if (options.search !== undefined) {
      logbookInitialSearch = options.search;
    }
    if (options.qslFilter !== undefined) {
      logbookInitialQslFilter = options.qslFilter;
    }
    if (options.mapMode !== undefined) {
      mapInitialMode = options.mapMode;
    }
    if (options.awardProgram !== undefined) {
      awardsInitialProgram = options.awardProgram;
    }
    if (options.importTab !== undefined) {
      importInitialTab = options.importTab;
    }
    if (options.settingsTab !== undefined) {
      settingsInitialTab = options.settingsTab;
    }
    if (Object.keys(options).length > 0) {
      navNonce += 1;
    }
    currentRoute = target.id;
    openMenu = '';
    mobileNavOpen = false;
  }

  function toggleMenu(menuId) {
    openMenu = openMenu === menuId ? '' : menuId;
  }

  function handleQuickSearch(event) {
    event.preventDefault();
    const query = quickSearchInput.trim().toUpperCase();
    navigateToRoute('logbook', { search: query, qslFilter: 'all' });
  }

  function selectActiveLogbook(id) {
    activeLogbookId = String(id);
    writeStorage(ACTIVE_LOGBOOK_STORAGE_KEY, activeLogbookId);
    // Reset station selection to the new logbook's default station unless user explicitly chose All.
    if (activeLocationId !== ALL_STATIONS_SENTINEL) {
      activeLocationId = '';
      writeStorage(ACTIVE_LOCATION_STORAGE_KEY, '');
    }
  }

  function selectActiveLocation(id) {
    activeLocationId = String(id || '');
    writeStorage(ACTIVE_LOCATION_STORAGE_KEY, activeLocationId);
  }

  function selectActiveRadio(id) {
    activeRadioId = String(id || '');
    writeStorage(ACTIVE_RADIO_STORAGE_KEY, activeRadioId);
  }

  function toggleTheme() {
    theme = theme === 'dark' ? 'light' : 'dark';
  }

  async function handleLoginSubmit(event) {
    event.preventDefault();
    authError = '';
    authNotice = '';

    const username = loginUsername.trim();
    if (!username || !loginPassword) {
      authError = 'Enter both your username and password to sign in.';
      return;
    }

    authSubmitting = true;
    try {
      const res = await api.post('/auth/login', {
        username,
        password: loginPassword
      });
      currentUser = res?.user || { username, active_callsign: res?.callsign || username.toUpperCase() };
      loginPassword = '';
      await loadSessionContext();
      authStatus = 'authenticated';
    } catch (err) {
      authError = err instanceof Error ? err.message : 'Sign in failed. Check your credentials and try again.';
    } finally {
      authSubmitting = false;
    }
  }

  async function handleSetupSubmit(event) {
    event.preventDefault();
    authError = '';
    authNotice = '';

    const username = setupUsername.trim();
    const email = setupEmail.trim();

    if (!username || !email || !setupPassword) {
      authError = 'Enter a username, email, and password to initialize this instance.';
      return;
    }
    if (setupPassword.length < 8) {
      authError = 'Choose a password with at least 8 characters.';
      return;
    }
    if (setupPassword !== setupConfirmPassword) {
      authError = 'Passwords do not match. Re-enter both password fields.';
      return;
    }

    authSubmitting = true;
    try {
      const res = await api.post('/setup', {
        username,
        email,
        password: setupPassword
      });
      currentUser = res?.user || { username, email, active_callsign: '' };
      needsSetup = false;
      setupShowLocalForm = false;
      authTab = 'login';
      if (publicOQRS) {
        publicOQRS = null;
        if (typeof window !== 'undefined' && window.location.pathname !== '/') {
          window.history.replaceState({}, '', '/');
        }
        currentRoute = 'dashboard';
      }
      setupPassword = '';
      setupConfirmPassword = '';
      await loadSessionContext();
      authStatus = 'authenticated';
    } catch (err) {
      authError = err instanceof Error ? err.message : 'Setup failed. Review the fields and try again.';
    } finally {
      authSubmitting = false;
    }
  }

  async function handleRegisterSubmit(event) {
    event.preventDefault();
    authError = '';
    authNotice = '';

    const username = regUsername.trim();
    const callsign = regCallsign.trim().toUpperCase();
    const email = regEmail.trim();

    if (!username || !callsign || !email || !regPassword) {
      authError = 'Complete username, callsign, email, and password to create an account.';
      return;
    }
    if (regPassword.length < 8) {
      authError = 'Choose a password with at least 8 characters.';
      return;
    }
    if (regPassword !== regConfirmPassword) {
      authError = 'Passwords do not match. Re-enter both password fields.';
      return;
    }

    authSubmitting = true;
    try {
      const res = await api.post('/auth/register', {
        username,
        email,
        password: regPassword,
        callsign
      });
      currentUser = res?.user || { username, email, active_callsign: callsign };
      regPassword = '';
      regConfirmPassword = '';
      await loadSessionContext();
      authStatus = 'authenticated';
    } catch (err) {
      authError = err instanceof Error ? err.message : 'Registration failed. Review the fields and try again.';
    } finally {
      authSubmitting = false;
    }
  }

  async function handleOnboardingSubmit(event) {
    event.preventDefault();
    onboardingError = '';

    const operatorName = onboardingOperatorName.trim();
    const nickname = onboardingNickname.trim();
    const callsign = onboardingCallsign.trim().toUpperCase();
    const logbookName = onboardingLogbookName.trim() || 'General';
    const gridsquare = onboardingGrid.trim().toUpperCase();

    if (!callsign) {
      onboardingError = 'Enter your active amateur radio callsign to continue.';
      return;
    }

    onboardingOperatorName = operatorName;
    onboardingNickname = nickname;
    onboardingCallsign = callsign;
    onboardingGrid = gridsquare;
    onboardingSubmitting = true;
    try {
      await api.post('/me/onboarding', {
        operator_name: operatorName,
        nickname,
        callsign,
        logbook_name: logbookName,
        gridsquare
      });
      onboardingOperatorName = '';
      onboardingNickname = '';
      onboardingCallsign = '';
      onboardingLogbookName = 'General';
      onboardingGrid = '';
      await bootstrapSession();
    } catch (err) {
      onboardingError =
        err instanceof Error
          ? err.message
          : 'Could not save your operator profile. Check the fields and try again.';
    } finally {
      onboardingSubmitting = false;
    }
  }

  async function handleSignOut() {
    openMenu = '';
    mobileNavOpen = false;
    onboardingOperatorName = '';
    onboardingNickname = '';
    onboardingCallsign = '';
    onboardingLogbookName = 'General';
    onboardingGrid = '';
    onboardingError = '';
    try {
      await api.post('/auth/logout');
    } catch {
      // Clear local session view even if the server session already expired.
    }
    currentUser = null;
    bootstrap = null;
    logbooks = [];
    stationLocations = [];
    stationCallsigns = [];
    activeLogbookId = '';
    authStatus = 'unauthenticated';
    authNotice = 'You have been signed out.';
  }
</script>

<div class="min-h-screen flex flex-col bg-canvas text-ink">
  <a class="skip-link" href="#main-content">Skip to main content</a>

  <ProxyWarningBanner visible={proxyWarning.detected} docsUrl={proxyWarning.docsUrl} />

  {#if authStatus === 'checking'}
    <main id="main-content" class="max-w-[560px] mx-auto w-full px-4 py-12 flex-1 flex flex-col justify-center">
      <StateBox
        state="loading"
        title="Connecting to Signal Book"
        message="Checking your active session and station configuration."
      />
    </main>
  {:else if publicOQRS && !needsSetup}
    <PublicOQRS initialStation={publicOQRS.station} onSignIn={handlePublicOQRSSignIn} />
  {:else if needsSetup || authStatus === 'unauthenticated'}
    <main
      id="main-content"
      class="flex-1 flex flex-col items-center justify-center px-4 py-10 w-full"
    >
      <div class="w-full max-w-[420px] flex flex-col gap-5">
        <div class="flex items-center justify-center gap-2.5 font-bold text-lg text-ink">
          <img src="/favicon.svg" alt="" class="w-8 h-8 rounded-md shrink-0" aria-hidden="true" />
          <span>Signal Book</span>
        </div>

      {#if needsSetup}
        <section class="card" aria-label="First-time setup">
          <div class="card-header">
            <div>
              <h2 class="card-title">First-time setup</h2>
              <p class="card-subtitle">
                Create at least one administrator account before using Signal Book.
              </p>
            </div>
          </div>

          <div class="card-body">
            {#if authNotice}
              <div class="alert alert-info mb-4" role="status">
                <p>{authNotice}</p>
              </div>
            {/if}

            {#if authError}
              <div class="alert alert-error mb-4" role="alert">
                <p>{authError}</p>
              </div>
            {/if}

            {#if oidcEnabled && !setupShowLocalForm}
              <div class="form-grid">
                <div>
                  <a href="/api/auth/oidc/login" class="btn btn-primary w-full no-underline">
                    Sign in with {oidcDisplayName}
                  </a>
                  <p class="field-hint mt-2">
                    Signing in with {oidcDisplayName} will automatically create the first
                    administrator account.
                  </p>
                </div>

                <div class="flex items-center gap-3 text-xs text-muted" role="separator">
                  <span class="h-px flex-1 bg-border-muted"></span>
                  <span>or</span>
                  <span class="h-px flex-1 bg-border-muted"></span>
                </div>

                <button
                  type="button"
                  class="btn btn-secondary w-full"
                  onclick={() => {
                    setupShowLocalForm = true;
                    authError = '';
                    authNotice = '';
                  }}
                >
                  Create an account
                </button>
              </div>
            {:else}
              <form class="form-grid" onsubmit={handleSetupSubmit} novalidate>
                <div class="field">
                  <label for="setup-username">Admin username</label>
                  <input
                    id="setup-username"
                    name="username"
                    type="text"
                    class="input"
                    autocomplete="username"
                    bind:value={setupUsername}
                    required
                  />
                </div>

                <div class="field">
                  <label for="setup-email">Email address</label>
                  <input
                    id="setup-email"
                    name="email"
                    type="email"
                    class="input"
                    autocomplete="email"
                    bind:value={setupEmail}
                    required
                  />
                </div>

                <div class="form-row">
                  <div class="field">
                    <label for="setup-password">Password</label>
                    <input
                      id="setup-password"
                      name="password"
                      type="password"
                      class="input"
                      autocomplete="new-password"
                      bind:value={setupPassword}
                      required
                    />
                    <span class="field-hint">At least 8 characters.</span>
                  </div>

                  <div class="field">
                    <label for="setup-confirm">Confirm password</label>
                    <input
                      id="setup-confirm"
                      name="confirmPassword"
                      type="password"
                      class="input"
                      autocomplete="new-password"
                      bind:value={setupConfirmPassword}
                      required
                    />
                  </div>
                </div>

                <button type="submit" class="btn btn-primary w-full" disabled={authSubmitting}>
                  {authSubmitting ? 'Creating administrator...' : 'Create administrator account'}
                </button>

                {#if oidcEnabled}
                  <button
                    type="button"
                    class="btn w-full"
                    onclick={() => {
                      setupShowLocalForm = false;
                      authError = '';
                      authNotice = '';
                    }}
                  >
                    Back to setup options
                  </button>
                {/if}
              </form>
            {/if}
          </div>
        </section>
      {:else}
        <section class="card" aria-label="Account access">
          {#if openRegistration && (authTab === 'login' || authTab === 'register')}
            <div class="px-5 pt-3">
              <TabBar
                tabs={authTabs}
                active={authTab}
                ariaLabel="Authentication mode"
                onSelect={(id) => {
                  authTab = id;
                  authError = '';
                  authNotice = '';
                }}
              />
            </div>
          {:else}
            <div class="card-header">
              <h2 class="card-title">
                {#if authTab === 'forgot'}
                  Reset password
                {:else if authTab === 'token'}
                  {tokenPurpose === 'invite' ? 'Activate account' : 'Set new password'}
                {:else}
                  Sign in
                {/if}
              </h2>
            </div>
          {/if}

          <div class="card-body">
            {#if authNotice}
              <div class="alert alert-info mb-4" role="status">
                <p>{authNotice}</p>
              </div>
            {/if}

            {#if authError}
              <div class="alert alert-error mb-4" role="alert">
                <p>{authError}</p>
              </div>
            {/if}

            {#if authTab === 'login'}
              <div
                id="panel-login"
                role={openRegistration ? 'tabpanel' : undefined}
                aria-labelledby={openRegistration ? 'tab-login' : undefined}
              >
                <form class="form-grid" onsubmit={handleLoginSubmit} novalidate>
                  <div class="field">
                    <label for="login-username">Username or callsign</label>
                    <input
                      id="login-username"
                      name="username"
                      type="text"
                      class="input mono"
                      autocomplete="username"
                      bind:value={loginUsername}
                      required
                    />
                  </div>

                  <div class="field">
                    <label for="login-password">Password</label>
                    <input
                      id="login-password"
                      name="password"
                      type="password"
                      class="input"
                      autocomplete="current-password"
                      bind:value={loginPassword}
                      required
                    />
                  </div>

                  <button type="submit" class="btn btn-primary w-full" disabled={authSubmitting}>
                    {authSubmitting ? 'Signing in...' : 'Sign in'}
                  </button>
                </form>

                {#if localAuthEnabled || openRegistration}
                  <div class="mt-3 flex flex-wrap items-center justify-center gap-4">
                    {#if localAuthEnabled}
                      <button
                        type="button"
                        class="text-xs text-[var(--accent)] hover:underline bg-transparent border-0 cursor-pointer"
                        onclick={() => {
                          authTab = 'forgot';
                          authError = '';
                          authNotice = '';
                        }}
                      >
                        Forgot password?
                      </button>
                    {/if}
                    {#if openRegistration}
                      <button
                        type="button"
                        class="text-xs text-[var(--accent)] hover:underline bg-transparent border-0 cursor-pointer"
                        onclick={() => {
                          authTab = 'register';
                          authError = '';
                          authNotice = '';
                        }}
                      >
                        Create an account
                      </button>
                    {/if}
                  </div>
                {/if}

                {#if oidcEnabled}
                  <div class="flex items-center gap-3 my-4 text-xs text-muted" role="separator">
                    <span class="h-px flex-1 bg-border-muted"></span>
                    <span>or</span>
                    <span class="h-px flex-1 bg-border-muted"></span>
                  </div>
                  <a href="/api/auth/oidc/login" class="btn w-full no-underline">
                    Sign in with {oidcDisplayName}
                  </a>
                {/if}
              </div>
            {:else if authTab === 'register'}
              <div id="panel-register" role="tabpanel" aria-labelledby="tab-register">
                <form class="form-grid" onsubmit={handleRegisterSubmit} novalidate>
                  <p class="field-hint">
                    Create a Signal Book account with your active station callsign.
                  </p>

                  <div class="form-row">
                    <div class="field">
                      <label for="reg-username">Username</label>
                      <input
                        id="reg-username"
                        name="username"
                        type="text"
                        class="input"
                        autocomplete="username"
                        bind:value={regUsername}
                        required
                      />
                    </div>

                    <div class="field">
                      <label for="reg-callsign">Active callsign</label>
                      <input
                        id="reg-callsign"
                        name="callsign"
                        type="text"
                        class="input mono"
                        placeholder="W1AW"
                        bind:value={regCallsign}
                        required
                      />
                    </div>
                  </div>

                  <div class="field">
                    <label for="reg-email">Email address</label>
                    <input
                      id="reg-email"
                      name="email"
                      type="email"
                      class="input"
                      autocomplete="email"
                      bind:value={regEmail}
                      required
                    />
                  </div>

                  <div class="form-row">
                    <div class="field">
                      <label for="reg-password">Password</label>
                      <input
                        id="reg-password"
                        name="password"
                        type="password"
                        class="input"
                        autocomplete="new-password"
                        bind:value={regPassword}
                        required
                      />
                      <span class="field-hint">At least 8 characters.</span>
                    </div>

                    <div class="field">
                      <label for="reg-confirm">Confirm password</label>
                      <input
                        id="reg-confirm"
                        name="confirmPassword"
                        type="password"
                        class="input"
                        autocomplete="new-password"
                        bind:value={regConfirmPassword}
                        required
                      />
                    </div>
                  </div>

                  <button type="submit" class="btn btn-primary w-full" disabled={authSubmitting}>
                    {authSubmitting ? 'Creating account...' : 'Create account'}
                  </button>
                </form>
              </div>
            {:else if authTab === 'forgot'}
              <form
                class="form-grid"
                onsubmit={async (e) => {
                  e.preventDefault();
                  authError = '';
                  authNotice = '';
                  authSubmitting = true;
                  try {
                    const res = await api.post('/auth/forgot-password', { identifier: forgotIdentifier.trim() });
                    authNotice = res?.message || 'If an account matches, a password reset link has been sent.';
                    forgotIdentifier = '';
                  } catch (err) {
                    authError = err instanceof ApiError ? err.message : 'Could not send reset email.';
                  } finally {
                    authSubmitting = false;
                  }
                }}
              >
                <p class="field-hint">Enter your username or email address to receive a password reset link.</p>
                <div class="field">
                  <label for="forgot-ident">Username or email</label>
                  <input id="forgot-ident" type="text" class="input" required bind:value={forgotIdentifier} />
                </div>
                <button type="submit" class="btn btn-primary w-full" disabled={authSubmitting}>
                  {authSubmitting ? 'Sending...' : 'Send reset link'}
                </button>
                <button
                  type="button"
                  class="btn w-full"
                  onclick={() => {
                    authTab = 'login';
                    authError = '';
                  }}
                >
                  Back to sign in
                </button>
              </form>
            {:else if authTab === 'token'}
              <form
                class="form-grid"
                onsubmit={async (e) => {
                  e.preventDefault();
                  authError = '';
                  authNotice = '';
                  if (tokenPassword.length < 8) {
                    authError = 'Password must be at least 8 characters.';
                    return;
                  }
                  if (tokenPassword !== tokenConfirmPassword) {
                    authError = 'Passwords do not match.';
                    return;
                  }
                  authSubmitting = true;
                  try {
                    const path = tokenPurpose === 'invite' ? '/auth/accept-invite' : '/auth/reset-password';
                    const res = await api.post(path, { token: tokenValue, password: tokenPassword });
                    authNotice = res?.message || 'Password updated. Sign in now.';
                    tokenPassword = '';
                    tokenConfirmPassword = '';
                    authTab = 'login';
                    if (typeof window !== 'undefined') {
                      window.history.replaceState({}, '', '/');
                    }
                  } catch (err) {
                    authError = err instanceof ApiError ? err.message : 'Could not update password.';
                  } finally {
                    authSubmitting = false;
                  }
                }}
              >
                <p class="field-hint">
                  {tokenPurpose === 'invite'
                    ? 'Set a password to activate your invited Signal Book account.'
                    : 'Enter a new password for your Signal Book account.'}
                </p>
                <div class="field">
                  <label for="tok-pass">New password</label>
                  <input id="tok-pass" type="password" class="input" required minlength="8" bind:value={tokenPassword} />
                </div>
                <div class="field">
                  <label for="tok-pass-confirm">Confirm password</label>
                  <input id="tok-pass-confirm" type="password" class="input" required minlength="8" bind:value={tokenConfirmPassword} />
                </div>
                <button type="submit" class="btn btn-primary w-full" disabled={authSubmitting}>
                  {authSubmitting ? 'Saving...' : 'Set password'}
                </button>
              </form>
            {/if}
          </div>
        </section>
      {/if}
      </div>
    </main>
  {:else if authStatus === 'authenticated' && !isDemoMode && !currentUser?.active_callsign}
    <main
      id="main-content"
      class="flex-1 flex flex-col items-center justify-center px-4 py-10 w-full"
    >
      <div class="w-full max-w-[440px] flex flex-col gap-5">
        <div class="flex items-center justify-center gap-2.5 font-bold text-lg text-ink">
          <img src="/favicon.svg" alt="" class="w-8 h-8 rounded-md shrink-0" aria-hidden="true" />
          <span>Signal Book</span>
        </div>

        <section class="card" aria-labelledby="onboarding-title" aria-describedby="onboarding-desc">
          <div class="card-header">
            <div>
              <h1 id="onboarding-title" class="card-title">Complete your operator profile</h1>
              <p id="onboarding-desc" class="card-subtitle">
                Your account ({currentUser?.username}) is separate from your amateur radio callsign.
                Add your operator details and active callsign to create your first logbook and Home QTH.
              </p>
            </div>
          </div>

          <div class="card-body">
            {#if onboardingError}
              <div class="alert alert-error mb-4" role="alert">
                <p>{onboardingError}</p>
              </div>
            {/if}

            <form class="form-grid" onsubmit={handleOnboardingSubmit} novalidate>
              <div class="form-row">
                <div class="field">
                  <label for="onboarding-operator-name">Operator name</label>
                  <input
                    bind:this={onboardingFirstInputEl}
                    id="onboarding-operator-name"
                    name="operator_name"
                    type="text"
                    class="input"
                    placeholder="Jane Doe"
                    autocomplete="name"
                    maxlength="128"
                    bind:value={onboardingOperatorName}
                  />
                </div>

                <div class="field">
                  <label for="onboarding-nickname">Nickname</label>
                  <input
                    id="onboarding-nickname"
                    name="nickname"
                    type="text"
                    class="input"
                    placeholder="Jane"
                    autocomplete="nickname"
                    maxlength="64"
                    bind:value={onboardingNickname}
                  />
                  <span class="field-hint">Shown in the navigation bar.</span>
                </div>
              </div>

              <div class="field">
                <label for="onboarding-callsign">Active callsign</label>
                <input
                  id="onboarding-callsign"
                  name="callsign"
                  type="text"
                  class="input mono uppercase"
                  placeholder="W1AW"
                  autocomplete="off"
                  autocapitalize="characters"
                  spellcheck="false"
                  bind:value={onboardingCallsign}
                  required
                />
              </div>

              <div class="form-row">
                <div class="field">
                  <label for="onboarding-logbook">Default logbook name</label>
                  <input
                    id="onboarding-logbook"
                    name="logbook_name"
                    type="text"
                    class="input"
                    placeholder="General"
                    bind:value={onboardingLogbookName}
                  />
                </div>

                <div class="field">
                  <label for="onboarding-grid">Grid square (optional)</label>
                  <input
                    id="onboarding-grid"
                    name="gridsquare"
                    type="text"
                    class="input mono uppercase"
                    placeholder="EN34"
                    autocomplete="off"
                    autocapitalize="characters"
                    spellcheck="false"
                    bind:value={onboardingGrid}
                  />
                </div>
              </div>

              <button type="submit" class="btn btn-primary w-full" disabled={onboardingSubmitting}>
                {onboardingSubmitting ? 'Saving profile...' : 'Save profile and continue'}
              </button>

              <button
                type="button"
                class="btn w-full"
                onclick={handleSignOut}
                disabled={onboardingSubmitting}
              >
                Sign out
              </button>
            </form>
          </div>
        </section>
      </div>
    </main>
  {:else}
    <header
      bind:this={headerEl}
      class="sticky top-0 z-40 bg-surface border-b border-border shadow-[var(--shadow-sm)]"
    >
      <div class="max-w-[1440px] mx-auto px-4 lg:px-6 h-14 flex items-center justify-between gap-2">
        <!-- Left: Brand + Primary Dropdown Navigation -->
        <div class="flex items-center gap-1 min-w-0">
          <button
            type="button"
            class="inline-flex items-center gap-2 px-2 py-1.5 -ml-2 rounded-md text-ink font-bold text-[0.95rem] tracking-tight hover:bg-subtle transition-colors cursor-pointer border-0 bg-transparent shrink-0"
            onclick={() => navigateToRoute('dashboard')}
            aria-current={currentRoute === 'dashboard' ? 'page' : undefined}
          >
            <img src="/favicon.svg" alt="" class="w-7 h-7 rounded-md shrink-0" aria-hidden="true" />
            <span class="whitespace-nowrap">Signal Book</span>
          </button>

          <nav class="hidden lg:flex items-center gap-1 ml-2" aria-label="Primary navigation">
            <!-- Primary CTA: + Log QSO -->
            <button
              type="button"
              class="btn btn-primary btn-sm whitespace-nowrap shrink-0 {isNavGroupActive('log-qso')
                ? 'ring-2 ring-accent/35'
                : ''}"
              aria-current={currentRoute === 'log-qso' ? 'page' : undefined}
              onclick={() => navigateToRoute('log-qso')}
            >
              <Plus class="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
              <span>Log QSO</span>
            </button>

            <!-- Logbook Direct Link -->
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm font-medium transition-colors cursor-pointer border-0 whitespace-nowrap {isNavGroupActive('logbook')
                ? 'bg-confirmed-bg text-confirmed font-semibold'
                : 'bg-transparent text-ink hover:bg-subtle'}"
              aria-current={isNavGroupActive('logbook') ? 'page' : undefined}
              onclick={() => navigateToRoute('logbook', { search: '', qslFilter: 'all' })}
            >
              Logbook
            </button>

            <!-- QSL & Sync Dropdown -->
            <div class="relative">
              <button
                type="button"
                class="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-md text-sm font-medium transition-colors cursor-pointer border-0 whitespace-nowrap {isNavGroupActive('qsl-sync')
                  ? 'bg-confirmed-bg text-confirmed font-semibold'
                  : 'bg-transparent text-ink hover:bg-subtle'}"
                aria-expanded={openMenu === 'qsl-sync'}
                aria-haspopup="true"
                onclick={() => toggleMenu('qsl-sync')}
              >
                <span>QSL &amp; Sync</span>
                {#if canManageOQRS && oqrsOpenCount > 0}
                  <span
                    class="inline-flex items-center justify-center min-w-[1.25rem] h-5 px-1.5 rounded-full text-[11px] mono font-semibold tabular-nums bg-worked-bg text-worked border border-worked/30"
                    title={`${oqrsOpenCount} open or Not in log OQRS request(s)`}
                  >
                    {oqrsOpenCount}
                  </span>
                {/if}
                <ChevronDown class="w-3.5 h-3.5 opacity-70" aria-hidden="true" />
              </button>

              {#if openMenu === 'qsl-sync'}
                <div
                  class="absolute left-0 top-full mt-1.5 w-60 rounded-lg border border-border bg-surface shadow-[var(--shadow-md)] p-1.5 z-50 flex flex-col gap-0.5"
                >
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('logbook', { search: '', qslFilter: 'confirmed' })}
                  >
                    QSL cards &amp; gallery
                  </button>
                  {#if canManageOQRS}
                    <button
                      type="button"
                      class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors inline-flex items-center justify-between gap-2"
                      onclick={() => navigateToRoute('oqrs-manage')}
                    >
                      <span>OQRS requests</span>
                      {#if oqrsOpenCount > 0}
                        <span
                          class="inline-flex items-center justify-center min-w-[1.25rem] h-5 px-1.5 rounded-full text-[11px] mono font-semibold tabular-nums bg-worked-bg text-worked border border-worked/30"
                          title={`${oqrsOpenCount} open or Not in log OQRS request(s)`}
                        >
                          {oqrsOpenCount}
                        </span>
                      {/if}
                    </button>
                  {/if}
                  <div class="my-1 h-px bg-border-muted" role="separator"></div>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('import-export', { importTab: 'adif' })}
                  >
                    ADIF import &amp; export
                  </button>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('import-export', { importTab: 'simplefle' })}
                  >
                    SimpleFLE import
                  </button>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('zone-checker')}
                  >
                    Zone Checker
                  </button>
                </div>
              {/if}
            </div>

            <!-- Analytics Dropdown -->
            <div class="relative">
              <button
                type="button"
                class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm font-medium transition-colors cursor-pointer border-0 whitespace-nowrap {isNavGroupActive('analytics')
                  ? 'bg-confirmed-bg text-confirmed font-semibold'
                  : 'bg-transparent text-ink hover:bg-subtle'}"
                aria-expanded={openMenu === 'analytics'}
                aria-haspopup="true"
                onclick={() => toggleMenu('analytics')}
              >
                <span>Analytics</span>
                <ChevronDown class="w-3.5 h-3.5 opacity-70" aria-hidden="true" />
              </button>

              {#if openMenu === 'analytics'}
                <div
                  class="absolute left-0 top-full mt-1.5 w-60 rounded-lg border border-border bg-surface shadow-[var(--shadow-md)] p-1.5 z-50 flex flex-col gap-0.5"
                >
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('statistics')}
                  >
                    Statistics
                  </button>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('maps', { mapMode: 'qso' })}
                  >
                    QSO map
                  </button>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('maps', { mapMode: 'grid' })}
                  >
                    Gridsquare map
                  </button>
                  <div class="my-1 h-px bg-border-muted" role="separator"></div>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm font-medium text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('awards', { awardProgram: 'DXCC' })}
                  >
                    Awards overview
                  </button>
                  <div class="grid grid-cols-2 gap-0.5 pt-0.5">
                    {#each CORE_AWARD_SHORTCUTS as program (program.code)}
                      <button
                        type="button"
                        class="w-full text-left px-2.5 py-1 rounded-md text-xs cursor-pointer border-0 transition-colors {currentRoute === 'awards' && awardsInitialProgram === program.code
                          ? 'bg-confirmed-bg text-confirmed font-semibold'
                          : 'bg-transparent text-muted hover:text-ink hover:bg-subtle'}"
                        onclick={() => navigateToRoute('awards', { awardProgram: program.code })}
                      >
                        {program.label}
                      </button>
                    {/each}
                  </div>
                </div>
              {/if}
            </div>

            <!-- On-Air Dropdown -->
            <div class="relative">
              <button
                type="button"
                class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm font-medium transition-colors cursor-pointer border-0 whitespace-nowrap {isNavGroupActive('on-air')
                  ? 'bg-confirmed-bg text-confirmed font-semibold'
                  : 'bg-transparent text-ink hover:bg-subtle'}"
                aria-expanded={openMenu === 'on-air'}
                aria-haspopup="true"
                onclick={() => toggleMenu('on-air')}
              >
                <span>On-Air</span>
                <ChevronDown class="w-3.5 h-3.5 opacity-70" aria-hidden="true" />
              </button>

              {#if openMenu === 'on-air'}
                <div
                  class="absolute left-0 top-full mt-1.5 w-52 rounded-lg border border-border bg-surface shadow-[var(--shadow-md)] p-1.5 z-50 flex flex-col gap-0.5"
                >
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('satellites')}
                  >
                    Satellites &amp; passes
                  </button>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('dxpeditions')}
                  >
                    DXpeditions
                  </button>
                  <button
                    type="button"
                    class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                    onclick={() => navigateToRoute('contests')}
                  >
                    Contests
                  </button>
                </div>
              {/if}
            </div>

            {#if currentUser?.is_admin}
              <button
                type="button"
                class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm font-medium transition-colors cursor-pointer border-0 whitespace-nowrap {isNavGroupActive('admin')
                  ? 'bg-confirmed-bg text-confirmed font-semibold'
                  : 'bg-transparent text-ink hover:bg-subtle'}"
                aria-current={isNavGroupActive('admin') ? 'page' : undefined}
                onclick={() => {
                  adminInitialTab = 'general';
                  navigateToRoute('admin');
                }}
              >
                Admin
              </button>
            {/if}
          </nav>
        </div>

        <!-- Right: Station context pill, callsign quick-search, UTC clock, theme toggle, operator menu -->
        <div class="flex items-center gap-2 min-w-0">
          <!-- Dedicated Station Context pill -->
          {#if logbooks.length > 0}
            <div class="relative hidden lg:block">
              <button
                type="button"
                class="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md border text-xs cursor-pointer transition-colors {openMenu === 'station'
                  ? 'bg-confirmed-bg border-confirmed text-confirmed'
                  : 'border-border bg-subtle hover:bg-surface text-ink'}"
                aria-expanded={openMenu === 'station'}
                aria-haspopup="true"
                aria-label="Active station context"
                title={stationContextLocation
                  ? `${stationContextCallsign} — ${stationContextLocation}`
                  : stationContextCallsign}
                onclick={() => toggleMenu('station')}
              >
                <Radio class="w-3.5 h-3.5 text-confirmed shrink-0" aria-hidden="true" />
                <span class="mono font-semibold whitespace-nowrap">{stationContextCallsign}</span>
                {#if stationContextLocation}
                  <span class="hidden xl:inline-block w-px h-3.5 bg-border" aria-hidden="true"></span>
                  <span class="hidden xl:inline max-w-[8.5rem] truncate text-muted font-normal">
                    {stationContextLocation}
                  </span>
                {/if}
                <ChevronDown class="w-3.5 h-3.5 opacity-70 shrink-0" aria-hidden="true" />
              </button>

              {#if openMenu === 'station'}
                <div
                  class="absolute right-0 top-full mt-1.5 w-80 rounded-lg border border-border bg-surface shadow-[var(--shadow-md)] p-3 z-50 flex flex-col gap-3"
                >
                  <div class="pb-2 border-b border-border-muted">
                    <div class="text-sm font-semibold text-ink">Active station context</div>
                    <div class="text-xs text-muted mt-0.5">
                      Choose the logbook, station location, and radio used for logging and views.
                    </div>
                  </div>

                  <div class="field">
                    <label for="ctx-active-logbook" class="text-xs font-medium text-muted">Active logbook</label>
                    <select
                      id="ctx-active-logbook"
                      class="select"
                      value={String(activeLogbook?.id || '')}
                      onchange={(e) => selectActiveLogbook(e.currentTarget.value)}
                    >
                      {#each logbooks as lb (lb.id)}
                        <option value={String(lb.id)}>
                          {lb.callsign} — {lb.name}
                        </option>
                      {/each}
                    </select>
                  </div>

                  <div class="field">
                    <label for="ctx-active-station" class="text-xs font-medium text-muted">Active station</label>
                    <select
                      id="ctx-active-station"
                      class="select"
                      value={activeLocationId === ALL_STATIONS_SENTINEL ? ALL_STATIONS_SENTINEL : String(activeLocation?.id || ALL_STATIONS_SENTINEL)}
                      onchange={(e) => selectActiveLocation(e.currentTarget.value)}
                    >
                      <option value={ALL_STATIONS_SENTINEL}>All stations in logbook</option>
                      {#each activeStationLocations as loc (loc.id)}
                        <option value={String(loc.id)}>
                          {loc.station_callsign} — {loc.name}{loc.gridsquare ? ` (${loc.gridsquare})` : ''}
                        </option>
                      {/each}
                    </select>
                  </div>

                  <div class="field">
                    <label for="ctx-active-radio" class="text-xs font-medium text-muted">Active radio</label>
                    <select
                      id="ctx-active-radio"
                      class="select"
                      value={String(activeRadio?.id || '')}
                      onchange={(e) => selectActiveRadio(e.currentTarget.value)}
                    >
                      <option value="">Station default / none</option>
                      {#each activeRadios as r (r.id)}
                        <option value={String(r.id)}>
                          {r.name}{r.model ? ` (${r.model})` : ''}
                        </option>
                      {/each}
                    </select>
                  </div>
                </div>
              {/if}
            </div>
          {/if}

          <!-- Compact callsign quick-search -->
          <form class="hidden md:flex items-center" onsubmit={handleQuickSearch} role="search" aria-label="Quick callsign lookup">
            <label for="nav-callsign-search" class="sr-only">Search callsign in logbook</label>
            <div class="relative flex items-center">
              <Search class="w-3.5 h-3.5 text-muted absolute left-2.5 pointer-events-none" aria-hidden="true" />
              <input
                id="nav-callsign-search"
                type="search"
                class="w-32 xl:w-40 h-8 pl-7 pr-2 rounded-md border border-border bg-canvas text-xs mono uppercase text-ink placeholder:normal-case placeholder:font-sans placeholder:text-muted focus:border-accent focus:bg-surface transition-colors"
                placeholder="Callsign..."
                bind:value={quickSearchInput}
              />
            </div>
          </form>

          <!-- Live UTC clock -->
          <div
            class="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md border border-border bg-subtle text-xs mono tabular-nums whitespace-nowrap"
            aria-label="Current UTC time"
            title={utcNow.date}
          >
            <span class="hidden 2xl:inline text-muted">{utcNow.date}</span>
            <span class="font-medium text-ink">{utcNow.time}</span>
          </div>

          <!-- Theme toggle button -->
          <button
            type="button"
            class="inline-flex items-center justify-center w-8 h-8 rounded-md border border-border bg-surface hover:bg-subtle text-ink cursor-pointer transition-colors shrink-0"
            onclick={toggleTheme}
            aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            title={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
          >
            {#if theme === 'dark'}
              <Sun class="w-4 h-4" aria-hidden="true" />
            {:else}
              <Moon class="w-4 h-4" aria-hidden="true" />
            {/if}
          </button>

          <!-- Operator menu -->
          <div class="relative hidden lg:block">
            <button
              type="button"
              class="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md border border-border text-xs cursor-pointer transition-colors {isNavGroupActive('operator')
                ? 'bg-confirmed-bg border-confirmed text-confirmed font-semibold'
                : 'bg-surface hover:bg-subtle text-ink'}"
              aria-expanded={openMenu === 'operator'}
              aria-haspopup="true"
              aria-label="Operator account and settings menu"
              title={`${operatorDisplayName}${operatorDisplayName !== operatorCallsign ? ` (${operatorCallsign})` : ''}`}
              onclick={() => toggleMenu('operator')}
            >
              <User class="w-4 h-4 shrink-0" aria-hidden="true" />
              <span class="mono font-semibold whitespace-nowrap">{operatorCallsign}</span>
              <ChevronDown class="w-3.5 h-3.5 opacity-70 shrink-0" aria-hidden="true" />
            </button>

            {#if openMenu === 'operator'}
              <div
                class="absolute right-0 top-full mt-1.5 w-64 rounded-lg border border-border bg-surface shadow-[var(--shadow-md)] p-1.5 z-50 flex flex-col gap-0.5"
              >
                <div class="px-2.5 py-1.5 border-b border-border-muted mb-1">
                  <div class="font-semibold text-sm text-ink truncate">{operatorDisplayName}</div>
                  {#if operatorDisplayName !== operatorCallsign}
                    <div class="mono text-xs text-muted">{operatorCallsign}</div>
                  {/if}
                  {#if appVersion}
                    <div class="text-xs text-muted mono">Version {appVersion}</div>
                  {/if}
                </div>

                {#each OPERATOR_MENU_GROUPS as group, idx (idx)}
                  {#if idx > 0}
                    <div class="my-1 h-px bg-border-muted" role="separator"></div>
                  {/if}
                  {#each group as item (item.tab)}
                    <button
                      type="button"
                      class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-ink hover:bg-subtle cursor-pointer border-0 bg-transparent transition-colors"
                      onclick={() => navigateToRoute('settings', { settingsTab: item.tab })}
                    >
                      {item.label}
                    </button>
                  {/each}
                {/each}
                <div class="my-1 h-px bg-border-muted" role="separator"></div>
                <button
                  type="button"
                  class="w-full text-left px-2.5 py-1.5 rounded-md text-sm text-alert hover:bg-alert-bg cursor-pointer border-0 bg-transparent transition-colors"
                  onclick={handleSignOut}
                >
                  Sign out
                </button>
              </div>
            {/if}
          </div>

          <!-- Mobile hamburger menu button (< lg) -->
          <button
            type="button"
            class="lg:hidden inline-flex items-center justify-center w-8 h-8 rounded-md border border-border bg-surface hover:bg-subtle text-ink cursor-pointer transition-colors shrink-0"
            aria-label={mobileNavOpen ? 'Close navigation menu' : 'Open navigation menu'}
            aria-expanded={mobileNavOpen}
            onclick={() => {
              mobileNavOpen = !mobileNavOpen;
              openMenu = '';
            }}
          >
            {#if mobileNavOpen}
              <X class="w-4 h-4" aria-hidden="true" />
            {:else}
              <Menu class="w-4 h-4" aria-hidden="true" />
            {/if}
          </button>
        </div>
      </div>

      <!-- Mobile responsive navigation drawer -->
      {#if mobileNavOpen}
        <nav
          class="lg:hidden border-t border-border bg-surface max-h-[calc(100vh-3.5rem)] overflow-y-auto px-4 py-4 flex flex-col gap-4"
          aria-label="Mobile navigation"
        >
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="btn btn-primary btn-sm flex-1"
              onclick={() => navigateToRoute('log-qso')}
            >
              <Plus class="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
              <span>Log QSO</span>
            </button>
            <button
              type="button"
              class="btn btn-sm flex-1"
              onclick={() => navigateToRoute('logbook', { search: '', qslFilter: 'all' })}
            >
              Logbook
            </button>
          </div>

          <form class="flex items-center gap-2" onsubmit={handleQuickSearch} role="search" aria-label="Quick callsign lookup">
            <label for="mobile-callsign-search" class="sr-only">Search callsign in logbook</label>
            <input
              id="mobile-callsign-search"
              type="search"
              class="input mono uppercase flex-1"
              placeholder="Search callsign..."
              bind:value={quickSearchInput}
            />
            <button type="submit" class="btn btn-sm">Search</button>
          </form>

          {#if logbooks.length > 0}
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5 pb-3 border-b border-border-muted">
              <div class="field">
                <label for="mobile-logbook-select" class="text-xs font-medium text-muted">Active logbook</label>
                <select
                  id="mobile-logbook-select"
                  class="select"
                  value={String(activeLogbook?.id || '')}
                  onchange={(e) => selectActiveLogbook(e.currentTarget.value)}
                >
                  {#each logbooks as lb (lb.id)}
                    <option value={String(lb.id)}>{lb.callsign} — {lb.name}</option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="mobile-station-select" class="text-xs font-medium text-muted">Active station</label>
                <select
                  id="mobile-station-select"
                  class="select"
                  value={activeLocationId === ALL_STATIONS_SENTINEL ? ALL_STATIONS_SENTINEL : String(activeLocation?.id || ALL_STATIONS_SENTINEL)}
                  onchange={(e) => selectActiveLocation(e.currentTarget.value)}
                >
                  <option value={ALL_STATIONS_SENTINEL}>All stations in logbook</option>
                  {#each activeStationLocations as loc (loc.id)}
                    <option value={String(loc.id)}>
                      {loc.station_callsign} — {loc.name}{loc.gridsquare ? ` (${loc.gridsquare})` : ''}
                    </option>
                  {/each}
                </select>
              </div>

              <div class="field">
                <label for="mobile-radio-select" class="text-xs font-medium text-muted">Active radio</label>
                <select
                  id="mobile-radio-select"
                  class="select"
                  value={String(activeRadio?.id || '')}
                  onchange={(e) => selectActiveRadio(e.currentTarget.value)}
                >
                  <option value="">Station default / none</option>
                  {#each activeRadios as r (r.id)}
                    <option value={String(r.id)}>
                      {r.name}{r.model ? ` (${r.model})` : ''}
                    </option>
                  {/each}
                </select>
              </div>
            </div>
          {/if}

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div class="flex flex-col gap-1">
              <div class="px-2 text-xs font-semibold text-muted">QSL &amp; Sync</div>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('logbook', { search: '', qslFilter: 'confirmed' })}>QSL cards &amp; gallery</button>
              {#if canManageOQRS}
                <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer inline-flex items-center justify-between gap-2" onclick={() => navigateToRoute('oqrs-manage')}>
                  <span>OQRS requests</span>
                  {#if oqrsOpenCount > 0}
                    <span class="inline-flex items-center justify-center min-w-[1.25rem] h-5 px-1.5 rounded-full text-[11px] mono font-semibold tabular-nums bg-worked-bg text-worked border border-worked/30">
                      {oqrsOpenCount}
                    </span>
                  {/if}
                </button>
              {/if}
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('import-export', { importTab: 'adif' })}>ADIF import &amp; export</button>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('import-export', { importTab: 'simplefle' })}>SimpleFLE import</button>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('zone-checker')}>Zone Checker</button>
            </div>

            <div class="flex flex-col gap-1">
              <div class="px-2 text-xs font-semibold text-muted">Analytics</div>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('statistics')}>Statistics</button>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('maps', { mapMode: 'qso' })}>QSO map</button>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('maps', { mapMode: 'grid' })}>Gridsquare map</button>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm font-medium text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('awards', { awardProgram: 'DXCC' })}>Awards overview</button>
              <div class="grid grid-cols-3 gap-1 pt-0.5">
                {#each CORE_AWARD_SHORTCUTS as program (program.code)}
                  <button
                    type="button"
                    class="text-left px-2 py-1 rounded-md text-xs text-muted hover:text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer"
                    onclick={() => navigateToRoute('awards', { awardProgram: program.code })}
                  >
                    {program.label}
                  </button>
                {/each}
              </div>
            </div>

            <div class="flex flex-col gap-1">
              <div class="px-2 text-xs font-semibold text-muted">On-Air</div>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('satellites')}>Satellites &amp; passes</button>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('dxpeditions')}>DXpeditions</button>
              <button type="button" class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer" onclick={() => navigateToRoute('contests')}>Contests</button>
            </div>

            {#if currentUser?.is_admin}
              <div class="flex flex-col gap-1">
                <div class="px-2 text-xs font-semibold text-muted">Admin</div>
                <button
                  type="button"
                  class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer"
                  onclick={() => {
                    adminInitialTab = 'general';
                    navigateToRoute('admin');
                  }}
                >
                  Application settings
                </button>
                <button
                  type="button"
                  class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer"
                  onclick={() => navigateToRoute('system-tasks')}
                >
                  System tasks
                </button>
              </div>
            {/if}
          </div>

          <div class="flex flex-col gap-1 pt-2 border-t border-border-muted">
            <div class="px-2 text-xs font-semibold text-muted">
              {operatorDisplayName}
              {#if operatorDisplayName !== operatorCallsign}
                <span class="mono ml-1">{operatorCallsign}</span>
              {/if}
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-1">
              {#each OPERATOR_MENU_GROUPS.flat() as item (item.tab)}
                <button
                  type="button"
                  class="text-left px-2 py-1.5 rounded-md text-sm text-ink hover:bg-subtle border-0 bg-transparent cursor-pointer"
                  onclick={() => navigateToRoute('settings', { settingsTab: item.tab })}
                >
                  {item.label}
                </button>
              {/each}
            </div>
            <button
              type="button"
              class="mt-1 text-left px-2 py-1.5 rounded-md text-sm text-alert hover:bg-alert-bg border-0 bg-transparent cursor-pointer"
              onclick={handleSignOut}
            >
              Sign out
            </button>
          </div>
        </nav>
      {/if}
    </header>

    <main id="main-content" class="max-w-[1440px] mx-auto w-full px-4 lg:px-6 py-5 flex-1 flex flex-col gap-5">

      {#if currentRoute === 'dashboard'}
        <Dashboard
          {activeLogbook}
          {activeLocation}
          onNavigate={navigateToRoute}
          tileUrl={mapTileUrl}
          attribution={mapAttribution}
          subdomains={mapSubdomains}
          {displayPrefs}
        />
      {:else if currentRoute === 'log-qso'}
        <LogQSO
          {activeLogbook}
          {activeLocation}
          {activeRadio}
          stationLocations={activeStationLocations}
          {operatorCallsign}
          demoMode={isDemoMode}
          {displayPrefs}
          {enabledModes}
          tileUrl={mapTileUrl}
          attribution={mapAttribution}
          subdomains={mapSubdomains}
        />
      {:else if currentRoute === 'logbook'}
        <Logbook
          {activeLogbook}
          {activeLocation}
          {logbooks}
          onRefresh={loadSessionContext}
          initialSearch={logbookInitialSearch}
          initialQslFilter={logbookInitialQslFilter}
          navigationNonce={navNonce}
          {displayPrefs}
          {enabledModes}
          {enableDcl}
        />
      {:else if currentRoute === 'oqrs-manage' && canManageOQRS}
        <OQRS
          logbook={activeLogbook}
          onCountChange={(nextCount) => {
            oqrsOpenCount = Number(nextCount) || 0;
          }}
        />
      {:else if currentRoute === 'maps'}
        <Maps
          {activeLogbook}
          {activeLocation}
          {logbooks}
          stationLocations={stationLocations}
          {stationCallsigns}
          tileUrl={mapTileUrl}
          attribution={mapAttribution}
          subdomains={mapSubdomains}
          {displayPrefs}
          initialMode={mapInitialMode}
          navigationNonce={navNonce}
        />
      {:else if currentRoute === 'statistics'}
        <Statistics {activeLogbook} {displayPrefs} />
      {:else if currentRoute === 'awards'}
        <Awards
          {activeLogbook}
          bind:personalScope={awardsPersonalScope}
          initialProgram={awardsInitialProgram}
          navigationNonce={navNonce}
          {displayPrefs}
        />
      {:else if currentRoute === 'satellites'}
        <Satellites {activeLogbook} demoMode={isDemoMode} onNavigate={navigateToRoute} />
      {:else if currentRoute === 'dxpeditions'}
        <DXpeditions {displayPrefs} onNavigate={navigateToRoute} />
      {:else if currentRoute === 'contests'}
        <Contests {displayPrefs} onNavigate={navigateToRoute} />
      {:else if currentRoute === 'zone-checker'}
        <ZoneChecker
          {logbooks}
          {activeLogbook}
          locations={stationLocations}
          {displayPrefs}
          onNavigate={navigateToRoute}
        />
      {:else if currentRoute === 'import-export'}
        <ImportExport
          {activeLogbook}
          {activeLocation}
          stationLocations={activeStationLocations}
          allStationLocations={stationLocations}
          {stationCallsigns}
          {logbooks}
          initialTab={importInitialTab}
          navigationNonce={navNonce}
          {displayPrefs}
          onNavigate={navigateToRoute}
        />
      {:else if currentRoute === 'settings'}
        <Settings
          {bootstrap}
          {activeLogbook}
          onRefresh={loadSessionContext}
          initialTab={settingsInitialTab}
          navigationNonce={navNonce}
          {displayPrefs}
        />
      {:else if currentRoute === 'admin'}
        <Admin
          initialTab={adminInitialTab}
          {navNonce}
          currentUserId={currentUser?.id || ''}
          onSettingsUpdated={loadSessionContext}
          {displayPrefs}
        />
      {:else if currentRoute === 'system-tasks'}
        <Admin
          initialTab="tasks"
          {navNonce}
          currentUserId={currentUser?.id || ''}
          onSettingsUpdated={loadSessionContext}
          {displayPrefs}
        />
      {:else}
        <Dashboard
          {activeLogbook}
          {activeLocation}
          onNavigate={navigateToRoute}
          tileUrl={mapTileUrl}
          attribution={mapAttribution}
          subdomains={mapSubdomains}
          {displayPrefs}
        />
      {/if}
    </main>
  {/if}
</div>
