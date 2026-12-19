import { useQuery } from '@tanstack/react-query';
import {
  ChevronDown,
  CircleAlert,
  CircleCheck,
  KeyRound,
  LoaderCircle,
  RefreshCw,
  Trash2,
} from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useSession, useSessionState } from '../../../entities/session';
import { apiError, createToken, listTokens, revokeToken, type ApiToken } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { ProfileTime } from './ProfileTime';
import { RequestId } from '../../../shared/ui/RequestId';
import { SecretCopy } from './SecretCopy';
import dialogStyles from '../../../shared/ui/Confirm.module.css';
import styles from './Profile.module.css';
import css from './Tokens.module.css';

export type TokenIssue = 'pending' | { value: string } | undefined;
type Issuance = { issue: TokenIssue; setIssue: (issue: TokenIssue) => void };
type Notice = { message: string; success?: boolean; requestId?: string | null };
type FormError = Notice & { name?: boolean; ttl?: boolean };
const lostToken =
  'Не удалось подтвердить выпуск. Проверьте список и отзовите потерянный токен, если он появился.';
const nameHint = 'Имя токена должно содержать от 1 до 100 символов.';
const ttlHint = 'Укажите целое число дней от 1 до 365.';

function validTime(value: unknown) {
  return typeof value === 'string' && Number.isFinite(Date.parse(value));
}

function isToken(value: unknown): value is ApiToken {
  if (!value || typeof value !== 'object') return false;
  const item = value as Partial<ApiToken>;
  return (
    typeof item.id === 'string' &&
    /^[a-zA-Z0-9-]+$/.test(item.id) &&
    typeof item.name === 'string' &&
    typeof item.prefix === 'string' &&
    item.prefix.length > 0 &&
    item.prefix.length <= 12 &&
    validTime(item.created_at) &&
    validTime(item.expires_at) &&
    (item.last_used_at === null || validTime(item.last_used_at))
  );
}

async function readTokens(signal: AbortSignal): Promise<ApiToken[]> {
  const result = await listTokens({ signal }).catch((error: unknown) => ({
    error,
    response: undefined,
    data: undefined,
  }));
  const { status, message, requestId } = apiError(result);
  const items: unknown = result.data?.items;
  if (!Array.isArray(items) || !items.every(isToken) || result.data?.total !== items.length) {
    throw Object.assign(new Error(result.data ? 'Ответ со списком токенов повреждён.' : message), {
      requestId,
      status,
    });
  }
  // Даже при лишних полях ответа в кеш попадают только метаданные.
  return items.map(({ id, name, prefix, created_at, expires_at, last_used_at }) => ({
    id,
    name,
    prefix,
    created_at,
    expires_at,
    last_used_at,
  }));
}

function TokenRow({
  token,
  onRevoke,
  disabled,
}: {
  token: ApiToken;
  onRevoke: () => void;
  disabled: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const used = token.last_used_at ? <ProfileTime value={token.last_used_at} /> : 'Не использовался';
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
            <KeyRound size={15} aria-hidden />
            <span>{token.name}</span>
            <ChevronDown size={13} aria-hidden />
          </button>
          <code className={css.prefix}>{token.prefix}</code>
        </td>
        <td className={styles.desktop}>
          <ProfileTime value={token.created_at} />
        </td>
        <td>
          <ProfileTime value={token.expires_at} />
        </td>
        <td className={styles.desktop}>{used}</td>
        <td>
          <button
            type="button"
            className={styles.end}
            title="Отозвать токен"
            disabled={disabled}
            aria-label={`Отозвать токен ${token.name} (${token.prefix})`}
            onClick={onRevoke}
          >
            <Trash2 size={15} aria-hidden />
          </button>
        </td>
      </tr>
      {expanded && (
        <tr>
          <td className={styles.details} colSpan={5}>
            <dl className={styles.facts}>
              <dt>Имя</dt>
              <dd>{token.name}</dd>
              <dt className={styles.mobile}>Создан</dt>
              <dd className={styles.mobile}>
                <ProfileTime value={token.created_at} />
              </dd>
              <dt className={styles.mobile}>Использование</dt>
              <dd className={styles.mobile}>{used}</dd>
            </dl>
          </td>
        </tr>
      )}
    </tbody>
  );
}

function IssueDialog({
  close,
  refresh,
  issue,
  setIssue,
}: Issuance & {
  close: (notice?: Notice) => void;
  refresh: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const name = useRef<HTMLInputElement>(null);
  const ttl = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  const busy = issue === 'pending';
  const secret = issue && !busy ? issue.value : undefined;
  const [error, setError] = useState<FormError>();

  useEffect(() => {
    dialog.current?.showModal();
    return () => pending.current?.abort();
  }, []);
  useEffect(() => {
    if (secret || error) title.current?.focus();
  }, [secret, error]);

  function finish(notice?: Notice) {
    dialog.current?.close();
    close(notice);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending.current) return;
    const value = name.current!.value;
    const days = ttl.current!.valueAsNumber;
    const badName = !value.trim() || Array.from(value).length > 100;
    const badTTL = !Number.isInteger(days) || days < 1 || days > 365;
    if (badName || badTTL) {
      setError({ name: badName, ttl: badTTL, message: 'Проверьте введённые данные.' });
      return;
    }

    const request = new AbortController();
    pending.current = request;
    setIssue('pending');
    setError(undefined);
    const result = await createToken({
      body: { name: value, ttl_days: days },
      signal: request.signal,
    }).catch((error: unknown) => ({ error, response: undefined, data: undefined }));
    if (request.signal.aborted) return;
    pending.current = null;
    const { data } = result;
    if (
      result.response?.status === 201 &&
      isToken(data) &&
      typeof data.token === 'string' &&
      data.token.startsWith(data.prefix) &&
      data.token.length > data.prefix.length
    ) {
      setIssue({ value: data.token });
      refresh();
      return;
    }

    setIssue(undefined);
    const { status, message, error: code, fields, requestId } = apiError(result);
    if (!status || status >= 500 || result.response?.ok) {
      finish({ message: lostToken, requestId });
      refresh();
    } else if (status === 409 && code === 'credential_limit') {
      finish({
        message:
          'Можно иметь до 20 действующих токенов. Проверьте список и отзовите ненужный токен.',
        requestId,
      });
      refresh();
    } else if (status === 403) {
      finish();
    } else {
      setError({
        message,
        requestId,
        name: fields.some((f) => f.field === 'name' || f.path === '/name'),
        ttl: fields.some((f) => f.field === 'ttl_days' || f.path === '/ttl_days'),
      });
    }
  }

  return (
    <dialog
      ref={dialog}
      className={dialogStyles.dialog}
      aria-labelledby="token-title"
      aria-describedby={secret ? 'token-warning' : undefined}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) finish();
      }}
    >
      <h3 id="token-title" ref={title} tabIndex={-1}>
        {secret ? 'Токен выпущен' : 'Создать токен'}
      </h3>
      {secret ? (
        <>
          <p id="token-warning" role="status">
            Скопируйте токен сейчас. После закрытия увидеть его снова будет невозможно.
          </p>
          <div className={css.content}>
            <SecretCopy value={secret} label="Скопировать токен" />
          </div>
          <div className={dialogStyles.actions}>
            <button type="button" className={css.primary} onClick={() => finish()}>
              Закрыть
            </button>
          </div>
        </>
      ) : (
        <form noValidate onSubmit={submit}>
          {error && (
            <div role="alert" className={css.summary}>
              <p>{error.message}</p>
              {error.name && (
                <button type="button" onClick={() => name.current?.focus()}>
                  Имя токена
                </button>
              )}
              {error.ttl && (
                <button type="button" onClick={() => ttl.current?.focus()}>
                  Срок действия
                </button>
              )}
              {error.requestId && <RequestId requestId={error.requestId} />}
            </div>
          )}
          <div className={css.content}>
            <small>Оба поля обязательны.</small>
            <label htmlFor="token-name">Имя токена</label>
            <input
              id="token-name"
              ref={name}
              required
              readOnly={busy}
              autoComplete="off"
              aria-invalid={!!error?.name}
              aria-describedby={error?.name ? 'name-error' : undefined}
            />
            {error?.name && <span id="name-error">{nameHint}</span>}
            <label htmlFor="token-days">Срок действия, дней</label>
            <input
              id="token-days"
              ref={ttl}
              type="number"
              min="1"
              max="365"
              required
              readOnly={busy}
              defaultValue="90"
              aria-invalid={!!error?.ttl}
              aria-describedby={error?.ttl ? 'ttl-error' : undefined}
            />
            {error?.ttl && <span id="ttl-error">{ttlHint}</span>}
          </div>
          <div className={dialogStyles.actions}>
            <button type="button" disabled={busy} onClick={() => finish()}>
              Отмена
            </button>
            <button type="submit" className={css.primary} disabled={busy}>
              {busy ? 'Выпускаем…' : 'Выпустить'}
            </button>
          </div>
        </form>
      )}
    </dialog>
  );
}

export function Tokens({ issue, setIssue }: Issuance) {
  const { id } = useSession();
  const { clearFailure, state } = useSessionState();
  const query = useQuery<ApiToken[], Error & { requestId?: string | null; status?: number }>({
    queryKey: ['profile', 'tokens', id],
    queryFn: ({ signal }) => readTokens(signal),
    networkMode: 'always',
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const [creating, setCreating] = useState(typeof issue === 'object');
  const [target, setTarget] = useState<ApiToken>();
  const [notice, setNotice] = useState<Notice | undefined>(
    issue === 'pending' && state.failure?.path !== '/api/v1/auth/tokens'
      ? { message: lostToken }
      : undefined,
  );
  const [busy, setBusy] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);

  const [revision, tick] = useState(0);
  const tokens = query.data?.filter((item) => Date.parse(item.expires_at) > Date.now());
  const expires = Math.min(...(tokens ?? []).map((item) => Date.parse(item.expires_at)));
  useEffect(() => {
    if (!Number.isFinite(expires)) return;
    const timer = window.setTimeout(
      () => tick((n) => n + 1),
      Math.min(expires - Date.now(), 2_147_483_647),
    );
    return () => clearTimeout(timer);
  }, [expires, revision]);

  function refresh() {
    clearFailure('/api/v1/auth/tokens');
    void query.refetch();
  }

  async function revoke() {
    if (!target || pending.current) return;
    setTarget(undefined);
    heading.current?.focus();
    if (Date.parse(target.expires_at) <= Date.now()) {
      setNotice({ message: 'Срок действия токена истёк.' });
      return;
    }
    const request = new AbortController();
    pending.current = request;
    setBusy(true);
    setNotice(undefined);
    clearFailure('/api/v1/auth/tokens/' + target.id);
    const result = await revokeToken({
      path: { token_id: target.id },
      signal: request.signal,
    }).catch((error: unknown) => ({ error, response: undefined }));
    if (request.signal.aborted) return;
    pending.current = null;
    setBusy(false);
    const { message, status, requestId } = apiError(result);
    if (status === 204) {
      setNotice({ success: true, message: 'Токен отозван.' });
      refresh();
    } else if (!status || status >= 500 || result.response?.ok) {
      setNotice({
        message: 'Не удалось подтвердить отзыв. Проверьте обновлённый список.',
        requestId,
      });
      refresh();
    } else if (status !== 403) {
      setNotice({ message, requestId });
      if (status === 404) refresh();
    }
  }

  return (
    <section className={css.tokens} aria-labelledby="tokens-title">
      <div className={css.header}>
        <h2 id="tokens-title" tabIndex={-1} ref={heading}>
          API-токены
        </h2>
        <button
          type="button"
          aria-label="Обновить список токенов"
          title="Обновить список токенов"
          disabled={busy || query.isFetching}
          onClick={() => {
            heading.current?.focus();
            refresh();
          }}
        >
          <RefreshCw size={15} aria-hidden />
        </button>
        <button
          type="button"
          className={css.primary}
          disabled={busy || (query.isFetching && !creating)}
          onClick={() => {
            clearFailure('/api/v1/auth/tokens');
            setIssue(undefined);
            setNotice(undefined);
            setCreating(true);
          }}
        >
          Создать токен
        </button>
      </div>
      {notice && (
        <p role={notice.success ? 'status' : 'alert'}>
          {notice.success ? (
            <CircleCheck size={15} aria-hidden />
          ) : (
            <CircleAlert size={15} aria-hidden />
          )}
          {notice.message}
        </p>
      )}
      {notice?.requestId && <RequestId key={notice.requestId} requestId={notice.requestId} />}
      {busy && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden />
          Отзываем токен…
        </p>
      )}
      {query.isFetching ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden />
          {query.isPending ? 'Загружаем список токенов…' : 'Обновляем список токенов…'}
        </p>
      ) : query.isError ? (
        <>
          {query.error.status !== 403 && (
            <>
              <p role="alert">
                <CircleAlert size={15} aria-hidden />
                {query.error.message}
              </p>
              {query.error.requestId && (
                <RequestId key={query.error.requestId} requestId={query.error.requestId} />
              )}
            </>
          )}
          <button
            type="button"
            onClick={() => {
              heading.current?.focus();
              refresh();
            }}
          >
            Повторить загрузку токенов
          </button>
        </>
      ) : tokens?.length ? (
        <table className={styles.sessions} aria-labelledby="tokens-title">
          <thead>
            <tr>
              <th scope="col">Имя и префикс</th>
              <th scope="col" className={styles.desktop}>
                Создан
              </th>
              <th scope="col">Истекает</th>
              <th scope="col" className={styles.desktop}>
                Последнее использование
              </th>
              <th scope="col" aria-label="Действия" />
            </tr>
          </thead>
          {tokens.map((token) => (
            <TokenRow
              key={token.id}
              token={token}
              disabled={busy}
              onRevoke={() => setTarget(token)}
            />
          ))}
        </table>
      ) : (
        <p role="status">
          <KeyRound size={15} aria-hidden />
          Действующих токенов нет.
        </p>
      )}
      {creating && (
        <IssueDialog
          issue={issue}
          setIssue={setIssue}
          refresh={refresh}
          close={(result) => {
            setIssue(undefined);
            setCreating(false);
            setNotice(result);
          }}
        />
      )}
      {target && (
        <Confirm
          title="Отозвать токен?"
          action="Отозвать"
          onCancel={() => setTarget(undefined)}
          onConfirm={() => void revoke()}
        >
          <p>
            Клиенты, использующие токен «{target.name}» (<code>{target.prefix}</code>), потеряют
            доступ к API.
          </p>
        </Confirm>
      )}
    </section>
  );
}
