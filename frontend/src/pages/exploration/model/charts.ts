import type {
  DashboardVisualization,
  ExecuteExplorationResponse as Table,
} from '../../../shared/api';
import { categoryLabel, looksNumeric, numeric } from './columns';
import { histogram } from './profile';

type Field = { label: string; options: string[] };
type Chart = {
  kind: DashboardVisualization['kind'];
  title: string;
  fields: Field[];
  splitOptions: string[];
  render: (names: string[]) => DashboardVisualization | undefined;
};

export type ChartConfig = {
  kind: string;
  names: string[];
  split?: string;
  calculation?: 'rows' | 'sum';
};

const groupedKinds = ['bar', 'area', 'combo', 'line', 'pie', 'doughnut', 'heatmap'];

export function changeChart(choice: Chart, current?: ChartConfig): ChartConfig {
  const { kind, fields } = choice;
  const names = fields.map((field) => field.options[0]!);
  if (!current || !groupedKinds.includes(kind) || !groupedKinds.includes(current.kind))
    return { kind, names };
  const axis = current.names[0]!;
  const metric = current.names[current.kind === 'heatmap' ? 2 : 1]!;
  const target = kind === 'heatmap' ? 2 : 1;
  if (!fields[0]!.options.includes(axis) || !fields[target]!.options.includes(metric))
    return { kind, names };
  names[0] = axis;
  names[target] = metric;
  if (kind === 'heatmap' || kind === 'combo') {
    const extra = kind === 'heatmap' ? 1 : 2;
    names[extra] = fields[extra]!.options.find((name) => name !== axis && name !== metric)!;
  }
  if (current.split !== undefined) return { kind, names };
  return { ...current, kind, names };
}

export function repeatsCategory(view: DashboardVisualization) {
  if (!('points' in view || 'series' in view) || view.time_zone) return false;
  const points = 'points' in view ? view.points : view.series[0]?.points;
  return !!points && new Set(points.map((p) => p.x)).size < points.length;
}

export function needsSum(data: Table, view: DashboardVisualization, calculation: unknown) {
  if (view.kind !== 'heatmap' || calculation === 'sum') return false;
  const metric = data.columns.findIndex((c) => c.name === view.columns[2]);
  return view.samples.length < data.rows.filter((row) => present(row[metric])).length;
}

function repeatedTime(view: DashboardVisualization) {
  if (!('points' in view || 'series' in view) || !view.time_zone) return false;
  const points = 'points' in view ? view.points : view.series[0]!.points;
  return points.some((p, i) => p.position === points[i - 1]?.position);
}

export function checkChartTransfer(
  data: Table,
  view: DashboardVisualization,
  { calculation, split }: Pick<ChartConfig, 'split' | 'calculation'>,
) {
  if (split !== undefined || repeatedTime(view))
    throw new Error('Сгруппируйте данные по времени и сериям в запросе перед переносом графика.');
  if (needsSum(data, view, calculation)) throw new Error('Подтвердите сумму на тепловой карте.');
  if (calculation === 'sum' && repeatsCategory(view))
    throw new Error('Сгруппируйте данные и вычислите сумму в запросе перед переносом графика.');
}

function present(
  value: Table['rows'][number][number] | undefined,
): value is string | number | boolean {
  return value != null && value !== '';
}

export function timestamp(text: string) {
  if (!/^\d{4}-\d{2}-\d{2}(?:[T ].*)?$/.test(text)) return NaN;
  const local = /^\d{4}-\d{2}-\d{2}[T ]\d\d:\d\d(?::\d\d(?:\.\d+)?)?$/.test(text);
  return Date.parse(local ? text.replace(' ', 'T') + 'Z' : text);
}

// PostgreSQL может вернуть календарную дату как полночь со смещением.
export function timeKey(value: string, type: string) {
  return type === 'date' ? value.slice(0, 10) : value;
}

function validTime(value: unknown, type: string) {
  if (typeof value !== 'string' || !Number.isFinite(timestamp(value))) return false;
  if (
    type === 'date' &&
    value.length !== 10 &&
    !/^[T ]00:00:00(?:\.0+)?(?:Z|[+-]\d\d:\d\d)?$/.test(value.slice(10))
  )
    return false;
  const day = value.slice(0, 10);
  return new Date(day).toISOString().startsWith(day);
}

export function fields({ columns, rows }: Table) {
  const metrics: number[] = [],
    times: number[] = [],
    categories: number[] = [];
  columns.forEach(({ type }, i) => {
    const values = rows.map((row) => row[i]).filter(present);
    if (!values.length) {
      if (rows.length && type === 'string') categories.push(i);
      return;
    }
    if (['integer', 'number', 'duration'].includes(type)) {
      if (values.every(numeric)) metrics.push(i);
    } else if (type === 'date' || type === 'datetime') {
      if (values.every((value) => validTime(value, type))) times.push(i);
    } else categories.push(i);
  });
  return { metrics, times, categories };
}

export function chartHint(data: Table, saved?: { kind: string; names: string[] }) {
  const change = 'На вкладке «Таблица» нажмите заголовок и выберите «Изменить тип».';
  const { metrics, categories, times } = fields(data);
  const invalid = data.columns.find(
    (c, i) =>
      ['date', 'datetime'].includes(c.type) &&
      !times.includes(i) &&
      data.rows.some((row) => present(row[i])),
  );
  if (invalid)
    return (
      'Проверьте даты в поле «' + invalid.name + '». Исправьте значения в источнике или запросе.'
    );
  if (saved) {
    const { kind, names } = saved;
    for (const [i, name] of names.entries()) {
      const column = data.columns.findIndex((c) => c.name === name);
      if (column < 0) return 'Колонки «' + name + '» нет в результате. Выберите другую колонку.';
      const category =
        (kind === 'heatmap' && i < 2) || (i === 0 && ['pie', 'doughnut'].includes(kind));
      const axis = i === 0 && ['line', 'bar', 'area', 'combo'].includes(kind);
      if (category || axis) {
        if (categories.includes(column) || (axis && times.includes(column))) continue;
        return (
          'Для поля «' + name + '» нужен тип «Текст»' + (axis ? ' или дата' : '') + '. ' + change
        );
      }
      if (!metrics.includes(column)) return 'Для поля «' + name + '» нужен тип «Число». ' + change;
    }
    return 'Проверьте значения и привязки полей ' + names.join(', ') + '.';
  }

  const convertible: string[] = [],
    check: string[] = [];
  data.columns.forEach(({ name }, i) => {
    const values = data.rows.map((row) => row[i]).filter(present);
    if (!values.length || !values.some(numeric)) return;
    const safe = values.every(looksNumeric) && !data.rows.some((row) => row[i] === '');
    const list = safe ? convertible : check;
    list.push('«' + name + '»');
  });
  const hints = ['Для показателя нужен тип «Число».'];
  if (convertible.length)
    hints.push('Можно преобразовать ' + convertible.slice(0, 8).join(', ') + '.');
  if (!convertible.length && !check.length)
    check.push(...data.columns.slice(0, 8).map((c) => '«' + c.name + '»'));
  if (check.length) hints.push('Проверьте значения в полях ' + check.slice(0, 8).join(', ') + '.');
  return [...hints, change].join(' ');
}

export function charts(data: Table): Chart[] {
  const { columns, rows } = data;
  const index = new Map<string, number>();
  columns.forEach(({ name }, i) => index.set(name, index.has(name) ? -1 : i));
  const names = (indices: number[]) =>
    indices.map((i) => columns[i]!.name).filter((name) => index.get(name)! >= 0);
  const fieldsByType = fields(data);
  const numbers = names(fieldsByType.metrics),
    dates = names(fieldsByType.times),
    categories = names(fieldsByType.categories);
  if (!numbers.length) return [];
  const choices: Chart[] = [];
  function add(
    kind: Chart['kind'],
    title: string,
    fields: Field[],
    build: (names: string[], indices: number[]) => DashboardVisualization | undefined,
  ) {
    if (fields.some((f) => !f.options.length)) return;
    choices.push({
      kind,
      title,
      fields,
      splitOptions: kind === 'line' ? categories.filter(Boolean) : [],
      render(names) {
        if (
          names.length !== fields.length ||
          new Set(names).size !== names.length ||
          !fields.every((f, i) => f.options.includes(names[i]!))
        )
          return;
        return build(
          names,
          names.map((name) => index.get(name)!),
        );
      },
    });
  }
  const metric = { label: 'Показатель', options: numbers };
  const lon = numbers.filter((n) => /^(lon|lng|longitude|долгота)$/i.test(n));
  const lat = numbers.filter((n) => /^(lat|latitude|широта)$/i.test(n));
  if (lon.length && lat.length) {
    add(
      'map',
      'Карта',
      [
        { label: 'Долгота', options: lon },
        { label: 'Широта', options: lat },
      ],
      (names, indices) => {
        const samples = [];
        for (const row of rows) {
          const x = row[indices[0]!],
            y = row[indices[1]!];
          if (present(x) && present(y) && Math.abs(Number(x)) <= 180 && Math.abs(Number(y)) <= 90)
            samples.push([Number(x), Number(y), x + ', ' + y]);
        }
        if (samples.length) return { kind: 'map', columns: [...names, 'Координаты'], samples };
      },
    );
  }

  function series(
    kind: 'combo' | 'line' | 'bar' | 'area' | 'pie' | 'doughnut',
    title: string,
    options: string[],
  ) {
    const fields = [{ label: 'Ось X', options }, metric];
    if (kind === 'combo') fields.push({ ...second(numbers), label: 'Линия' });
    add(kind, title, fields, (names, indices) => {
      const label = names[1]!;
      const time = dates.includes(names[0]!);
      function pointsFor(i: number) {
        const points = [];
        for (const row of rows) {
          const key = row[indices[0]!],
            value = row[i];
          if (time && !present(key)) continue;
          const x = time
            ? timeKey(String(key), columns[indices[0]!]!.type)
            : categoryLabel(key ?? null);
          points.push({
            x,
            position: time ? timestamp(x) : points.length,
            y: present(value) ? Number(value) : null,
          });
        }
        if (time) points.sort((a, b) => a.position - b.position);
        return points;
      }
      const points = pointsFor(indices[1]!);
      if (!points.some((p) => p.y !== null)) return;
      const axis = time
        ? { time_zone: 'UTC', date_only: points.every((p) => p.x.length === 10) }
        : {};
      if (kind === 'combo')
        return {
          kind,
          series: [
            { label, as: 'bar', points },
            { label: names[2]!, as: 'line', points: pointsFor(indices[2]!) },
          ],
          ...axis,
        };
      if (kind === 'bar' || kind === 'area')
        return { kind, series: [{ label, as: kind, points }], ...axis };
      return { kind, label, points, ...axis };
    });
  }
  const axis = [...dates, ...categories];

  const second = (options: string[]) => ({
    label: 'Ось Y',
    options: [...options.slice(1), options[0]!],
  });
  if (dates.length) series('line', 'Линия', axis);
  if (categories.length >= 2) {
    add(
      'heatmap',
      'Тепловая карта',
      [{ label: 'Ось X', options: categories }, second(categories), metric],
      (names, indices) => {
        const sums = new Map<string, [string, string, number]>();
        for (const row of rows) {
          const x = row[indices[0]!],
            y = row[indices[1]!],
            value = row[indices[2]!];
          if (!present(value)) continue;
          const key = JSON.stringify([x, y]);
          const total = (sums.get(key)?.[2] ?? 0) + Number(value);
          if (!Number.isFinite(total)) return;
          sums.set(key, [categoryLabel(x ?? null), categoryLabel(y ?? null), total]);
        }
        if (sums.size) return { kind: 'heatmap', columns: names, samples: [...sums.values()] };
      },
    );
  }
  series('bar', 'Столбцы', [...categories, ...dates]);
  if (numbers.length >= 2) {
    series('combo', 'Столбцы и линия', axis);
    const axes = [{ label: 'Ось X', options: numbers }, second(numbers)];
    for (const kind of ['scatter', 'bubble'] as const) {
      if (kind === 'bubble' && numbers.length < 3) continue;
      const fields =
        kind === 'scatter'
          ? axes
          : [...axes, { label: 'Размер', options: [...numbers.slice(2), ...numbers.slice(0, 2)] }];
      add(
        kind,
        kind === 'scatter' ? 'Точечная диаграмма' : 'Пузырьковая диаграмма',
        fields,
        (names, indices) => {
          const samples = [];
          for (const row of rows) {
            const values = indices.map((i) => row[i]);
            if (values.every(present)) samples.push(values.map(String));
          }
          if (samples.length) return { kind, columns: names, samples };
        },
      );
    }
  }
  if (!dates.length) series('line', 'Линия', axis);
  series('area', 'Область', axis);
  series('pie', 'Круговая диаграмма', categories);
  series('doughnut', 'Кольцевая диаграмма', categories);
  const indicators = {
    kpi: 'KPI',
    stat: 'Число',
    sparkline: 'Мини-график',
    gauge: 'Шкала',
    bar_gauge: 'Полоса',
  };
  for (const kind of ['kpi', 'stat', 'sparkline', 'gauge', 'bar_gauge'] as const) {
    add(kind, indicators[kind], [metric], (names, indices) => {
      const label = names[0]!;
      const values = rows.map((row) => {
        const v = row[indices[0]!];
        if (!present(v)) return null;
        return typeof v === 'string' && /^[+-]?\d+$/.test(v) ? v : Number(v);
      });
      const valid = values.filter((v) => v !== null);
      const value = valid.at(-1)!;
      if (kind === 'sparkline') {
        // Общий рендерер использует BigInt для всего ряда, если встречается строка.
        if (valid.some((v) => typeof v === 'number' && !Number.isInteger(v)))
          return {
            kind,
            label,
            value,
            values: values.map((v) => (v === null ? null : Number(v))),
          };
        return { kind, label, value, values };
      }
      if (kind === 'gauge' || kind === 'bar_gauge') {
        const min = valid.reduce<number>((m, v) => Math.min(m, Number(v)), 0);
        const max = valid.reduce<number>((m, v) => Math.max(m, Number(v)), 0);
        return { kind, label, value, min, max: max === min ? 1 : max };
      }
      const previous = valid.at(-2);
      if (kind === 'kpi' && previous !== undefined) {
        if (
          [value, previous].every((v) => typeof v === 'string' || Number.isInteger(v)) &&
          (typeof value === 'string' || typeof previous === 'string')
        )
          return { kind, label, value, delta: String(BigInt(value) - BigInt(previous)) };
        const delta = Number(value) - Number(previous);
        if (Number.isFinite(delta)) return { kind, label, value, delta };
      }
      return { kind, label, value };
    });
  }
  add('histogram', 'Гистограмма', [metric], (_, indices) => {
    const values = rows
      .map((row) => row[indices[0]!])
      .filter(present)
      .map(Number)
      .sort((a, b) => a - b);
    return {
      kind: 'histogram',
      columns: ['От', 'До', 'Частота'],
      samples: histogram(values).map((bin) => [bin.from, bin.to, bin.count]),
    };
  });
  if (rows.length > 1 && numbers.length === 1 && !axis.length) choices.unshift(choices.pop()!);
  return choices;
}

export function timeChart(
  data: Table,
  base: DashboardVisualization,
  config: ChartConfig,
  options: string[],
): {
  view?: DashboardVisualization;
  repeated: boolean;
  options?: string[];
  error?: string;
} {
  if (!('points' in base || 'series' in base) || !base.time_zone) {
    if (config.split !== undefined)
      return {
        options: [],
        repeated: false,
        error: 'Для разбиения по сериям выберите дату на оси X или снимите разбиение.',
      };
    return { view: base, repeated: false };
  }
  const { names, split, calculation } = config;
  const points = 'points' in base ? base.points : base.series[0]!.points;
  const dates = new Map<number, string>();
  for (const { position, x } of points)
    dates.set(position, base.date_only ? x.split('-').reverse().join('.') : x);
  let repeated = false;
  let overflow = false;
  function align(entries: typeof points) {
    const values = new Map<number, number | null>();
    for (const { position, y } of entries) {
      if (values.has(position)) repeated = true;
      const previous = values.get(position) ?? null;
      const total = y === null ? previous : (previous ?? 0) + y;
      if (total !== null && !Number.isFinite(total)) overflow = true;
      values.set(position, total);
    }
    return Array.from(dates, ([position, x]) => ({ position, x, y: values.get(position) ?? null }));
  }
  let view: DashboardVisualization;
  if (split !== undefined) {
    if (!options.includes(split))
      return {
        options,
        repeated: false,
        error: 'Поле «' + split + '» недоступно. Выберите другую серию.',
      };
    const [day, metric, by] = [...names, split].map((name) =>
      data.columns.findIndex((c) => c.name === name),
    );
    const groups = new Map<string, typeof points>();
    for (const row of data.rows) {
      const key = row[day!],
        value = row[metric!];
      if (!present(key)) continue;
      const label = categoryLabel(row[by!] ?? null);
      const group = groups.get(label) ?? [];
      const x = timeKey(String(key), data.columns[day!]!.type);
      group.push({
        position: timestamp(x),
        x,
        y: present(value) ? Number(value) : null,
      });
      groups.set(label, group);
    }
    if (groups.size * dates.size > 100000 || groups.size > 100)
      return {
        options,
        repeated: false,
        error:
          'Можно показать до 100 серий и 100 000 точек. Сократите выборку или выберите другое поле.',
      };
    view = {
      kind: 'combo',
      time_zone: base.time_zone,
      date_only: base.date_only,
      series: Array.from(groups, ([label, entries]) => ({
        label,
        as: 'line',
        points: align(entries),
      })),
    };
  } else if ('points' in base) view = { ...base, points: align(points) };
  else view = { ...base, series: base.series.map((s) => ({ ...s, points: align(s.points) })) };
  if (repeated && calculation !== 'sum')
    return {
      options,
      repeated,
      error:
        options.length && split === undefined
          ? 'Время повторяется. Выберите разбиение или сумму по времени.'
          : 'Время повторяется. Выберите сумму по времени.',
    };
  if (overflow)
    return { options, repeated, error: 'Сумма слишком велика. Проверьте значения в запросе.' };
  return { options, repeated, view };
}
