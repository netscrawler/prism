import { useQuery } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import { apiError, readTokens, type ApiToken, type User } from '../../../shared/api';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { RequestId } from '../../../shared/ui/RequestId';
import { SecretField } from '../../../shared/ui/SecretField';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import { perform, type Action } from '../api/actions';
import { explain, type Failure } from '../model/form';
import { UserInfo } from './UserInfo';

type Props = {
  user: User;
  etag: string;
  self: boolean;
  blocked: boolean;
  onBusy: (busy: boolean) => void;
  onRefresh: () => Promise<void>;
  onDeleted: () => void;
};

const labels = {
  disable: 'Отключить',
  enable: 'Включить',
  unlock: 'Разблокировать',
  reset: 'Сбросить пароль',
  sessions: 'Завершить все сеансы',
  unlink: 'Отвязать Telegram',
  delete: 'Удалить',
};

function details(action: Action, user: User, self: boolean) {
  if (typeof action !== 'string')
    return (
      'Только токен «' +
      action.name +
      '» (' +
      action.prefix +
      ') перестанет работать. Другие токены и сеансы сохранятся.'
    );
  switch (action) {
    case 'disable':
      return 'Вход будет закрыт. Сеансы завершатся, токены, коды привязки и публичные ссылки будут отозваны. Ожидающие запуски отменятся. Привязка Telegram сохранится, но работать не будет.';
    case 'enable':
      return (
        'Отключение будет снято. Отозванные сеансы, токены, коды и ссылки не восстановятся.' +
        (user.role === 'none' ? ' Без роли войти по-прежнему нельзя.' : '')
      );
    case 'unlock':
      return 'Снимется временная блокировка входа, счётчик неудачных попыток обнулится.';
    case 'reset':
      return 'Все сеансы завершатся, токены, коды привязки и публичные ссылки будут отозваны. Блокировка снимется. При следующем входе нужно сменить пароль. До смены бот недоступен.';
    case 'sessions':
      return (
        'На всех устройствах потребуется повторный вход. API-токены продолжат работать.' +
        (self ? ' Вы выйдете из кабинета.' : '')
      );
    case 'unlink':
      return user.telegram_linked
        ? 'Привязка Telegram будет удалена, код привязки аннулирован, ожидающие личные доставки отменены.'
        : 'Если код привязки Telegram был выдан, он перестанет действовать. Ожидающие личные доставки будут отменены.';
    case 'delete':
      return (
        'Пользователь потеряет доступ. Сеансы завершатся, токены, коды и публичные ссылки будут отозваны. Членство в группах и привязка Telegram удалятся. Ожидающие запуски отменятся. Логин останется в аудите и истории запусков.' +
        (user.source === 'ldap' ? ' Повторный вход через LDAP будет запрещён.' : '')
      );
  }
}

function time(value: string) {
  return new Date(value).toLocaleString('ru-RU', { dateStyle: 'short', timeStyle: 'long' });
}

export function UserActions({ user, etag, self, blocked, onBusy, onRefresh, onDeleted }: Props) {
  const { version, replace, state, check, clearFailure } = useSessionState();
  const [action, setAction] = useState<Action>();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState('');
  const [failure, setFailure] = useState<Failure>();
  const [previous, setPrevious] = useState<User>();
  const password = useRef<HTMLFormElement>(null);
  const [invalid, setInvalid] = useState(false);
  const path = '/api/v1/users/' + user.id + '/tokens';
  const denied = state.failure?.path === path;
  const tokens = useQuery<ApiToken[]>({
    queryKey: ['user-tokens', version, user.id],
    enabled: (query) => !query.state.error && state.status === 'authenticated' && !denied,
    queryFn: ({ signal }) => readTokens(signal, user.id),
    gcTime: 0,
    retry: false,
  });

  const disabled = blocked || pending || tokens.isLoading;

  async function confirm(command: Action) {
    setAction(undefined);
    if (disabled) return;
    setPending(true);
    onBusy(true);
    setMessage('');
    setFailure(undefined);
    setPrevious(undefined);
    try {
      const result = await perform(
        command,
        user,
        etag,
        command === 'reset' && password.current
          ? String(new FormData(password.current).get('new_password'))
          : '',
      );
      if (!result.response?.ok) {
        const error = explain(apiError(result));
        setFailure(error);
        if (command === 'reset' && error.fields.length) {
          setInvalid(true);
        }
        if (error.error === 'version_conflict') setPrevious(user);
        if (!error.status || error.status >= 500 || [404, 409, 428].includes(error.status)) {
          await Promise.all([onRefresh(), !denied && !tokens.error && tokens.refetch()]);
        }
        return;
      }
      if (command === 'delete') {
        onDeleted();
        return;
      }
      if (command === 'sessions' && self) {
        replace(null, version);
        return;
      }
      if (command === 'reset') password.current?.reset();
      if (self && command === 'unlink') await check({ notifyIfChanged: true });
      setMessage(typeof command === 'string' ? label(command) + ' — выполнено.' : 'Токен отозван.');
      await Promise.all([onRefresh(), !denied && !tokens.error && tokens.refetch()]);
    } finally {
      onBusy(false);
      setPending(false);
    }
  }

  function label(command: keyof typeof labels) {
    return command === 'unlink' && !user.telegram_linked
      ? 'Аннулировать код Telegram'
      : labels[command];
  }

  function button(command: keyof typeof labels) {
    return (
      <button
        type="button"
        disabled={disabled}
        className={command === 'delete' ? styles.delete : undefined}
        onClick={() => setAction(command)}
      >
        {label(command)}
      </button>
    );
  }

  return (
    <>
      <h3>Действия</h3>
      <div className={styles.row}>
        {!self && button(user.disabled ? 'enable' : 'disable')}
        {user.locked && button('unlock')}
        {button('sessions')}
        {button('unlink')}
        {!self && button('delete')}
      </div>
      {pending && <p role="status">Выполняем действие…</p>}
      {message && (
        <p role="status" className={styles.success}>
          {message}
        </p>
      )}
      {failure && <CommandError failure={failure} />}
      {previous && (
        <div className={styles.conflict}>
          <h4>До действия</h4>
          <UserInfo user={previous} />
          <h4>Сейчас</h4>
          <UserInfo user={user} />
          <p>Проверьте изменения и выберите действие заново.</p>
        </div>
      )}
      {user.source === 'local' &&
        (self ? (
          <p>Чтобы сменить свой пароль, откройте меню пользователя и выберите «Пароль».</p>
        ) : (
          <form
            className={form.form}
            ref={password}
            onSubmit={(e) => {
              e.preventDefault();
              const value = String(new FormData(e.currentTarget).get('new_password'));
              const length = Array.from(value).length;
              if (length < 12 || length > 128) {
                setInvalid(true);
                e.currentTarget.querySelector('input')?.focus();
                return;
              }
              setInvalid(false);
              setAction('reset');
            }}
          >
            <fieldset disabled={disabled} onInput={() => setInvalid(false)}>
              <SecretField
                path="new_password"
                label="Новый пароль для сброса *"
                required
                invalid={invalid}
                describedBy="reset-help"
              />
              <p id="reset-help" role={invalid ? 'alert' : undefined}>
                Введите от 12 до 128 символов.
              </p>
              <div className={styles.row}>
                <button type="submit">{labels.reset}</button>
              </div>
            </fieldset>
          </form>
        ))}
      <h3>API-токены</h3>
      {tokens.isFetching && <p role="status">Обновляем токены…</p>}
      {denied || tokens.error ? (
        <div role="alert">
          {tokens.error?.message ?? 'Недостаточно прав для просмотра токенов.'}
          {tokens.error &&
            'requestId' in tokens.error &&
            typeof tokens.error.requestId === 'string' && (
              <RequestId requestId={tokens.error.requestId} />
            )}
          <button
            type="button"
            disabled={pending || tokens.isFetching}
            onClick={() => {
              clearFailure(path);
              void tokens.refetch();
            }}
          >
            Повторить
          </button>
        </div>
      ) : tokens.data?.length === 0 ? (
        <p>Нет действующих токенов.</p>
      ) : (
        <ul>
          {tokens.data?.map((token) => (
            <li key={token.id}>
              <div className={styles.row}>
                <span>
                  {token.name} · <code>{token.prefix}</code>
                </span>
                <button
                  type="button"
                  disabled={disabled || tokens.isFetching}
                  onClick={() => setAction(token)}
                >
                  Отозвать
                </button>
              </div>
              <p>
                ID {token.id}
                <br />
                Создан {time(token.created_at)}
                <br />
                Действует до {time(token.expires_at)}
                <br />
                Последнее использование {token.last_used_at ? time(token.last_used_at) : '—'}
              </p>
            </li>
          ))}
        </ul>
      )}
      {action && !disabled && (
        <Confirm
          title={
            user.login +
            ' · ' +
            (typeof action === 'string' ? label(action) : 'Отозвать токен') +
            '?'
          }
          action={typeof action === 'string' ? label(action) : 'Отозвать'}
          onCancel={() => setAction(undefined)}
          onConfirm={() => void confirm(action)}
        >
          <p>{details(action, user, self)}</p>
        </Confirm>
      )}
    </>
  );
}
