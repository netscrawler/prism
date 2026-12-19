import {
  applyEdits,
  findNodeAtLocation as at,
  modify,
  type Edit,
  type JSONPath,
  type Node,
} from 'jsonc-parser';
import { parseSource } from '../../../entities/report-draft';
import type { EditorComponent } from '../../../shared/api';

export type GraphNode = {
  id: string;
  component: string;
  title: string;
  kind: string;
  inputs: string[];
  tables: string[];
  x: number;
  y: number;
  collapsed: boolean;
};

const validId = /^[a-z0-9_]{1,64}$/;

function field(node: Node | undefined, key: string, type: Node['type']) {
  const value = node && at(node, [key]);
  if (value && value.type !== type) throw new Error(`Исправьте поле «${key}» в JSON.`);
  return value;
}

function string(node: Node, key: string): string {
  return field(node, key, 'string')?.value ?? '';
}

function set(text: string, path: JSONPath, value: unknown) {
  return applyEdits(text, modify(text, path, value, {}));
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

export function graph(text: string, catalog: EditorComponent[]) {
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
  const nodes = items.map((item, index) => {
    if (item.type !== 'object') throw new Error('Исправьте массив nodes в JSON.');
    const id = string(item, 'id');
    if (!id || byId.has(id))
      throw new Error(`Узел №${index + 1}. Укажите уникальный ID в JSON. ${id}`);
    if (!validId.test(id)) issues.push(`Недопустимый ID «${id}».`);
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
    if (def.outputs.count === -1 && props) {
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

  function find(id: string) {
    const node = byId.get(id);
    if (!node) throw new Error(`Узел «${id}» не найден.`);
    return node;
  }
  function raw(node: Node) {
    return text.slice(node.offset, node.offset + node.length);
  }
  function replace(node: Node, content: string) {
    return applyEdits(text, [{ offset: node.offset, length: node.length, content }]);
  }
  // Не подключаем случайно потребителя с отсутствующим входом.
  const reserved = new Set([
    ...byId.keys(),
    ...nodes.flatMap((node) => node.inputs),
    ...options.map((o) => o.id),
  ]);
  function fresh(base: string) {
    let id = base.slice(0, 64);
    for (let i = 2; reserved.has(id) || (positions && at(positions, [id])); i++) {
      const suffix = '_' + i;
      id = base.slice(0, 64 - suffix.length) + suffix;
    }
    return id;
  }
  function checked(next: string) {
    const updated = at(parseSource(next), ['x-ui']);
    if (
      updated &&
      new TextEncoder().encode(next.slice(updated.offset, updated.offset + updated.length)).length >
        262144
    )
      throw new Error('Размер x-ui превышает 256 КиБ.');
    return next;
  }
  function changeId(id: string, next?: string) {
    const target = find(id);
    if (next === id) return text;
    if (
      next !== undefined &&
      (!validId.test(next) || reserved.has(next) || (positions && at(positions, [next])))
    )
      throw new Error('Нужен уникальный ID из 1–64 символов a–z, 0–9 или _.');
    const edits: Edit[] = [];
    items.forEach((item, i) => {
      const node = nodes[i]!;
      if (node === target && !next) {
        // jsonc-parser 3.3.1 оставляет лишнюю скобку при удалении последнего элемента.
        const prev = items[i - 1];
        const offset = prev ? prev.offset + prev.length : item.offset;
        const end = !prev && items[1] ? items[1].offset : item.offset + item.length;
        edits.push({ offset, length: end - offset, content: '' });
        return;
      }
      if (node !== target && !node.inputs.includes(id)) return;
      let part = raw(item);
      if (node === target) {
        part = set(part, ['id'], next);
        // Не меняем имя таблицы, на которое ссылаются SQL, Lua и экспорт.
        if (definitions.get(node.component)?.outputs.count === 1 && !string(item, 'output'))
          part = set(part, ['output'], id);
      }
      if (node.inputs.includes(id)) {
        const inputs = next
          ? node.inputs.map((input) => (input === id ? next : input))
          : node.inputs.filter((input) => input !== id);
        part = set(part, ['inputs'], inputs);
      }
      edits.push({ offset: item.offset, length: item.length, content: part });
    });
    for (const option of options) {
      if (option.id !== id) continue;
      const path = ['parameters', option.index, 'options_from'];
      edits.push(...modify(text, next ? [...path, 'node'] : path, next, {}));
    }
    const position = positions && at(positions, [id]);
    if (position) {
      if (!next) edits.push(...modify(text, ['x-ui', 'graph', id], undefined, {}));
      else {
        const key = position.parent!.children![0]!;
        edits.push({ offset: key.offset, length: key.length, content: JSON.stringify(next) });
      }
    }
    const result = applyEdits(text, edits);
    return checked(result);
  }

  return {
    nodes,
    issues,
    configure(id: string, changes: Record<string, unknown>) {
      const index = nodes.indexOf(find(id));
      let result = text;
      for (const [field, value] of Object.entries(changes)) {
        const path = ['nodes', index];
        if (field !== 'connection' && field !== 'output') path.push('properties');
        path.push(field);
        if (value === undefined && !at(root, path)) continue;
        result = set(result, path, value);
      }
      return result;
    },
    affected(id: string) {
      const links = find(id).inputs.map((input) => `${input} → ${id}`);
      for (const node of nodes) if (node.inputs.includes(id)) links.push(`${id} → ${node.id}`);
      for (const option of options)
        if (option.id === id) links.push(`Параметр ${option.name} (options_from)`);
      return links;
    },
    add(component: string) {
      if (!definitions.has(component)) throw new Error('Неизвестный компонент.');
      const id = fresh(component.replace(/[^a-z0-9_]/g, '_'));
      const item = { id, component, properties: {} };
      return list ? set(text, ['nodes', -1], item) : set(text, ['nodes'], [item]);
    },
    duplicate(id: string) {
      const index = nodes.indexOf(find(id));
      const base = id.replace(/[^a-z0-9_]/g, '_').slice(0, 59);
      const copy = set(raw(items[index]!), ['id'], fresh(base + '_copy'));
      return replace(list!, raw(list!).slice(0, -1) + ',' + copy + ']');
    },
    remove: (id: string) => changeId(id),
    rename: (id: string, next: string) => changeId(id, next),
    reorder(id: string, delta: number) {
      const from = nodes.indexOf(find(id));
      const to = from + delta;
      if (!nodes[to] || !delta) return text;
      const parts = items.map(raw);
      parts.splice(to, 0, parts.splice(from, 1)[0]!);
      return applyEdits(
        text,
        items.map((item, i) => ({ offset: item.offset, length: item.length, content: parts[i]! })),
      );
    },
    inputs(id: string, inputs: string[]) {
      const node = find(id);
      // Перестановка и удаление позволяют чинить ошибочный граф по одной связи.
      const remaining = [...node.inputs];
      const added = inputs.some((input) => {
        const i = remaining.indexOf(input);
        if (i < 0) return true;
        remaining.splice(i, 1);
        return false;
      });
      if (added) {
        const error = check(node, inputs, true)[0];
        if (error) throw new Error(error);
      }
      return set(text, ['nodes', nodes.indexOf(node), 'inputs'], inputs);
    },
    place(id: string, x: number, y: number, collapsed: boolean) {
      find(id);
      if (!Number.isFinite(x) || !Number.isFinite(y)) throw new Error('Неверные координаты узла.');
      const path = ['x-ui', 'graph', id];
      let result = text;
      for (const [key, value] of Object.entries({ x, y, collapsed }))
        result = set(result, [...path, key], value);
      return checked(result);
    },
  };
}
