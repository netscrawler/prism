import { useQuery } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import { pages, listCrons, type Cron } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import { Link } from 'react-router';
import { linkTo } from '../../../shared/routes';
import { channels } from '../../../shared/recipients';
import styles from './Editor.module.css';
import { recipientsList } from '../../../entities/report';

type Props = {
  recipients: string[];
  crons: string[];
  blocked: boolean;
  onChange: (key: 'recipients' | 'crons', names: string[]) => void;
};

export function DeliverySettings({ recipients, crons, blocked, onChange }: Props) {
  const { version, state, clearFailure } = useSessionState();
  const options = { retry: false, gcTime: 0, refetchOnWindowFocus: true };
  const people = useQuery({
    ...options,
    enabled: state.failure?.path !== '/api/v1/recipients',
    queryKey: ['recipients', version],
    queryFn: ({ signal }) => recipientsList(signal),
  });
  const schedules = useQuery({
    ...options,
    enabled: state.failure?.path !== '/api/v1/crons',
    queryKey: ['crons', version],
    queryFn: async ({ signal }) => {
      const rows = await pages<Cron>((query) => listCrons({ query, signal }));
      return rows.map(({ id, name, enabled, event_type }) => ({ id, name, enabled, event_type }));
    },
  });

  function list(key: 'recipients' | 'crons') {
    const cron = key === 'crons';
    const selected = cron ? crons : recipients;
    const { data, error, isFetching } = cron ? schedules : people;
    const choices = new Map<string, { label: string; id?: string }>();
    if (!error)
      for (const row of data ?? []) {
        choices.set(row.name, {
          id: row.id,
          label:
            'type' in row
              ? channels[row.type]
              : (row.enabled ? 'включено' : 'выключено') +
                ' · ' +
                (row.event_type === 0 ? 'генерация отчёта' : 'удаление сообщений'),
        });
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
          const choice = choices.get(name);
          return (
            <div key={name} className={styles.delivery}>
              <label>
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
                {name} · {choice?.label ?? (missing ? 'нет в списке' : 'не проверено')}
                {conflict && ' · Конфликт. Снимите расписание или задайте значение по умолчанию.'}
              </label>
              {choice?.id && (
                <Link
                  to={linkTo(cron ? '/crons/:id' : '/recipients/:id', { id: choice.id })}
                  aria-label={(cron ? 'Открыть расписание ' : 'Открыть получателя ') + name}
                >
                  Открыть
                </Link>
              )}
            </div>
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
