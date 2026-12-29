import { expect, it } from 'vitest';
import type { ExplorationExecution } from '../../../shared/api';
import { queryTab, restore, explorationId } from './library';
import { selection } from './tabs';

const execution: ExplorationExecution = {
  id: 'old',
  kind: 'postgres',
  connection: 'sales',
  schema: 'public',
  table: 'orders',
  available: false,
  started_at: '2026-12-29T04:00:00Z',
  rows: 3,
  bytes: 15,
  duration_ms: 3,
  status: 'success',
  error_code: '',
  row_limit: 100,
  exploration_id: 'project',
};

it('открывает сохранённый SQL в новой вкладке без запуска и восстанавливает параметры', () => {
  const { tab, run } = restore('new', {
    type: 'query',
    name: 'Продажи',
    kind: 'postgres',
    connection: 'sales',
    sql: 'select @count',
    params: { count: '12' },
  });
  expect(run).toBeUndefined();
  expect(tab).toMatchObject({
    id: 'new',
    title: 'Продажи',
    state: { sqlParams: { count: '12' } },
    steps: [{ query: 'select @count', execution: 'source', sources: ['pg1'] }],
  });
  expect(selection(tab).connection).toBe('sales');
});
it('повторяет чтение и SQL без снимка с привязкой к исходному исследованию', () => {
  expect(restore('new', execution).run).toEqual({
    kind: 'postgres',
    connection: 'sales',
    schema: 'public',
    table: 'orders',
    exploration_id: 'project',
  });
  const local = {
    kind: 'duckdb',
    sql: "select $n, '$token'",
    params: { n: '4' },
    exploration_id: 'project',
  } as const;
  const { tab, run } = restore('new', { ...execution, ...local });
  expect(run).toEqual([local]);
  expect(tab.steps?.[0]?.execution).toBe('duckdb');
  expect(selection(tab).connection).toBe('');
});
it('оставляет ввод чувствительного параметра пользователю и сохраняет контекст запуска', () => {
  const { tab, run } = restore('new', {
    ...execution,
    sql: 'select @x, @api_key',
    params: { x: '3', api_key: 'old' },
  });
  expect(run).toBeUndefined();
  expect(tab.state?.sqlParams).toEqual({ x: '3' });
  expect(explorationId(tab)).toBe('project');
});

it('повторяет выбранную публикацию с типами значений, не сохраняя секреты в источнике', () => {
  const request = {
    kind: 'dataset' as const,
    dataset_id: 'sales',
    table: 'items',
    version: 3,
    dataset_params: { flag: false, count: 10, area: '01' },
    exploration_id: 'project',
  };
  const { tab, run } = restore('new', {
    ...execution,
    ...request,
    dataset_params: { ...request.dataset_params, token: 'private' },
  });
  expect(run).toEqual(request);
  expect(tab.sources?.[0]?.settings).toEqual({
    dataset_id: 'sales',
    version: 3,
    table: 'items',
    values: { flag: 'false', count: '10', area: '01' },
  });
  expect(tab.state?.source).toBe('dataset');
});

it('повторяет исходный запуск и таблицу без зависимости от снимка', () => {
  const request = {
    kind: 'run' as const,
    run_id: 'first',
    artifact_id: 'second',
    table: 'orders',
    exploration_id: 'project',
  };
  const { tab, run } = restore('new', { ...execution, ...request });
  expect(run).toEqual(request);
  expect(tab.sources?.[0]?.settings).toMatchObject({ run_id: 'first', artifact_id: 'second' });
  expect(tab.state?.source).toBe('run');
});

it('восстанавливает выбранную панель и повтор без секретов и потери типов', () => {
  const request = {
    kind: 'dashboard' as const,
    dashboard_id: 'board',
    version: 2,
    panel_id: 'sales',
    filters: { region: ['01', '02'], flag: false, count: 0 },
    repeat: { id: 'region', value: '02' },
    exploration_id: 'project',
  };
  const entry = { ...execution, ...request, filters: { ...request.filters, api_key: 'private' } };
  const { tab, run } = restore('new', entry);
  expect(run).toEqual(request);
  expect(tab.sources?.[0]?.settings).toMatchObject({
    filters: request.filters,
    repeat: request.repeat,
  });
  const secret = restore('new', { ...entry, repeat: { id: 'api_key', value: 'private' } });
  expect(JSON.stringify(secret)).not.toContain('private');
});

it.each<Pick<ExplorationExecution, 'kind' | 'table' | 'params'>>([
  { kind: 'prometheus', table: 'up', params: { start: '1', end: '10', step: '1' } },
  { kind: 'grafana', table: 'history', params: { limit: '100' } },
  { kind: 'zabbix', table: '{"method":"host.get"}', params: {} },
  { kind: 'http', table: 'v1/orders', params: { page: '1' } },
  { kind: 'jira', table: 'project = DEV', params: { fields: 'summary' } },
  { kind: 'metabase', table: 'aa5aa2db-ab57-45e0-bd76-5eb63676a053', params: { team: 'A=B' } },
  {
    kind: 'appmetrica',
    table: 'data',
    params: {
      ids: '12',
      metrics: 'ym:s:users',
      date1: '2026-01-01',
      date2: '2026-01-10',
      dimensions: 'ym:s:date',
    },
  },
])('повторяет $kind без SQL и возвращает параметры в форму', (input) => {
  const request = { ...input, connection: 'external', exploration_id: 'project' };
  const { tab, run } = restore('new', {
    ...execution,
    ...request,
    params: { ...input.params, token: 'private' },
  });
  expect(run).toEqual(request);
  expect(tab.state?.source).toBe(input.kind);
  expect(tab.sources?.[0]?.settings).toEqual({
    connection: 'external',
    table: input.table,
    params: input.params,
  });
});

it.each(['sql', 'pipeline'] as const)(
  'переносит запрос в %s без чувствительных значений',
  (mode) => {
    for (const kind of ['postgres', 'duckdb'] as const) {
      const query = {
        kind,
        connection: 'db',
        sql: kind === 'postgres' ? 'select @p1, @secret_p2' : 'select $p1, $secret_p2',
        params: { p1: '1', secret_p2: 'private' },
      };
      const tab = queryTab('tab2', mode, query, 'original');
      expect(tab.steps?.[0]).toMatchObject({
        mode,
        execution: kind === 'postgres' ? 'source' : 'duckdb',
      });
      expect(explorationId(tab)).toBe('original');
      expect(JSON.stringify(tab)).not.toContain('private');
      expect(query.params.secret_p2).toBe('private');
      if (mode === 'sql') {
        expect(tab.state?.sqlParams).toEqual({ p1: '1' });
        expect(selection(tab).connection).toBe(kind === 'postgres' ? 'db' : '');
        expect(tab.steps?.[0]?.query).toBe(query.sql);
      } else
        expect(tab.steps?.[0]?.query).toEqual({
          sql: query.sql,
          connection: kind === 'postgres' ? 'db' : undefined,
          params: { p1: '1' },
        });
    }
  },
);
