import { DeliveryWarning } from '../../../shared/ui/DeliveryWarning';
import { useQuery } from '@tanstack/react-query';
import { Fragment, useState } from 'react';
import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import type { DeliveryIssue, GroupListItem } from '../../../shared/api';
import { channels } from '../../../shared/recipients';
import { linkTo } from '../../../shared/routes';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import { recipients, scopeOptions } from '../api/options';
import { changes, events, type issuesFor, type Values } from '../model/form';
import css from './AlertForm.module.css';

const labels = {
  name: 'Имя',
  enabled: 'Активность',
  scope: 'Охват',
  events: 'События',
  recipient: 'Получатель',
  cooldown_minutes: 'Пауза, мин',
};
const scopes = { all: 'Все отчёты', reports: 'Выбранные отчёты', groups: 'Группы доступа' };

function show(value: Values[keyof Values]) {
  if (typeof value === 'boolean') return value ? 'Включено' : 'Выключено';
  if (Array.isArray(value)) return value.map((event) => events[event]).join(', ') || '—';
  if (typeof value === 'object') return [scopes[value.kind], ...(value.ids ?? [])].join(' · ');
  return value || '—';
}

export function Differences({ input, current }: { input: Values; current: Values }) {
  const keys = changes(input, current);
  return (
    <>
      <h3>Сверьте изменения перед повторной записью</h3>
      {keys.length ? (
        <dl className={styles.values}>
          {keys.map((key) => (
            <Fragment key={key}>
              <dt>{labels[key]}</dt>
              <dd>
                В форме — {show(input[key])}
                <br />
                На сервере — {show(current[key])}
              </dd>
            </Fragment>
          ))}
        </dl>
      ) : (
        <p>Значения совпадают.</p>
      )}
    </>
  );
}

type Props = {
  savedIssue?: DeliveryIssue;
  input: Values;
  create: boolean;
  issues: ReturnType<typeof issuesFor>;
  writable: boolean;
  pending: boolean;
  blocked: boolean;
  onChange: (value: Values) => void;
  onSave: () => void;
};

function toggle<T>(items: T[], value: T) {
  return items.includes(value) ? items.filter((item) => item !== value) : [...items, value];
}

function Choices({
  items,
  ids,
  reports,
  onSelect,
}: {
  items: GroupListItem[];
  ids: string[];
  reports: boolean;
  onSelect?: (ids: string[]) => void;
}) {
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(0);
  const filtered = items.filter((item) => item.name.toLowerCase().includes(search.toLowerCase()));
  const size = 50;
  const start = Math.min(page, Math.max(0, Math.ceil(filtered.length / size) - 1)) * size;
  return (
    <div>
      {items.length > size && (
        <label>
          Поиск по имени
          <input
            type="search"
            onKeyDown={(event) => {
              if (event.key === 'Enter') event.preventDefault();
            }}
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(0);
            }}
          />
        </label>
      )}
      <p>
        Выбрано {ids.length}. {filtered.length === 0 && 'Нет доступных вариантов.'}
      </p>
      <div className={css.choices}>
        {filtered.slice(start, start + size).map(({ id, name }) => (
          <div key={id} className={css.choice}>
            <label className={css.check}>
              <input
                type="checkbox"
                checked={ids.includes(id)}
                disabled={!onSelect}
                onChange={() => onSelect?.(toggle(ids, id))}
              />
              {name}
            </label>
            {reports && ids.includes(id) && (
              <Link to={linkTo('/reports/:id/edit', { id })} aria-label={'Открыть отчёт ' + name}>
                Открыть
              </Link>
            )}
          </div>
        ))}
      </div>
      {filtered.length > size && (
        <div className={form.actions}>
          <button type="button" disabled={!start} onClick={() => setPage(start / size - 1)}>
            Назад
          </button>
          <span>
            {start / size + 1} из {Math.ceil(filtered.length / size)}
          </span>
          <button
            type="button"
            disabled={start + size >= filtered.length}
            onClick={() => setPage(start / size + 1)}
          >
            Далее
          </button>
        </div>
      )}
    </div>
  );
}

export function AlertForm({
  savedIssue,
  input,
  create,
  issues,
  writable,
  pending,
  blocked,
  onChange,
  onSave,
}: Props) {
  const { version, state, clearFailure } = useSessionState();
  const { kind, ids = [] } = input.scope;
  const denied = state.failure?.path;
  const active = state.status === 'authenticated';
  const admin = active && state.me.role === 'admin';
  const recipientPath = '/api/v1/recipients';
  const scopePath = '/api/v1/' + kind;
  const options = { gcTime: 0, retry: false };
  const targets = useQuery({
    ...options,
    queryKey: ['recipients', version, 'alerts'],
    refetchOnWindowFocus: true,
    queryFn: ({ signal }) => recipients(signal),
    enabled: active && denied !== recipientPath,
  });
  const scope = useQuery({
    ...options,
    queryKey: [kind, version, 'alerts'],
    queryFn: ({ signal }) => scopeOptions(kind, signal),
    enabled: active && kind !== 'all' && denied !== scopePath,
  });
  const available = targets.isSuccess && denied !== recipientPath ? targets.data : undefined;
  const choices = scope.isSuccess && denied !== scopePath ? scope.data : undefined;
  const chosen = available?.find((row) => row.id === input.recipient);
  const issue = chosen ? chosen.delivery_issue : available && savedIssue;
  const availableIds = new Set(choices?.map((item) => item.id));
  const selectedIds = new Set(ids);
  const missing = choices ? ids.filter((id) => !availableIds.has(id)) : [];
  const disabled =
    blocked ||
    pending ||
    !writable ||
    !available ||
    (kind === 'all' && !admin) ||
    !!(input.recipient && !chosen) ||
    (kind !== 'all' && (!choices || !!missing.length));
  function field(key: keyof Values) {
    const invalid = issues.some((i) => i.key === key);
    return {
      id: 'rule-' + key,
      'aria-invalid': invalid,
      'aria-describedby': invalid ? 'error-' + key : undefined,
    };
  }
  function message(key: keyof Values) {
    const issue = issues.find((i) => i.key === key);
    return (
      issue && (
        <p role="alert" id={'error-' + key}>
          {issue.message}
        </p>
      )
    );
  }
  function status(query: typeof targets | typeof scope, path: string) {
    if (denied === path)
      return (
        <button type="button" onClick={() => clearFailure(path)}>
          Повторить загрузку
        </button>
      );
    if (query.isPending) return <p role="status">Загружаем справочник…</p>;
    const { error } = query;
    return (
      error && (
        <div role="alert">
          {error.message}
          <button type="button" onClick={() => void query.refetch()}>
            Повторить загрузку
          </button>
        </div>
      )
    );
  }
  const setIds = (ids: string[]) => onChange({ ...input, scope: { kind, ids } });
  return (
    <form
      className={form.form}
      autoComplete="off"
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        if (!disabled) onSave();
      }}
    >
      {!!issues.length && (
        <ul role="alert">
          {issues.map(({ key, message }, index) => (
            <li key={index}>
              {Object.hasOwn(labels, key) ? (
                <button
                  type="button"
                  onClick={() => document.getElementById('rule-' + key)?.focus()}
                >
                  {labels[key as keyof Values]} · {message}
                </button>
              ) : (
                message
              )}
            </li>
          ))}
        </ul>
      )}
      <fieldset disabled={pending}>
        <div className={css.identity}>
          <label>
            Имя *
            <input
              {...field('name')}
              disabled={!writable}
              required
              value={input.name}
              onChange={(e) => onChange({ ...input, name: e.target.value })}
            />
          </label>
          <label className={css.check}>
            <input
              {...field('enabled')}
              disabled={!writable}
              type="checkbox"
              checked={input.enabled}
              onChange={(e) => onChange({ ...input, enabled: e.target.checked })}
            />
            Включено
          </label>
        </div>
        {message('name')}
        {message('enabled')}
        <label>
          Охват *
          <select
            {...field('scope')}
            disabled={!writable}
            required
            value={kind}
            onChange={(e) => onChange({ ...input, scope: { kind: e.target.value as typeof kind } })}
          >
            {Object.entries(scopes)
              .filter(([key]) => key !== 'all' || admin || kind === 'all')
              .map(([key, label]) => (
                <option key={key} value={key} disabled={key === 'all' && !admin}>
                  {label}
                </option>
              ))}
          </select>
        </label>
        {kind === 'all' && !admin && writable && (
          <p role="alert">
            Только администратор может выбрать все отчёты. Укажите доступные отчёты или группы.
          </p>
        )}
        {kind !== 'all' && (
          <>
            {status(scope, scopePath)}
            {choices && (
              <Choices
                key={kind}
                items={writable ? choices : choices.filter((item) => selectedIds.has(item.id))}
                ids={ids}
                reports={kind === 'reports'}
                onSelect={writable ? setIds : undefined}
              />
            )}
            {missing.map((id) => (
              <p key={id} role="alert">
                Недоступный объект{' '}
                {writable && (
                  <button type="button" onClick={() => setIds(toggle(ids, id))}>
                    Убрать
                  </button>
                )}
              </p>
            ))}
          </>
        )}
        {message('scope')}
        <fieldset disabled={!writable}>
          <legend>События * · выберите хотя бы одно</legend>
          <div className={css.events}>
            {(Object.keys(events) as Values['events']).map((event, index) => (
              <label className={css.check} key={event}>
                <input
                  {...(index === 0 ? field('events') : {})}
                  type="checkbox"
                  checked={input.events.includes(event)}
                  onChange={() => onChange({ ...input, events: toggle(input.events, event) })}
                />
                {events[event]}
              </label>
            ))}
          </div>
        </fieldset>
        {message('events')}
        <div className={form.row}>
          <label>
            Получатель *
            <select
              {...field('recipient')}
              disabled={!writable}
              required
              value={input.recipient}
              onChange={(e) => {
                onChange({ ...input, recipient: e.target.value });
                void targets.refetch();
              }}
            >
              <option value="">{create ? 'Выберите получателя' : 'Недоступный получатель'}</option>
              {input.recipient && !chosen && (
                <option disabled value={input.recipient}>
                  Недоступный получатель
                </option>
              )}
              {available?.map((row) => (
                <option key={row.id} value={row.id}>
                  {row.name} · {channels[row.type]}
                  {row.available === false && ' · отправка недоступна'}
                </option>
              ))}
            </select>
          </label>
          <label>
            Пауза, мин *
            <input
              {...field('cooldown_minutes')}
              disabled={!writable}
              type="number"
              min={1}
              max={1440}
              step={1}
              required
              value={input.cooldown_minutes}
              onChange={(e) => onChange({ ...input, cooldown_minutes: e.target.value })}
            />
          </label>
        </div>
        {message('recipient')}
        {message('cooldown_minutes')}
        {status(targets, recipientPath)}
        {issue && (
          <div role="status">
            <DeliveryWarning issue={issue} />
          </div>
        )}
        {(!create || input.recipient) && available && !chosen && (
          <p role="alert">Получатель недоступен. Выберите другого.</p>
        )}
        {available?.length === 0 && (
          <p>
            Нет подходящих получателей. <Link to="/recipients">К получателям</Link>
          </p>
        )}
        <p>
          {chosen?.actions?.view && !chosen.delivery_issue?.recipient_id && (
            <>
              <Link to={linkTo('/recipients/:id', { id: chosen.id })}>Открыть получателя</Link>
              {' · '}
            </>
          )}
          Для оповещений доступны Telegram, MAX и email. SMB предназначен для файлов.
        </p>
        <p>
          Пауза между повторами — от 1 до 1440 минут, по умолчанию 15. О восстановлении сообщаем при
          первом успехе после сбоя без ожидания паузы.
        </p>
        {writable && (
          <div className={form.actions}>
            <button type="submit" className={form.save} disabled={disabled}>
              {create ? 'Создать правило' : 'Сохранить'}
            </button>
            <p>* Обязательные поля</p>
          </div>
        )}
      </fieldset>
    </form>
  );
}
