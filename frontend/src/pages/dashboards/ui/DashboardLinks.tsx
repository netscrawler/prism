import { useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  createDashboardLink,
  listDashboardLinks,
  revokeDashboardLink,
  readError,
  viewDashboard,
  type DashboardItems,
  type ViewDashboardResponse,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import { SecretField } from '../../../shared/ui/SecretField';
import styles from '../../../shared/ui/Resource.module.css';
import { useOptions } from '../api/useOptions';
import { changeFilter, validFilters, type Values } from '../model/filters';
import { panelTitle } from '../model/repeat';
import { FilterFields } from './FilterFields';
import css from './DashboardLinks.module.css';

export function DashboardLinks({ id, blocked }: { id: string; blocked: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className={css.summary}>Публичные ссылки</summary>
      {open && <Links id={id} blocked={blocked} />}
    </details>
  );
}

function Links({ id, blocked }: { id: string; blocked: boolean }) {
  const { version } = useSessionState();
  const [revoke, setRevoke] = useState<string>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Error>();
  const [url, setUrl] = useState('');
  const links = useSourceQuery(['dashboard-links', version, id], true, async (signal) => {
    const result = await listDashboardLinks({ path: { id }, signal });
    if (!result.data) throw readError(result);
    return result.data.items;
  });
  const layout = useSourceQuery(['dashboard-link-layout', version, id], true, async (signal) => {
    const result = await viewDashboard({ path: { id }, body: { panels: [] }, signal });
    if (!result.data) throw readError(result);
    return result.data;
  });
  async function remove(link_id: string) {
    setRevoke(undefined);
    setPending(true);
    setError(undefined);
    const result = await revokeDashboardLink({ path: { id, link_id } });
    setPending(false);
    if (!result.response?.ok) return setError(readError(result));
    setUrl('');
    await links.refetch();
  }
  return (
    <>
      <p>При следующей публикации все ссылки перестанут действовать.</p>
      {links.error ? (
        <Failure error={links.error} retry={() => links.refetch()} />
      ) : !links.data ? (
        <p role="status">Загружаем ссылки…</p>
      ) : !links.data.length ? (
        <p role="status">Нет активных ссылок.</p>
      ) : (
        links.data.map((item) => (
          <div key={item.id} className={styles.row}>
            <span>
              № {item.version} · {item.id.slice(0, 8)} ·{' '}
              {item.protected ? 'С паролем' : 'Без пароля'} ·{' '}
              {item.expires_at
                ? 'до ' + new Date(item.expires_at).toLocaleString('ru-RU')
                : 'без срока'}
            </span>
            <button className={styles.delete} disabled={pending} onClick={() => setRevoke(item.id)}>
              Отозвать
            </button>
          </div>
        ))
      )}
      {revoke && (
        <Confirm
          title="Отозвать публичную ссылку?"
          action="Отозвать ссылку"
          onCancel={() => setRevoke(undefined)}
          onConfirm={() => void remove(revoke)}
        >
          Зрители потеряют доступ по ссылке {revoke.slice(0, 8)}.
        </Confirm>
      )}
      {error && <Failure error={error} />}
      {url && (
        <div className={styles.filters}>
          <label>
            Скопируйте адрес сейчас. Он показан один раз.
            <input readOnly value={url} onFocus={(event) => event.target.select()} />
          </label>
        </div>
      )}
      {layout.error ? (
        <Failure error={layout.error} retry={() => layout.refetch()} />
      ) : (
        layout.data && (
          <Create
            key={layout.data.version}
            id={id}
            blocked={blocked || pending}
            layout={layout.data}
            restart={layout.refetch}
            created={(path) => {
              setUrl(new URL(path, location.origin).href);
              void links.refetch();
            }}
          />
        )
      )}
    </>
  );
}

function Create({
  id,
  blocked,
  layout,
  restart,
  created,
}: {
  id: string;
  blocked: boolean;
  layout: ViewDashboardResponse;
  restart: () => void;
  created: (url: string) => void;
}) {
  const [hiddenTabs, setHiddenTabs] = useState<string[]>([]);
  const [fixed, setFixed] = useState<Values>({});
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Error>();
  const fields = layout.filters ?? [];
  const options = useOptions(id, layout.version, fields, fixed, restart);
  function panels(items: DashboardItems = []) {
    return items
      .flatMap((item) => (item.panel ? [item.panel] : (item.group?.panels ?? [])))
      .map((panel) => (
        <label key={panel}>
          <input type="checkbox" name="panels" value={panel} defaultChecked />
          {panelTitle(layout, panel)}
        </label>
      ));
  }
  return (
    <form
      inert={pending}
      method="post"
      className={css.form}
      onSubmit={async (event) => {
        event.preventDefault();
        const form = event.currentTarget;
        const data = new FormData(form);
        const text = (key: string) => String(data.get(key) ?? '');
        const selected = data.getAll('panels').map(String);
        if (!selected.length) return setError(new Error('Выберите хотя бы одну панель.'));
        if (!validFilters(fields, fixed))
          return setError(new Error('Проверьте значения фиксированных параметров.'));
        setPending(true);
        setError(undefined);
        const result = await createDashboardLink({
          path: { id },
          body: {
            version: layout.version,
            password: text('password') || undefined,
            expires_at: text('expires') ? new Date(text('expires')).toISOString() : undefined,
            tabs: data.getAll('tabs').map(String),
            panels: selected,
            fixed_params: fixed,
            allow_export: data.has('export'),
            allow_drilldown: data.has('drilldown'),
            frame_ancestors: text('frames')
              .split(/[\s,]+/)
              .filter(Boolean),
          },
        });
        setPending(false);
        if (!result.data) return setError(readError(result));
        form.reset();
        setHiddenTabs([]);
        setFixed({});
        created(result.data.url);
      }}
    >
      <h3>Новая ссылка на версию {layout.version}</h3>
      <div className={styles.filters}>
        <SecretField
          path="password"
          label="Пароль (необязательно, 12–128 знаков)"
          required={false}
        />
        <label>
          Действует до
          <input type="datetime-local" name="expires" />
        </label>
        <label>
          Сайты для iframe через запятую
          <input name="frames" placeholder="https://portal.example.org" />
        </label>
      </div>
      <h3>Видимые панели и вкладки</h3>
      <div className={css.checks}>{panels(layout.items)}</div>
      {layout.tabs.map((tab) => (
        <fieldset key={tab.id} disabled={hiddenTabs.includes(tab.id)} className={css.checks}>
          <legend>
            <label>
              <input
                type="checkbox"
                name="tabs"
                value={tab.id}
                defaultChecked
                onChange={(event) => {
                  setHiddenTabs(
                    event.currentTarget.checked
                      ? hiddenTabs.filter((id) => id !== tab.id)
                      : [...hiddenTabs, tab.id],
                  );
                }}
              />
              Вкладка {tab.id}
            </label>
          </legend>
          {panels(tab.items)}
        </fieldset>
      ))}
      {!!fields.length && (
        <>
          <h3>Зафиксировать параметры</h3>
          <FilterFields
            fields={fields}
            values={fixed}
            options={options.isPlaceholderData ? {} : (options.data?.options ?? {})}
            warnings={options.data?.option_warnings ?? {}}
            loading={options.isFetching}
            onChange={(name, value) => setFixed(changeFilter(fields, fixed, name, value))}
          />
          {options.error && <Failure error={options.error} retry={() => options.refetch()} />}
        </>
      )}
      <div className={css.checks}>
        <label>
          <input type="checkbox" name="export" />
          <span>Разрешить экспорт всех столбцов, включая скрытые на графике</span>
        </label>
        <label>
          <input type="checkbox" name="drilldown" />
          Разрешить детализацию
        </label>
      </div>
      {error && <Failure error={error} />}
      <button disabled={pending || blocked || options.isFetching}>
        {pending ? 'Создаём ссылку…' : 'Создать публичную ссылку'}
      </button>
    </form>
  );
}
