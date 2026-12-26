import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, LoaderCircle, Trash2 } from 'lucide-react';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { remainingFailure, fieldSummary, type apiError } from '../../../shared/api';
import { linkTo, UnsavedResourceContext, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import { Members } from './Members';
import { findGroup, readGroup, removeGroup, writeGroup, type Target } from '../api/card';

type Failure = ReturnType<typeof apiError>;

export function GroupForm({ id }: { id: string }) {
  const create = id === 'new';
  const { state: session, version, clearFailure, check } = useSessionState();
  const active = session.status === 'authenticated' && session.me.role === 'admin';
  const { state } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const [draft, setDraft] = useState<{ base?: Target; value: string; description: string }>();
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState(
    navigation === 'REPLACE' && state?.created ? 'Группа создана.' : '',
  );
  const [unknown, setUnknown] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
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
  const lookup = useQuery({
    ...options,
    queryKey: ['group-lookup', version, unknown],
    queryFn: ({ signal }) => findGroup(unknown!, signal),
    enabled: active && !!unknown && !denied,
  });
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const missing = detail.error && 'status' in detail.error && detail.error.status === 404;
  const group = missing ? undefined : detail.data?.group;
  usePageError(!group && detail.error, !group && denied);
  const value = draft?.value ?? group?.name ?? '';
  const name = value.trim();
  const serverDescription = group?.description ?? '';
  const description = draft?.description ?? serverDescription;
  const unchanged = name === group?.name && description === serverDescription;
  const conflict =
    draft?.base &&
    (draft.base.etag !== detail.data?.etag ||
      failure?.status === 428 ||
      failure?.error === 'version_conflict' ||
      (failure && (!failure.status || failure.status >= 500)));
  const blocked = !active || pending || denied || !!error || !!conflict || !!lookup.data;
  const invalid = !name || [...name].length > 128;
  const issue =
    validate && invalid
      ? 'Введите от 1 до 128 символов без учёта пробелов по краям.'
      : failure?.error === 'name_taken'
        ? 'Группа с таким именем уже существует.'
        : failure?.fields.map(fieldSummary).join(' ');
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    setResource(draft ? 'группы доступа' : '');
    return () => setResource('');
  }, [draft, setResource]);

  function back() {
    if (state?.fromGroups) void navigate(-1);
    else void navigate('/groups', { replace: true });
  }
  function change(next: string, text: string, base = draft?.base ?? detail.data) {
    setDraft(
      next === (base?.group.name ?? '') && text === (base?.group.description ?? '')
        ? undefined
        : { base, value: next, description: text },
    );
    setSaved('');
    setFailure(
      remainingFailure(failure, { name: value, description }, { name: next, description: text }),
    );
    if (next.trim().toLowerCase() !== unknown) setUnknown(undefined);
  }
  function transferChanges() {
    const original = draft?.base?.group;
    if (!original || !group) return;
    change(
      name === original.name ? group.name : value,
      description === original.description ? serverDescription : description,
      detail.data,
    );
  }
  function invalidate(remove: boolean) {
    const keys = ['groups', 'access-groups'];
    if (!create) keys.push('user', 'users');
    if (remove) keys.push('report-access', 'draft-base', 'report', 'report-catalog');
    for (const key of keys) void client.resetQueries({ queryKey: [key, version] });
    if (remove) {
      void client.resetQueries({ queryKey: ['version-base'] });
      void client.resetQueries({ queryKey: ['report-action'] });
    }
  }
  async function submit(remove: boolean) {
    setConfirm(false);
    if (blocked || (!create && !group) || (remove && (!group || draft))) return;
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
    setUnknown(undefined);
    try {
      const result = remove
        ? await removeGroup(id)
        : await writeGroup(name, description, draft?.base);
      invalidate(remove);
      if (!mounted.current) return;
      setDraft(undefined);
      if (remove) {
        back();
        await check({ notifyIfChanged: true });
      } else if (create && result) {
        void navigate(linkTo('/groups/:id', { id: result }), {
          replace: true,
          state: { created: true, fromGroups: state?.fromGroups },
        });
      } else {
        setSaved('Изменения сохранены.');
        await client.invalidateQueries({ queryKey: detailKey, exact: true });
        if (mounted.current) await check({ notifyIfChanged: true });
      }
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      const missing = problem.status === 404;
      if (uncertain || missing) invalidate(remove || missing);
      if (!mounted.current) return;
      setFailure(problem);
      if (create && uncertain) setUnknown(name.toLowerCase());
      if (
        !create &&
        (uncertain || missing || problem.status === 428 || problem.error === 'version_conflict')
      ) {
        await client.invalidateQueries({ queryKey: detailKey, exact: true });
        if (uncertain && mounted.current) await check({ notifyIfChanged: true });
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
            {unknown && lookup.data && (
              <p>
                Найдена группа «{name}».{' '}
                <Link to={linkTo('/groups/:id', { id: lookup.data })}>Открыть группу</Link>
              </p>
            )}
            {unknown && lookup.data === null && <p>Группа не найдена. Можно повторить создание.</p>}
            {conflict && draft?.base && group && !pending && !error && (
              <div className={styles.conflict}>
                <h3>Сверьте изменения перед повторной записью</h3>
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
                <div className={form.actions}>
                  <button onClick={() => change(group.name, serverDescription, detail.data)}>
                    Принять версию сервера
                  </button>
                  {!unchanged && <button onClick={transferChanges}>Перенести изменения</button>}
                </div>
              </div>
            )}
            <form
              className={form.form}
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                void submit(false);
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
                <div className={form.actions}>
                  <button className={form.save} disabled={blocked || unchanged}>
                    {create ? 'Создать группу' : 'Сохранить'}
                  </button>
                  {group && draft && (
                    <button
                      type="button"
                      onClick={() => change(group.name, serverDescription, detail.data)}
                    >
                      Отменить правки
                    </button>
                  )}
                </div>
              </fieldset>
            </form>
            {group && <Members key={version} groupId={group.id} disabled={blocked || confirm} />}
          </section>
          {group && (
            <aside>
              <h3>Назначения</h3>
              <Link to="/users">Учётные записи</Link>
              <p>
                Снять назначение можно в карточке локальной учётной записи. Для AD действуют
                сопоставления.
              </p>
              <Link to="/reports">Отчёты</Link>
              <p>
                Откройте «Доступ» в нужном отчёте. При переименовании все назначения сохраняются.
              </p>
              <h3>Удаление</h3>
              {draft && <p>Перед удалением сохраните или отмените правки.</p>}
              <button
                className={styles.delete}
                disabled={blocked || !!draft}
                onClick={() => setConfirm(true)}
              >
                <Trash2 size={15} aria-hidden />
                Удалить группу
              </button>
            </aside>
          )}
        </div>
      )}
      {confirm && group && active && (
        <Confirm
          title={'Удалить группу «' + group.name + '»?'}
          action="Удалить группу"
          onCancel={() => setConfirm(false)}
          onConfirm={() => void submit(true)}
        >
          <p>
            Группа исчезнет из учётных записей, отчётов и сопоставлений LDAP одновременно. Зрители
            потеряют доступ к закрытым отчётам, если его не даёт другая группа.
          </p>
        </Confirm>
      )}
    </div>
  );
}
