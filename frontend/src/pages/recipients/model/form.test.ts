import { expect, it } from 'vitest';
import { changeChannel, issuesFor, toInput, values } from './form';

it('сохраняет ввод каждого канала и отправляет только выбранный', () => {
  const name = 'Смена';
  const telegram = { ...values(), name, chat_id: 'tg-chat', thread_id: '42' };
  const max = { ...changeChannel(telegram, 'max'), chat_id: 'max-chat' };
  const email = {
    ...changeChannel(max, 'email'),
    dest: 'a@example.org\nb@example.org',
    copy: 'c@example.org',
    subject: 'Сводка',
    body: 'Итоги\nдня',
  };
  const draft = { ...changeChannel(email, 'smb'), remote_path: '/reports/daily' };
  expect(toInput(draft)).toEqual({ name, type: 'smb', remote_path: '/reports/daily' });
  expect(toInput(changeChannel(draft, 'email'))).toEqual({
    name,
    type: 'email',
    email: {
      dest: ['a@example.org', 'b@example.org'],
      copy: ['c@example.org'],
      subject: email.subject,
      body: email.body,
    },
  });
  const restored = changeChannel(draft, 'max');
  expect(toInput(restored)).toEqual({
    name,
    type: 'max',
    chat_id: 'max-chat',
    need_delete_after_end_of_day: false,
  });
  expect(toInput(changeChannel({ ...restored, need_delete_after_end_of_day: true }, 'tg'))).toEqual(
    {
      name,
      type: 'tg',
      chat_id: 'tg-chat',
      thread_id: 42,
      need_delete_after_end_of_day: true,
    },
  );
});

it.each([
  ['', 'Укажите путь SMB'],
  ['   ', 'Укажите путь SMB'],
  ['/reports/\0daily', 'Укажите путь SMB без нулевого символа.'],
])('поясняет ошибку пути SMB %j', (remote_path, message) => {
  const input = { ...values(), name: 'Смена', type: 'smb' as const, remote_path };
  expect(issuesFor(input, true)).toEqual([{ key: 'remote_path', message }]);
});
