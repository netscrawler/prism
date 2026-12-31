import { sensitive } from './library';
export type Source =
  | { kind: 'postgres'; connection: string; schema: string; table: string }
  | { kind: 'duckdb'; table: string; columns?: string[] };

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
export const joinTypes = ['INNER', 'LEFT'] as const;
export const windowFunctions = ['ROW_NUMBER', 'RANK', 'DENSE_RANK'] as const;
export type Condition =
  | { column: string; op: (typeof comparisons)[number]; value: string }
  | { logic: 'AND' | 'OR'; conditions: Condition[] };
export type Aggregate = { fn: (typeof aggregates)[number]; column: string; alias: string };
export type Operation =
  | {
      kind: 'join';
      type: (typeof joinTypes)[number];
      source: Source;
      left: string;
      right: string;
      fields: { column: string; alias: string }[];
    }
  | {
      kind: 'window';
      fn: (typeof windowFunctions)[number];
      partition: string;
      order: string;
      direction: 'ASC' | 'DESC';
      alias: string;
    }
  | { kind: 'cte' | 'subquery'; alias: string }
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

function isSource(source: unknown): source is Source {
  return (
    record(source) &&
    text(source.table) &&
    ((source.kind === 'duckdb' &&
      (source.columns === undefined ||
        (Array.isArray(source.columns) && source.columns.every(text)))) ||
      (source.kind === 'postgres' && text(source.connection) && text(source.schema)))
  );
}

function operation(step: unknown): step is Operation {
  if (!record(step)) return false;
  switch (step.kind) {
    case 'join':
      return (
        joinTypes.some((type) => type === step.type) &&
        isSource(step.source) &&
        text(step.left) &&
        text(step.right) &&
        Array.isArray(step.fields) &&
        step.fields.every((item) => record(item) && text(item.column) && text(item.alias))
      );
    case 'window':
      return (
        windowFunctions.some((fn) => fn === step.fn) &&
        text(step.partition) &&
        text(step.order) &&
        (step.direction === 'ASC' || step.direction === 'DESC') &&
        text(step.alias)
      );
    case 'subquery':
    case 'cte':
      return text(step.alias);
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
  return (
    record(value) &&
    isSource(value.source) &&
    Array.isArray(value.steps) &&
    value.steps.every(operation)
  );
}

export function outputColumns(columns: string[], steps: Operation[]) {
  for (const step of steps) {
    if (step.kind === 'columns') columns = step.columns;
    if (step.kind === 'calculate' || step.kind === 'window') columns = [...columns, step.alias];
    if (step.kind === 'join') columns = [...columns, ...step.fields.map((field) => field.alias)];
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

function columnKey(source: Source, name: string) {
  return source.kind === 'duckdb' ? name.replace(/[A-Z]/g, (letter) => letter.toLowerCase()) : name;
}

export function isSensitiveColumn({ source, steps }: BuilderQuery, index: number, column: string) {
  if (sensitive.test(column)) return true;
  const key = columnKey(source, column);
  for (let i = index - 1; i >= 0; i--) {
    const step = steps[i]!;
    if (
      (step.kind === 'columns' || step.kind === 'group') &&
      !step.columns.some((name) => columnKey(source, name) === key)
    )
      return false;
    if (step.kind !== 'join') continue;
    const field = step.fields.find((item) => columnKey(source, item.alias) === key);
    if (field) return sensitive.test(field.column);
  }
  return false;
}

function draftStep(query: BuilderQuery, index: number, step: Operation): Operation {
  function redact(item: Condition): Condition {
    if ('logic' in item) return { ...item, conditions: item.conditions.map(redact) };
    return isSensitiveColumn(query, index, item.column) ? { ...item, value: '' } : item;
  }
  return step.kind === 'filter' ? { ...step, condition: redact(step.condition) } : step;
}

export function draftQuery(query: BuilderQuery): BuilderQuery {
  return { ...query, steps: query.steps.map((step, index) => draftStep(query, index, step)) };
}

export type FieldPosition = { field: number; start?: number; end?: number };
export type StepEdit = { index: number; value: Operation; focus?: FieldPosition };

// Первая правка открыта. После применения или отмены возвращаемся к предыдущей.
export function editStep(
  query: BuilderQuery,
  edits: StepEdit[],
  index: number,
  value?: Operation,
): StepEdit[] {
  const previous = edits.find((e) => e.index === index);
  const step = value ?? previous?.value ?? query.steps[index]!;
  return [
    { ...previous, index, value: draftStep(query, index, step) },
    ...edits.filter((e) => e.index !== index),
  ];
}

// Применённый JOIN может сделать колонку отложенного фильтра чувствительной.
export function finishEdit(query: BuilderQuery, edits: StepEdit[]) {
  return edits
    .slice(1)
    .map((edit) => ({ ...edit, value: draftStep(query, edit.index, edit.value) }));
}

function tableName(source: Source) {
  if (!source.table.trim()) throw new Error('Выберите таблицу.');
  if (source.kind === 'postgres' && (!source.connection.trim() || !source.schema.trim()))
    throw new Error('Укажите подключение и схему PostgreSQL.');
  return (source.kind === 'postgres' ? quote(source.schema) + '.' : '') + quote(source.table);
}

export function buildSQL(query: BuilderQuery, columns: string[] = [], previous: Operation[] = []) {
  if (!isBuilderQuery(query)) throw new Error('Проверьте настройки шагов конструктора.');
  const { source, steps } = query;

  // При проверке отдельного шага маски зависят и от уже применённых JOIN.
  const context = previous.length ? { source, steps: [...previous, ...steps] } : query;
  const params: Record<string, string> = {};
  let sequence = 0;
  function where(item: Condition, index: number): string {
    if ('logic' in item) {
      if (!item.conditions.length) throw new Error('Добавьте условие в группу.');
      return (
        '(' + item.conditions.map((child) => where(child, index)).join(' ' + item.logic + ' ') + ')'
      );
    }
    const test = quote(item.column) + ' ' + item.op;
    if (item.op === 'IS NULL' || item.op === 'IS NOT NULL') return test;
    const secret = isSensitiveColumn(context, previous.length + index, item.column);
    if (secret && !item.value)
      throw new Error('Введите значение для «' + item.column + '» в настройках фильтра.');
    const name = (secret ? 'secret_p' : 'p') + ++sequence;
    params[name] = item.value;
    return test + (source.kind === 'postgres' ? ' @' : ' $') + name;
  }

  const table = tableName(source);
  let sql = '';
  for (const [i, step] of steps.entries()) {
    const next = outputColumns(columns, [step]);
    if (next !== columns) {
      const names = next.map((name) => columnKey(source, name));
      if (new Set(names).size !== names.length)
        throw new Error('Имена колонок результата должны быть уникальными.');
      columns = next;
    }
    const input = sql ? '(\n' + sql + '\n)' : table;
    const from = sql ? input + ' AS step' + i : table;
    switch (step.kind) {
      case 'join': {
        if (
          step.source.kind !== source.kind ||
          (source.kind === 'postgres' &&
            step.source.kind === 'postgres' &&
            source.connection !== step.source.connection)
        )
          throw new Error(
            'Выберите таблицу из того же подключения или объедините результаты в DuckDB.',
          );
        if (!step.fields.length) throw new Error('Выберите колонки правой таблицы.');
        const fields = step.fields.map(
          ({ column, alias }) => `rhs.${quote(column)} AS ${quote(alias)}`,
        );
        sql = `SELECT lhs.*, ${fields.join(', ')} FROM ${input} AS lhs\n${step.type} JOIN ${tableName(step.source)} AS rhs ON lhs.${quote(step.left)} = rhs.${quote(step.right)}`;
        break;
      }
      case 'window': {
        const partition = step.partition ? 'PARTITION BY ' + quote(step.partition) + ' ' : '';
        const over = `${partition}ORDER BY ${quote(step.order)} ${step.direction}`;
        sql = `SELECT *, ${step.fn}() OVER (${over}) AS ${quote(step.alias)} FROM ${from}`;
        break;
      }
      case 'subquery':
        sql = `SELECT * FROM (\n${sql || 'SELECT * FROM ' + table}\n) AS ${quote(step.alias)}`;
        break;
      case 'cte': {
        const name = quote(step.alias);
        sql = `WITH ${name} AS (\n${sql || 'SELECT * FROM ' + table}\n)\nSELECT * FROM ${name}`;
        break;
      }
      case 'columns':
        if (!step.columns.length) throw new Error('Выберите хотя бы одну колонку.');
        sql = 'SELECT ' + step.columns.map(quote).join(', ') + ' FROM ' + from;
        break;
      case 'filter':
        sql = 'SELECT * FROM ' + from + '\nWHERE ' + where(step.condition, i);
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
