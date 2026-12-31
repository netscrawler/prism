import { useQuery } from '@tanstack/react-query';
import { reportSchema } from '../api/reportSchema';
import { useDeliveryReview } from './DeliverySettings';
import {
  Braces,
  Check,
  CircleAlert,
  FilePenLine,
  History,
  PanelsTopLeft,
  Workflow,
  Redo2,
  RotateCcw,
  Settings2,
  Undo2,
  Save as SaveIcon,
} from 'lucide-react';
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { Link, useLocation } from 'react-router';
import {
  applyEdit,
  dirty,
  formatJson,
  inspect,
  locate,
  useDraft,
  type Draft,
} from '../../../entities/report-draft';
import { ReportActions } from '../../../entities/report';
import { useSessionState } from '../../../entities/session';
import { linkTo } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { reportIssues, reportNameHint } from '../model/reportIssues';
import { useSave } from '../model/useSave';
import { SavedRun } from '../../../widgets/saved-run';
import { Save } from './Save';
import { DraftTest } from './DraftTest';
import { usePreview } from '../model/usePreview';
import dialogStyles from '../../../shared/ui/ReportReview.module.css';
import styles from './Editor.module.css';
import { codePosition, type GraphTarget } from './reveal';

const Settings = lazy(() => import('./Settings'));
const Graph = lazy(() => import('./Graph'));
const Json = lazy(() => import('./Json'));
type Focus = GraphTarget | { field: string; message: string } | { offset: number; length: number };

export function DatasetWorkspace({
  text,
  parameters,
  onCommit,
}: {
  text: string;
  parameters: boolean;
  onCommit: (text: string) => void;
}) {
  return (
    <div className={styles.editor}>
      <Graph
        text={text}
        parameters={parameters}
        onCommit={onCommit}
        edit={0}
        showLayout={false}
        saving={false}
        readOnly={false}
        onMissing={() => {}}
        onDismiss={() => {}}
        onConnectionOpen={() => {}}
      />
    </div>
  );
}

export function Editor({
  actions,
  readOnly = false,
  conflict = false,
}: {
  actions?: Draft['base']['actions'];
  readOnly?: boolean;
  conflict?: boolean;
}) {
  const { version } = useSessionState();
  const reportState = { fromCatalog: useLocation().state?.fromCatalog };
  const {
    draft,
    dispatch,
    saveRequest,
    handledSaveRequest,
    view,
    setView,
    selectNode,
    selectLayout,
  } = useDraft();
  const [run, setRun] = useState<{
    base: Draft['base'];
    version: number;
  }>();
  const [connectionOpen, setConnectionOpen] = useState(false);
  const [review, setReview] = useState<Draft>();
  const { comment, setComment, saving, checking, check, current, late } = useSave(draft, version);

  const preview = usePreview(draft?.base, version, draft?.connectionDraft, draft?.text);
  const settings = useQuery({
    queryKey: ['report-schema', version],
    enabled: view === 'properties',
    retry: false,
    gcTime: 0,
    queryFn: ({ signal }) => reportSchema(signal),
  });
  const json = view === 'json';
  const [confirm, setConfirm] = useState<'buffer' | 'reset'>();
  const [problem, setProblem] = useState<Error>();
  const [focus, setFocus] = useState<Focus>();
  if (focus && !current) setFocus(undefined);
  const group = useRef('');
  const form = useRef<HTMLDivElement>(null);
  const values = useMemo(() => draft && inspect(draft.text), [draft?.text]);
  const pending = draft?.text !== draft?.buffer;
  const archived = readOnly || draft?.base.archived;
  const failure = current?.failure;
  const delivery = useDeliveryReview(current && !failure ? JSON.parse(current.snapshot.text) : {});
  const creating = saving && !draft?.base.id;
  const canUndo = !creating && !pending && !archived && !!draft?.past.length;
  const canRedo = !creating && !pending && !archived && !!draft?.future.length;

  const canSave =
    !!draft && !archived && !pending && !checking && !connectionOpen && !conflict && dirty(draft);
  useEffect(() => {
    if (!saveRequest) return;
    handledSaveRequest();
    if (canSave) setReview(draft);
  }, [saveRequest, handledSaveRequest, canSave, draft]);
  useEffect(() => {
    if (focus && 'field' in focus && (focus.field === 'name' || focus.field === 'title')) {
      const input = form.current?.querySelector<HTMLInputElement>(`[name="${focus.field}"]`);
      input?.focus();
      input?.scrollIntoView({ block: 'center' });
    }
  }, [focus]);
  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (
        event.defaultPrevented ||
        (event.target instanceof Element &&
          event.target.closest(
            'dialog, input[type=search], input[name=id], [data-local-key], textarea[data-code]',
          )) ||
        event.altKey ||
        !(event.ctrlKey || event.metaKey) ||
        pending ||
        confirm
      )
        return;
      const redo = event.code === 'KeyY' || (event.code === 'KeyZ' && event.shiftKey);
      if (!redo && event.code !== 'KeyZ') return;
      event.preventDefault();
      group.current = '';
      if (redo ? canRedo : canUndo) dispatch({ type: redo ? 'redo' : 'undo' });
    }
    window.addEventListener('keydown', shortcut);
    return () => window.removeEventListener('keydown', shortcut);
  }, [dispatch, canUndo, canRedo, pending, confirm]);

  if (!draft || !values) return null;
  const { base, text, buffer, edit } = draft;
  const title = values.title || values.name || 'Новый отчёт';
  const issues = reportIssues(text, failure?.fields, settings.data?.schema.properties);
  const property = (key: 'name' | 'title', label: string) => {
    const issue = issues.find(
      ({ path, field }) => path === '/' + key || path === '/dsl/' + key || field === key,
    );
    const description = issue?.message ?? (key === 'name' && !base.id ? reportNameHint : undefined);
    return (
      <div>
        <label>
          {label}
          <input
            name={key}
            required
            readOnly={pending || archived || (key === 'name' && (!!base.id || saving))}
            value={values[key]}
            aria-invalid={!!issue}
            aria-describedby={description ? 'description-' + key : undefined}
            onBlur={() => {
              group.current = '';
            }}
            onChange={(event) => {
              group.current ||= key + edit;
              dispatch({
                type: 'commit',
                text: applyEdit(text, '/' + key, JSON.stringify(event.currentTarget.value)),
                group: group.current,
              });
            }}
          />
        </label>
        {description && (
          <p className={issue ? styles.error : undefined} id={'description-' + key}>
            {description}
          </p>
        )}
      </div>
    );
  };

  function apply() {
    try {
      const visible = formatJson(buffer).text;
      const next = inspect(visible);
      if (base.id && next.name !== inspect(base.text).name)
        throw new Error('Имя созданного отчёта менять нельзя.');
      const original = visible === formatJson(base.text).text;
      dispatch({ type: 'commit', text: original ? base.text : buffer });
      setProblem(undefined);
    } catch (error) {
      setProblem(error instanceof Error ? error : new Error('Не удалось применить JSON.'));
    }
  }

  function showJson(path: string) {
    setView('json');
    setFocus(locate(text, path, true));
  }

  function reveal(path: string, message: string) {
    const field = path.replace(/^(?:\/dsl(?=\/|$))?\/?/, '/');
    const wide = window.matchMedia('(min-width:1280px)').matches;
    if (wide && field === '/nodes' && values?.nodeCount === 0 && !archived) {
      setView('graph');
      setFocus({ path: field, field, message });
      return;
    }
    const match = /^\/nodes\/(0|[1-9]\d*)(\/.+)$/.exec(field);
    if (match && wide) {
      const nodes: { id?: string; component?: string }[] = JSON.parse(text).nodes;
      const node = Array.isArray(nodes) && nodes[Number(match[1])];
      const relative = match[2]!;
      if (
        node &&
        typeof node.id === 'string' &&
        node.id &&
        nodes.filter((n) => n?.id === node.id).length === 1
      ) {
        const layout =
          node.component === 'snk.report' && /^\/properties\/layout(\/|$)/.test(relative);
        setView(layout ? 'layout' : 'graph');
        selectNode(node.id);
        setFocus({
          id: node.id,
          field: relative,
          path: field,
          message,
          ...codePosition(message),
        });
        return;
      }
    }
    if (field === '/name' || field === '/title') {
      setView('properties');
      setFocus({ field: field.slice(1), message });
    } else if (
      /^\/(active|evaluation|uses_period|default_period|dedup|parameters|live|history|recipients|crons)(\/|$)/.test(
        field,
      )
    ) {
      setView('properties');
      setFocus({ field, message });
    } else showJson(path);
  }

  return (
    <section className={styles.editor} aria-label="Редактор отчёта">
      <span className={styles.orderStatus} id="order-status" role="status" />
      <header>
        <ReportActions>
          {!archived && (
            <>
              {pending && json && (
                <button className={dialogStyles.primary} disabled={creating} onClick={apply}>
                  Применить
                </button>
              )}
              <button
                className={pending || dirty(draft) ? undefined : dialogStyles.primary}
                disabled={checking || pending}
                onClick={() => void check(draft)}
              >
                <Check size={15} aria-hidden />
                {checking && !saving ? 'Проверяем…' : 'Проверить'}
              </button>
              <button
                className={!pending && dirty(draft) ? dialogStyles.primary : undefined}
                disabled={!canSave}
                onClick={() => setReview(draft)}
              >
                <SaveIcon size={15} aria-hidden />
                {saving ? 'Сохраняем…' : 'Сохранить'}
              </button>
            </>
          )}
        </ReportActions>
        <div className={styles.status}>
          <h2>{title}</h2>
          <span>
            {base.id
              ? `Версия ${base.version} · Ревизия ${base.revision}`
              : 'Не записан · Доступ закрыт'}
          </span>
          {archived && <span>Архив · Только чтение</span>}
          {dirty(draft) ? (
            <span className={dialogStyles.changed}>
              <FilePenLine size={14} aria-hidden />{' '}
              {pending ? 'JSON не применён' : 'Несохранённые изменения'}
            </span>
          ) : (
            !archived && base.id && <span>Без изменений</span>
          )}
          {!archived && (!base.id || actions?.use) && (
            <div className={styles.runActions}>
              {base.id && !base.active && <span>Отчёт выключен. Доступен только тест.</span>}
              {base.id && (
                <button disabled={conflict || saving} onClick={() => setRun({ base, version })}>
                  Тест сохранённой версии
                </button>
              )}
              <DraftTest key={version} draft={draft} disabled={conflict || saving || pending} />
            </div>
          )}
        </div>
        <div className={styles.toolbar}>
          <div className={styles.tabs}>
            <button
              aria-pressed={view === 'graph'}
              onClick={() => {
                setView('graph');
                setFocus(undefined);
              }}
            >
              <Workflow size={15} aria-hidden />
              Схема
            </button>
            <button
              aria-pressed={view === 'layout'}
              onClick={() => {
                setView('layout');
                setFocus(undefined);
              }}
            >
              <PanelsTopLeft size={15} aria-hidden />
              Макет
            </button>
            <button
              aria-pressed={view === 'properties'}
              onClick={() => {
                setView('properties');
                setFocus(undefined);
              }}
            >
              <Settings2 size={15} aria-hidden />
              Свойства
            </button>
            <button
              aria-pressed={json}
              onClick={() => {
                setView('json');
                setFocus(undefined);
              }}
            >
              <Braces size={15} aria-hidden />
              JSON
            </button>
            {base.id && (
              <>
                <Link state={reportState} to={linkTo('/reports/:id/versions', { id: base.id })}>
                  Версии описания
                </Link>
                {actions?.manage && !archived && (
                  <Link state={reportState} to={linkTo('/reports/:id/access', { id: base.id })}>
                    Доступ
                  </Link>
                )}
              </>
            )}
            <Link to="/runs">
              <History size={15} aria-hidden />
              Журнал
            </Link>
          </div>
          {!archived && (
            <div className={dialogStyles.actions}>
              <button
                aria-label="Отменить"
                title="Отменить"
                disabled={!canUndo}
                onClick={() => dispatch({ type: 'undo' })}
              >
                <Undo2 size={15} aria-hidden />
              </button>
              <button
                aria-label="Повторить"
                title="Повторить"
                disabled={!canRedo}
                onClick={() => dispatch({ type: 'redo' })}
              >
                <Redo2 size={15} aria-hidden />
              </button>
              <button disabled={creating || !dirty(draft)} onClick={() => setConfirm('reset')}>
                <RotateCcw size={14} aria-hidden />
                Сбросить изменения отчёта
              </button>
            </div>
          )}
        </div>
      </header>
      {actions?.use &&
        run &&
        run.base === base &&
        run.version === version &&
        base.id &&
        !archived &&
        !conflict && (
          <SavedRun base={base} id={base.id} mode="test" onCancel={() => setRun(undefined)} />
        )}
      {review === draft && canSave && (
        <Save
          draft={draft}
          comment={comment}
          onComment={setComment}
          onCancel={() => setReview(undefined)}
          onSave={() => {
            setReview(undefined);
            void check(draft, true);
          }}
        />
      )}
      {late && (
        <div role="alert">
          {late.failure ? (
            <>Не удалось сохранить предыдущую правку. {late.failure.message}</>
          ) : (
            'За время проверки отчёт изменился. Подтвердите запись снова.'
          )}
        </div>
      )}
      <div>
        <div role="status">
          {current && !failure && (
            <p className={styles.success}>
              <Check size={15} aria-hidden /> Проверка пройдена для описания отчёта. Запросы не
              выполнялись.
            </p>
          )}
          {delivery.selected && <p>Проверка не гарантирует доставку.</p>}
          {delivery.warnings}
          {failure && (
            <p className={styles.error}>
              <CircleAlert size={15} aria-hidden /> {failure.message}{' '}
              {failure.truncated &&
                'Показаны первые 100 ошибок. Исправьте их и повторите проверку.'}
            </p>
          )}
        </div>
        {!!issues.length && (
          <ol className={styles.issues}>
            {issues.map(({ path, label, message }, i) => (
              <li key={i}>
                <button onClick={() => reveal(path, message)}>
                  <span>{label}</span>
                  <span id={'issue-' + i}>{message}</span>
                </button>
              </li>
            ))}
          </ol>
        )}
      </div>
      {pending && !json && (
        <p role="status">
          Показаны последние применённые свойства. Неприменённый текст доступен в JSON.
        </p>
      )}
      {(json || pending) && (
        <Suspense fallback={<p role="status">Загружаем редактор…</p>}>
          <Json
            hidden={!json}
            problem={pending ? problem : undefined}
            value={buffer}
            applied={text}
            readOnly={!!archived}
            selection={focus && 'offset' in focus ? focus : undefined}
            history={draft.bufferHistory}
            onChange={(value, history) => {
              setProblem(undefined);
              setFocus(undefined);
              dispatch({ type: 'buffer', text: value, history });
            }}
          />
          {pending && json && !archived && (
            <div className={dialogStyles.actions}>
              <button onClick={() => setConfirm('buffer')}>Сбросить изменения JSON</button>
            </div>
          )}
        </Suspense>
      )}
      {(view === 'graph' || view === 'layout') && (
        <Suspense fallback={<p role="status">Загружаем схему…</p>}>
          <Graph
            saving={saving}
            onConnectionOpen={setConnectionOpen}
            preview={preview}
            edit={edit}
            showLayout={view === 'layout'}
            text={text}
            readOnly={!!archived || pending}
            target={current && focus && 'path' in focus ? focus : undefined}
            onDismiss={() => setFocus(undefined)}
            onMissing={() => {
              if (focus && 'path' in focus) showJson(focus.path);
            }}
            onCommit={(text, group) => dispatch({ type: 'commit', text, group })}
          />
        </Suspense>
      )}
      {view === 'properties' && (
        <div className={styles.form} ref={form}>
          <div className={styles.row}>
            {property('name', 'Имя')}
            {property('title', 'Заголовок')}
          </div>
          <Suspense fallback={<p role="status">Загружаем свойства…</p>}>
            <Settings
              contracts={settings}
              preview={preview}
              past={draft.past}
              creating={!base.id}
              issues={failure?.fields}
              edit={edit}
              text={text}
              readOnly={!!archived || pending}
              target={
                current && focus && 'field' in focus && focus.field.startsWith('/')
                  ? focus
                  : undefined
              }
              onMissing={showJson}
              onCommit={(text, group) => dispatch({ type: 'commit', text, group })}
            />
          </Suspense>
          {!values.nodeCount && !archived && <p>Добавьте источник данных на вкладке «Схема».</p>}
        </div>
      )}
      {confirm && (
        <Confirm
          title={confirm === 'reset' ? 'Сбросить изменения отчёта?' : 'Сбросить изменения JSON?'}
          action="Сбросить изменения"
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            if (confirm === 'reset') {
              preview.reset();
              selectNode('');
              selectLayout({ output: '' });
            }
            dispatch(confirm === 'reset' ? { type: 'reset' } : { type: 'buffer', text });
            setConfirm(undefined);
            setProblem(undefined);
            setFocus(undefined);
          }}
        >
          <p>
            В отчёте «{title}»{' '}
            {confirm === 'reset'
              ? 'будут удалены все локальные правки и их история. Сохранённые версии останутся.'
              : 'останутся только применённые изменения.'}
          </p>
        </Confirm>
      )}
    </section>
  );
}
