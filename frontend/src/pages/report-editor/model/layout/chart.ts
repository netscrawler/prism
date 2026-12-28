type Series = { field?: string; title?: string; color?: string; as?: string; axis?: string };
export type ChartBlock = Record<string, unknown> & {
  kind?: string;
  series?: Series[];
  thresholds?: { to?: number; color?: string }[];
  formats?: Record<string, Record<string, unknown>>;
};

export const chartNames: Record<string, string> = {
  line: 'Линейный',
  area: 'С областями',
  bar: 'Столбчатый',
  combo: 'Комбинированный',
  scatter: 'Точечный',
  bubble: 'Пузырьковый',
  pie: 'Круговой',
  doughnut: 'Кольцевой',
  funnel: 'Воронка',
  treemap: 'Дерево прямоугольников',
  heatmap: 'Тепловая карта',
  gauge: 'Индикатор',
  radar: 'Лепестковый',
  sankey: 'Диаграмма Санкея',
};

export function chartFields(
  block: ChartBlock,
  kind = block.kind,
  split = block.split_by !== undefined || block.value !== undefined,
) {
  switch (kind) {
    case 'line':
    case 'bar':
    case 'area':
      return ['x', 'stacked', 'horizontal', ...(split ? ['split_by', 'value'] : ['series'])];
    case 'combo':
      return ['x', 'series'];
    case 'scatter':
      return ['x', 'y', 'split_by'];
    case 'bubble':
      return ['x', 'y', 'size', 'split_by'];
    case 'pie':
    case 'doughnut':
    case 'funnel':
      return ['label', 'value'];
    case 'treemap':
      return ['label', 'value', 'parent'];
    case 'heatmap':
      return ['x', 'y', 'value'];
    case 'gauge':
      return ['value', 'min', 'max', 'thresholds'];
    case 'radar':
      return ['label', 'series'];
    case 'sankey':
      return ['source', 'target', 'value'];
    default:
      return [];
  }
}

export function axisDefaults(block: ChartBlock, types?: Map<string, string>): ChartBlock {
  const fields = chartFields(block);
  if (!types?.size || !fields.includes('x')) return {};
  const numbers: string[] = [];
  const dates: string[] = [];
  const categories: string[] = [];
  for (const [name, type] of types) {
    if (name === block.split_by || name === block.size) continue;
    if (type === 'number' || type === 'integer') numbers.push(name);
    if (type === 'date' || type === 'datetime') dates.push(name);
    if (type === 'string' || type === 'boolean') categories.push(name);
  }
  const patch: ChartBlock = {};
  if (fields.includes('y')) {
    const pair = block.kind === 'heatmap' ? [...dates, ...categories] : numbers;
    const free = pair.filter((name) => name !== block.x && name !== block.y);
    if (!block.x && !block.y && free.length === 2) [patch.x, patch.y] = free;
    else if (free.length === 1 && block.x && !block.y) patch.y = free[0];
    else if (free.length === 1 && block.y && !block.x) patch.x = free[0];
    if (block.kind !== 'heatmap') return patch;
  } else {
    const candidates = dates.length ? dates : categories;
    if (!block.x && candidates.length === 1) patch.x = candidates[0];
  }
  const measures = numbers.filter((name) => name !== block.x && name !== block.y);
  if (measures.length === 1) {
    const field = measures[0]!;
    if (fields.includes('value') && !block.value) patch.value = field;
    if (fields.includes('series') && !block.series?.length)
      patch.series = [block.kind === 'combo' ? { field, as: 'bar', axis: 'left' } : { field }];
  }
  return patch;
}

export function changeChart(block: ChartBlock, kind: string, split?: boolean) {
  const fields = chartFields(block, kind, split);
  const changes: Record<string, unknown> = { kind };
  const losses: string[] = [];
  for (const key of chartFields(block)) {
    if (block[key] !== undefined && !fields.includes(key)) {
      changes[key] = undefined;
      losses.push(key);
    }
  }
  if (fields.includes('stacked') && fields.includes('split_by') && block.split_by === undefined)
    changes.split_by = '';
  if (fields.includes('series') && block.series?.length) {
    if (kind === 'combo' && block.kind !== 'combo')
      changes.series = block.series.map((item) => ({ ...item, as: 'bar', axis: 'left' }));
    if (kind !== 'combo' && block.kind === 'combo') {
      changes.series = block.series.map(({ field, title, color }) => ({ field, title, color }));
      losses.push('as', 'axis');
    }
  }
  return { changes, losses };
}
