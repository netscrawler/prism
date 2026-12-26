import { Popover } from '@mantine/core';
import { DatePicker } from '@mantine/dates';
import '@mantine/dates/styles.css';
import 'dayjs/locale/ru';
import { CalendarDays, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import styles from './CreatedPeriod.module.css';

export const emptyPeriod = { from: '', to: '', manualEndTime: '', suggestedEnd: false };

type Props = typeof emptyPeriod & {
  id: string;
  label: string;
  zone: string;
  seconds?: boolean;
  onChange: (period: typeof emptyPeriod) => void;
  error: string | undefined;
};

function date(value: string) {
  return value.slice(0, 10).split('-').reverse().join('.');
}

export function periodSummary(from: string, to: string, zone: string) {
  return [
    from && 'с ' + date(from) + ' ' + from.slice(11),
    to && 'до ' + date(to) + ' ' + to.slice(11),
    zone,
  ]
    .filter(Boolean)
    .join(' ');
}

function withTime(day: string | null, time: string) {
  return day ? day + 'T' + (time || '00:00') : '';
}

function nextDay(day: string) {
  const date = new Date(day);
  date.setUTCDate(date.getUTCDate() + 1);
  return date.toISOString().slice(0, 10);
}

export function CreatedPeriod({
  id,
  label,
  zone,
  seconds,
  from,
  to,
  suggestedEnd,
  manualEndTime,
  onChange,
  error,
}: Props) {
  const [opened, setOpened] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!opened || !trigger.current) return;
    const observer = new IntersectionObserver(([entry]) => {
      if (entry && !entry.isIntersecting) setOpened(false);
    });
    observer.observe(trigger.current);
    return () => observer.disconnect();
  }, [opened]);

  const start = from.slice(0, 10) || null;
  const end = to.slice(0, 10) || null;
  const message = error && (
    <div role="alert" id={id + '-error'} className={styles.error}>
      {error}
    </div>
  );
  const summary = periodSummary(from, to, zone);

  function boundary(first: boolean) {
    const value = first ? from : to;
    const day = first || suggestedEnd ? start : end;
    function change(next: string) {
      if (first && !next && !to) onChange(emptyPeriod);
      else if (first)
        onChange({ from: next, to, manualEndTime, suggestedEnd: !!next && suggestedEnd });
      else onChange({ from, to: next, manualEndTime: next.slice(11), suggestedEnd: false });
    }
    return (
      <div className={styles.boundary}>
        <span>
          {first ? 'С' : 'До'} {date(value) || '—'}
        </span>
        <input
          type="time"
          step={seconds ? 1 : 60}
          aria-label={first ? 'Время начала' : 'Время окончания'}
          aria-invalid={!!error}
          aria-describedby={error ? id + '-error' : undefined}
          disabled={!value}
          value={value.slice(11)}
          onChange={(event) => change(withTime(day, event.target.value))}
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
            ref={trigger}
            title={from || to ? summary : undefined}
            type="button"
            aria-label={label}
            aria-invalid={!!error}
            aria-describedby={error ? id + '-summary ' + id + '-error' : id + '-summary'}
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
            onChange={([a, b]) => {
              const lastDay = start ? b : end;
              const suggest = !!a && a === b && !manualEndTime;
              onChange({
                from: withTime(a, from.slice(11)),
                to: withTime(suggest ? nextDay(a) : lastDay, manualEndTime),
                manualEndTime,
                suggestedEnd: suggest,
              });
            }}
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
          {message}
          <div className={styles.footer}>
            <span>
              {zone}
              <br />
              Конец не включается
            </span>
            <button type="button" disabled={!!error} onClick={() => setOpened(false)}>
              Готово
            </button>
          </div>
        </Popover.Dropdown>
      </Popover>
      {!opened && message}
    </div>
  );
}
