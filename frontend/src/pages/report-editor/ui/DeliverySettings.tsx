import { useQuery } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import { listCrons, listRecipients, type Cron, type Recipient } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import { pages } from '../api/pages';

type Props = {
  recipients: string[];
  crons: string[];
  blocked: boolean;
  onChange: (key: 'recipients' | 'crons', names: string[]) => void;
};

const channels = { tg: 'Telegram', max: 'MAX', email: 'Email', smb: 'SMB' };

export function DeliverySettings({ recipients, crons, blocked, onChange }: Props) {
  const { version, clearFailure } = useSessionState();
  const options = { retry: false, gcTime: 0, refetchOnWindowFocus: true };
  const people = useQuery({
    ...options,
    queryKey: ['recipients', version],
    queryFn: async ({ signal }) => {
      const rows = await pages<Recipient>((query) => listRecipients({ query, signal }));
      return rows.map(({ name, type }) => ({ name, type }));
    },
  });
  const schedules = useQuery({
    ...options,
    queryKey: ['crons', version],
    queryFn: async ({ signal }) => {
      const rows = await pages<Cron>((query) => listCrons({ query, signal }));
      return rows.map(({ name, enabled, event_type }) => ({ name, enabled, event_type }));
    },
  });

  function list(key: 'recipients' | 'crons') {
    const cron = key === 'crons';
    const selected = cron ? crons : recipients;
    const { data, error, isFetching } = cron ? schedules : people;
    const choices = new Map<string, string>();
    if (!error)
      for (const row of data ?? []) {
        choices.set(
          row.name,
          'type' in row
            ? channels[row.type]
            : (row.enabled ? 'включено' : 'выключено') +
                ' · ' +
                (row.event_type === 0 ? 'генерация отчёта' : 'удаление сообщений'),
        );
      }
    const names = new Set([...choices.keys(), ...selected]);
    return (
      <fieldset name={'/' + key} tabIndex={-1}>
        <legend>{cron ? 'Расписания' : 'Получатели'}</legend>
        {cron && blocked && (
          <p role="alert">
            Без значения по умолчанию для обязательного параметра нельзя назначить расписание и
            выдать публичную ссылку. Бот направит в кабинет.
          </p>
        )}
        {isFetching && <p role="status">{data ? 'Обновление…' : 'Загрузка…'}</p>}
        {error ? (
          <div role="alert">
            <p>{error.message} Обновите списки.</p>
            {'requestId' in error && typeof error.requestId === 'string' && (
              <RequestId requestId={error.requestId} />
            )}
          </div>
        ) : (
          data?.length === 0 && <p>{cron ? 'Нет расписаний.' : 'Нет получателей.'}</p>
        )}
        {Array.from(names, (name) => {
          const index = selected.indexOf(name);
          const checked = index !== -1;
          const conflict = cron && blocked && checked;
          const missing = !!data && !error && !choices.has(name);
          return (
            <label key={name}>
              <input
                type="checkbox"
                name={checked ? '/' + key + '/' + index : undefined}
                checked={checked}
                disabled={cron && blocked && !checked}
                aria-invalid={conflict || missing}
                onChange={() =>
                  onChange(
                    key,
                    checked ? selected.filter((item) => item !== name) : [...selected, name],
                  )
                }
              />
              {name} · {choices.get(name) ?? (missing ? 'нет в списке' : 'не проверено')}
              {conflict && ' · Конфликт. Снимите расписание или задайте значение по умолчанию.'}
            </label>
          );
        })}
      </fieldset>
    );
  }

  return (
    <>
      {list('recipients')}
      {list('crons')}
      <button
        type="button"
        disabled={people.isFetching || schedules.isFetching}
        onClick={() => {
          clearFailure('/api/v1/recipients');
          clearFailure('/api/v1/crons');
          void people.refetch();
          void schedules.refetch();
        }}
      >
        Обновить списки
      </button>
    </>
  );
}
