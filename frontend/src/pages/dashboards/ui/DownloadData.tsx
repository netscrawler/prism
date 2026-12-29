import { Download } from 'lucide-react';
import { useContext, useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  exportDashboard,
  exportPublicDashboard,
  readError,
  type DashboardItems,
  type ViewDashboardResponse,
} from '../../../shared/api';
import { download } from '../../../shared/download';
import { PublicAccess } from '../api/useDashboardRequest';
import { panelTitle, type Instance } from '../model/repeat';
import type { Values } from '../model/filters';
import css from './Viewer.module.css';

export function DownloadData({
  id,
  result,
  values,
  items,
  instances,
}: {
  id: string;
  result: ViewDashboardResponse;
  values: Values;
  items: DashboardItems;
  instances: Map<string, Instance>;
}) {
  const access = useContext(PublicAccess);
  const dialog = useRef<HTMLDialogElement>(null);
  const [selected, setSelected] = useState<string[]>();
  const open = !!selected;
  useLayoutEffect(() => {
    if (open) dialog.current?.showModal();
  }, [open]);
  const [failure, setFailure] = useState('');
  const [pending, setPending] = useState<AbortController>();
  useEffect(() => () => pending?.abort(), [pending]);
  const allowed = new Set(result.export_panels);
  const keys = items
    .flatMap(({ panel, group }) => (panel ? [panel] : (group?.panels ?? [])))
    .filter((key) => allowed.has(instances.get(key)?.id ?? key));
  if (!keys.length && !selected) return null;
  const chosen = selected?.filter((key) => keys.includes(key)) ?? [];

  async function save(format: 'csv' | 'xlsx') {
    const panels = chosen.map((key) => {
      const instance = instances.get(key);
      return instance ? { id: instance.id, repeat: instance.repeat } : { id: key };
    });
    const body = { version: result.version, format, values, panels };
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
      <button
        onClick={() => {
          setFailure('');
          setSelected(keys.length === 1 ? keys : []);
        }}
      >
        <Download size={15} aria-hidden />
        Скачать
      </button>
      {selected && (
        <dialog
          ref={dialog}
          className={css.detail}
          aria-label="Скачать данные"
          onClose={() => {
            setSelected(undefined);
            pending?.abort();
            setPending(undefined);
          }}
        >
          <h3>Скачать данные</h3>
          <p>Для CSV выберите одну панель. В XLSX каждая панель займёт отдельный лист.</p>
          {!keys.length && <p role="status">Нет доступных панелей.</p>}
          <div className={css.choices}>
            {keys.map((key) => {
              const instance = instances.get(key);
              const panel = instance?.id ?? key;
              const title = panelTitle(result, panel);
              const checked = chosen.includes(key);
              return (
                <label key={key}>
                  <input
                    type="checkbox"
                    checked={checked}
                    disabled={!!pending || (!checked && chosen.length >= 100)}
                    onChange={() =>
                      setSelected(checked ? chosen.filter((k) => k !== key) : [...chosen, key])
                    }
                  />
                  <span>{instance?.label ?? title}</span>
                  {title !== panel && <small>{panel}</small>}
                </label>
              );
            })}
          </div>
          {chosen.length === 100 && (
            <p role="status">Выбрано 100 панелей. Это максимум для одного файла.</p>
          )}
          {failure && <p role="alert">{failure}</p>}
          {pending && <p role="status">Готовим файл…</p>}
          <div className={css.controls}>
            <button onClick={() => dialog.current?.close()}>Отмена</button>
            <button disabled={!!pending || chosen.length !== 1} onClick={() => void save('csv')}>
              Скачать CSV
            </button>
            <button disabled={!!pending || !chosen.length} onClick={() => void save('xlsx')}>
              Скачать XLSX
            </button>
          </div>
        </dialog>
      )}
    </>
  );
}
