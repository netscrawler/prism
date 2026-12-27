import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, CircleCheck, Clock, RefreshCw } from 'lucide-react';
import { Fragment, useRef, useState } from 'react';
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

const channels = { smtp: 'Почта SMTP', smb: 'Сетевая папка SMB' };
const names = {
  enabled: 'Состояние канала',
  host: 'Сервер SMTP',
  port: 'Порт',
  email: 'Адрес отправителя',
  address: 'Адрес SMB с портом',
  user: 'Пользователь',
  domain: 'Домен',
  share: 'Сетевая папка',
};
const fields = {
  smtp: ['host', 'port', 'email'],
  smb: ['address', 'user', 'domain', 'share'],
} as const;
type Draft = IntegrationInputWritable;
type Failure = ReturnType<typeof apiError>;

function initial({ state }: Snapshot): IntegrationSettings {
  return state.pending ?? state.active ?? { enabled: false, has_password: false };
}

function values(settings: IntegrationSettings, channel: Channel): Draft {
  const result: Draft = { enabled: settings.enabled };
  for (const key of fields[channel]) result[key] = settings[key] ?? '';
  return result;
}

function Status({ settings, channel }: { settings: IntegrationSettings | null; channel: Channel }) {
  if (!settings?.enabled) return <p>Отключено</p>;
  return (
    <dl className={resource.values}>
      {fields[channel].map(
        (key) =>
          settings[key] && (
            <Fragment key={key}>
              <dt>{names[key]}</dt>
              <dd>{settings[key]}</dd>
            </Fragment>
          ),
      )}
      <dt>Пароль</dt>
      <dd>{settings.has_password ? 'Задан' : 'Не задан'}</dd>
    </dl>
  );
}

export function Integrations() {
  const [search] = useSearchParams();
  const channel = search.get('channel') === 'smb' ? 'smb' : 'smtp';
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
  const [result, setResult] = useState<'checked' | 'saved'>();
  const checked = result === 'checked';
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
        {(['smtp', 'smb'] as const).map((id) => (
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
  const changed = fields[channel].some((key) => input[key] !== original[key]);
  const needsPassword = !settings.has_password || changed;
  const conflict = current && current.etag !== base.etag;
  const latest = current ?? base;
  const server = values(initial(latest), channel);
  const { error_code, active: working, pending } = latest.state;

  function edit(next: Draft, target = base) {
    if (!target) return;
    const before = values(initial(target), channel);
    const dirty = !!next.password || keys.some((key) => before[key] !== next[key]);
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
        input.enabled ? input : { enabled: false },
        save,
      );
      if (!ref.current) return;
      if (updated) {
        client.setQueryData(queryKey, updated);
        setResult('saved');
        setDraft(undefined);
      } else setResult('checked');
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
      ? 'Введите пароль для нового назначения.'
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
              <p>После переноса введите новый пароль заново, если он нужен.</p>
              <RevisionReview
                key={latest.etag}
                disabled={query.isFetching || !!query.error}
                fields={keys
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
                  edit({ ...input, enabled: event.target.value === 'on', password: undefined })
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
                        required={key !== 'domain'}
                        type={key === 'email' ? 'email' : 'text'}
                        autoComplete="off"
                        inputMode={key === 'port' ? 'numeric' : undefined}
                        placeholder={
                          key === 'address' ? 'server:445' : key === 'port' ? '465' : undefined
                        }
                        value={input[key]}
                        onChange={(event) =>
                          edit({ ...input, [key]: event.target.value, password: undefined })
                        }
                      />
                    </label>
                  ))}
                </div>
                <label>
                  Пароль
                  <input
                    required={needsPassword}
                    type="password"
                    autoComplete="new-password"
                    value={input.password ?? ''}
                    onChange={(event) =>
                      edit({ ...input, password: event.target.value || undefined })
                    }
                  />
                </label>
                <p>
                  {needsPassword
                    ? 'Введите пароль для этого назначения.'
                    : 'Оставьте поле пустым, чтобы использовать сохранённый пароль.'}{' '}
                  При изменении назначения введённый пароль сбрасывается.
                </p>
              </>
            ) : (
              <p>После перезапуска доставка через {channel.toUpperCase()} будет отключена.</p>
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
              </p>
            ) : (
              <p>
                Перед сохранением проверьте настройки.{' '}
                {channel === 'smtp'
                  ? 'Письма отправляться не будут.'
                  : 'Файлы записываться не будут.'}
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
