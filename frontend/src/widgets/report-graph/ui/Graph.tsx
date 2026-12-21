import {
  applyNodeChanges,
  Background,
  Controls,
  Handle,
  MarkerType,
  Position,
  ReactFlow,
  useReactFlow,
  type Node,
  type NodeProps,
  type XYPosition,
} from '@xyflow/react';
import '@xyflow/react/dist/base.css';
import { Braces, Database, LayoutDashboard, ShieldCheck } from 'lucide-react';
import { useEffect, useState } from 'react';
import type { GraphNode } from '../model/graph';
import styles from './Graph.module.css';

type Props = {
  nodes: GraphNode[];
  selected: string;
  readOnly: boolean;
  onSelect: (id: string) => void;
  onConnect?: (source: string, target: string) => void;
  onMove?: (id: string, x: number, y: number) => void;
  focus?: { id: string };
};

type Step = Node<{ node: GraphNode; relation: string }, 'step'>;

const kinds = new Map([
  ['source', { name: 'Источник', Icon: Database }],
  ['transform', { name: 'Обработка', Icon: Braces }],
  ['check', { name: 'Проверка', Icon: ShieldCheck }],
  ['sink', { name: 'Выход', Icon: LayoutDashboard }],
]);

function StepNode({ data: { node, relation }, selected, isConnectable }: NodeProps<Step>) {
  const { id, kind, component, title, inputs, tables, collapsed } = node;
  const { name, Icon } = kinds.get(kind) ?? { name: 'Узел', Icon: Braces };
  const incoming = inputs.join(', ');
  const outgoing = tables.join(', ');
  return (
    <div className={styles.step} data-kind={kind} data-related={!!relation}>
      <button
        type="button"
        className={styles.label}
        aria-pressed={selected}
        aria-label={`Узел ${id}, ${component}`}
        title={`${title} (${id}) · ${component}`}
      >
        <small>
          {name}
          {relation && ` · ${relation}`}
        </small>
        <strong>
          <Icon size={15} />
          <span>{id}</span>
        </strong>
        {!collapsed && <span>{component}</span>}
      </button>
      <div className={collapsed ? undefined : styles.ports}>
        {(kind !== 'source' || inputs.length > 0) && (
          <Handle
            className={styles.port}
            type="target"
            position={Position.Left}
            isConnectable={isConnectable}
            title={`Вход узла ${id}`}
          />
        )}
        {!collapsed && (
          <>
            <span title={`ID входных узлов: ${incoming}`}>{incoming}</span>
            <span title={`Выходные таблицы: ${outgoing}`}>{outgoing}</span>
          </>
        )}
        {kind !== 'sink' && (
          <Handle
            className={styles.port}
            type="source"
            position={Position.Right}
            isConnectable={isConnectable}
            title={`Выход узла ${id}`}
          />
        )}
      </div>
    </div>
  );
}

const nodeTypes = { step: StepNode };
const fit = { maxZoom: 1, padding: 0.08 };

function Locate({ focus }: Pick<Props, 'focus'>) {
  const { fitView } = useReactFlow();
  useEffect(() => {
    if (focus) void fitView({ ...fit, nodes: [focus] });
  }, [focus, fitView]);
  return null;
}

export function Graph({ nodes, selected, readOnly, onSelect, onMove, onConnect, focus }: Props) {
  const [drag, setDrag] = useState<{ id: string; position: XYPosition }>();
  const [sizes, setSizes] = useState(new Map<string, Step['measured']>());
  const inputs = new Set(nodes.find((node) => node.id === selected)?.inputs);
  const steps: Step[] = nodes.map((node) => ({
    id: node.id,
    type: 'step',
    data: {
      node,
      relation: inputs.has(node.id) ? 'вход' : node.inputs.includes(selected) ? 'зависит' : '',
    },
    selected: node.id === selected,
    measured: sizes.get(node.id),
    position: drag?.id === node.id ? drag.position : { x: node.x, y: node.y },
  }));
  const edges = nodes.flatMap(({ id: target, inputs }) =>
    inputs.map((source, index) => {
      const color =
        target === selected ? 'var(--sky)' : source === selected ? 'var(--orange)' : 'var(--third)';
      return {
        id: `${target}:${index}`,
        source,
        target,
        style: { stroke: color, strokeWidth: 1.6 },
        markerEnd: { type: MarkerType.ArrowClosed, color },
      };
    }),
  );
  return (
    <ReactFlow
      className={styles.canvas}
      aria-label="Граф отчёта"
      proOptions={{ hideAttribution: true }}
      nodeTypes={nodeTypes}
      nodes={steps}
      edges={edges}
      fitView
      fitViewOptions={fit}
      minZoom={0.05}
      nodesDraggable={!readOnly && !!onMove}
      nodesConnectable={!readOnly && !!onConnect}
      elementsSelectable={false}
      nodesFocusable={false}
      edgesFocusable={false}
      deleteKeyCode={null}
      panActivationKeyCode={null}
      selectionKeyCode={null}
      onNodesChange={(changes) => {
        if (changes.some((change) => change.type === 'dimensions')) {
          const measured = applyNodeChanges(changes, steps);
          setSizes(new Map(measured.map((node) => [node.id, node.measured])));
        }
      }}
      onNodeClick={(_, node) => onSelect(node.id)}
      onNodeDrag={(_, { id, position }) => setDrag({ id, position })}
      onNodeDragStop={(_, { id, position }) => {
        setDrag(undefined);
        if (!readOnly) onMove?.(id, Math.round(position.x), Math.round(position.y));
      }}
      onConnect={({ source, target }) => {
        if (!readOnly) onConnect?.(source, target);
      }}
      ariaLabelConfig={{
        'controls.ariaLabel': 'Масштаб схемы',
        'controls.zoomIn.ariaLabel': 'Увеличить',
        'controls.zoomOut.ariaLabel': 'Уменьшить',
        'controls.fitView.ariaLabel': 'Вписать граф',
      }}
    >
      <Locate focus={focus} />
      <Background gap={16} size={2} color="var(--griddot)" />
      <Controls showInteractive={false} orientation="horizontal" fitViewOptions={fit} />
    </ReactFlow>
  );
}
