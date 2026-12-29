import type { ExplorationDsl } from '../../../shared/api';
import { explorationId, sensitive } from './library';
import { splitSQL } from './sql';

export type Tab = ExplorationDsl['tabs'][number];
type Step = NonNullable<Tab['steps']>[number];
export type Node = Step & {
  query: {
    needsSource?: boolean;
    sql: string;
    connection?: string;
    params: Record<string, string>;
  };
};

export function readPipeline(tab: Tab) {
  const steps = tab.steps?.filter((s) => s.mode === 'pipeline') ?? [];
  function valid(step: Step, index: number): step is Node {
    const q = step.query;
    if (
      !q ||
      typeof q !== 'object' ||
      !('sql' in q) ||
      typeof q.sql !== 'string' ||
      ('connection' in q && q.connection !== undefined && typeof q.connection !== 'string') ||
      ('needsSource' in q && typeof q.needsSource !== 'boolean') ||
      !('params' in q) ||
      !q.params ||
      typeof q.params !== 'object' ||
      Array.isArray(q.params) ||
      Object.entries(q.params).some(
        ([key, value]) => sensitive.test(key) || typeof value !== 'string',
      )
    )
      return false;
    return index === 0
      ? !step.inputs?.length
      : step.execution === 'duckdb' &&
          step.inputs?.length === 1 &&
          step.inputs[0] === steps[index - 1]?.id;
  }
  return steps.every(valid) ? steps : undefined;
}

export function replacePipeline(tab: Tab, nodes: Node[]): Tab {
  const items = tab.steps ?? [];
  const first = items.findIndex((step) => step.mode === 'pipeline');
  const steps = items.filter((step) => step.mode !== 'pipeline');
  steps.splice(first < 0 ? steps.length : first, 0, ...nodes);
  return { ...tab, steps };
}

export function statements(step: Node) {
  return splitSQL(step.query.sql, step.execution === 'source' ? 'postgres' : 'duckdb');
}

export function parameterValue(step: Node, name: string, secrets: Record<string, string>) {
  if (sensitive.test(name)) return secrets[step.id + ':' + name] ?? '';
  return Object.hasOwn(step.query.params, name) ? step.query.params[name]! : '';
}

export function pipelineBatch(tab: Tab, steps: Node[], secrets: Record<string, string>) {
  return steps.map((step, i) => {
    const sql = statements(step);
    const postgres = step.execution === 'source';
    const connection = postgres ? step.query.connection?.trim() : undefined;
    const label = 'Шаг ' + (i + 1) + '. ';
    if (step.query.needsSource)
      throw new Error(label + 'Укажите в SQL новый источник вместо input.');
    if (postgres && !connection) throw new Error(label + 'Укажите подключение.');
    if (sql.length !== 1) throw new Error(label + 'Введите один SQL-запрос.');
    const params = Object.fromEntries(
      sql[0]!.names.map((name) => {
        const value = parameterValue(step, name, secrets);
        if (sensitive.test(name) && !value)
          throw new Error(label + 'Введите значение параметра ' + name + '.');
        return [name, value];
      }),
    );
    return {
      kind: postgres ? ('postgres' as const) : ('duckdb' as const),
      connection,
      params,
      sql: sql[0]!.sql,
      exploration_id: explorationId(tab),
      ...(i ? { previous: true as const } : {}),
    };
  });
}
