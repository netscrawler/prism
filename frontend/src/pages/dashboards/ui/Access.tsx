import { useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import {
  getDashboardAccess,
  getLibraryAccess,
  readError,
  type DashboardAccessWrite,
  type DashboardLevel,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { useUnsavedForm } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { levels } from '../model/levels';

type Props = {
  id: string;
  etag: string;
  reload: () => void;
  save: (access: DashboardAccessWrite) => void;
  conflict: boolean;
  library?: boolean;
};

export function Access({ id, etag, reload, save, conflict, library }: Props) {
  const { version } = useSessionState();
  const resource = library ? 'library-access' : 'dashboard-access';
  const query = useSourceQuery([resource, version, id, etag], true, async (signal) => {
    const request = library ? getLibraryAccess : getDashboardAccess;
    const result = await request({ path: { id }, signal });
    if (!result.data) throw readError(result);
    if (result.response?.headers.get('ETag') !== etag)
      throw new Error(
        library
          ? 'Права изменились. Откройте панель заново.'
          : 'Ревизия прав отличается от черновика. Перечитайте дашборд.',
      );
    return { ...result.data, owner_id: result.data.owner_id ?? '' };
  });
  if (query.error) return <Failure error={query.error} retry={reload} onUnavailable={reload} />;
  if (!query.data) return <p role="status">Загружаем права…</p>;
  return (
    <Form library={library} id={id} etag={etag} base={query.data} save={save} conflict={conflict} />
  );
}

const options = Object.entries(levels).map(([level, label]) => (
  <option key={level} value={level}>
    {label}
  </option>
));
const uuid = '[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}';

function Form({
  library,
  id,
  etag,
  base,
  save,
  conflict,
}: Omit<Props, 'reload'> & { base: DashboardAccessWrite }) {
  const { version } = useSessionState();
  const client = useQueryClient();
  const cache = library ? 'library-access-input' : 'dashboard-access-input';
  const entry = [cache, version, id, etag];
  const [rights, setRights] = useState(
    () => client.getQueryData<DashboardAccessWrite>(entry) ?? base,
  );
  useLayoutEffect(() => {
    client.removeQueries({ queryKey: [cache, version, id] });
  }, [client, version, id, cache]);
  const [confirm, setConfirm] = useState(false);
  const form = useRef<HTMLFormElement>(null);
  const dirty = JSON.stringify(base) !== JSON.stringify(rights);
  useBeforeSessionCheck(() => {
    if (dirty) client.setQueryData(entry, rights);
  });
  useUnsavedForm(form, library ? 'прав панели' : 'прав дашборда', () => dirty);
  return (
    <form
      ref={form}
      onSubmit={(event) => {
        event.preventDefault();
        if (!dirty || conflict) return;
        if (rights.owner_id !== base.owner_id) setConfirm(true);
        else save(rights);
      }}
    >
      <h3>Владелец и права</h3>
      <div className={styles.filters}>
        <label>
          UUID владельца (редактор или администратор)
          <input
            required
            pattern={uuid}
            value={rights.owner_id}
            onChange={(event) => setRights({ ...rights, owner_id: event.target.value })}
          />
        </label>
        <label>
          Все вошедшие
          <select
            value={rights.everyone ?? ''}
            onChange={(event) =>
              setRights({
                ...rights,
                everyone: (event.target.value || null) as DashboardLevel | null,
              })
            }
          >
            <option value="">Без назначения</option>
            {options}
          </select>
        </label>
      </div>
      {(['users', 'groups'] as const).map((kind) => {
        const users = kind === 'users';
        const rows = rights[kind];
        return (
          <div key={kind} className={styles.filters}>
            {rows.map((row, index) => {
              const target = (users ? 'пользователя ' : 'группы ') + (index + 1);
              const update = (patch: Partial<typeof row>) =>
                setRights({
                  ...rights,
                  [kind]: rows.map((r) => (r === row ? { ...row, ...patch } : r)),
                });
              return (
                <div key={index} className={styles.filters}>
                  <label>
                    UUID {target}
                    <input
                      required
                      pattern={uuid}
                      value={row.id}
                      onChange={(event) => update({ id: event.target.value })}
                    />
                  </label>
                  <label>
                    Права {target}
                    <select
                      value={row.level}
                      onChange={(event) => update({ level: event.target.value as DashboardLevel })}
                    >
                      {options}
                    </select>
                  </label>
                  <button
                    type="button"
                    aria-label={'Снять права ' + target}
                    onClick={() => setRights({ ...rights, [kind]: rows.filter((r) => r !== row) })}
                  >
                    Снять
                  </button>
                </div>
              );
            })}
            <button
              type="button"
              onClick={() => setRights({ ...rights, [kind]: [...rows, { id: '', level: 'view' }] })}
            >
              {users ? 'Добавить пользователя' : 'Добавить группу'}
            </button>
          </div>
        );
      })}
      {dirty && (
        <div className={styles.row}>
          <button className={styles.create} disabled={conflict}>
            Сохранить права
          </button>
          <button type="button" onClick={() => setRights(base)}>
            Отменить изменения
          </button>
        </div>
      )}
      {confirm && (
        <Confirm
          title={library ? 'Сменить владельца панели?' : 'Сменить владельца дашборда?'}
          action="Сменить владельца"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            save(rights);
          }}
        >
          Новый владелец получит полное управление. Вы можете потерять доступ к{' '}
          {library ? 'панели' : 'дашборду'}.<p>{rights.owner_id}</p>
        </Confirm>
      )}
    </form>
  );
}
