import { orderActions, removeAction } from './listActions';
import { useLocation } from 'react-router';
import { useMediaQuery } from '@mantine/hooks';
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  Boxes,
  PanelLeft,
  PanelRight,
  Plus,
  Trash2,
} from 'lucide-react';
import { useEffect, useMemo, useState, useRef } from 'react';
import { CreateConnection } from './CreateConnection';
import { connectionLabels } from './Connection';
import { dirty, reportHeaders, useDraft } from '../../../entities/report-draft';
import { useSession, useSessionState } from '../../../entities/session';
import { type EditorDictionaries, type EditorComponent } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { useGraphContracts } from '../model/useGraphContracts';
import { branchSources } from '../model/sourceSample';
import { graph } from '../model/graph';
import { context, incompatible, type ReportValues } from '../model/components';
import type { Schema } from '../model/schema';
import { DatasetSource } from './DatasetSource';
import { NodeForm } from './NodeForm';
import { Graph as Canvas } from '../../../widgets/report-graph';
import Layout from './layout/Layout';
import { Preview, queryPreview } from './Preview';
import { useNodePreview, type usePreview } from '../model/usePreview';
import { useRevealField, type GraphTarget } from './reveal';
import { DatasetSelection } from './DatasetSelection';
import { DatasetOutputs } from './DatasetOutputs';
import { ParameterEditor } from './ParameterEditor';
import editor from './Editor.module.css';
import styles from './Graph.module.css';

type Props = {
  preview?: ReturnType<typeof usePreview>;
  parameters?: boolean;
  edit: number;
  showLayout: boolean;
  text: string;
  readOnly: boolean;
  saving: boolean;
  onConnectionOpen: (open: boolean) => void;
  onCommit: (text: string, group?: string) => void;
  target?: GraphTarget;
  onMissing: () => void;
  onDismiss: () => void;
};
const categories = {
  source: 'Подключения',
  transform: 'Обработка',
  check: 'Проверки',
  sink: 'Выходы',
};

function addChoices(catalog: EditorComponent[], connections: EditorDictionaries['connections']) {
  const labels = connectionLabels(connections);
  const sources = catalog.filter((c) => c.kind === 'source');
  return [
    ...connections.flatMap((item) => {
      const source = sources.find((c) => c.connection.kinds.includes(item.kind));
      if (!source) return [];
      return [
        {
          kind: 'instance',
          name: source.name,
          connection: item.name,
          title: labels.get(item)!,
        },
      ];
    }),
    ...catalog.map(({ kind, name, title }) => ({ kind, name, title, connection: undefined })),
  ];
}

const addCategories = { instance: 'Пользовательские', ...categories, source: 'Системные' };

export default function Graph(props: Props) {
  const narrow = useMediaQuery('(max-width: 1279px)');
  const { version, clearFailure } = useSessionState();
  const dataset = !props.preview;
  const { data, error, refetch } = useGraphContracts(
    version,
    !narrow || !!props.parameters,
    dataset,
  );
  if (narrow && dataset && !props.parameters)
    return <p>Для работы со схемой и выходными таблицами нужен экран шириной от 1280 пикселей.</p>;
  if (narrow && !dataset)
    return (
      <p>
        Для работы {props.showLayout ? 'с макетом' : 'со схемой'} нужен экран шириной от 1280
        пикселей. Вернитесь на вкладку «Свойства» или «JSON». Черновик сохранён в этой вкладке
        браузера.
      </p>
    );
  if (error)
    return (
      <div role="alert">
        {error.message}{' '}
        <button
          onClick={() => {
            for (const path of ['components', 'schema/report', 'dictionaries'])
              clearFailure('/api/v1/' + path);
            void refetch();
          }}
        >
          Повторить
        </button>
      </div>
    );
  if (!data) return <p role="status">Загружаем каталог компонентов…</p>;
  return <Workspace {...props} {...data} />;
}

function Workspace({
  preview,
  parameters,
  edit,
  showLayout,
  text,
  catalog,
  readOnly: locked,
  saving,
  onConnectionOpen,
  onCommit,
  schema,
  dictionaries,
  target,
  onMissing,
  onDismiss,
}: Props & { catalog: EditorComponent[]; schema: Schema; dictionaries: EditorDictionaries }) {
  const dataset = !preview;
  const { report_timezone } = useSession();
  const { draft, selectedNode, selectNode, layoutSelection } = useDraft();
  const [local, setLocal] = useState('');
  const selection = dataset ? local : selectedNode;
  const select = dataset ? setLocal : selectNode;
  const [selecting, setSelecting] = useState(false);
  const [creating, setCreating] = useState(false);
  const headers = useMemo(
    () => (dataset ? undefined : reportHeaders(draft?.base.id, draft?.connectionDraft)),
    [dataset, draft?.base.id, draft?.connectionDraft],
  );
  const model = useMemo(() => {
    try {
      const model = graph(text, catalog);
      const report: ReportValues = JSON.parse(text);
      return {
        ...model,
        report,
        warning: incompatible(dataset ? { nodes: report.nodes } : report, schema, catalog),
      };
    } catch (error) {
      return error instanceof Error ? error : new Error('Проверьте структуру узлов в JSON.');
    }
  }, [text, catalog, schema, dataset]);
  const choices = useMemo(
    () =>
      addChoices(
        dataset ? catalog.filter((c) => c.kind !== 'sink') : catalog,
        dictionaries.connections,
      ),
    [catalog, dictionaries.connections, dataset],
  );
  const focusId = useRef(false);
  const [right, setRight] = useState(true);
  const [lastTarget, setLastTarget] = useState(target);
  if (lastTarget !== target) {
    setLastTarget(target);
    if (target) {
      setRight(true);
    }
  }
  const [focus, setFocus] = useState<{ id: string }>();
  const [filter, setFilter] = useState('');
  const [adding, setAdding] = useState(false);
  const addLabel = adding ? 'К узлам' : 'Добавить';
  const [left, setLeft] = useState(true);
  const [failure, setFailure] = useState<{ text: string; message: string }>();
  const [confirm, setConfirm] = useState<{
    text: string;
    id: string;
    next?: { id: string; text: string };
  }>();
  const properties = useRef<HTMLFieldSetElement>(null);
  const empty = useRef<HTMLDivElement>(null);
  const nodeTarget = target && 'id' in target ? target : undefined;
  const revealField = useRevealField(target);
  const handled = useRef<GraphTarget>(undefined);
  useEffect(() => {
    if (!target || target === handled.current) return;
    handled.current = target;
    if (model instanceof Error || model.warning) return onMissing();
    if (nodeTarget && !model.nodes.some((n) => n.id === nodeTarget.id)) return onMissing();
    const root = nodeTarget ? properties.current : empty.current;
    if (!showLayout && !revealField(root, target.field, target.message)) onMissing();
  }, [model, target, nodeTarget, showLayout, onMissing, revealField]);
  const nodes = model instanceof Error ? [] : model.nodes;
  const params = new URLSearchParams(useLocation().search);
  const linked = !dataset && params.get('view') === 'graph' && params.get('node_id') === selection;
  const node = nodes.find((n) => n.id === selection) ?? (linked ? undefined : nodes[0]);
  const id = node?.id ?? '';
  const readOnly = locked || model instanceof Error || !!model.warning;
  const outputs = nodes.filter((n) => n.component === 'snk.report');
  const active =
    outputs.find((n) => n.id === selection) ??
    outputs.find((n) => n.id === layoutSelection.output) ??
    outputs[0];
  const targetId = showLayout ? (active?.id ?? '') : id;
  const nodePreview = useNodePreview(
    preview,
    targetId,
    text,
    edit,
    readOnly || dataset,
    branchSources(
      dataset || model instanceof Error ? undefined : model.report.nodes,
      targetId,
      catalog,
      dictionaries.connections,
    ),
    showLayout,
  );
  if (model instanceof Error)
    return (
      <p role="alert" className={styles.error}>
        {model.message} Проверьте JSON.
      </p>
    );
  if (parameters)
    return (
      <div className={editor.form}>
        <fieldset className={editor.settings}>
          <section>
            <h3>Параметры</h3>
            <ParameterEditor zone={report_timezone} text={text} nodes={nodes} onCommit={onCommit} />
          </section>
        </fieldset>
      </div>
    );
  const { issues, warning } = model;
  const query = filter.trim().toLowerCase().replaceAll('postgresql', 'postgres');
  const matches = (...values: (string | undefined)[]) =>
    values.join(' ').toLowerCase().includes(query);
  function choose(id: string) {
    onDismiss();
    select(id);
    setFocus({ id });
    setRight(true);
    setFailure(undefined);
  }
  function commit(change: () => string, newId?: string, group?: string) {
    if (readOnly) return;
    try {
      const next = change();
      setFailure(undefined);
      if (newId !== undefined) {
        const target = newId || graph(next, catalog).nodes.at(-1)?.id;
        if (target) {
          focusId.current = true;
          choose(target);
        }
        setFilter('');
        setAdding(false);
      }
      onCommit(next, group);
    } catch (error) {
      setFailure({
        text,
        message: error instanceof Error ? error.message : 'Не удалось изменить схему.',
      });
    }
  }
  const connect = (source: string, target: string) => {
    const receiver = nodes.find((n) => n.id === target);
    if (receiver) commit(() => model.inputs(target, [...receiver.inputs, source]));
  };
  const inputs = node?.inputs ?? [];
  const sources = inputs.map((input) => nodes.find((n) => n.id === input));
  const pending = confirm?.text === text && confirm.id === id && !readOnly ? confirm : undefined;
  if (showLayout && nodePreview) {
    if (warning) return <p role="alert">{warning} Проверьте документ на вкладке «JSON».</p>;
    if (!active) return <p>Добавьте выход snk.report на вкладке «Схема».</p>;
    const { tables, fieldsByTable, fieldTypes } = context(
      model.report,
      nodes,
      active,
      nodePreview.columns,
    );
    const schema = catalog.find((c) => c.name === active.component)?.properties_schema as Schema;
    const hints = [
      ...tables.flatMap((name) => {
        const table = 'tables[' + JSON.stringify(name) + ']';
        return [
          table,
          ...(fieldsByTable.get(name) ?? []).map(
            (field) => table + '[0][' + JSON.stringify(field) + ']',
          ),
        ];
      }),
      'params',
      'period_from',
      'period_to',
      'report.title',
      'run.time',
      ...(model.report.parameters ?? []).flatMap((p) =>
        p.name ? ['params[' + JSON.stringify(p.name) + ']'] : [],
      ),
    ];
    return (
      <>
        <label className={styles.output}>
          Выход отчёта
          <select value={active.id} onChange={(event) => choose(event.target.value)}>
            {outputs.map((n) => (
              <option key={n.id} value={n.id}>
                {n.title === n.id ? n.id : n.title + ' · ' + n.id}
              </option>
            ))}
          </select>
        </label>
        <Layout
          key={active.id}
          preview={nodePreview}
          target={nodeTarget}
          onMissing={onMissing}
          onDismiss={onDismiss}
          output={active.id}
          index={nodes.indexOf(active)}
          text={text}
          hints={hints}
          tables={tables}
          fieldsByTable={fieldsByTable}
          report={model.report}
          fieldTypes={fieldTypes}
          dictionaries={dictionaries}
          defs={schema.$defs ?? {}}
          readOnly={readOnly}
          onCommit={onCommit}
        />
      </>
    );
  }
  const nodesLabel = dataset ? 'Узлы набора' : 'Узлы отчёта';
  const unsaved = !draft?.base.id || dirty(draft);
  const canvas = (
    <section className={styles.graph} aria-label={dataset ? 'Схема набора данных' : 'Схема отчёта'}>
      {creating && !readOnly && (
        <CreateConnection
          onOpen={onConnectionOpen}
          dictionaries={dictionaries}
          onClose={() => setCreating(false)}
          onAdd={(kind, name) => {
            setCreating(false);
            const source = catalog.find(
              (c) => c.kind === 'source' && c.connection.kinds.includes(kind),
            );
            if (source) commit(() => model.add(source.name, name), '');
          }}
        />
      )}
      {linked && !node && (
        <p role="alert" className={styles.error}>
          Узла «{selection}» в текущей схеме нет.
        </p>
      )}
      {warning && (
        <p role="alert" className={styles.error}>
          {warning} Схема доступна только для чтения.
          {!dataset && ' Исходный документ доступен на вкладке «JSON».'}
        </p>
      )}
      <div className={styles.row}>
        {left && (
          <aside className={styles.tree}>
            <header>
              <Boxes size={15} /> {nodesLabel}{' '}
              <button
                aria-label={addLabel}
                title={addLabel}
                aria-expanded={adding}
                disabled={readOnly}
                onClick={() => setAdding(!adding)}
              >
                <Plus size={14} />
                <span>{addLabel}</span>
              </button>
            </header>
            <input
              type="search"
              aria-label="Найти узел или компонент"
              placeholder={adding ? 'Подключение или компонент' : 'Поиск по имени и типу'}
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
            />
            {adding && !dataset && (
              <button type="button" disabled={readOnly || saving} onClick={() => setCreating(true)}>
                <Plus size={14} aria-hidden />
                Создать подключение
              </button>
            )}
            {!dataset && !adding && !readOnly && (
              <button
                type="button"
                title={unsaved ? 'Сначала сохраните отчёт' : undefined}
                disabled={unsaved || saving}
                onClick={() => setSelecting(true)}
              >
                Выделить узлы
              </button>
            )}
            <div className={styles.groups}>
              {Object.entries(adding ? addCategories : categories).map(([kind, label]) => {
                const items = adding
                  ? choices.filter((c) => c.kind === kind && matches(c.title, c.name))
                  : nodes.filter(
                      (n) =>
                        n.kind === kind &&
                        matches(
                          n.title,
                          n.component,
                          n.id,
                          catalog.find((c) => c.name === n.component)?.title,
                        ),
                    );
                if (!items.length && !(adding && kind === 'instance' && !query)) return null;
                return (
                  <details key={kind} open>
                    <summary>
                      {label}
                      <span>{items.length}</span>
                    </summary>
                    {!items.length && <p>Нет доступных подключений</p>}
                    {items.map((item) =>
                      'name' in item ? (
                        <button
                          key={item.name + ':' + (item.connection ?? '')}
                          aria-label={'Добавить ' + (item.connection ? item.title : item.name)}
                          disabled={readOnly}
                          onClick={() => commit(() => model.add(item.name, item.connection), '')}
                        >
                          {item.title}
                          {!item.connection && <code>{item.name}</code>}
                        </button>
                      ) : (
                        <button
                          key={item.id}
                          aria-label={'Выбрать ' + item.id}
                          aria-pressed={item.id === id}
                          onClick={() => choose(item.id)}
                        >
                          {item.id}
                          <code>{item.component}</code>
                        </button>
                      ),
                    )}
                  </details>
                );
              })}
              {adding &&
                !query &&
                catalog.some(
                  (c) => c.name === 'src.http' && c.connection.inline_property === 'card_uuid',
                ) && (
                  <button
                    disabled={readOnly}
                    onClick={() => commit(() => model.add('src.http'), '')}
                  >
                    Указать прямой URL
                  </button>
                )}
            </div>
          </aside>
        )}
        <div className={styles.center}>
          <button
            className={styles.left}
            aria-label={nodesLabel}
            aria-expanded={left}
            onClick={() => setLeft(!left)}
          >
            <PanelLeft size={15} />
          </button>
          <button
            className={styles.right}
            aria-label="Свойства узла"
            aria-expanded={right}
            onClick={() => {
              onDismiss();
              setRight(!right);
            }}
          >
            <PanelRight size={15} />
          </button>
          {nodes.length ? (
            <Canvas
              nodes={nodes}
              selected={id}
              focus={focus}
              readOnly={readOnly}
              onSelect={(id) => {
                onDismiss();
                select(id);
                setRight(true);
                setFailure(undefined);
              }}
              onMove={(id, x, y) =>
                commit(() => model.place(id, x, y, !!nodes.find((n) => n.id === id)?.collapsed))
              }
              onConnect={connect}
            />
          ) : (
            <div className={styles.empty} ref={empty}>
              <p>{dataset ? 'В наборе пока нет узлов.' : 'В отчёте пока нет узлов.'}</p>
              {!readOnly && (
                <button
                  data-field="/nodes"
                  onClick={() => {
                    setLeft(true);
                    setAdding(true);
                    setFilter('');
                  }}
                >
                  Выбрать компонент
                </button>
              )}
            </div>
          )}
        </div>
        {right && (
          <aside className={styles.properties}>
            {node ? (
              <>
                <header>
                  {node.title} <code>{node.component}</code>
                </header>
                <fieldset ref={properties} key={id} disabled={readOnly}>
                  <form
                    data-error-anchor
                    onSubmit={(e) => {
                      e.preventDefault();
                      const next = String(new FormData(e.currentTarget).get('id'));
                      if (next === id) return;
                      try {
                        setConfirm({ text, id, next: { id: next, text: model.rename(id, next) } });
                      } catch (error) {
                        revealField(
                          properties.current,
                          '/id',
                          error instanceof Error ? error.message : 'Проверьте ID узла.',
                        );
                      }
                    }}
                  >
                    <label>
                      ID узла
                      <input
                        name="id"
                        data-field="/id"
                        required
                        pattern="[a-z0-9_]{1,64}"
                        defaultValue={id}
                        ref={(input) => {
                          if (input && focusId.current) {
                            input.focus();
                            focusId.current = false;
                          }
                        }}
                      />
                    </label>
                    <button>Переименовать</button>
                  </form>
                  <div>
                    Порядок узла · {nodes.indexOf(node) + 1} из {nodes.length}
                    <Order
                      index={nodes.indexOf(node)}
                      length={nodes.length}
                      list="nodes"
                      label="узел"
                      change={(delta) => commit(() => model.reorder(id, delta))}
                    />
                  </div>
                  {(node.kind !== 'source' || inputs.length > 0) && (
                    <>
                      <h3>Входы по ID</h3>
                      {inputs.map((input, i) => (
                        <div key={i}>
                          <code>{input}</code>
                          <Order
                            index={i}
                            length={inputs.length}
                            list="inputs"
                            label={'вход ' + input}
                            change={(delta) => {
                              const next = inputs.slice();
                              next.splice(i, 1);
                              next.splice(i + delta, 0, input);
                              commit(() => model.inputs(id, next));
                            }}
                          />
                          <button
                            aria-label={'Удалить вход ' + input}
                            data-field={'/inputs/' + i}
                            {...removeAction('inputs', i, inputs.length, () =>
                              commit(() =>
                                model.inputs(
                                  id,
                                  inputs.filter((_, index) => index !== i),
                                ),
                              ),
                            )}
                          >
                            <Trash2 size={14} />
                          </button>
                        </div>
                      ))}
                      {node.kind !== 'source' && (
                        <select
                          value=""
                          id="add-inputs"
                          aria-label="Добавить вход"
                          data-field="/inputs"
                          onChange={(e) => connect(e.target.value, id)}
                        >
                          <option disabled value="">
                            Добавить вход…
                          </option>
                          {nodes
                            .filter(
                              (n) =>
                                n.id !== id &&
                                n.kind !== 'sink' &&
                                !n.outputConflict &&
                                !inputs.includes(n.id),
                            )
                            .map((n) => (
                              <option key={n.id} value={n.id}>
                                {n.id} · {n.tables.join(', ') || 'без таблиц'}
                              </option>
                            ))}
                        </select>
                      )}
                      <h3>Входные таблицы</h3>
                      <code>
                        {sources.flatMap((n) => n?.tables ?? []).join(', ') || 'Нет таблиц'}
                      </code>
                    </>
                  )}
                  {!warning && (
                    <NodeForm
                      columns={nodePreview?.columns}
                      headers={headers}
                      queryPreview={
                        nodePreview && node.component === 'src.postgres' && !readOnly
                          ? queryPreview(nodePreview)
                          : undefined
                      }
                      node={node}
                      nodes={nodes}
                      report={model.report}
                      component={catalog.find((c) => c.name === node.component)!}
                      dictionaries={dictionaries}
                      readOnly={readOnly}
                      error={nodeTarget?.id === id ? nodeTarget : undefined}
                      onChange={(changes, group) =>
                        commit(() => model.configure(id, changes), undefined, group)
                      }
                    >
                      {node.component === 'src.dataset' && (
                        <DatasetSource
                          properties={model.report.nodes![nodes.indexOf(node)]!.properties ?? {}}
                          parameters={model.report.parameters}
                          constant={(name) => model.constant(id, name)}
                          bind={(name, mode, value) =>
                            commit(() => model.bind(id, name, mode, value))
                          }
                          change={(changes) => commit(() => model.configure(id, changes))}
                        />
                      )}
                    </NodeForm>
                  )}
                  <div>
                    Позиция
                    <span className={styles.order}>
                      {directions.map(([label, Icon, dx, dy]) => (
                        <button
                          key={label}
                          aria-label={'Сдвинуть ' + label}
                          onClick={() =>
                            commit(() => model.place(id, node.x + dx, node.y + dy, node.collapsed))
                          }
                        >
                          <Icon size={14} />
                        </button>
                      ))}
                    </span>
                  </div>
                  <button
                    onClick={() => commit(() => model.place(id, node.x, node.y, !node.collapsed))}
                  >
                    {node.collapsed ? 'Развернуть' : 'Свернуть'} узел
                  </button>
                  <div>
                    <button onClick={() => commit(() => model.duplicate(id), '')}>
                      Дублировать
                    </button>
                    <button className={styles.error} onClick={() => setConfirm({ text, id })}>
                      Удалить узел
                    </button>
                  </div>
                </fieldset>
              </>
            ) : (
              <header>Свойства узла</header>
            )}
          </aside>
        )}
      </div>
      {failure?.text === text && (
        <p role="alert" className={styles.error}>
          {failure.message}
        </p>
      )}
      {nodePreview && (
        <Preview
          preview={nodePreview}
          issues={issues}
          tables={node?.tables ?? []}
          inputs={sources.flatMap((n) => n?.tables.map((table) => n.id + ' → ' + table) ?? [])}
        />
      )}
      {pending && (
        <Confirm
          title={pending.next ? 'Переименовать узел «' + id + '»?' : 'Удалить узел «' + id + '»?'}
          action={pending.next ? 'Переименовать' : 'Удалить'}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined);
            const next = pending.next;
            if (next) commit(() => next.text, next.id);
            else commit(() => model.remove(id));
          }}
        >
          {pending.next && (
            <p>
              Новый ID — {pending.next.id}. Проверьте SQL, Lua и CEL вручную. Код останется без
              изменений.
            </p>
          )}
          <p>Затронутые связи и ссылки</p>
          <p>{model.affected(id).join(', ') || 'Нет связей'}</p>
        </Confirm>
      )}
    </section>
  );
  return (
    <>
      {canvas}
      {selecting && !dataset && !readOnly && !unsaved && !saving && (
        <DatasetSelection
          draft={draft}
          nodes={nodes}
          current={id}
          onClose={() => setSelecting(false)}
        />
      )}
      {dataset && !readOnly && <DatasetOutputs text={text} nodes={nodes} onCommit={onCommit} />}
    </>
  );
}

const directions = [
  ['влево', ArrowLeft, -16, 0],
  ['вверх', ArrowUp, 0, -16],
  ['вниз', ArrowDown, 0, 16],
  ['вправо', ArrowRight, 16, 0],
] as const;
function Order({
  list,
  index,
  length,
  label,
  change,
}: {
  index: number;
  length: number;
  label: string;
  list: string;
  change: (delta: number) => void;
}) {
  const order = orderActions(list, index, length, change);
  return (
    <span className={styles.order}>
      <button aria-label={'Поднять ' + label} {...order.up}>
        <ArrowUp size={14} />
      </button>
      <button aria-label={'Опустить ' + label} {...order.down}>
        <ArrowDown size={14} />
      </button>
    </span>
  );
}
