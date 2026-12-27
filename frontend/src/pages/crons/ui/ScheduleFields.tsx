import type { RefObject } from 'react';
import form from '../../../shared/ui/ResourceForm.module.css';
import { dates, hours, steps, type Schedule } from '../model/form';
import css from './CronForm.module.css';

const weekdays = [
  'Понедельник',
  'Вторник',
  'Среда',
  'Четверг',
  'Пятница',
  'Суббота',
  'Воскресенье',
];
const months = [
  'Январь',
  'Февраль',
  'Март',
  'Апрель',
  'Май',
  'Июнь',
  'Июль',
  'Август',
  'Сентябрь',
  'Октябрь',
  'Ноябрь',
  'Декабрь',
];
const weekdayLabels = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'];

type Props = {
  schedule: Schedule;
  zone: string;
  manual: boolean;
  writable: boolean;
  choose: (value: Schedule) => void;
  timeField: RefObject<HTMLInputElement | null>;
};

export function ScheduleFields({ schedule, zone, manual, writable, choose, timeField }: Props) {
  const { days, time, interval } = schedule;
  const frequency = schedule.dates
    ? days === '*'
      ? 'dates'
      : 'either'
    : Array.isArray(days)
      ? 'custom'
      : days;
  function change(part: Partial<Schedule>) {
    choose({ ...schedule, ...part });
  }
  function checkTime() {
    if (timeField.current?.validity.badInput) change({ time: '' });
  }
  function setFrequency(value: string) {
    const dates = value === 'dates' || value === 'either' ? (schedule.dates ?? []) : undefined;
    if (value === 'custom' || value === 'either') {
      change({ days: Array.isArray(days) ? days : [], dates });
    } else {
      change({ days: value === '1-5' ? value : '*', dates });
    }
  }
  function buttons(
    field: 'days' | 'dates' | 'months',
    label: string,
    items: string[],
    labels?: string[],
  ) {
    const values = schedule[field];
    if (!Array.isArray(values)) return;
    return (
      <div className={css.choices} role="group" aria-label={label}>
        {items.map((name, i) => {
          const value = String(field === 'days' ? (i + 1) % 7 : i + 1);
          const selected = values.includes(value);
          return (
            <button
              type="button"
              className={css.day}
              key={value}
              aria-label={name}
              aria-pressed={selected}
              onClick={() =>
                change({
                  [field]: selected
                    ? values.filter((v) => v !== value)
                    : [...values, value].sort((a, b) => Number(a) - Number(b)),
                })
              }
            >
              {labels?.[i] ?? name.slice(0, 3)}
            </button>
          );
        })}
      </div>
    );
  }
  function part(key: keyof NonNullable<Schedule['interval']>, label: string) {
    if (!interval) return;
    return (
      <label>
        {label}
        <select
          value={interval[key]}
          onChange={(event) => change({ interval: { ...interval, [key]: event.target.value } })}
        >
          <option value="">Выберите</option>
          {(key === 'step' ? steps : hours).map(({ value }) => (
            <option key={value} value={value}>
              {value}
            </option>
          ))}
        </select>
      </label>
    );
  }
  return (
    <fieldset disabled={!writable}>
      <div className={form.row + ' ' + css.calendar}>
        <label>
          Периодичность
          <select value={frequency} onChange={(event) => setFrequency(event.target.value)}>
            <option value="" disabled>
              {manual ? 'Вручную' : 'Выберите периодичность'}
            </option>
            <option value="*">Ежедневно</option>
            <option value="1-5">По будням</option>
            <option value="custom">По дням недели</option>
            <option value="dates">По числам месяца</option>
            <option value="either">По дням недели или числам</option>
          </select>
        </label>
        <label>
          Месяцы
          <select
            value={schedule.months ? 'custom' : '*'}
            onChange={(event) => change({ months: event.target.value === '*' ? undefined : [] })}
          >
            <option value="*">Все месяцы</option>
            <option value="custom">Выбрать месяцы</option>
          </select>
        </label>
      </div>
      {buttons('months', 'Месяцы запуска', months)}
      {buttons('days', 'Дни недели', weekdays, weekdayLabels)}
      {frequency === 'either' && (
        <p>Запуск в каждый выбранный день недели или в указанное число месяца.</p>
      )}
      {buttons(
        'dates',
        'Числа месяца',
        dates.map((d) => d.value + ' число'),
        dates.map((d) => d.value),
      )}
      <div className={form.row}>
        <label>
          Режим запуска
          <select
            value={interval ? 'interval' : 'time'}
            onChange={(event) =>
              change({
                time: '',
                interval:
                  event.target.value === 'interval' ? { step: '', from: '', to: '' } : undefined,
              })
            }
          >
            <option value="time">В указанное время</option>
            <option value="interval">С интервалом</option>
          </select>
        </label>
        {interval ? (
          <>
            {part('step', 'Интервал, минут')}
            {part('from', 'С часа')}
            {part('to', 'По час включительно')}
          </>
        ) : (
          <label>
            Время запуска · {zone}
            <input
              ref={timeField}
              type="time"
              onKeyUp={checkTime}
              onBlur={checkTime}
              value={time}
              onChange={(event) => change({ time: event.target.value })}
            />
          </label>
        )}
      </div>
      {interval && <p>Шаг отсчитывается с начала каждого часа.</p>}
      {interval && Number(interval.from) > Number(interval.to) && interval.to && (
        <p role="alert">Конечный час должен быть не раньше начального.</p>
      )}
    </fieldset>
  );
}
