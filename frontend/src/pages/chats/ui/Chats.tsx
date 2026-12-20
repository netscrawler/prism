import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, LoaderCircle, Trash2 } from 'lucide-react';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useNavigationType } from 'react-router';
import { can, useSessionState } from '../../../entities/session';
import type { Chat, ChatInput, SharedEntityReport } from '../../../shared/api';
import { linkTo, UnsavedResourceContext } from '../../../shared/routes';
import { CommandError } from '../../../shared/ui/CommandError';
import { Confirm } from '../../../shared/ui/Confirm';
import { Reports } from '../../../shared/ui/Reports';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { ResourceList } from '../../../widgets/resource-list';
import {
  findChat,
  readChat,
  readChats,
  removeChat,
  writeChat,
  type Failure,
  type Target,
} from '../api/chats';
import { ChatForm, values, issuesFor, Differences } from './ChatForm';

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

function Related({ reports }: { reports?: SharedEntityReport[] }) {
  return (
    <Reports
      reports={reports?.map(({ id, name, archived }) => ({
        report_id: id,
        report_name: name,
        archived,
      }))}
    />
  );
}

function Card({ id, writable }: { id: string; writable: boolean }) {
  const create = id === 'new';
  const { state: session, version } = useSessionState();
  const active = session.status === 'authenticated';
  const { state } = useLocation();
  const navigation = useNavigationType();
  const navigate = useNavigate();
  const client = useQueryClient();
  const mounted = useRef<HTMLDivElement>(null);
  const [draft, setDraft] = useState<{ base?: Target; input: ChatInput }>();
  const [failure, setFailure] = useState<Failure>();
  const [saved, setSaved] = useState<Chat>();
  const [checking, setChecking] = useState(false);
  const [unknown, setUnknown] = useState<ChatInput>();
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [validate, setValidate] = useState(false);
  const detail = useQuery({
    queryKey: ['chat', version, id],
    queryFn: ({ signal }) => readChat(id, signal),
    enabled: active && !create,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  });
  const lookup = useQuery({
    queryKey: ['chat-lookup', version, unknown?.channel, unknown?.chat_id],
    queryFn: ({ signal }) => findChat(unknown!, signal),
    enabled: active && !!unknown,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  });
  const error = detail.error ?? lookup.error;
  const pending = busy || detail.isFetching || lookup.isFetching;
  const chat = saved && (detail.isFetching || detail.error) ? saved : detail.data?.chat;
  const base = draft?.base?.chat ?? chat;
  const input = draft?.input ?? values(chat);
  const conflict = checking || !!(draft?.base && draft.base.etag !== detail.data?.etag);
  const blocked = pending || !!error || conflict || !!lookup.data || (!create && !chat);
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
    const dirty = (Object.keys(original) as (keyof ChatInput)[]).some(
      (k) => next[k] !== original[k],
    );
    setDraft(dirty ? { base: draft?.base ?? detail.data, input: next } : undefined);
    setSaved(undefined);
    setUnknown(undefined);
    setFailure(undefined);
  }
  function refresh() {
    for (const key of ['chats', 'graph-contracts'])
      void client.invalidateQueries({ queryKey: [key] });
  }
  async function submit(deleting = false) {
    if (!writable || blocked || (deleting ? !canDelete : !create && !draft)) return;
    if (!deleting) {
      setValidate(true);
      if (issuesFor(input, true).length) return;
    }
    setBusy(true);
    setSaved(undefined);
    setFailure(undefined);
    setUnknown(undefined);
    try {
      if (deleting && detail.data) {
        await removeChat(detail.data);
        refresh();
        if (mounted.current) void back();
        return;
      }
      const result = await writeChat(input, detail.data);
      refresh();
      if (!mounted.current) return;
      if (create) {
        void navigate(linkTo('/chats/:id', { id: result.id }), {
          replace: true,
          state: { created: true, fromChats: state?.fromChats },
        });
      } else {
        setDraft(undefined);
        setSaved(result);
        await detail.refetch();
      }
    } catch (reason) {
      const problem = reason as Failure;
      const uncertain = !problem.status || problem.status >= 500;
      if (uncertain) refresh();
      if (!mounted.current) return;
      setFailure(problem);
      if (uncertain && create) setUnknown(input);
      if (
        !create &&
        (uncertain ||
          problem.error === 'version_conflict' ||
          problem.status === 428 ||
          problem.error === 'resource_in_use')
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
        <h2>{create ? 'Новый чат' : chat?.title || 'Чат'}</h2>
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
          <button
            disabled={pending}
            onClick={() => void (lookup.error ? lookup : detail).refetch()}
          >
            Повторить загрузку
          </button>
        </div>
      )}
      {(create || base) && (
        <div className={styles.columns}>
          <section>
            {!writable && <p>Только просмотр. Для изменений нужно право управления рассылками.</p>}
            {failure && <CommandError failure={failure} />}
            {unknown && lookup.data && (
              <p>
                Чат с этой парой уже существует.{' '}
                <Link to={linkTo('/chats/:id', { id: lookup.data.id })}>Открыть чат</Link>
              </p>
            )}
            {unknown && lookup.data === null && <p>Чат не найден. Можно повторить создание.</p>}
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
                      for (const key of ['type', 'title', 'description', 'active'] as const)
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
            {saved ? (
              <p role="status" className={styles.success}>
                Чат сохранён.
              </p>
            ) : (
              navigation === 'REPLACE' &&
              state?.created &&
              !draft &&
              !failure && <p role="status">Чат создан.</p>
            )}
            <ChatForm
              input={input}
              create={create}
              issues={issues}
              writable={writable}
              pending={pending || !!detail.error}
              blocked={blocked || (!create && !draft)}
              warning={used && !!chat?.active && !input.active}
              onChange={change}
              onSave={() => void submit()}
            />
          </section>
          <aside>
            {create ? (
              <>
                <h3>Как указать чат</h3>
                <p>
                  Введите ID из Telegram или Max со знаком. После создания канал и ID изменить
                  нельзя.
                </p>
              </>
            ) : (
              <>
                <h3>UUID чата в Prism</h3>
                <code>{base?.id}</code>
                <h3>Получатели</h3>
                {!usage ? (
                  <p>Сведения о связях недоступны.</p>
                ) : usage.recipients.length ? (
                  <ul>
                    {usage.recipients.map((r) => (
                      <li key={r.id}>{r.name}</li>
                    ))}
                  </ul>
                ) : (
                  <p>Нет связанных получателей.</p>
                )}
                <h3>Связанные отчёты</h3>
                <Related reports={usage?.reports} />
                {usage?.run_ids?.map((run) => (
                  <Link key={run} to={linkTo('/runs/:id', { id: run })}>
                    Запуск {run}
                  </Link>
                ))}
                {saved?.affected_reports && (
                  <>
                    <h3>Затронутые отчёты</h3>
                    <Related reports={saved.affected_reports} />
                  </>
                )}
                {writable && (
                  <>
                    {used && (
                      <p>
                        Правки повлияют на будущие доставки. Пока есть связи, удалить чат нельзя.
                      </p>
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
