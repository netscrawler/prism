import type { ReportParameterViewer as Field, ReportRunPeriod } from '../../../shared/api';

export const parameterTypes: Record<Field['type'], string> = {
  string: 'Строка',
  integer: 'Целое число',
  number: 'Число',
  boolean: 'Логический',
  date: 'Дата',
  datetime: 'Дата и время',
};

export type FieldValues = Record<string, string | undefined>;

export function defaults(fields: Field[], input?: FieldValues): FieldValues {
  return Object.fromEntries(
    fields.map(({ name, type, default: fallback }) => {
      const raw = input && Object.hasOwn(input, name) ? input[name] : fallback;
      const value = raw == null ? undefined : String(raw);
      // В снимке Go сериализует календарную дату как полночь UTC.
      return [name, type === 'date' ? value?.replace(/T00:00:00Z$/, '') : value];
    }),
  );
}

function dateValid(value: string) {
  const date = new Date(value + 'T00:00:00Z');
  return (
    /^\d{4}-\d\d-\d\d$/.test(value) &&
    Number.isFinite(date.getTime()) &&
    date.toISOString().startsWith(value)
  );
}

// Сервер сравнивает время до наносекунд, Date.parse отбрасывает доли после миллисекунд.
export function instant(value: string) {
  const fraction = value.match(/\.(\d+)/)?.[1] ?? '';
  return BigInt(Date.parse(value)) * 1000000n + BigInt(fraction.padEnd(9, '0').slice(3, 9));
}

export function validateParameter(f: Field, v: string | undefined) {
  if (v === undefined) return f.required ? 'Заполните поле.' : undefined;
  if (f.enum && !f.enum.some((item) => String(item) === v)) return 'Выберите значение из списка.';
  let compare: (bound: string | number) => number;
  switch (f.type) {
    case 'integer':
      if (!/^-?(0|[1-9]\d{0,18})$/.test(v) || BigInt.asIntN(64, BigInt(v)) !== BigInt(v))
        return 'Введите целое число в диапазоне int64.';
      compare = (b) => Number(BigInt(v) - BigInt(b));
      break;
    case 'number':
      if (!/^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/.test(v) || !Number.isFinite(Number(v)))
        return 'Введите число, например 1.5.';
      compare = (b) => Number(v) - Number(b);
      break;
    case 'date':
      if (!dateValid(v)) return 'Укажите дату.';
      compare = (b) => v.localeCompare(String(b));
      break;
    case 'datetime':
      if (
        !dateValid(v.slice(0, 10)) ||
        !/^.{10}T([01]\d|2[0-3]):[0-5]\d:[0-5]\d(\.\d+)?(Z|[+-]\d\d:\d\d)$/.test(v) ||
        !Number.isFinite(Date.parse(v))
      )
        return 'Укажите дату и время со смещением, например 2026-01-01T12:00:00+03:00.';
      compare = (b) => Number(instant(v) - instant(String(b)));
      break;
    case 'boolean':
      return v === 'true' || v === 'false' ? undefined : 'Выберите «Да» или «Нет».';
    case 'string':
      return;
  }
  if (f.minimum !== undefined && compare(f.minimum) < 0) return 'Минимум ' + f.minimum;
  if (f.maximum !== undefined && compare(f.maximum) > 0) return 'Максимум ' + f.maximum;
}

// Готовый JSON для bodySerializer SDK. Числа вставляем только после проверки синтаксиса.
export function resolveValues(fields: Field[], draft: FieldValues) {
  const errors: Record<string, string> = Object.create(null);
  const entries: string[] = [];
  for (const f of fields) {
    const v = draft[f.name];
    const error = validateParameter(f, v);
    if (error) errors[f.name] = error;
    else if (v !== undefined) {
      const raw = ['number', 'integer', 'boolean'].includes(f.type) ? v : JSON.stringify(v);
      entries.push(JSON.stringify(f.name) + ':' + raw);
    }
  }
  return { errors, params: Object.keys(errors).length ? undefined : '{' + entries.join(',') + '}' };
}

export function snapshot(params: string, period?: ReportRunPeriod) {
  return (
    '{' + (period ? '"period":' + JSON.stringify(period) + ',' : '') + '"params":' + params + '}'
  );
}
