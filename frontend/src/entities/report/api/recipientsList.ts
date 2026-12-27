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

export async function deliveries(
  id: string,
  revision: string,
  text: string | undefined,
  signal: AbortSignal,
) {
  const { recipients = [] } = text ? JSON.parse(text) : {};
  if (!Array.isArray(recipients) || recipients.some((name) => typeof name !== 'string' || !name))
    throw new Error('Проверьте получателей сохранённого отчёта.');
  const { error, response } = await getDeliveryVersion({ path: { id }, signal, parseAs: 'stream' });
  if (!response?.ok) throw readError({ error, response });
  const data = (await readPrecise(response)) as GetDeliveryVersionResponse;
  if (String(data.report_revision) !== revision)
    throw new Error('Отчёт изменился. Загрузите актуальную версию.');
  const people = data.recipients;
  if (!Array.isArray(people) || !data.delivery_version)
    throw new Error('Не удалось проверить состав доставки.');
  if (!text) return data;
  const byName = new Map(people.map((person) => [person.name, person]));
  const ordered = recipients.map((name: string) => {
    const person = byName.get(name);
    if (!person || !Object.hasOwn(channels, person.type))
      throw new Error('Не удалось определить канал получателя «' + name + '».');
    byName.delete(name);
    return person;
  });
  if (ordered.length !== people.length) throw new Error('Состав доставки не совпадает с отчётом.');
  return { ...data, recipients: ordered };
}
