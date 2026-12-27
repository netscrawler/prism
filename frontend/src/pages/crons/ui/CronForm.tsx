import { Fragment, useRef } from 'react';
import { useSessionState } from '../../../entities/session';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import {
  cronExpression,
  scheduleFor,
  type issuesFor,
  type Schedule,
  type Values,
} from '../model/form';
import { ScheduleFields } from './ScheduleFields';

const labels = {
  name: 'Имя',
  description: 'Описание',
  cron: 'Выражение cron',
  enabled: 'Активность',
};
function show(value: Values[keyof Values]) {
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
  partial?: Schedule | null;
  create: boolean;
  issues: ReturnType<typeof issuesFor>;
  writable: boolean;
  pending: boolean;
  blocked: boolean;
  onChange: (value: Values, partial?: Schedule | null) => void;
  onSave: () => void;
};

export function CronForm({
  input,
  partial,
  create,
  issues,
  writable,
  pending,
  blocked,
  onChange,
  onSave,
}: Props) {
  const { state } = useSessionState();
  const timeField = useRef<HTMLInputElement>(null);
  if (state.status !== 'authenticated') return null;
  const schedule = partial ?? scheduleFor(input.cron);
  function choose(schedule: Schedule) {
    const cron = cronExpression(schedule, input.cron);
    if (cron) onChange({ ...input, cron }, null);
    else onChange(input, schedule);
  }
  function manual(cron: string) {
    // Набранные без минут часы остаются на экране даже при пустом value.
    if (timeField.current?.validity.badInput) timeField.current.value = '';
    onChange({ ...input, cron }, null);
  }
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
        if (writable && !blocked && !pending && timeField.current?.reportValidity() !== false)
          onSave();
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
        <ScheduleFields
          schedule={schedule ?? { time: '', days: '' }}
          manual={!!input.cron && !schedule}
          writable={writable}
          choose={choose}
          zone={state.me.report_timezone}
          timeField={timeField}
        />
        {partial && (
          <div className={styles.row}>
            <p role="status">Завершите выбор параметров запуска или измените выражение вручную.</p>
            {writable && (
              <button type="button" onClick={() => manual(input.cron)}>
                Отменить выбор
              </button>
            )}
          </div>
        )}
        <label>
          Выражение cron
          <input
            {...field('cron')}
            required
            value={input.cron}
            readOnly={!writable}
            placeholder="0 9 * * 1-5"
            onChange={(event) => manual(event.target.value)}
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
