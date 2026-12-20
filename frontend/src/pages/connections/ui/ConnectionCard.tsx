import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, CircleAlert, LoaderCircle, Trash2 } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { useSessionState } from '../../../entities/session';
import type {
  Connection,
  ConnectionCheckResult,
  ConnectionInputWritable,
} from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { Reports } from '../../../shared/ui/Reports';
import { RequestId } from '../../../shared/ui/RequestId';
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

export function ConnectionCard({ id, admin }: { id: string; admin: boolean }) {
  const { version, state: session } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigate = useNavigate();
  const client = useQueryClient();
  const create = id === 'new';
  const mounted = useRef<HTMLDivElement>(null);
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
    staleTime: Infinity,
  });
  const found = lookup.data?.items.find((row) => row.name === unknown?.name);
  const detailKey = ['connection', version, id];
  const [created, setCreated] = useState(!!state?.created);
  const [saved, setSaved] = useState<Connection>();
  const [before, setBefore] = useState<Target>();
  const pauseKey = ['connection-check-pause', version];
  const [until, setUntil] = useState(() => client.getQueryData<number>(pauseKey) ?? 0);
  useEffect(() => {
    if (!until) return;
    const timer = setTimeout(() => setUntil(0), Math.max(0, until - Date.now()));
    return () => clearTimeout(timer);
  }, [until]);

  const detail = useQuery({
    queryKey: detailKey,
    queryFn: ({ signal }) => readConnection(id, signal),
    enabled: active && !create,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  });
  const dictionaries = useQuery({
    queryKey: ['connection-dictionaries', version],
    queryFn: ({ signal }) => readDictionaries(signal),
    enabled: admin,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  });
  const target = detail.data;
  const connection = target?.connection;
  const error = detail.error ?? dictionaries.error ?? lookup.error;
  const pending = busy || detail.isFetching || dictionaries.isFetching || lookup.isFetching;
  const blocked = !!before || !!error;
  const back = () =>
    state?.fromConnections ? navigate(-1) : navigate('/connections', { replace: true });

  async function submit(action: 'check' | 'save' | 'delete', body?: ConnectionInputWritable) {
    if (!admin || pending || (action === 'check' ? until : blocked)) return;
    setBusy(true);
    setUnknown(undefined);
    setFailure(undefined);
    setCreated(false);
    setChecked(undefined);
    setSaved(undefined);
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
      if (!updated) void back();
      else if (create)
        void navigate(linkTo('/connections/:id', { id: updated.id }), {
          replace: true,
          state: { fromConnections: state?.fromConnections, created: true },
        });
      else {
        setSaved(updated);
        // После PUT форма должна открыться только на заново прочитанной ревизии.
        await client.resetQueries({ queryKey: detailKey });
      }
    } catch (reason) {
      if (!mounted.current) return;
      const problem = reason as Failure;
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
        setBefore(target);
        await client.invalidateQueries({ queryKey: detailKey });
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <div ref={mounted}>
      <header className={styles.row}>
        <button onClick={() => void back()}>
          <ArrowLeft size={15} aria-hidden />К списку подключений
        </button>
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
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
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
      {(create || connection) && (
        <div className={styles.columns}>
          <section>
            {!admin && <p>Только чтение. Изменять и проверять подключения может администратор.</p>}
            {connection && (!admin || dictionaries.error) && <Properties connection={connection} />}
            {before && connection && !detail.error && !detail.isFetching && (
              <div className={styles.conflict}>
                <h3>Сравните изменения</h3>
                <p>Было · Ревизия {before.connection.revision}</p>
                <Properties connection={before.connection} />
                <p>На сервере · Ревизия {connection.revision}</p>
                <Properties connection={connection} />
                <p>
                  Перенесите нужные значения в форму. При сохранении все открытые свойства
                  заменятся.
                </p>
                <button
                  onClick={() => {
                    setBefore(undefined);
                    setFailure(undefined);
                  }}
                >
                  Применить к новой ревизии
                </button>
              </div>
            )}
            {(admin || !active) && dictionaries.data && (
              <ConnectionForm
                connection={connection}
                dictionaries={dictionaries.data}
                busy={!active || pending}
                fields={failure?.fields ?? []}
                disableCheck={!!until}
                disableSave={blocked}
                onChange={() => {
                  setChecked(undefined);
                  setSaved(undefined);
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
              <>
                <p role="status" className={styles.success}>
                  Подключение сохранено.
                </p>
                {saved.affected_reports && (
                  <>
                    <h3>Затронутые отчёты</h3>
                    <Reports reports={saved.affected_reports} />
                  </>
                )}
              </>
            ) : (
              created && <p role="status">Подключение создано.</p>
            )}
          </section>
          <aside>
            {admin && (
              <>
                <h3>Проверка подключения</h3>
                <p>Без сохранения. Таймаут 10 секунд, до 10 проверок в минуту на учётную запись.</p>
                {!!until && <p>Обе проверки временно недоступны.</p>}
                {connection && (
                  <button disabled={pending || !!until} onClick={() => void submit('check')}>
                    Проверить сохранённое
                  </button>
                )}
              </>
            )}
            {connection && (
              <>
                <h3>Использование</h3>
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
                {admin && (
                  <>
                    <p className={styles.warning}>
                      После изменения подключения запуски с прежней ревизией могут завершиться
                      ошибкой <code>dependency_changed</code>.
                    </p>
                    <button
                      disabled={pending || blocked}
                      className={styles.delete}
                      onClick={() => setConfirm(true)}
                    >
                      <Trash2 size={15} aria-hidden />
                      Удалить
                    </button>
                  </>
                )}
                {admin && confirm && (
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
                    Используемое подключение удалить нельзя.
                  </Confirm>
                )}
              </>
            )}
          </aside>
        </div>
      )}
    </div>
  );
}
