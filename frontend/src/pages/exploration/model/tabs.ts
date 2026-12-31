import type { ExplorationDsl } from '../../../shared/api';

export const applications = [
  'jira',
  'metabase',
  'appmetrica',
  'prometheus',
  'grafana',
  'zabbix',
  'http',
] as const;
export type ApplicationKind = (typeof applications)[number];

export function isApplication(kind: unknown): kind is ApplicationKind {
  return applications.some((value) => value === kind);
}

type Tab = ExplorationDsl['tabs'][number];

export function nextId(items: { id: string }[], prefix: string) {
  let index = 1;
  while (items.some((item) => item.id === prefix + index)) index++;
  return prefix + index;
}

function source(tab: Tab) {
  return tab.sources?.find((item) => item.kind === 'postgres');
}

export function selection(tab: Tab) {
  const settings = source(tab)?.settings;
  const text = (value: unknown, fallback = '') => (typeof value === 'string' ? value : fallback);
  return {
    connection: text(settings?.connection),
    schema: text(settings?.schema, 'public'),
    table: text(settings?.table),
  };
}

export function changeSource(tab: Tab, fields: Partial<ReturnType<typeof selection>>): Tab {
  const current = source(tab);
  const sources = tab.sources ?? [];
  const id = current?.id ?? nextId(sources, 'pg');
  const settings = { ...current?.settings, ...selection(tab), ...fields };
  return {
    ...tab,
    sources: current
      ? sources.map((item) => (item === current ? { ...item, settings } : item))
      : [...sources, { id, kind: 'postgres', settings }],
    steps: tab.steps?.map((step) =>
      step.mode === 'sql' && step.id === tab.state?.sqlStep && step.execution === 'source'
        ? { ...step, sources: [id] }
        : step,
    ),
  };
}

export function changeTable(
  tab: Tab,
  kind: 'dataset' | 'run' | 'dashboard' | 'file' | ApplicationKind,
  settings: Record<string, unknown>,
): Tab {
  const sources = tab.sources ?? [];
  const current = sources.find((s) => s.kind === kind);
  return {
    ...tab,
    state: { ...tab.state, source: kind },
    sources: current
      ? sources.map((s) => (s === current ? { ...s, settings } : s))
      : [...sources, { id: nextId(sources, kind), kind, settings }],
  };
}

// Вид результата, размеры и оформление не влияют на выполненный запрос.
export function executionKey(tab: Tab, index: number) {
  const { state, steps } = tab;
  const scope = [tab.id, state?.explorationId];
  if (state?.pipeline)
    return JSON.stringify([
      ...scope,
      steps?.filter((step) => step.mode === 'pipeline').slice(0, index + 1),
    ]);
  if (state?.builder)
    return JSON.stringify([...scope, steps?.find((step) => step.id === state.builderStep)]);
  const sql = steps?.find((step) => step.id === state?.sqlStep);
  return JSON.stringify([
    ...scope,
    sql?.id,
    sql?.execution,
    sql?.query,
    selection(tab).connection,
    state?.sqlParams,
  ]);
}
