import { useQueryClient } from '@tanstack/react-query';
import { Actions, Tabs } from './Navigation';
import { Suspense, useState, useContext, useLayoutEffect, type ComponentType } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import { fieldSummary, type readError } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { linkTo, UnsavedResourceContext } from '../../../shared/routes';

import styles from '../../../shared/ui/Resource.module.css';
import { empty, loadDraft, publish, save, type Document } from '../api/draft';
import { type WorkspaceProps } from './Datasets';
import css from './Datasets.module.css';

type Props = { id?: string; Workspace: ComponentType<WorkspaceProps> };
type Snapshot = { doc: Document; etag?: string };
type Write = ReturnType<typeof save> | ReturnType<typeof publish>;
type Local = { base: Snapshot; doc: Document; parameters: boolean; request?: Write };

export function DraftEditor(props: Props) {
  const { id } = props;
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/datasets/' + id + '/draft';
  const denied = state.failure?.path === path;
  const query = useSourceQuery(['dataset-draft', version, id], !!id && !denied, (signal) =>
    loadDraft(id!, signal),
  );
  if (id && (denied || query.error || !query.data))
    return (
      <>
        <Actions />
        <Tabs id={id} />
        {denied ? (
          <button onClick={() => clearFailure(path)}>Повторить загрузку черновика</button>
        ) : query.error ? (
          <p role="alert">
            {query.error.message}{' '}
            <button onClick={() => void query.refetch()}>Повторить загрузку</button>
          </p>
        ) : (
          <p role="status">Загружаем черновик…</p>
        )}
      </>
    );
  return <Form {...props} initial={query.data ?? { doc: empty }} />;
}

function Form({ id, Workspace, initial }: Props & { initial: Snapshot }) {
  const { pathname, state } = useLocation();
  const navigate = useNavigate();
  const { version } = useSessionState();
  const client = useQueryClient();
  const entry = ['dataset-input', version, id];
  const [saved] = useState(() => client.getQueryData<Local>(entry));
  const [base, setBase] = useState(saved?.base ?? initial);
  const [doc, setDoc] = useState(saved?.doc ?? initial.doc);
  const [tab, setTab] = useState(saved?.parameters ?? false);
  const parameters = id ? pathname.endsWith('/parameters') : tab;
  const [request, setRequest] = useState<Write | undefined>(saved?.request);
  const pending = !!request;
  const [notice, setNotice] = useState('');
  const [failure, setFailure] = useState('');

  const dirty =
    doc.text !== base.doc.text ||
    doc.name !== base.doc.name ||
    doc.description !== base.doc.description;
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    client.removeQueries({ queryKey: ['dataset-input', version] });
  }, [client, version]);
  useBeforeSessionCheck(() => {
    const target = window.location.pathname;
    if (
      target !== pathname &&
      (!id ||
        (target !== linkTo('/datasets/:id/edit', { id }) &&
          target !== linkTo('/datasets/:id/parameters', { id })))
    )
      return;
    if (dirty || !id || request) client.setQueryData(entry, { base, doc, parameters, request });
  });
  useLayoutEffect(() => {
    setResource(dirty ? 'набора данных' : '');
    return () => setResource('');
  }, [dirty, setResource]);
  function update(fields: Partial<Document>) {
    setDoc({ ...doc, ...fields });
    setNotice('');
    setFailure('');
  }
  // При перепроверке сессии форма размонтируется. Продолжаем тот же запрос без повторной записи.
  useLayoutEffect(() => {
    if (!request) return;
    let active = true;
    void request.then(
      (result) => {
        if (!active) return;
        if ('id' in result && result.id) {
          void navigate(linkTo('/datasets/:id/edit', { id: result.id }), {
            replace: true,
            state: { ...state, created: true },
          });
          return;
        }
        setBase({ doc, etag: result.etag });
        setNotice(
          'version' in result
            ? 'Опубликована версия ' + result.version + '.'
            : 'Черновик сохранён.',
        );
        setRequest(undefined);
      },
      (issue: ReturnType<typeof readError>) => {
        if (!active) return;
        setFailure([issue.message, ...(issue.fields ?? []).map(fieldSummary)].join(' '));
        setRequest(undefined);
      },
    );
    return () => {
      active = false;
    };
  }, [request, doc, navigate, state]);
  function submit(write: Write) {
    setNotice('');
    setFailure('');
    setRequest(write);
  }
  return (
    <>
      <Actions>
        <button disabled={pending || !dirty} onClick={() => submit(save(doc, id, base.etag))}>
          Сохранить черновик
        </button>
        <button
          className={styles.create}
          disabled={pending || dirty || !base.etag}
          onClick={() => id && base.etag && submit(publish(id, base.etag))}
        >
          Опубликовать
        </button>
      </Actions>
      {id ? (
        <Tabs id={id} />
      ) : (
        <nav className={css.tabs} aria-label="Разделы набора данных">
          <button aria-pressed={!parameters} onClick={() => setTab(false)}>
            Редактор
          </button>
          <button aria-pressed={parameters} onClick={() => setTab(true)}>
            Параметры
          </button>
        </nav>
      )}
      {failure && <p role="alert">{failure}</p>}
      {notice && <p role="status">{notice}</p>}
      <div inert={pending} className={css.workspace}>
        {!parameters && (
          <div className={styles.filters}>
            <label>
              Название набора
              <input value={doc.name} onChange={(e) => update({ name: e.target.value })} />
            </label>
            <label>
              Описание
              <input
                value={doc.description}
                onChange={(e) => update({ description: e.target.value })}
              />
            </label>
          </div>
        )}
        <Suspense fallback={<p role="status">Загружаем редактор…</p>}>
          <Workspace
            text={doc.text}
            parameters={parameters}
            onCommit={(text) => update({ text })}
          />
        </Suspense>
      </div>
    </>
  );
}
