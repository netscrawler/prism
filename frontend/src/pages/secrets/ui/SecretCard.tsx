import { SourceSettings, useSourceQuery } from '../../../widgets/resource-access';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, Trash2 } from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { isTemporaryReadError } from '../../../shared/api';
import { linkTo, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { Reports } from '../../../shared/ui/Reports';
import styles from '../../../shared/ui/Resource.module.css';
import {
  findSecret,
  linkedConnections,
  readSecret,
  removeSecret,
  writeSecret,
  type Failure,
  type Target,
} from '../api/secrets';
import type { Input } from '../model/form';
import { SecretForm } from './SecretForm';

export function SecretCard({ id }: { id: string }) {
  const { version, state: session } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigate = useNavigate();
  const navigation = useNavigationType();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const create = id === 'new';
  const [deleted, setDeleted] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure>();
  const [conflict, setConflict] = useState<Target>();
  const [editing, setEditing] = useState<Target>();
  const [unknown, setUnknown] = useState('');
  const [success, setSuccess] = useState(
    navigation === 'REPLACE' && state?.created ? 'Секрет создан.' : '',
  );
  const detailKey = ['secret', version, id];
  const detail = useSourceQuery(detailKey, active && !create, (signal) => readSecret(id, signal));
  const lookup = useQuery({
    queryKey: ['secret-lookup', version, unknown],
    queryFn: ({ signal }) => findSecret(unknown, signal),
    enabled: active && !!unknown,
    retry: false,
    gcTime: 0,
  });
  // При сбое проверки сессии кеш очищается, а ввод относится к прежней ревизии.
  const target = detail.data;

  const secret =
    detail.error && !isTemporaryReadError(detail.error) ? undefined : (target ?? editing)?.secret;
  const connections = useSourceQuery(
    ['secret-connections', version, secret?.id],
    active && !!secret,
    (signal) => linkedConnections(secret!.id, signal),
  );
  const editable = create || !!secret?.actions.edit;
  const manage = !!secret?.actions.manage;
  const before = editable
    ? (conflict ?? (editing?.etag !== target?.etag ? editing : undefined))
    : undefined;
  useLayoutEffect(() => {
    if (!manage) setConfirm(false);
    if (!editable && (target || detail.error)) {
      setEditing(undefined);
      setConflict(undefined);
      setFailure(undefined);
      setSuccess('');
    }
  }, [manage, editable, target, detail.error]);
  usePageError(!secret && detail.error);
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const blocked = !!before || !!error;
  const back = () => (state?.fromSecrets ? navigate(-1) : navigate('/secrets', { replace: true }));

  function refreshReferences() {
    for (const key of ['graph-contracts', 'http-references', 'secrets'])
      void client.invalidateQueries({ queryKey: [key] });
  }

  function resetDetail() {
    setEditing(undefined);
    setConflict(undefined);
    return client.resetQueries({ queryKey: detailKey });
  }

  async function submit(input?: Input) {
    if (!active || !editable || pending || blocked || (!target && !input)) return;
    setBusy(true);
    setUnknown('');
    setFailure(undefined);
    setSuccess('');
    try {
      const updated = input ? await writeSecret(input, target) : await removeSecret(target!);
      refreshReferences();
      if (!mounted.current) return;
      if (!updated) {
        // Снять защиту удалённой формы до перехода по истории.
        flushSync(() => setDeleted(true));
        void back();
      } else if (create)
        void navigate(linkTo('/secrets/:id', { id: updated.id }), {
          replace: true,
          state: { fromSecrets: state?.fromSecrets, created: true },
        });
      else {
        setSuccess('Секрет заменён.');
        await resetDetail();
      }
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      if (uncertain) refreshReferences();
      if (!mounted.current) return;
      if (
        target &&
        (problem.status === 404 || (problem.status === 403 && problem.error !== 'csrf_failed'))
      ) {
        await resetDetail();
        return;
      }
      setFailure(problem);
      if (uncertain && input && 'name' in input) setUnknown(input.name);
      if (target && (uncertain || problem.error === 'version_conflict' || problem.status === 428)) {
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
        resource="secret"
        item={secret}
        busy={pending || blocked}
        back={() => void back()}
        heading={
          <>
            <header className={styles.row}>
              <h2>{create ? 'Новый HTTP-секрет' : secret?.name}</h2>
              {secret && <span>Ревизия {secret.revision}</span>}
            </header>
            {error && (
              <div role="alert">
                <CircleAlert aria-hidden size={15} /> {error.message}
                <button
                  disabled={pending}
                  onClick={() => void (lookup.error ? lookup : detail).refetch()}
                >
                  Повторить загрузку
                </button>
              </div>
            )}
            {pending && (
              <p role="status">
                <LoaderCircle aria-hidden size={15} />{' '}
                {busy ? 'Выполняем запрос…' : 'Загружаем данные…'}
              </p>
            )}
            {success && (
              <p role="status" className={styles.success}>
                {success}
              </p>
            )}
          </>
        }
      >
        {(create || secret) && (
          <div className={styles.columns}>
            <section>
              {secret && (
                <>
                  <dl className={styles.values}>
                    <dt>Хост</dt>
                    <dd>{secret.host}</dd>
                    <dt>Автор изменения</dt>
                    <dd>{secret.updated_by.login}</dd>
                    <dt>Изменён</dt>
                    <dd>
                      <time dateTime={secret.updated_at}>
                        {new Date(secret.updated_at).toLocaleString('ru-RU', {
                          dateStyle: 'short',
                          timeStyle: 'long',
                        })}
                      </time>
                    </dd>
                  </dl>
                  {!editable && <p>Только чтение. Нет права изменять секрет.</p>}
                </>
              )}
              {before && secret && !error && !pending && (
                <div className={styles.conflict}>
                  <h3>Сравните изменения</h3>
                  <p>
                    Было · Ревизия {before.secret.revision} · {before.secret.host}
                  </p>
                  <p>
                    На сервере · Ревизия {secret.revision} · {secret.host}
                  </p>
                  <p>Сверьте хост в форме. Перенос сохранит ваш ввод без отправки на сервер.</p>
                  <button
                    onClick={() => {
                      setConflict(undefined);
                      setEditing(target);
                      setFailure(undefined);
                    }}
                  >
                    Перенести изменения
                  </button>
                </div>
              )}
              {editable && (
                <SecretForm
                  host={secret?.host}
                  busy={!active || pending}
                  blocked={blocked}
                  failure={failure}
                  onChange={(field) => {
                    if (!before) setEditing(target);
                    if (field === 'name') setUnknown('');
                    setSuccess('');
                    if (before || !failure) return;
                    if (failure.error === 'secret_name_conflict' && field !== 'name') return;
                    const fields = failure.fields.filter(
                      (issue) => (issue.field || issue.path?.slice(1)) !== field,
                    );
                    setFailure(fields.length ? { ...failure, fields } : undefined);
                  }}
                  onSubmit={(body) => void submit(body)}
                />
              )}
              {failure && <CommandError failure={failure} />}
              {lookup.data && (
                <p role="status">
                  Такое имя уже существует.{' '}
                  <Link to={linkTo('/secrets/:id', { id: lookup.data.id })}>Открыть секрет</Link>
                </p>
              )}
            </section>
            {secret && (
              <aside>
                <h3>Использование</h3>
                {connections.isFetching ? (
                  <p role="status">Ищем связанные подключения…</p>
                ) : connections.error ? (
                  <p role="alert">
                    Не удалось загрузить связанные подключения.{' '}
                    <button onClick={() => void connections.refetch()}>Повторить поиск</button>
                  </p>
                ) : connections.data?.length ? (
                  <ul>
                    {connections.data.map((item) => (
                      <li key={item.id}>
                        Подключение ·{' '}
                        <Link to={linkTo('/connections/:id', { id: item.id })}>{item.name}</Link>
                      </li>
                    ))}
                  </ul>
                ) : null}
                <Reports reports={secret.usages} />
                {!!secret.run_ids?.length && (
                  <>
                    <h3>Незавершённые запуски</h3>
                    {secret.run_ids.map((run) => (
                      <Link key={run} to={linkTo('/runs/:id', { id: run })}>
                        {run}
                      </Link>
                    ))}
                  </>
                )}
                {editable && (
                  <>
                    <p className={styles.warning}>
                      Замена меняет значение для всех связанных подключений и отчётов. Запуски с
                      прежней ревизией могут завершиться ошибкой.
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
                    {manage && confirm && (
                      <Confirm
                        title={'Удалить секрет «' + secret.name + '»?'}
                        action="Удалить секрет"
                        onCancel={() => setConfirm(false)}
                        onConfirm={() => {
                          setConfirm(false);
                          void submit();
                        }}
                      >
                        Значение и привязка к хосту будут удалены без возможности восстановления.
                        Используемый секрет удалить нельзя. Имя останется занятым.
                      </Confirm>
                    )}
                  </>
                )}
              </aside>
            )}
          </div>
        )}
      </SourceSettings>
    </div>
  );
}
