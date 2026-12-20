import { pages, listRecipients, type Recipient } from '../../../shared/api';

import { channels } from '../../../shared/recipients';

export async function recipientsList(signal: AbortSignal) {
  const rows = await pages<Recipient>((query) => listRecipients({ query, signal }));
  return rows.map(({ id, name, type }) => ({ id, name, type }));
}

export async function deliveries(text: string, signal: AbortSignal) {
  const { recipients = [] } = JSON.parse(text);
  if (!Array.isArray(recipients) || recipients.some((name) => typeof name !== 'string' || !name))
    throw new Error('Проверьте получателей сохранённого отчёта.');
  if (!recipients.length) return [];
  const people = await recipientsList(signal);
  return recipients.map((name: string) => {
    const matches = people.filter((p) => p.name === name);
    const type = matches[0]?.type;
    if (matches.length !== 1 || !type || !Object.hasOwn(channels, type))
      throw new Error('Не удалось определить канал получателя «' + name + '».');
    return name + ' · ' + channels[type];
  });
}
