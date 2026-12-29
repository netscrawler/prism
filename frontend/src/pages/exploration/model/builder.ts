import { sensitive } from './library';
export type Source =
  | { kind: 'postgres'; connection: string; schema: string; table: string }
  | { kind: 'duckdb'; table: string };

export const comparisons = [
  '=',
  '<>',
  '<',
  '<=',
  '>',
  '>=',
  'LIKE',
  'IS NULL',
  'IS NOT NULL',
] as const;
export const arithmetic = ['+', '-', '*', '/'] as const;
export const aggregates = ['COUNT', 'SUM', 'AVG', 'MIN', 'MAX'] as const;
export type Condition =
  | { column: string; op: (typeof comparisons)[number]; value: string }
  | { logic: 'AND' | 'OR'; conditions: Condition[] };
export type Aggregate = { fn: (typeof aggregates)[number]; column: string; alias: string };
export type Operation =
  | { kind: 'columns'; columns: string[] }
  | { kind: 'filter'; condition: Condition }
  | {
      kind: 'calculate';
      column: string;
      op: (typeof arithmetic)[number];
      operand: 'column' | 'number';
      value: string;
      alias: string;
    }
  | { kind: 'group'; columns: string[]; aggregates: Aggregate[] }
  | { kind: 'sort'; column: string; direction: 'ASC' | 'DESC' }
  | { kind: 'limit'; count: number };
export type BuilderQuery = { source: Source; steps: Operation[] };

function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value);
}

function text(value: unknown): value is string {
  return typeof value === 'string' && !value.includes('\0');
}

function condition(value: unknown, depth = 0): value is Condition {
  if (!record(value)) return false;
  if ('logic' in value)
    return (
      depth < 16 &&
      (value.logic === 'AND' || value.logic === 'OR') &&
      Array.isArray(value.conditions) &&
      value.conditions.every((item) => condition(item, depth + 1))
    );
  return text(value.column) && text(value.value) && comparisons.some((op) => op === value.op);
}

function operation(step: unknown): step is Operation {
  if (!record(step)) return false;
  switch (step.kind) {
    case 'columns':
      return Array.isArray(step.columns) && step.columns.every(text);
    case 'filter':
      return condition(step.condition);
    case 'calculate':
      return (
        text(step.column) &&
        arithmetic.some((op) => op === step.op) &&
        (step.operand === 'column' || step.operand === 'number') &&
        text(step.value) &&
        text(step.alias)
      );
    case 'group':
      return (
        Array.isArray(step.columns) &&
        step.columns.every(text) &&
        Array.isArray(step.aggregates) &&
        step.aggregates.every(
          (item) =>
            record(item) &&
            aggregates.some((fn) => fn === item.fn) &&
            text(item.column) &&
            text(item.alias),
        )
      );
    case 'sort':
      return text(step.column) && (step.direction === 'ASC' || step.direction === 'DESC');
    case 'limit':
      return Number.isSafeInteger(step.count);
    default:
      return false;
  }
}

export function isBuilderQuery(value: unknown): value is BuilderQuery {
  if (!record(value) || !record(value.source)) return false;
  const { source, steps } = value;
  return (
    text(source.table) &&
    (source.kind === 'duckdb' ||
      (source.kind === 'postgres' && text(source.connection) && text(source.schema))) &&
    Array.isArray(steps) &&
    steps.every(operation)
  );
}

export function outputColumns(columns: string[], steps: Operation[]) {
  for (const step of steps) {
    if (step.kind === 'columns') columns = step.columns;
    if (step.kind === 'calculate') columns = [...columns, step.alias];
    if (step.kind === 'group') columns = [...step.columns, ...step.aggregates.map((a) => a.alias)];
  }
  return columns;
}

function quote(name: string) {
  if (!name.trim()) throw new Error('Укажите имя колонки или поля.');
  return '"' + name.replaceAll('"', '""') + '"';
}

function number(value: string) {
  if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)$/.test(value))
    throw new Error('Введите число для вычисления.');
  return value;
}

export function draftQuery(query: BuilderQuery): BuilderQuery {
  function redact(item: Condition): Condition {
    if ('logic' in item) return { ...item, conditions: item.conditions.map(redact) };
    return sensitive.test(item.column) ? { ...item, value: '' } : item;
  }
  return {
    ...query,
    steps: query.steps.map((step) =>
      step.kind === 'filter' ? { ...step, condition: redact(step.condition) } : step,
    ),
  };
}

export function buildSQL(query: BuilderQuery, columns: string[] = []) {
  if (!isBuilderQuery(query)) throw new Error('Проверьте настройки шагов конструктора.');
  const { source, steps } = query;
  if (!source.table.trim()) throw new Error('Выберите таблицу.');
  if (source.kind === 'postgres' && (!source.connection.trim() || !source.schema.trim()))
    throw new Error('Укажите подключение и схему PostgreSQL.');

  const params: Record<string, string> = {};
  let sequence = 0;
  function where(item: Condition): string {
    if ('logic' in item) {
      if (!item.conditions.length) throw new Error('Добавьте условие в группу.');
      return '(' + item.conditions.map(where).join(' ' + item.logic + ' ') + ')';
    }
    const test = quote(item.column) + ' ' + item.op;
    if (item.op === 'IS NULL' || item.op === 'IS NOT NULL') return test;
    const secret = sensitive.test(item.column);
    if (secret && !item.value)
      throw new Error('Введите значение для «' + item.column + '» в настройках фильтра.');
    const name = (secret ? 'secret_p' : 'p') + ++sequence;
    params[name] = item.value;
    return test + (source.kind === 'postgres' ? ' @' : ' $') + name;
  }

  const table =
    (source.kind === 'postgres' ? quote(source.schema) + '.' : '') + quote(source.table);
  let sql = '';
  for (const [i, step] of steps.entries()) {
    const next = outputColumns(columns, [step]);
    if (next !== columns) {
      const names =
        source.kind === 'duckdb'
          ? next.map((name) => name.replace(/[A-Z]/g, (letter) => letter.toLowerCase()))
          : next;
      if (new Set(names).size !== names.length)
        throw new Error('Имена колонок результата должны быть уникальными.');
      columns = next;
    }
    const from = sql ? '(\n' + sql + '\n) AS step' + i : table;
    switch (step.kind) {
      case 'columns':
        if (!step.columns.length) throw new Error('Выберите хотя бы одну колонку.');
        sql = 'SELECT ' + step.columns.map(quote).join(', ') + ' FROM ' + from;
        break;
      case 'filter':
        sql = 'SELECT * FROM ' + from + '\nWHERE ' + where(step.condition);
        break;
      case 'calculate': {
        const operand = step.operand === 'number' ? number(step.value) : quote(step.value);
        sql = `SELECT *, ${quote(step.column)} ${step.op} ${operand} AS ${quote(step.alias)} FROM ${from}`;
        break;
      }
      case 'group': {
        const keys = step.columns.map(quote);
        const metrics = step.aggregates.map(({ fn, column, alias }) => {
          const input = fn === 'COUNT' && !column ? '*' : quote(column);
          return `${fn}(${input}) AS ${quote(alias)}`;
        });
        if (!keys.length && !metrics.length) throw new Error('Добавьте группировку или агрегат.');
        sql = 'SELECT ' + [...keys, ...metrics].join(', ') + ' FROM ' + from;
        if (keys.length) sql += '\nGROUP BY ' + keys.join(', ');
        break;
      }
      case 'sort':
        if (!sql || ['limit', 'sort'].includes(steps[i - 1]!.kind)) sql = 'SELECT * FROM ' + from;
        sql += '\nORDER BY ' + quote(step.column) + ' ' + step.direction;
        break;
      case 'limit':
        if (step.count < 1) throw new Error('Укажите положительный лимит строк.');
        if (!sql || steps[i - 1]?.kind === 'limit') sql = 'SELECT * FROM ' + from;
        sql += '\nLIMIT ' + step.count;
        break;
    }
  }
  return { sql: sql || 'SELECT * FROM ' + table, params };
}
