import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, LoaderCircle, Trash2 } from 'lucide-react';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { can, useSessionState } from '../../../entities/session';
import type { Chat, ChatInput } from '../../../shared/api';
import { membershipState } from '../../../shared/recipients';
import { linkTo, UnsavedResourceContext } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { SharedEntityReports } from '../../../shared/ui/Reports';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { ResourceList } from '../../../widgets/resource-list';
import {
  readChat,
  readChats,
  removeChat,
  writeChat,
  type Failure,
  type Target,
} from '../api/chats';
import { ChatForm, editableFields, values, issuesFor, Differences } from './ChatForm';

export function Chats({ id }: { id?: string }) {
  const { state } = useSessionState();
  const active = state.status === 'authenticated';
  const writable = active && can(state.me, 'manage_delivery');
  return (
    <section className={styles.page} hidden={!active}>
      {id ? (
        <Card id={id} writable={writable} />
      ) : (
        <ResourceList section="chats" admin={writable} read={readChats} />
      )}
    </section>
  );
}

function Card({ id, writable }: { id: string; writable: boolean }) {
  const { state: session, version } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const [draft, setDraft] = useState<{ base?: Target; input: ChatInput }>();
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState<Chat>();
  const [checking, setChecking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [validate, setValidate] = useState(false);
  const detail = useQuery({
    queryKey: ['chat', version, id],
    queryFn: ({ signal }) => readChat(id, signal),
    enabled: active,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  });
  const error = detail.error;
  const pending = busy || detail.isFetching;
  const chat = saved && (detail.isFetching || detail.error) ? saved : detail.data?.chat;
  const base = draft?.base?.chat ?? chat;
  const membership = chat?.membership ?? 'unknown';
  const { Icon: MembershipIcon, label } = membershipState(membership);
  const input = draft?.input ?? values(chat);
  const conflict = checking || !!(draft?.base && draft.base.etag !== detail.data?.etag);
  const blocked = pending || !!error || conflict || !chat;
  const usage = chat?.usages;
  const used = !!(usage?.recipients.length || usage?.reports.length || usage?.run_ids?.length);
  const canDelete = !!usage && !used && !draft && !blocked;
  const [, setResource] = useContext(UnsavedResourceContext);
  useLayoutEffect(() => {
    setResource(draft ? 'чата' : '');
    return () => setResource('');
  }, [draft, setResource]);
  const back = () => (state?.fromChats ? navigate(-1) : navigate('/chats', { replace: true }));
  const issues = issuesFor(input, validate, failure);
  function change(next: ChatInput) {
    const original = values(base);
    const dirty = editableFields.some((k) => next[k] !== original[k]);
    setDraft(dirty ? { base: draft?.base ?? detail.data, input: next } : undefined);
    setSaved(undefined);
    setFailure(undefined);
  }
  function refresh() {
    for (const key of ['chats', 'graph-contracts'])
      void client.invalidateQueries({ queryKey: [key] });
  }
  async function submit(deleting = false) {
    if (!writable || !detail.data || blocked || (deleting ? !canDelete : !draft)) return;
    if (!deleting) {
      setValidate(true);
      if (issuesFor(input, true).length) return;
    }
    setBusy(true);
    setSaved(undefined);
    setFailure(undefined);
    try {
      if (deleting) {
        await removeChat(detail.data);
        refresh();
        if (mounted.current) void back();
        return;
      }
      const result = await writeChat(input, detail.data);
      refresh();
      if (!mounted.current) return;
      setDraft(undefined);
      setSaved(result);
      await detail.refetch();
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      if (uncertain) refresh();
      if (!mounted.current) return;
      setFailure(problem);
      if (
        uncertain ||
        problem.error === 'version_conflict' ||
        problem.status === 428 ||
        problem.error === 'resource_in_use'
      ) {
        setChecking(problem.error !== 'resource_in_use');
        await detail.refetch();
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <div ref={mounted}>
      <header className={styles.row}>
        <button onClick={() => void back()} disabled={busy}>
          <ArrowLeft size={15} aria-hidden />К чатам
        </button>
        <h2>{chat?.title || 'Чат'}</h2>
        {chat && <span>Ревизия {chat.revision}</span>}
      </header>
      {pending && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> {busy ? 'Выполняем запрос…' : 'Загружаем данные…'}
        </p>
      )}
      {error && (
        <div role="alert">
          {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}{' '}
          <button disabled={pending} onClick={() => void detail.refetch()}>
            Повторить загрузку
          </button>
        </div>
      )}
      {base && (
        <div className={styles.columns}>
          <section>
            {!writable && <p>Только просмотр. Для изменений нужно право управления рассылками.</p>}
            {failure && <CommandError failure={failure} />}
            <p className={membership !== 'member' ? styles.warning : undefined}>
              <MembershipIcon size={15} aria-hidden /> {label}
              {membership !== 'member' && '. Отправка приостановлена.'}
            </p>
            {conflict && chat && !pending && !error && (
              <div className={styles.conflict}>
                <Differences input={input} current={values(chat)} />
                <button
                  onClick={() => {
                    setChecking(false);
                    setFailure(undefined);
                    setDraft(undefined);
                  }}
                >
                  Принять версию сервера
                </button>
                {draft && (
                  <button
                    onClick={() => {
                      const before = values(base);
                      const next = values(chat);
                      for (const key of editableFields)
                        if (input[key] !== before[key]) Object.assign(next, { [key]: input[key] });
                      setChecking(false);
                      setFailure(undefined);
                      setDraft({ base: detail.data, input: next });
                    }}
                  >
                    Перенести изменения
                  </button>
                )}
              </div>
            )}
            {saved && (
              <p role="status" className={styles.success}>
                Чат сохранён.
              </p>
            )}
            <ChatForm
              input={input}
              issues={issues}
              writable={writable}
              pending={pending || !!detail.error}
              blocked={blocked || !draft}
              warning={used && !!chat?.active && !input.active}
              onChange={change}
              onSave={() => void submit()}
            />
          </section>
          <aside>
            <h3>UUID чата в Prism</h3>
            <code>{base.id}</code>
            <h3>Получатели</h3>
            {!usage ? (
              <p>Сведения о связях недоступны.</p>
            ) : usage.recipients.length ? (
              <ul>
                {usage.recipients.map((r) => (
                  <li key={r.id}>
                    <Link to={linkTo('/recipients/:id', { id: r.id })}>{r.name}</Link>
                  </li>
                ))}
              </ul>
            ) : (
              <p>Нет связанных получателей.</p>
            )}
            <h3>Связанные отчёты</h3>
            <SharedEntityReports reports={usage?.reports} />
            {usage?.run_ids?.map((run) => (
              <Link key={run} to={linkTo('/runs/:id', { id: run })}>
                Запуск {run}
              </Link>
            ))}
            {saved?.affected_reports && (
              <>
                <h3>Затронутые отчёты</h3>
                <SharedEntityReports reports={saved.affected_reports} />
              </>
            )}
            {writable && (
              <>
                {used && (
                  <p>Правки повлияют на будущие доставки. Пока есть связи, удалить чат нельзя.</p>
                )}
                <button
                  className={styles.delete}
                  disabled={!canDelete}
                  onClick={() => setConfirm(true)}
                >
                  <Trash2 size={15} aria-hidden />
                  Удалить чат
                </button>
              </>
            )}
          </aside>
        </div>
      )}
      {confirm && chat && (
        <Confirm
          title="Удалить чат?"
          action="Удалить чат"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            void submit(true);
          }}
        >
          Чат {chat.title} ({chat.channel} {chat.chat_id}) будет удалён из Prism без возможности
          восстановления.
        </Confirm>
      )}
    </div>
  );
}
