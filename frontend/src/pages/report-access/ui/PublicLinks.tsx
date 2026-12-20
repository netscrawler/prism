import { useMutation, useQueryClient, useIsMutating, useQuery } from '@tanstack/react-query';
import { useState, useRef, useLayoutEffect } from 'react';
import { useSessionState } from '../../../entities/session';
import { runDate } from '../../../entities/run';
import {
  createReportLink,
  listReportLinks,
  readError,
  revokeReportLink,
  type ReportPublicLink,
} from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from './PublicLinks.module.css';

const statuses = {
  active: 'Действует',
  inactive: 'Приостановлена',
  expired: 'Срок истёк',
  revoked: 'Отозвана',
};

function created(value: string) {
  return new Date(value).toLocaleString('ru-RU', { dateStyle: 'short', timeStyle: 'long' });
}

const invalidExpiry = 'Укажите дату и время в будущем.';
const uncertain =
  'Ответ не получен. Проверьте список по автору и времени. Если ссылка создана, отзовите её перед повторным выпуском.';

function expiryValid(value: string) {
  const local = new Date(value);
  // При переходе на летнее время Date сдвигает несуществующий час.
  return (
    value.length === 16 &&
    local.getTime() > Date.now() &&
    new Date(local.getTime() - local.getTimezoneOffset() * 60_000).toISOString().slice(0, 16) ===
      value
  );
}

function createFailure(failure: ReturnType<typeof readError>) {
  const { status, message } = failure;
  const code: string | undefined = failure.code;
  if (!status || status >= 500 || status < 400) return uncertain;
  switch (code) {
    case 'invalid_expiry':
      return invalidExpiry;
    case 'param_missing':
      return 'Задайте значения по умолчанию для обязательных параметров отчёта.';
    case 'report_inactive':
      return 'Отчёт выключен или в архиве.';
    default:
      return message;
  }
}

export function PublicLinks({
  title,
  id,
  allowed,
  reason,
  onMissing,
}: {
  onMissing: (error: ReturnType<typeof readError>) => void;
  title: string;
  id: string;
  allowed: boolean;
  reason?: string;
}) {
  const { version } = useSessionState();
  const client = useQueryClient();
  const queryKey = ['report-links', version, id];
  const mutationKey = ['change-links', version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  const links = useQuery<ReportPublicLink[], ReturnType<typeof readError>>({
    queryKey,
    gcTime: 0,
    retry: false,
    queryFn: async ({ signal }) => {
      const result = await listReportLinks({ path: { id }, signal });
      if (!Array.isArray(result.data?.items)) {
        const error = readError(result);
        if (error.status === 404 && !signal.aborted) onMissing(error);
        throw error;
      }
      return result.data.items.map(
        ({ id, author_id, author_login, created_at, expires_at, revoked_at, status }) => {
          if (
            !/^[a-f0-9-]{36}$/i.test(id) ||
            !Object.hasOwn(statuses, status) ||
            !(author_login === null || typeof author_login === 'string') ||
            !Number.isFinite(Date.parse(created_at)) ||
            ![expires_at, revoked_at].every(
              (date) => date === null || Number.isFinite(Date.parse(date)),
            )
          )
            throw new Error('Не удалось прочитать список ссылок.');
          return { id, author_id, author_login, created_at, expires_at, revoked_at, status };
        },
      );
    },
  });
  const [until, setUntil] = useState('');
  const [forever, setForever] = useState(false);
  const [confirm, setConfirm] = useState<ReportPublicLink | 'create'>();

  const [error, setError] = useState<
    ({ message: string } & Partial<ReturnType<typeof readError>>) | undefined
  >(
    pending
      ? {
          message:
            'Проверьте список после завершения операции. Если адрес не был получен, отзовите созданную ссылку.',
        }
      : undefined,
  );
  const [issued, setIssued] = useState<{ id: string; url: string }>();
  const [revoked, setRevoked] = useState(false);
  const address = useRef<HTMLInputElement>(null);
  const create = useRef<HTMLButtonElement>(null);
  const wasIssued = useRef(false);
  useLayoutEffect(() => {
    if (issued && !wasIssued.current) address.current?.focus();
    if (!issued && wasIssued.current && !pending) create.current?.focus();
    if (issued || !pending) wasIssued.current = !!issued;
  }, [issued, pending]);
  const [copyStatus, setCopyStatus] = useState('');
  const canCreate = allowed && !reason;
  const valid = forever || expiryValid(until);
  const busy = pending || links.isFetching || links.isError;

  const change = useMutation({
    mutationKey,
    gcTime: 0,
    networkMode: 'always',
    mutationFn: send,
  });

  function submit() {
    setConfirm(undefined);
    if (!confirm || busy || client.isMutating({ mutationKey })) return;
    if (confirm === 'create' && (!canCreate || (!forever && !expiryValid(until)))) {
      setError({ message: reason ?? invalidExpiry });
      return;
    }
    setError(undefined);
    setRevoked(false);
    change.mutate(confirm);
  }

  async function send(confirm: ReportPublicLink | 'create') {
    try {
      if (confirm === 'create') {
        // Адрес с токеном остаётся только в состоянии этой страницы.
        const result = await createReportLink({
          path: { id },
          body: { confirm: true, expires_at: forever ? null : new Date(until).toISOString() },
        });
        const { data, response } = result;
        if (
          response?.status === 201 &&
          data &&
          /^\/api\/v1\/public\/report\/[A-Za-z0-9_-]{43}$/.test(data.url)
        ) {
          setIssued({ id: data.id, url: location.origin + data.url });
          setCopyStatus('');
        } else {
          const failure = readError(result);
          if (failure.status === 404) {
            onMissing(failure);
            return;
          }
          setError({ ...failure, message: createFailure(failure) });
        }
      } else {
        const result = await revokeReportLink({ path: { id: confirm.id } });
        if (result.response?.status !== 204) setError(readError(result));
        else {
          setRevoked(true);
          if (issued?.id === confirm.id) setIssued(undefined);
        }
      }
    } catch {
      setError({
        message: confirm === 'create' ? uncertain : 'Проверьте в списке, отозвана ли ссылка.',
      });
    }
    await client.resetQueries({ queryKey, type: 'active' });
  }

  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url);
      setCopyStatus('Адрес скопирован.');
    } catch {
      setCopyStatus('Выделите адрес и скопируйте его вручную.');
    }
  }

  return (
    <section className={styles.links}>
      <h3>Публичные ссылки</h3>
      <p>
        Любой, у кого есть ссылка, может открыть отчёт без входа. Группы и «Для всех» на это не
        влияют.
      </p>
      {!allowed ? (
        <p>Для создания ссылок нужно право публикации. Вы можете отзывать существующие ссылки.</p>
      ) : reason ? (
        <p>{reason}</p>
      ) : issued ? (
        <>
          <p role="status">Скопируйте адрес сейчас. Посмотреть его повторно нельзя.</p>
          <div className={styles.row}>
            <label className={styles.address}>
              Публичный адрес
              <input
                ref={address}
                readOnly
                autoComplete="off"
                value={issued.url}
                onFocus={(event) => event.target.select()}
              />
            </label>
            <button className={styles.primary} onClick={() => void copy(issued.url)}>
              Копировать
            </button>
            <button onClick={() => setIssued(undefined)}>Скрыть</button>
          </div>
          {copyStatus && <p role="status">{copyStatus}</p>}
        </>
      ) : (
        <>
          <div className={styles.row}>
            <label>
              Действует до ({Intl.DateTimeFormat().resolvedOptions().timeZone})
              <input
                type="datetime-local"
                max="9999-12-31T23:59"
                required={!forever}
                value={until}
                disabled={forever || pending}
                onChange={(event) => setUntil(event.target.value)}
              />
            </label>
            <label className={styles.check}>
              <input
                type="checkbox"
                checked={forever}
                disabled={pending}
                onChange={(event) => setForever(event.target.checked)}
              />{' '}
              Бессрочно
            </label>
            <button
              className={styles.primary}
              ref={create}
              disabled={!valid || busy}
              onClick={() => setConfirm('create')}
            >
              Создать ссылку
            </button>
          </div>
          {until && !valid && <p role="alert">{invalidExpiry}</p>}
        </>
      )}
      {pending && <p role="status">Обновляем ссылки…</p>}
      {!pending && revoked && <p role="status">Ссылка отозвана.</p>}
      {!pending && error && (
        <div role="alert">
          {error.message}
          {error.fields?.map((field, index) => (
            <p key={index}>
              {field.path ?? field.field} {field.message ?? field.code}
            </p>
          ))}
          {error.requestId && <RequestId requestId={error.requestId} />}
        </div>
      )}
      {links.isRefetching && <p role="status">Обновляем список…</p>}
      <p>
        Выключение отчёта временно блокирует ссылки. Архивирование, отзыв, истечение срока или
        потеря автором права публикации отключают их навсегда.
      </p>
      {links.isError ? (
        <div role="alert">
          Не удалось загрузить ссылки. {links.error.message}
          {links.error.requestId && <RequestId requestId={links.error.requestId} />}
          <button onClick={() => void links.refetch()}>Повторить</button>
        </div>
      ) : !links.data ? (
        <p role="status">Загружаем ссылки…</p>
      ) : !links.data.length ? (
        <p>Публичных ссылок пока нет.</p>
      ) : (
        <div className={styles.table} tabIndex={0} role="region" aria-label="Список ссылок">
          <table>
            <thead>
              <tr>
                <th>Автор</th>
                <th>Создана</th>
                <th>Действует до</th>
                <th>Статус</th>
                <th>Действие</th>
              </tr>
            </thead>
            <tbody>
              {links.data.map((link) => (
                <tr key={link.id}>
                  <td>{link.author_login ?? '—'}</td>
                  <td data-label="Создана">{created(link.created_at)}</td>
                  <td data-label="Действует до">
                    {link.expires_at ? runDate(link.expires_at) : 'Бессрочно'}
                  </td>
                  <td>
                    {statuses[link.status]}
                    {link.revoked_at && <div>{runDate(link.revoked_at)}</div>}
                  </td>
                  <td>
                    {(link.status === 'active' || link.status === 'inactive') && (
                      <button disabled={busy} onClick={() => setConfirm(link)}>
                        Отозвать
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {confirm === 'create' && canCreate && (
        <Confirm
          title="Создать публичную ссылку?"
          action="Создать"
          onCancel={() => setConfirm(undefined)}
          onConfirm={submit}
        >
          <p>
            Любой обладатель ссылки сможет открыть отчёт «{title}» без входа{' '}
            {forever ? 'бессрочно' : 'до ' + runDate(until)}.
          </p>
        </Confirm>
      )}
      {confirm && confirm !== 'create' && (
        <Confirm
          title="Отозвать публичную ссылку?"
          action="Отозвать"
          onCancel={() => setConfirm(undefined)}
          onConfirm={submit}
        >
          <p>
            Ссылка на отчёт «{title}» от {created(confirm.created_at)} (
            {confirm.author_login ?? 'автор неизвестен'}) перестанет работать для всех. Восстановить
            её нельзя.
          </p>
        </Confirm>
      )}
    </section>
  );
}
