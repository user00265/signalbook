<script>
  import { api, ApiError, subscribeProxyWarning } from './lib/api.js';
  import ProxyWarningBanner from './lib/components/ProxyWarningBanner.svelte';
  import StateBox from './lib/components/StateBox.svelte';
  import StatusBadge from './lib/components/StatusBadge.svelte';
  import Awards from './pages/Awards.svelte';
  import Dashboard from './pages/Dashboard.svelte';
  import ImportExport from './pages/ImportExport.svelte';
  import LogQSO from './pages/LogQSO.svelte';
  import Logbook from './pages/Logbook.svelte';
  import Maps from './pages/Maps.svelte';
  import Satellites from './pages/Satellites.svelte';
  import Settings from './pages/Settings.svelte';
  import Statistics from './pages/Statistics.svelte';
  import SystemTasks from './pages/SystemTasks.svelte';

  const NAV_GROUPS = [
    {
      label: 'Station',
      items: [
        { id: 'dashboard', path: '/', label: 'Dashboard', description: 'Recent contacts, band summary, and live solar conditions.' },
        { id: 'log-qso', path: '/log-qso', label: 'Log QSO', description: 'Record a new contact with mode-aware signal reports.' },
        { id: 'logbook', path: '/logbook', label: 'Logbook', description: 'Search, filter, edit, and manage QSL status for logged contacts.' }
      ]
    },
    {
      label: 'Analysis',
      items: [
        { id: 'maps', path: '/maps', label: 'Maps', description: 'Great-circle QSO paths and worked or confirmed Maidenhead grids.' },
        { id: 'statistics', path: '/statistics', label: 'Statistics', description: 'Contact totals by band, mode, year, and DXCC entity.' },
        { id: 'awards', path: '/awards', label: 'Awards', description: 'Progress toward DXCC, WAS, VUCC, IOTA, SOTA, POTA, and other awards.' },
        { id: 'satellites', path: '/satellites', label: 'Satellites', description: 'Pass predictions, TLE freshness, and AMSAT transponder reports.' }
      ]
    },
    {
      label: 'Operations',
      items: [
        { id: 'import-export', path: '/import-export', label: 'Import & Export', description: 'ADIF and SimpleFLE imports, exports, and QSL card batches.' },
        { id: 'settings', path: '/settings', label: 'Settings', description: 'Callsigns, station locations, logbook members, and sync providers.' },
        { id: 'system-tasks', path: '/system-tasks', label: 'System Tasks', description: 'Live frontend and worker instances, schedules, and background jobs.' }
      ]
    }
  ];

  const ALL_ROUTES = NAV_GROUPS.flatMap((group) => group.items);
  const THEME_STORAGE_KEY = 'signalbook-theme';

  function routeFromPath(pathname) {
    const clean = pathname === '/' ? '/' : pathname.replace(/\/+$/, '');
    const match = ALL_ROUTES.find((item) => item.path === clean);
    return match ? match.id : 'dashboard';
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
  let currentRoute = $state(typeof window !== 'undefined' ? routeFromPath(window.location.pathname) : 'dashboard');
  let mobileNavOpen = $state(false);
  let utcNow = $state(formatUtcNow(new Date()));

  let proxyWarning = $state({ detected: false, docsUrl: 'documentation/reverse-proxy.md' });
  let appVersion = $state('');

  let authStatus = $state('checking'); // 'checking' | 'unauthenticated' | 'authenticated'
  let needsSetup = $state(false);
  let oidcEnabled = $state(false);
  let oidcDisplayName = $state('Single sign-on');
  let currentUser = $state(null);
  let bootstrap = $state(null);
  let logbooks = $state([]);
  let stationLocations = $state([]);
  let activeLogbookId = $state('');
  let awardsPersonalScope = $state(false);

  // Login & First-Run Setup form state
  let authTab = $state('login'); // 'login' | 'setup'
  let authSubmitting = $state(false);
  let authError = $state('');
  let authNotice = $state('');

  let loginUsername = $state('');
  let loginPassword = $state('');

  let setupUsername = $state('');
  let setupCallsign = $state('');
  let setupEmail = $state('');
  let setupPassword = $state('');
  let setupConfirmPassword = $state('');

  let activeRouteMeta = $derived(
    ALL_ROUTES.find((item) => item.id === currentRoute) || ALL_ROUTES[0]
  );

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

  let operatorCallsign = $derived(
    currentUser?.active_callsign ||
      currentUser?.callsign ||
      bootstrap?.user?.active_callsign ||
      bootstrap?.operator?.callsign ||
      ''
  );

  $effect(() => {
    document.documentElement.dataset.theme = theme;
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
    const timer = window.setInterval(() => {
      utcNow = formatUtcNow(new Date());
    }, 1000);
    return () => window.clearInterval(timer);
  });

  $effect(() => {
    function handlePopState() {
      currentRoute = routeFromPath(window.location.pathname);
      mobileNavOpen = false;
    }
    window.addEventListener('popstate', handlePopState);
    return () => window.removeEventListener('popstate', handlePopState);
  });

  $effect(() => {
    bootstrapSession();
  });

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
      default_location_id: entry.default_location_id || (defaultLoc ? defaultLoc.id : '')
    };
  }

  function applyMe(data) {
    if (!data || typeof data !== 'object') return;
    const rawLogbooks = Array.isArray(data.logbooks) ? data.logbooks : [];
    const normalizedLogbooks = rawLogbooks.map(normalizeLogbookEntry).filter(Boolean);
    const allLocations = normalizedLogbooks.flatMap((lb) => lb.locations || []);
    const user = data.user || null;
    const callsigns = Array.isArray(data.callsigns) ? data.callsigns : [];

    bootstrap = {
      user,
      callsigns,
      logbooks: normalizedLogbooks,
      locations: allLocations,
      station_locations: allLocations,
      untrusted_proxy_warning: Boolean(data.untrusted_proxy_warning),
      docs_url: data.docs_url || proxyWarning.docsUrl
    };
    currentUser = user;
    logbooks = normalizedLogbooks;
    stationLocations = allLocations;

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
    const rawLogbooks = Array.isArray(data.logbooks) ? data.logbooks : [];
    const normalizedLogbooks = rawLogbooks.map(normalizeLogbookEntry).filter(Boolean);
    const allLocations = Array.isArray(data.station_locations)
      ? data.station_locations
      : Array.isArray(data.locations)
        ? data.locations
        : [];
    const user = data.user || data.operator || null;

    bootstrap = {
      ...data,
      user,
      callsigns: Array.isArray(data.callsigns) ? data.callsigns : [],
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
      if (setupResult.value?.needs_setup === true) {
        needsSetup = true;
        authTab = 'setup';
      } else {
        needsSetup = false;
      }
      oidcEnabled = setupResult.value?.oidc_enabled === true;
      if (typeof setupResult.value?.oidc_display_name === 'string' && setupResult.value.oidc_display_name.trim()) {
        oidcDisplayName = setupResult.value.oidc_display_name.trim();
      }
    } else {
      needsSetup = false;
      oidcEnabled = false;
    }

    const ok = await loadSessionContext();
    authStatus = ok ? 'authenticated' : 'unauthenticated';
  }

  function navigate(event, route) {
    if (event) {
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) {
        return;
      }
      event.preventDefault();
    }
    if (window.location.pathname !== route.path) {
      window.history.pushState({}, '', route.path);
    }
    currentRoute = route.id;
    mobileNavOpen = false;
  }

  function navigateById(routeId) {
    const target = ALL_ROUTES.find((item) => item.id === routeId);
    if (target) {
      navigate(null, target);
    }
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
    const callsign = setupCallsign.trim().toUpperCase();
    const email = setupEmail.trim();

    if (!username || !email || !callsign || !setupPassword) {
      authError = 'Enter a username, email, active callsign, and password to initialize this instance.';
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
        password: setupPassword,
        callsign
      });
      currentUser = res?.user || { username, email, active_callsign: callsign };
      needsSetup = false;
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

  async function handleSignOut() {
    try {
      await api.post('/auth/logout');
    } catch {
      // Clear local session view even if the server session already expired.
    }
    currentUser = null;
    bootstrap = null;
    logbooks = [];
    stationLocations = [];
    activeLogbookId = '';
    authStatus = 'unauthenticated';
    authNotice = 'You have been signed out.';
  }
</script>

<div class="app-frame">
  <a class="skip-link" href="#main-content">Skip to main content</a>

  <ProxyWarningBanner visible={proxyWarning.detected} docsUrl={proxyWarning.docsUrl} />

  {#if authStatus === 'checking'}
    <main id="main-content" class="page-content" style="max-width: 560px; justify-content: center;">
      <StateBox
        state="loading"
        title="Connecting to Signal Book"
        message="Checking your active session and station configuration."
      />
    </main>
  {:else if authStatus === 'unauthenticated'}
    <header class="auth-topbar">
      <div class="brand-link">
        <span class="brand-mark" aria-hidden="true">
          <svg viewBox="0 0 20 20" width="16" height="16" focusable="false">
            <path
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              d="M10 15.5V10m0 0a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3Zm-3.5-5.5a5 5 0 0 0 0 7m7-7a5 5 0 0 1 0 7M4 3.5a8.5 8.5 0 0 0 0 12m12-12a8.5 8.5 0 0 1 0 12"
            />
          </svg>
        </span>
        <span>Signal Book</span>
      </div>

      <div class="topbar-right">
        <div class="topbar-clock mono" aria-label="Current UTC time">
          <span class="topbar-clock-date muted">{utcNow.date}</span>
          <span>{utcNow.time}</span>
        </div>
        <button
          type="button"
          class="btn btn-sm"
          onclick={toggleTheme}
          aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
        >
          {theme === 'dark' ? 'Light theme' : 'Dark theme'}
        </button>
      </div>
    </header>

    <main id="main-content" class="auth-shell">
      <section class="auth-brief" aria-label="About Signal Book">
        <h1>Amateur radio logbook built for multi-station operation</h1>
        <p>
          Log contacts in UTC, track paper and electronic QSL confirmations, monitor solar
          conditions, and coordinate club or portable logbooks from one instance.
        </p>

        <ul class="auth-meta-list">
          <li>
            <span class="muted">Station clock</span>
            <span class="mono">{utcNow.date} {utcNow.time}</span>
          </li>
          <li>
            <span class="muted">ADIF target</span>
            <span class="mono">3.1.8</span>
          </li>
          {#if appVersion}
            <li>
              <span class="muted">Server version</span>
              <span class="mono">{appVersion}</span>
            </li>
          {/if}
        </ul>
      </section>

      <section class="card" aria-label="Account access">
        <div class="card-header" style="padding-bottom: 0; border-bottom: none;">
          <div class="tabs" role="tablist" aria-label="Authentication mode" style="width: 100%;">
            <button
              type="button"
              role="tab"
              id="tab-login"
              class="tab-btn"
              aria-selected={authTab === 'login'}
              aria-controls="panel-login"
              onclick={() => {
                authTab = 'login';
                authError = '';
              }}
            >
              Sign in
            </button>
            <button
              type="button"
              role="tab"
              id="tab-setup"
              class="tab-btn"
              aria-selected={authTab === 'setup'}
              aria-controls="panel-setup"
              onclick={() => {
                authTab = 'setup';
                authError = '';
              }}
            >
              First-run setup
            </button>
          </div>
        </div>

        <div class="card-body">
          {#if authNotice}
            <div class="alert alert-info" role="status" style="margin-bottom: var(--space-4);">
              <p>{authNotice}</p>
            </div>
          {/if}

          {#if authError}
            <div class="alert alert-error" role="alert" style="margin-bottom: var(--space-4);">
              <p>{authError}</p>
            </div>
          {/if}

          {#if authTab === 'login'}
            <div id="panel-login" role="tabpanel" aria-labelledby="tab-login">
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

                <button type="submit" class="btn btn-primary" disabled={authSubmitting}>
                  {authSubmitting ? 'Signing in...' : 'Sign in'}
                </button>
              </form>

              {#if oidcEnabled}
                <div class="oidc-divider" role="separator">
                  <span>or</span>
                </div>
                <a href="/api/auth/oidc/login" class="btn oidc-login-btn">
                  Sign in with {oidcDisplayName}
                </a>
              {/if}
            </div>
          {:else}
            <div id="panel-setup" role="tabpanel" aria-labelledby="tab-setup">
              <form class="form-grid" onsubmit={handleSetupSubmit} novalidate>
                <p class="field-hint">
                  Create the first administrator account. Once an administrator exists, this setup
                  endpoint closes automatically.
                </p>

                <div class="form-row">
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
                    <label for="setup-callsign">Active callsign</label>
                    <input
                      id="setup-callsign"
                      name="callsign"
                      type="text"
                      class="input mono"
                      placeholder="W1AW"
                      bind:value={setupCallsign}
                      required
                    />
                  </div>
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

                <button type="submit" class="btn btn-primary" disabled={authSubmitting}>
                  {authSubmitting ? 'Creating administrator...' : 'Create administrator account'}
                </button>
              </form>
            </div>
          {/if}
        </div>
      </section>
    </main>
  {:else}
    <div class="app-shell">
      <div
        class="sidebar-backdrop"
        class:open={mobileNavOpen}
        aria-hidden="true"
        onclick={() => (mobileNavOpen = false)}
      ></div>

      <aside class="sidebar" class:open={mobileNavOpen} aria-label="Primary navigation">
        <div class="sidebar-brand">
          <a
            href="/"
            class="brand-link"
            onclick={(e) => navigate(e, ALL_ROUTES[0])}
          >
            <span class="brand-mark" aria-hidden="true">
              <svg viewBox="0 0 20 20" width="16" height="16" focusable="false">
                <path
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.8"
                  stroke-linecap="round"
                  d="M10 15.5V10m0 0a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3Zm-3.5-5.5a5 5 0 0 0 0 7m7-7a5 5 0 0 1 0 7M4 3.5a8.5 8.5 0 0 0 0 12m12-12a8.5 8.5 0 0 1 0 12"
                />
              </svg>
            </span>
            <span>Signal Book</span>
          </a>

          <button
            type="button"
            class="btn btn-ghost btn-icon sidebar-close-btn"
            aria-label="Close navigation menu"
            onclick={() => (mobileNavOpen = false)}
          >
            <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
              <path
                fill="currentColor"
                d="M3.72 3.72a.75.75 0 0 1 1.06 0L8 6.94l3.22-3.22a.75.75 0 1 1 1.06 1.06L9.06 8l3.22 3.22a.75.75 0 1 1-1.06 1.06L8 9.06l-3.22 3.22a.75.75 0 0 1-1.06-1.06L6.94 8 3.72 4.78a.75.75 0 0 1 0-1.06Z"
              />
            </svg>
          </button>
        </div>

        <nav class="sidebar-nav" aria-label="Main sections">
          {#each NAV_GROUPS as group}
            <div class="nav-group">
              <span class="nav-group-label">{group.label}</span>
              {#each group.items as item}
                <a
                  href={item.path}
                  class="nav-item"
                  aria-current={currentRoute === item.id ? 'page' : undefined}
                  onclick={(e) => navigate(e, item)}
                >
                  <span>{item.label}</span>
                </a>
              {/each}
            </div>
          {/each}
        </nav>

        <div class="sidebar-footer">
          {#if currentUser}
            <div>
              Operator
              <strong class="callsign">{currentUser.active_callsign || currentUser.callsign || currentUser.username}</strong>
            </div>
          {/if}
          {#if appVersion}
            <div class="mono">Version {appVersion}</div>
          {/if}
        </div>
      </aside>

      <div class="main-column">
        <header class="topbar">
          <div class="topbar-left">
            <button
              type="button"
              class="btn btn-icon mobile-menu-btn"
              aria-label="Open navigation menu"
              aria-expanded={mobileNavOpen}
              onclick={() => (mobileNavOpen = !mobileNavOpen)}
            >
              <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
                <path
                  fill="currentColor"
                  d="M1 2.75A.75.75 0 0 1 1.75 2h12.5a.75.75 0 0 1 0 1.5H1.75A.75.75 0 0 1 1 2.75Zm0 5A.75.75 0 0 1 1.75 7h12.5a.75.75 0 0 1 0 1.5H1.75A.75.75 0 0 1 1 7.75ZM1.75 12h12.5a.75.75 0 0 1 0 1.5H1.75a.75.75 0 0 1 0-1.5Z"
                />
              </svg>
            </button>

            <div class="topbar-clock mono" aria-label="Current UTC time">
              <span class="topbar-clock-date muted">{utcNow.date}</span>
              <span>{utcNow.time}</span>
            </div>
          </div>

          <div class="topbar-right">
            <div class="logbook-picker">
              <label for="active-logbook-select" class="sr-only">Active logbook</label>
              <select
                id="active-logbook-select"
                class="select"
                bind:value={activeLogbookId}
                disabled={logbooks.length === 0}
              >
                {#if logbooks.length === 0}
                  <option value="">All personal logbooks</option>
                {:else}
                  {#each logbooks as lb}
                    <option value={String(lb.id)}>
                      {lb.name} ({lb.callsign})
                    </option>
                  {/each}
                {/if}
              </select>
            </div>

            <button
              type="button"
              class="btn btn-sm"
              onclick={toggleTheme}
              aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            >
              {theme === 'dark' ? 'Light' : 'Dark'}
            </button>

            <button type="button" class="btn btn-sm" onclick={handleSignOut}>
              Sign out
            </button>
          </div>
        </header>

        <main id="main-content" class="page-content">
          <div class="page-header">
            <div>
              <h1>{activeRouteMeta.label}</h1>
              <p>{activeRouteMeta.description}</p>
            </div>
            {#if activeLogbook}
              <StatusBadge
                variant="confirmed"
                label={`${activeLogbook.callsign} logbook`}
              />
            {/if}
          </div>

          {#if currentRoute === 'dashboard'}
            <Dashboard {activeLogbook} onNavigate={navigateById} />
          {:else if currentRoute === 'log-qso'}
            <LogQSO {activeLogbook} stationLocations={activeStationLocations} {operatorCallsign} />
          {:else if currentRoute === 'logbook'}
            <Logbook {activeLogbook} />
          {:else if currentRoute === 'maps'}
            <Maps {activeLogbook} />
          {:else if currentRoute === 'statistics'}
            <Statistics {activeLogbook} />
          {:else if currentRoute === 'awards'}
            <Awards {activeLogbook} bind:personalScope={awardsPersonalScope} />
          {:else if currentRoute === 'satellites'}
            <Satellites {activeLogbook} />
          {:else if currentRoute === 'import-export'}
            <ImportExport {activeLogbook} stationLocations={activeStationLocations} />
          {:else if currentRoute === 'settings'}
            <Settings {bootstrap} {activeLogbook} onRefresh={loadSessionContext} />
          {:else if currentRoute === 'system-tasks'}
            <SystemTasks />
          {:else}
            <Dashboard {activeLogbook} onNavigate={navigateById} />
          {/if}
        </main>
      </div>
    </div>
  {/if}
</div>

<style>
  .oidc-divider {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    margin: var(--space-4) 0;
    color: var(--text-secondary);
    font-size: 0.8125rem;
  }

  .oidc-divider::before,
  .oidc-divider::after {
    content: '';
    flex: 1;
    height: 1px;
    background-color: var(--border-muted);
  }

  .oidc-login-btn {
    width: 100%;
    justify-content: center;
    text-decoration: none;
  }
</style>
