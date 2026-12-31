import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ChevronDown,
  CircleAlert,
  CircleCheck,
  KeyRound,
  LoaderCircle,
  RefreshCw,
  Trash2,
} from 'lucide-react';
import {
  useEffect,
  useRef,
  useState,
  type Dispatch,
  type FormEvent,
  type SetStateAction,
} from 'react';
import { useSession, useSessionState } from '../../../entities/session';
import {
  apiError,
  createToken,
  isToken,
  readTokens,
  revokeToken,
  type ApiToken,
} from '../../../shared/api';
import { EventTime } from '../../../shared/ui/EventTime';
import { Confirm } from '../../../shared/ui/Confirm';
import { ProfileDetails } from './ProfileDetails';
import { SecretCopy } from './SecretCopy';
import dialogStyles from '../../../shared/ui/Confirm.module.css';
import styles from './Profile.module.css';
import css from './Tokens.module.css';

type RevokeTarget = Pick<ApiToken, 'id' | 'name' | 'prefix' | 'expires_at'>;
export type TokenIssue =
  'pending' | { value: string; target: RevokeTarget; copied: boolean } | undefined;
type Issuance = {
  access: string;
  issue: TokenIssue;
  setIssue: Dispatch<SetStateAction<TokenIssue>>;
};
type Notice = {
  checkId?: string;
  checkName?: string;
  message: string;
  success?: boolean;
  requestId?: string | null;
};
type FormError = Notice & { name?: boolean; ttl?: boolean };
const lostToken =
  'Не удалось подтвердить выпуск. Проверьте список и отзовите потерянный токен, если он появился.';
const nameHint = 'Имя токена должно содержать от 1 до 100 символов.';
const ttlHint = 'Укажите целое число дней от 1 до 365.';

function TokenRow({
  token,
  check,
  onRevoke,
  disabled,
}: {
  token: ApiToken;
  check?: string;
  onRevoke: () => void;
  disabled: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const used = token.last_used_at ? <EventTime value={token.last_used_at} /> : 'Не использовался';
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
          {check && <span className={styles.current}>{check}</span>}
        </td>
        <td className={styles.desktop}>
          <EventTime value={token.created_at} />
        </td>
        <td>
          <EventTime value={token.expires_at} />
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
        <ProfileDetails>
          <dt>Имя</dt>
          <dd>{token.name}</dd>
          <dt className={styles.mobile}>Создан</dt>
          <dd className={styles.mobile}>
            <EventTime value={token.created_at} />
          </dd>
          <dt className={styles.mobile}>Использование</dt>
          <dd className={styles.mobile}>{used}</dd>
        </ProfileDetails>
      )}
    </tbody>
  );
}

function IssueDialog({
  access,
  confirmClose,
  close,
  refresh,
  issue,
  setIssue,
}: Issuance & {
  confirmClose: (target: RevokeTarget) => void;
  close: (notice?: Notice) => void;
  refresh: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const name = useRef<HTMLInputElement>(null);
  const ttl = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  const busy = issue === 'pending';
  const issued = busy ? undefined : issue;
  const [error, setError] = useState<FormError>();
  const [submitted, setSubmitted] = useState(false);

  useEffect(() => {
    dialog.current?.showModal();
    return () => pending.current?.abort();
  }, []);
  useEffect(() => {
    if (issued?.value) title.current?.focus();
  }, [issued?.value]);

  function finish(notice?: Notice) {
    dialog.current?.close();
    close(notice);
  }

  function requestClose() {
    if (busy) return;
    if (issued && !issued.copied) {
      dialog.current?.close();
      confirmClose(issued.target);
    } else finish();
  }

  function validate(edited?: EventTarget) {
    const value = name.current!.value;
    const days = ttl.current!.valueAsNumber;
    const badName =
      edited === ttl.current ? error?.name : !value.trim() || Array.from(value).length > 100;
    const badTTL =
      edited === name.current ? error?.ttl : !Number.isInteger(days) || days < 1 || days > 365;
    if (badName || badTTL) {
      setError({ name: badName, ttl: badTTL, message: 'Проверьте введённые данные.' });
      return;
    }
    setError(undefined);
    return { name: value, ttl_days: days };
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending.current) return;
    setSubmitted(true);
    const body = validate();
    if (!body) {
      title.current?.focus();
      return;
    }

    const request = new AbortController();
    pending.current = request;
    setIssue('pending');
    const result = await createToken({
      body,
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
      const { id, name, prefix, expires_at } = data;
      setIssue({ value: data.token, copied: false, target: { id, name, prefix, expires_at } });
      refresh();
      return;
    }

    setIssue(undefined);
    const { status, message, error: code, fields, requestId } = apiError(result);
    if (!status || status >= 500 || result.response?.ok) {
      finish({ message: lostToken, requestId, checkName: body.name });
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
      title.current?.focus();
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
      aria-describedby={issued ? 'token-warning' : undefined}
      onCancel={(event) => {
        event.preventDefault();
        requestClose();
      }}
    >
      <h3 id="token-title" ref={title} tabIndex={-1}>
        {issued ? 'Токен выпущен' : 'Создать токен'}
      </h3>
      {issued ? (
        <>
          <p id="token-warning" role="status">
            Скопируйте токен сейчас. После закрытия увидеть его снова будет невозможно.
          </p>
          <div className={css.content}>
            <SecretCopy
              value={issued.value}
              label="Скопировать токен"
              autoNotice={issued.copied ? 'Скопировано.' : undefined}
              onCopied={() =>
                setIssue((current) => (current === issued ? { ...issued, copied: true } : current))
              }
            />
          </div>
          <div className={dialogStyles.actions}>
            <button type="button" className={css.primary} onClick={requestClose}>
              Закрыть
            </button>
          </div>
        </>
      ) : (
        <form
          noValidate
          onSubmit={submit}
          onInput={(event) => {
            if (submitted) validate(event.target);
          }}
        >
          <p>
            Скрипт обращается к API от имени <strong>{access}</strong>.
          </p>
          <p>
            Изменения роли, полномочий, групп и прав на объекты действуют сразу. Токен не позволяет
            выпускать другие токены, менять или сбрасывать пароли, управлять сеансами и привязкой
            Telegram.
          </p>
          <p>
            Значение появится один раз. До истечения срока вы или администратор можете отозвать
            токен в списке. Доступ прекратится сразу.
          </p>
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
            </div>
          )}
          <div className={css.content}>
            <label htmlFor="token-name">Имя токена</label>
            <small id="name-hint">Обязательно, 1–100 символов.</small>
            <input
              id="token-name"
              ref={name}
              required
              readOnly={busy}
              autoComplete="off"
              aria-invalid={!!error?.name}
              aria-describedby={error?.name ? 'name-error' : 'name-hint'}
            />
            {error?.name && <span id="name-error">{nameHint}</span>}
            <label htmlFor="token-days">Срок действия, дней</label>
            <small id="ttl-hint">Обязательно, 1–365 целых дней.</small>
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
              aria-describedby={error?.ttl ? 'ttl-error' : 'ttl-hint'}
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

export function Tokens({ access, issue, setIssue }: Issuance) {
  const { id } = useSession();
  const { clearFailure, state } = useSessionState();
  const client = useQueryClient();
  const queryKey = ['profile', 'tokens', id];
  const query = useQuery<ApiToken[], Error & { requestId?: string | null; status?: number }>({
    queryKey,
    queryFn: ({ signal }) => readTokens(signal),
    networkMode: 'always',
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const [creating, setCreating] = useState(typeof issue === 'object');
  const [target, setTarget] = useState<RevokeTarget>();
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
    // Без данных в кеше refetch может вернуть снимок, запрошенный до отзыва.
    if (query.isFetching) void client.cancelQueries({ queryKey });
    void query.refetch();
  }

  function closeIssue(result?: Notice) {
    setIssue(undefined);
    setCreating(false);
    setTarget(undefined);
    setNotice(result);
    queueMicrotask(() => {
      if (document.activeElement === document.body) heading.current?.focus();
    });
  }

  async function revoke() {
    if (!target || pending.current) return;
    closeIssue();
    heading.current?.focus();
    if (Date.parse(target.expires_at) <= Date.now()) {
      setNotice({ message: 'Срок действия токена истёк.' });
      return;
    }
    const request = new AbortController();
    pending.current = request;
    setBusy(true);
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
        checkId: target.id,
        message: `Не удалось подтвердить отзыв токена ${target.prefix}. Проверьте обновлённый список.`,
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
          Токены доступа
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
              check={
                notice?.checkId === token.id
                  ? 'Сверьте отзыв'
                  : notice?.checkName === token.name
                    ? 'Сверьте выпуск'
                    : undefined
              }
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
      {creating && !target && (
        <IssueDialog
          access={access}
          confirmClose={setTarget}
          issue={issue}
          setIssue={setIssue}
          refresh={refresh}
          close={closeIssue}
        />
      )}
      {target && (
        <Confirm
          title={creating ? 'Вы сохранили токен?' : 'Отозвать токен?'}
          action={creating ? 'Отозвать токен' : 'Отозвать'}
          cancel={creating ? 'Вернуться к значению' : 'Отмена'}
          secondary={
            creating && (
              <button type="button" onClick={() => closeIssue()}>
                Я сохранил вручную
              </button>
            )
          }
          onCancel={() => setTarget(undefined)}
          onConfirm={() => void revoke()}
        >
          {creating && <p>После закрытия значение больше не появится.</p>}
          <p>
            При отзыве клиенты, использующие токен «{target.name}» (<code>{target.prefix}</code>),
            потеряют доступ к API.
          </p>
        </Confirm>
      )}
    </section>
  );
}
