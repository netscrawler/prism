import { fieldLabel } from '../../../shared/api/fields';
import type { EditorComponent } from '../../../shared/api';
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

const supported = new Set([
  'src.appmetrica',
  'src.jira',
  'src.metabase',
  'src.http',
  'src.postgres',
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
  if (defs && schema.$ref) {
    const target = defs[schema.$ref.replace('#/$defs/', '')];
    return target ? unsupported(value, target, path, defs) : path;
  }
  if (defs && schema.oneOf) {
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
    // Дробное значение лимита исправляется в самой форме.
    if (
      schema.type === 'integer' &&
      typeof value === 'number' &&
      (defs || path.startsWith('history/') || path === 'live/cache_ttl_minutes')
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

export function context(report: ReportValues, nodes: GraphNode[], node: GraphNode) {
  const fields: string[] = [];
  const tables: string[] = [];
  const fieldsByTable = new Map<string, string[]>();
  const fieldTypes = new Map<string, Map<string, string>>();
  const lua = node.component === 'xf.lua';
  const ref = (key: string) =>
    /^[a-zA-Z_][a-zA-Z0-9_]*$/.test(key) ? '.' + key : '[' + JSON.stringify(key) + ']';
  for (const id of node.inputs) {
    const index = nodes.findIndex((n) => n.id === id);
    const source = nodes[index];
    if (!source || source.outputConflict) continue;
    tables.push(...source.tables);
    if (source.component !== 'xf.lua') continue;
    const outputs = report.nodes?.[index]?.properties?.outputs as
      { name?: string; columns?: { name?: string; type?: string }[] }[] | undefined;
    for (const output of outputs ?? []) {
      if (!output.name) continue;
      const names: string[] = [];
      const types = new Map<string, string>();
      fieldTypes.set(output.name, types);
      fieldsByTable.set(output.name, names);
      for (const column of output.columns ?? [])
        if (column.name) {
          if (column.type) types.set(column.name, column.type);
          names.push(column.name);
          fields.push(
            lua
              ? 'inputs' + ref(output.name) + '.records[1]' + ref(column.name)
              : output.name + '.' + column.name,
          );
        }
    }
  }
  const params = (report.parameters ?? []).flatMap((p) => (p.name ? [p.name] : []));
  if (report.uses_period !== false) params.push('period_from', 'period_to');
  const hints = lua
    ? [
        'inputs',
        'params',
        ...tables.map((t) => 'inputs' + ref(t)),
        ...params.map((p) => 'params' + ref(p)),
      ]
    : ['_params', ...tables, ...params.map((p) => '_params.' + p)];
  return { tables, fieldsByTable, fieldTypes, fields, params, hints: [...hints, ...fields] };
}
