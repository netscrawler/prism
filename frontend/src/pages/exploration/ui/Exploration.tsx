import { Database, PanelLeft, Play, Plus, X } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Link, useLocation, useNavigate, useNavigationType, useSearchParams } from 'react-router';
import { panelActionKey } from '../../../features/dashboard-filters';
import { can, useSessionState } from '../../../entities/session';
import { availableConnections, kindNames } from '../../../features/connection-form';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Confirm } from '../../../shared/ui/Confirm';
import type { ExplorationExecution, ExplorationSqlEntry } from '../../../shared/api';
import {
  queryTab,
  explorationId,
  restore,
  panelSettings,
  type PanelRequest,
} from '../model/library';
import { isBuilderQuery } from '../model/builder';
import { Builder, type BuilderHistory } from './Builder';
import { Pipeline, type PipelineHistory } from './Pipeline';
import { History } from './History';
import { Documents } from './Documents';
import { useWorkspace } from '../model/draft';
import { useExecution } from '../model/session';
import {
  applications,
  changeSource,
  changeTable,
  isApplication,
  nextId,
  selection,
} from '../model/tabs';
import { FileSource } from './FileSource';
import { Navigator } from './Navigator';
import { Sql } from './Sql';
import { Application } from './Application';
import { Dashboard } from './Dashboard';
import { Dataset, Run, useDatasetChoice, type Props as TableProps } from './PrismTable';
import { Result } from './Result';
import css from './Exploration.module.css';

const sources = [
  ['postgres', 'PostgreSQL'],
  ['dataset', 'Набор данных'],
  ['run', 'Запуск отчёта'],
  ['dashboard', 'Панель дашборда'],
  ['file', 'Файл или вставка'],
  ...applications.map((kind) => [kind, kindNames[kind]] as const),
] as const;

const fields = [
  ['connection', 'Подключение'],
  ['schema', 'Схема'],
  ['table', 'Таблица'],
] as const;

function size(value: unknown, fallback: number, min: number, max: number) {
  return typeof value === 'number' && value >= min && value <= max ? value : fallback;
}

export function Exploration() {
  const { state } = useSessionState();
  const me = state.status === 'authenticated' ? state.me : undefined;
  const [account, setAccount] = useState(me?.id);
  if (me && account !== me.id) setAccount(me.id);
  const [params] = useSearchParams();
  const id = params.get('id');
  const location = useLocation();
  const navigation = useNavigationType();
  const [workspace, setWorkspace] = useState({ id, key: 0 });
  if (workspace.id !== id) {
    // Возврат через историю не должен переносить результаты в другой документ.
    const created = workspace.id === null && navigation === 'REPLACE' && location.state?.draftKey;
    setWorkspace({ id, key: created ? workspace.key : workspace.key + 1 });
  }
  const revision = params.has('version') ? Number(params.get('version')) : undefined;
  if (
    (id !== null && !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(id)) ||
    (revision !== undefined && (!id || !Number.isSafeInteger(revision) || revision < 1))
  )
    return (
      <p role="alert">
        Некорректная ссылка. <Link to="/exploration">К черновику</Link>
      </p>
    );
  return (
    <Workspace
      key={JSON.stringify([me?.id ?? account, workspace.key, revision])}
      id={id}
      revision={revision}
      account={me?.id ?? account ?? ''}
    />
  );
}

function Workspace({
  id,
  revision,
  account,
}: {
  id: string | null;
  revision?: number;
  account: string;
}) {
  const { state, version } = useSessionState();
  const me = state.status === 'authenticated' ? state.me : undefined;
  const [pipelines, setPipelines] = useState(new Map<string, PipelineHistory>());
  const [builders, setBuilders] = useState(new Map<string, BuilderHistory>());
  const [history, setHistory] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const workspace = useWorkspace(id, revision);
  const { doc, update, error, saving, retry, base } = workspace;
  const changingAccess = workspace.panel === 'Доступ' && base?.saved?.owner_id !== account;
  const viewOnly = id !== null && (!base || base.saved?.level === 'view' || revision !== undefined);
  const execution = useExecution(viewOnly ? '' : account, base?.saved?.id);
  const navigate = useNavigate();
  const { key, state: route } = useLocation();
  const created = id === null && base?.saved?.id;
  useEffect(() => {
    if (created && me)
      void navigate('/exploration?id=' + created, {
        replace: true,
        state: { created: true, draftKey: key },
      });
  }, [created, me, key, navigate]);
  const session = viewOnly ? { ...execution, busy: true } : execution;
  const client = useQueryClient();
  const panelKey = route?.panelKey;
  const [opening, setOpening] = useState<{ settings: object; source: PanelRequest }>();
  useEffect(() => {
    if (id || !doc || !me || session.busy || typeof panelKey !== 'string') return;
    const queryKey = panelActionKey(version, me.id, panelKey);
    const source = client.getQueryData<PanelRequest>(queryKey);
    if (!source) return;
    client.removeQueries({ queryKey, exact: true });
    const settings = panelSettings(source);
    const tab = changeTable({ id: nextId(doc.tabs, 'tab') }, 'dashboard', settings);
    setOpening({ settings, source });
    update({ ...doc, tabs: [...doc.tabs, tab], active_tab: tab.id });
    void session.run(tab.id, source);
  }, [id, doc, me, version, session.busy, session.run, panelKey, client, update]);
  const collapsed = doc?.display?.collapsed === true;
  const selected = doc?.tabs.find((item) => item.id === doc.active_tab) ?? doc?.tabs[0];
  const activeTab = selected?.id;
  useEffect(
    () => () => {
      if (activeTab) execution.forgetInputs(activeTab);
    },
    [activeTab, execution.forgetInputs],
  );
  const kind =
    selected?.state?.sql === true
      ? 'postgres'
      : (sources.find(([value]) => value === selected?.state?.source)?.[0] ?? 'postgres');
  const TableForm = kind === 'dashboard' ? Dashboard : kind === 'dataset' ? Dataset : Run;
  const settings = selected?.sources?.find((s) => s.kind === kind)?.settings;
  const dataset = kind === 'dataset' && !selected?.state?.builder && !selected?.state?.pipeline;
  const choice = useDatasetChoice(
    dataset && me ? (settings ?? {}) : undefined,
    session.unavailable,
  );
  const connectionSource = kind === 'postgres' || isApplication(kind);
  const canBrowse = !!me && can(me, 'read_resources');
  const catalog = useSourceQuery(
    ['exploration', account, 'connections'],
    canBrowse && ((!collapsed && connectionSource) || selected?.state?.builder === true),
    async (signal) =>
      (await availableConnections(me?.role === 'admin', signal)).map(({ name, kind }) => ({
        name,
        kind,
      })),
  );
  if (!me) return null;
  const warning = error && (
    <p role="alert">
      {error} {id && <Link to="/exploration">К черновику</Link>}{' '}
      <button onClick={retry}>Повторить</button>
    </p>
  );
  if (!doc || !selected) return warning || <p role="status">Загружаем исследование…</p>;
  const { tabs, display } = doc;
  const tab = selected;
  const input = selection(tab);
  const results = session.results.get(tab.id);
  const resultView = tab.state?.resultView ?? (tab.state?.json === true ? 'json' : 'table');
  const pipeline = tab.state?.pipeline === true;
  const builder = !pipeline && tab.state?.builder === true;
  const sql = !pipeline && !builder && tab.state?.sql === true;
  function mode(value: 'read' | 'sql' | 'builder' | 'pipeline') {
    if (
      sql !== (value === 'sql') ||
      builder !== (value === 'builder') ||
      pipeline !== (value === 'pipeline')
    )
      session.clear(tab.id);
    replace({
      ...tab,
      state: {
        ...tab.state,
        pipeline: value === 'pipeline',
        sql: value === 'sql',
        builder: value === 'builder',
      },
    });
  }
  const builderQuery =
    builder && tab.steps?.find((step) => step.id === tab.state?.builderStep)?.query;
  const preview = isBuilderQuery(builderQuery)
    ? (builders.get(tab.id)?.preview ?? builderQuery.steps.length)
    : undefined;
  const pipelineHistory = pipelines.get(tab.id) ?? { past: [], future: [], index: 0 };
  const rememberPipeline = (entry: PipelineHistory) =>
    setPipelines(new Map(pipelines).set(tab.id, entry));
  const loading = results?.at(-1)?.loading;
  const names = new Set([
    ...(kind === 'postgres' ? tabs.map((t) => selection(t).connection).filter(Boolean) : []),
    ...(catalog.data ?? []).filter((c) => c.kind === kind).map((c) => c.name),
  ]);
  const connection = kind === 'postgres' ? input.connection : settings?.connection;
  function change(settings?: Record<string, unknown>) {
    session.clear(tab.id);
    if (settings && kind !== 'postgres') replace(changeTable(tab, kind, settings));
  }
  const width = size(display?.width, 240, 180, 440);
  const layout = (patch: Record<string, unknown>) =>
    update({ ...doc, display: { ...display, ...patch } });
  const replace = (next: typeof tab) =>
    update({ ...doc, tabs: tabs.map((t) => (t === tab ? next : t)) });
  const open = (entry: ExplorationExecution | ExplorationSqlEntry) => {
    const { tab: next, run } = restore(nextId(tabs, 'tab'), entry);
    update({ ...doc, active_tab: next.id, tabs: [...tabs, next] });
    setHistory(false);
    if (run) void session.run(next, run, { repeat: true });
  };
  function edit(fields: Partial<typeof input>) {
    if (!sql) session.clear(tab.id);
    else if (fields.connection !== undefined) session.forgetInputs(tab.id);
    replace(changeSource(tab, fields));
  }

  const form: TableProps = {
    settings: settings ?? {},
    busy: session.busy || !!loading,
    change,
    unavailable: session.unavailable,
    submit: (body) => session.run(tab.id, { ...body, exploration_id: explorationId(tab) }),
  };
  return (
    <section className={css.page} aria-label="Исследование">
      <div className={css.bar} inert={changingAccess}>
        <button aria-expanded={!collapsed} onClick={() => layout({ collapsed: !collapsed })}>
          <PanelLeft size={15} aria-hidden />
          Источники
        </button>
        <button aria-expanded={history} onClick={() => setHistory(!history)}>
          История
        </button>
        <span role="status">{saving && 'Сохраняем…'}</span>
        {session.active && (
          <button disabled={session.busy} onClick={() => setConfirm(true)}>
            Завершить сессию
          </button>
        )}
      </div>
      <Documents
        hasResults={Array.from(session.results.values()).some((items) =>
          items.some((item) => item.data),
        )}
        workspace={workspace}
        account={account}
        historical={revision !== undefined}
      />
      {warning}
      {session.message && <p role="status">{session.message}</p>}
      <div
        className={css.tabs}
        inert={changingAccess}
        role="group"
        aria-label="Вкладки исследования"
      >
        {tabs.map((item, i) => (
          <button
            key={item.id}
            aria-pressed={tab === item}
            onClick={() => update({ ...doc, active_tab: item.id })}
          >
            {item.title || 'Вкладка ' + (i + 1)}
          </button>
        ))}
        <button
          aria-label="Новая вкладка"
          onClick={() => {
            const id = nextId(tabs, 'tab');
            update({ ...doc, active_tab: id, tabs: [...tabs, { id }] });
          }}
        >
          <Plus size={16} aria-hidden />
        </button>
        {tabs.length > 1 && (
          <button
            aria-label="Закрыть текущую вкладку"
            onClick={() => {
              session.clear(tab.id);
              const next = new Map(builders);
              next.delete(tab.id);
              setBuilders(next);
              const remainingPipelines = new Map(pipelines);
              remainingPipelines.delete(tab.id);
              setPipelines(remainingPipelines);
              const remaining = tabs.filter((t) => t !== tab);
              update({
                ...doc,
                tabs: remaining,
                active_tab: remaining[Math.max(0, tabs.indexOf(tab) - 1)]!.id,
              });
            }}
          >
            <X size={16} aria-hidden />
          </button>
        )}
      </div>
      <div className={css.workspace} inert={changingAccess}>
        {!collapsed && (
          <aside className={css.catalog} style={{ width }}>
            <h2>
              <Database size={15} aria-hidden /> Источники
            </h2>
            <label>
              Ширина каталога
              <input
                type="range"
                min="180"
                max="440"
                step="10"
                value={width}
                onChange={(e) => layout({ width: e.target.valueAsNumber })}
              />
            </label>
            {sources.map(([value, name]) => (
              <button
                key={value}
                aria-pressed={!pipeline && !builder && kind === value}
                disabled={loading}
                onClick={() => {
                  if (kind === value && !sql && !builder && !pipeline) return;
                  session.clear(tab.id);
                  replace({
                    ...tab,
                    state: {
                      ...tab.state,
                      source: value,
                      sql: false,
                      builder: false,
                      pipeline: false,
                    },
                  });
                }}
              >
                {name}
              </button>
            ))}
            {connectionSource && !builder && !pipeline && (
              <>
                <h3>Подключения</h3>
                {catalog.isFetching && <p role="status">Загружаем подключения…</p>}
                {catalog.error && (
                  <p role="alert">
                    Не удалось загрузить подключения.{' '}
                    <button onClick={() => void catalog.refetch()}>Повторить</button>
                  </p>
                )}
                {!names.size && !catalog.isFetching && (
                  <p>Введите имя подключения в поле «Подключение».</p>
                )}
                {Array.from(names, (name) => (
                  <button
                    key={name}
                    aria-pressed={name === connection}
                    onClick={() => {
                      if (name === connection) return;
                      if (kind === 'postgres') edit({ connection: name });
                      else change({ ...settings, connection: name });
                    }}
                  >
                    {name}
                  </button>
                ))}
                {kind === 'postgres' && canBrowse && input.connection.trim() && (
                  <Navigator
                    key={JSON.stringify([me.id, tab.id, input.connection])}
                    account={me.id}
                    input={input}
                    choose={edit}
                  />
                )}
              </>
            )}
          </aside>
        )}
        <div className={css.body}>
          <div className={css.tabs} role="group" aria-label="Режим ввода">
            <button
              aria-pressed={!sql && !builder && !pipeline}
              disabled={loading}
              onClick={() => mode('read')}
            >
              Чтение таблицы
            </button>
            <button aria-pressed={sql} disabled={loading} onClick={() => mode('sql')}>
              SQL
            </button>
            <button aria-pressed={builder} disabled={loading} onClick={() => mode('builder')}>
              Конструктор
            </button>
            <button aria-pressed={pipeline} disabled={loading} onClick={() => mode('pipeline')}>
              Пайплайн
            </button>
          </div>
          {history && (
            <History key={`history:${me.id}`} account={me.id} busy={session.busy} repeat={open} />
          )}
          {pipeline ? (
            <Pipeline
              key={tab.id}
              tab={tab}
              session={session}
              replace={replace}
              history={pipelineHistory}
              remember={rememberPipeline}
            />
          ) : builder ? (
            <Builder
              key={tab.id}
              tab={tab}
              session={session}
              account={me.id}
              replace={replace}
              convert={(target, query) => {
                const next = queryTab(nextId(tabs, 'tab'), target, query, explorationId(tab));
                update({ ...doc, active_tab: next.id, tabs: [...tabs, next] });
              }}
              history={builders.get(tab.id)}
              remember={(entry) => setBuilders(new Map(builders).set(tab.id, entry))}
              connections={(catalog.data ?? [])
                .filter((c) => c.kind === 'postgres')
                .map((c) => c.name)}
            />
          ) : sql ? (
            <Sql
              key={`sql:${tab.id}`}
              tab={tab}
              account={me.id}
              session={session}
              open={open}
              edit={edit}
              replace={replace}
            />
          ) : kind === 'file' ? (
            <FileSource
              key={JSON.stringify([me.id, tab.id, session.active])}
              {...form}
              submit={(body) =>
                session.run(tab.id, { ...body, exploration_id: explorationId(tab) })
              }
            />
          ) : isApplication(kind) ? (
            <Application key={JSON.stringify([me.id, tab.id, kind])} kind={kind} {...form} />
          ) : kind !== 'postgres' ? (
            <TableForm
              choice={choice}
              {...form}
              key={JSON.stringify([me.id, tab.id, kind])}
              initial={opening && opening.settings === settings ? opening.source : undefined}
            />
          ) : (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                session.run(tab.id, {
                  kind: 'postgres',
                  ...input,
                  exploration_id: explorationId(tab),
                });
              }}
            >
              {fields.map(([field, label]) => (
                <label key={field}>
                  {label}
                  <input
                    required
                    value={input[field]}
                    onChange={(e) => edit({ [field]: e.target.value })}
                  />
                </label>
              ))}
              <button
                type="submit"
                disabled={
                  session.busy || loading || Object.values(input).some((value) => !value.trim())
                }
              >
                <Play size={14} aria-hidden />
                Выполнить
              </button>
            </form>
          )}
          {(!dataset || choice.data) && (
            <Result
              key={`result:${tab.id}`}
              results={results}
              privateInputs={session.privateInputs.has(tab.id)}
              tab={tab}
              selected={pipeline ? pipelineHistory.index : session.selected.get(tab.id)}
              select={(index) =>
                pipeline
                  ? rememberPipeline({ ...pipelineHistory, index })
                  : session.select(tab.id, index)
              }
              preview={preview}
              canCreate={can(me, 'edit_reports') && !session.busy}
              checkExport={execution.checkExport}
              sql={sql || builder || pipeline}
              view={
                resultView === 'drilldown' ||
                resultView === 'chart' ||
                resultView === 'json' ||
                resultView === 'currentJson' ||
                resultView === 'statistics'
                  ? resultView
                  : 'table'
              }
              change={(patch) => replace({ ...tab, state: { ...tab.state, ...patch } })}
              height={size(display?.height, 420, 200, 1200)}
              onHeight={(height) => layout({ height })}
            />
          )}
        </div>
      </div>
      {confirm && (
        <Confirm
          title="Завершить сессию?"
          action="Завершить сессию"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            session.end();
          }}
        >
          Временные таблицы, файлы и результаты всех вкладок будут удалены.{' '}
          {id
            ? 'Сохранённые версии останутся доступны.'
            : 'Настройки исследования останутся в черновике.'}
        </Confirm>
      )}
    </section>
  );
}
