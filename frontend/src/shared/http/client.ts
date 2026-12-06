import type { ApiEnvelope, ApiErrorPayload, StoredFile } from '../contract/types';
import { getActiveLocale, toAcceptLanguage } from '../i18n/locale';

type HttpMethod = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';

export type QueryParams = Record<string, string | number | boolean | undefined | null>;

export interface RequestOptions {
  params?: QueryParams;
  body?: unknown;
  signal?: AbortSignal;
  timeoutMs?: number;
  skipAuthLogout?: boolean;
  skipAuthHeader?: boolean;
}

const TOKEN_STORAGE_KEY = 'bossdesk.admin.token.v1';
const DEFAULT_TIMEOUT_MS = 30_000;
const UPLOAD_TIMEOUT_MS = 10 * 60_000;

export const AUTH_EXPIRED_EVENT = 'bossdesk:auth-expired';

let authExpiredPending = false;

export const getStoredAuthToken = (): string => {
  if (typeof window === 'undefined') return '';
  try {
    return window.localStorage.getItem(TOKEN_STORAGE_KEY) || '';
  } catch {
    return '';
  }
};

export const setStoredAuthToken = (token: string): void => {
  if (typeof window === 'undefined') return;
  try {
    if (token) {
      window.localStorage.setItem(TOKEN_STORAGE_KEY, token);
    } else {
      window.localStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } catch {
    // Ignore storage quota/restriction errors.
  }
};

export const clearStoredAuthToken = (): void => {
  setStoredAuthToken('');
};

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly detail?: string;
  readonly details?: unknown;

  constructor(status: number, payload?: Partial<ApiErrorPayload> | string) {
    const message =
      typeof payload === 'string'
        ? payload
        : payload?.message || `HTTP ${status}`;
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = typeof payload === 'object' && payload?.code ? payload.code : `HTTP_${status}`;
    this.detail = typeof payload === 'object' ? payload?.detail : undefined;
    this.details = typeof payload === 'object' ? payload?.details : undefined;
  }
}

export const notifyAuthExpired = (): void => {
  clearStoredAuthToken();
  if (authExpiredPending || typeof window === 'undefined') return;
  authExpiredPending = true;
  window.dispatchEvent(new Event(AUTH_EXPIRED_EVENT));
  queueMicrotask(() => {
    authExpiredPending = false;
  });
};

export const buildQueryString = (params?: QueryParams): string => {
  if (!params) return '';
  const search = new URLSearchParams();
  for (const [key, val] of Object.entries(params)) {
    if (val === undefined || val === null || val === '') continue;
    search.set(key, String(val));
  }
  const qs = search.toString();
  return qs ? `?${qs}` : '';
};

export const controlledSignal = (external: AbortSignal | undefined, timeoutMs: number) => {
  const controller = new AbortController();
  const abortFromExternal = () => controller.abort(external?.reason);
  if (external?.aborted) {
    abortFromExternal();
  } else {
    external?.addEventListener('abort', abortFromExternal, { once: true });
  }
  const timer = globalThis.setTimeout(
    () => controller.abort(new DOMException('timeout', 'TimeoutError')),
    Math.max(1, timeoutMs),
  );
  return {
    signal: controller.signal,
    cleanup: () => {
      globalThis.clearTimeout(timer);
      external?.removeEventListener('abort', abortFromExternal);
    },
  };
};

const buildHeaders = (options: { hasJsonBody: boolean; skipAuthHeader?: boolean }): Record<string, string> => {
  const headers: Record<string, string> = {
    'Accept-Language': toAcceptLanguage(getActiveLocale()),
  };
  if (options.hasJsonBody) {
    headers['Content-Type'] = 'application/json';
  }
  if (!options.skipAuthHeader) {
    const token = getStoredAuthToken();
    if (token) {
      headers.Authorization = `Bearer ${token}`;
    }
  }
  return headers;
};

const request = async <T>(method: HttpMethod, url: string, options: RequestOptions = {}): Promise<T> => {
  const fullUrl = `${url}${buildQueryString(options.params)}`;
  const control = controlledSignal(options.signal, options.timeoutMs ?? DEFAULT_TIMEOUT_MS);

  let response: Response;
  try {
    response = await fetch(fullUrl, {
      method,
      signal: control.signal,
      headers: buildHeaders({
        hasJsonBody: options.body !== undefined,
        skipAuthHeader: options.skipAuthHeader,
      }),
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
    });
  } catch (err) {
    if (control.signal.aborted) {
      throw new Error(options.signal?.aborted ? 'Request aborted' : 'Request timeout');
    }
    throw err;
  } finally {
    control.cleanup();
  }

  const contentType = response.headers.get('content-type') || '';
  const isJson = contentType.includes('application/json');

  if (!isJson) {
    const text = await response.text().catch(() => '');
    if (!response.ok) {
      if (response.status === 401 && !options.skipAuthLogout) {
        notifyAuthExpired();
      }
      throw new ApiError(response.status, text || `HTTP ${response.status}`);
    }
    return text as unknown as T;
  }

  const envelope = (await response.json()) as ApiEnvelope<T>;
  if (!response.ok || !envelope.ok) {
    if (response.status === 401 && !options.skipAuthLogout) {
      notifyAuthExpired();
    }
    throw new ApiError(response.status, envelope.error);
  }

  return envelope.data as T;
};

export const http = {
  get: <T>(url: string, params?: QueryParams, options?: Omit<RequestOptions, 'params' | 'body'>) =>
    request<T>('GET', url, { ...options, params }),
  post: <T>(url: string, body?: unknown, options?: Omit<RequestOptions, 'body'>) =>
    request<T>('POST', url, { ...options, body }),
  put: <T>(url: string, body?: unknown, options?: Omit<RequestOptions, 'body'>) =>
    request<T>('PUT', url, { ...options, body }),
  patch: <T>(url: string, body?: unknown, options?: Omit<RequestOptions, 'body'>) =>
    request<T>('PATCH', url, { ...options, body }),
  del: <T>(url: string, params?: QueryParams, options?: Omit<RequestOptions, 'params' | 'body'>) =>
    request<T>('DELETE', url, { ...options, params }),
};

export const uploadFile = async (file: File, options: Pick<RequestOptions, 'signal' | 'timeoutMs'> = {}): Promise<StoredFile> => {
  const form = new FormData();
  form.append('file', file);
  const control = controlledSignal(options.signal, options.timeoutMs ?? UPLOAD_TIMEOUT_MS);

  let response: Response;
  try {
    response = await fetch('/api/v1/files/', {
      method: 'POST',
      signal: control.signal,
      headers: buildHeaders({ hasJsonBody: false }),
      body: form,
    });
  } catch (err) {
    if (control.signal.aborted) {
      throw new Error(options.signal?.aborted ? 'Upload aborted' : 'Upload timeout');
    }
    throw err;
  } finally {
    control.cleanup();
  }

  const envelope = (await response.json().catch(() => null)) as ApiEnvelope<StoredFile> | null;
  if (!response.ok || !envelope?.ok || !envelope.data) {
    if (response.status === 401) {
      notifyAuthExpired();
    }
    throw new ApiError(response.status, envelope?.error);
  }
  return envelope.data;
};

export const downloadAuthenticatedFile = async (fileId: string, fallbackName: string): Promise<void> => {
  const control = controlledSignal(undefined, UPLOAD_TIMEOUT_MS);
  try {
    const response = await fetch(`/api/v1/files/${encodeURIComponent(fileId)}/download`, {
      method: 'GET',
      signal: control.signal,
      headers: buildHeaders({ hasJsonBody: false }),
    });
    if (!response.ok) {
      if (response.status === 401) {
        notifyAuthExpired();
      }
      const errBody = (await response.json().catch(() => null)) as ApiEnvelope<unknown> | null;
      throw new ApiError(response.status, errBody?.error);
    }
    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = fallbackName || fileId;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    URL.revokeObjectURL(url);
  } finally {
    control.cleanup();
  }
};
