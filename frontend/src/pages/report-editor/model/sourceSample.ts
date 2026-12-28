import type { EditorComponent, EditorDictionaries } from '../../../shared/api';
import type { ReportValues } from './components';

function readQuery(component: string, value: unknown) {
  if (typeof value !== 'string' || !value.trim()) return false;
  switch (component) {
    case 'src.jira':
    case 'src.prometheus':
      return true;
    case 'src.grafana_alerts':
      return ['active', 'rules', 'history'].includes(value);
    case 'src.zabbix':
      try {
        const query = JSON.parse(value);
        return (
          typeof query?.method === 'string' &&
          /^[a-z]+\.get$/.test(query.method) &&
          typeof (query.params ?? {}) === 'object' &&
          Object.keys(query).every((k) => k === 'method' || k === 'params')
        );
      } catch {
        return false;
      }
    default:
      return false;
  }
}

export function sourceSample(
  node: NonNullable<ReportValues['nodes']>[number] | undefined,
  catalog: EditorComponent[],
  connections: EditorDictionaries['connections'],
) {
  const component = catalog.find((c) => c.name === node?.component);
  if (!node || component?.kind !== 'source') return;
  const { kinds, default: fallback } = component.connection;
  const name = node.connection ?? fallback;
  const resource = connections.find((c) => c.name === name && kinds.includes(c.kind));
  const query = node.component === 'src.jira' ? node.properties?.card_uuid : node.properties?.query;
  return {
    auto: !!resource && readQuery(node.component, query),
    key: JSON.stringify([
      node.component,
      name,
      resource?.id,
      node.output || node.id,
      node.properties,
    ]),
  };
}

export function branchSources(
  nodes: ReportValues['nodes'],
  target: string,
  catalog: EditorComponent[],
  connections: EditorDictionaries['connections'],
) {
  const byId = new Map(nodes?.map((node) => [node.id, node]));
  const source = sourceSample(byId.get(target), catalog, connections);
  const keys = new Map<string, string>();
  if (!source) {
    const ancestors = new Set(byId.get(target)?.inputs);
    for (const id of ancestors) {
      const node = byId.get(id);
      const sample = sourceSample(node, catalog, connections);
      if (sample) keys.set(id, sample.key);
      else for (const input of node?.inputs ?? []) ancestors.add(input);
    }
  }
  return { source, keys };
}
