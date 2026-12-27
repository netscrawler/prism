import { findNodeAtLocation as at, type Node } from 'jsonc-parser';
import { luaOutputConflict, parseSource } from '../../../entities/report-draft';
import type { EditorComponent } from '../../../shared/api';

export type GraphNode = {
  id: string;
  component: string;
  title: string;
  kind: string;
  inputs: string[];
  tables: string[];
  outputConflict?: string;
  x: number;
  y: number;
  collapsed: boolean;
};

export const validNodeId = /^[a-z0-9_]{1,64}$/;

function field(node: Node | undefined, key: string, type: Node['type']) {
  const value = node && at(node, [key]);
  if (value && value.type !== type) throw new Error(`Исправьте поле «${key}» в JSON.`);
  return value;
}

function string(node: Node, key: string): string {
  return field(node, key, 'string')?.value ?? '';
}

function arrange(nodes: GraphNode[], positions?: Node) {
  const levels = new Map<string, number>();
  const pending = new Set(nodes);
  while (pending.size) {
    const before = pending.size;
    for (const node of pending) {
      let level = 0;
      for (const input of node.inputs) {
        const depth = levels.get(input);
        if (depth === undefined) {
          level = -1;
          break;
        }
        level = Math.max(level, depth + 1);
      }
      if (level < 0) continue;
      levels.set(node.id, level);
      pending.delete(node);
    }
    if (before === pending.size) break;
  }
  const rows = new Map<number, number>();
  for (const node of nodes) {
    const level = levels.get(node.id) ?? 0;
    const row = rows.get(level) ?? 0;
    rows.set(level, row + 1);
    const pos = positions && field(positions, node.id, 'object');
    node.x = field(pos, 'x', 'number')?.value ?? level * 240;
    node.y = field(pos, 'y', 'number')?.value ?? row * 176;
    node.collapsed = field(pos, 'collapsed', 'boolean')?.value ?? false;
    if (!Number.isFinite(node.x) || !Number.isFinite(node.y))
      throw new Error('Исправьте координаты узла в JSON.');
  }
  return pending;
}

export function readGraph(text: string, catalog: EditorComponent[]) {
  const root = parseSource(text);
  if (root.type !== 'object' || at(root, ['schema_version'])?.value !== 2)
    throw new Error('Схема поддерживает только DSL версии 2.');
  const list = field(root, 'nodes', 'array');
  const items = list?.children ?? [];
  const ui = field(root, 'x-ui', 'object');
  const positions = field(ui, 'graph', 'object');
  const definitions = new Map(catalog.map((c) => [c.name, c]));
  const issues: string[] = [];
  const byId = new Map<string, GraphNode>();
  const nodes = items.map<GraphNode>((item, index) => {
    if (item.type !== 'object') throw new Error('Исправьте массив nodes в JSON.');
    const id = string(item, 'id');
    if (!id || byId.has(id))
      throw new Error(`Узел №${index + 1}. Укажите уникальный ID в JSON. ${id}`);
    if (!validNodeId.test(id)) issues.push(`Недопустимый ID «${id}».`);
    const component = string(item, 'component');
    const def = definitions.get(component);
    if (!def) throw new Error(`Узел «${id}». Неизвестный компонент «${component}». Откройте JSON.`);

    const inputs = (field(item, 'inputs', 'array')?.children ?? []).map((child): string => {
      if (child.type !== 'string') throw new Error(`${id}. Исправьте ID в inputs в JSON.`);
      return child.value;
    });
    const props = field(item, 'properties', 'object');
    const title = props && at(props, ['title']);
    let tables: string[] = [];
    if (def.outputs.count === 1) tables = [string(item, 'output') || id];
    const outputConflict = luaOutputConflict(item, index)?.message;
    if (outputConflict) issues.push(`${id}. ${outputConflict}`);
    else if (def.outputs.count === -1 && props) {
      for (const output of field(props, 'outputs', 'array')?.children ?? []) {
        const name = string(output, 'name');
        if (name) tables.push(name);
        else issues.push(`${id}. Не указано имя таблицы.`);
      }
    }
    const node = {
      id,
      component,
      title: title?.type === 'string' && title.value ? String(title.value) : id,
      kind: def.kind,
      inputs,
      tables,
      outputConflict,
      x: 0,
      y: 0,
      collapsed: false,
    };
    byId.set(id, node);
    return node;
  });
  const unresolved = arrange(nodes, positions);
  const options = (field(root, 'parameters', 'array')?.children ?? []).flatMap((param, index) => {
    const source = field(param, 'options_from', 'object');
    if (!source) return [];
    const id = string(source, 'node');
    const name = string(param, 'name') || String(index + 1);
    if (!byId.get(id)?.tables.length)
      issues.push(`Параметр ${name}. Проверьте узел «${id}» в options_from.`);
    return [{ id, index, name }];
  });

  function check(node: GraphNode, inputs: string[], adding = false) {
    const errors: string[] = [];
    const rules = definitions.get(node.component)!.inputs;
    if (node.kind === 'source' && inputs.length) errors.push('Источник не принимает входы.');
    if (rules.max >= 0 && inputs.length > rules.max)
      errors.push(`Допустимо входов не более ${rules.max}.`);
    if (!adding && inputs.length < rules.min) errors.push(`Нужно входов не менее ${rules.min}.`);
    if (new Set(inputs).size !== inputs.length) errors.push('Повтор входа.');
    const owners = new Map<string, string>();
    for (const id of inputs) {
      const source = byId.get(id);
      if (!source) errors.push(`Узел «${id}» не найден.`);
      else if (id === node.id) errors.push('Нельзя соединить узел с самим собой.');
      else if (source.kind === 'sink') errors.push(`Выход «${id}» нельзя использовать как вход.`);
      else if (source.outputConflict) errors.push(`${id}. ${source.outputConflict}`);
      else
        for (const table of source.tables) {
          const owner = owners.get(table);
          if (owner) errors.push(`Конфликт таблицы «${table}» у узлов «${owner}» и «${id}».`);
          owners.set(table, id);
        }
    }
    if (!adding && !unresolved.has(node)) return errors;
    const ancestors = new Set(inputs);
    for (const ancestor of ancestors) {
      if (ancestor === node.id) {
        errors.push('Обнаружен цикл.');
        break;
      }
      for (const parent of byId.get(ancestor)?.inputs ?? []) ancestors.add(parent);
    }
    return errors;
  }
  for (const node of nodes)
    for (const issue of check(node, node.inputs)) issues.push(`${node.id}. ${issue}`);
  if (!nodes.some((n) => n.component === 'snk.report'))
    issues.push('Для сохранения нужен выход snk.report.');

  return { nodes, issues, root, list, items, positions, definitions, byId, options, check };
}
