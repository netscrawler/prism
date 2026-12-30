import { Popover } from '@mantine/core';
import { DatePicker } from '@mantine/dates';
import '@mantine/dates/styles.css';
import dayjs from 'dayjs';
import 'dayjs/locale/ru';
import { CalendarDays, X } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import styles from './CreatedPeriod.module.css';

export const emptyPeriod = { from: '', to: '', manualEndTime: '' };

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
  const endTime = to.slice(11);
  const end = endTime ? 'до ' + date(to) + ' ' + endTime : 'по ' + date(to) + ' включительно';
  return [from && 'с ' + date(from) + ' ' + from.slice(11), to && end, zone]
    .filter(Boolean)
    .join(' ');
}

function shiftDay(day: string, delta: number) {
  const date = new Date(day);
  date.setUTCDate(date.getUTCDate() + delta);
  return date.toISOString().slice(0, 10);
}

export function exclusiveEnd(to: string) {
  return to.length === 10 ? shiftDay(to, 1) + 'T00:00' : to;
}

export function periodError(from: string, to: string, utc = false) {
  const end = exclusiveEnd(to);
  const format = utc ? /^([01]\d|2[0-3]):[0-5]\d(:[0-5]\d)?$/ : /^([01]\d|2[0-3]):[0-5]\d$/;
  for (const value of [from, end]) {
    if (!value) continue;
    if (!format.test(value.slice(11)))
      return utc ? 'Введите время ЧЧ:ММ или ЧЧ:ММ:СС.' : 'Введите время ЧЧ:ММ.';
    if (!utc && dayjs(value).format('YYYY-MM-DDTHH:mm') !== value)
      return 'Выбранное время не существует в этой часовой зоне.';
  }
  const suffix = utc ? 'Z' : '';
  if (from && end && Date.parse(from + suffix) >= Date.parse(end + suffix))
    return 'Конец интервала должен быть позже начала.';
}

const arrows: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };

export function CreatedPeriod({
  id,
  label,
  zone,
  seconds,
  from,
  to,
  manualEndTime,
  onChange,
  error,
}: Props) {
  const [opened, setOpened] = useState(false);
  const [month, setMonth] = useState<string>();
  const calendar = useRef<HTMLDivElement>(null);
  const focusDay = useRef<string | null>(null);
  useLayoutEffect(() => {
    if (!focusDay.current) return;
    const day = calendar.current?.querySelector<HTMLButtonElement>(
      `[data-day="${focusDay.current}"]`,
    );
    day?.focus({ preventScroll: true });
    const options = { block: 'nearest', container: 'nearest' } as const;
    day?.scrollIntoView(options);
    focusDay.current = null;
  }, [month]);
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
    function change(next: string) {
      if (first && !next && !to) onChange(emptyPeriod);
      else if (first) onChange({ from: next, to, manualEndTime });
      else onChange({ from, to: next, manualEndTime: next.slice(11) });
    }
    return (
      <div className={styles.boundary}>
        <span>
          {first ? 'С' : manualEndTime ? 'До' : 'По'} {date(value) || '—'}
        </span>
        <input
          size={9}
          placeholder={!first && end ? 'Весь день' : seconds ? 'ЧЧ:ММ:СС' : 'ЧЧ:ММ'}
          onKeyDown={(event) => {
            if (event.key === 'PageDown' || event.key === 'PageUp') event.preventDefault();
          }}
          aria-label={first ? 'Время начала' : 'Время окончания'}
          aria-invalid={!!error}
          aria-describedby={error ? id + '-error' : undefined}
          disabled={!value}
          value={value.slice(11)}
          onChange={(event) => {
            const time = event.target.value;
            change(value.slice(0, 10) + (first || time ? 'T' + time : ''));
          }}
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
            onClick={() => {
              setMonth(start ?? end ?? undefined);
              setOpened(!opened);
            }}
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
            ref={calendar}
            date={month}
            onDateChange={setMonth}
            value={[start, end]}
            onChange={([a, b]) => {
              const lastDay = start ? b : end;
              onChange({
                from: a ? a + (from.slice(10) || 'T00:00') : '',
                to: lastDay ? lastDay + (manualEndTime ? 'T' + manualEndTime : '') : '',
                manualEndTime,
              });
            }}
            getDayProps={(day) => ({
              'aria-pressed': day === start || day === end,
              'data-day': day,
              onKeyDownCapture: (event) => {
                const delta = arrows[event.key];
                if (!delta || event.ctrlKey || event.metaKey || event.altKey) return;
                const target = shiftDay(day, delta);
                if (calendar.current?.querySelector(`[data-day="${target}"]:not([data-outside])`))
                  return;
                event.preventDefault();
                event.stopPropagation();
                focusDay.current = target;
                setMonth(target);
              },
            })}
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
              {end && !manualEndTime ? 'Последний день включительно' : 'Конец не включается'}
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
