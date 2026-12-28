import type { EditorComponent, EditorDictionaries, PreviewArtifact } from '../../../shared/api';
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
  const selected = byId.get(target);
  const source = sourceSample(selected, catalog, connections);
  const keys = new Map<string, string>();
  if (!source) {
    const ancestors = new Set(selected?.inputs);
    for (const id of ancestors) {
      const node = byId.get(id);
      const sample = sourceSample(node, catalog, connections);
      if (sample) keys.set(id, sample.key);
      else for (const input of node?.inputs ?? []) ancestors.add(input);
    }
  }
  function identity(id: string, requested: Requests) {
    const chain = new Set([id]);
    const parts = [];
    let expires = Infinity;
    for (const parent of chain) {
      const node = byId.get(parent);
      const sample = sourceSample(node, catalog, connections);
      if (sample) {
        const run = requested.get(parent);
        parts.push([parent, sample.key, run?.id]);
        if (run) expires = Math.min(expires, run.expires ?? 0);
      } else {
        parts.push(node);
        for (const input of node?.inputs ?? []) chain.add(input);
      }
    }
    return { key: JSON.stringify(parts), expires };
  }
  return {
    source,
    keys,
    target,
    component: selected?.component,
    inputs: selected?.inputs ?? [],
    identity,
  };
}

type Requests = ReadonlyMap<string, { id?: string; expires?: number }>;
type Branch = ReturnType<typeof branchSources>;
type Tables = PreviewArtifact['tables'];
type Fields = Map<string, Tables[number]['columns']>;

export function previewSchemas() {
  const saved = new Map<
    string,
    { key: string; input: string; expires: number; fields: Fields; form?: string }
  >();
  return {
    clear: () => saved.clear(),
    save(
      branch: Branch,
      input: string,
      requested: Requests,
      expires: number,
      tables: Tables,
      form?: string,
    ) {
      for (const id of [branch.target, ...branch.inputs]) {
        const fields: Fields = new Map();
        for (const table of tables)
          if ((table.input_node_id ?? branch.target) === id) fields.set(table.name, table.columns);
        if (!fields.size) continue;
        const origin = branch.identity(id, requested);
        saved.set(id, {
          key: origin.key,
          input,
          expires: Math.min(expires, origin.expires),
          fields,
          form,
        });
      }
    },
    inputs(branch: Branch, input: string | null, requested: Requests, now: number, form?: string) {
      const active = new Map<string, Fields>();
      let expires = Infinity;
      for (const id of branch.inputs) {
        const schema = saved.get(id);
        if (!schema || schema.input !== input || schema.expires <= now) continue;
        if (form !== undefined && schema.form !== form) continue;
        const origin = branch.identity(id, requested);
        if (schema.key !== origin.key || origin.expires <= now) continue;
        active.set(id, schema.fields);
        expires = Math.min(expires, schema.expires, origin.expires);
      }
      return { expires, columns: active };
    },
  };
}
