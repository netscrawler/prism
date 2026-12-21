import { Popover } from '@mantine/core';
import { DatePicker } from '@mantine/dates';
import '@mantine/dates/styles.css';
import 'dayjs/locale/ru';
import { CalendarDays, X } from 'lucide-react';
import { useState } from 'react';
import styles from './CreatedPeriod.module.css';

type Props = {
  id: string;
  label: string;
  zone: string;
  seconds?: boolean;
  from: string;
  to: string;
  onChange: (from: string, to: string) => void;
  invalid: boolean;
};

function date(value: string) {
  return value.slice(0, 10).split('-').reverse().join('.');
}

function withTime(day: string | null, time: string) {
  return day ? day + 'T' + (time || '00:00') : '';
}

export function CreatedPeriod({ id, label, zone, seconds, from, to, onChange, invalid }: Props) {
  const [opened, setOpened] = useState(false);
  const start = from.slice(0, 10) || null;
  const end = to.slice(0, 10) || null;
  const summary = [
    from && 'с ' + date(from) + ' ' + from.slice(11),
    to && 'до ' + date(to) + ' ' + to.slice(11),
    zone,
  ]
    .filter(Boolean)
    .join(' ');

  function boundary(first: boolean) {
    const value = first ? from : to;
    const change = (next: string) => (first ? onChange(next, to) : onChange(from, next));
    return (
      <div className={styles.boundary}>
        <span>
          {first ? 'С' : 'До'} {date(value) || '—'}
        </span>
        <input
          type="time"
          step={seconds ? 1 : 60}
          aria-label={first ? 'Время начала' : 'Время окончания'}
          disabled={!value}
          value={value.slice(11)}
          onChange={(event) => change(withTime(value.slice(0, 10), event.target.value))}
        />
        <button
          type="button"
          disabled={!value}
          aria-label={first ? 'Убрать начало' : 'Убрать конец'}
          onClick={() => change('')}
        >
          <X size={15} aria-hidden />
        </button>
      </div>
    );
  }

  return (
    <div className={styles.period}>
      <span>{label}</span>
      <Popover
        id={id}
        opened={opened}
        onChange={setOpened}
        trapFocus
        returnFocus
        transitionProps={{ duration: 0 }}
        middlewares={{ size: true, shift: { crossAxis: true } }}
      >
        <Popover.Target>
          <button
            type="button"
            aria-label={label}
            aria-invalid={invalid}
            aria-describedby={invalid ? id + '-summary ' + id + '-error' : id + '-summary'}
            onClick={() => setOpened(!opened)}
          >
            <CalendarDays size={15} aria-hidden />
            <span id={id + '-summary'}>{from || to ? summary : 'За всё время'}</span>
          </button>
        </Popover.Target>
        <Popover.Dropdown className={styles.panel}>
          <DatePicker
            type="range"
            locale="ru"
            weekendDays={[]}
            allowSingleDateInRange
            withCellSpacing={false}
            classNames={{ calendarHeader: styles.header }}
            defaultDate={start ?? end ?? undefined}
            value={[start, end]}
            onChange={([a, b]) =>
              onChange(withTime(a, from.slice(11)), withTime(start ? b : end, to.slice(11)))
            }
            getDayProps={(day) => ({ 'aria-pressed': day === start || day === end })}
            ariaLabels={{
              nextMonth: 'Следующий месяц',
              previousMonth: 'Предыдущий месяц',
              nextYear: 'Следующий год',
              previousYear: 'Предыдущий год',
              nextDecade: 'Следующее десятилетие',
              previousDecade: 'Предыдущее десятилетие',
            }}
          />
          {boundary(true)}
          {boundary(false)}
          <div className={styles.footer}>
            <span>
              {zone}
              <br />
              Конец не включается
            </span>
            <button type="button" onClick={() => setOpened(false)}>
              Готово
            </button>
          </div>
        </Popover.Dropdown>
      </Popover>
    </div>
  );
}
