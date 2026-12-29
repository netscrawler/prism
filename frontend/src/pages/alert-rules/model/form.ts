import type { AlertRule, AlertRuleInput, apiError } from '../../../shared/api';

type Scope = AlertRuleInput['scope'];
export type Panel = Omit<NonNullable<Scope['panel']>, 'duration_minutes' | 'threshold'> & {
  threshold: string;
  duration_minutes: string;
};
export type Values = Omit<AlertRuleInput, 'scope' | 'cooldown_minutes'> & {
  scope: Omit<Scope, 'panel'> & { panel?: Panel };
  cooldown_minutes: string;
};
export const events = {
  threshold: 'Выход за порог',
  no_data: 'Нет данных',
  failed: 'Ошибка',
  partial: 'Частичный успех',
  interrupted: 'Прерывание',
  recovered: 'Восстановление',
  stale: 'Данные устарели',
  timeout: 'Превышено время выполнения',
  quota: 'Превышена квота хранения',
  schema_changed: 'Изменилась структура таблиц',
};

export function eventsFor(kind: Values['scope']['kind']): Values['events'] {
  if (kind === 'panel') return ['threshold', 'no_data', 'recovered'];
  return kind === 'datasets'
    ? ['failed', 'recovered', 'stale', 'timeout', 'quota', 'schema_changed']
    : ['failed', 'partial', 'interrupted', 'recovered'];
}

function initialScope(
  rule: AlertRule | undefined,
  admin: boolean,
  search?: string,
): Values['scope'] {
  const panel = rule?.scope.panel;
  if (rule)
    return {
      ...rule.scope,
      panel: panel && {
        ...panel,
        threshold: String(panel.threshold),
        duration_minutes: String(panel.duration_minutes),
      },
    };
  const query = new URLSearchParams(search);
  const dashboard = query.get('dashboard');
  const id = query.get('panel');
  if (dashboard && validId(dashboard) && id && /^[a-z0-9_]{1,64}$/.test(id))
    return {
      kind: 'panel',
      ids: [dashboard],
      panel: { id, column: '', operator: 'gt', threshold: '', duration_minutes: '0', cron_id: '' },
    };
  return { kind: admin ? 'all' : 'reports' };
}

export function values(rule?: AlertRule, admin = true, search?: string): Values {
  return {
    name: rule?.name ?? '',
    enabled: rule?.enabled ?? false,
    scope: initialScope(rule, admin, search),
    events: rule?.events ?? [],
    recipient: rule?.recipient ?? '',
    cooldown_minutes: String(rule?.cooldown_minutes ?? 15),
  };
}

export function toInput(input: Values): AlertRuleInput {
  const { name, enabled, scope, events, recipient, cooldown_minutes } = input;
  const { kind, ids, panel } = scope;
  return {
    name,
    enabled,
    scope:
      kind === 'all'
        ? { kind }
        : {
            kind,
            ids,
            panel: panel && {
              ...panel,
              threshold: Number(panel.threshold),
              duration_minutes: Number(panel.duration_minutes),
            },
          },
    events,
    recipient,
    cooldown_minutes: Number(cooldown_minutes),
  };
}

function sameSelection(a: string[] = [], b: string[] = []) {
  if (a.length !== b.length) return false;
  const selected = new Set(a);
  return b.every((id) => selected.has(id));
}

export function changes(a: Values, b: Values) {
  return (Object.keys(a) as (keyof Values)[]).filter((key) => {
    if (key === 'events') return !sameSelection(a.events, b.events);
    if (key === 'scope')
      return (
        a.scope.kind !== b.scope.kind ||
        !sameSelection(a.scope.ids, b.scope.ids) ||
        JSON.stringify(a.scope.panel) !== JSON.stringify(b.scope.panel)
      );
    return a[key] !== b[key];
  });
}

export function equal(a: Values, b: Values) {
  return !changes(a, b).length;
}

export function mergeChanges(base: Values, input: Values, current: Values) {
  const next = { ...current };
  for (const key of changes(base, input)) Object.assign(next, { [key]: input[key] });
  next.events = next.events.filter((event) => eventsFor(next.scope.kind).includes(event));
  return next;
}

const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;
function validId(id: string) {
  return uuid.test(id) && id !== '00000000-0000-0000-0000-000000000000';
}

export function issuesFor(input: Values, validate: boolean, failure?: ReturnType<typeof apiError>) {
  const issues = (failure?.fields ?? []).map((field) => {
    const key = (field.path || field.field || '').replace(/^\//, '').split('/')[0] ?? '';
    const messages: Record<string, string> = {
      name: 'Проверьте имя правила.',
      enabled: 'Проверьте активность правила.',
      scope: 'Проверьте охват и выбранные объекты.',
      events: 'Проверьте выбранные события.',
      recipient: 'Проверьте получателя и его канал.',
      cooldown_minutes: 'Введите целое число от 1 до 1440.',
    };
    const message = Object.hasOwn(messages, key)
      ? messages[key]!
      : (field.message ?? 'Проверьте значение.');
    return { key, message };
  });
  if (failure?.error === 'entity_key_conflict')
    issues.push({ key: 'name', message: 'Правило с таким именем уже существует.' });
  if (!validate) return issues;
  const { name, scope, recipient } = input;
  if (
    !name ||
    Array.from(name).length > 128 ||
    /^\p{White_Space}|\p{White_Space}$|\p{Cc}/u.test(name)
  )
    issues.push({
      key: 'name',
      message: 'Введите от 1 до 128 символов без пробелов по краям и управляющих символов.',
    });
  const ids = scope.ids ?? [];
  if (
    scope.kind !== 'all' &&
    (!ids.length || new Set(ids).size !== ids.length || !ids.every(validId))
  )
    issues.push({
      key: 'scope',
      message: {
        panel: 'Откройте правило из панели дашборда.',
        groups: 'Выберите хотя бы одну группу.',
        datasets: 'Выберите хотя бы один набор данных.',
        reports: 'Выберите хотя бы один отчёт.',
      }[scope.kind],
    });
  if (scope.kind === 'panel') {
    const panel = scope.panel;
    const duration = Number(panel?.duration_minutes);
    if (!panel || !panel.id || ids.length !== 1 || !panel.column)
      issues.push({ key: 'scope', message: 'Выберите числовую колонку панели.' });
    else if (!panel.threshold.trim() || !Number.isFinite(Number(panel.threshold)))
      issues.push({ key: 'scope', message: 'Введите числовой порог.' });
    else if (
      !panel.duration_minutes.trim() ||
      !Number.isInteger(duration) ||
      duration < 0 ||
      duration > 525600
    )
      issues.push({ key: 'scope', message: 'Введите целое число минут от 0 до 525600.' });
    else if (!validId(panel.cron_id))
      issues.push({ key: 'scope', message: 'Выберите расписание проверки.' });
  }
  if (
    !input.events.length ||
    new Set(input.events).size !== input.events.length ||
    !input.events.every((event) => eventsFor(scope.kind).includes(event))
  )
    issues.push({ key: 'events', message: 'Выберите хотя бы одно событие.' });
  if (!validId(recipient)) issues.push({ key: 'recipient', message: 'Выберите получателя.' });
  const pause = Number(input.cooldown_minutes);
  if (!Number.isInteger(pause) || pause < 1 || pause > 1440)
    issues.push({ key: 'cooldown_minutes', message: 'Введите целое число от 1 до 1440.' });
  return issues;
}
