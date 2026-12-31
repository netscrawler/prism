import { useQuery } from '@tanstack/react-query';
import { ChevronDown, CircleAlert, CircleCheck, LoaderCircle, Monitor, Power } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import { apiError, listSessions, revokeSession, type SessionInfo } from '../../../shared/api';
import { EventTime } from '../../../shared/ui/EventTime';
import { ProfileDetails } from './ProfileDetails';
import dialogStyles from '../../../shared/ui/Confirm.module.css';
import styles from './Profile.module.css';

const uncertainMessage =
  'Не удалось подтвердить завершение сеанса. Проверьте обновлённый список перед повтором.';

class SessionListError extends Error {
  constructor(
    message: string,
    readonly requestId?: string | null,
    readonly status?: number,
  ) {
    super(message);
  }
}

// Сначала более специфичные признаки: Edge содержит Chrome, а Android — Linux.
const browsers = [
  [/\bEdg(?:e|A|iOS)?\//, 'Edge'],
  [/\bOPR\//, 'Opera'],
  [/\bYaBrowser\//, 'Яндекс Браузер'],
  [/\bSamsungBrowser\//, 'Samsung Internet'],
  [/\b(?:Firefox|FxiOS)\//, 'Firefox'],
  [/\b(?:Chrome|CriOS)\//, 'Chrome'],
  [/\bVersion\/.*\bSafari\//, 'Safari'],
] as const;
const systems = [
  [/\b(?:iPhone|iPad|iPod)\b/, 'iOS'],
  [/\bAndroid\b/, 'Android'],
  [/\bWindows\b/, 'Windows'],
  [/\bMac OS X\b/, 'macOS'],
  [/\bLinux\b/, 'Linux'],
] as const;

function deviceName(agent: string) {
  if (!agent.trim()) return 'Не указан';
  const browser = browsers.find(([pattern]) => pattern.test(agent))?.[1];
  const system = systems.find(([pattern]) => pattern.test(agent))?.[1];
  return [browser, system].filter(Boolean).join(', ') || 'Неизвестный клиент';
}

function SessionRow({
  session,
  confirm,
  submitting,
}: {
  session: SessionInfo;
  confirm: (session: SessionInfo) => void;
  submitting: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  return (
    <tbody>
      <tr>
        <td>
          <button
            type="button"
            className={styles.client}
            aria-expanded={expanded}
            onClick={() => setExpanded(!expanded)}
          >
            <Monitor size={15} aria-hidden="true" />
            <span>{deviceName(session.user_agent)}</span>
            <ChevronDown size={13} aria-hidden="true" />
          </button>
          {session.current && <span className={styles.current}>Текущий сеанс</span>}
        </td>
        <td className={styles.desktop}>
          <code>{session.ip || '—'}</code>
        </td>
        <td className={styles.desktop}>
          <EventTime value={session.created_at} />
        </td>
        <td>
          <EventTime value={session.last_request_at} />
        </td>
        <td>
          <button
            type="button"
            className={styles.end}
            aria-label={`Завершить сеанс: ${session.current ? 'текущий' : 'другой'} сеанс`}
            title="Завершить сеанс"
            onClick={() => confirm(session)}
            disabled={submitting}
          >
            <Power size={15} aria-hidden="true" />
          </button>
        </td>
      </tr>
      {expanded && (
        <ProfileDetails>
          <dt>Клиент</dt>
          <dd>{session.user_agent || 'Не указан'}</dd>
          {session.ip && (
            <>
              <dt className={styles.mobile}>IP</dt>
              <dd className={styles.mobile}>{session.ip}</dd>
            </>
          )}
          <dt className={styles.mobile}>Вход</dt>
          <dd className={styles.mobile}>
            <EventTime value={session.created_at} />
          </dd>
        </ProfileDetails>
      )}
    </tbody>
  );
}

function isSession(value: unknown): value is SessionInfo {
  if (!value || typeof value !== 'object') return false;
  const session = value as Partial<SessionInfo>;
  return (
    typeof session.id === 'string' &&
    typeof session.current === 'boolean' &&
    typeof session.user_agent === 'string' &&
    (session.ip === null || typeof session.ip === 'string') &&
    typeof session.created_at === 'string' &&
    Number.isFinite(Date.parse(session.created_at)) &&
    typeof session.last_request_at === 'string' &&
    Number.isFinite(Date.parse(session.last_request_at))
  );
}

async function readSessions(signal: AbortSignal): Promise<SessionInfo[]> {
  const result = await listSessions({ signal }).catch((error: unknown) => ({
    error,
    response: undefined,
    data: undefined,
  }));
  const { message, requestId, status } = apiError(result);
  if (!result.data)
    throw new SessionListError(message, status === 403 ? undefined : requestId, status);
  const items: unknown = result.data.items;
  if (!Array.isArray(items) || !items.every(isSession)) {
    throw new SessionListError('Ответ со списком сеансов повреждён.', requestId);
  }
  return items;
}

export function Sessions({
  accountId,
  onSessionEnded,
  onSessionUncertain,
}: {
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
  const [notice, setNotice] = useState<{
    type: 'error' | 'success';
    message: string;
    requestId?: string | null;
  }>();
  const [submitting, setSubmitting] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const pending = useRef<AbortController | null>(null);

  useEffect(() => () => pending.current?.abort(), []);

  useEffect(() => {
    if (!target) return;
    dialog.current?.showModal();
    cancel.current?.focus();
  }, [target]);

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
      const result = await revokeSession({
        path: { session_id: target.id },
        signal: request.signal,
      }).catch((error: unknown) => ({ error, response: undefined }));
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
      <h2 id="sessions-title" tabIndex={-1} ref={heading}>
        Активные сеансы
      </h2>
      {notice && (
        <p role={notice.type === 'error' ? 'alert' : 'status'}>
          {notice.type === 'error' ? (
            <CircleAlert size={15} aria-hidden="true" />
          ) : (
            <CircleCheck size={15} aria-hidden="true" />
          )}
          {notice.message}
        </p>
      )}
      {submitting && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden />
          Завершаем сеанс…
        </p>
      )}
      {sessions.isFetching ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden />
          Проверяем список сеансов…
        </p>
      ) : sessions.isError ? (
        <>
          {sessions.error.status !== 403 && (
            <p role="alert">
              <CircleAlert size={15} aria-hidden="true" />
              {sessions.error.message}
            </p>
          )}
          <button
            type="button"
            onClick={() => {
              clearFailure('/api/v1/auth/sessions');
              refresh();
            }}
          >
            Обновить список сеансов
          </button>
        </>
      ) : sessions.data?.length ? (
        <table className={styles.sessions} aria-labelledby="sessions-title">
          <thead>
            <tr>
              <th scope="col">Устройство</th>
              <th scope="col" className={styles.desktop}>
                IP-адрес
              </th>
              <th scope="col" className={styles.desktop}>
                Вход
              </th>
              <th scope="col">Активность</th>
              <th scope="col" aria-label="Действия" />
            </tr>
          </thead>
          {sessions.data.map((session) => (
            <SessionRow
              key={session.id}
              session={session}
              confirm={setTarget}
              submitting={submitting}
            />
          ))}
        </table>
      ) : (
        <p role="status">
          <Monitor size={15} aria-hidden />
          Активных сеансов нет.
        </p>
      )}
      <dialog
        ref={dialog}
        className={dialogStyles.dialog}
        aria-labelledby="revoke-title"
        aria-describedby="revoke-description"
        onClose={() => setTarget(undefined)}
      >
        <h3 id="revoke-title">Завершить {target?.current ? 'текущий' : 'другой'} сеанс?</h3>
        <p id="revoke-description">
          {target?.current
            ? 'Кабинет закроется. Для продолжения потребуется войти.'
            : 'Чтобы продолжить работу на этом устройстве, потребуется войти заново.'}
        </p>
        {target && (
          <dl className={styles.facts}>
            <dt>Вход</dt>
            <dd>
              <EventTime value={target.created_at} />
            </dd>
            <dt>Клиент</dt>
            <dd>{deviceName(target.user_agent)}</dd>
            {target.ip && (
              <>
                <dt>IP</dt>
                <dd>{target.ip}</dd>
              </>
            )}
          </dl>
        )}
        <div className={dialogStyles.actions}>
          <button type="button" ref={cancel} onClick={() => dialog.current?.close()}>
            Отмена
          </button>
          <button type="button" onClick={() => void revoke()}>
            Завершить сеанс
          </button>
        </div>
      </dialog>
    </section>
  );
}
