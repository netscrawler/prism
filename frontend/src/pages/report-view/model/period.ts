import { displayedPeriod } from '../../../features/report-parameters';
import type { DashboardVersionMetadata } from '../../../shared/api';

export function historyPeriod(period: DashboardVersionMetadata['period']) {
  if (!period) return 'Без периода';
  const { timezone, from, to } = period;
  try {
    const local = displayedPeriod(period, timezone);
    const boundary = (minute: string, value: string) => {
      const date = minute.slice(0, 10);
      const time = minute.slice(11);
      const seconds = value.slice(17).split(/[Z+-]/)[0];
      return date.split('-').reverse().join('.') + ' ' + time + ':' + seconds;
    };
    const start = boundary(local.from, from);
    const end = boundary(local.to, to);
    // Сравниваем календарные границы, поскольку при переводе часов в сутках бывает 23 или 25 часов.
    const midnight = / 00:00:00(?:\.0+)?$/;
    if (
      midnight.test(start) &&
      midnight.test(end) &&
      Date.parse(local.to + 'Z') - Date.parse(local.from + 'Z') === 86400000
    ) {
      return (
        new Intl.DateTimeFormat('ru-RU', { timeZone: timezone, dateStyle: 'long' }).format(
          Date.parse(from),
        ) +
        ' · ' +
        timezone
      );
    }
    const shifts = local.fromOffset !== local.toOffset;
    return shifts
      ? `[${start} UTC${local.fromOffset}, ${end} UTC${local.toOffset}) · ${timezone}`
      : `[${start}, ${end}) · ${timezone}`;
  } catch {
    return 'Не удалось определить период';
  }
}
