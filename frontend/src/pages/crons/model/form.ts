import {
  CronUnixUIService,
  Type,
  getList,
  getDaysOfWeekCodes,
  getMonthCodes,
  Segment,
} from '@sbzen/cron-core';
import type { Cron, CronInput } from '../../../shared/api';
import type { Failure } from '../api/crons';

export type Values = CronInput;

export type Schedule = {
  time: string;
  interval?: { step: string; from: string; to: string };
  days: '' | '*' | '1-5' | string[];
  dates?: string[];
  months?: string[];
};

export const hours = getList(Segment.hours);
export const steps = getList(Segment.minutes, true);
export const dates = getList(Segment.dayOfMonth);
const monthCodes = getMonthCodes();
const weekdayCodes = getDaysOfWeekCodes();

function selection(field: string, codes: { value: string }[], start: number) {
  if (field === '*') return;
  const values = field
    .toUpperCase()
    .split(',')
    .map((part) => {
      const n = /^\d{1,2}$/.test(part)
        ? Number(part) - start
        : codes.findIndex((c) => c.value === part);
      return n >= 0 && n < codes.length ? String(n + start) : '';
    });
  return values.includes('') ? [] : [...new Set(values)];
}

export function scheduleFor(cron: string): Schedule | undefined {
  const [minute, hour, date, month, weekday, extra] = cron.trim().split(/\s+/);
  if (!minute || !hour || !date || !month || !weekday || extra) return;
  const selectedDates = selection(date, dates, 1);
  const months = selection(month, monthCodes, 1);
  const days = /^(1-5|MON-FRI)$/i.test(weekday)
    ? selectedDates
      ? ['1', '2', '3', '4', '5']
      : '1-5'
    : (selection(weekday, weekdayCodes, 0) ?? '*');
  if (!days.length || selectedDates?.length === 0 || months?.length === 0) return;
  const schedule: Schedule = { time: '', days, dates: selectedDates, months };
  if (/^[0-5]?\d$/.test(minute) && /^([01]?\d|2[0-3])$/.test(hour)) {
    schedule.time = hour.padStart(2, '0') + ':' + minute.padStart(2, '0');
    return schedule;
  }
  // Unix-режим ядра заменяет начальное значение шага на *, поэтому 5/15 оставляем текстом.
  if (!/^\*\/\d+$/.test(minute) || !/^(?:\*|\d+-\d+)$/.test(hour)) return;
  const builder = new CronUnixUIService();
  builder.fillFromExpression([minute, hour, date, month, weekday].join(' ').toUpperCase());
  const step = builder.getApi(Type.MINUTES).getIncrementPrimaryValue();
  const range = builder.getApi(Type.HOURS);
  const from = range.isEverySelected() ? '0' : range.getRangePrimaryValue();
  const to = range.isEverySelected() ? '23' : range.getRangeSecondaryValue();
  if (!steps.some((option) => option.value === step) || Number(from) > Number(to)) return;
  if (![from, to].every((n) => hours.some((option) => option.value === n))) return;
  schedule.interval = { step, from, to };
  return schedule;
}

function expression({ time, days, dates, months, interval }: Schedule) {
  if (!days.length || dates?.length === 0 || months?.length === 0) return '';
  const calendar = [
    dates?.join(',') ?? '*',
    months?.join(',') ?? '*',
    Array.isArray(days) ? days.join(',') : days,
  ].join(' ');
  if (interval) {
    const { step, from, to } = interval;
    if (!step || !from || !to || Number(from) > Number(to)) return '';
    return `*/${step} ${from === '0' && to === '23' ? '*' : from + '-' + to} ${calendar}`;
  }
  if (!time) return '';
  const [hour, minute] = time.split(':');
  return `${Number(minute)} ${Number(hour)} ${calendar}`;
}

export function cronExpression(schedule: Schedule, original = '') {
  const next = expression(schedule);
  if (!next || !original) return next;
  const previous = scheduleFor(original);
  if (!previous) return next;

  // Имена дней, ведущие нули и пробелы в нетронутых полях принадлежат автору.
  const before = expression(previous).split(' ');
  const after = next.split(' ');
  let index = 0;
  return original.replace(/\S+/g, (field) => {
    const i = index++;
    return before[i] === after[i] ? field : after[i]!;
  });
}

export function values(cron?: Cron): Values {
  return {
    name: cron?.name ?? '',
    description: cron?.description ?? null,
    cron: cron?.cron ?? '',
    enabled: cron?.enabled ?? false,
  };
}

export function issuesFor(input: Values, validate: boolean, create: boolean, failure?: Failure) {
  const issues = (failure?.fields ?? []).map((field) => {
    const key = (field.path || field.field || '').replace(/^\//, '');
    const message =
      key === 'cron'
        ? field.code === 'impossible_date'
          ? 'Указанной даты нет. Измените день месяца или месяц.'
          : 'Проверьте значения и диапазоны полей cron.'
        : (field.message ?? 'Проверьте значение.');
    return { key, message };
  });
  if (failure?.error === 'entity_key_conflict')
    issues.push({ key: 'name', message: 'Расписание с таким именем уже существует.' });
  if (!validate) return issues;
  const { name, cron, description } = input;
  if (
    create &&
    (!name ||
      Array.from(name).length > 128 ||
      /^\p{White_Space}|\p{White_Space}$|\p{Cc}/u.test(name))
  )
    issues.push({
      key: 'name',
      message: 'Введите от 1 до 128 символов без пробелов по краям и управляющих символов.',
    });
  if (cron.trim().split(/\s+/).length !== 5 || /^\s*(?:@|(?:CRON_)?TZ=)/i.test(cron))
    issues.push({
      key: 'cron',
      message: 'Введите пять полей без секунд, часового пояса и макросов.',
    });
  if (description?.includes('\0'))
    issues.push({ key: 'description', message: 'Уберите нулевой символ из описания.' });
  return issues;
}
