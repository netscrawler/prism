import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, LoaderCircle } from 'lucide-react';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { linkTo, UnsavedResourceContext, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import { remainingFailure, readUser } from '../../../shared/api';
import { findUser, writeUser, type Target } from '../api/card';
import { changes, explain, mergeChanges, values, type Failure, type Values } from '../model/form';
import { UserActions } from './UserActions';
import { UserFields } from './UserFields';
import { UserInfo } from './UserInfo';

function needsComparison(problem: Failure) {
  return (
    !problem.status ||
    problem.status >= 500 ||
    problem.status === 428 ||
    problem.error === 'version_conflict'
  );
}

export function UserForm({ id }: { id: string }) {
  const create = id === 'new';
  const { state: session, version, clearFailure, check } = useSessionState();
  const active = session.status === 'authenticated' && session.me.role === 'admin';
  const { state } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const [draft, setDraft] = useState<{ base?: Target; input: Values }>();
  const editorPermissions = useRef<Values['permissions']>([]);
  const [passwordEntered, setPasswordEntered] = useState(false);
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState(
    navigation === 'REPLACE' && state?.created ? 'Учётная запись создана.' : '',
  );
  const [unknown, setUnknown] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [acting, setActing] = useState(false);
  const path = '/api/v1/users' + (create ? '' : '/' + id);
  const denied = session.failure?.path === path && session.failure.code !== 'csrf_failed';
  const options = { retry: false, gcTime: 0, staleTime: Infinity };
  const detail = useQuery({
    ...options,
    queryKey: ['user', version, id],
    queryFn: ({ signal }) => readUser(id, signal),
    enabled: active && !create && !denied,
  });
  const lookup = useQuery({
    ...options,
    queryKey: ['user-lookup', version, unknown],
    queryFn: ({ signal }) => findUser(unknown!, signal),
    enabled: active && !!unknown && !denied,
  });
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const user = detail.data?.user;
  usePageError(!user && detail.error, !user && denied);
  const self = active && session.me.id === user?.id;
  const current = values(user);
  const input = draft?.input ?? current;
  const conflict =
    !!draft?.base &&
    (draft.base.etag !== detail.data?.etag || (!!failure && needsComparison(failure)));
  const blocked =
    !active ||
    pending ||
    acting ||
    !!error ||
    conflict ||
    !!lookup.data ||
    (!create && (!user || denied));
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    setResource(draft || passwordEntered ? 'учётной записи' : '');
    return () => setResource('');
  }, [draft, passwordEntered, setResource]);

  function back() {
    if (state?.fromUsers) void navigate(-1);
    else void navigate('/users', { replace: true });
  }
  function change(next: Values, target = draft?.base ?? detail.data) {
    setDraft(
      changes(next, values(target?.user)).length ? { base: target, input: next } : undefined,
    );
    setSaved('');
    setFailure(remainingFailure(failure, input, next));
    if (next.login.trim().toLowerCase() !== unknown) setUnknown(undefined);
  }
  function invalidate() {
    void client.invalidateQueries({ queryKey: ['users', version] });
  }
  async function refresh() {
    invalidate();
    setSaved('');
    setFailure(undefined);
    await detail.refetch();
  }
  async function save(password?: string) {
    if (
      blocked ||
      (!create && !draft) ||
      user?.source === 'ldap' ||
      (self && input.role !== 'admin')
    )
      return;
    clearFailure(path);
    setBusy(true);
    setSaved('');
    setFailure(undefined);
    setUnknown(undefined);
    try {
      const result = await writeUser(input, detail.data, password);
      invalidate();
      if (!mounted.current) return;
      setDraft(undefined);
      editorPermissions.current = [];
      setPasswordEntered(false);
      if (create) {
        void navigate(linkTo('/users/:id', { id: result.id }), {
          replace: true,
          state: { created: true, fromUsers: state?.fromUsers },
        });
      } else {
        setSaved('Изменения сохранены.');
        await detail.refetch();
        if (self && mounted.current) await check({ notifyIfChanged: true });
      }
    } catch (reason) {
      const problem = explain(reason as Failure);
      const uncertain = !problem.status || problem.status >= 500;
      if (uncertain && create) invalidate();
      if (!mounted.current) return;
      setFailure(problem);
      if (uncertain && create) setUnknown(input.login.trim().toLowerCase());
      const protection =
        problem.error === 'last_local_admin' || problem.error === 'self_modification_forbidden';
      if (protection && user) {
        const next = { ...input, role: current.role, permissions: current.permissions };
        setDraft(changes(next, current).length ? { base: detail.data, input: next } : undefined);
      }
      if (!create && (protection || needsComparison(problem))) {
        invalidate();
        await detail.refetch();
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <div ref={mounted}>
      <ActionBar>
        <button onClick={back} disabled={busy || acting}>
          <ArrowLeft size={15} aria-hidden />К учётным записям
        </button>
      </ActionBar>
      <header className={styles.row}>
        <h2>{create ? 'Новая локальная учётная запись' : user?.login || 'Учётная запись'}</h2>
        {user && <span>Ревизия {user.revision}</span>}
      </header>
      {pending && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> {busy ? 'Сохраняем…' : 'Загружаем данные…'}
        </p>
      )}
      {denied ? (
        <button onClick={() => clearFailure(path)}>Повторить загрузку</button>
      ) : (
        error && (
          <div role="alert">
            {error.message}
            <button
              disabled={pending}
              onClick={() => void (lookup.error ? lookup : detail).refetch()}
            >
              Повторить загрузку
            </button>
          </div>
        )
      )}
      {(create || user) && (
        <div className={styles.columns}>
          <section>
            {saved && (
              <p role="status" className={styles.success}>
                {saved}
              </p>
            )}
            {user && <UserInfo user={user} />}
            {failure && <CommandError failure={failure} />}
            {unknown && lookup.data && (
              <p>
                Такой логин уже есть.{' '}
                <Link to={linkTo('/users/:id', { id: lookup.data })}>Открыть учётную запись</Link>
              </p>
            )}
            {unknown && lookup.data === null && (
              <p>Учётная запись не найдена. Можно повторить создание.</p>
            )}
            {user?.source === 'ldap' ? (
              <p>
                Данные и доступ назначены в Active Directory. Вручную можно изменить только
                состояние учётной записи.{' '}
                {user.role === 'none' && 'Без роли вход закрыт даже после включения.'}
              </p>
            ) : (
              <UserFields
                input={input}
                user={user}
                self={self}
                failure={failure}
                disabled={!active || pending || acting || !!detail.error}
                blocked={blocked || (!create && !draft)}
                conflict={conflict && !pending && !error}
                onChange={change}
                onRole={(role) => {
                  if (input.role === 'editor') editorPermissions.current = input.permissions;
                  change({
                    ...input,
                    role,
                    permissions: role === 'editor' ? editorPermissions.current : [],
                  });
                }}
                onPassword={setPasswordEntered}
                onSave={save}
                onCancel={() => {
                  editorPermissions.current = [];
                  change(current, detail.data);
                }}
                onMerge={() => {
                  if (draft?.base)
                    change(mergeChanges(values(draft.base.user), input, current), detail.data);
                }}
              />
            )}
          </section>
          {user && detail.data && (
            <aside>
              <UserActions
                user={user}
                etag={detail.data.etag}
                self={self}
                blocked={!active || pending || !!detail.error || !!draft || denied}
                onBusy={setActing}
                onRefresh={refresh}
                onDeleted={() => {
                  invalidate();
                  if (mounted.current) back();
                }}
              />
            </aside>
          )}
        </div>
      )}
    </div>
  );
}
