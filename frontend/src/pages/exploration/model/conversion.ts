import type {
  DatasetColumn,
  DatasetDraft,
  ExecuteExplorationResponse as Table,
} from '../../../shared/api';
import { charts, checkChartTransfer } from './charts';
import { transferGraph, type TransferRequest } from './transfer';

export function convertDataset(
  requests: TransferRequest[],
  data: Table,
  name: string,
): DatasetDraft {
  const graph = transferGraph(requests);
  const last = graph.nodes.at(-1)!;
  const seen = new Set<string>();
  const columns = data.columns.map(({ name, type }): DatasetColumn => {
    const key = name.replace(/[A-Z]/g, (letter) => letter.toLowerCase());
    if (!name.trim() || seen.has(key))
      throw new Error('Для набора задайте непустые уникальные имена колонок.');
    seen.add(key);
    if (
      type !== 'string' &&
      type !== 'integer' &&
      type !== 'number' &&
      type !== 'boolean' &&
      type !== 'date' &&
      type !== 'datetime' &&
      type !== 'duration'
    )
      throw new Error('В наборе не поддерживается тип одной из колонок.');
    return { name, type };
  });
  if (!columns.length) throw new Error('Для набора нужна хотя бы одна колонка.');
  return {
    name,
    definition: {
      schema_version: 2,
      ...graph,
      outputs: [{ node: last.id, table: last.output, columns }],
    },
  };
}

function chartFields(kind: string, [x, y, third]: string[]) {
  switch (kind) {
    case 'bar':
    case 'line':
    case 'area':
      return { x, series: [{ field: y }] };
    case 'combo':
      return {
        x,
        series: [
          { field: y, as: 'bar', axis: 'left' },
          { field: third, as: 'line', axis: 'left' },
        ],
      };
    case 'pie':
    case 'doughnut':
      return { label: x, value: y };
    case 'scatter':
      return { x, y };
    case 'bubble':
      return { x, y, size: third };
    case 'heatmap':
      return { x, y, value: third };
  }
}

function reportRows(data: Table, table: string, saved: unknown) {
  if (saved === undefined) return [{ blocks: [{ id: 'result', type: 'table', w: 12, table }] }];
  if (
    !saved ||
    typeof saved !== 'object' ||
    !('items' in saved) ||
    !Array.isArray(saved.items) ||
    !saved.items.length
  )
    throw new Error('Настройте графики заново.');
  const choices = charts(data);
  return saved.items.map((item, i) => {
    const prefix = 'График ' + (i + 1) + '. ';
    const choice = choices.find((c) => c.kind === item?.kind);
    const names: unknown = item?.names;
    const badFields = prefix + 'Проверьте поля и типы колонок.';
    if (!choice || !Array.isArray(names)) throw new Error(badFields);
    const view = choice.render(names);
    if (!view || data.columns.some((c) => names.includes(c.name) && c.type === 'duration'))
      throw new Error(badFields);
    checkChartTransfer(data, view, item.calculation);
    if (view.kind === 'heatmap' && view.samples.length !== data.rows.length)
      throw new Error(prefix + 'Сгруппируйте данные по обеим осям и исключите пропуски в запросе.');
    const kind = choice.kind;
    const fields = chartFields(kind, names);
    if (!fields)
      throw new Error(
        prefix + 'Вид «' + choice.title + '» недоступен в отчёте. Выберите другой вид.',
      );
    if (data.rows.length * (kind === 'combo' ? 2 : 1) > 5000)
      throw new Error(prefix + 'Ограничьте выборку до 5000 точек.');
    return {
      blocks: [
        {
          id: 'chart_' + (i + 1),
          type: 'chart',
          w: 12,
          title: choice.title,
          table,
          kind,
          ...fields,
        },
      ],
    };
  });
}

export function convertReport(
  requests: TransferRequest[],
  data: Table,
  name: string,
  saved: unknown,
) {
  if (!/^[A-Za-z0-9_.-]{1,64}$/.test(name))
    throw new Error(
      'Имя отчёта до 64 символов. Используйте латинские буквы, цифры, точку, дефис и подчёркивание.',
    );
  const { nodes, parameters } = transferGraph(requests);
  const last = nodes.at(-1)!;
  const rows = reportRows(data, last.output, saved);
  const report = {
    id: 'report',
    component: 'snk.report',
    inputs: [last.id],
    properties: {
      title: name,
      file_name: name,
      formats: ['html'],
      layout: {
        page: { orientation: 'portrait' },
        tabs: [{ id: 'result', title: 'Результат', rows }],
      },
    },
  };
  return {
    dsl: {
      schema_version: 2 as const,
      name,
      title: name,
      active: false,
      evaluation: 'true',
      uses_period: false,
      parameters,
      nodes: [...nodes, report],
    },
  };
}
