import { useIsMutating, useMutation } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import type { DatasetAccessWrite, DatasetLevel, readError } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { useUnsavedForm } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { readGrants, saveGrants } from '../api/grants';
import { levels } from '../model/levels';

type Props = { id: string; reload: () => void };

export function Grants({ id, reload }: Props) {
  const { version, state, clearFailure } = useSessionState();
  const path = state.failure?.path;
  const denied = path === '/api/v1/datasets/' + id + '/access' || path === '/api/v1/groups';
  const query = useSourceQuery(['dataset-grants', version, id], !denied, (signal) =>
    readGrants(id, signal),
  );
  if (denied) return <button onClick={() => clearFailure(path)}>Повторить загрузку прав</button>;
  if (query.error) return <Failure error={query.error} retry={() => query.refetch()} />;
  if (!query.data || query.isFetching) return <p role="status">Загружаем права…</p>;
  return <Form id={id} reload={reload} initial={query.data} />;
}

const options = Object.entries(levels).map(([level, label]) => (
  <option key={level} value={level}>
    {label}
  </option>
));
const uuid = '[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}';

function Form({
  id,
  reload,
  initial,
}: Props & { initial: Awaited<ReturnType<typeof readGrants>> }) {
  const { access, groups, etag } = initial;
  const base = { ...access, owner_id: access.owner_id ?? '' };
  const [rights, setRights] = useState<DatasetAccessWrite>(base);
  const [confirm, setConfirm] = useState(false);
  const { version } = useSessionState();
  const mutationKey = ['dataset-grants', version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  const save = useMutation<void, ReturnType<typeof readError>>({
    mutationKey,
    mutationFn: () => saveGrants(id, etag, rights),
    onSuccess: () => reload(),
    retry: false,
  });
  const form = useRef<HTMLFormElement>(null);
  const dirty = JSON.stringify(rights) !== JSON.stringify(base);
  useUnsavedForm(form, 'прав набора', () => dirty);
  if (save.error?.status === 403 || save.error?.status === 404)
    return <Failure error={save.error} retry={reload} />;

  return (
    <section>
      <h3>Владелец и права</h3>
      <form
        ref={form}
        inert={pending}
        onSubmit={(event) => {
          event.preventDefault();
          if (rights.owner_id !== access.owner_id) setConfirm(true);
          else save.mutate();
        }}
      >
        <div className={styles.filters}>
          <label>
            UUID владельца (редактор или администратор)
            <input
              required
              pattern={uuid}
              value={rights.owner_id}
              onChange={(e) => setRights({ ...rights, owner_id: e.target.value })}
            />
          </label>
          <label>
            Все вошедшие
            <select
              value={rights.everyone ?? ''}
              onChange={(e) =>
                setRights({ ...rights, everyone: (e.target.value || null) as DatasetLevel | null })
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
            <div key={kind}>
              {rows.map((row, index) => {
                const target = (users ? 'пользователя ' : 'группы ') + (index + 1);
                const update = (patch: Partial<typeof row>) =>
                  setRights({
                    ...rights,
                    [kind]: rows.map((r) => (r === row ? { ...row, ...patch } : r)),
                  });
                return (
                  <div className={styles.filters} key={index}>
                    {users ? (
                      <label>
                        UUID {target}
                        <input
                          required
                          pattern={uuid}
                          value={row.id}
                          onChange={(e) => update({ id: e.target.value })}
                        />
                      </label>
                    ) : (
                      <label>
                        Группа {index + 1}
                        <select
                          required
                          value={row.id}
                          onChange={(e) => update({ id: e.target.value })}
                        >
                          <option value="">Выберите группу</option>
                          {row.id && !groups.some((g) => g.id === row.id) && (
                            <option value={row.id}>{row.id}</option>
                          )}
                          {groups.map((g) => (
                            <option key={g.id} value={g.id}>
                              {g.name}
                            </option>
                          ))}
                        </select>
                      </label>
                    )}
                    <label>
                      Права {target}
                      <select
                        value={row.level}
                        onChange={(e) => update({ level: e.target.value as DatasetLevel })}
                      >
                        {options}
                      </select>
                    </label>
                    <button
                      type="button"
                      aria-label={'Снять права ' + target}
                      onClick={() =>
                        setRights({ ...rights, [kind]: rows.filter((r) => r !== row) })
                      }
                    >
                      Снять
                    </button>
                  </div>
                );
              })}
            </div>
          );
        })}
        <div className={styles.row}>
          <button
            type="button"
            onClick={() =>
              setRights({ ...rights, users: [...rights.users, { id: '', level: 'use' }] })
            }
          >
            Добавить пользователя
          </button>
          <button
            type="button"
            disabled={!groups.length}
            onClick={() =>
              setRights({ ...rights, groups: [...rights.groups, { id: '', level: 'use' }] })
            }
          >
            Добавить группу
          </button>
          <button
            className={styles.create}
            disabled={pending || !dirty || save.error?.code === 'version_conflict'}
          >
            Сохранить права
          </button>
          {dirty && !save.error && (
            <button type="button" onClick={() => setRights(base)}>
              Отменить изменения
            </button>
          )}
          {save.error && (
            <button type="button" onClick={reload}>
              Перечитать права
            </button>
          )}
        </div>
        {save.error && <Failure error={save.error} />}
      </form>
      {pending && <p role="status">Сохраняем права…</p>}
      {confirm && (
        <Confirm
          title="Сменить владельца набора?"
          action="Сменить владельца"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            save.mutate();
          }}
        >
          Новый владелец получит полное управление. Вы можете потерять доступ к набору.
          <p>{rights.owner_id}</p>
        </Confirm>
      )}
    </section>
  );
}
