import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, CircleCheck, Clock, RefreshCw } from 'lucide-react';
import { type ComponentProps, Fragment, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useSessionState } from '../../../entities/session';
import {
  type apiError,
  type IntegrationInputWritable,
  type IntegrationSettings,
  isTemporaryReadError,
} from '../../../shared/api';
import { useUnsavedForm, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { RevisionReview } from '../../../shared/ui/RevisionReview';
import resource from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import { type Channel, type Snapshot, readSettings, submitSettings } from '../api/settings';
import styles from './Integrations.module.css';

const channels = { smtp: 'Почта SMTP', smb: 'Сетевая папка SMB', telegram: 'Telegram', max: 'MAX' };
const channelIDs = Object.keys(channels) as Channel[];
const names = {
  enabled: 'Состояние канала',
  host: 'Сервер SMTP',
  port: 'Порт',
  email: 'Адрес отправителя',
  address: 'Адрес SMB с портом',
  user: 'Пользователь',
  domain: 'Домен',
  share: 'Сетевая папка',
  api_proxy: 'Адрес API',
  proxy: 'Прокси',
  bot_poll: 'Таймаут опроса',
  chat_id: 'ID чата уведомлений',
  thread_id: 'ID темы',
};
const fields = {
  smtp: ['host', 'port', 'email'],
  smb: ['address', 'user', 'domain', 'share'],
  telegram: ['api_proxy', 'proxy', 'chat_id', 'thread_id', 'bot_poll'],
  max: ['api_proxy', 'bot_poll'],
} as const;
type Draft = Omit<IntegrationInputWritable, 'thread_id' | 'bot_id'> & { thread_id?: string };
type Failure = ReturnType<typeof apiError>;
const inputs: Partial<Record<keyof Draft, ComponentProps<'input'>>> = {
  address: { placeholder: 'server:445' },
  port: { placeholder: '465', inputMode: 'numeric' },
  email: { type: 'email' },
  bot_poll: { placeholder: '30s' },
  api_proxy: { placeholder: 'По умолчанию' },
  proxy: { placeholder: 'Без прокси' },
  chat_id: { pattern: '-?[0-9]+' },
  thread_id: { type: 'number', min: 0, max: 2147483647 },
};

// До ввода @ пароль прокси неотличим от адреса, поэтому скрываем поле целиком.
function privateAddress(key: keyof Draft, draft: Draft) {
  if (key === 'proxy') return true;
  return key === 'api_proxy' && !!draft[key] && !/^https?:\/\/[^/?#@\s]+\/?$/i.test(draft[key]);
}

function initial({ state }: Snapshot): IntegrationSettings {
  return state.pending ?? state.active ?? { enabled: false, has_password: false };
}

function values(settings: IntegrationSettings, channel: Channel): Draft {
  const result: Draft = { enabled: settings.enabled };
  for (const key of fields[channel]) result[key] = String(settings[key] ?? '');
  return result;
}

function Status({ settings, channel }: { settings: IntegrationSettings | null; channel: Channel }) {
  if (!settings?.enabled) return <p>Отключено</p>;
  const bot = channel === 'telegram' || channel === 'max';
  return (
    <dl className={resource.values}>
      {settings.bot_id && (
        <>
          <dt>Бот</dt>
          <dd>
            {settings.bot_username && '@' + settings.bot_username + ' '}ID {settings.bot_id}
          </dd>
        </>
      )}
      {fields[channel].map(
        (key) =>
          !!settings[key] && (
            <Fragment key={key}>
              <dt>{names[key]}</dt>
              <dd>{settings[key]}</dd>
            </Fragment>
          ),
      )}
      <dt>{bot ? 'Токен' : 'Пароль'}</dt>
      <dd>{(bot ? settings.has_token : settings.has_password) ? 'Задан' : 'Не задан'}</dd>
    </dl>
  );
}

export function Integrations() {
  const [search] = useSearchParams();
  const channel = channelIDs.find((id) => id === search.get('channel')) ?? 'smtp';
  const bot = channel === 'telegram' || channel === 'max';
  const client = useQueryClient();
  const { version, state: session } = useSessionState();
  const active = session.status === 'authenticated';
  const queryKey = ['integration', version, channel];
  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => readSettings(channel, signal),
    enabled: active,
    staleTime: Infinity,
    retry: false,
    gcTime: 0,
  });
  const [draft, setDraft] = useState<{ base: Snapshot; input: Draft }>();
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<'checked' | 'saved' | IntegrationSettings>();
  const checkedBot = typeof result === 'object' ? result : undefined;
  const checked = result === 'checked' || !!checkedBot;
  const [failure, setFailure] = useState<Failure>();
  const ref = useRef<HTMLFormElement>(null);
  const blocked = query.error && !isTemporaryReadError(query.error);
  const current = blocked ? undefined : query.data;
  const base = blocked ? undefined : (draft?.base ?? current);
  usePageError(!base && query.error);
  useUnsavedForm(ref, 'настроек интеграций', () => !!draft);

  const heading = (
    <>
      <header className={resource.row}>
        <h2>Настройки интеграций</h2>
        <button
          disabled={busy || query.isFetching}
          onClick={() => {
            setResult(undefined);
            void query.refetch();
          }}
        >
          <RefreshCw size={15} aria-hidden /> Обновить
        </button>
      </header>
      <nav aria-label="Канал доставки" className={styles.channels}>
        {channelIDs.map((id) => (
          <Link key={id} to={'?channel=' + id} aria-current={id === channel ? 'page' : undefined}>
            {channels[id]}
          </Link>
        ))}
      </nav>
    </>
  );

  if (!base)
    return (
      <section hidden={!active} className={resource.page}>
        {heading}
        {query.error ? (
          <p role="alert">{query.error.message}</p>
        ) : (
          <p role="status">Загружаем настройки…</p>
        )}
      </section>
    );

  const settings = initial(base);
  const original = values(settings, channel);
  const input = draft?.input ?? original;
  const keys = ['enabled', ...fields[channel]] as const;
  const destination = (key: string) => !bot || key === 'api_proxy' || key === 'proxy';
  const changed = fields[channel].some((key) => destination(key) && input[key] !== original[key]);
  const secret = bot ? 'token' : 'password';
  const needsSecret = !(bot ? settings.has_token : settings.has_password) || changed;
  const conflict = current && current.etag !== base.etag;
  const latest = current ?? base;
  const server = values(initial(latest), channel);
  const { error_code, active: working, pending } = latest.state;
  const newID = checked ? checkedBot?.bot_id : pending?.bot_id;

  function edit(next: Draft, target = base) {
    if (!target) return;
    const before = values(initial(target), channel);
    const dirty = !!next[secret] || keys.some((key) => before[key] !== next[key]);
    setDraft(dirty ? { base: target, input: next } : undefined);
    setResult(undefined);
    setFailure(undefined);
  }
  async function submit(save: boolean) {
    if (
      !base ||
      !active ||
      busy ||
      query.isFetching ||
      conflict ||
      query.error ||
      (save && !checked)
    )
      return;
    setBusy(true);
    setFailure(undefined);
    setResult(undefined);
    try {
      const updated = await submitSettings(
        channel,
        base.etag,
        input.enabled
          ? {
              ...input,
              thread_id: input.thread_id ? Number(input.thread_id) : undefined,
              bot_id: save ? checkedBot?.bot_id : undefined,
            }
          : { enabled: false },
        save,
      );
      if (!ref.current) return;
      if (updated && 'state' in updated) {
        client.setQueryData(queryKey, updated);
        setResult('saved');
        setDraft(undefined);
      } else setResult(updated ?? 'checked');
    } catch (error) {
      if (!ref.current) return;
      const problem = error as Failure;
      setFailure(problem);
      if (
        problem.status === 409 ||
        problem.status === 428 ||
        (save && (!problem.status || problem.status >= 500))
      )
        await query.refetch();
    } finally {
      setBusy(false);
    }
  }
  const errorMessage =
    failure?.error === 'password_required'
      ? bot
        ? 'Введите токен для нового адреса.'
        : 'Введите пароль для нового назначения.'
      : failure?.error === 'check_failed'
        ? 'Не удалось подключиться. Проверьте адрес и учётные данные.'
        : failure?.error === 'secrets_key_unavailable'
          ? 'Недоступен ключ шифрования. Обратитесь к оператору.'
          : failure?.message;

  return (
    <section hidden={!active} className={resource.page}>
      {heading}
      {query.error && <p role="alert">{query.error.message}</p>}
      {error_code && (
        <p role="alert">
          <CircleAlert aria-hidden size={15} /> Канал не работает.{' '}
          {error_code === 'key_unavailable'
            ? 'Проверьте ключ шифрования на сервере.'
            : 'Не удалось подключиться при запуске. Проверьте адрес и учётные данные.'}
        </p>
      )}
      <div className={resource.columns}>
        <form
          className={form.form}
          ref={ref}
          onSubmit={(event) => {
            event.preventDefault();
            void submit(false);
          }}
        >
          {conflict && (
            <div className={resource.conflict}>
              <h3>Настройки изменились</h3>
              <p>
                После переноса введите {bot ? 'токен и скрытые адреса' : 'пароль'} заново при
                необходимости.
              </p>
              <RevisionReview
                key={latest.etag}
                disabled={query.isFetching || !!query.error}
                fields={keys
                  .filter((key) => !privateAddress(key, input))
                  .map((key) => {
                    const show = (value: Draft) =>
                      key === 'enabled' ? (value.enabled ? 'Включён' : 'Отключён') : value[key];
                    return {
                      key,
                      label: names[key],
                      before: show(original),
                      local: show(input),
                      server: show(server),
                    };
                  })
                  .filter((row) => row.server !== row.before || row.local !== row.before)}
                onDiscard={() => edit(server, latest)}
                onApply={(selected) => {
                  const next = { ...server };
                  for (const key of fields[channel]) if (selected.has(key)) next[key] = input[key];
                  if (selected.has('enabled')) next.enabled = input.enabled;
                  edit(next, latest);
                }}
              />
            </div>
          )}
          <fieldset disabled={busy || !!conflict || query.isFetching || !active}>
            <label>
              Состояние канала
              <select
                value={input.enabled ? 'on' : 'off'}
                onChange={(event) =>
                  edit({ ...input, enabled: event.target.value === 'on', [secret]: undefined })
                }
              >
                <option value="on">Включён</option>
                <option value="off">Отключён</option>
              </select>
            </label>
            {input.enabled ? (
              <>
                <div className={styles.grid} data-channel={channel}>
                  {fields[channel].map((key) => (
                    <label key={key}>
                      {names[key]}
                      {key === 'domain' && ' (необязательно)'}
                      <input
                        required={!bot && key !== 'domain'}
                        {...inputs[key]}
                        type={privateAddress(key, input) ? 'password' : inputs[key]?.type}
                        autoComplete="off"
                        value={input[key]}
                        onChange={(event) => {
                          const next = { ...input, [key]: event.target.value };
                          if (destination(key)) delete next[secret];
                          edit(next);
                        }}
                      />
                    </label>
                  ))}
                </div>
                {bot && (
                  <p>
                    По умолчанию используется адрес платформы и таймаут 30s (от 1s до 60s).{' '}
                    {channel === 'telegram' &&
                      'Без ID чата уведомления о сбоях получат администраторы в личных сообщениях.'}
                  </p>
                )}
                <label>
                  {bot ? 'Токен бота' : 'Пароль'}
                  <input
                    required={needsSecret}
                    type="password"
                    autoComplete="new-password"
                    value={input[secret] ?? ''}
                    onChange={(event) =>
                      edit({ ...input, [secret]: event.target.value || undefined })
                    }
                  />
                </label>
                <p>
                  {needsSecret
                    ? bot
                      ? 'Введите токен для этого адреса.'
                      : 'Введите пароль для этого назначения.'
                    : 'Оставьте поле пустым, чтобы использовать сохранённый ' +
                      (bot ? 'токен.' : 'пароль.')}{' '}
                  При изменении назначения введённый {bot ? 'токен' : 'пароль'} сбрасывается.
                  {channel === 'telegram' &&
                    ' С новым токеном заново укажите скрытый путь API и реквизиты прокси, если они нужны.'}
                </p>
              </>
            ) : (
              <p>
                После перезапуска доставка через {bot ? channels[channel] : channel.toUpperCase()}{' '}
                будет отключена.
              </p>
            )}
            {failure && !conflict && (
              <CommandError failure={{ ...failure, message: errorMessage ?? failure.message }} />
            )}
            {result ? (
              <p role="status" className={resource.success}>
                <CircleCheck aria-hidden size={15} />{' '}
                {checked
                  ? 'Проверка пройдена.'
                  : 'Настройки сохранены. Перезапустите Prism, чтобы их применить.'}
                {checkedBot && (
                  <>
                    {' '}
                    {checkedBot.bot_username && '@' + checkedBot.bot_username + ' '}ID{' '}
                    {checkedBot.bot_id}
                  </>
                )}
              </p>
            ) : (
              <p>
                Перед сохранением проверьте настройки.{' '}
                {bot
                  ? 'Проверка не получает события и не отправляет сообщения.'
                  : channel === 'smtp'
                    ? 'Письма отправляться не будут.'
                    : 'Файлы записываться не будут.'}
              </p>
            )}
            {newID && working?.bot_id !== newID && (
              <p className={resource.warning}>
                <CircleAlert size={15} aria-hidden />{' '}
                {working?.bot_id ? 'Другой бот.' : 'Прежний ID бота неизвестен.'} После перезапуска
                Prism заново проверит участие в чатах.{' '}
                {channel === 'telegram' &&
                  'Коды привязки и подтверждения тем утратят силу. Пользователям придётся заново привязать Telegram.'}
              </p>
            )}
            <div className={form.actions}>
              <button type="submit" disabled={!!query.error}>
                Проверить
              </button>
              <button
                type="button"
                className={form.save}
                disabled={!checked || !!query.error}
                onClick={() => void submit(true)}
              >
                Сохранить
              </button>
              {busy && <span role="status">Проверяем настройки…</span>}
            </div>
          </fieldset>
        </form>
        <aside>
          <h3>{error_code ? 'Последние настройки · канал не работает' : 'Сейчас'}</h3>
          <Status channel={channel} settings={working} />
          {pending && (
            <>
              <h3 className={resource.warning}>
                <Clock size={15} aria-hidden /> Ожидает перезапуска
              </h3>
              <Status channel={channel} settings={pending} />
            </>
          )}
        </aside>
      </div>
    </section>
  );
}
