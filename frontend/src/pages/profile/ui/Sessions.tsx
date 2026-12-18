import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import { apiError, listSessions, revokeSession, type SessionInfo } from '../../../shared/api';
import { RequestId } from './RequestId';
import styles from './Profile.module.css';

const dateFormat = new Intl.DateTimeFormat('ru-RU', {
  day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', timeZoneName: 'shortOffset',
});
const uncertainMessage = 'Не удалось подтвердить завершение сеанса. Проверьте обновлённый список перед повтором.';

class SessionListError extends Error {
  constructor(message: string, readonly requestId?: string | null, readonly status?: number) {
    super(message);
  }
}

function SessionTime({ value }: { value: string }) {
  return <time dateTime={value}>{dateFormat.format(new Date(value))}</time>;
}

function isSession(value: unknown): value is SessionInfo {
  if (!value || typeof value !== 'object') return false;
  const session = value as Partial<SessionInfo>;
  return typeof session.id === 'string' && typeof session.current === 'boolean' &&
    typeof session.user_agent === 'string' && (session.ip === null || typeof session.ip === 'string') &&
    typeof session.created_at === 'string' && Number.isFinite(Date.parse(session.created_at)) &&
    typeof session.last_request_at === 'string' && Number.isFinite(Date.parse(session.last_request_at));
}

async function readSessions(signal: AbortSignal): Promise<SessionInfo[]> {
  const result = await listSessions({ signal }).catch((error: unknown) => ({ error, response: undefined, data: undefined }));
  const { message, requestId, status } = apiError(result);
  if (!result.data) throw new SessionListError(message, status === 403 ? undefined : requestId, status);
  const items: unknown = result.data.items;
  if (!Array.isArray(items) || !items.every(isSession)) {
    throw new SessionListError('Ответ со списком сеансов повреждён.', requestId);
  }
  return items;
}

export function Sessions({ accountId, onSessionEnded, onSessionUncertain }: {
  accountId: string;
  onSessionEnded: () => void;
  onSessionUncertain: (requestId?: string | null) => void;
}) {
  const { clearFailure } = useSessionState();
  const sessions = useQuery<SessionInfo[], SessionListError>({
    queryKey: ['profile', 'sessions', accountId],
    queryFn: ({ signal }) => readSessions(signal),
    networkMode: 'always',
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const [target, setTarget] = useState<SessionInfo>();
  const [notice, setNotice] = useState<{ type: 'error' | 'success'; message: string; requestId?: string | null }>();
  const [submitting, setSubmitting] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const pending = useRef<AbortController | null>(null);

  useEffect(() => () => pending.current?.abort(), []);

  function confirm(session: SessionInfo) {
    setTarget(session);
    dialog.current?.showModal();
    cancel.current?.focus();
  }

  function refresh() {
    heading.current?.focus();
    void sessions.refetch();
  }

  async function revoke() {
    if (!target || pending.current) return;
    dialog.current?.close();
    heading.current?.focus();
    const request = new AbortController();
    pending.current = request;
    setSubmitting(true);
    setNotice(undefined);

    try {
      const result = await revokeSession({ path: { session_id: target.id }, signal: request.signal })
        .catch((error: unknown) => ({ error, response: undefined }));
      if (request.signal.aborted) return;
      if (result.response?.status === 204) {
        if (target.current) {
          onSessionEnded();
          return;
        }
        setNotice({ type: 'success', message: 'Сеанс завершён.' });
        refresh();
        return;
      }

      const { status, message, requestId } = apiError(result);
      if (!status || status >= 500 || result.response?.ok) {
        setNotice({ type: 'error', message: uncertainMessage, requestId });
        if (target.current) onSessionUncertain(requestId);
        else refresh();
        return;
      }
      setNotice({ type: 'error', message, requestId: status === 403 ? undefined : requestId });
      if (status === 404) refresh();
    } finally {
      pending.current = null;
      if (!request.signal.aborted) setSubmitting(false);
    }
  }

  return (
    <section aria-labelledby="sessions-title">
      <h2 id="sessions-title" tabIndex={-1} ref={heading}>Активные сеансы</h2>
      {notice && <p role={notice.type === 'error' ? 'alert' : 'status'}>{notice.message}</p>}
      {notice?.requestId && <RequestId key={notice.requestId} requestId={notice.requestId} />}
      {submitting && <p role="status">Завершаем сеанс…</p>}
      {sessions.isFetching ? <p role="status">Проверяем список сеансов…</p> : sessions.isError ? (
        <>
          {sessions.error.status !== 403 && <p role="alert">{sessions.error.message}</p>}
          {sessions.error.requestId && <RequestId key={sessions.error.requestId} requestId={sessions.error.requestId} />}
          <button type="button" onClick={() => {
            clearFailure('/api/v1/auth/sessions');
            refresh();
          }}>Обновить список сеансов</button>
        </>
      ) : sessions.data?.length ? (
        <ul className={styles.sessions}>
          {sessions.data.map((session) => (
            <li key={session.id} className={styles.session}>
              <h3>{session.current ? 'Текущий сеанс' : 'Другой сеанс'}</h3>
              <dl className={styles.facts}>
                <dt>Вход</dt><dd><SessionTime value={session.created_at} /></dd>
                <dt>Последний запрос</dt><dd><SessionTime value={session.last_request_at} /></dd>
              </dl>
              <details>
                <summary>Данные клиента</summary>
                <dl className={styles.facts}>
                  <dt>Клиент</dt><dd>{session.user_agent || 'Не указан'}</dd>
                  {session.ip && <><dt>IP</dt><dd>{session.ip}</dd></>}
                </dl>
              </details>
              <button
                type="button"
                aria-label={`Завершить сеанс: ${session.current ? 'текущий' : 'другой'} сеанс`}
                onClick={() => confirm(session)}
                disabled={submitting}
              >Завершить сеанс</button>
            </li>
          ))}
        </ul>
      ) : <p>Активных сеансов нет.</p>}
      <dialog ref={dialog} className={styles.dialog} aria-labelledby="revoke-title" aria-describedby="revoke-description"
        onClose={() => setTarget(undefined)}>
        <h3 id="revoke-title">Завершить {target?.current ? 'текущий' : 'другой'} сеанс?</h3>
        <p id="revoke-description">{target?.current ? 'Кабинет закроется. Для продолжения потребуется войти.'
          : 'Чтобы продолжить работу на этом устройстве, потребуется войти заново.'}</p>
        {target && (
          <dl className={styles.facts}>
            <dt>Вход</dt><dd><SessionTime value={target.created_at} /></dd>
            <dt>Клиент</dt><dd>{target.user_agent || 'Не указан'}</dd>
            {target.ip && <><dt>IP</dt><dd>{target.ip}</dd></>}
          </dl>
        )}
        <div className={styles.actions}>
          <button type="button" ref={cancel} onClick={() => dialog.current?.close()}>Отмена</button>
          <button type="button" onClick={() => void revoke()}>Завершить сеанс</button>
        </div>
      </dialog>
    </section>
  );
}
