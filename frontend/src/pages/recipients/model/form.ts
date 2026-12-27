import type { Recipient, RecipientInput } from '../../../shared/api';
import type { Failure } from '../api/recipients';

// Последняя строка хранит незавершённый ввод, предыдущие показаны плашками.
export function addressLines(items: string[], draft = '') {
  return [...items, draft].join('\n');
}

export function values(recipient?: Recipient) {
  return {
    name: recipient?.name ?? '',
    type: recipient?.type ?? 'tg',
    chat_id: recipient?.chat_id ?? '',
    telegramChatId: '',
    telegramThreadId: '',
    maxChatId: '',
    thread_id: String(recipient?.thread_id ?? ''),
    need_delete_after_end_of_day: recipient?.need_delete_after_end_of_day ?? false,
    dest: addressLines(recipient?.email?.dest ?? []),
    copy: addressLines(recipient?.email?.copy ?? []),
    subject: recipient?.email?.subject ?? '',
    body: recipient?.email?.body ?? '',
    remote_path: recipient?.remote_path ?? '',
  };
}

export type Values = ReturnType<typeof values>;

export function changeChannel(input: Values, type: Values['type']): Values {
  const next = { ...input, type, chat_id: '', thread_id: '' };
  if (input.type === 'tg') {
    next.telegramChatId = input.chat_id;
    next.telegramThreadId = input.thread_id;
  }
  if (input.type === 'max') next.maxChatId = input.chat_id;
  if (type === 'tg') {
    next.chat_id = next.telegramChatId;
    next.thread_id = next.telegramThreadId;
    next.telegramChatId = '';
    next.telegramThreadId = '';
  }
  if (type === 'max') {
    next.chat_id = next.maxChatId;
    next.maxChatId = '';
  }
  return next;
}

export function addresses(text: string) {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
}

export function toInput(input: Values): RecipientInput {
  const { name, type, chat_id, need_delete_after_end_of_day, thread_id, remote_path } = input;
  if (type === 'smb') return { name, type, remote_path };
  if (type === 'email') {
    return {
      name,
      type,
      email: {
        dest: addresses(input.dest),
        copy: addresses(input.copy),
        subject: input.subject,
        body: input.body || null,
      },
    };
  }
  return {
    name,
    type,
    chat_id,
    need_delete_after_end_of_day,
    thread_id: type === 'tg' && thread_id ? Number(thread_id) : undefined,
  };
}

export function issuesFor(input: Values, validate: boolean, failure?: Failure) {
  const issues = (failure?.fields ?? []).map((field) => {
    const key = (field.path || field.field || '').replace(/^\/?(email\/)?/, '');
    let message = field.message ?? 'Проверьте значение.';
    if (key === 'chat_id') message = 'Выберите существующий чат выбранного канала.';
    if (key === 'thread_id')
      message =
        input.type === 'max'
          ? 'MAX не поддерживает темы.'
          : 'Тема недоступна. Обновите список и выберите другую тему.';
    if (key === 'dest' || key === 'copy')
      message = 'Проверьте адреса электронной почты. Укажите их без имён.';
    return { key, message };
  });
  if (failure?.error === 'entity_key_conflict')
    issues.push({ key: 'name', message: 'Получатель с таким именем уже существует.' });
  if (!validate) return issues;
  const { name, type } = input;
  if (
    !name ||
    Array.from(name).length > 128 ||
    /^\p{White_Space}|\p{White_Space}$|\p{Cc}/u.test(name)
  )
    issues.push({
      key: 'name',
      message: 'Введите от 1 до 128 символов без пробелов по краям и управляющих символов.',
    });
  if ((type === 'tg' || type === 'max') && !input.chat_id)
    issues.push({ key: 'chat_id', message: 'Выберите чат.' });
  if (type === 'email') {
    if (!input.dest.trim())
      issues.push({ key: 'dest', message: 'Укажите хотя бы одного адресата.' });
    if (!input.subject.trim()) issues.push({ key: 'subject', message: 'Укажите тему письма.' });
  }
  if (type === 'smb') {
    if (!input.remote_path.trim()) issues.push({ key: 'remote_path', message: 'Укажите путь SMB' });
    else if (input.remote_path.includes('\0'))
      issues.push({ key: 'remote_path', message: 'Укажите путь SMB без нулевого символа.' });
  }
  return issues;
}
