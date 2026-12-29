import { DeliveryWarning } from '../../../shared/ui/DeliveryWarning';
import { useQuery } from '@tanstack/react-query';
import { Fragment, useRef, useState } from 'react';
import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import type { DeliveryIssue } from '../../../shared/api';
import { alertScopes, channels } from '../../../shared/recipients';
import { linkTo } from '../../../shared/routes';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import { recipients, scopeOptions, type ScopeOption } from '../api/options';
import { changes, events, eventsFor, type issuesFor, type Values } from '../model/form';
import { PanelFields } from './PanelFields';
import css from './AlertForm.module.css';

const labels = {
  name: 'Имя',
  enabled: 'Активность',
  scope: 'Охват',
  events: 'События',
  recipient: 'Получатель',
  cooldown_minutes: 'Пауза, мин',
};

function show(value: Values[keyof Values]) {
  if (typeof value === 'boolean') return value ? 'Включено' : 'Выключено';
  if (Array.isArray(value)) return value.map((event) => events[event]).join(', ') || '—';
  if (typeof value === 'object' && value.panel) {
    const p = value.panel;
    return [
      value.ids?.[0],
      p.id,
      p.column,
      p.operator === 'gt' ? 'выше' : 'ниже',
      p.threshold,
      p.duration_minutes + ' мин',
      p.cron_id,
    ].join(' · ');
  }
  if (typeof value === 'object') return [alertScopes[value.kind], ...(value.ids ?? [])].join(' · ');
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

function optionName({ title, name, archived }: ScopeOption) {
  return [title, name, archived && '· в архиве'].filter(Boolean).join(' ');
}

function optionLabel({ title, name, archived }: ScopeOption) {
  if (title === undefined) return name;
  return (
    <>
      {title} <code>{name}</code>
      {archived && ' · в архиве'}
    </>
  );
}

function openReport(item: ScopeOption) {
  return (
    <Link
      to={linkTo('/reports/:id', { id: item.id })}
      aria-label={'Открыть отчёт ' + optionName(item)}
    >
      Открыть
    </Link>
  );
}

function Choices({
  items,
  ids,
  reports,
  onSelect,
}: {
  items: ScopeOption[] | undefined;
  ids: string[];
  reports: boolean;
  onSelect?: (ids: string[]) => void;
}) {
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(0);
  const searchField = useRef<HTMLInputElement>(null);
  if (!items) return <p role="status">Загружаем справочник…</p>;
  const needle = search.trim().toLowerCase();
  const selected = new Set(ids);
  const chosen = items.filter(({ id }) => selected.has(id));
  const filtered = (onSelect ? items : chosen).filter((item) =>
    optionName(item).toLowerCase().includes(needle),
  );
  const size = 50;
  const start = Math.min(page, Math.max(0, Math.ceil(filtered.length / size) - 1)) * size;
  return (
    <div>
      <label>
        {reports ? 'Поиск по заголовку или имени' : 'Поиск по имени'}
        <input
          ref={searchField}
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
      <p>Выбрано {ids.length}.</p>
      {onSelect && chosen.length > 0 && (
        <div className={css.choices}>
          {chosen.map((item) => (
            <div key={item.id} className={css.choice}>
              <span>{optionLabel(item)}</span>
              <button
                type="button"
                aria-label={'Убрать ' + optionName(item)}
                onClick={() => {
                  onSelect(toggle(ids, item.id));
                  searchField.current?.focus();
                }}
              >
                Убрать
              </button>
              {reports && openReport(item)}
            </div>
          ))}
        </div>
      )}
      {!filtered.length && (
        <p role="status">{needle ? 'Нет совпадений.' : 'Нет доступных вариантов.'}</p>
      )}
      <div className={css.choices}>
        {filtered.slice(start, start + size).map((item) => (
          <div key={item.id} className={css.choice}>
            <label className={css.check}>
              <input
                type="checkbox"
                checked={selected.has(item.id)}
                disabled={!onSelect}
                onChange={() => onSelect?.(toggle(ids, item.id))}
              />
              <span>{optionLabel(item)}</span>
            </label>
            {reports && !onSelect && openReport(item)}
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
  const { kind, ids = [], panel } = input.scope;
  const hasDirectory = kind !== 'all' && kind !== 'panel';
  const selections = useRef<Record<Exclude<typeof kind, 'all' | 'panel'>, string[]>>({
    reports: [],
    groups: [],
    datasets: [],
  });
  const denied = state.failure?.path;
  const active = state.status === 'authenticated';
  const admin = active && state.me.role === 'admin';
  const recipientPath = '/api/v1/recipients';
  const scopePath = '/api/v1/' + kind;
  const options = { gcTime: 0, retry: false, refetchOnWindowFocus: true };
  const targets = useQuery({
    ...options,
    queryKey: ['recipients', version, 'alerts'],
    queryFn: ({ signal }) => recipients(signal),
    enabled: active && denied !== recipientPath,
  });
  const scope = useQuery({
    ...options,
    queryKey: [kind, version, 'alerts'],
    queryFn: ({ signal }) => scopeOptions(kind, signal),
    enabled: active && hasDirectory && denied !== scopePath,
  });
  const available = targets.isSuccess && denied !== recipientPath ? targets.data : undefined;
  const choices = scope.isSuccess && denied !== scopePath ? scope.data : undefined;
  const chosen = available?.find((row) => row.id === input.recipient);
  const issue = chosen ? chosen.delivery_issue : available && savedIssue;
  const availableIds = new Set(choices?.map((item) => item.id));
  const missing = choices && !scope.isFetching ? ids.filter((id) => !availableIds.has(id)) : [];
  const disabled =
    blocked ||
    pending ||
    !writable ||
    !available ||
    (kind === 'all' && !admin) ||
    !!(input.recipient && !chosen) ||
    (hasDirectory && (scope.isFetching || !choices || !!missing.length));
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
  function switchScope(next: typeof kind) {
    if (next === 'panel') return;
    if (hasDirectory) selections.current[kind] = ids;
    const scope = next === 'all' ? { kind: next } : { kind: next, ids: selections.current[next] };
    const allowed = eventsFor(next);
    onChange({ ...input, scope, events: input.events.filter((event) => allowed.includes(event)) });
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
                  onClick={() => {
                    const field = document.getElementById('rule-' + key);
                    (
                      field?.querySelector<HTMLElement>('input:invalid, select:invalid') ?? field
                    )?.focus();
                  }}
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
        {panel && ids[0] ? (
          <PanelFields
            dashboard={ids[0]}
            panel={panel}
            writable={writable}
            change={(next) => onChange({ ...input, scope: { ...input.scope, panel: next } })}
          />
        ) : (
          <label>
            Охват *
            <select
              {...field('scope')}
              disabled={!writable}
              required
              value={kind}
              onChange={(e) => switchScope(e.target.value as typeof kind)}
            >
              {Object.entries(alertScopes)
                .filter(([key]) => key !== 'panel' && (key !== 'all' || admin || kind === 'all'))
                .map(([key, label]) => (
                  <option key={key} value={key} disabled={key === 'all' && !admin}>
                    {label}
                  </option>
                ))}
            </select>
          </label>
        )}
        {kind === 'all' && !admin && writable && (
          <p role="alert">
            Только администратор может выбрать все отчёты. Укажите доступные отчёты, группы или
            наборы данных.
          </p>
        )}
        {hasDirectory && (
          <>
            {status(scope, scopePath)}
            {choices && (
              <Choices
                key={kind}
                items={scope.isFetching ? undefined : choices}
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
            {eventsFor(kind).map((event, index) => (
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
        <div className={form.row + ' ' + css.target}>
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
          Пауза между повторами — от 1 до 1440 минут, по умолчанию 15.{' '}
          {!panel && 'О восстановлении сообщаем при первом успехе после сбоя без ожидания паузы.'}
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
