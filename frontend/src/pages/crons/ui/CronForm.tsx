import { Fragment } from 'react';
import { runDate } from '../../../entities/run';
import { useSessionState } from '../../../entities/session';
import type { Cron } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import type { issuesFor, Values } from '../model/form';

const labels = {
  name: 'Имя',
  description: 'Описание',
  cron: 'Выражение cron',
  event_type: 'Событие',
  enabled: 'Активность',
};
const events = ['Генерация отчёта', 'Удаление отправленных сообщений'];

function show(value: Values[keyof Values]) {
  if (typeof value === 'number') return events[value];
  if (typeof value === 'boolean') return value ? 'Включено' : 'Выключено';
  return value || '—';
}

export function Differences({ input, current }: { input: Values; current: Values }) {
  const keys = (Object.keys(labels) as (keyof Values)[]).filter(
    (key) => input[key] !== current[key],
  );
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
  input: Values;
  create: boolean;
  issues: ReturnType<typeof issuesFor>;
  writable: boolean;
  pending: boolean;
  blocked: boolean;
  onChange: (value: Values) => void;
  onSave: () => void;
};

export function CronForm({
  input,
  create,
  issues,
  writable,
  pending,
  blocked,
  onChange,
  onSave,
}: Props) {
  const { state } = useSessionState();
  if (state.status !== 'authenticated') return null;
  function message(key: keyof Values) {
    const issue = issues.find((item) => item.key === key);
    return (
      issue && (
        <p role="alert" id={'error-' + key}>
          {issue.message}
        </p>
      )
    );
  }
  function field(key: keyof Values) {
    const invalid = issues.some((issue) => issue.key === key);
    return {
      id: 'cron-' + key,
      'aria-invalid': invalid,
      'aria-describedby': invalid ? 'error-' + key : key === 'cron' ? 'cron-help' : undefined,
    };
  }
  return (
    <form
      className={form.form}
      autoComplete="off"
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        if (writable && !blocked && !pending) onSave();
      }}
    >
      {!!issues.length && (
        <ul role="alert">
          {issues.map(({ key, message }, index) => (
            <li key={index}>
              {Object.hasOwn(labels, key) ? (
                <button
                  type="button"
                  onClick={() => document.getElementById('cron-' + key)?.focus()}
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
        <p>
          {create
            ? 'Имя и выражение cron обязательны. По умолчанию расписание выключено.'
            : 'Имя изменить нельзя. Выражение cron обязательно.'}
        </p>
        <label>
          Имя
          <input
            {...field('name')}
            required
            value={input.name}
            readOnly={!create || !writable}
            onChange={(event) => onChange({ ...input, name: event.target.value })}
          />
        </label>
        {message('name')}
        <label>
          Описание
          <textarea
            {...field('description')}
            rows={2}
            value={input.description ?? ''}
            readOnly={!writable}
            onChange={(event) => onChange({ ...input, description: event.target.value || null })}
          />
        </label>
        {message('description')}
        <div className={form.row}>
          <label>
            Событие
            <select
              {...field('event_type')}
              value={input.event_type}
              disabled={!writable}
              onChange={(event) =>
                onChange({ ...input, event_type: event.target.value === '1' ? 1 : 0 })
              }
            >
              {events.map((event, index) => (
                <option value={index} key={event}>
                  {event}
                </option>
              ))}
            </select>
          </label>
          {message('event_type')}
          <label>
            Активность
            <select
              {...field('enabled')}
              value={String(input.enabled)}
              disabled={!writable}
              onChange={(event) => onChange({ ...input, enabled: event.target.value === 'true' })}
            >
              <option value="true">Включено</option>
              <option value="false">Выключено</option>
            </select>
          </label>
          {message('enabled')}
        </div>
        <label>
          Выражение cron
          <input
            {...field('cron')}
            required
            value={input.cron}
            readOnly={!writable}
            placeholder="0 9 * * 1-5"
            onChange={(event) => onChange({ ...input, cron: event.target.value })}
          />
        </label>
        {message('cron')}
        <p id="cron-help">
          Минута (0–59), час (0–23), день месяца (1–31), месяц (1–12), день недели (0–6, воскресенье
          — 0). Зона отчётов — {state.me.report_timezone}. Секунды, TZ, CRON_TZ и макросы запрещены.
        </p>
        {writable && (
          <div className={form.actions}>
            <button type="submit" className={form.save} disabled={blocked}>
              {create ? 'Создать расписание' : 'Сохранить'}
            </button>
          </div>
        )}
      </fieldset>
    </form>
  );
}

export function NextRuns({ cron, zone }: { cron: Cron; zone: string }) {
  return (
    <>
      <h3>Ближайшие срабатывания</h3>
      <p>
        {zone} ·{' '}
        {cron.enabled ? 'По сохранённому расписанию' : 'Расписание выключено. Предпросмотр'}
      </p>
      {cron.next_runs.length ? (
        <ul>
          {cron.next_runs.map((instant) => (
            <li key={instant}>
              <time dateTime={instant}>
                {runDate(instant, zone)}
                <br />
                UTC · {runDate(instant, 'UTC')}
              </time>
            </li>
          ))}
        </ul>
      ) : (
        <p>Нет ближайших срабатываний.</p>
      )}
    </>
  );
}
