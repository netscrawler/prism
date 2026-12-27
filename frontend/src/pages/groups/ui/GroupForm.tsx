import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, LoaderCircle, Trash2 } from 'lucide-react';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { readUsers, remainingFailure, fieldSummary, type apiError } from '../../../shared/api';
import { linkTo, UnsavedResourceContext, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import css from './Members.module.css';
import { reviewMembers, type Selection } from '../api/members';
import { Members } from './Members';
import { RemovalImpact } from './RemovalImpact';
import {
  findGroup,
  readGroup,
  readImpact,
  removeGroup,
  writeGroup,
  type Removal,
  type Target,
} from '../api/card';

type Failure = ReturnType<typeof apiError>;

export function GroupForm({ id }: { id: string }) {
  const create = id === 'new';
  const {
    state: session,
    version,
    getVersion,
    clearFailure,
    check,
    refreshProfile,
  } = useSessionState();
  const active = session.status === 'authenticated' && session.me.role === 'admin';
  const { state } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const [draft, setDraft] = useState<{
    base?: Target;
    value: string;
    description: string;
    selection: Selection[];
  }>();
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState(
    navigation === 'REPLACE' && state?.created ? 'Группа создана.' : '',
  );
  const [unknown, setUnknown] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [selected, setConfirm] = useState<Removal>();
  const [validate, setValidate] = useState(false);
  const path = '/api/v1/groups' + (create ? '' : '/' + id);
  const denied = session.failure?.path === path && session.failure.code !== 'csrf_failed';
  const options = { retry: false, gcTime: 0, staleTime: Infinity };
  const detailKey = ['group', version, id];
  const detail = useQuery({
    ...options,
    queryKey: detailKey,
    queryFn: ({ signal }) => readGroup(id, signal),
    enabled: active && !create && !denied,
  });
  const selection = draft?.selection ?? [];
  const ownMembership = active && selection.some(({ user }) => user.id === session.me.id);
  const lookup = useQuery({
    ...options,
    queryKey: ['group-lookup', version, unknown],
    queryFn: async ({ signal }) => {
      try {
        return await findGroup(unknown!.toLowerCase(), signal);
      } finally {
        if (ownMembership && !signal.aborted) await refreshProfile(signal, { name: unknown! });
      }
    },
    enabled: active && !!unknown && !denied,
  });
  const deniedUsers = session.failure?.path === '/api/v1/users';
  const rosterKey = ['group-members', version, id];
  const roster = useQuery({
    ...options,
    queryKey: rosterKey,
    queryFn: ({ signal }) => readUsers(signal),
    enabled: active && !denied && !deniedUsers && (create || !!detail.data),
  });
  const impactKey = ['group-impact', version, id];
  const impactPath = path + '/removal-impact';
  const deniedImpact = session.failure?.path === impactPath;
  const impact = useQuery({
    ...options,
    queryKey: impactKey,
    queryFn: ({ signal }) => readImpact(id, signal),
    enabled: active && !denied && !deniedImpact && !!detail.data,
  });
  const snapshot = deniedImpact || impact.error || impact.isFetching ? undefined : impact.data;
  const confirm = selected === snapshot ? selected : undefined;
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const missing = detail.error && 'status' in detail.error && detail.error.status === 404;
  const group = missing ? undefined : detail.data?.group;
  usePageError(!group && detail.error, !group && denied);
  const value = draft?.value ?? group?.name ?? '';
  const name = value.trim();
  const serverDescription = group?.description ?? '';
  const description = draft?.description ?? serverDescription;
  const verifiedId = unknown ? lookup.data : (group?.id ?? id);
  const changes = reviewMembers(selection, roster.data ?? [], verifiedId);
  const unavailable = changes.some((change) => !change.current);
  const pendingMembers =
    selection.length > 0 && (roster.isFetching || !!roster.error || deniedUsers);
  const unchanged = !selection.length && name === group?.name && description === serverDescription;
  const conflict =
    draft &&
    !unknown &&
    (draft.base?.etag !== detail.data?.etag ||
      failure?.status === 428 ||
      failure?.error === 'version_conflict' ||
      (failure && (!failure.status || failure.status >= 500)));
  const blocked =
    !active || pending || denied || !!error || !!conflict || !!unknown || pendingMembers;
  const invalid = !name || [...name].length > 128;
  const memberIssue = failure?.fields.find((field) =>
    (field.path ?? field.field ?? '').replace(/^\//, '').startsWith('member_changes'),
  );
  const issue =
    validate && invalid
      ? 'Введите от 1 до 128 символов без учёта пробелов по краям.'
      : failure?.error === 'name_taken'
        ? 'Группа с таким именем уже существует.'
        : failure?.fields
            .filter((field) => field !== memberIssue)
            .map(fieldSummary)
            .join(' ');
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    setResource(draft ? 'группы доступа' : '');
    return () => setResource('');
  }, [draft, setResource]);

  function back() {
    if (state?.fromGroups) void navigate(-1);
    else void navigate('/groups', { replace: true });
  }
  function change(
    next: string,
    text: string,
    base = draft?.base ?? detail.data,
    nextSelection = selection,
  ) {
    setDraft(
      !nextSelection.length &&
        next === (base?.group.name ?? '') &&
        text === (base?.group.description ?? '')
        ? undefined
        : { base, value: next, description: text, selection: nextSelection },
    );
    setSaved('');
    setFailure(
      remainingFailure(
        failure,
        { name: value, description, member_changes: selection },
        { name: next, description: text, member_changes: nextSelection },
      ),
    );
  }
  function transferChanges() {
    const original = draft?.base?.group;
    const remaining = changes.flatMap(({ current, member, included }) =>
      current && member !== included ? [{ user: current, member }] : [],
    );
    change(
      original && group && name === original.name ? group.name : value,
      original && description === original.description ? serverDescription : description,
      detail.data,
      remaining,
    );
  }
  function invalidate(remove: boolean) {
    const keys = ['groups', 'access-groups'];
    if (!create || selection.length) keys.push('user', 'users');
    if (remove)
      keys.push('ldap-mappings', 'report-access', 'draft-base', 'report', 'report-catalog');
    for (const key of keys) void client.resetQueries({ queryKey: [key, version] });
    if (remove) {
      void client.resetQueries({ queryKey: ['version-base'] });
      void client.resetQueries({ queryKey: ['report-action'] });
    }
  }
  async function reconcile(refreshRoster = false) {
    await Promise.all([
      !create && client.invalidateQueries({ queryKey: detailKey, exact: true }),
      !create && client.invalidateQueries({ queryKey: impactKey, exact: true }),
      (refreshRoster || selection.length) &&
        client.invalidateQueries({ queryKey: rosterKey, exact: true }),
    ]);
  }
  async function submit(removal?: Removal) {
    setConfirm(undefined);
    const remove = !!removal;
    if (
      blocked ||
      (!create && !group) ||
      (remove && (!group || draft || removal !== snapshot || removal.impact.blocked))
    )
      return;
    if (!remove && invalid) {
      setValidate(true);
      input.current?.focus();
      return;
    }
    if (!remove && !create && (!draft?.base || unchanged)) return;
    clearFailure(path);
    setBusy(true);
    setSaved('');
    setFailure(undefined);
    try {
      const result = remove
        ? await removeGroup(removal)
        : await writeGroup(name, description, selection, draft?.base);
      if (!mounted.current || getVersion() !== version) return;
      invalidate(remove);
      setDraft(undefined);
      if (remove) {
        back();
        await check({ notifyIfChanged: true });
      } else if (create && result) {
        void navigate(linkTo('/groups/:id', { id: result }), {
          replace: true,
          state: { created: true, fromGroups: state?.fromGroups },
        });
        if (ownMembership) await check({ notifyIfChanged: true });
      } else {
        setSaved('Изменения сохранены.');
        await reconcile();
        if (mounted.current) await check({ notifyIfChanged: true });
      }
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      const missing = problem.status === 404;
      if (!mounted.current || getVersion() !== version) return;
      if (uncertain || missing) invalidate(remove || missing);
      setFailure(
        remove && problem.error === 'version_conflict'
          ? {
              ...problem,
              message:
                'Последствия удаления изменились. Проверьте назначения и подтвердите удаление заново.',
            }
          : problem,
      );
      if (create && uncertain) setUnknown(name);
      if (
        uncertain ||
        missing ||
        problem.status === 428 ||
        problem.error === 'version_conflict' ||
        (remove && problem.status === 409)
      ) {
        await reconcile(remove);
        if (!create && uncertain && mounted.current && getVersion() === version) {
          if (remove) await check({ notifyIfChanged: true });
          else await refreshProfile(undefined, group?.id);
        }
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <div ref={mounted}>
      <ActionBar>
        <button onClick={back} disabled={busy}>
          <ArrowLeft size={15} aria-hidden />
          Группы доступа
        </button>
      </ActionBar>
      <header className={styles.row}>
        <h2>{create ? 'Новая группа доступа' : group?.name || 'Группа доступа'}</h2>
        {group && <span>Ревизия {group.revision}</span>}
      </header>
      {pending && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> {busy ? 'Выполняем запрос…' : 'Загружаем данные…'}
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
      {(create || group) && (
        <div className={styles.columns}>
          <section>
            {saved && (
              <p role="status" className={styles.success}>
                {saved}
              </p>
            )}
            {group && (
              <dl className={styles.values}>
                <dt>Создана</dt>
                <dd>
                  <time dateTime={group.created_at}>
                    {new Date(group.created_at).toLocaleString('ru-RU', {
                      dateStyle: 'short',
                      timeStyle: 'long',
                    })}
                  </time>
                </dd>
              </dl>
            )}
            {failure && <CommandError failure={failure} />}
            {unknown && <p>Создание не подтверждено. Повторная отправка заблокирована.</p>}
            {unknown && !lookup.error && lookup.data && (
              <p>
                Найдена группа «{unknown}».{' '}
                <Link to={linkTo('/groups/:id', { id: lookup.data })}>Открыть группу</Link>
              </p>
            )}
            {unknown && !lookup.error && lookup.data === null && <p>Группа не найдена.</p>}
            {unknown && (
              <button
                disabled={pending || roster.isFetching}
                onClick={() => {
                  void lookup.refetch();
                  void roster.refetch();
                }}
              >
                Повторить сверку
              </button>
            )}
            {conflict && !pending && !error && (
              <div className={styles.conflict}>
                <h3>Сверьте изменения перед повторной записью</h3>
                {draft?.base && group && (
                  <dl className={styles.values}>
                    <dt>Было</dt>
                    <dd>
                      {draft.base.group.name}
                      <div>{draft.base.group.description || 'Нет описания'}</div>
                    </dd>
                    <dt>В форме</dt>
                    <dd>
                      {name}
                      <div>{description || 'Нет описания'}</div>
                    </dd>
                    <dt>На сервере</dt>
                    <dd>
                      {group.name}
                      <div>{group.description || 'Нет описания'}</div>
                    </dd>
                  </dl>
                )}
                {unavailable && !pendingMembers && (
                  <p>Снимите выбор недоступных учётных записей.</p>
                )}
                <div className={form.actions}>
                  {group && (
                    <button onClick={() => change(group.name, serverDescription, detail.data, [])}>
                      Принять версию сервера
                    </button>
                  )}
                  {!unchanged && (
                    <button disabled={pendingMembers || unavailable} onClick={transferChanges}>
                      Перенести изменения
                    </button>
                  )}
                </div>
              </div>
            )}
            <form
              id="group-form"
              className={form.form}
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                void submit();
              }}
            >
              {issue && (
                <button type="button" onClick={() => input.current?.focus()}>
                  Проверить имя
                </button>
              )}
              <fieldset disabled={pending || !!detail.error || !!conflict || denied}>
                <label>
                  Имя группы *
                  <input
                    required
                    ref={input}
                    value={value}
                    aria-invalid={!!issue}
                    aria-describedby={issue ? 'group-error' : 'group-hint'}
                    onChange={(event) => change(event.target.value, description)}
                  />
                </label>
                {issue ? (
                  <p id="group-error" role="alert">
                    {issue}
                  </p>
                ) : (
                  <p id="group-hint">
                    От 1 до 128 символов. Имя должно быть уникальным без учёта регистра.
                  </p>
                )}
                <label>
                  Описание
                  <textarea
                    rows={3}
                    value={description}
                    onChange={(event) => change(value, event.target.value)}
                  />
                </label>
              </fieldset>
            </form>
            {active && !denied && (
              <fieldset
                className={css.members}
                disabled={pending || !!confirm || roster.isFetching}
                aria-label="Участники"
              >
                <div className={styles.row}>
                  <h3>Участники</h3>
                  <button
                    onClick={() =>
                      deniedUsers ? clearFailure('/api/v1/users') : void reconcile(true)
                    }
                  >
                    Обновить состав
                  </button>
                </div>
                {memberIssue && (
                  <p role="alert">
                    Проверьте состав. Выберите локальные учётные записи без повторов.
                  </p>
                )}
                {roster.isFetching && (
                  <p role="status">{roster.data ? 'Обновляем состав…' : 'Загружаем состав…'}</p>
                )}
                {deniedUsers || roster.error ? (
                  <div role="alert">{roster.error?.message ?? 'Нет доступа к составу.'}</div>
                ) : (
                  roster.data && (
                    <Members
                      key={version}
                      groupId={group?.id ?? id}
                      groupName={group?.name ?? name}
                      users={roster.data}
                      changes={changes}
                      reviewing={!!conflict || !!unknown}
                      onChange={(next) => {
                        if ((conflict || unknown) && draft) setDraft({ ...draft, selection: next });
                        else change(value, description, draft?.base ?? detail.data, next);
                      }}
                    />
                  )
                )}
              </fieldset>
            )}
            <div className={form.actions}>
              <button form="group-form" className={form.save} disabled={blocked || unchanged}>
                {create ? 'Создать группу' : 'Сохранить'}
              </button>
              {group && draft && !conflict && (
                <button
                  disabled={pending}
                  onClick={() => change(group.name, serverDescription, detail.data, [])}
                >
                  Отменить правки
                </button>
              )}
            </div>
          </section>
          {group && active && !denied && (
            <aside>
              <h3>Назначения</h3>
              <Link to="/users">Учётные записи</Link>
              <p>Все группы локального участника можно изменить в его учётной записи.</p>
              <Link to="/reports">Отчёты</Link>
              <p>
                Откройте «Доступ» в нужном отчёте. При переименовании все назначения сохраняются.
              </p>
              <h3>Последствия удаления</h3>
              {deniedImpact || impact.error ? (
                <div role="alert">{impact.error?.message ?? 'Нет доступа к назначениям.'}</div>
              ) : snapshot ? (
                <RemovalImpact impact={snapshot.impact} />
              ) : (
                <p role="status">Загружаем последствия…</p>
              )}
              <button
                disabled={pending || impact.isFetching}
                onClick={() => (deniedImpact ? clearFailure(impactPath) : void reconcile(true))}
              >
                Обновить последствия
              </button>
              {draft && <p>Перед удалением сохраните или отмените правки.</p>}
              <button
                className={styles.delete}
                disabled={blocked || !!draft || !snapshot || snapshot.impact.blocked}
                onClick={() => setConfirm(snapshot)}
              >
                <Trash2 size={15} aria-hidden />
                Удалить группу
              </button>
            </aside>
          )}
        </div>
      )}
      {confirm && group && active && !denied && (
        <Confirm
          title={'Удалить группу «' + confirm.impact.name + '»?'}
          action="Удалить группу"
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => void submit(confirm)}
        >
          <p>
            Группа исчезнет из учётных записей, отчётов и сопоставлений LDAP одновременно. Остальные
            назначения группы тоже будут сняты.
          </p>
          <RemovalImpact impact={confirm.impact} />
        </Confirm>
      )}
    </div>
  );
}
