import { ownerRights } from './report-rights';
import { expect, type Page } from '@playwright/test';

const string = { type: 'string' };
const pairs = { type: 'object', additionalProperties: string };
const object = (properties: object) => ({
  type: 'object',
  properties,
  additionalProperties: false,
});
const array = (items: object) => ({ type: 'array', items });
const names = { ...array({ ...string, minLength: 1 }), uniqueItems: true };
const fieldList = {
  table: { ...string, minLength: 1 },
  fields: { ...names, minItems: 1 },
};
const setOperation = {
  tables: { ...names, minItems: 2, maxItems: 3 },
  match_by: { enum: ['name', 'position'], default: 'name' },
};
const crossJoin = {
  left_table: fieldList.table,
  right_table: fieldList.table,
};
const join = {
  ...crossJoin,
  keys: {
    ...array({
      ...object({ left: fieldList.table, right: fieldList.table }),
      required: ['left', 'right'],
    }),
    minItems: 1,
  },
};
const columnFunctions = [
  'count_distinct',
  'approx_count_distinct',
  'sum',
  'avg',
  'min',
  'max',
  'first',
  'last',
  'array_agg',
];
const group = {
  table: fieldList.table,
  group_by: names,
  aggregations: {
    ...array({
      ...object({
        func: { enum: ['count', ...columnFunctions] },
        column: fieldList.table,
        output: fieldList.table,
      }),
      required: ['func', 'output'],
      if: { required: ['func'], properties: { func: { enum: columnFunctions } } },
      then: { required: ['column'] },
    }),
    minItems: 1,
  },
};
const subtotal = { ...group, group_by: { ...names, minItems: 1, maxItems: 6 } };
const orderBy = array({
  ...object({
    column: fieldList.table,
    direction: { enum: ['asc', 'desc'], default: 'asc' },
    nulls: { enum: ['first', 'last'], default: 'last' },
  }),
  required: ['column'],
});
const fill = {
  table: fieldList.table,
  column: fieldList.table,
  order_by: { ...orderBy, minItems: 1 },
  group_by: names,
};
const textField = {
  table: fieldList.table,
  column: fieldList.table,
  output_column: fieldList.table,
};
const position = {
  table: fill.table,
  order_by: fill.order_by,
  group_by: names,
  output_column: fieldList.table,
};
const edge = { ...position, column: fieldList.table };
const neighbour = { ...edge, offset: { type: 'integer', minimum: 0, maximum: 100000, default: 1 } };
const cumulative = {
  ...fill,
  func: { enum: ['sum', 'avg', 'count', 'min', 'max'], default: 'sum' },
  output_column: fieldList.table,
};
const take = {
  table: fieldList.table,
  order_by: orderBy,
  count: { type: 'integer', minimum: 0, maximum: 2147483647, default: 100 },
};
const onError = { enum: ['null', 'fail'] };
const targetType = {
  enum: [
    'string',
    'int32',
    'int64',
    'float32',
    'float64',
    'bool',
    'date',
    'timestamp',
    'decimal',
    'json',
  ],
};
const rounding = { enum: ['half_away', 'half_even', 'trunc', 'floor', 'ceil'] };
const result = {
  table: fieldList.table,
  column: fieldList.table,
  target_type: targetType,
  rounding,
  on_error: onError,
};
const operands = [object({ column: fieldList.table }), object({ type: targetType, value: string })];
const expression = { $ref: '#/$defs/expression' };
const expressionDefs = {
  expression: {
    oneOf: [
      ...operands,
      object({
        op: { enum: ['add', 'sub', 'mul', 'div', 'concat'] },
        left: expression,
        right: expression,
      }),
    ],
  },
};
const card = { card_uuid: string, params: pairs };
const query = { query: string, params: pairs };
const intervalUnit = {
  enum: ['day', 'year', 'quarter', 'month', 'week', 'hour', 'minute', 'second'],
  default: 'day',
};
const dateUnit = {
  ...intervalUnit,
  enum: [...intervalUnit.enum, 'dayofweek', 'isodow', 'dayofyear', 'epoch'],
};
const dateTimeField = {
  ...textField,
  format: {
    enum: [
      '%Y-%m-%d',
      '%d.%m.%Y',
      '%d/%m/%Y',
      '%Y-%m-%d %H:%M:%S',
      '%Y-%m-%dT%H:%M:%S%z',
      '%Y-%m-%d %H:%M:%S%z',
    ],
    default: '%Y-%m-%d',
  },
};
const properties: Record<string, object> = {
  'src.appmetrica': card,
  'src.metabase': card,
  'src.jira': card,
  'src.grafana_alerts': { ...query, query: { enum: ['active', 'rules', 'history'] } },
  'src.postgres': query,
  'src.dataset': {
    dataset_id: string,
    table: string,
    version: { type: 'integer' },
    references: pairs,
    constants: { type: 'object', additionalProperties: { type: ['string', 'number', 'boolean'] } },
  },
  'src.prometheus': query,
  'src.zabbix': query,
  'src.http': {
    ...card,
    query: string,
    secret: string,
    options: object({
      headers: pairs,
      auth: { enum: ['', 'basic', 'bearer', 'header'] },
      auth_header: string,
      timeout: string,
      format: { enum: ['', 'json', 'ndjson', 'csv', 'xml', 'xlsx', 'yaml', 'text'] },
      root: string,
      sheet: string,
      delimiter: { ...string, maxLength: 1 },
    }),
  },
  'xf.sql': { sql: string },
  'xf.lua': {
    script: string,
    script_name: string,
    outputs: array(
      object({
        columns: array(object({ name: string, type: { enum: ['string', 'integer'] } })),
        name: string,
      }),
    ),
  },
  'xf.project': fieldList,
  'xf.dropcol': fieldList,
  'xf.reorder': fieldList,
  'xf.map': {
    main_table: fieldList.table,
    lookups: {
      ...array({
        ...object({
          table: fieldList.table,
          join_type: { enum: ['left', 'inner'], default: 'left' },
          keys: join.keys,
        }),
        required: ['table', 'keys'],
      }),
      maxItems: 3,
    },
    fields: {
      ...array({
        ...object({ table: fieldList.table, field: fieldList.table, name: fieldList.table }),
        required: ['table', 'field', 'name'],
      }),
      minItems: 1,
    },
  },
  'xf.join': { ...join, join_type: { enum: ['inner', 'left', 'right', 'full'] } },
  'xf.join.cross': crossJoin,
  'xf.lookup': join,
  'xf.semi': join,
  'xf.anti': join,
  'xf.union': setOperation,
  'xf.unionall': setOperation,
  'xf.intersect': setOperation,
  'xf.except': setOperation,
  'xf.count': { table: fieldList.table },
  'xf.surrogatekey': {
    ...fieldList,
    mode: { enum: ['hash', 'sequence'], default: 'hash' },
    column: { ...fieldList.table, default: 'surrogate_key' },
  },
  'xf.dt.now': { table: fieldList.table, column: { ...fieldList.table, default: 'loaded_at' } },
  'xf.uuid': { table: fieldList.table, column: { ...fieldList.table, default: 'row_id' } },
  'xf.groupby': group,
  'xf.rollup': subtotal,
  'xf.cube': subtotal,
  'xf.aggwin': { ...cumulative, order_by: orderBy },
  'xf.cumulative': cumulative,
  'xf.rownum': position,
  'xf.rank': position,
  'xf.denserank': position,
  'xf.ntile': {
    ...position,
    buckets: { type: 'integer', minimum: 1, maximum: 100000, default: 4 },
  },
  'xf.first': edge,
  'xf.last': edge,
  'xf.lead': neighbour,
  'xf.lag': neighbour,
  'xf.split': { ...textField, separator: string },
  'xf.regex': {
    ...textField,
    pattern: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
    replacement: { ...string, minLength: 0, maxLength: 1024, pattern: '^[^\\x00]*$' },
  },
  'xf.regex.extract': {
    ...textField,
    pattern: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
    group_index: { type: 'integer', minimum: 0, maximum: 9, default: 0 },
    group_names: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
  },
  'xf.regex.match': {
    ...textField,
    pattern: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
  },
  'xf.text.replace': {
    ...textField,
    search: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
    replacement: { ...string, minLength: 0, maxLength: 1024, pattern: '^[^\\x00]*$' },
  },
  'xf.text.match': {
    ...textField,
    mode: { enum: ['contains', 'starts_with', 'ends_with'], default: 'contains' },
    needle: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
  },
  'xf.text.similarity': {
    table: fieldList.table,
    left_column: fieldList.table,
    right_column: fieldList.table,
    algorithm: {
      enum: ['levenshtein', 'damerau_levenshtein', 'jaccard', 'jaro_winkler'],
      default: 'levenshtein',
    },
    output_column: fieldList.table,
  },
  'xf.text.base64': {
    ...textField,
    mode: { type: 'string', enum: ['encode', 'decode'], default: 'encode' },
  },
  'xf.text.padding': {
    ...textField,
    length: { type: 'integer', minimum: 1, maximum: 1024, default: 10 },
    side: { type: 'string', enum: ['left', 'right'], default: 'left' },
    fill: { ...string, minLength: 0, maxLength: 1024, pattern: '^[^\\x00]*$' },
  },
  'xf.url.parse': {
    ...textField,
    kind: { enum: ['scheme', 'host', 'port', 'path', 'query', 'fragment'], default: 'host' },
  },
  'xf.hash': {
    ...textField,
    algorithm: { enum: ['md5', 'sha1', 'sha256', 'hash'], default: 'md5' },
  },
  'xf.format': { ...textField, pattern: string },
  'xf.concat': { ...textField, suffix: string },
  'xf.text.reverse': textField,
  'xf.dt.parse': dateTimeField,
  'xf.dt.format': dateTimeField,
  'xf.num.abs': textField,
  'xf.num.sqrt': textField,
  'xf.num.bucketize': {
    ...textField,
    low: { type: 'number' },
    high: { type: 'number' },
    buckets: { type: 'integer', minimum: 1, maximum: 100 },
    bounds: fieldList.table,
    labels: fieldList.table,
  },
  'xf.num.power': { ...textField, exponent: { type: 'number' } },
  'xf.num.log': { ...textField, base: { type: 'number', exclusiveMinimum: 0, not: { const: 1 } } },
  'xf.num.mod': {
    ...textField,
    divisor: fieldList.table,
    on_precision_loss: { enum: ['stop', 'round'], default: 'stop' },
  },
  'xf.num.round': {
    ...textField,
    decimals: { type: 'integer', minimum: -18, maximum: 18, default: 0 },
  },
  'xf.dt.epoch': { ...textField, mode: { enum: ['to', 'from'], default: 'to' } },
  'xf.dt.extract': { ...textField, unit: dateUnit },
  'xf.dt.bin': {
    ...textField,
    count: { type: 'integer', minimum: 1, maximum: 100000000, default: 5 },
    unit: { enum: ['minute', 'second', 'hour', 'day'], default: 'minute' },
  },
  'xf.dt.tz': { ...textField, timezone: { ...string, minLength: 1 } },
  'xf.dt.trunc': { ...textField, unit: dateUnit },
  'xf.dt.add': {
    ...textField,
    amount: { type: 'integer', minimum: -2147483647, maximum: 2147483647, default: 1 },
    unit: intervalUnit,
  },
  'xf.dt.diff': {
    table: fieldList.table,
    start_column: fieldList.table,
    end_column: fieldList.table,
    unit: dateUnit,
    output_column: { ...fieldList.table, default: 'date_diff' },
  },
  'xf.text.slug': textField,
  'xf.text.strip_html': textField,
  'xf.text.tocolumns': {
    table: fieldList.table,
    column: fieldList.table,
    delimiter: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
    output_columns: { ...string, minLength: 1, maxLength: 1024, pattern: '^[^\\x00]*$' },
    drop_source: { type: 'boolean', default: false },
  },
  'xf.text.repeat': { ...textField, count: { ...take.count, maximum: 1048576, default: 2 } },
  'xf.trim': textField,
  'xf.case': { ...textField, mode: { enum: ['upper', 'lower', 'title'], default: 'upper' } },
  'xf.length': { ...textField, unit: { enum: ['characters', 'bytes'], default: 'characters' } },
  'xf.substring': {
    ...textField,
    start: { type: 'integer', minimum: 1, maximum: 2147483647, default: 1 },
    length: { type: 'integer', minimum: -2147483647, maximum: 2147483647 },
  },
  'xf.sessionize': {
    table: fieldList.table,
    time_column: fieldList.table,
    group_by: names,
    gap: { type: 'number', exclusiveMinimum: 0, default: 30 },
    gap_unit: { enum: ['seconds', 'minutes', 'hours'], default: 'minutes' },
    session_column: { ...fieldList.table, default: 'session_id' },
    emit_seq: { type: 'boolean', default: true },
    seq_column: { ...fieldList.table, default: 'session_seq' },
  },
  'xf.approx.quantile': {
    table: fieldList.table,
    column: fieldList.table,
    group_by: names,
    output_column: fieldList.table,
    quantile: { type: 'number', minimum: 0, maximum: 1, default: 0.5 },
  },
  'xf.sort': { table: fieldList.table, order_by: { ...orderBy, minItems: 1 } },
  'xf.topn': take,
  'xf.fill_forward': fill,
  'xf.fill_backward': fill,
  'xf.fill_constant': { table: fieldList.table, column: fieldList.table, value: string },
  'xf.rank.filter': {
    table: take.table,
    group_by: names,
    order_by: { ...orderBy, minItems: 1 },
    count: { ...take.count, minimum: 1, default: 10 },
  },
  'xf.skip': take,
  'xf.sample': { table: take.table, count: take.count, seed: { ...take.count, default: 0 } },
  'xf.distinct': { table: fieldList.table, columns: names, order_by: names },
  'xf.filter': {
    table: fieldList.table,
    mode: { enum: ['pass', 'reject'], default: 'pass' },
    match: { enum: ['all', 'any'], default: 'all' },
    conditions: {
      ...array({
        ...object({
          column: fieldList.table,
          op: {
            enum: [
              'eq',
              'neq',
              'lt',
              'le',
              'gt',
              'ge',
              'between',
              'in',
              'not_in',
              'is_null',
              'is_not_null',
              'like',
              'not_like',
              'starts_with',
              'ends_with',
              'contains',
            ],
          },
          values: array(string),
        }),
        required: ['column', 'op'],
      }),
      minItems: 1,
    },
  },
  'xf.compare': {
    table: fieldList.table,
    left: fieldList.table,
    op: { enum: ['eq', 'neq', 'lt', 'le', 'gt', 'ge'], default: 'eq' },
    right: fieldList.table,
    column: fieldList.table,
  },
  'xf.addcol': { ...result, expression },
  'xf.coalesce': {
    ...result,
    values: { ...array({ oneOf: operands }), minItems: 1, maxItems: 32 },
  },
  'xf.cast': {
    table: fieldList.table,
    on_error: onError,
    casts: {
      ...array({
        ...object({
          column: fieldList.table,
          target_type: targetType,
          format: fieldList.table,
          rounding,
          on_error: onError,
        }),
        required: ['column', 'target_type'],
      }),
      minItems: 1,
    },
  },
  'xf.rename': {
    table: fieldList.table,
    mapping: {
      ...array({
        ...object({ from: fieldList.table, to: fieldList.table }),
        required: ['from', 'to'],
      }),
      minItems: 1,
    },
  },
  'qa.assert': { sql: string, on_fail: { enum: ['fail', 'warn'], default: 'fail' } },
  'snk.report': {
    title: string,
    file_name: string,
    formats: array({ enum: ['csv', 'html', 'pdf', 'png', 'text', 'xlsx'] }),
    layout: {},
  },
};

const number = { type: 'number' };
const boolean = { type: 'boolean' };
const format = {
  format: {
    enum: ['number', 'integer', 'percent', 'money', 'date', 'datetime', 'duration', 'text'],
  },
  currency: { enum: ['RUB', 'USD', 'EUR'] },
  date_style: { enum: ['short', 'long', 'month', 'time', 'datetime'] },
  scale: { ...number, enum: [1, 0.001, 0.000001, 100] },
  decimals: { ...number, minimum: 0, maximum: 254 },
  null_text: string,
  prefix: string,
  suffix: string,
};
const width = { type: 'integer', minimum: 1, maximum: 12 };
const height = { type: 'integer', minimum: 24, maximum: 480 };
const block = (type: string, properties: object) => ({
  then: object({ type: { const: type }, id: string, w: width, height_px: height, ...properties }),
});
const layoutDefinitions = {
  column: object({
    ...format,
    field: string,
    title: string,
    width: number,
    align: { enum: ['left', 'center', 'right'] },
    bar: object({ color: string }),
  }),
  onClick: {
    oneOf: ['filter', 'open_report', 'url'].map((action) => ({
      then: object({
        action: { const: action },
        url: string,
        param: string,
        field: string,
        report: string,
        params: pairs,
      }),
    })),
  },
  block: {
    oneOf: [
      {
        then: {
          properties: {
            kind: {
              enum: [
                'area',
                'bar',
                'bubble',
                'combo',
                'doughnut',
                'funnel',
                'gauge',
                'heatmap',
                'line',
                'pie',
                'radar',
                'sankey',
                'scatter',
                'treemap',
              ],
            },
          },
          oneOf: [
            object({
              type: { const: 'chart' },
              id: string,
              w: width,
              height_px: { ...height, minimum: 160 },
              table: string,
              kind: string,
              title: string,
              height: { enum: ['s', 'm', 'l'] },
              legend: { enum: ['none', 'top', 'bottom', 'right'] },
              x: string,
              y: string,
              label: string,
              size: string,
              source: string,
              target: string,
              parent: string,
              split_by: string,
              value: string,
              stacked: boolean,
              horizontal: boolean,
              min: number,
              max: number,
              thresholds: array(object({ to: number, color: string })),
              series: array(
                object({ field: string, title: string, color: string, as: string, axis: string }),
              ),
              formats: { type: 'object', additionalProperties: object(format) },
              on_click: { $ref: '#/$defs/onClick' },
            }),
          ],
        },
      },
      block('text', { text: string }),
      block('heading', { text: string }),
      block('divider', {}),
      block('metric', {
        ...format,
        table: string,
        field: string,
        label: string,
        compare: string,
        good: { enum: ['up', 'down'] },
        spark: object({ table: string, x: string, y: string }),
      }),
      block('table', {
        table: string,
        title: string,
        columns: array({ $ref: '#/$defs/column' }),
        sort: array(object({ field: string, desc: boolean })),
        group_by: string,
        limit: number,
        totals: {
          type: 'object',
          additionalProperties: { enum: ['sum', 'avg', 'min', 'max', 'count'] },
        },
        conditional: array({
          oneOf: [
            object({
              scale: object({ field: string, stops: array(string), min: number, max: number }),
            }),
            object({
              when: string,
              target: string,
              columns: array(string),
              style: string,
              bg: string,
              fg: string,
              bold: boolean,
              italic: boolean,
            }),
          ],
        }),
        on_click: { $ref: '#/$defs/onClick' },
      }),
    ],
  },
};
export const catalog = Object.entries(properties).map(([name, fields]) => {
  const isSet = 'match_by' in fields;
  const isJoin = 'left_table' in fields;
  const isFieldList = 'table' in fields;
  const source = name.startsWith('src.');
  const kind = source
    ? 'source'
    : name.startsWith('xf.')
      ? 'transform'
      : name === 'qa.assert'
        ? 'check'
        : 'sink';
  const type = name.split('.')[1]!.replace('grafana_alerts', 'grafana');
  const singleton = ['appmetrica', 'jira', 'metabase'].includes(type);
  return {
    name,
    title: name,
    kind,
    properties_schema:
      name === 'snk.report'
        ? { ...object(fields), $defs: layoutDefinitions }
        : {
            ...object(fields),
            ...(name === 'xf.map' && { required: ['main_table', 'fields'] }),
            ...(name === 'xf.addcol' && { $defs: expressionDefs }),
            ...((isFieldList || isJoin || isSet) && {
              required: Object.keys(fields).filter(
                (key) =>
                  (key === 'group_by' && fields === subtotal) ||
                  (key === 'order_by' &&
                    (name === 'xf.sort' ||
                      name === 'xf.rank.filter' ||
                      ('order_by' in fields && fields.order_by === fill.order_by))) ||
                  ![
                    'op',
                    'on_error',
                    'rounding',
                    'mode',
                    'match',
                    'match_by',
                    'columns',
                    'order_by',
                    'group_by',
                    'seed',
                    ...([
                      'xf.split',
                      'xf.text.match',
                      'xf.text.replace',
                      'xf.regex',
                      'xf.regex.match',
                      'xf.regex.extract',
                      'xf.text.similarity',
                      'xf.text.base64',
                      'xf.text.padding',
                      'xf.url.parse',
                      'xf.hash',
                      'xf.format',
                      'xf.concat',
                      'xf.text.reverse',
                      'xf.dt.parse',
                      'xf.dt.format',
                      'xf.num.round',
                      'xf.num.mod',
                      'xf.num.abs',
                      'xf.num.sqrt',
                      'xf.num.bucketize',
                      'xf.num.log',
                      'xf.num.power',
                      'xf.dt.epoch',
                      'xf.dt.extract',
                      'xf.dt.diff',
                      'xf.dt.trunc',
                      'xf.dt.bin',
                      'xf.dt.tz',
                      'xf.dt.add',
                      'xf.text.slug',
                      'xf.text.strip_html',
                      'xf.text.repeat',
                      'xf.trim',
                      'xf.case',
                      'xf.length',
                      'xf.substring',
                    ].includes(name)
                      ? [
                          'format',
                          'kind',
                          'algorithm',
                          'count',
                          'decimals',
                          'on_precision_loss',
                          'amount',
                          'group_index',
                          'group_names',
                          'replacement',
                          'separator',
                          'suffix',
                          ...(name === 'xf.format' ? ['pattern'] : []),
                          'unit',
                          'start',
                          ...(name === 'xf.text.padding' ? ['side', 'fill'] : ['length']),
                          'output_column',
                        ]
                      : []),
                    'drop_source',
                    'gap_unit',
                    'session_column',
                    'emit_seq',
                    'seq_column',
                  ].includes(key),
              ),
            }),
          },
    inputs:
      isJoin || isSet
        ? { min: 2, max: isSet ? 3 : 2, ordered: false }
        : {
            min: source ? 0 : 1,
            max: source ? 0 : name === 'xf.map' ? 4 : isFieldList ? 1 : -1,
            ordered: false,
          },
    outputs: {
      count: source || (kind === 'transform' && name !== 'xf.lua') ? 1 : name === 'xf.lua' ? -1 : 0,
    },
    connection: {
      kinds: source && type !== 'dataset' ? [type] : [],
      required: source && type !== 'dataset' && !singleton && type !== 'http',
      default: singleton ? 'default' : undefined,
      inline_property: type === 'http' ? 'card_uuid' : undefined,
    },
  };
});
const bound = { type: ['string', 'number'] };
const references = { ...array({ ...string, minLength: 1, maxLength: 128 }), uniqueItems: true };
const flag = { type: 'boolean', default: false };
export const schema = {
  $schema: 'https://json-schema.org/draft/2020-12/schema',
  ...object({
    schema_version: { type: 'integer', const: 2 },
    name: { ...string, pattern: '^[A-Za-z0-9_.-]{1,64}$' },
    title: { ...string, minLength: 1 },
    active: flag,
    evaluation: { ...string, minLength: 1 },
    dedup: flag,
    uses_period: { type: 'boolean', default: true },
    default_period: { ...string, enum: ['today', 'yesterday', 'week', 'month'], default: 'today' },
    history: object({
      days: { type: 'integer', minimum: 1, maximum: 3650, default: 90 },
      max_versions: { type: 'integer', minimum: 1, maximum: 10000, default: 200 },
    }),
    live: object({
      enabled: flag,
      cache_ttl_minutes: { type: 'integer', minimum: 1, maximum: 1440, default: 10 },
    }),
    recipients: references,
    crons: references,
    parameters: array({
      ...object({
        name: { ...string, pattern: '^[a-z][a-z0-9_]{0,63}$' },
        title: string,
        description: string,
        type: { ...string, enum: ['string', 'integer', 'number', 'boolean', 'date', 'datetime'] },
        required: { type: 'boolean' },
        default: { type: ['string', 'number', 'boolean'] },
        enum: array({ type: ['string', 'integer'] }),
        options_from: {
          ...object({
            node: string,
            table: { ...string, minLength: 1 },
            field: { ...string, minLength: 1 },
          }),
          required: ['node', 'field'],
        },
        minimum: bound,
        maximum: bound,
        pattern: string,
      }),
      required: ['name', 'type'],
    }),
    'x-ui': {},
    nodes: array({
      oneOf: catalog.map((c) =>
        object({
          component: { const: c.name },
          id: string,
          connection: string,
          inputs: array(string),
          output: string,
          properties: c.properties_schema,
        }),
      ),
    }),
  }),
};

const full = ['html', 'pdf', 'png', 'xlsx'];
export async function contracts(page: Page) {
  await page.route(/\/api\/v1\/(recipients|crons)\?/, (r) =>
    r.fulfill({ json: { items: [], total: 0 } }),
  );
  if (process.env.PRISM_E2E_EDITOR_CONTRACTS) {
    const response = await page.request.get('/api/v1/components');
    expect(response.ok()).toBe(true);
    const live: typeof catalog = await response.json();
    const paths = (components: typeof catalog) =>
      components.flatMap((c) => fieldPaths(c.properties_schema, c.name)).sort();
    expect(paths(live)).toEqual(paths(catalog));
  } else {
    await page.route('**/api/v1/components', (r) => r.fulfill({ json: catalog }));
    await page.route('**/api/v1/schema/report', (r) => r.fulfill({ json: schema }));
  }
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        http_secrets: { api: ['other'] },
        connections: [
          { name: 'db', kind: 'postgres' },
          { name: 'monitor', kind: 'zabbix' },
          { name: 'api', kind: 'http' },
        ],
        export_formats: [...full, 'csv', 'text'],
        block_formats: {
          table: [...full, 'csv'],
          chart: full,
          divider: full,
          text: [...full, 'text'],
          heading: [...full, 'text'],
          metric: [...full, 'text'],
        },
        palette: [
          { name: 'green', hex: '#136732' },
          { name: 'red', hex: '#B42318' },
          { name: 'paper', hex: '#FFFFFF' },
          { name: 'blue', hex: '#1D4ED8' },
          { name: 'amber', hex: '#88600A' },
          { name: 'green_light', hex: '#E6F4EA' },
          { name: 'slate_light', hex: '#F1F3F5' },
          { name: 'red_light', hex: '#FDECEA' },
          { name: 'slate', hex: '#4B5563' },
        ],
        style_presets: {
          good: { fg: 'green', bg: 'green_light' },
          bad: { fg: 'red', bg: 'red_light' },
          muted: { fg: 'slate', bg: 'slate_light' },
        },
        scripts: ['daily'],
        script_actions: { daily: { view: true, use: true, edit: false, manage: false } },
        secrets: ['orders', 'other'],
      },
    }),
  );
}

function fieldPaths(schema: { properties?: object; items?: object }, path: string): string[] {
  if (schema.items) return fieldPaths(schema.items, path + '[]');
  if (!schema.properties) return [path];
  return Object.entries(schema.properties).flatMap(([name, value]) =>
    fieldPaths(value, path + '.' + name),
  );
}

export async function openEditor(
  page: Page,
  nodes: unknown[],
  archived = false,
  extra: object = {},
  role = 'editor',
) {
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id: 'editor',
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role,
        source: 'local',
        permissions: [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        personal_delivery: { email: null, telegram: null },
        csrf_token: 'csrf',
        report_timezone: 'Europe/Moscow',
      },
    }),
  );

  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        id: '42',
        version: 1,
        revision: 1,
        archived,
        active: 'active' in extra && extra.active,
        ...ownerRights,
        dsl: { schema_version: 2, name: 'Sales', title: 'Продажи', nodes, ...extra },
      },
    }),
  );
  await page.goto('/reports/42/edit');
}
