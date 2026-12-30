import { useIsMutating, useQueryClient } from '@tanstack/react-query';
import { ChevronRight } from 'lucide-react';
import { useContext, useEffect, useLayoutEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, useLocation } from 'react-router';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import { previewDashboard, readError, type DashboardDraft } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { UnsavedResourceContext, usePageError } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { loadDraft, saveDraft } from '../api/draft';
import { Conflict } from './Conflict';
import { Actions } from './Actions';
import { editGraph, serializeLayout } from '../model/serialize';
import { Data } from './Data';
import { createVariableEditor } from '../model/variableScope';
import { Variables } from './Variables';
import css from './Grid.module.css';
import { GridEditor } from './GridEditor';

type Snapshot = Awaited<ReturnType<typeof loadDraft>>;
type Local = {
  manual?: boolean;
  raw?: string;
  tab: string;
  selected: string;
  invalid?: { text: string; message: string };
  actions: boolean;
  base: Snapshot;
  doc: DashboardDraft;
  request?: { sent: DashboardDraft; result: Promise<Snapshot> };
  failure?: Error;
};
const conflict = 'Черновик изменён другим автором. Ваши правки остались в редакторе.';

export function Editor({ id, trail }: { id: string; trail: HTMLSpanElement | null }) {
  const { version, state, clearFailure } = useSessionState();
  const { state: location } = useLocation();
  const [epoch, setEpoch] = useState(0);
  const path = '/api/v1/dashboards/' + id;
  const denied = state.failure?.path.startsWith(path) && state.failure.code !== 'csrf_failed';
  const query = useSourceQuery(['dashboard-draft', version, id, epoch], !denied, (signal) =>
    loadDraft(id, signal),
  );
  usePageError(query.error, denied);
  const back = (
    <Link to="/dashboards" state={location}>
      К дашбордам
    </Link>
  );
  if (denied || query.error || !query.data || query.isFetching)
    return (
      <>
        <ActionBar>{back}</ActionBar>
        {denied ? (
          <button onClick={() => clearFailure(state.failure!.path)}>Повторить загрузку</button>
        ) : query.error ? (
          <Failure error={query.error} retry={() => query.refetch()} />
        ) : (
          <p role="status">Загружаем черновик…</p>
        )}
      </>
    );
  return (
    <section className={styles.page}>
      <Form
        trail={trail}
        key={epoch}
        id={id}
        initial={query.data}
        reload={() => setEpoch((n) => n + 1)}
        back={back}
      />
    </section>
  );
}

function Form({
  trail,
  id,
  initial,
  reload,
  back,
}: {
  id: string;
  trail: HTMLSpanElement | null;
  initial: Snapshot;
  reload: () => void;
  back: React.ReactNode;
}) {
  const { version } = useSessionState();
  const client = useQueryClient();
  const entry = ['dashboard-input', version, id];
  const [saved] = useState(() => client.getQueryData<Local>(entry));
  const restore = saved && (saved.doc !== saved.base.doc || saved.invalid) ? saved : undefined;
  const [base, setBase] = useState(restore?.base ?? initial);
  const [doc, setDoc] = useState(restore?.doc ?? initial.doc);
  const [variableEditor] = useState(createVariableEditor);
  const [request, setRequest] = useState(saved?.request);
  const [failure, setFailure] = useState(restore?.failure);
  const [actions, setActions] = useState(saved?.actions ?? false);
  const busy = useIsMutating({ mutationKey: ['dashboard-command', id] }) > 0;
  const [manual, setManual] = useState(saved?.manual);
  const [confirm, setConfirm] = useState(false);
  const [checking, setChecking] = useState(false);
  const [tab, setTab] = useState(saved?.tab ?? 'Макет');
  const [selection, select] = useState(saved?.selected ?? '');
  const selected = doc.definition.panels.some((p) => p.id === selection) ? selection : '';
  const [invalid, setInvalid] = useState<Local['invalid']>(saved?.invalid);
  const [raw, setRaw] = useState(restore?.raw ?? base.raw);
  const dirty = doc !== base.doc || !!invalid;
  const [resource, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    client.removeQueries({ queryKey: ['dashboard-input', version] });
  }, [client, version]);
  useBeforeSessionCheck(() => {
    if (dirty || actions || tab !== 'Макет')
      client.setQueryData(entry, {
        base,
        doc,
        request,
        failure,
        actions,
        manual,
        raw,
        tab,
        selected,
        invalid,
      });
  });
  useLayoutEffect(() => {
    if (!dirty) return;
    setResource('дашборда');
    return () => setResource('');
  }, [dirty, setResource]);

  useEffect(() => {
    if (!dirty || invalid || request || failure || manual) return;
    const timer = setTimeout(
      () => setRequest({ sent: doc, result: saveDraft(id, { ...base, raw }, doc) }),
      600,
    );
    return () => clearTimeout(timer);
  }, [id, base, doc, dirty, request, failure, manual, raw, invalid]);
  useEffect(() => {
    if (!request) return;
    let active = true;
    void request.result.then(
      (next) => {
        if (!active) return;
        setManual(undefined);
        setBase(next);
        setRequest(undefined);
      },
      (error: Error) => {
        if (!active) return;
        const invalid = 'status' in error && (error.status === 400 || error.status === 422);
        if (!invalid || request.sent === doc) setFailure(error);
        setRequest(undefined);
      },
    );
    return () => {
      active = false;
    };
  }, [request, doc]);

  const preview = useSourceQuery(
    ['dashboard-preview', version, id, base.etag],
    checking && !dirty && !actions,
    async (signal) => {
      const result = await previewDashboard({ path: { id }, body: {}, signal });
      if (!result.data) throw readError(result);
      if (result.response?.headers.get('ETag') !== base.etag)
        throw Object.assign(new Error(conflict), { status: 409 });
      return result.data;
    },
  );
  const stale =
    failure && 'status' in failure && (failure.status === 409 || failure.status === 428);
  const fresh = useSourceQuery(['dashboard-conflict', version, id, base.etag], !!stale, (signal) =>
    loadDraft(id, signal),
  );
  const error = fresh.error ?? failure ?? preview.error;
  const status = error && 'status' in error ? error.status : undefined;
  const csrf = error && 'code' in error && error.code === 'csrf_failed';
  if ((status === 403 && !csrf) || status === 404)
    return (
      <>
        <ActionBar>{back}</ActionBar>
        <Failure error={error!} retry={reload} />
      </>
    );
  function update(next: DashboardDraft) {
    setDoc(next);
    if (status === 422 || status === 400) setFailure(undefined);
  }
  function retry() {
    if (fresh.error) void fresh.refetch();
    else if (failure) setFailure(undefined);
    else void preview.refetch();
  }
  const versions = initial.level === 'manage' ? 'Версии и доступ' : 'Версии';
  const saveStatus = dirty ? 'Есть несохранённые изменения' : 'Черновик сохранён';
  return (
    <>
      {trail &&
        createPortal(
          <>
            Дашборды <ChevronRight size={13} aria-hidden /> {doc.name}
          </>,
          trail,
        )}
      <ActionBar>
        {back}
        {!actions && (
          <>
            <span role="status">{request ? 'Сохраняем…' : saveStatus}</span>
            <button
              disabled={busy || dirty || preview.isFetching || status === 409}
              className={styles.create}
              onClick={() => {
                setTab('Макет');
                return checking ? void preview.refetch() : setChecking(true);
              }}
            >
              Предпросмотр
            </button>
          </>
        )}
        <button
          disabled={busy || dirty || !!(actions && resource) || status === 409}
          onClick={() => {
            setTab('Макет');
            setActions(!actions);
          }}
        >
          {actions ? 'К макету' : versions}
        </button>
      </ActionBar>
      {error && (
        <>
          {!fresh.error && (stale || status === 409) ? (
            <p role="alert">
              {dirty ? conflict : 'Черновик изменён другим автором. Загрузите актуальную версию.'}
            </p>
          ) : (
            <Failure error={error} retry={retry} />
          )}
          <button onClick={() => (dirty ? setConfirm(true) : reload())}>Перечитать черновик</button>
        </>
      )}
      {stale && !invalid && fresh.data && (
        <Conflict
          base={base}
          original={raw}
          doc={doc}
          fresh={fresh.data}
          transfer={(raw) => {
            setBase(fresh.data!);
            setDoc(JSON.parse(raw));
            setManual(true);
            setRaw(raw);
            setFailure(undefined);
            setChecking(false);
          }}
        />
      )}
      {manual && (
        <button
          disabled={!!invalid || !!request || !!failure}
          onClick={() => setRequest({ sent: doc, result: saveDraft(id, { ...base, raw }, doc) })}
        >
          Сохранить перенесённые правки
        </button>
      )}
      {confirm && (
        <Confirm
          title="Перечитать черновик?"
          action="Отбросить правки"
          onCancel={() => setConfirm(false)}
          onConfirm={reload}
        >
          Несохранённые изменения будут потеряны.
        </Confirm>
      )}
      {actions ? (
        <Actions raw={base.raw} id={id} level={initial.level} etag={base.etag} reload={reload} />
      ) : (
        <div inert={busy}>
          <div className={css.pages}>
            {['Макет', 'Данные', 'Переменные'].map((name) => (
              <button
                key={name}
                disabled={!!invalid}
                aria-pressed={tab === name}
                onClick={() => setTab(name)}
              >
                {name}
              </button>
            ))}
          </div>
          {preview.isFetching && <p role="status">Проверяем черновик…</p>}
          {tab === 'Данные' ? (
            <Data
              id={id}
              base={dirty ? undefined : base}
              reload={reload}
              doc={doc}
              raw={raw}
              selected={selected}
              select={select}
              invalid={invalid}
              update={update}
              change={(text) => {
                try {
                  const next = editGraph(doc, raw, selected, text);
                  setInvalid(undefined);
                  setRaw(next.raw);
                  update(next.doc);
                } catch (error) {
                  setInvalid({
                    text,
                    message: error instanceof Error ? error.message : 'Проверьте JSON графа.',
                  });
                }
              }}
            />
          ) : tab === 'Переменные' ? (
            <Variables
              edit={variableEditor.edit}
              definition={doc.definition}
              change={(definition) => update({ ...doc, definition })}
            />
          ) : (
            <>
              <div className={styles.filters}>
                <label>
                  Название дашборда
                  <input
                    required
                    value={doc.name}
                    onChange={(e) => update({ ...doc, name: e.target.value })}
                  />
                </label>
                <label>
                  Описание
                  <input
                    value={doc.description ?? ''}
                    onChange={(e) => update({ ...doc, description: e.target.value })}
                  />
                </label>
              </div>
              <GridEditor
                dashboard={id}
                etag={base.etag}
                raw={raw}
                reload={reload}
                saved={!dirty && !error}
                definition={doc.definition}
                change={(definition, graph) => {
                  variableEditor.prune(definition);
                  const next = { ...doc, definition };
                  if (graph) setRaw(serializeLayout(next, raw, graph));
                  update(next);
                }}
                preview={dirty || preview.isFetching || error ? undefined : preview.data}
              />
            </>
          )}
        </div>
      )}
    </>
  );
}
