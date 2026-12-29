import type {
  ExplorationDsl,
  ExplorationExecution,
  ExplorationSqlEntry,
} from '../../../shared/api';
import { changeSource } from './tabs';
import { splitSQL } from './sql';

type Tab = ExplorationDsl['tabs'][number];

export const sensitive =
  /password|passwd|secret|token|api_?key|authorization|credential|private_?key/i;

export function explorationId(tab: Tab) {
  const id = tab.state?.explorationId;
  return typeof id === 'string' ? id : undefined;
}

export function restore(id: string, entry: ExplorationSqlEntry | ExplorationExecution) {
  const history = 'started_at' in entry;
  const exploration_id = history ? entry.exploration_id : undefined;
  const tab: Tab = {
    id,
    title: history ? undefined : entry.name,
    state: { explorationId: exploration_id },
  };
  if (history && !entry.sql) {
    const { connection, schema, table } = entry;
    const source = { connection, schema, table };
    return {
      tab: changeSource(tab, source),
      run: { kind: 'postgres' as const, ...source, exploration_id },
    };
  }
  const { kind, sql } = entry;
  if (!kind || !sql) throw new Error('В записи нет SQL-запроса.');
  const postgres = kind === 'postgres';
  const connection = postgres ? entry.connection : undefined;
  const params = Object.fromEntries(
    Object.entries(entry.params ?? {}).filter(([key]) => !sensitive.test(key)),
  );
  tab.state = { ...tab.state, sql: true, sqlStep: 'sql1', sqlParams: params };
  tab.steps = [{ id: 'sql1', mode: 'sql', execution: postgres ? 'source' : 'duckdb', query: sql }];
  const missing =
    history &&
    splitSQL(sql, kind).some((statement) => statement.names.some((name) => sensitive.test(name)));
  return {
    tab: connection ? changeSource(tab, { connection }) : tab,
    run: history && !missing ? [{ kind, sql, connection, params, exploration_id }] : undefined,
  };
}
