import {
  pages,
  listRecipients,
  getDeliveryVersion,
  readError,
  type GetDeliveryVersionResponse,
  type Recipient,
  type RecipientChoice,
} from '../../../shared/api';

import { readPrecise } from './precise';
import { channels } from '../../../shared/recipients';

export async function recipientsList(signal: AbortSignal) {
  const rows = await pages<Recipient | RecipientChoice>((query) =>
    listRecipients({ query: { ...query, purpose: 'use' }, signal }),
  );
  return rows.filter((row): row is RecipientChoice => 'available' in row && row.actions?.use);
}

export async function deliveries(id: string, revision: string, text: string, signal: AbortSignal) {
  const { recipients = [] } = JSON.parse(text);
  if (!Array.isArray(recipients) || recipients.some((name) => typeof name !== 'string' || !name))
    throw new Error('Проверьте получателей сохранённого отчёта.');
  if (!recipients.length) return [];
  const { error, response } = await getDeliveryVersion({ path: { id }, signal, parseAs: 'stream' });
  if (!response?.ok) throw readError({ error, response });
  const data = (await readPrecise(response)) as GetDeliveryVersionResponse;
  if (String(data.report_revision) !== revision)
    throw new Error('Отчёт изменился. Загрузите актуальную версию.');
  const people = data.recipients;
  return recipients.map((name: string) => {
    const matches = people.filter((p) => p.name === name);
    const type = matches[0]?.type;
    if (matches.length !== 1 || !type || !Object.hasOwn(channels, type))
      throw new Error('Не удалось определить канал получателя «' + name + '».');
    return name + ' · ' + channels[type];
  });
}
