import type { ReportRunPeriod } from '../../../shared/api';
import { instant } from './values';

export type PeriodDraft = {
  preset: string;
  from: string;
  to: string;
  fromOffset: string;
  toOffset: string;
  fromExact?: string;
  toExact?: string;
};

export function initialPeriod(preset: string): PeriodDraft {
  return { preset, from: '', to: '', fromOffset: '', toOffset: '' };
}

function zoneFormatter(zone: string) {
  return new Intl.DateTimeFormat('en', {
    timeZone: zone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    timeZoneName: 'longOffset',
  });
}

function offset(name?: string) {
  return name?.slice(3) || '+00:00';
}

export function displayedPeriod(period: ReportRunPeriod, zone: string): PeriodDraft {
  if (!('from' in period)) return initialPeriod(period.preset);
  const formatter = zoneFormatter(zone);
  const draft = initialPeriod('custom');
  for (const field of ['from', 'to'] as const) {
    const parts = formatter.formatToParts(Date.parse(period[field]));
    const { year, month, day, hour, minute, timeZoneName } = Object.fromEntries(
      parts.map(({ type, value }) => [type, value]),
    );
    draft[field] = year + '-' + month + '-' + day + 'T' + hour + ':' + minute;
    draft[`${field}Offset`] = offset(timeZoneName);
    // Ввод по минутам, но до редактирования сохраняем исходный RFC 3339 со всеми долями секунды.
    draft[`${field}Exact`] = period[field];
  }
  return draft;
}

type Resolution = {
  period?: ReportRunPeriod;
  error?: string;
  minutes?: number;
  fromOffsets?: string[];
  toOffsets?: string[];
};

export function offsetsInZone(zone: string) {
  let formatter: Intl.DateTimeFormat;
  try {
    formatter = zoneFormatter(zone);
  } catch {
    return;
  }
  function offsetAt(time: number) {
    return offset(
      formatter.formatToParts(time).find((part) => part.type === 'timeZoneName')?.value,
    );
  }
  return function offsets(local: string) {
    const wall = Date.parse(local + 'Z');
    if (!Number.isFinite(wall) || new Date(wall).toISOString().slice(0, 16) !== local) return [];
    // Берём смещения по обе стороны перехода и проверяем каждое в получившийся момент.
    const day = 86400000;
    return [...new Set([offsetAt(wall - day), offsetAt(wall), offsetAt(wall + day)])].filter(
      (offset) => {
        const time = Date.parse(local + offset);
        return Number.isFinite(time) && offsetAt(time) === offset;
      },
    );
  };
}

export function resolvePeriod(draft: PeriodDraft, zone: string): Resolution {
  const { preset, from, to } = draft;
  if (preset === 'today' || preset === 'yesterday' || preset === 'week' || preset === 'month')
    return { period: { preset } };
  if (preset !== 'custom') return { error: 'Выберите период.' };
  const offsets = offsetsInZone(zone);
  if (!offsets) return { error: 'Неизвестный часовой пояс отчётов.' };
  const fromOffsets = offsets(from);
  const toOffsets = offsets(to);
  const choices = { fromOffsets, toOffsets };
  if (!from || !to) return { ...choices, error: 'Укажите начало и конец периода.' };
  if (!fromOffsets.length || !toOffsets.length) {
    const field = !fromOffsets.length ? 'начала' : 'окончания';
    return { ...choices, error: `Время ${field} не существует в зоне ${zone}.` };
  }
  const start = fromOffsets.length === 1 ? fromOffsets[0] : draft.fromOffset;
  const end = toOffsets.length === 1 ? toOffsets[0] : draft.toOffset;
  if (!start || !end || !fromOffsets.includes(start) || !toOffsets.includes(end))
    return { ...choices, error: 'Время повторяется. Выберите смещение UTC.' };
  const period = {
    from: draft.fromExact ?? from + ':00' + start,
    to: draft.toExact ?? to + ':00' + end,
  };
  const duration = instant(period.to) - instant(period.from);
  const minute = 60_000_000_000n;
  if (duration <= 0n) return { ...choices, error: 'Начало должно быть раньше конца периода.' };
  if (duration > 366n * 1440n * minute)
    return { ...choices, error: 'Период не может превышать 366 суток.' };
  return {
    ...choices,
    period,
    minutes: duration % minute === 0n ? Number(duration / minute) : undefined,
  };
}
