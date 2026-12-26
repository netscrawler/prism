import { SourceSettings, useSourceQuery } from '../../../widgets/resource-access';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, Trash2 } from 'lucide-react';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import { Link, useLocation, useNavigate } from 'react-router';
import { useSessionState } from '../../../entities/session';
import {
  isTemporaryReadError,
  type Connection,
  type ConnectionCheckResult,
  type ConnectionInputWritable,
} from '../../../shared/api';
import { linkTo, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { Reports } from '../../../shared/ui/Reports';
import {
  checkConnection,
  readConnection,
  readConnections,
  readDictionaries,
  removeConnection,
  writeConnection,
  type Failure,
} from '../api/connections';
import { kindNames } from '../model/kinds';
import { CheckResult, Properties } from './ConnectionDetails';
import { ConnectionForm } from './ConnectionForm';
import styles from '../../../shared/ui/Resource.module.css';

type Target = Awaited<ReturnType<typeof readConnection>>;

export function ConnectionCard({ id }: { id: string }) {
  const { version, state: session } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigate = useNavigate();
  const client = useQueryClient();
  const create = id === 'new';
  const mounted = useRef<HTMLDivElement>(null);
  const [deleted, setDeleted] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure>();
  const [checked, setChecked] = useState<ConnectionCheckResult>();
  const [unknown, setUnknown] = useState<Pick<Connection, 'name' | 'kind'>>();
  const lookup = useQuery({
    queryKey: ['connection-lookup', version, unknown],
    queryFn: ({ signal }) => readConnections({ q: unknown?.name, kind: unknown?.kind }, signal),
    enabled: active && !!unknown,
    retry: false,
    gcTime: 0,
  });
  const found = lookup.data?.items.find((row) => row.name === unknown?.name);
  const detailKey = ['connection', version, id];
  const [created, setCreated] = useState(!!state?.created);
  const [saved, setSaved] = useState(false);
  const [conflict, setConflict] = useState<Target>();
  const [editing, setEditing] = useState<Target>();
  const [schema, setSchema] = useState<Awaited<ReturnType<typeof readDictionaries>>>();
  const pauseKey = ['connection-check-pause', version];
  const [until, setUntil] = useState(() => client.getQueryData<number>(pauseKey) ?? 0);
  useEffect(() => {
    if (!until) return;
    const timer = setTimeout(() => setUntil(0), Math.max(0, until - Date.now()));
    return () => clearTimeout(timer);
  }, [until]);

  const detail = useSourceQuery(detailKey, active && !create, (signal) =>
    readConnection(id, signal),
  );
  const dictionaries = useSourceQuery(
    ['connection-dictionaries', version],
    active,
    readDictionaries,
  );
  // При сбое проверки сессии кеш очищается, а ввод относится к прежней ревизии.
  const target = detail.data;

  const connection =
    detail.error && !isTemporaryReadError(detail.error)
      ? undefined
      : (target ?? editing)?.connection;
  const formSchema =
    dictionaries.error && !isTemporaryReadError(dictionaries.error)
      ? undefined
      : (dictionaries.data ?? schema);
  useLayoutEffect(() => {
    if (dictionaries.error && !isTemporaryReadError(dictionaries.error)) setSchema(undefined);
  }, [dictionaries.error]);
  const error = detail.error ?? dictionaries.error ?? lookup.error;
  const editable = create || !!connection?.actions.edit;
  const manage = !!connection?.actions.manage;
  const hiddenLink =
    connection?.kind === 'prometheus' &&
    !connection.properties.url &&
    !connection.properties.grafana;
  const revokedLink = hiddenLink && !!(conflict ?? editing)?.connection.properties.grafana;
  const before =
    editable && !revokedLink
      ? (conflict ?? (editing?.etag !== target?.etag ? editing : undefined))
      : undefined;
  useLayoutEffect(() => {
    if (!manage) setConfirm(false);
    if ((!editable || revokedLink) && (target || detail.error)) {
      setEditing(undefined);
      setConflict(undefined);
      setFailure(undefined);
      setSaved(false);
      setChecked(undefined);
    }
  }, [manage, editable, revokedLink, target, detail.error]);
  usePageError(!connection && (detail.error ?? (!formSchema && dictionaries.error)));
  const pending = busy || detail.isFetching || dictionaries.isFetching || lookup.isFetching;
  const blocked = !!before || !!error;
  const back = () =>
    state?.fromConnections ? navigate(-1) : navigate('/connections', { replace: true });

  function resetDetail() {
    setEditing(undefined);
    setConflict(undefined);
    return client.resetQueries({ queryKey: detailKey });
  }

  async function submit(action: 'check' | 'save' | 'delete', body?: ConnectionInputWritable) {
    if (!active || pending || (action === 'check' ? until : blocked)) return;
    setBusy(true);
    setUnknown(undefined);
    setFailure(undefined);
    setCreated(false);
    setChecked(undefined);
    setSaved(false);
    try {
      if (action === 'check') {
        const result = await checkConnection(body ?? id);
        setChecked(result);
        return;
      }
      const updated = body
        ? await writeConnection(body, target)
        : target && (await removeConnection(target));
      if (!mounted.current) return;
      void client.invalidateQueries({ queryKey: ['graph-contracts'] });
      void client.invalidateQueries({ queryKey: ['connections'] });
      if (!updated) {
        // Снять защиту удалённой формы до перехода по истории.
        flushSync(() => setDeleted(true));
        void back();
      } else if (create)
        void navigate(linkTo('/connections/:id', { id: updated.id }), {
          replace: true,
          state: { fromConnections: state?.fromConnections, created: true },
        });
      else {
        setSaved(true);
        await resetDetail();
      }
    } catch (reason) {
      if (!mounted.current) return;
      const problem = reason as Failure;
      if (
        target &&
        (problem.status === 404 || (problem.status === 403 && problem.error !== 'csrf_failed'))
      ) {
        await resetDetail();
        return;
      }
      setFailure(problem);
      if (problem.status === 429 && action === 'check') {
        const deadline = Date.now() + (Number(problem.retryAfter) || 60) * 1000;
        client.setQueryData(pauseKey, deadline);
        setUntil(deadline);
      }
      if (create && body && action === 'save' && (!problem.status || problem.status >= 500)) {
        setUnknown({ name: body.name, kind: body.kind });
      }
      if (
        target &&
        action !== 'check' &&
        (problem.error === 'version_conflict' ||
          problem.status === 428 ||
          !problem.status ||
          problem.status >= 500)
      ) {
        setConflict(target);
        await client.invalidateQueries({ queryKey: detailKey });
      }
    } finally {
      setBusy(false);
    }
  }

  if (deleted) return null;
  return (
    <div ref={mounted} hidden={!!target && detail.isFetching}>
      <SourceSettings
        onReset={resetDetail}
        resource="connection"
        item={connection}
        busy={pending || blocked}
        back={() => void back()}
        heading={
          <>
            <header className={styles.row}>
              <h2>{create ? 'Новое подключение' : connection?.name}</h2>
              {connection && (
                <span>
                  {kindNames[connection.kind]} · Ревизия {connection.revision}
                </span>
              )}
            </header>
            {error && (
              <div role="alert">
                <CircleAlert aria-hidden size={15} /> {error.message}
                <button
                  disabled={pending}
                  onClick={() => {
                    if (lookup.error) void lookup.refetch();
                    if (detail.error) void detail.refetch();
                    if (dictionaries.error) void dictionaries.refetch();
                  }}
                >
                  Повторить загрузку
                </button>
              </div>
            )}
            {pending && (
              <p role="status">
                <LoaderCircle aria-hidden size={15} />{' '}
                {busy ? 'Выполняем запрос…' : 'Загружаем настройки…'}
              </p>
            )}
          </>
        }
      >
        {(create || connection) && (
          <div className={styles.columns}>
            <section>
              {connection && (!editable || dictionaries.error) && (
                <Properties connection={connection} />
              )}
              {connection && !editable && <p>Нет права изменять подключение.</p>}
              {hiddenLink && (
                <p>Связанное подключение недоступно. Для записи выберите другой источник.</p>
              )}
              {editable && formSchema && (
                <ConnectionForm
                  key={hiddenLink ? 'redacted' : 'visible'}
                  connection={before?.connection ?? connection}
                  review={before && target && !error && !pending && active ? target : undefined}
                  onTransfer={() => {
                    setConflict(undefined);
                    setEditing(target);
                    setFailure(undefined);
                    setChecked(undefined);
                  }}
                  dictionaries={formSchema}
                  busy={!active || pending}
                  fields={failure?.fields ?? []}
                  disableCheck={!!until}
                  disableSave={blocked}
                  onChange={(fields) => {
                    setSchema(formSchema);
                    if (!before) setEditing(target);
                    if (failure?.fields.length)
                      setFailure(fields.length ? { ...failure, fields } : undefined);
                    setChecked(undefined);
                    setSaved(false);
                  }}
                  onSubmit={(body, test) => void submit(test ? 'check' : 'save', body)}
                />
              )}
              {failure && <CommandError failure={failure} />}
              {found && (
                <p role="status">
                  Подключение с таким именем и видом существует.{' '}
                  <Link to={linkTo('/connections/:id', { id: found.id })}>Сверить настройки</Link>
                </p>
              )}
              {lookup.data && !found && (
                <p role="status">
                  {lookup.data.total > lookup.data.items.length
                    ? 'Проверьте остальные совпадения в списке.'
                    : 'Подключение не найдено. Проверьте ввод перед повтором.'}
                </p>
              )}
              {checked && <CheckResult result={checked} />}
              {saved ? (
                <p role="status" className={styles.success}>
                  Подключение сохранено.
                </p>
              ) : (
                created && <p role="status">Подключение создано.</p>
              )}
            </section>
            <aside>
              <h3>Проверка подключения</h3>
              <p>Без сохранения. Таймаут 10 секунд, до 10 проверок в минуту на учётную запись.</p>
              {!!until && <p>Обе проверки временно недоступны.</p>}
              {connection && !connection.actions.use && (
                <p>Для проверки сохранённых настроек нужно право использования.</p>
              )}
              {connection?.actions.use && (
                <button disabled={pending || !!until} onClick={() => void submit('check')}>
                  Проверить сохранённое
                </button>
              )}
              {connection && (
                <>
                  <h3>{saved ? 'Затронутые отчёты' : 'Использование'}</h3>
                  <Reports reports={connection.usages} />
                  {!!connection.run_ids?.length && (
                    <>
                      <h3>Незавершённые запуски</h3>
                      {connection.run_ids.map((run) => (
                        <Link key={run} to={linkTo('/runs/:id', { id: run })}>
                          {run}
                        </Link>
                      ))}
                    </>
                  )}
                  <p className={styles.warning}>
                    После изменения подключения запуски с прежней ревизией могут завершиться ошибкой{' '}
                    <code>dependency_changed</code>.
                  </p>
                  {manage && (
                    <button
                      disabled={pending || blocked}
                      className={styles.delete}
                      onClick={() => setConfirm(true)}
                    >
                      <Trash2 size={15} aria-hidden />
                      Удалить
                    </button>
                  )}
                  {manage && active && confirm && (
                    <Confirm
                      title={'Удалить подключение «' + connection.name + '»?'}
                      action="Удалить подключение"
                      onCancel={() => setConfirm(false)}
                      onConfirm={() => {
                        setConfirm(false);
                        void submit('delete');
                      }}
                    >
                      Настройки и учётные данные будут удалены без возможности восстановления.
                      Используемое подключение удалить нельзя. Имя останется занятым.
                    </Confirm>
                  )}
                </>
              )}
            </aside>
          </div>
        )}
      </SourceSettings>
    </div>
  );
}
