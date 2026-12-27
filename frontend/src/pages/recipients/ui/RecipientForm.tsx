import { DeliveryWarning } from '../../../shared/ui/DeliveryWarning';
import { useIsMutating, useQuery } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { Fragment } from 'react';
import { Link } from 'react-router';
import { can, useSessionState } from '../../../entities/session';
import { listChats, pages, type ChatChoice, type Recipient } from '../../../shared/api';
import { channels, membershipState } from '../../../shared/recipients';
import { linkTo } from '../../../shared/routes';
import form from '../../../shared/ui/ResourceForm.module.css';
import styles from '../../../shared/ui/Resource.module.css';
import { addressLines, addresses, changeChannel, type issuesFor, type Values } from '../model/form';
import { TopicField } from './TopicField';
import css from './RecipientForm.module.css';

// Иначе при потере фокуса новая плашка может сдвинуть кнопку до отпускания мыши.
function keepAddressFocus(event: React.MouseEvent<HTMLButtonElement>) {
  if (document.activeElement?.matches('input[inputmode="email"]')) event.preventDefault();
}

function labelsFor(type: Values['type']) {
  return {
    name: 'Имя',
    type: 'Канал',
    chat_id: 'Чат',
    thread_id: 'Тема',
    need_delete_after_end_of_day: type === 'tg' ? 'Очищать в конце дня' : 'Удалять в конце дня',
    dest: 'Получатели',
    copy: 'Копия',
    subject: 'Тема',
    body: 'Тело письма',
    remote_path: 'Путь SMB',
  };
}

export function Differences({ input, current }: { input: Values; current: Values }) {
  const labels = labelsFor(input.type);
  const keys = (Object.keys(labels) as (keyof typeof labels)[]).filter(
    (key) => input[key] !== current[key],
  );
  function show(value: string | boolean) {
    return typeof value === 'boolean' ? (value ? 'Да' : 'Нет') : value || '—';
  }
  return (
    <>
      <h3>Сверьте изменения перед повторной записью</h3>
      {keys.length ? (
        <dl className={styles.values}>
          {keys.map((key) => (
            <Fragment key={key}>
              <dt>{labels[key]}</dt>
              <dd>
                В форме — {show(input[key])}
                <br />
                На сервере — {show(current[key])}
              </dd>
            </Fragment>
          ))}
        </dl>
      ) : (
        <p>Значения совпадают.</p>
      )}
    </>
  );
}

type Props = {
  saved?: Recipient;
  input: Values;
  create: boolean;
  issues: ReturnType<typeof issuesFor>;
  writable: boolean;
  pending: boolean;
  blocked: boolean;
  onChange: (value: Values) => void;
  onSave: () => void;
};

export function RecipientForm({
  saved,
  input,
  create,
  issues: allIssues,
  writable,
  pending,
  blocked,
  onChange,
  onSave,
}: Props) {
  const labels = labelsFor(input.type);
  const { version, state, clearFailure } = useSessionState();
  const chatPath = '/api/v1/chats';
  const denied = state.failure?.path === chatPath;
  const messenger = input.type === 'tg' || input.type === 'max';
  const chats = useQuery({
    queryKey: ['chats', version, 'all'],
    refetchOnWindowFocus: true,
    enabled: messenger && !denied && state.status === 'authenticated',
    queryFn: ({ signal }) =>
      pages<ChatChoice>((query) => listChats({ query: { ...query, purpose: 'use' }, signal })),
    retry: false,
    gcTime: 0,
  });
  const options =
    denied || chats.isError
      ? undefined
      : chats.data?.filter((chat) => chat.actions?.use && chat.channel === input.type);
  const selected = options?.find((chat) => chat.id === input.chat_id);
  const sameTarget =
    (saved?.chat_id ?? '') === input.chat_id && String(saved?.thread_id ?? '') === input.thread_id;
  const savedIssue = sameTarget && options ? saved?.delivery_issue : undefined;
  const hiddenTopic = !selected?.actions.view && savedIssue?.reason === 'unavailable';
  const issue = !selected || hiddenTopic ? savedIssue : selected.delivery_issue;
  const creatingTopic =
    useIsMutating({ mutationKey: ['create-topic', version, input.chat_id] }) > 0;
  const topicNeedsView =
    !sameTarget && Number(input.thread_id) > 0 && selected && !selected.actions.view;
  const chatDisabled = !writable || !options?.length;
  const issues = chatDisabled ? allIssues.filter((issue) => issue.key !== 'chat_id') : allIssues;
  const invalidChat =
    messenger &&
    (creatingTopic || topicNeedsView || chatDisabled || (!!input.chat_id && !selected));

  function field(key: keyof typeof labels) {
    const invalid = issues.some((issue) => issue.key === key);
    return {
      id: 'recipient-' + key,
      'aria-invalid': invalid,
      'aria-describedby': invalid ? 'error-' + key : undefined,
    };
  }
  function message(key: keyof typeof labels) {
    const issue = issues.find((issue) => issue.key === key);
    return (
      issue && (
        <p role="alert" id={'error-' + key}>
          {issue.message}
        </p>
      )
    );
  }
  function addressField(key: 'dest' | 'copy') {
    const props = field(key);
    const items = input[key].split('\n');
    const draft = items.pop()!;
    function update(value: string) {
      onChange({ ...input, [key]: value });
    }
    function commit() {
      if (draft) update(addressLines(addresses(input[key])));
    }
    return (
      <div>
        <label htmlFor={props.id}>
          {labels[key]}
          {key === 'dest' && ' *'}
        </label>
        <div className={css.addresses}>
          {items.map((address, index) => (
            <span className={css.address} key={index}>
              <span>{address}</span>
              {writable && (
                <button
                  type="button"
                  aria-label={'Удалить ' + address}
                  onMouseDown={keepAddressFocus}
                  onClick={() => {
                    document.getElementById(props.id)?.focus();
                    const other = key === 'dest' ? 'copy' : 'dest';
                    onChange({
                      ...input,
                      [other]: addressLines(addresses(input[other])),
                      [key]: addressLines(
                        items.filter((_, i) => i !== index),
                        draft,
                      ),
                    });
                  }}
                >
                  <X size={15} aria-hidden />
                </button>
              )}
            </span>
          ))}
          <input
            {...props}
            inputMode="email"
            readOnly={!writable}
            aria-required={key === 'dest'}
            value={draft}
            placeholder={writable ? 'Введите адрес и нажмите Enter' : undefined}
            onChange={(event) => update(addressLines(items, event.target.value))}
            onKeyDown={(event) => {
              if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                event.preventDefault();
                commit();
              }
            }}
            onBlur={(event) => {
              if (event.relatedTarget?.id !== 'recipient-type') commit();
            }}
            onPaste={(event) => {
              const text = event.clipboardData.getData('text');
              if (!writable || !/[\r\n]/.test(text)) return;
              event.preventDefault();
              const { selectionStart, selectionEnd } = event.currentTarget;
              const pasted = draft.slice(0, selectionStart!) + text + draft.slice(selectionEnd!);
              update(addressLines([...items, ...addresses(pasted)]));
            }}
          />
        </div>
        {message(key)}
      </div>
    );
  }
  function text(key: 'name' | 'subject' | 'body' | 'remote_path', rows?: number) {
    const props = {
      ...field(key),
      readOnly: !writable || (key === 'name' && !create),
      required: ['name', 'subject', 'remote_path'].includes(key),
      value: input[key],
      onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
        onChange({ ...input, [key]: event.target.value }),
    };
    return (
      <div>
        <label>
          {labels[key]}
          {props.required && ' *'}
          {rows ? <textarea {...props} rows={rows} /> : <input {...props} />}
        </label>
        {message(key)}
        {key === 'remote_path' && <p>Например, /reports/daily</p>}
      </div>
    );
  }
  return (
    <form
      className={form.form}
      autoComplete="off"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        if (writable && !blocked && !pending && !invalidChat) onSave();
      }}
    >
      {writable && <p>* Обязательные поля</p>}
      {issues.length > 0 && (
        <ul>
          {issues.map(({ key, message }, index) => (
            <li key={index}>
              {Object.hasOwn(labels, key) && !(key === 'thread_id' && input.type === 'max') ? (
                <button
                  type="button"
                  onClick={() => document.getElementById('recipient-' + key)?.focus()}
                >
                  {labels[key as keyof typeof labels]} · {message}
                </button>
              ) : (
                message
              )}
            </li>
          ))}
        </ul>
      )}
      <fieldset disabled={pending}>
        <div className={form.row}>
          {text('name')}
          <div>
            <label>
              Канал
              <select
                {...field('type')}
                disabled={!create || !writable}
                value={input.type}
                onChange={(event) =>
                  onChange(changeChannel(input, event.target.value as Values['type']))
                }
              >
                {Object.entries(channels).map(([type, name]) => (
                  <option key={type} value={type}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
            {message('type')}
          </div>
        </div>
        {!messenger && saved?.delivery_issue && (
          <div role="status">
            <DeliveryWarning issue={{ reason: saved.delivery_issue.reason }} />
          </div>
        )}
        {messenger && (
          <>
            <div>
              <label>
                Чат *
                <select
                  {...field('chat_id')}
                  required
                  value={input.chat_id}
                  disabled={chatDisabled}
                  onChange={(event) => {
                    onChange({ ...input, chat_id: event.target.value, thread_id: '' });
                    void chats.refetch();
                  }}
                >
                  <option value="">Выберите чат</option>
                  {input.chat_id && !selected && (
                    <option value={input.chat_id} disabled>
                      Недоступный чат
                    </option>
                  )}
                  {options?.map((chat) => (
                    <option key={chat.id} value={chat.id}>
                      {chat.title || chat.id} ·{' '}
                      {chat.actions?.view
                        ? membershipState(chat.membership ?? 'unknown').label +
                          (chat.active ? ' · рассылка разрешена' : ' · рассылка запрещена')
                        : !(chat === selected ? issue : chat.delivery_issue)
                          ? 'отправка доступна'
                          : 'отправка приостановлена'}
                    </option>
                  ))}
                </select>
              </label>
              {message('chat_id')}
              {!denied && chats.isPending && <p role="status">Загружаем чаты…</p>}
              {denied ? (
                <button type="button" onClick={() => clearFailure(chatPath)}>
                  Повторить загрузку чатов
                </button>
              ) : (
                chats.error && (
                  <div role="alert">
                    {chats.error.message}
                    <button type="button" onClick={() => void chats.refetch()}>
                      Повторить загрузку чатов
                    </button>
                  </div>
                )
              )}
              {options && input.chat_id && !selected && (
                <p role="alert">Чат недоступен или относится к другому каналу.</p>
              )}
              {selected && (
                <p>
                  {selected.actions?.view ? (
                    <>
                      {!selected.delivery_issue?.chat_id && (
                        <>
                          <Link to={linkTo('/chats/:id', { id: selected.id })}>Открыть чат</Link>
                          {' · '}
                        </>
                      )}
                      <code>{selected.id}</code> ·{' '}
                      {membershipState(selected.membership ?? 'unknown').label}
                    </>
                  ) : (
                    'Чат доступен только для назначения'
                  )}
                </p>
              )}
              {topicNeedsView && writable && (
                <div>
                  <p role="alert">Для отправки в выбранную тему нужен доступ к просмотру чата.</p>
                  <button type="button" onClick={() => onChange({ ...input, thread_id: '' })}>
                    Продолжить без темы
                  </button>
                </div>
              )}
              {issue && (
                <div role="status">
                  <DeliveryWarning issue={issue} />
                </div>
              )}
              {options?.length === 0 && input.type === 'max' && (
                <>
                  <p role="status">
                    Нет доступных чатов MAX. Добавьте бота в чат и обновите список.{' '}
                    {state.status === 'authenticated' && can(state.me, 'administration') ? (
                      <Link
                        to="/integrations?channel=max"
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        Настройки бота MAX
                      </Link>
                    ) : (
                      'Если бот ещё не настроен, обратитесь к администратору.'
                    )}
                  </p>
                  <button
                    type="button"
                    disabled={chats.isFetching}
                    onClick={() => void chats.refetch()}
                  >
                    Обновить список чатов
                  </button>
                </>
              )}
              {options?.length === 0 && input.type === 'tg' && (
                <p>
                  Для этого канала нет чатов. <Link to="/chats">Перейти к чатам</Link>
                </p>
              )}
            </div>
            {input.type === 'tg' ? (
              selected?.actions?.view && (
                <div>
                  <TopicField
                    key={version + ':' + selected.id}
                    chat={selected}
                    field={field('thread_id')}
                    value={input.thread_id}
                    saved={sameTarget}
                    writable={writable}
                    busy={creatingTopic}
                    onSelect={(thread_id) => onChange({ ...input, thread_id })}
                  />
                  {message('thread_id')}
                </div>
              )
            ) : (
              <p>MAX не поддерживает темы.</p>
            )}
            <div>
              <label className={css.cleanup}>
                <input
                  {...field('need_delete_after_end_of_day')}
                  type="checkbox"
                  disabled={!writable}
                  checked={input.need_delete_after_end_of_day}
                  onChange={(event) =>
                    onChange({ ...input, need_delete_after_end_of_day: event.target.checked })
                  }
                />
                {labels.need_delete_after_end_of_day}
              </label>
              {message('need_delete_after_end_of_day')}
            </div>
          </>
        )}
        {input.type === 'email' && (
          <>
            {addressField('dest')}
            {addressField('copy')}
            {text('subject')}
            {text('body', 7)}
          </>
        )}
        {input.type === 'smb' && text('remote_path')}
        {writable && (
          <div className={form.actions}>
            <button
              type="submit"
              className={form.save}
              disabled={blocked || invalidChat}
              onMouseDown={keepAddressFocus}
              onClick={(event) => event.currentTarget.focus()}
            >
              {create ? 'Создать получателя' : 'Сохранить'}
            </button>
          </div>
        )}
      </fieldset>
    </form>
  );
}
