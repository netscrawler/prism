import { decimalSeries } from './numbers';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import type { Filter, Row } from './cells';

export type ColumnStep = {
  column: number;
  op:
    | 'asc'
    | 'desc'
    | 'hide'
    | 'pin'
    | 'unpin'
    | 'rename'
    | 'cast'
    | 'split'
    | 'replace'
    | 'trim'
    | 'calculate'
    | 'group'
    | 'aggregate'
    | 'unique';
  arg?: string;
  replacement?: string;
  operator?: '+' | '-' | '*' | '/';
  metric?: number;
  fn?: 'count' | 'sum' | 'avg' | 'min' | 'max';
};
export type Step = Filter | ColumnStep;
type Cell = Row[number];

// При совпадении Number сравниваем порядок и значащие цифры без округления.
function decimal(value: Cell) {
  const [mantissa, exponent = '0'] = String(value).replace(/^[+-]/, '').split(/[eE]/);
  const [whole, fraction = ''] = mantissa!.split('.');
  const digits = whole! + fraction;
  const significant = digits.replace(/^0+/, '');
  const sign = String(value).startsWith('-') ? -1 : 1;
  return {
    sign: significant ? sign : 0,
    order: significant.length - fraction.length + Number(exponent),
    significant,
  };
}

function compare(a: Cell, b: Cell, type: string) {
  if (type !== 'integer' && type !== 'duration' && type !== 'number')
    return String(a).localeCompare(String(b), 'ru');
  const difference = Number(a) - Number(b);
  if (difference || a === b) return difference;
  const x = decimal(a),
    y = decimal(b);
  if (x.sign !== y.sign) return x.sign - y.sign;
  const width = Math.max(x.significant.length, y.significant.length);
  return (
    x.sign *
    (x.order - y.order ||
      x.significant.padEnd(width, '0').localeCompare(y.significant.padEnd(width, '0')))
  );
}

export function numeric(value: Cell) {
  const text = String(value).trim();
  return (
    /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(text) && Number.isFinite(Number(text))
  );
}

export function looksNumeric(value: Cell) {
  return numeric(value) && !/^[+-]?0\d/.test(String(value).trim());
}

export function castValue(text: string, type: string) {
  if (type === 'integer')
    return /^[+-]?\d+$/.test(text.trim()) ? String(BigInt(text.trim())) : null;
  if (type === 'number') return numeric(text) ? text.trim() : null;
  return text;
}

function finite(value: number) {
  if (!Number.isFinite(value)) throw new Error('Результат выходит за пределы числового диапазона.');
  return value;
}

export function categoryLabel(value: Cell) {
  if (value === null) return 'Пропуск';
  if (value === '') return 'Пустая строка';
  if (typeof value !== 'string') return String(value);
  // Браузер сворачивает пробелы в доступном имени кнопки.
  const name = value.replace(/\s+/g, ' ');
  if (
    name === 'NULL' ||
    name === 'Пропуск' ||
    name === 'Пустая строка' ||
    name.startsWith('Текст «') ||
    value.trim() !== value
  ) {
    const text = name === value ? value : JSON.stringify(value).slice(1, -1).replaceAll(' ', '␣');
    return 'Текст «' + text + '»';
  }
  return value;
}

export function groupKey(value: Cell, type: string) {
  if (value === null || value === '' || !['integer', 'duration', 'number'].includes(type))
    return value;
  const { sign, order, significant } = decimal(value);
  return sign ? sign + ':' + order + ':' + significant.replace(/0+$/, '') : '0';
}

function summarize(columns: Table['columns'], rows: Row[], step: ColumnStep) {
  const { column, op, fn = 'count' } = step;
  const key = columns[column]!;
  const metric = op === 'group' ? (step.metric ?? column) : column;
  const field = columns[metric];
  if (!field) throw new Error('Выберите показатель.');
  const labels = {
    count: 'Количество строк',
    sum: '≈ Сумма',
    avg: '≈ Среднее',
    min: 'Минимум',
    max: 'Максимум',
  };
  const result = {
    name: fn === 'count' ? labels.count : labels[fn] + ' · ' + field.name,
    type: fn === 'count' ? 'integer' : 'number',
  };
  if (fn === 'min' || fn === 'max') result.type = field.type;

  function aggregate(group: Row[]) {
    if (fn === 'count') return group.length;
    const values = group.map((row) => row[metric]!).filter((x) => x !== null);
    if (!values.length) return null;
    if (fn === 'min' || fn === 'max')
      return values.reduce((a, b) =>
        compare(a, b, field!.type) * (fn === 'min' ? 1 : -1) <= 0 ? a : b,
      );
    if (!values.every(numeric)) throw new Error('Для суммы и среднего выберите числовые значения.');
    const stats = decimalSeries(values)?.stats;
    if (stats) return fn === 'avg' ? stats.average : stats.sum;
    const sum = values.reduce<number>((total, x) => total + Number(x), 0);
    return finite(fn === 'avg' ? sum / values.length : sum);
  }
  if (op === 'aggregate') return { columns: [result], rows: [[aggregate(rows)]] };
  const groups = new Map<Cell, Row[]>();
  for (const row of rows) {
    const value = groupKey(row[column]!, key.type);
    const group = groups.get(value);
    if (group) group.push(row);
    else groups.set(value, [row]);
  }
  if (op === 'unique')
    return { columns: [key], rows: Array.from(groups.values(), (group) => [group[0]![column]!]) };
  return {
    columns: [key, result],
    rows: Array.from(groups.values(), (group) => [group[0]![column]!, aggregate(group)]),
  };
}

export function removeStep(steps: Step[], index: number) {
  const next = steps.slice();
  const [removed] = next.splice(index, 1);
  if (removed?.op !== 'hide') return next;
  // Возвращённое поле сдвигает ссылки справа до первой сводки.
  let position = removed.column;
  for (let i = index; i < next.length; i++) {
    const step = { ...next[i]! };
    next[i] = step;
    const right = step.column >= position;
    if (right) step.column++;
    if (step.op === 'group' && step.metric !== undefined && step.metric >= position) step.metric++;
    if (['group', 'aggregate', 'unique'].includes(step.op)) break;
    if (step.op === 'hide' && !right) position--;
    if ((step.op === 'pin' && right) || (step.op === 'split' && !right)) position++;
  }
  return next;
}

export function transform(data: Table, steps: Step[]) {
  const names: string[] = [];
  let columns = data.columns.slice();
  let pinned = false;
  let rows = data.rows;
  let excluded: Row[] = [];

  function project(map: (row: Row) => Row | null, fallback = (row: Row) => row) {
    rows = rows.map((row) => {
      const next = map(row);
      if (!next) throw new Error('Не удалось преобразовать значение в число.');
      return next;
    });
    // Отфильтрованные записи не должны блокировать преобразование выбранных строк.
    excluded = excluded.map((row) => map(row) ?? fallback(row));
  }

  for (const step of steps) {
    const { column, op } = step;
    const field = columns[column];
    if (!field) throw new Error('В предыдущем шаге нет выбранной колонки.');
    names.push(field.name);
    if ('value' in step) {
      const { value } = step;
      const key = op === 'contains' ? String(value).toLowerCase() : groupKey(value, field.type);
      const matches: Row[] = [];
      for (const row of rows) {
        const cell = row[column]!;
        const match =
          op === 'contains'
            ? cell != null && String(cell).toLowerCase().includes(String(key))
            : groupKey(cell, field.type) === key;
        if (op === 'exclude' ? !match : match) matches.push(row);
        else excluded.push(row);
      }
      rows = matches;
      continue;
    }
    const { arg = '' } = step;
    switch (op) {
      case 'asc':
      case 'desc':
        rows = rows.slice().sort((a, b) => {
          const x = a[column]!,
            y = b[column]!;
          if (x === y) return 0;
          if (x === null || y === null) return x === null ? 1 : -1;
          return compare(x, y, field.type) * (op === 'asc' ? 1 : -1);
        });
        break;
      case 'pin':
      case 'hide': {
        if (op === 'hide' && columns.length === 1)
          throw new Error('Оставьте хотя бы одну колонку.');
        const order = columns.map((_, i) => i);
        order.splice(column, 1);
        columns.splice(column, 1);
        if (op === 'pin') {
          order.unshift(column);
          columns.unshift(field);
          pinned = true;
        } else if (column === 0) pinned = false;
        project((row) => order.map((i) => row[i]!));
        break;
      }
      case 'unpin':
        pinned = false;
        break;
      case 'group':
      case 'aggregate':
      case 'unique':
        ({ columns, rows } = summarize(columns, rows, step));
        excluded = [];
        pinned = false;
        break;
      case 'calculate': {
        const { operator = '+' } = step;
        if (!numeric(arg)) throw new Error('Введите число.');
        const y = Number(arg);
        if (operator === '/' && y === 0) throw new Error('Деление на ноль невозможно.');
        columns.push({ name: '≈ ' + field.name + ' ' + operator + ' ' + arg, type: 'number' });
        project(
          (row) => {
            const cell = row[column]!;
            if (cell === null) return [...row, null];
            if (!numeric(cell)) return null;
            const x = Number(cell);
            const operations = { '+': x + y, '-': x - y, '*': x * y, '/': x / y };
            const value = operations[operator];
            return Number.isFinite(value) ? [...row, value] : null;
          },
          (row) => [...row, null],
        );
        break;
      }
      case 'cast':
      case 'trim':
      case 'replace':
      case 'split': {
        if ((op === 'split' || op === 'replace') && !arg)
          throw new Error('Введите текст для поиска.');
        if (op === 'split')
          columns.splice(
            column,
            1,
            { name: field.name + ' 1', type: 'string' },
            { name: field.name + ' 2', type: 'string' },
          );
        else columns[column] = { ...field, type: op === 'cast' ? arg : 'string' };
        project((row) => {
          const next = row.slice();
          const cell = row[column]!;
          if (cell === null) {
            if (op === 'split') next.splice(column, 1, null, null);
            return next;
          }
          const text = String(cell);
          if (op === 'split') {
            const at = text.indexOf(arg);
            if (at < 0) next.splice(column, 1, text, null);
            else next.splice(column, 1, text.slice(0, at), text.slice(at + arg.length));
          } else if (op === 'trim') next[column] = text.trim();
          else if (op === 'replace')
            next[column] = text.replaceAll(arg, () => step.replacement ?? '');
          else {
            const converted = castValue(text, arg);
            if (converted === null) return null;
            next[column] = converted;
          }
          return next;
        });
        break;
      }
      case 'rename': {
        const name = arg.trim();
        if (!name || columns.some((c, i) => i !== column && c.name === name))
          throw new Error('Введите непустое уникальное имя колонки.');
        columns[column] = { ...field, name };
        break;
      }
    }
  }
  return {
    table: { ...data, rows, columns },
    pinned,
    names,
    relatedRows: excluded.length ? rows.concat(excluded) : rows,
  };
}
