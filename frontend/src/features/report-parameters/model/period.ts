import type { ReportRunPeriod } from '../../../shared/api';

export type PeriodDraft = {
  preset: string;
  from: string;
  to: string;
  fromOffset: string;
  toOffset: string;
};

export function initialPeriod(preset: string): PeriodDraft {
  return { preset, from: '', to: '', fromOffset: '', toOffset: '' };
}

type Resolution = {
  period?: ReportRunPeriod;
  error?: string;
  minutes?: number;
  fromOffsets?: string[];
  toOffsets?: string[];
};

export function resolvePeriod(draft: PeriodDraft, zone: string): Resolution {
  const { preset, from, to } = draft;
  if (preset === 'today' || preset === 'yesterday' || preset === 'week' || preset === 'month')
    return { period: { preset } };
  if (preset !== 'custom') return { error: 'Выберите период.' };
  let formatter: Intl.DateTimeFormat;
  try {
    formatter = new Intl.DateTimeFormat('en', { timeZone: zone, timeZoneName: 'longOffset' });
  } catch {
    return { error: 'Неизвестный часовой пояс отчётов.' };
  }
  function offsetAt(time: number) {
    const name = formatter.formatToParts(time).find((part) => part.type === 'timeZoneName')?.value;
    return name?.slice(3) || '+00:00';
  }
  function offsets(local: string) {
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
  }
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
  const period = { from: from + ':00' + start, to: to + ':00' + end };
  const minutes = (Date.parse(period.to) - Date.parse(period.from)) / 60000;
  if (minutes <= 0) return { ...choices, error: 'Начало должно быть раньше конца периода.' };
  if (minutes > 366 * 1440) return { ...choices, error: 'Период не может превышать 366 суток.' };
  return { ...choices, period, minutes };
}
