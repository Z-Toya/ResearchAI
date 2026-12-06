import { useUiStore } from '@/stores/useUiStore';
import { API_ERROR_CODES, ApiError, type ApiEnvelope } from '@/types/api';

const SESSION_TOKEN_KEY = 'research_ai_token';
let memoryToken: string | null = null;
let unauthorizedHandler: (() => void) | null = null;

export function setUnauthorizedHandler(handler: () => void): void {
  unauthorizedHandler = handler;
}

export function getToken(): string | null {
  if (memoryToken) return memoryToken;
  if (typeof window !== 'undefined') {
    try {
      const stored = window.sessionStorage.getItem(SESSION_TOKEN_KEY);
      if (stored) {
        memoryToken = stored;
        return stored;
      }
    } catch {
      // sessionStorage unavailable
    }
  }
  return null;
}

export function setToken(token: string): void {
  memoryToken = token;
  if (typeof window !== 'undefined') {
    try {
      window.sessionStorage.setItem(SESSION_TOKEN_KEY, token);
    } catch {
      // ignore storage errors
    }
  }
}

export function clearToken(): void {
  memoryToken = null;
  if (typeof window !== 'undefined') {
    try {
      window.sessionStorage.removeItem(SESSION_TOKEN_KEY);
    } catch {
      // ignore storage errors
    }
  }
}

export function buildApiUrl(path: string): string {
  const base = (import.meta.env.VITE_API_BASE_URL as string | undefined) || '';
  if (!base) return path;
  return `${base.replace(/\/$/, '')}${path}`;
}

export interface ApiFetchOptions extends Omit<RequestInit, 'body'> {
  projectId?: string;
  body?: BodyInit | Record<string, unknown> | unknown[];
  skipEnvelope?: boolean;
}

const IS_JSDOM =
  typeof navigator !== 'undefined' && /jsdom/i.test(navigator.userAgent || '');

export async function apiFetch<T>(path: string, options: ApiFetchOptions = {}): Promise<T> {
  const { projectId, body, headers: customHeaders, signal, ...rest } = options;

  if (signal?.aborted) {
    throw new DOMException('The operation was aborted.', 'AbortError');
  }

  const headers = new Headers(customHeaders);
  const token = getToken();
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (projectId) {
    headers.set('X-Project-ID', projectId);
  }
  if (import.meta.env.VITE_API_MODE !== 'real') {
    headers.set('X-Demo-Role', useUiStore.getState().view_mode);
  }

  let preparedBody: BodyInit | undefined;
  if (body !== undefined) {
    if (
      typeof body === 'string' ||
      body instanceof FormData ||
      body instanceof Blob ||
      body instanceof URLSearchParams ||
      body instanceof ArrayBuffer
    ) {
      preparedBody = body;
    } else {
      headers.set('Content-Type', 'application/json');
      preparedBody = JSON.stringify(body);
    }
  }

  const doFetch = fetch(buildApiUrl(path), {
    ...rest,
    ...(signal && !IS_JSDOM ? { signal } : {}),
    headers,
    body: preparedBody,
  });

  const response =
    signal && IS_JSDOM
      ? await Promise.race([
          doFetch,
          new Promise<never>((_resolve, reject) => {
            signal.addEventListener(
              'abort',
              () => reject(new DOMException('The operation was aborted.', 'AbortError')),
              { once: true },
            );
          }),
        ])
      : await doFetch;

  if (response.status === 204) {
    return undefined as T;
  }

  const contentType = response.headers.get('content-type') || '';
  if (!contentType.includes('application/json')) {
    if (!response.ok) {
      throw new ApiError(response.status, response.status * 100, response.statusText || '请求失败', 'http-raw');
    }
    return undefined as T;
  }

  const json = (await response.json()) as ApiEnvelope<T>;
  const code = typeof json?.code === 'number' ? json.code : response.ok ? 0 : response.status * 100;
  const traceId = json?.trace_id || 'req-unknown';
  const message = json?.message || (response.ok ? 'ok' : '请求失败');

  if (!response.ok || code !== 0) {
    const isAuthEndpoint = path.startsWith('/api/v1/auth/');
    if (!isAuthEndpoint && (response.status === 401 || code === API_ERROR_CODES.UNAUTHORIZED)) {
      clearToken();
      unauthorizedHandler?.();
    }
    if (response.status === 502 || code === API_ERROR_CODES.RAG_UNAVAILABLE) {
      useUiStore.getState().setRagDegraded(true);
    }
    throw new ApiError(response.status, code, message, traceId, json?.data);
  }

  return json.data;
}

export async function apiFetchBlob(
  path: string,
  projectId: string,
  signal?: AbortSignal,
): Promise<Blob> {
  const headers = new Headers();
  const token = getToken();
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  headers.set('X-Project-ID', projectId);

  const response = await fetch(buildApiUrl(path), {
    method: 'GET',
    headers,
    signal,
  });

  if (!response.ok) {
    const contentType = response.headers.get('content-type') || '';
    if (contentType.includes('application/json')) {
      const json = (await response.json()) as ApiEnvelope<unknown>;
      throw new ApiError(
        response.status,
        json.code ?? response.status * 100,
        json.message ?? '文件读取失败',
        json.trace_id ?? 'req-unknown',
        json.data,
      );
    }
    throw new ApiError(response.status, response.status * 100, '文件读取失败', 'req-blob');
  }

  return response.blob();
}
