import { DeliveryWarning } from '../../../shared/ui/DeliveryWarning';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import type { ChatChoice, ListChatTopicsResponse, readError } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import form from '../../../shared/ui/ResourceForm.module.css';
import { createTopic, readTopics } from '../api/recipients';
import css from './RecipientForm.module.css';

const reasons = {
  not_forum: 'В этом чате темы отключены.',
  topic_rejected: 'Telegram отклонил создание темы. Проверьте права бота и настройки чата.',
  bot_forbidden: 'Для создания тем боту нужно право «Управление темами».',
  forbidden: 'Недостаточно прав для создания тем.',
  not_member: 'Участие бота в чате не подтверждено.',
  unavailable: 'Не удалось проверить права бота. Обновите список позже.',
};

type Props = {
  chat: ChatChoice;
  field: React.ComponentProps<'select'>;
  value: string;
  saved: boolean;
  writable: boolean;
  busy: boolean;
  onSelect: (value: string) => void;
};

export function TopicField({ chat, value, saved, field, writable, busy, onSelect }: Props) {
  const { version, state, clearFailure } = useSessionState();
  const client = useQueryClient();
  const path = '/api/v1/chats/' + chat.id + '/topics';
  const denied = state.failure?.path === path;
  const queryKey = ['topics', version, chat.id];
  const topics = useQuery<ListChatTopicsResponse, ReturnType<typeof readError>>({
    queryKey,
    refetchOnWindowFocus: true,
    queryFn: ({ signal }) => readTopics(chat.id, signal),
    enabled: !denied && state.status === 'authenticated',
    retry: false,
    gcTime: 0,
  });
  const list = denied || topics.error ? undefined : topics.data;
  const counts = new Map<string, number>();
  for (const { name } of list?.items ?? []) counts.set(name, (counts.get(name) ?? 0) + 1);
  const [name, setName] = useState<string>();
  const [confirm, setConfirm] = useState(false);
  const title = name?.trim() ?? '';
  const input = useRef<HTMLInputElement>(null);
  const select = useRef<HTMLSelectElement>(null);
  const editing = name !== undefined;
  const wasBusy = useRef(false);
  useLayoutEffect(() => {
    if (!busy && editing) input.current?.focus();
    if (wasBusy.current && !busy && !editing) select.current?.focus();
    wasBusy.current = busy;
  }, [editing, busy]);

  const create = useMutation({
    mutationKey: ['create-topic', version, chat.id],
    networkMode: 'always',
    gcTime: 0,
    retry: false,
    mutationFn: (title: string) => createTopic(chat.id, title),
    onSuccess(topic) {
      if (!select.current || !writable) return;
      client.setQueryData<ListChatTopicsResponse>(
        queryKey,
        (old) => old && { ...old, items: [...old.items, topic] },
      );
      onSelect(String(topic.thread_id));
      setName(undefined);
    },
  });
  const failure = create.error as ReturnType<typeof readError> | null;
  const uncertain =
    failure &&
    failure.code !== 'telegram_unavailable' &&
    failure.code !== 'ldap_unavailable' &&
    (!failure.status || failure.status >= 500 || failure.code === 'topic_pending');
  const invalidName = failure?.fields?.some((field) => (field.path ?? field.field) === '/name');
  let error = failure?.message;
  if (invalidName) error = 'Название темы должно содержать от 1 до 128 символов.';
  else if (failure?.code === 'idempotency_conflict')
    error = 'Запрос уже использован для другой темы. Проверьте список тем.';
  else if (uncertain)
    error = 'Неизвестно, создана ли тема. Проверьте чат в Telegram и обновите список.';
  else if (failure?.code === 'ldap_unavailable')
    error = 'Не удалось проверить ваши права. Повторите попытку позже.';
  else if (failure?.code === 'telegram_unavailable')
    error = 'Не удалось проверить права бота. Повторите попытку позже.';
  else if (failure?.code && Object.hasOwn(reasons, failure.code))
    error = reasons[failure.code as keyof typeof reasons];
  const current = list?.items.find((t) => String(t.thread_id) === value);
  const missing = value && value !== '0' && !current;
  const unavailable = list && list.creation !== 'allowed' && reasons[list.creation];
  const tooLong = Array.from(title).length > 128;
  const canCreate = writable && chat.actions?.edit && list?.creation === 'allowed';
  const canConfirm =
    canCreate &&
    !busy &&
    !topics.isFetching &&
    !!title &&
    !tooLong &&
    !(uncertain && create.variables === title);
  const unsupported = list?.creation === 'not_forum';

  return (
    <>
      <div className={form.row + ' ' + css.topicRow}>
        <label>
          Тема
          <select
            {...field}
            ref={select}
            value={value === '0' ? '' : value}
            disabled={!writable || busy || !list || (unsupported && !value)}
            onChange={(event) => onSelect(event.target.value)}
          >
            <option value="">Без темы</option>
            {missing && (
              <option value={value} disabled>
                {saved ? 'Назначенная тема' : 'Выбранная тема'}
                {list && ' не найдена'}
              </option>
            )}
            {list?.items.map((topic) => (
              <option
                key={topic.thread_id}
                value={topic.thread_id}
                disabled={topic.closed || unsupported}
              >
                {topic.name}
                {counts.get(topic.name)! > 1 && ' · №' + topic.thread_id}
                {topic.closed && ' (закрыта)'}
              </option>
            ))}
          </select>
        </label>
        <button
          type="button"
          disabled={topics.isFetching || busy}
          onClick={() => (denied ? clearFailure(path) : void topics.refetch())}
        >
          Обновить темы
        </button>
        {canCreate && !editing && (
          <button type="button" disabled={busy || topics.isFetching} onClick={() => setName('')}>
            Создать тему
          </button>
        )}
      </div>
      {topics.isFetching && <p role="status">Загружаем темы…</p>}
      {!denied && topics.error && <div role="alert">{topics.error.message}</div>}
      {!chat.delivery_issue && current?.closed && (
        <div role="status">
          <DeliveryWarning issue={{ reason: 'topic_closed' }} />
        </div>
      )}
      {!chat.delivery_issue && missing && list && (
        <p role="status">
          {saved
            ? 'Статус назначенной темы неизвестен. Попробуем отправить по сохранённому адресу.'
            : 'Для назначения нужна открытая тема из списка. Обновите список или выберите другую тему.'}
        </p>
      )}
      {unavailable && <p>{unavailable}</p>}
      {list && !unsupported && (
        <p>
          {!list.items.length && 'Пока нет известных тем. '}
          Список тем может быть неполным.{' '}
          {writable && chat.actions?.edit && (
            <>
              Чтобы добавить существующую тему, отправьте боту <code>/topic Название</code> в этой
              теме и обновите список.
            </>
          )}
        </p>
      )}
      {editing && canCreate && (
        <div className={form.row + ' ' + css.topicRow}>
          <label>
            Название темы *
            <input
              required
              aria-invalid={tooLong || !!invalidName}
              aria-describedby={tooLong || invalidName ? 'topic-name-error' : undefined}
              ref={input}
              value={name}
              disabled={busy}
              onChange={(event) => {
                if (invalidName) create.reset();
                setName(event.target.value);
              }}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                  event.preventDefault();
                  if (canConfirm) setConfirm(true);
                }
              }}
            />
          </label>
          <button type="button" disabled={!canConfirm} onClick={() => setConfirm(true)}>
            Продолжить
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              if (!uncertain) create.reset();
              setName(undefined);
              select.current?.focus();
            }}
          >
            Отмена
          </button>
        </div>
      )}
      {tooLong && (
        <p role="alert" id="topic-name-error">
          Введите не больше 128 символов.
        </p>
      )}
      {confirm && canCreate && (
        <Confirm
          title="Создать тему?"
          action="Создать тему"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            if (canConfirm) create.mutate(title);
          }}
        >
          <p>
            В чате «{chat.title || 'Telegram'}» ({chat.id}) появится тема «{title}». Если отменить
            создание или правку получателя, тема останется в Telegram.
          </p>
        </Confirm>
      )}
      {busy && <p role="status">Создаём тему…</p>}
      {failure && (
        <div role="alert" id={invalidName ? 'topic-name-error' : undefined}>
          {error}
        </div>
      )}
    </>
  );
}
