import { applyEdits, findNodeAtLocation as at, modify, type Node } from 'jsonc-parser';
import { lazy, Suspense, useState } from 'react';
import { formatJson, parseSource } from '../../../entities/report-draft';
import { useSessionState } from '../../../entities/session';
import { readDictionaries } from '../../../features/connection-form';
import { usePublishedDatasets, useDatasetSource } from '../../../features/dataset-source';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import { SourceConsent } from './SourceConsent';
import grid from './Grid.module.css';
import css from './Graph.module.css';

const Schema = lazy(() => import('../../../widgets/report-graph'));

const templates = [
  ['src.postgres', 'Запрос PostgreSQL', 'query', 'Запрос SQL'],
  ['src.jira', 'Запрос Jira', 'card_uuid', 'Запрос JQL'],
  ['src.dataset', 'Набор данных'],
  ['xf.sql', 'Преобразование SQL', 'sql', 'Запрос SQL'],
  ['xf.lua', 'Скрипт Lua', 'script', 'Код Lua'],
] as const;

function nodesOf(text: string) {
  try {
    const root = parseSource(text);
    if (root.type === 'array' && root.children?.every((n) => n.type === 'object'))
      return root.children;
  } catch {
    // Пока автор исправляет JSON, не перезаписываем его из формы.
  }
}

function field(node: Node, ...path: string[]): string {
  const prop = at(node, path);
  return prop?.type === 'string' ? prop.value : '';
}

export function Graph({
  linked,
  text,
  change,
  dashboard,
  dashboardName,
}: {
  linked?: boolean;
  text: string;
  change: (text: string) => void;
  dashboard?: string;
  dashboardName?: string;
}) {
  const [json, showJson] = useState(() => !nodesOf(text));
  const [picked, pick] = useState(0);
  const [removing, remove] = useState(false);
  const nodes = nodesOf(text);
  const index = Math.min(picked, (nodes?.length ?? 0) - 1);
  const node = nodes?.[index];
  const ids = nodes?.map((n) => field(n, 'id')) ?? [];
  const component = node && field(node, 'component');
  const template = templates.find(([name]) => name === component);
  const prop = node && at(node, ['properties']);
  const inputs: string[] =
    (node &&
      at(node, ['inputs'])
        ?.children?.filter((input) => input.type === 'string')
        .map((input) => input.value)) ??
    [];
  const candidates = new Set([...ids.filter((id, i) => i !== index && id), ...inputs]);
  const source = component?.startsWith('src.');
  const kind = component === 'src.grafana_alerts' ? 'grafana' : component?.slice(4);
  const { version } = useSessionState();
  const connections = useSourceQuery(
    ['dashboard-connections', version],
    !!source && kind !== 'dataset',
    readDictionaries,
  );
  const options = connections.data?.connections.filter((c) => c.kind === kind) ?? [];
  function patch(path: (string | number)[], value: unknown) {
    return applyEdits(text, modify(text, path, value, {}));
  }
  function add(component: string) {
    let n = 1;
    while (ids.includes('node_' + n)) n++;
    const next = patch([ids.length], { id: 'node_' + n, component, properties: {} });
    pick(ids.length);
    change(formatJson(next).text);
  }
  function set(key: string, value: unknown) {
    change(patch([index, key], value));
  }
  const connection = node && field(node, 'connection');
  const selected = options.find((c) => c.name === connection);
  const outputs = prop && at(prop, ['outputs']);
  const lua = component === 'xf.lua';
  const firstOutput = outputs?.children?.[0];
  const editOutputsInJson =
    lua &&
    outputs &&
    (outputs.type !== 'array' ||
      (outputs.children?.length ?? 0) > 1 ||
      (firstOutput && firstOutput.type !== 'object'));
  function setOutput(value: string) {
    if (!lua) return set('output', value || undefined);
    change(
      firstOutput
        ? patch([index, 'properties', 'outputs', 0, 'name'], value)
        : patch([index, 'properties', 'outputs'], [{ name: value }]),
    );
  }
  const tabs = (
    <div className={grid.pages}>
      {nodes?.map((node, i) => (
        <button key={i} aria-pressed={i === index} onClick={() => pick(i)}>
          {ids[i] || 'Узел ' + (i + 1)} · {field(node, 'component')}
        </button>
      ))}
    </div>
  );
  const consent = (
    <>
      {dashboard && selected && !connections.error && (
        <SourceConsent
          key={selected.id}
          source={selected.id}
          connection={connection}
          dashboard={dashboard}
          dashboardName={dashboardName}
        />
      )}
      {connections.error && (
        <Failure error={connections.error} retry={() => connections.refetch()} />
      )}
    </>
  );
  if (linked)
    return (
      <>
        <p>
          Граф связанной панели редактируется в библиотеке. Чтобы изменить его только здесь,
          отвяжите панель в макете.
        </p>
        {tabs}
        {connection && <p>Подключение · {connection}</p>}
        {consent}
        {dashboard && node && component === 'src.dataset' && (
          <SourceConsent
            key={field(node, 'properties', 'dataset_id')}
            dashboard={dashboard}
            dashboardName={dashboardName}
            source={field(node, 'properties', 'dataset_id')}
          />
        )}
      </>
    );
  return (
    <section className={grid.editor}>
      <aside className={grid.tools}>
        <h3>Добавить</h3>
        {templates.map(([name, label]) => (
          <button key={name} disabled={!nodes} onClick={() => add(name)}>
            {label}
          </button>
        ))}
      </aside>
      <div className={css.graph}>
        {tabs}
        {nodes?.length === 0 && <p>Добавьте источник или вставьте массив узлов в JSON.</p>}
        {node && !json && (
          <Suspense fallback={<p role="status">Загружаем схему…</p>}>
            <Schema
              text={'{"schema_version":2,"nodes":' + text + '}'}
              selected={ids[index] ?? ''}
              select={(id) => pick(ids.indexOf(id))}
            />
          </Suspense>
        )}
        <button aria-expanded={json || !nodes} disabled={!nodes} onClick={() => showJson(!json)}>
          {json ? 'Скрыть JSON' : 'Открыть JSON'}
        </button>
        {(json || !nodes) && (
          <>
            <label>
              JSON графа
              <textarea
                aria-label="JSON графа"
                rows={14}
                spellCheck={false}
                value={text}
                onChange={(e) => change(e.target.value)}
              />
            </label>
            <button disabled={!nodes} onClick={() => change(formatJson(text).text)}>
              Форматировать JSON
            </button>
          </>
        )}
      </div>
      {node && (
        <aside className={grid.properties}>
          <h3>Свойства узла</h3>
          {node.type === 'object' && (!prop || prop.type === 'object') ? (
            <>
              <label>
                ID узла
                <input value={ids[index]} onChange={(e) => set('id', e.target.value)} />
              </label>
              {editOutputsInJson && (
                <p>Настройте выходные таблицы Lua в JSON, в properties.outputs.</p>
              )}
              {component !== 'qa.assert' && !editOutputsInJson && (
                <label>
                  {lua ? 'Выходная таблица Lua' : 'Выходная таблица'}
                  <input
                    placeholder={lua ? undefined : ids[index]}
                    value={
                      lua ? (firstOutput ? field(firstOutput, 'name') : '') : field(node, 'output')
                    }
                    onChange={(e) => setOutput(e.target.value)}
                  />
                </label>
              )}
              {source && kind !== 'dataset' && (
                <>
                  <label>
                    Подключение
                    <select
                      aria-label="Подключение"
                      value={connection}
                      onChange={(e) => set('connection', e.target.value || undefined)}
                    >
                      <option value="">
                        {connections.isFetching
                          ? 'Загрузка…'
                          : options.length
                            ? 'Выберите подключение'
                            : 'Нет доступных подключений'}
                      </option>
                      {connection && !options.some((c) => c.name === connection) && (
                        <option>{connection}</option>
                      )}
                      {options.map((c) => (
                        <option key={c.id} value={c.name}>
                          {c.display_name && c.display_name !== c.name
                            ? c.display_name + ' · ' + c.name
                            : c.name}
                        </option>
                      ))}
                    </select>
                  </label>
                  {consent}
                </>
              )}
              {component === 'src.dataset' && (
                <Dataset
                  dashboard={dashboard}
                  dashboardName={dashboardName}
                  node={node}
                  select={(id) => set('properties', { dataset_id: id })}
                  table={(name) => change(patch([index, 'properties', 'table'], name))}
                />
              )}
              {!source && (
                <fieldset className={css.inputs}>
                  <legend>Входы</legend>
                  {[...candidates].map((id) => (
                    <label key={id}>
                      <input
                        type="checkbox"
                        checked={inputs.includes(id)}
                        onChange={(e) =>
                          set(
                            'inputs',
                            e.target.checked ? [...inputs, id] : inputs.filter((v) => v !== id),
                          )
                        }
                      />
                      {id}
                    </label>
                  ))}
                </fieldset>
              )}
              {template?.[2] && (
                <label>
                  {template[3]}
                  <textarea
                    className={css.query}
                    spellCheck={false}
                    rows={6}
                    value={field(node, 'properties', template[2])}
                    onChange={(e) =>
                      change(patch([index, 'properties', template[2]], e.target.value))
                    }
                  />
                </label>
              )}
            </>
          ) : (
            <p role="alert">Исправьте описание узла в JSON.</p>
          )}
          <button onClick={() => remove(true)}>Удалить узел</button>
          {removing && (
            <Confirm
              title="Удалить узел?"
              action="Удалить узел"
              onCancel={() => remove(false)}
              onConfirm={() => {
                remove(false);
                // jsonc-parser 3.3.1 оставляет лишнюю скобку при удалении последнего узла в компактном JSON.
                const rest = nodes!
                  .filter((n) => n !== node)
                  .map((n) => text.slice(n.offset, n.offset + n.length));
                change(formatJson('[' + rest.join(',') + ']').text);
              }}
            >
              Узел {ids[index]} будет удалён из графа. Ссылки на него нужно изменить вручную.
            </Confirm>
          )}
        </aside>
      )}
    </section>
  );
}

function Dataset({
  dashboard,
  dashboardName,
  node,
  select,
  table,
}: {
  dashboard?: string;
  dashboardName?: string;
  node: Node;
  select: (id: string) => void;
  table: (name: string) => void;
}) {
  const id = field(node, 'properties', 'dataset_id');
  const current = field(node, 'properties', 'table');
  const catalog = usePublishedDatasets();
  const items = catalog.isError ? [] : (catalog.data ?? []);
  const available = items.some((item) => item.id === id);
  const source = useDatasetSource(available ? id : '', at(node, ['properties', 'version'])?.value);
  const tables = source.isError ? [] : (source.data?.tables ?? []);
  return (
    <>
      <label>
        Набор
        <select aria-label="Набор" value={id} onChange={(e) => select(e.target.value)}>
          <option disabled value="">
            {catalog.isPending
              ? 'Загрузка…'
              : items.length
                ? 'Выберите набор'
                : 'Нет опубликованных наборов'}
          </option>
          {id && !available && <option>{id}</option>}
          {items.map((item) => (
            <option key={item.id} value={item.id}>
              {item.label}
            </option>
          ))}
        </select>
      </label>
      {catalog.error && <Failure error={catalog.error} retry={() => catalog.refetch()} />}
      {id && (
        <label>
          Таблица набора
          <select
            aria-label="Таблица набора"
            value={current}
            onChange={(e) => table(e.target.value)}
          >
            <option disabled value="">
              {source.isLoading ? 'Загрузка…' : 'Выберите таблицу'}
            </option>
            {current && !tables.includes(current) && <option>{current}</option>}
            {tables.map((name) => (
              <option key={name}>{name}</option>
            ))}
          </select>
        </label>
      )}
      {dashboard && items.some((item) => item.id === id && item.level === 'manage') && (
        <SourceConsent key={id} source={id} dashboard={dashboard} dashboardName={dashboardName} />
      )}
      {source.error && <Failure error={source.error} retry={() => source.refetch()} />}
    </>
  );
}
