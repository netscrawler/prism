import type {
  ExecuteExplorationData,
  ExplorationDsl,
  ExplorationExecution,
  ExplorationSqlEntry,
} from '../../../shared/api';
import { changeSource, changeTable, isApplication, type ApplicationKind } from './tabs';
import { splitSQL } from './sql';

type Tab = ExplorationDsl['tabs'][number];

export const sensitive =
  /password|passwd|secret|token|api_?key|authorization|credential|private_?key/i;

export type PanelRequest = Extract<ExecuteExplorationData['body'], { kind: 'dashboard' }>;

export function panelSettings({
  dashboard_id,
  version,
  panel_id,
  filters,
  repeat,
}: Omit<PanelRequest, 'kind'>) {
  return {
    dashboard_id,
    version,
    panel_id,
    filters: Object.fromEntries(Object.entries(filters).filter(([id]) => !sensitive.test(id))),
    repeat: repeat && !sensitive.test(repeat.id) ? repeat : undefined,
  };
}

export function explorationId(tab: Tab) {
  const id = tab.state?.explorationId;
  return typeof id === 'string' ? id : undefined;
}

export function applicationRequest(
  kind: ApplicationKind,
  connection: string,
  table: string,
  params: Record<string, string>,
) {
  if (kind === 'grafana') {
    if (table !== 'active' && table !== 'rules' && table !== 'history')
      throw new Error('В записи нет режима чтения Grafana.');
    return { kind, connection, table, params } as const;
  }
  if (kind !== 'appmetrica') return { kind, connection, table, params };
  const { ids, metrics, date1, date2 } = params;
  if (table !== 'data' || !ids || !metrics || !date1 || !date2)
    throw new Error('В записи нет параметров отчёта AppMetrica.');
  return { kind, connection, table, params: { ...params, ids, metrics, date1, date2 } } as const;
}

export function queryTab(
  id: string,
  mode: 'sql' | 'pipeline',
  query: {
    kind: 'postgres' | 'duckdb';
    connection?: string;
    sql: string;
    params: Record<string, string>;
  },
  explorationId?: string,
): Tab {
  const { kind, sql } = query;
  const connection = kind === 'postgres' ? query.connection : undefined;
  const execution = kind === 'postgres' ? 'source' : 'duckdb';
  const params = Object.fromEntries(
    Object.entries(query.params).filter(([key]) => !sensitive.test(key)),
  );
  if (mode === 'pipeline')
    return {
      id,
      state: { explorationId, pipeline: true },
      steps: [{ id: 'pipeline1', mode, execution, query: { sql, connection, params } }],
    };
  const tab: Tab = {
    id,
    state: { explorationId, sql: true, sqlStep: 'sql1', sqlParams: params },
    steps: [{ id: 'sql1', mode, execution, query: sql }],
  };
  return connection ? changeSource(tab, { connection }) : tab;
}

export function restore(id: string, entry: ExplorationSqlEntry | ExplorationExecution) {
  const history = 'started_at' in entry;
  const exploration_id = history ? entry.exploration_id : undefined;
  const tab: Tab = {
    id,
    title: history ? undefined : entry.name,
    state: { explorationId: exploration_id },
  };
  if (entry.kind === 'file') {
    return { tab: changeTable(tab, 'file', { format: entry.table }), run: undefined };
  }
  if (entry.kind === 'dashboard') {
    const { dashboard_id, version, panel_id, filters, repeat } = entry;
    if (!dashboard_id || !version || !panel_id) throw new Error('В записи нет панели дашборда.');
    const source = panelSettings({
      dashboard_id,
      version,
      panel_id,
      filters: filters ?? {},
      repeat,
    });
    return {
      tab: changeTable(tab, entry.kind, source),
      run: { kind: entry.kind, ...source, exploration_id },
    };
  }
  if (entry.kind === 'dataset') {
    const { dataset_id, version, table } = entry;
    if (!dataset_id || !version) throw new Error('В записи нет публикации набора.');
    const params = Object.entries(entry.dataset_params ?? {}).filter(
      ([name]) => !sensitive.test(name),
    );
    const values = Object.fromEntries(
      params.map(([name, value]) => [
        name,
        typeof value === 'string' ? value : JSON.stringify(value),
      ]),
    );
    return {
      tab: changeTable(tab, entry.kind, { dataset_id, version, table, values }),
      run: {
        kind: entry.kind,
        dataset_id,
        version,
        table,
        dataset_params: Object.fromEntries(params),
        exploration_id,
      },
    };
  }
  if (entry.kind === 'run') {
    const { run_id, artifact_id, table } = entry;
    if (!run_id || !artifact_id) throw new Error('В записи нет таблицы запуска.');
    const source = { run_id, artifact_id, table };
    return {
      tab: changeTable(tab, entry.kind, source),
      run: { kind: entry.kind, ...source, exploration_id },
    };
  }
  const params = Object.fromEntries(
    Object.entries(entry.params ?? {}).filter(([key]) => !sensitive.test(key)),
  );
  if (history && isApplication(entry.kind)) {
    const source = { connection: entry.connection, table: entry.table, params };
    return {
      tab: changeTable(tab, entry.kind, source),
      run: {
        ...applicationRequest(entry.kind, entry.connection, entry.table, params),
        exploration_id,
      },
    };
  }
  if (history && !entry.sql) {
    const { connection, schema, table } = entry;
    const source = { connection, schema, table };
    return {
      tab: changeSource(tab, source),
      run: { kind: 'postgres' as const, ...source, exploration_id },
    };
  }
  const { kind, sql } = entry;
  if ((kind !== 'postgres' && kind !== 'duckdb') || !sql)
    throw new Error('В записи нет SQL-запроса.');
  const postgres = kind === 'postgres';
  const connection = postgres ? entry.connection : undefined;
  const editor = queryTab(id, 'sql', { kind, sql, connection, params }, exploration_id);
  const missing =
    history &&
    splitSQL(sql, kind).some((statement) => statement.names.some((name) => sensitive.test(name)));
  return {
    tab: { ...editor, title: tab.title },
    run: history && !missing ? [{ kind, sql, connection, params, exploration_id }] : undefined,
  };
}
