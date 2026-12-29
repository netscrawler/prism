import { useQueryClient, useMutation, useIsMutating } from '@tanstack/react-query';
import { Actions, Tabs } from './Navigation';
import { Suspense, useState, useContext, useLayoutEffect, type ComponentType } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import { type DatasetDetail, fieldSummary, type readError } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { datasetDraftId, linkTo, UnsavedResourceContext } from '../../../shared/routes';

import styles from '../../../shared/ui/Resource.module.css';
import { empty, loadDraft, publish, refresh, save, type Document } from '../api/draft';
import { type WorkspaceProps } from './Datasets';
import { refreshIssue } from '../model/refresh';
import { RefreshSettings } from './RefreshSettings';
import css from './Datasets.module.css';

type Props = {
  id?: string;
  publishedMaterialized?: boolean;
  Workspace: ComponentType<WorkspaceProps>;
};
type Snapshot = { doc: Document; etag?: string };
type Write = ReturnType<typeof save> | ReturnType<typeof publish>;
type Local = { base: Snapshot; doc: Document; parameters: boolean; request?: Write };

export function DraftEditor(props: Props) {
  const { id } = props;
  const { pathname } = useLocation();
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
        {(denied || query.error) &&
          props.publishedMaterialized &&
          pathname.endsWith('/refresh') && <ManualRefresh id={id} />}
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

function Form({ id, publishedMaterialized, Workspace, initial }: Props & { initial: Snapshot }) {
  const { pathname, state } = useLocation();
  const navigate = useNavigate();
  const { version } = useSessionState();
  const client = useQueryClient();
  const entry = ['dataset-input', version, id];
  const [saved] = useState(() => client.getQueryData<Local>(entry));
  const [base, setBase] = useState(saved?.base ?? initial);
  const [doc, setDoc] = useState(saved?.doc ?? initial.doc);
  const [tab, setTab] = useState(saved?.parameters ?? false);
  const settings = pathname.endsWith('/refresh');
  const parameters = id ? pathname.endsWith('/parameters') : tab;
  const [request, setRequest] = useState<Write | undefined>(saved?.request);
  const pending = !!request;
  const [publication, setPublication] = useState<number>();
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
    if (target !== pathname && (!id || datasetDraftId(target) !== id)) return;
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
        if ('version' in result) {
          setPublication(result.version);
          client.setQueryData<DatasetDetail>(
            ['dataset', version, id],
            (item) =>
              item && {
                ...item,
                published: true,
                published_materialized: JSON.parse(doc.text).materialization ? true : undefined,
              },
          );
        }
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
  }, [request, doc, navigate, state, client, version, id]);
  function saveDraft() {
    const issue = refreshIssue(doc.text);
    if (issue) {
      setFailure(issue);
      return;
    }
    submit(save(doc, id, base.etag));
  }
  function submit(write: Write) {
    setNotice('');
    setFailure('');
    setRequest(write);
  }
  return (
    <>
      <Actions>
        <button disabled={pending || !dirty} onClick={saveDraft}>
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
      {settings && id && publishedMaterialized && <ManualRefresh key={publication} id={id} />}
      <div inert={pending} className={css.workspace}>
        {!parameters && !settings && (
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
        {settings ? (
          <RefreshSettings text={doc.text} onCommit={(text) => update({ text })} />
        ) : (
          <Suspense fallback={<p role="status">Загружаем редактор…</p>}>
            <Workspace
              text={doc.text}
              parameters={parameters}
              onCommit={(text) => update({ text })}
            />
          </Suspense>
        )}
      </div>
    </>
  );
}

function ManualRefresh({ id }: { id: string }) {
  const { version } = useSessionState();
  const mutationKey = ['dataset-refresh', version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  const run = useMutation({ mutationKey, mutationFn: () => refresh(id), retry: false });
  return (
    <div className={styles.filters}>
      <button disabled={pending} onClick={() => run.mutate()}>
        Обновить опубликованные данные
      </button>
      {pending && <p role="status">Обновляем все таблицы и комбинации параметров…</p>}
      {run.isSuccess && <p role="status">Опубликованные данные обновлены.</p>}
      {run.error && <p role="alert">{run.error.message}</p>}
    </div>
  );
}
