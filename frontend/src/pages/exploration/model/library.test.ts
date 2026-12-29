import { expect, it } from 'vitest';
import type { ExplorationExecution } from '../../../shared/api';
import { restore, explorationId } from './library';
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
