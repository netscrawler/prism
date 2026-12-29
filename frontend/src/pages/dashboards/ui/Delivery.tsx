import { CalendarClock } from 'lucide-react';
import { useState } from 'react';
import { recipientsList } from '../../../entities/report';
import { can, useSession, useSessionState } from '../../../entities/session';
import {
  deleteDashboardDelivery,
  getDashboardDelivery,
  listCrons,
  pages,
  readError,
  setDashboardDelivery,
  type CronChoice,
  type DashboardDelivery,
  type DashboardExport,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { channels } from '../../../shared/recipients';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import css from './Viewer.module.css';

type Format = DashboardDelivery['snapshot']['format'];

export function DeliveryButton({ open }: { open: () => void }) {
  if (!can(useSession(), 'read_delivery')) return null;
  return (
    <button onClick={open}>
      <CalendarClock size={15} aria-hidden />
      По расписанию
    </button>
  );
}

function filters(values: DashboardExport['values']) {
  return (
    Object.entries(values ?? {})
      .map(
        ([key, value]) => key + ' — ' + (Array.isArray(value) ? value.join(', ') : String(value)),
      )
      .join(' · ') || 'Без фильтров'
  );
}

function summary(snapshot: DashboardExport) {
  const panel = snapshot.panels?.[0];
  const target = panel
    ? [panel.id, panel.repeat?.value].filter(Boolean).join(' · ')
    : snapshot.tabs?.join(', ') || 'Весь дашборд';
  return [snapshot.format.toUpperCase(), target, filters(snapshot.values)].join(' · ');
}

export function Delivery({
  id,
  snapshot,
  formats,
  ready,
  pending,
  setPending,
  close,
}: {
  id: string;
  snapshot: DashboardExport;
  formats: readonly [Format, ...Format[]];
  ready: boolean;
  pending: boolean;
  setPending: (request?: AbortController) => void;
  close: () => void;
}) {
  const { version } = useSessionState();
  const [format, setFormat] = useState<Format>();
  const [cron, setCron] = useState<string>();
  const [recipient, setRecipient] = useState<string>();
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState<Error>();
  const current = useSourceQuery(['dashboard-delivery', version, id], true, async (signal) => {
    const result = await getDashboardDelivery({ path: { id }, signal });
    if (!result.response?.ok) throw readError(result);
    return result.data ?? null;
  });
  const choices = useSourceQuery(['dashboard-delivery-choices', version], true, async (signal) => {
    const [people, schedules] = await Promise.all([
      recipientsList(signal),
      pages<CronChoice>((query) => listCrons({ query: { ...query, purpose: 'use' }, signal })),
    ]);
    return { people, schedules: schedules.filter((row) => row.actions.use) };
  });
  const saved = current.data;
  const { people = [], schedules = [] } = choices.data ?? {};
  const cronID = cron ?? saved?.cron_id ?? '';
  const recipientID = recipient ?? saved?.recipient_id ?? '';
  const selected = format ?? saved?.snapshot.format;
  const chosen = selected && formats.includes(selected) ? selected : formats[0];
  const person = people.find((row) => row.id === recipientID);
  const valid = schedules.some((row) => row.id === cronID && row.enabled) && person?.available;

  async function submit(stop: boolean) {
    setConfirm(false);
    setError(undefined);
    const request = new AbortController();
    setPending(request);
    const options = { path: { id }, signal: request.signal };
    const result = stop
      ? await deleteDashboardDelivery(options)
      : await setDashboardDelivery({
          ...options,
          body: {
            cron_id: cronID,
            recipient_id: recipientID,
            snapshot: { ...snapshot, format: chosen },
          },
        });
    if (request.signal.aborted) return;
    setPending();
    if (!result.response?.ok) {
      const failure = readError(result);
      if (
        failure.fields.some(
          (field) => field.field === 'recipient_id' && field.code === 'invalid_recipient',
        )
      )
        return setError(new Error('Выберите получателя без автоматического удаления сообщений.'));
      return setError(failure);
    }
    close();
  }

  function savedSetting() {
    if (current.error) return <Failure error={current.error} retry={() => current.refetch()} />;
    if (saved === undefined) return <p role="status">Загружаем настройку…</p>;
    if (!saved) return <p role="status">Доставка не настроена.</p>;
    return (
      <p>
        <strong>Сохранено</strong> · {summary(saved.snapshot)}
      </p>
    );
  }

  return (
    <>
      {savedSetting()}
      {choices.error ? (
        <Failure error={choices.error} retry={() => choices.refetch()} />
      ) : !choices.data ? (
        <p role="status">Загружаем расписания и получателей…</p>
      ) : (
        <div className={css.delivery}>
          <label className={css.controls}>
            Расписание
            <select disabled={pending} value={cronID} onChange={(e) => setCron(e.target.value)}>
              <option value="">
                {schedules.length ? 'Выберите расписание' : 'Нет расписаний'}
              </option>
              {schedules.map((row) => (
                <option key={row.id} value={row.id} disabled={!row.enabled}>
                  {row.name}
                  {!row.enabled && ' · выключено'}
                </option>
              ))}
            </select>
          </label>
          <label className={css.controls}>
            Получатель
            <select
              disabled={pending}
              value={recipientID}
              onChange={(e) => setRecipient(e.target.value)}
            >
              <option value="">{people.length ? 'Выберите получателя' : 'Нет получателей'}</option>
              {people.map((row) => (
                <option key={row.id} value={row.id} disabled={!row.available}>
                  {row.name} · {channels[row.type]}
                  {!row.available && ' · недоступен'}
                </option>
              ))}
            </select>
          </label>
          {(person?.type === 'tg' || person?.type === 'max') && (
            <small>Доступны чаты без автоматического удаления сообщений.</small>
          )}
          <label className={css.controls}>
            Формат
            <select
              disabled={pending || formats.length === 1}
              value={chosen}
              onChange={(e) => setFormat(e.target.value as Format)}
            >
              {formats.map((item) => (
                <option key={item} value={item}>
                  {item.toUpperCase()}
                </option>
              ))}
            </select>
          </label>
        </div>
      )}
      <p>Текущие параметры · {filters(snapshot.values)}</p>
      {error && <Failure error={error} />}
      {pending && <p role="status">Сохраняем изменения…</p>}
      <div className={css.controls}>
        <button onClick={close}>Отмена</button>
        {saved && (
          <button disabled={pending} onClick={() => setConfirm(true)}>
            Остановить
          </button>
        )}
        <button
          className={css.save}
          disabled={pending || !valid || !ready || saved === undefined}
          onClick={() => void submit(false)}
        >
          {saved ? 'Заменить настройку' : 'Сохранить доставку'}
        </button>
      </div>
      {confirm && (
        <Confirm
          title="Остановить доставку?"
          action="Остановить доставку"
          onCancel={() => setConfirm(false)}
          onConfirm={() => void submit(true)}
        >
          Настройка будет удалена. Новые снимки по этому расписанию отправляться не будут.
        </Confirm>
      )}
    </>
  );
}
