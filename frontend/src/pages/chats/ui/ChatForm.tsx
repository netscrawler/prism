import { Fragment } from 'react';
import { TriangleAlert } from 'lucide-react';
import type { ChatInput } from '../../../shared/api';
import form from '../../../shared/ui/ResourceForm.module.css';
import styles from '../../../shared/ui/Resource.module.css';
import type { Failure } from '../api/chats';
import css from './ChatForm.module.css';

const labels = {
  channel: 'Канал',
  chat_id: 'ID платформы',
  type: 'Тип чата',
  title: 'Название',
  description: 'Описание',
  active: 'Рассылка',
};
export const editableFields = ['type', 'title', 'description', 'active'] as const;

export function values(chat?: ChatInput): ChatInput {
  return {
    channel: chat?.channel ?? 'tg',
    chat_id: chat?.chat_id ?? '',
    type: chat?.type ?? '',
    title: chat?.title ?? null,
    description: chat?.description ?? null,
    active: chat?.active ?? false,
  };
}
export function issuesFor(input: ChatInput, validate: boolean, failure?: Failure) {
  const issues = (failure?.fields ?? []).map((field) => ({
    key: field.path?.slice(1) || field.field || '',
    message:
      (field.path ?? field.field) === '/type'
        ? 'Проверьте тип чата.'
        : (field.message ?? 'Проверьте значение.'),
  }));
  if (validate) {
    if (!input.type.trim() || Array.from(input.type).length > 50)
      issues.push({ key: 'type', message: 'Укажите тип от 1 до 50 символов.' });
    if (Array.from(input.title ?? '').length > 255)
      issues.push({ key: 'title', message: 'Не более 255 символов.' });
  }
  return issues;
}

export function Differences({ input, current }: { input: ChatInput; current: ChatInput }) {
  function show(value: unknown) {
    return typeof value === 'boolean' ? (value ? 'Разрешена' : 'Запрещена') : String(value ?? '—');
  }
  const fields = editableFields.filter((k) => current[k] !== input[k]);
  return (
    <>
      <h3>Сверьте изменения перед повторной записью</h3>
      {fields.length ? (
        <dl className={styles.values}>
          {fields.map((key) => (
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
  input: ChatInput;
  issues: ReturnType<typeof issuesFor>;
  writable: boolean;
  pending: boolean;
  blocked: boolean;
  warning: boolean;
  onChange: (value: ChatInput) => void;
  onSave: () => void;
};

export function ChatForm({
  input,
  issues,
  writable,
  pending,
  blocked,
  warning,
  onChange,
  onSave,
}: Props) {
  function messages(key: keyof ChatInput) {
    return issues
      .filter((i) => i.key === key)
      .map((i, n) => (
        <p key={n} role="alert">
          {i.message}
        </p>
      ));
  }
  function field(key: keyof ChatInput) {
    return { id: 'chat-' + key, 'aria-invalid': issues.some((i) => i.key === key) };
  }
  return (
    <form
      className={form.form}
      autoComplete="off"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        onSave();
      }}
    >
      {issues.length > 0 && (
        <ul>
          {issues.map(({ key, message }, index) => (
            <li key={index}>
              {Object.hasOwn(labels, key) ? (
                <button
                  type="button"
                  onClick={() => document.getElementById('chat-' + key)?.focus()}
                >
                  {labels[key as keyof ChatInput]} · {message}
                </button>
              ) : (
                message
              )}
            </li>
          ))}
        </ul>
      )}
      <fieldset disabled={pending || !writable}>
        <div className={css.identity}>
          <div>
            <label>
              Канал
              <input
                {...field('channel')}
                value={input.channel === 'tg' ? 'Telegram' : 'Max'}
                readOnly
              />
            </label>
            {messages('channel')}
          </div>
          <div>
            <label>
              ID платформы
              <input {...field('chat_id')} readOnly value={input.chat_id} />
            </label>
            {messages('chat_id')}
          </div>
        </div>
        <div>
          <label>
            Тип чата *
            <input
              {...field('type')}
              required
              placeholder="Например, supergroup"
              value={input.type}
              onChange={(e) => onChange({ ...input, type: e.target.value })}
            />
          </label>
          {messages('type')}
        </div>
        <div>
          <label>
            Название
            <input
              {...field('title')}
              value={input.title ?? ''}
              onChange={(e) => onChange({ ...input, title: e.target.value || null })}
            />
          </label>
          {messages('title')}
        </div>
        <div>
          <label>
            Описание
            <textarea
              {...field('description')}
              rows={3}
              value={input.description ?? ''}
              onChange={(e) => onChange({ ...input, description: e.target.value || null })}
            />
          </label>
          {messages('description')}
        </div>
        <div>
          <label className={css.active}>
            <input
              {...field('active')}
              type="checkbox"
              checked={input.active}
              onChange={(e) => onChange({ ...input, active: e.target.checked })}
            />
            Разрешить рассылку
          </label>
          {messages('active')}
        </div>
        {warning && (
          <p role="alert">
            <TriangleAlert size={15} aria-hidden /> После отключения новые сообщения не будут
            доставляться в этот чат.
          </p>
        )}
        {writable && (
          <div className={form.actions}>
            <button type="submit" className={form.save} disabled={blocked}>
              Сохранить
            </button>
            <p>* Обязательные поля</p>
          </div>
        )}
      </fieldset>
    </form>
  );
}
