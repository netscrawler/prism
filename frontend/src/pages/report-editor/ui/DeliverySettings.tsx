import { useId } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import { pages, listCrons, type CronChoice } from '../../../shared/api';
import { Link } from 'react-router';
import { linkTo } from '../../../shared/routes';
import { channels } from '../../../shared/recipients';
import styles from './Editor.module.css';
import { recipientsList, RecipientLimit, DisabledCron } from '../../../entities/report';

type Props = {
  recipients: string[];
  crons: string[];
  blocked: boolean;
  onChange: (key: 'recipients' | 'crons', names: string[]) => void;
};

function useChoices(peopleEnabled = true, schedulesEnabled = true) {
  const { version, state, clearFailure } = useSessionState();
  const options = {
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: true,
    refetchOnMount: 'always' as const,
  };
  const people = useQuery({
    ...options,
    enabled: peopleEnabled && state.failure?.path !== '/api/v1/recipients',
    queryKey: ['recipients', version],
    queryFn: ({ signal }) => recipientsList(signal),
  });
  const schedules = useQuery({
    ...options,
    enabled: schedulesEnabled && state.failure?.path !== '/api/v1/crons',
    queryKey: ['crons', version],
    queryFn: ({ signal }) =>
      pages<CronChoice>((query) => listCrons({ query: { ...query, purpose: 'use' }, signal })),
  });

  return { people, schedules, clearFailure };
}

export function useDeliveryReview({
  recipients = [],
  crons = [],
}: {
  recipients?: string[];
  crons?: string[];
}) {
  const { people, schedules } = useChoices(!!recipients.length, !!crons.length);
  const loading =
    (!!recipients.length && people.isFetching) || (!!crons.length && schedules.isFetching);
  function selection(p: typeof people, c: typeof schedules) {
    const targets = new Map((p.error ? [] : p.data)?.map((row) => [row.name, row]));
    const timers = new Map(
      (c.error ? [] : c.data)?.filter((row) => row.actions?.use).map((row) => [row.name, row]),
    );
    return {
      people: recipients.map((name) => targets.get(name)),
      schedules: crons.map((name) => timers.get(name)),
    };
  }
  const current = selection(people, schedules);
  async function unchanged() {
    const [targets, timers] = await Promise.all([
      recipients.length ? people.refetch() : people,
      crons.length ? schedules.refetch() : schedules,
    ]);
    return JSON.stringify(current) === JSON.stringify(selection(targets, timers));
  }
  const warnings = loading ? (
    <p>Проверяем доставку…</p>
  ) : (
    <>
      {recipients.map((name, i) => {
        const row = current.people[i];
        if (!row) return <p key={name}>Не удалось проверить получателя «{name}».</p>;
        return (
          !row.available && (
            <RecipientLimit
              key={name}
              name={name}
              issue={row.delivery_issue ?? { reason: 'unavailable' }}
            />
          )
        );
      })}
      {crons.map((name, i) => {
        const row = current.schedules[i];
        if (!row) return <p key={name}>Не удалось проверить расписание «{name}».</p>;
        return !row.enabled && <DisabledCron key={name} name={name} />;
      })}
    </>
  );
  return { loading, warnings, unchanged, selected: !!(recipients.length || crons.length) };
}

export function DeliverySettings({ recipients, crons, blocked, onChange }: Props) {
  const { people, schedules, clearFailure } = useChoices();
  const prefix = useId();
  function list(key: 'recipients' | 'crons') {
    const cron = key === 'crons';
    const selected = cron ? crons : recipients;
    const { data, error, isFetching, refetch } = cron ? schedules : people;
    const choices = new Map<string, { label: string; id?: string; warning?: React.ReactNode }>();
    if (!error)
      for (const row of data ?? []) {
        if (!row.actions?.use) continue;
        let label: string;
        let warning;
        if ('type' in row) {
          label = channels[row.type];
          if (row.available === false) {
            label += ' · отправка недоступна';
            warning = <RecipientLimit issue={row.delivery_issue ?? { reason: 'unavailable' }} />;
          }
        } else {
          if (!row.enabled) warning = <DisabledCron name={row.name} />;
          label = row.enabled ? 'включено' : 'выключено';
        }
        choices.set(row.name, { id: row.actions?.view ? row.id : undefined, label, warning });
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
          const warningId = checked && choice?.warning ? prefix + key + index : undefined;
          return (
            <div key={name}>
              <div className={styles.delivery}>
                <label>
                  <input
                    type="checkbox"
                    name={checked ? '/' + key + '/' + index : undefined}
                    checked={checked}
                    disabled={cron && blocked && !checked}
                    aria-invalid={conflict || missing}
                    aria-describedby={warningId}
                    onChange={() => {
                      if (!checked) void refetch();
                      onChange(
                        key,
                        checked ? selected.filter((item) => item !== name) : [...selected, name],
                      );
                    }}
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
              {warningId && <div id={warningId}>{choice?.warning}</div>}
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
