import { diagnosticPosition } from '../../../shared/api/fields';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, CircleAlert, LoaderCircle, Trash2 } from 'lucide-react';
import { useContext, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { fieldLabel, type ScriptVersion } from '../../../shared/api';
import { emptyTrial } from '../../../shared/ui/code-editor/LuaTrial';
import { Code } from '../../../shared/ui/code-editor/Code';
import { RevisionReview, type RevisionField } from '../../../shared/ui/RevisionReview';
import { Reports } from '../../../shared/ui/Reports';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import { ResourceList } from '../../../widgets/resource-list';
import { linkTo, UnsavedResourceContext, usePageError } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import form from '../../../shared/ui/ResourceForm.module.css';
import {
  findScript,
  removeScript,
  readScript,
  readScripts,
  writeScript,
  type Failure,
  type Target,
} from '../api/scripts';

import history from './ScriptVersions.module.css';
import { ResourceAccess } from '../../../widgets/resource-access';
import { ScriptVersions } from './ScriptVersions';

const fieldLabels = new Map([
  ['name', 'Имя'],
  ['code', 'Код Lua'],
  ['comment', 'Комментарий'],
]);

export function Scripts({ id }: { id?: string }) {
  const { state } = useSessionState();
  const [unavailable, setUnavailable] = useState(false);
  usePageError(false, unavailable);
  return (
    <section className={styles.page} hidden={state.status !== 'authenticated'}>
      {unavailable ? (
        <>
          <ActionBar>
            <Link to="/scripts">
              <ArrowLeft size={15} aria-hidden />К списку Lua
            </Link>
          </ActionBar>
          <p role="alert">Объект недоступен.</p>
          <button onClick={() => setUnavailable(false)}>Повторить загрузку</button>
        </>
      ) : id ? (
        <ScriptCard id={id} unavailable={setUnavailable} />
      ) : (
        <ResourceList section="scripts" admin read={readScripts} />
      )}
    </section>
  );
}

function ScriptCard({ id, unavailable }: { id: string; unavailable: (value: boolean) => void }) {
  const { version, state: session } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigate = useNavigate();
  const create = id === 'new';
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const navigation = useNavigationType();
  const [success, setSuccess] = useState(
    navigation === 'REPLACE' && state?.created ? 'Скрипт создан.' : '',
  );
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState<Target>();
  const [editing, setEditing] = useState<Target>();
  const [edit, setEdit] = useState(0);
  const [unknown, setUnknown] = useState('');
  const [failure, setFailure] = useState<Failure>();
  const [name, setName] = useState('');
  const [input, setInput] = useState<string>();
  const [commentInput, setComment] = useState<string>();
  const [validate, setValidate] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [accessOpen, setAccessOpen] = useState(false);
  const [accessDirty, setAccessDirty] = useState(false);
  const historyButton = useRef<HTMLButtonElement>(null);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [historical, setHistorical] = useState<ScriptVersion>();
  const detailKey = ['script', version, id];
  const detail = useQuery({
    queryKey: detailKey,
    queryFn: ({ signal }) => readScript(id, signal),
    enabled: active && !create,
    retry: false,
    gcTime: 0,
  });
  const denied =
    detail.error &&
    'status' in detail.error &&
    (detail.error.status === 404 || detail.error.status === 403);
  useLayoutEffect(() => {
    if (denied) unavailable(true);
  }, [denied, unavailable]);
  // После сбоя проверки сессии кеш очищен, а ввод относится к прежнему ETag.
  const before = conflict ?? (editing?.etag !== detail.data?.etag ? editing : undefined);
  const script = detail.data?.script ?? before?.script;
  const editable = create || !!script?.actions.edit;
  const manage = !!script?.actions.manage;
  useLayoutEffect(() => {
    if (!detail.data) return;
    if (!manage) {
      setAccessOpen(false);
      setDeleting(false);
    }
    if (!editable) {
      setInput(undefined);
      setComment(undefined);
      setConflict(undefined);
      setEditing(undefined);
      setHistorical(undefined);
    }
  }, [detail.data, manage, editable]);
  const lookup = useQuery({
    queryKey: ['script-lookup', version, unknown],
    queryFn: ({ signal }) => findScript(unknown, signal),
    enabled: active && !!unknown,
    gcTime: 0,
    retry: false,
    staleTime: Infinity,
  });
  usePageError(!script && detail.error);
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const blocked = !active || pending || !!before || !!error || !!lookup.data;
  const base = before?.script ?? script;
  const trial = useState(emptyTrial);
  const [, setTrial] = trial;
  useLayoutEffect(() => {
    setTrial(emptyTrial);
  }, [base?.revision, editable, setTrial]);
  const code = editable ? (input ?? base?.code ?? '') : (script?.code ?? '');
  const baseComment = base?.comment ?? '';
  const comment = commentInput ?? baseComment;
  const dirty = editable && (!!name || comment !== baseComment || code !== (base?.code ?? ''));
  const saveDisabled = blocked || (!create && !dirty);
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    setResource(accessDirty ? 'доступа к скрипту' : dirty ? 'скрипта' : '');
    return () => setResource('');
  }, [dirty, accessDirty, setResource]);
  const position = useMemo(() => compileError(failure), [failure]);
  const issues = (failure?.fields ?? []).map((field) => ({
    key: field.path?.slice(1) || field.field || '',
    message: field.message ?? 'Проверьте значение.',
  }));
  if (failure?.error === 'script_name_conflict')
    issues.push({
      key: 'name',
      message: 'Имя занято без учёта регистра и остаётся занятым после удаления.',
    });
  const invalidName = create && !/^[A-Za-z0-9_.-]{1,64}$/.test(name);
  const longComment = Array.from(comment).length > 1000;
  if (validate && invalidName)
    issues.push({
      key: 'name',
      message: 'Введите от 1 до 64 латинских букв, цифр или знаков _ . -',
    });
  if (validate && longComment) issues.push({ key: 'comment', message: 'Не более 1000 символов.' });
  function messages(key: string) {
    return issues
      .filter((item) => item.key === key)
      .map(({ message }, i) => (
        <p role="alert" key={i}>
          {message}
        </p>
      ));
  }
  function changed(key?: string) {
    if (key && !editing) setEditing(detail.data);
    if (before) setEdit((value) => value + 1);
    if (!before) {
      const fields =
        !historical && key && failure?.fields.filter((f) => (f.path?.slice(1) || f.field) !== key);
      setFailure(failure && fields && fields.length ? { ...failure, fields } : undefined);
    }
    setHistorical(undefined);
    setSuccess('');
  }
  function refresh() {
    for (const key of ['scripts', 'graph-contracts'])
      void client.invalidateQueries({ queryKey: [key] });
  }
  const canDelete = manage && !accessOpen && script?.usage?.length === 0 && !dirty && !blocked;
  async function submit(action?: ScriptVersion | 'delete') {
    if (action ? dirty : saveDisabled) return;
    if (action === 'delete' && (!canDelete || !detail.data)) return;
    const rollback = action === 'delete' ? undefined : action;
    if (!editable || blocked || (!create && !detail.data)) return;
    setValidate(true);
    if (invalidName || longComment) return;
    setBusy(true);
    setUnknown('');
    changed();
    try {
      if (action === 'delete' && detail.data) {
        await removeScript(detail.data);
        refresh();
        if (mounted.current) void back();
        return;
      }
      const updated = await writeScript(
        { name: script?.name ?? name, code, comment: comment || undefined },
        detail.data,
        rollback?.version,
      );
      refresh();
      if (!mounted.current) return;
      if (create) {
        void navigate(linkTo('/scripts/:id', { id: updated.id }), {
          replace: true,
          state: { fromScripts: state?.fromScripts, created: true },
        });
      } else {
        if (updated.revision !== script?.revision)
          setSuccess(rollback ? 'Откат сохранён новой версией.' : 'Скрипт сохранён.');
        setInput(undefined);
        setEditing(undefined);
        setComment(undefined);
        await client.resetQueries({ queryKey: detailKey });
      }
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      if (uncertain) refresh();
      if (!mounted.current) return;
      if (problem.status === 403 && !create && problem.error !== 'csrf_failed') {
        void client.invalidateQueries({ queryKey: detailKey });
      }
      if (problem.status === 404 && !create) {
        unavailable(true);
        return;
      }
      setFailure(problem);
      if (rollback && problem.status === 422) setHistorical(rollback);
      if (uncertain && create) setUnknown(name);
      if (
        detail.data &&
        (uncertain || problem.error === 'version_conflict' || problem.status === 428)
      ) {
        setConflict(detail.data);
        await client.resetQueries({ queryKey: detailKey });
      }
    } finally {
      setBusy(false);
    }
  }

  function applyRevision(selected?: Set<string>) {
    if (!selected) setTrial(emptyTrial);
    setInput(selected?.has('code') ? code : undefined);
    setComment(selected?.has('comment') ? comment : undefined);
    setConflict(undefined);
    setEditing(detail.data);
    setFailure(undefined);
  }
  const fields: RevisionField[] = [];
  if (before && script && (code !== before.script.code || code !== script.code))
    fields.push({
      key: 'code',
      label: 'Код Lua',
      before: before.script.code,
      local: code,
      server: script.code,
    });
  if (before && script && (comment !== baseComment || comment !== (script.comment ?? '')))
    fields.push({
      key: 'comment',
      label: 'Комментарий',
      before: baseComment,
      local: comment,
      server: script.comment ?? '',
    });

  const back = () => (state?.fromScripts ? navigate(-1) : navigate('/scripts', { replace: true }));
  if (denied) return null;
  const concealed = detail.isFetching || (!!detail.error && !conflict);
  return (
    <div ref={mounted}>
      <ActionBar>
        <button disabled={busy} onClick={() => void back()}>
          <ArrowLeft size={15} aria-hidden />К списку Lua
        </button>
        {manage && !concealed && (
          <button
            type="button"
            aria-expanded={accessOpen}
            disabled={pending || dirty || accessDirty}
            onClick={() => setAccessOpen(!accessOpen)}
          >
            Доступ
          </button>
        )}
      </ActionBar>
      {!concealed && (
        <header className={styles.row}>
          <h2>{create ? 'Новый скрипт Lua' : script?.name}</h2>
          {script && <span>Ревизия {script.revision}</span>}
        </header>
      )}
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
          <LoaderCircle aria-hidden size={15} /> {busy ? 'Выполняем запрос…' : 'Загружаем данные…'}
        </p>
      )}

      {success && !concealed && <p role="status">{success}</p>}
      {accessOpen && (manage || !detail.data) && (
        <div hidden={concealed}>
          <ResourceAccess
            resource="script"
            name={script?.name ?? ''}
            id={id}
            active={active}
            onDirty={setAccessDirty}
            onUnavailable={unavailable}
            onClose={(saved) => {
              setAccessOpen(false);
              setSuccess(saved ? 'Доступ сохранён.' : '');
              refresh();
              void client.invalidateQueries({ queryKey: detailKey });
            }}
          />
        </div>
      )}
      {!concealed && !accessOpen && (create || script) && (
        <div className={styles.columns}>
          <section>
            {failure && <CommandError failure={failure} />}
            {lookup.data && (
              <p role="status">
                Имя занято.{' '}
                <Link to={linkTo('/scripts/:id', { id: lookup.data.id })}>Открыть скрипт</Link>
              </p>
            )}
            {lookup.data === null && (
              <p role="status">Скрипт с таким именем не найден. Можно повторить создание.</p>
            )}
            {editable && before && script && detail.data && !pending && !error && (
              <div className={styles.conflict}>
                <h3>Сравните изменения скрипта</h3>
                <p>
                  Было · Ревизия {before.script.revision}. На сервере · Ревизия {script.revision}.
                </p>
                {dirty ? (
                  <RevisionReview
                    key={detail.data.etag + ':' + edit}
                    fields={fields}
                    onApply={applyRevision}
                    onDiscard={() => applyRevision()}
                  />
                ) : (
                  <>
                    {script.code !== before.script.code && <code>{script.code}</code>}
                    {(script.comment ?? '') !== baseComment && (
                      <p>Комментарий на сервере · {script.comment || 'Нет комментария'}</p>
                    )}
                    <button onClick={() => applyRevision()}>Принять актуальную версию</button>
                    <p>Повторите действие вручную после сверки.</p>
                  </>
                )}
              </div>
            )}
            <form
              autoComplete="off"
              className={form.form + ' ' + history.script}
              noValidate
              onSubmit={(e) => {
                e.preventDefault();
                void submit();
              }}
            >
              <fieldset disabled={pending || !active}>
                {!!issues.length && (
                  <div role="alert">
                    Исправьте поля{' '}
                    {issues.map(({ key, message }, i) => {
                      const label = fieldLabels.get(key);
                      return label ? (
                        <button
                          key={i}
                          type="button"
                          onClick={(e) => {
                            const target = historical && key === 'code' ? 'historical' : key;
                            const el = e.currentTarget.form?.elements.namedItem(target);
                            if (el instanceof HTMLElement) el.focus();
                          }}
                        >
                          {label}
                        </button>
                      ) : (
                        <p key={i}>
                          {fieldLabel({ field: key })} · {message}
                        </p>
                      );
                    })}
                  </div>
                )}
                {create && (
                  <div>
                    <label>
                      Имя *
                      <input
                        required
                        name="name"
                        value={name}
                        onChange={(e) => {
                          changed('name');
                          setName(e.target.value);
                          setUnknown('');
                        }}
                        aria-invalid={issues.some((item) => item.key === 'name')}
                      />
                    </label>
                    {messages('name')}
                    <p>После создания изменить имя нельзя.</p>
                  </div>
                )}
                {editable && (
                  <div>
                    <label>
                      Комментарий
                      <textarea
                        rows={1}
                        name="comment"
                        value={comment}
                        onChange={(e) => {
                          changed('comment');
                          setComment(e.target.value);
                        }}
                        aria-invalid={issues.some((item) => item.key === 'comment')}
                      />
                    </label>
                    {messages('comment')}
                  </div>
                )}
                {!editable && script?.comment && <p>Комментарий · {script.comment}</p>}
                <Code
                  language="lua"
                  label="Код Lua"
                  trial={pending ? undefined : trial}
                  description={editable ? 'Проверка компилирует код без исполнения.' : undefined}
                  name="code"
                  value={code}
                  hints={[]}
                  required={editable}
                  readOnly={!editable || pending}
                  onChange={(value) => {
                    changed('code');
                    setInput(value);
                  }}
                  error={historical ? undefined : position}
                />
                {historical && (
                  <Code
                    language="lua"
                    label={'Код отката к версии ' + historical.version}
                    name="historical"
                    value={historical.code}
                    hints={[]}
                    required={false}
                    readOnly
                    onChange={() => {}}
                    error={position}
                  />
                )}
                {messages('code')}
                {editable ? (
                  <div className={form.actions}>
                    <button type="submit" className={form.save} disabled={saveDisabled}>
                      {create ? 'Создать' : 'Сохранить'}
                    </button>
                  </div>
                ) : (
                  <p>Только чтение. Для правки нужен доступ на изменение скрипта.</p>
                )}
              </fieldset>
            </form>
          </section>
          {script && (
            <aside>
              <h3>Связанные отчёты</h3>
              <button
                ref={historyButton}
                aria-expanded={historyOpen}
                onClick={() => setHistoryOpen(!historyOpen)}
              >
                История версий
              </button>
              <Reports reports={script.usage} />
              {editable && (
                <p className={styles.warning}>
                  Следующие запуски всех связанных отчётов будут использовать новый код.
                </p>
              )}
              {manage && (
                <>
                  <p>
                    Удалению мешают ссылки из отчётов, включая архивные, и незавершённые запуски.
                  </p>
                  {dirty && (
                    <p>
                      Перед удалением или откатом сохраните изменения или верните исходные код и
                      комментарий.
                    </p>
                  )}
                  <button
                    className={styles.delete}
                    disabled={!canDelete}
                    onClick={() => setDeleting(true)}
                  >
                    <Trash2 size={15} aria-hidden />
                    Удалить
                  </button>
                  {deleting && (
                    <Confirm
                      title={'Удалить скрипт «' + script.name + '»?'}
                      action="Удалить скрипт"
                      onCancel={() => setDeleting(false)}
                      onConfirm={() => {
                        setDeleting(false);
                        void submit('delete');
                      }}
                    >
                      Скрипт исчезнет из библиотеки и выбора в редакторе. Имя останется
                      зарезервированным.
                    </Confirm>
                  )}
                </>
              )}
            </aside>
          )}
        </div>
      )}
      {script && !concealed && !accessOpen && historyOpen && (
        <>
          <button
            autoFocus
            className={history.toggle}
            onClick={() => {
              setHistoryOpen(false);
              historyButton.current?.focus();
            }}
          >
            Закрыть историю
          </button>
          <ScriptVersions
            key={script.revision}
            script={script}
            blocked={blocked || dirty}
            onUnavailable={unavailable}
            onRollback={editable ? (item) => void submit(item) : undefined}
          />
        </>
      )}
    </div>
  );
}

function compileError(failure?: Failure) {
  if (failure?.status !== 422) return;
  const message = failure.fields.find(
    (f) => f.path === '/code' && f.code === 'lua_compile',
  )?.message;
  const position = message && diagnosticPosition(message);
  if (position) return { ...position, message };
}
