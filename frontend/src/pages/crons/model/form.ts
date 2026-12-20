import type { Cron, CronInput } from '../../../shared/api';
import type { Failure } from '../api/crons';

export type Values = CronInput;

export function values(cron?: Cron): Values {
  return {
    name: cron?.name ?? '',
    description: cron?.description ?? null,
    cron: cron?.cron ?? '',
    enabled: cron?.enabled ?? false,
    event_type: cron?.event_type ?? 0,
  };
}

export function issuesFor(input: Values, validate: boolean, create: boolean, failure?: Failure) {
  const issues = (failure?.fields ?? []).map((field) => {
    const key = (field.path || field.field || '').replace(/^\//, '');
    const message =
      key === 'cron' ? 'Проверьте значения и диапазоны полей cron.' : (field.message ?? field.code);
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
