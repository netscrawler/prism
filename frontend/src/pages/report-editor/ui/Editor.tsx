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
import { Link } from 'react-router';
import {
  applyEdit,
  dirty,
  inspect,
  locate,
  useDraft,
  type Draft,
} from '../../../entities/report-draft';
import { useSessionState } from '../../../entities/session';
import { linkTo } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { RequestId } from '../../../shared/ui/RequestId';
import { useSave } from '../model/useSave';
import { SavedRun } from './SavedRun';
import { Save } from './Save';
import { usePreview } from '../model/usePreview';
import styles from './Editor.module.css';

const Settings = lazy(() => import('./Settings'));
const Graph = lazy(() => import('./Graph'));
const Json = lazy(() => import('./Json'));
type Focus =
  | { id: string; param?: string; line: number; column: number }
  | { field: string }
  | { offset: number; length: number };

export function Editor({
  readOnly = false,
  conflict = false,
}: {
  readOnly?: boolean;
  conflict?: boolean;
}) {
  const { version } = useSessionState();
  const { draft, dispatch, saveRequest, handledSaveRequest } = useDraft();
  const [run, setRun] = useState<{
    mode: 'manual' | 'test';
    base: Draft['base'];
    version: number;
  }>();
  const saved = useMemo(() => draft?.base.id && inspect(draft.base.text), [draft?.base]);
  const [review, setReview] = useState<Draft>();
  const { comment, setComment, saving, checking, check, current, late } = useSave(draft, version);

  const preview = usePreview(draft?.base, version);
  const [view, setView] = useState(draft?.text !== draft?.buffer ? 'json' : 'properties');
  const [selectedNode, selectNode] = useState('');
  const json = view === 'json';
  const [confirm, setConfirm] = useState<'buffer' | 'reset'>();
  const [problem, setProblem] = useState('');
  const [focus, setFocus] = useState<Focus>();
  const group = useRef('');
  const form = useRef<HTMLDivElement>(null);
  const values = useMemo(() => draft && inspect(draft.text), [draft?.text]);
  const pending = draft?.text !== draft?.buffer;
  const archived = readOnly || draft?.base.archived;
  const failure = current?.failure;
  const creating = saving && !draft?.base.id;
  const canUndo = !creating && !pending && !archived && !!draft?.past.length;
  const canRedo = !creating && !pending && !archived && !!draft?.future.length;

  const canSave = !!draft && !archived && !pending && !checking && !conflict && dirty(draft);
  useEffect(() => {
    if (!saveRequest) return;
    handledSaveRequest();
    if (canSave) setReview(draft);
  }, [saveRequest, handledSaveRequest, canSave, draft]);
  useEffect(() => {
    if (focus && 'field' in focus && (focus.field === 'name' || focus.field === 'title'))
      form.current?.querySelector<HTMLInputElement>(`[name="${focus.field}"]`)?.focus();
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
  const property = (key: 'name' | 'title', label: string) => {
    const issue = failure?.fields.find(
      ({ path, field }) => path === '/' + key || path === '/dsl/' + key || field === key,
    );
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
            aria-describedby={issue ? 'error-' + key : undefined}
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
        {issue && (
          <p className={styles.error} id={'error-' + key}>
            {issue.message || issue.code}
          </p>
        )}
      </div>
    );
  };

  function apply() {
    try {
      const next = inspect(buffer);
      if (base.id && next.name !== inspect(base.text).name)
        throw new Error('Имя созданного отчёта менять нельзя.');
      dispatch({ type: 'commit', text: buffer });
      setProblem('');
    } catch (error) {
      setProblem(error instanceof Error ? error.message : 'Не удалось применить JSON.');
    }
  }

  function reveal(path: string, message = '') {
    const code = /^(?:\/dsl)?\/nodes\/(\d+)\/properties\/(sql|script|query|params\/([^/]+))$/.exec(
      path,
    );
    const position = /(?:line|строка)\s+(\d+)(?:[:, ]+(?:column|столбец)?\s*(\d+))?/i.exec(message);
    if (code && position && !pending && window.matchMedia('(min-width:1280px)').matches) {
      const node = JSON.parse(text).nodes?.[Number(code[1])];
      const param = code[3]?.replaceAll('~1', '/').replaceAll('~0', '~');
      const value =
        param === undefined ? node?.properties?.[code[2]!] : node?.properties?.params?.[param];
      if (typeof value === 'string' && (code[2] !== 'query' || node.component === 'src.postgres')) {
        setView('graph');
        selectNode(node.id);
        setFocus({
          id: node.id,
          param,
          line: Number(position[1]),
          column: Number(position[2] ?? 1),
        });
        return;
      }
    }
    const field = path.replace(/^(?:\/dsl)?\//, '');
    if (field === 'name' || field === 'title') {
      setView('properties');
      setFocus({ field });
    } else if (
      /^(active|evaluation|uses_period|default_period|dedup|parameters|live|history|recipients|crons)(\/|$)/.test(
        field,
      )
    ) {
      setView('properties');
      setFocus({ field: '/' + field });
    } else {
      setView('json');
      setFocus(locate(text, path) ?? { offset: 0, length: 0 });
    }
  }

  return (
    <section className={styles.editor} aria-label="Редактор отчёта">
      <header>
        <div className={styles.status}>
          <h2>{title}</h2>
          <span>
            {base.id
              ? `Версия ${base.version} · Ревизия ${base.revision}`
              : 'Не записан · Доступ закрыт'}
          </span>
          {archived && <span>Архив · Только чтение</span>}
          {dirty(draft) ? (
            <span className={styles.changed}>
              <FilePenLine size={14} aria-hidden />{' '}
              {pending ? 'JSON не применён' : 'Несохранённые изменения'}
            </span>
          ) : (
            !archived && base.id && <span>Без изменений</span>
          )}
          {saved && !archived && (
            <div className={styles.runActions}>
              {!saved.active && (
                <span id="inactive-report">Отчёт выключен. Доступен только тест.</span>
              )}
              <button
                disabled={conflict || saving}
                onClick={() => setRun({ mode: 'test', base, version })}
              >
                Тестовый запуск
              </button>
              <button
                aria-describedby={saved.active ? undefined : 'inactive-report'}
                disabled={conflict || saving || !saved.active}
                onClick={() => setRun({ mode: 'manual', base, version })}
              >
                Запустить с рассылкой
              </button>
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
                <Link to={linkTo('/reports/:id', { id: base.id })}>Опубликованный отчёт</Link>
                <Link to={linkTo('/reports/:id/versions', { id: base.id })}>История версий</Link>
                <Link to={linkTo('/reports/:id/access', { id: base.id })}>Доступ</Link>
              </>
            )}
            <Link to="/runs">
              <History size={15} aria-hidden />
              Журнал
            </Link>
          </div>
          {!archived && (
            <div className={styles.actions}>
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
                Сбросить
              </button>
              {pending && json && (
                <>
                  <button onClick={() => setConfirm('buffer')}>Отбросить ввод</button>
                  <button className={styles.primary} disabled={creating} onClick={apply}>
                    Применить
                  </button>
                </>
              )}
              <button
                className={pending || dirty(draft) ? undefined : styles.primary}
                disabled={checking || pending}
                onClick={() => void check(draft)}
              >
                <Check size={15} aria-hidden />
                {checking && !saving ? 'Проверяем…' : 'Проверить'}
              </button>
              <button
                className={!pending && dirty(draft) ? styles.primary : undefined}
                disabled={!canSave}
                onClick={() => setReview(draft)}
              >
                <SaveIcon size={15} aria-hidden />
                {saving ? 'Сохраняем…' : 'Сохранить'}
              </button>
            </div>
          )}
        </div>
      </header>
      {run && run.base === base && run.version === version && base.id && !archived && !conflict && (
        <SavedRun draft={draft} id={base.id} mode={run.mode} onCancel={() => setRun(undefined)} />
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
            <>
              Не удалось сохранить предыдущую правку. {late.failure.message}{' '}
              {late.failure.requestId && <RequestId requestId={late.failure.requestId} />}
            </>
          ) : (
            'За время проверки отчёт изменился. Подтвердите запись снова.'
          )}
        </div>
      )}
      <div role="status">
        {current && !failure && (
          <p className={styles.success}>
            <Check size={15} aria-hidden /> Проверка пройдена
          </p>
        )}
        {failure && (
          <p className={styles.error}>
            <CircleAlert size={15} aria-hidden /> {failure.message}{' '}
            {failure.truncated && 'Показаны первые 100 ошибок. Исправьте их и повторите проверку.'}
          </p>
        )}
      </div>
      {failure?.requestId && <RequestId requestId={failure.requestId} />}
      {!!failure?.fields.length && (
        <ol className={styles.issues}>
          {failure.fields.map(({ field, path, code, message }, i) => (
            <li key={i}>
              <button onClick={() => reveal(path ?? field ?? '', message)}>
                <code>{path || field || '/'}</code>
                <span id={'issue-' + i}>{message || code}</span>
              </button>
            </li>
          ))}
        </ol>
      )}
      {pending && !json && (
        <p role="status">
          Показаны последние применённые свойства. Неприменённый текст доступен в JSON.
        </p>
      )}
      {json ? (
        <Suspense fallback={<p role="status">Загружаем редактор…</p>}>
          <Json
            value={buffer}
            readOnly={!!archived}
            selection={focus && 'offset' in focus ? focus : undefined}
            onChange={(value: string) => {
              setProblem('');
              setFocus(undefined);
              dispatch({ type: 'buffer', text: value });
            }}
          />
        </Suspense>
      ) : view === 'graph' || view === 'layout' ? (
        <Suspense fallback={<p role="status">Загружаем схему…</p>}>
          <Graph
            preview={preview}
            edit={edit}
            showLayout={view === 'layout'}
            selection={selectedNode}
            select={selectNode}
            text={text}
            readOnly={!!archived || pending}
            target={current && focus && 'id' in focus ? focus : undefined}
            onCommit={(text, group) => dispatch({ type: 'commit', text, group })}
          />
        </Suspense>
      ) : (
        <div className={styles.form} ref={form}>
          <div className={styles.row}>
            {property('name', 'Имя')}
            {property('title', 'Заголовок')}
          </div>
          <Suspense fallback={<p role="status">Загружаем свойства…</p>}>
            <Settings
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
              onMissing={(path) => {
                setView('json');
                setFocus(locate(text, path) ?? { offset: 0, length: 0 });
              }}
              onCommit={(text, group) => dispatch({ type: 'commit', text, group })}
            />
          </Suspense>
          {!values.nodeCount && !archived && <p>Добавьте источник данных на вкладке «Схема».</p>}
        </div>
      )}
      {problem && pending && (
        <p className={styles.error} role="alert">
          <CircleAlert size={15} aria-hidden /> {problem}
        </p>
      )}
      {confirm && (
        <Confirm
          title={confirm === 'reset' ? 'Сбросить изменения отчёта?' : 'Отбросить ввод в JSON?'}
          action={confirm === 'reset' ? 'Сбросить' : 'Отбросить'}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            dispatch(confirm === 'reset' ? { type: 'reset' } : { type: 'buffer', text });
            setConfirm(undefined);
            setProblem('');
            setFocus(undefined);
          }}
        >
          <p>
            В отчёте «{title}»{' '}
            {confirm === 'reset'
              ? 'будут удалены все локальные правки и история.'
              : 'останутся только применённые изменения.'}
          </p>
        </Confirm>
      )}
    </section>
  );
}
