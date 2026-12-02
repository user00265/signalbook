const UNTRUSTED_PROXY_HEADER = 'x-signalbook-untrusted-proxy';
const DEFAULT_PROXY_DOCS_URL = '/documentation/reverse-proxy.md';

const proxyListeners = new Set();
const unauthorizedListeners = new Set();
let proxyWarningState = {
  detected: false,
  docsUrl: DEFAULT_PROXY_DOCS_URL
};

function isAuthLifecyclePath(url) {
  return (
    url.startsWith('/api/auth/login') ||
    url.startsWith('/api/auth/logout') ||
    url.startsWith('/api/setup') ||
    url.startsWith('/api/setup/status')
  );
}

function notifyUnauthorized(message) {
  for (const listener of unauthorizedListeners) {
    listener(message);
  }
}

export function subscribeUnauthorized(listener) {
  unauthorizedListeners.add(listener);
  return () => {
    unauthorizedListeners.delete(listener);
  };
}

function notifyProxyWarning(detected, docsUrl = DEFAULT_PROXY_DOCS_URL) {
  if (!detected && !proxyWarningState.detected) {
    return;
  }
  const nextDetected = proxyWarningState.detected || Boolean(detected);
  const nextDocs = docsUrl || proxyWarningState.docsUrl || DEFAULT_PROXY_DOCS_URL;
  if (
    nextDetected === proxyWarningState.detected &&
    nextDocs === proxyWarningState.docsUrl
  ) {
    return;
  }
  proxyWarningState = { detected: nextDetected, docsUrl: nextDocs };
  for (const listener of proxyListeners) {
    listener(proxyWarningState);
  }
}

export function subscribeProxyWarning(listener) {
  proxyListeners.add(listener);
  listener(proxyWarningState);
  return () => {
    proxyListeners.delete(listener);
  };
}

export function getProxyWarning() {
  return proxyWarningState;
}

export class ApiError extends Error {
  constructor(message, { status = 0, code = '', details = null, data = details } = {}) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
    this.data = data;
  }
}

function defaultErrorMessage(status) {
  if (status === 401) {
    return 'Your session has expired. Sign in again to continue.';
  }
  if (status === 403) {
    return 'You do not have permission to perform this action.';
  }
  if (status === 404) {
    return 'The requested resource could not be found.';
  }
  if (status === 429) {
    return 'Too many requests were sent. Wait a moment and try again.';
  }
  if (status >= 500) {
    return 'The server encountered an error. Try again or check the server logs.';
  }
  return 'The request could not be completed. Check your input and try again.';
}

async function parseResponseBody(res) {
  const contentType = res.headers.get('content-type') || '';
  if (res.status === 204) {
    return null;
  }
  if (contentType.includes('application/json')) {
    try {
      return await res.json();
    } catch {
      return null;
    }
  }
  const text = await res.text();
  return text || null;
}

export async function apiRequest(path, options = {}) {
  const {
    method = 'GET',
    body,
    headers = {},
    signal,
    query,
    publicRequest = false,
    suppressUnauthorized = false
  } = options;

  let url = path.startsWith('/api') ? path : `/api${path.startsWith('/') ? path : `/${path}`}`;
  const isPublic = publicRequest || url.startsWith('/api/public/');
  if (query && typeof query === 'object') {
    const params = new URLSearchParams();
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== null && value !== '') {
        params.set(key, String(value));
      }
    }
    const qs = params.toString();
    if (qs) {
      url += (url.includes('?') ? '&' : '?') + qs;
    }
  }

  const reqHeaders = new Headers(headers);
  reqHeaders.set('Accept', 'application/json');

  let reqBody = body;
  const isFormData = typeof FormData !== 'undefined' && body instanceof FormData;
  if (body !== undefined && body !== null && !isFormData && typeof body === 'object') {
    reqHeaders.set('Content-Type', 'application/json');
    reqBody = JSON.stringify(body);
  }

  let fetchSignal = signal;
  let usedDefaultTimeout = false;
  if (!fetchSignal && typeof AbortSignal !== 'undefined' && typeof AbortSignal.timeout === 'function') {
    fetchSignal = AbortSignal.timeout(30000);
    usedDefaultTimeout = true;
  }

  let response;
  try {
    response = await fetch(url, {
      method,
      credentials: isPublic ? 'omit' : 'same-origin',
      headers: reqHeaders,
      body: method === 'GET' || method === 'HEAD' ? undefined : reqBody,
      signal: fetchSignal
    });
  } catch (err) {
    if (err?.name === 'TimeoutError' || (usedDefaultTimeout && err?.name === 'AbortError')) {
      throw new ApiError(
        'The request timed out waiting for the Signal Book server. Try again.',
        { status: 0, code: 'timeout' }
      );
    }
    if (err?.name === 'AbortError') {
      throw err;
    }
    throw new ApiError(
      'Unable to reach the Signal Book server. Check your network connection and try again.',
      { status: 0, code: 'network_error' }
    );
  }

  if (response.headers.get(UNTRUSTED_PROXY_HEADER) === '1') {
    notifyProxyWarning(true);
  }

  const data = await parseResponseBody(response);

  if (data && typeof data === 'object' && data.untrusted_proxy_warning) {
    notifyProxyWarning(true, data.docs_url || DEFAULT_PROXY_DOCS_URL);
  }

  if (!response.ok) {
    const serverMessage =
      data && typeof data === 'object' && typeof data.error === 'string' && data.error.trim()
        ? data.error.trim()
        : '';
    const message = serverMessage || defaultErrorMessage(response.status);
    if (response.status === 401 && !suppressUnauthorized && !isPublic && !isAuthLifecyclePath(url)) {
      notifyUnauthorized(message);
    }
    throw new ApiError(message, {
      status: response.status,
      code: data && typeof data === 'object' && typeof data.code === 'string' ? data.code : '',
      details: data,
      data
    });
  }

  return data;
}

export const api = {
  get: (path, options = {}) => apiRequest(path, { ...options, method: 'GET' }),
  post: (path, body, options = {}) => apiRequest(path, { ...options, method: 'POST', body }),
  put: (path, body, options = {}) => apiRequest(path, { ...options, method: 'PUT', body }),
  patch: (path, body, options = {}) => apiRequest(path, { ...options, method: 'PATCH', body }),
  delete: (path, options = {}) => apiRequest(path, { ...options, method: 'DELETE' })
};
