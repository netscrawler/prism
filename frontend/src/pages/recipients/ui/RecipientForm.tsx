import { useQuery } from '@tanstack/react-query';
import { Fragment } from 'react';
import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { listChats, pages, type Chat } from '../../../shared/api';
import { channels } from '../../../shared/recipients';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import form from '../../../shared/ui/ResourceForm.module.css';
import styles from '../../../shared/ui/Resource.module.css';
import { values, type issuesFor, type Values } from '../model/form';
import css from './RecipientForm.module.css';

const labels = {
  name: 'Имя',
  type: 'Канал',
  chat_id: 'Чат',
  thread_id: 'ID темы',
  need_delete_after_end_of_day: 'Удалять в конце дня',
  dest: 'Адресаты',
  copy: 'Копии',
  subject: 'Тема письма',
  body: 'Шаблон письма',
  remote_path: 'Путь SMB',
};

export function Differences({ input, current }: { input: Values; current: Values }) {
  const keys = (Object.keys(labels) as (keyof Values)[]).filter(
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
  input,
  create,
  issues,
  writable,
  pending,
  blocked,
  onChange,
  onSave,
}: Props) {
  const { version, state, clearFailure } = useSessionState();
  const chatPath = '/api/v1/chats';
  const denied = state.failure?.path === chatPath;
  const messenger = input.type === 'tg' || input.type === 'max';
  const chats = useQuery({
    queryKey: ['chats', version, 'all'],
    enabled: messenger && !denied && state.status === 'authenticated',
    queryFn: ({ signal }) => pages<Chat>((query) => listChats({ query, signal })),
    retry: false,
    gcTime: 0,
  });
  const options =
    denied || chats.isError ? undefined : chats.data?.filter((chat) => chat.channel === input.type);
  const selected = options?.find((chat) => chat.id === input.chat_id);
  const invalidChat =
    messenger && (denied || chats.isPending || chats.isError || (!!input.chat_id && !selected));

  function field(key: keyof Values) {
    const invalid = issues.some((issue) => issue.key === key);
    return {
      id: 'recipient-' + key,
      'aria-invalid': invalid,
      'aria-describedby': invalid ? 'error-' + key : undefined,
    };
  }
  function message(key: keyof Values) {
    const issue = issues.find((issue) => issue.key === key);
    return (
      issue && (
        <p role="alert" id={'error-' + key}>
          {issue.message}
        </p>
      )
    );
  }
  function text(
    key: Exclude<keyof Values, 'type' | 'chat_id' | 'need_delete_after_end_of_day'>,
    rows?: number,
  ) {
    const props = {
      ...field(key),
      readOnly: !writable || (key === 'name' && !create),
      required: ['name', 'dest', 'subject', 'remote_path'].includes(key),
      value: input[key],
      onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
        onChange({ ...input, [key]: event.target.value }),
    };
    return (
      <div>
        <label>
          {labels[key]}
          {props.required && ' *'}
          {rows ? (
            <textarea {...props} rows={rows} />
          ) : (
            <input {...props} inputMode={key === 'thread_id' ? 'numeric' : undefined} />
          )}
        </label>
        {message(key)}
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
      {issues.length > 0 && (
        <ul>
          {issues.map(({ key, message }, index) => (
            <li key={index}>
              {Object.hasOwn(labels, key) && !(key === 'thread_id' && input.type === 'max') ? (
                <button
                  type="button"
                  onClick={() => document.getElementById('recipient-' + key)?.focus()}
                >
                  {labels[key as keyof Values]} · {message}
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
                  onChange({
                    ...values(),
                    name: input.name,
                    type: event.target.value as Values['type'],
                  })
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
        {messenger && (
          <>
            <div>
              <label>
                Чат *
                <select
                  {...field('chat_id')}
                  required
                  value={input.chat_id}
                  disabled={!writable || !options?.length}
                  onChange={(event) => onChange({ ...input, chat_id: event.target.value })}
                >
                  <option value="">Выберите чат</option>
                  {input.chat_id && !selected && (
                    <option value={input.chat_id} disabled>
                      {input.chat_id}
                    </option>
                  )}
                  {options?.map((chat) => (
                    <option key={chat.id} value={chat.id}>
                      {chat.title || chat.type} · {chat.chat_id} ·{' '}
                      {chat.active ? 'активен' : 'отключён'}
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
                    {'requestId' in chats.error && typeof chats.error.requestId === 'string' && (
                      <RequestId requestId={chats.error.requestId} />
                    )}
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
                <p className={!selected.active ? styles.warning : undefined}>
                  <Link to={linkTo('/chats/:id', { id: selected.id })}>Открыть чат</Link>
                  {' · '}
                  <code>{selected.chat_id}</code> · {selected.active ? 'активен' : 'отключён'}
                </p>
              )}
              {options?.length === 0 && (
                <p>
                  Для этого канала нет чатов. <Link to="/chats">Перейти к чатам</Link>
                </p>
              )}
            </div>
            {input.type === 'tg' ? text('thread_id') : <p>MAX не поддерживает темы.</p>}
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
                Удалять в конце дня
              </label>
              {message('need_delete_after_end_of_day')}
            </div>
          </>
        )}
        {input.type === 'email' && (
          <>
            <p>Укажите по одному адресу в строке, без имени получателя.</p>
            <div className={form.row}>
              {text('dest', 3)}
              {text('copy', 3)}
            </div>
            {text('subject')}
            {text('body', 7)}
          </>
        )}
        {input.type === 'smb' && text('remote_path')}
        {writable && (
          <div className={form.actions}>
            <button type="submit" className={form.save} disabled={blocked || invalidChat}>
              {create ? 'Создать получателя' : 'Сохранить'}
            </button>
            <p>* Обязательные поля</p>
          </div>
        )}
      </fieldset>
    </form>
  );
}
