import { expect, type Page } from '@playwright/test';

const string = { type: 'string' };
const pairs = { type: 'object', additionalProperties: string };
const object = (properties: object) => ({
  type: 'object',
  properties,
  additionalProperties: false,
});
const array = (items: object) => ({ type: 'array', items });
const card = { card_uuid: string, params: pairs };
const query = { query: string, params: pairs };
const properties: Record<string, object> = {
  'src.appmetrica': card,
  'src.metabase': card,
  'src.jira': card,
  'src.grafana_alerts': { ...query, query: { enum: ['active', 'rules', 'history'] } },
  'src.postgres': query,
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
      format: { enum: ['', 'csv', 'json'] },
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
        name: string,
        columns: array(object({ name: string, type: { enum: ['string', 'integer'] } })),
      }),
    ),
  },
  'qa.assert': { sql: string, on_fail: { enum: ['fail', 'warn'], default: 'fail' } },
  'snk.report': {
    title: string,
    file_name: string,
    formats: array({ enum: ['csv', 'html', 'pdf', 'png', 'text', 'xlsx'] }),
    layout: {},
  },
};

export const catalog = Object.entries(properties).map(([name, fields]) => {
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
    properties_schema: object(fields),
    inputs: { min: source ? 0 : 1, max: source ? 0 : -1, ordered: false },
    outputs: { count: source || name === 'xf.sql' ? 1 : name === 'xf.lua' ? -1 : 0 },
    connection: {
      kinds: source ? [type] : [],
      required: source && !singleton && type !== 'http',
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
        connections: [
          { name: 'db', kind: 'postgres' },
          { name: 'monitor', kind: 'zabbix' },
          { name: 'api', kind: 'http' },
        ],
        scripts: ['daily'],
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

export async function openEditor(page: Page, nodes: unknown[], archived = false) {
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id: 'editor',
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role: 'editor',
        source: 'local',
        permissions: [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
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
        dsl: { schema_version: 2, name: 'Sales', title: 'Продажи', nodes },
      },
    }),
  );
  await page.goto('/reports/42/edit');
}
