import { luaRef, sqlName } from './inputCompletion';
import { fieldLabel } from '../../../shared/api/fields';
import type { EditorComponent, PreviewArtifact } from '../../../shared/api';
import type { Schema } from './schema';
import type { GraphNode } from './graph';

type NodeValues = {
  id: string;
  component: string;
  inputs?: string[];
  connection?: string;
  output?: string;
  properties?: Record<string, unknown>;
};

export type ReportValues = {
  name?: string;
  nodes?: NodeValues[];
  uses_period?: boolean;
  parameters?: { name?: string; type?: string; options_from?: unknown }[];
};

export const comparisons = {
  eq: '= Равно',
  neq: '≠ Не равно',
  lt: '< Меньше',
  le: '≤ Меньше или равно',
  gt: '> Больше',
  ge: '≥ Больше или равно',
};

export const joins = new Set(['xf.join', 'xf.join.cross', 'xf.lookup', 'xf.semi', 'xf.anti']);

export const setOperations: Record<string, string> = {
  'xf.union': 'Объединить строки без повторов.',
  'xf.unionall': 'Объединить строки с повторами в порядке таблиц.',
  'xf.intersect': 'Оставить строки, которые есть во всех таблицах, без повторов.',
  'xf.except': 'Оставить строки первой таблицы, которых нет в остальных, без повторов.',
};

export const subtotals = new Set(['xf.rollup', 'xf.cube']);

export const windowAggregates = new Set(['xf.aggwin', 'xf.cumulative']);

export const windowOperations: Record<string, string> = {
  'xf.rownum': 'Нумерация строк в каждой группе начинается с 1.',
  'xf.rank': 'Равные ключи получают одно место, следующие места пропускаются. Например, 1, 1, 3.',
  'xf.denserank':
    'Равные ключи получают одно место, следующее идёт без пропусков. Например, 1, 1, 2.',
  'xf.ntile':
    'Строки делятся на части по порядку. Первые части получают по одной лишней строке, если есть остаток.',
  'xf.first': 'Значение первой строки всей группы, включая NULL.',
  'xf.last': 'Значение последней строки всей группы, включая NULL.',
  'xf.lead': 'Значение на указанное число строк вперёд. За границей группы получится NULL.',
  'xf.lag': 'Значение на указанное число строк назад. За границей группы получится NULL.',
};

export const orderedFills = new Set(['xf.fill_forward', 'xf.fill_backward']);

export function numericArgument(text: string) {
  if (!text) return undefined;
  const value = Number(text);
  // Ненулевая мантисса могла округлиться до нуля за пределами DOUBLE.
  if (value === 0 && /^[^eE]*[1-9]/.test(text)) return text;
  return /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(text) && Number.isFinite(value)
    ? value
    : text;
}

export const stringOperations = new Set([
  'xf.split',
  'xf.text.match',
  'xf.text.replace',
  'xf.regex',
  'xf.regex.match',
  'xf.regex.extract',
  'xf.url.parse',
  'xf.text.similarity',
  'xf.text.base64',
  'xf.text.padding',
  'xf.text.reverse',
  'xf.text.repeat',
  'xf.text.slug',
  'xf.text.strip_html',
  'xf.text.tocolumns',
  'xf.num.round',
  'xf.num.mod',
  'xf.num.abs',
  'xf.num.sqrt',
  'xf.num.bucketize',
  'xf.num.log',
  'xf.num.power',
  'xf.dt.parse',
  'xf.dt.format',
  'xf.dt.epoch',
  'xf.dt.extract',
  'xf.dt.diff',
  'xf.dt.bin',
  'xf.dt.tz',
  'xf.dt.trunc',
  'xf.dt.add',
  'xf.hash',
  'xf.format',
  'xf.concat',
  'xf.trim',
  'xf.case',
  'xf.length',
  'xf.substring',
]);

export const fieldLists = new Set([
  ...joins,
  'xf.map',
  ...Object.keys(setOperations),
  'xf.project',
  'xf.dropcol',
  'xf.reorder',
  'xf.rename',
  'xf.cast',
  'xf.addcol',
  'xf.uuid',
  'xf.dt.now',
  'xf.surrogatekey',
  'xf.compare',
  'xf.filter',
  'xf.distinct',
  'xf.groupby',
  ...subtotals,
  'xf.count',
  'xf.sort',
  'xf.topn',
  'xf.skip',
  'xf.sample',
  'xf.rank.filter',
  ...orderedFills,
  ...windowAggregates,
  ...Object.keys(windowOperations),
  ...stringOperations,
  'xf.sessionize',
  'xf.approx.quantile',
  'xf.fill_constant',
  'xf.coalesce',
]);

const supported = new Set([
  ...fieldLists,
  'src.appmetrica',
  'src.jira',
  'src.metabase',
  'src.http',
  'src.postgres',
  'src.dataset',
  'src.prometheus',
  'src.grafana_alerts',
  'src.zabbix',
  'xf.sql',
  'xf.lua',
  'qa.assert',
  'snk.report',
]);
const dialect = 'https://json-schema.org/draft/2020-12/schema';

export function unsupported(
  value: unknown,
  schema: Schema,
  path: string,
  defs?: Record<string, Schema>,
): string | undefined {
  if (schema.$defs) defs = schema.$defs;
  if (defs && schema.$ref) {
    const target = defs[schema.$ref.replace('#/$defs/', '')];
    return target ? unsupported(value, target, path, defs) : path;
  }
  if (schema.oneOf && (defs || !schema.type)) {
    return schema.oneOf.some((option) => !unsupported(value, option.then ?? option, path, defs))
      ? undefined
      : path;
  }
  if (defs && schema.const !== undefined) return value === schema.const ? undefined : path;
  if (schema.type === 'array' && schema.items) {
    if (!Array.isArray(value)) return path;
    for (const [index, item] of value.entries()) {
      const issue = unsupported(item, schema.items, path + '/' + index, defs);
      if (issue) return issue;
    }
  } else if (schema.type === 'object') {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return path;
    for (const [name, item] of Object.entries(value)) {
      const child = Object.hasOwn(schema.properties ?? {}, name)
        ? schema.properties?.[name]
        : schema.additionalProperties;
      const key = path + '/' + name;
      if (!child) return key;
      if (key === 'snk.report/properties/layout') continue;
      const issue = unsupported(item, child, key, defs);
      if (issue) return issue;
    }
  } else {
    // Пока автор набирает экспоненту, «1e-» должно оставаться в редактируемой форме.
    if (typeof value === 'string') {
      if (schema.type === 'integer' && path === 'xf.num.bucketize/properties/buckets') return;
      if (
        schema.type === 'number' &&
        (path === 'xf.num.log/properties/base' ||
          path === 'xf.num.power/properties/exponent' ||
          path === 'xf.num.bucketize/properties/low' ||
          path === 'xf.num.bucketize/properties/high')
      )
        return;
    }
    // Дробное значение исправляется в самой форме.
    if (
      schema.type === 'integer' &&
      typeof value === 'number' &&
      (defs ||
        path.startsWith('history/') ||
        path === 'live/cache_ttl_minutes' ||
        /\/properties\/(count|seed|buckets|offset|start|length)$/.test(path))
    )
      return;
    const types = Array.isArray(schema.type) ? schema.type : [schema.type ?? 'string'];
    if (
      !types.some((type) => (type === 'integer' ? Number.isInteger(value) : typeof value === type))
    )
      return path;
  }
}

export function incompatible(report: ReportValues, schema: Schema, catalog: EditorComponent[]) {
  const variants = schema.properties?.nodes?.items?.oneOf;
  if (
    schema.$schema !== dialect ||
    schema.properties?.schema_version?.const !== 2 ||
    !Array.isArray(variants)
  )
    return 'Неизвестная версия схемы отчёта.';
  for (const [key, value] of Object.entries(report)) {
    if (key === 'nodes' || key === 'x-ui' || key === 'schema_version') continue;
    const field = schema.properties?.[key];
    const issue =
      field && Object.hasOwn(schema.properties, key) ? unsupported(value, field, key) : key;
    if (issue)
      return (
        fieldLabel({ path: '/' + issue }, report.nodes, report.parameters) +
        ' · Неизвестное поле или тип значения.'
      );
  }
  for (const [index, node] of (report.nodes ?? []).entries()) {
    const name = node.component;
    const def = catalog.find((c) => c.name === name);
    const variant = variants.find((v) => v.properties?.component?.const === name);
    const props = def?.properties_schema as Schema | undefined;
    if (
      !supported.has(name) ||
      !variant?.properties?.properties ||
      !props?.properties ||
      !def?.connection ||
      (props.$schema && props.$schema !== dialect)
    )
      return 'Неизвестная схема компонента «' + name + '».';
    const issue =
      unsupported(node, variant, name) ||
      unsupported(node.properties ?? {}, props, name + '/properties');
    if (issue)
      return (
        fieldLabel({ path: '/nodes/' + index + issue.slice(name.length) }, report.nodes) +
        ' · Неизвестное поле или тип значения.'
      );
  }
}

export function context(
  report: ReportValues,
  nodes: GraphNode[],
  node: GraphNode,
  columns?: ReadonlyMap<string, ReadonlyMap<string, PreviewArtifact['tables'][number]['columns']>>,
) {
  const fields: string[] = [];
  const tables: string[] = [];
  const fieldsByTable = new Map<string, string[]>();
  const fieldTypes = new Map<string, Map<string, string>>();
  const lua = node.component === 'xf.lua';
  const owners = new Map<string, number>();
  for (const id of node.inputs) {
    const index = nodes.findIndex((n) => n.id === id);
    const source = nodes[index];
    if (!source || source.outputConflict) continue;
    const names =
      fieldLists.has(node.component) && source.component === 'xf.lua' && !source.tables.length
        ? (columns?.get(id)?.keys() ?? [])
        : source.tables;
    for (const name of names) owners.set(name, owners.has(name) ? -1 : index);
  }
  for (const [name, index] of owners) {
    if (index < 0) continue;
    const source = nodes[index]!;
    tables.push(name);
    const outputs = (
      source.component === 'xf.lua' ? report.nodes?.[index]?.properties?.outputs : undefined
    ) as { name?: string; columns?: { name?: string; type?: string }[] }[] | undefined;
    const known =
      columns?.get(source.id)?.get(name) ??
      outputs?.find((output) => output.name === name)?.columns;
    if (!known) continue;
    const names: string[] = [];
    const types = new Map<string, string>();
    fieldTypes.set(name, types);
    fieldsByTable.set(name, names);
    for (const column of known)
      if (column.name) {
        if (column.type) types.set(column.name, column.type);
        names.push(column.name);
        fields.push(
          lua
            ? 'inputs' + luaRef(name) + '.records[1]' + luaRef(column.name)
            : sqlName(name) + '.' + sqlName(column.name),
        );
      }
  }
  const params = (report.parameters ?? []).flatMap((p) => (p.name ? [p.name] : []));
  if (report.uses_period !== false) params.push('period_from', 'period_to');
  const hints = lua
    ? [
        'inputs',
        'params',
        ...tables.map((t) => 'inputs' + luaRef(t)),
        ...params.map((p) => 'params' + luaRef(p)),
      ]
    : ['_params', ...tables.map((t) => sqlName(t)), ...params.map((p) => '_params.' + sqlName(p))];
  return { tables, fieldsByTable, fieldTypes, fields, params, hints: [...hints, ...fields] };
}

// DuckDB не различает регистр только у латинских букв ASCII.
export function identifierKey(name: string) {
  return name.replace(/[A-Z]/g, (letter) => letter.toLowerCase());
}
