import { orderedFills, windowAggregates, windowOperations } from './components';
import type { Schema } from './schema';
import { removeArrayItem } from './removeArrayItem';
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

import { readGraph, validNodeId } from '../../../widgets/report-graph';
export type { GraphNode } from '../../../widgets/report-graph';

function set(text: string, path: JSONPath, value: unknown) {
  return applyEdits(text, modify(text, path, value, {}));
}

export function graph(text: string, catalog: EditorComponent[]) {
  const { nodes, issues, root, list, items, positions, definitions, byId, options, check } =
    readGraph(text, catalog);

  const outputs = at(root, ['outputs']);
  const tables = outputs?.type === 'array' ? (outputs.children ?? []) : [];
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
    ...tables.map((table) => at(table, ['node'])?.value),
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
    if (next !== undefined) {
      if (!validNodeId.test(next))
        throw new Error('Для ID используйте от 1 до 64 символов a–z, 0–9 или _.');
      if (byId.has(next)) throw new Error(`Узел ${next} уже существует`);
      if (reserved.has(next) || (positions && at(positions, [next])))
        throw new Error('Этот ID уже используется в ссылках или расположении узлов.');
    }
    const edits: Edit[] = [];
    items.forEach((item, i) => {
      const node = nodes[i]!;
      if (node === target && !next) {
        edits.push(removeArrayItem(items, i));
        return;
      }
      if (node !== target && !node.inputs.includes(id)) return;
      let part = raw(item);
      if (node === target) {
        part = set(part, ['id'], next);
        // Не меняем имя таблицы, на которое ссылаются SQL, Lua и экспорт.
        if (definitions.get(node.component)?.outputs.count === 1 && !at(item, ['output'])?.value)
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
    if (outputs && tables.some((table) => at(table, ['node'])?.value === id)) {
      const updated = tables.flatMap((table) => {
        if (at(table, ['node'])?.value !== id) return raw(table);
        return next ? set(raw(table), ['node'], next) : [];
      });
      edits.push({
        offset: outputs.offset,
        length: outputs.length,
        content: '[' + updated.join(',') + ']',
      });
    }
    const result = applyEdits(text, edits);
    return checked(result);
  }

  return {
    nodes,
    optionNodes: options.map((o) => o.id),
    issues,
    constant(id: string, name: string) {
      const node = at(items[nodes.indexOf(find(id))]!, ['properties', 'constants', name]);
      return node && (node.type === 'string' ? String(node.value) : raw(node));
    },
    bind(id: string, name: string, mode?: 'constants' | 'references', value?: string) {
      const base = ['nodes', nodes.indexOf(find(id)), 'properties'];
      let result = text;
      for (const key of ['constants', 'references']) {
        const path = [...base, key];
        const map = at(root, path);
        if (key !== mode) {
          if (map && at(map, [name]))
            result = set(result, map.children?.length === 1 ? path : [...path, name], undefined);
          continue;
        }
        // Сохраняем точные числа через вставку скаляра в исходный JSON.
        const target = [...path, name];
        result = set(result, target, null);
        const slot = at(parseSource(result), target)!;
        result = applyEdits(result, [
          { offset: slot.offset, length: slot.length, content: value! },
        ]);
      }
      return result;
    },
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
      for (const table of tables)
        if (at(table, ['node'])?.value === id)
          links.push('Выходная таблица ' + at(table, ['table'])?.value);
      return links;
    },
    add(component: string, connection?: string) {
      const definition = definitions.get(component);
      if (!definition) throw new Error('Неизвестный компонент.');
      const id = fresh(component.replace(/[^a-z0-9_]/g, '_'));
      const properties: Record<string, unknown> = {};
      const schema = definition.properties_schema as Schema;
      if (component === 'src.http' && connection === undefined) properties.card_uuid = '';
      if (['xf.uuid', 'xf.dt.now', 'xf.surrogatekey'].includes(component))
        properties.column = schema.properties?.column?.default;
      if (component === 'xf.surrogatekey') properties.mode = schema.properties?.mode?.default;
      if (component === 'xf.text.padding') properties.length = schema.properties?.length?.default;
      if (component === 'xf.num.round') properties.decimals = schema.properties?.decimals?.default;
      if (component === 'xf.sample') properties.seed = schema.properties?.seed?.default;
      if (component === 'xf.sessionize') properties.gap = schema.properties?.gap?.default;
      if (component === 'xf.approx.quantile')
        properties.quantile = schema.properties?.quantile?.default;
      if (windowAggregates.has(component)) properties.func = schema.properties?.func?.default;
      if (component === 'xf.lead' || component === 'xf.lag')
        properties.offset = schema.properties?.offset?.default;
      if (component === 'xf.ntile') properties.buckets = schema.properties?.buckets?.default;
      if (
        orderedFills.has(component) ||
        component === 'xf.cumulative' ||
        Object.hasOwn(windowOperations, component)
      )
        properties.order_by = [{ column: '' }];
      if (component === 'xf.fill_constant') properties.value = '';
      if (component === 'xf.rank.filter') properties.order_by = [{ column: '', direction: 'desc' }];
      if (
        [
          'xf.topn',
          'xf.skip',
          'xf.sample',
          'xf.rank.filter',
          'xf.text.repeat',
          'xf.dt.bin',
        ].includes(component)
      ) {
        properties.count = schema.properties?.count?.default;
      }
      const item = { id, component, connection, properties };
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
