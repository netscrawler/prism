import { filterSummary } from '../model/filters';
import {
  PublicAccess,
  panelTitle,
  type Instance,
  type Values,
} from '../../../features/dashboard-filters';
import { useComputedColorScheme } from '@mantine/core';
import { Download } from 'lucide-react';
import { useContext, useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  exportDashboard,
  exportPublicDashboard,
  readError,
  type DashboardExport,
  type DashboardItems,
  type ViewDashboardResponse,
} from '../../../shared/api';
import { download } from '../../../shared/download';
import type { Device } from '../model/grid';
import { Delivery, DeliveryButton } from './Delivery';
import css from './Viewer.module.css';

const formats = {
  data: ['csv', 'xlsx'],
  all: ['png', 'pdf', 'html'],
  panel: ['png'],
  tabs: ['pdf'],
} as const;
type Scope = keyof typeof formats;

function keysOf(items: DashboardItems = []) {
  return items.flatMap(({ panel, group }) => (panel ? [panel] : (group?.panels ?? [])));
}

export function DownloadData({
  id,
  result,
  values,
  changes,
  items,
  tabs,
  device,
  instances,
}: {
  id: string;
  result: ViewDashboardResponse;
  values: Values;
  changes?: { draft: Values; restore: () => void; apply?: () => void };
  items: DashboardItems;
  tabs: ViewDashboardResponse['tabs'];
  device: Device;
  instances: Map<string, Instance>;
}) {
  const access = useContext(PublicAccess);
  const theme = useComputedColorScheme('dark');
  const [scheduled, setScheduled] = useState(false);
  const [scope, setScope] = useState<Scope>('data');
  const dialog = useRef<HTMLDialogElement>(null);
  const [selected, setSelected] = useState<string[]>();
  const scopeSelect = useRef<HTMLSelectElement>(null);
  const dirty = scheduled ? undefined : changes;
  const choosing = !!dirty;
  const open = !!selected;
  useLayoutEffect(() => {
    if (!open) return;
    dialog.current?.showModal();
    if (!choosing) scopeSelect.current?.focus();
  }, [open, choosing]);
  const [failure, setFailure] = useState('');
  const [pending, setPending] = useState<AbortController>();
  useEffect(() => () => pending?.abort(), [pending]);
  const allowed = new Set(result.export_panels);
  function visible(key: string) {
    return !result.responsive?.[instances.get(key)?.id ?? key]?.[device]?.hidden;
  }
  const keys = [...keysOf(items), ...tabs.flatMap((tab) => keysOf(tab.items))];
  const data = keys.filter((key) => allowed.has(instances.get(key)?.id ?? key));
  const panels = keys.filter(visible);
  const availableTabs = tabs.filter((tab) => keysOf(tab.items).some(visible)).map((tab) => tab.id);
  if (access && !data.length && !panels.length && !open) return null;
  const choices: Record<Scope, string[]> = { data, panel: panels, tabs: availableTabs, all: [] };
  const options = choices[scope];
  const chosen = selected?.filter((key) => options.includes(key)) ?? [];

  const available = scope === 'all' ? panels.length > 0 : options.length > 0;
  const ready = scope === 'all' ? available : chosen.length > 0;

  function choose(next: Scope) {
    setFailure('');
    setScope(next);
    const list = choices[next];
    setSelected(list.length === 1 ? list : []);
  }

  function requestBody(format: DashboardExport['format']) {
    const body: DashboardExport = { version: result.version, format, values };
    if (scope !== 'data') {
      body.theme = theme;
      body.device = device;
    }
    if (scope === 'tabs') body.tabs = chosen;
    if (scope === 'data' || scope === 'panel') {
      body.panels = chosen.map((key) => {
        const instance = instances.get(key);
        return instance ? { id: instance.id, repeat: instance.repeat } : { id: key };
      });
    }
    return body;
  }

  async function save(format: DashboardExport['format']) {
    const body = requestBody(format);
    const request = new AbortController();
    setPending(request);
    setFailure('');
    const options = { signal: request.signal, parseAs: 'blob' as const };
    const response = access
      ? await exportPublicDashboard({
          ...options,
          path: { token: access.token },
          body: { ...body, password: access.password },
        })
      : await exportDashboard({ ...options, path: { id }, body });
    if (request.signal.aborted) return;
    setPending(undefined);
    if (!response.data) {
      const error = readError(response);
      if (error.status === 409) setFailure('Публикация изменилась. Обновите дашборд.');
      else if (error.fields.some((field) => field.code === 'snapshot_too_large'))
        setFailure('Снимок не помещается целиком. Уточните фильтры или выберите меньшую область.');
      else if (error.status === 422)
        setFailure('Проверьте фильтры и доступность выбранных панелей.');
      else if (access && error.status === 401)
        setFailure('Откройте ссылку заново и введите пароль.');
      else setFailure(error.message);
      return;
    }
    download(response.data, result.name + '.' + format);
    dialog.current?.close();
  }

  return (
    <>
      {(!!data.length || !!panels.length) && (
        <button
          onClick={() => {
            setScheduled(false);
            choose(data.length ? 'data' : 'all');
          }}
        >
          <Download size={15} aria-hidden />
          Скачать
        </button>
      )}
      {!access && (
        <DeliveryButton
          open={() => {
            setScheduled(true);
            choose('all');
          }}
        />
      )}
      {selected && (
        <dialog
          ref={dialog}
          className={css.detail}
          aria-label={scheduled ? 'Доставка по расписанию' : 'Скачать данные и снимок'}
          onClose={() => {
            setSelected(undefined);
            pending?.abort();
            setPending(undefined);
          }}
        >
          {!scheduled && !!result.filters?.length && (
            <p role="status">Применено · {filterSummary(values)}</p>
          )}
          {dirty && (
            <>
              <p>Изменения не применены · {filterSummary(dirty.draft)}</p>
              {!dirty.apply && <p role="alert">Проверьте значения фильтров перед применением.</p>}
              <div className={css.controls}>
                <button className={css.save} disabled={!dirty.apply} onClick={dirty.apply}>
                  Применить изменения
                </button>
                <button onClick={dirty.restore}>Вернуть применённые условия</button>
              </div>
            </>
          )}
          <label className={css.controls}>
            {scheduled ? 'Что отправлять' : 'Что скачать'}
            <select
              ref={scopeSelect}
              value={scope}
              disabled={!!pending}
              onChange={(e) => choose(e.target.value as Scope)}
            >
              {!scheduled && (!!data.length || scope === 'data') && (
                <option value="data">Данные панелей</option>
              )}
              <option value="all">Снимок всего дашборда</option>
              <option value="panel">Снимок панели</option>
              {(!!availableTabs.length || scope === 'tabs') && (
                <option value="tabs">Снимок вкладок</option>
              )}
            </select>
          </label>
          {scope === 'data' && (
            <p>Для CSV выберите одну панель. В XLSX каждая панель займёт отдельный лист.</p>
          )}
          {scope === 'all' && (
            <p>
              В файл войдут все видимые вкладки и панели, включая свёрнутые группы. HTML можно
              открыть без интернета.
            </p>
          )}
          {scope === 'tabs' && <p>В PDF войдут только выбранные вкладки, без общей части.</p>}
          {scope === 'panel' && <p>Выберите одну панель для PNG.</p>}
          {!available && <p role="status">Нет доступных панелей.</p>}
          <div className={css.choices}>
            {options.map((key) => {
              const instance = scope === 'tabs' ? undefined : instances.get(key);
              const panel = instance?.id ?? key;
              const title = scope === 'tabs' ? key : panelTitle(result, panel);
              const checked = chosen.includes(key);
              return (
                <label key={key}>
                  <input
                    type={scope === 'panel' ? 'radio' : 'checkbox'}
                    name="selection"
                    checked={checked}
                    disabled={!!pending || (scope === 'data' && !checked && chosen.length >= 100)}
                    onChange={() => {
                      if (scope === 'panel') setSelected([key]);
                      else
                        setSelected(checked ? chosen.filter((k) => k !== key) : [...chosen, key]);
                    }}
                  />
                  <span>{instance?.label ?? title}</span>
                  {title !== panel && <small>{panel}</small>}
                </label>
              );
            })}
          </div>
          {scope === 'data' && chosen.length === 100 && (
            <p role="status">Выбрано 100 панелей. Это максимум для одного файла.</p>
          )}
          {scheduled && scope !== 'data' ? (
            <Delivery
              id={id}
              formats={formats[scope]}
              snapshot={requestBody(formats[scope][0])}
              ready={ready}
              pending={!!pending}
              setPending={setPending}
              close={() => dialog.current?.close()}
            />
          ) : (
            <>
              {failure && <p role="alert">{failure}</p>}
              {pending && <p role="status">Готовим файл…</p>}
              <div className={css.controls}>
                <button onClick={() => dialog.current?.close()}>Отмена</button>
                {formats[scope].map((format) => (
                  <button
                    key={format}
                    disabled={
                      choosing || !!pending || !ready || (format === 'csv' && chosen.length !== 1)
                    }
                    onClick={() => void save(format)}
                  >
                    Скачать {format.toUpperCase()}
                  </button>
                ))}
              </div>
            </>
          )}
        </dialog>
      )}
    </>
  );
}
