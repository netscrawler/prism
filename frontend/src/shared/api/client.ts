import { client } from './generated/client.gen';
import { apiError } from './errors';

const csrfHeader = 'X-CSRF-Token';
let csrfToken = (): string | null => null;

/** Подключается из app. При смене сессии читаем токен заново для каждого запроса. */
export function setCsrfProvider(readToken: () => string | null): void {
  csrfToken = readToken;
}

export type AccessFailure = {
  code?: string;
  method?: string;
  path: string;
  message: string;
  requestId?: string;
  handledLocally: boolean;
};

type SessionObserver = {
  getVersion: () => number;
  reject: (version: number, status: number, failure: AccessFailure) => void;
};

let observer: SessionObserver | undefined;
const requestScope = new WeakMap<Request, { observer: SessionObserver; version: number }>();

export function setSessionObserver(next?: SessionObserver): void {
  observer = next;
}

client.setConfig({ baseUrl: location.origin, credentials: 'same-origin', redirect: 'error' });

function needsCsrf(method: string, pathname: string): boolean {
  if (method === 'GET') return /^\/api\/v1\/reports\/[^/]+\/params\/[^/]+\/options$/.test(pathname);
  if (method === 'POST' && pathname === '/api/v1/auth/login') return false;
  return !['HEAD', 'OPTIONS', 'TRACE'].includes(method);
}

client.interceptors.request.use((request, options) => {
  const url = new URL(request.url);
  if (
    options.baseUrl !== location.origin ||
    url.origin !== location.origin ||
    !url.pathname.startsWith('/api/v1/') ||
    request.redirect !== 'error' ||
    request.credentials !== 'same-origin'
  ) {
    throw new Error('Запрос за пределами API кабинета запрещён');
  }

  request.headers.delete('Authorization');
  const token = needsCsrf(request.method, url.pathname) ? csrfToken() : null;
  if (token) request.headers.set(csrfHeader, token);
  else request.headers.delete(csrfHeader);

  if (
    observer &&
    !url.pathname.startsWith('/api/v1/public/') &&
    ![
      '/api/v1/openapi.yaml',
      '/api/v1/auth/login',
      '/api/v1/auth/logout',
      '/api/v1/auth/me',
    ].includes(url.pathname)
  ) {
    requestScope.set(request, { observer, version: observer.getVersion() });
  }

  // Артефакты text/csv и text/html тоже скачиваются файлом.
  if (options.url === '/api/v1/runs/{id}/artifacts/{artifact_id}') {
    options.parseAs = 'blob';
  }
  if (options.url === '/api/v1/openapi.yaml') options.parseAs = 'text';
  return request;
});

client.interceptors.error.use((error, response, request) => {
  const status = response?.status;
  if (!request || request.signal.aborted || (status !== 401 && status !== 403)) return error;
  const scope = requestScope.get(request);
  if (!scope || scope.observer !== observer) return error;

  const path = new URL(request.url).pathname;
  const password = path === '/api/v1/auth/password';
  const detail = apiError({ error, response });
  if (password && status === 401 && detail.error === 'invalid_credentials') return error;

  const verify = () => {
    if (scope.observer === observer && !request.signal.aborted)
      scope.observer.reject(scope.version, status, {
        path,
        method: request.method,
        message: detail.message,
        ...(detail.error === 'csrf_failed' ? { code: detail.error } : {}),
        requestId: detail.requestId ?? undefined,
        handledLocally: password,
      });
  };

  // Сначала Query должен сохранить отказ чтения, иначе отмена при перепроверке сотрёт ошибку.
  if (request.method === 'GET') setTimeout(verify, 0);
  else verify();
  return error;
});

client.interceptors.response.use((response, _request, options) => {
  if (options.url === '/api/v1/public/report/{token}') {
    const type = response.headers.get('Content-Type') ?? '';
    const disposition = response.headers.get('Content-Disposition') ?? '';
    options.parseAs =
      /^text\/html\b/i.test(type) && !/^attachment\b/i.test(disposition) ? 'text' : 'blob';
  }
  return response;
});

/** При смене фильтра вызывайте без offset, после удаления передайте новый total. */
export function pageParams(page: { limit?: number; offset?: number } = {}, total?: number) {
  const { limit = 50, offset = 0 } = page;
  const size = Number.isSafeInteger(limit) ? Math.min(200, Math.max(1, limit)) : 50;
  const start = Number.isSafeInteger(offset) ? Math.max(0, offset) : 0;
  if (total !== undefined && start >= total) {
    return { limit: size, offset: Math.max(0, Math.ceil(total / size) - 1) * size };
  }
  return { limit: size, offset: start };
}
