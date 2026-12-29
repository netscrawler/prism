import { useMutation } from '@tanstack/react-query';
import { useLayoutEffect, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  getExplorationAccess,
  readError,
  updateExplorationAccess,
  type ExplorationGrants,
  type ExplorationLevel,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';

type Props = {
  onDirty: (value: boolean) => void;
  id: string;
  etag: string;
  onSaved: (etag: string) => void;
};

export function Access(props: Props) {
  const { version } = useSessionState();
  const { id, etag } = props;
  const query = useSourceQuery(['exploration-access', version, id, etag], true, async (signal) => {
    const result = await getExplorationAccess({ path: { exploration_id: id }, signal });
    if (!result.data) throw readError(result);
    if (result.response?.headers.get('ETag') !== etag)
      throw new Error('Исследование изменилось. Откройте его заново, чтобы изменить права.');
    return result.data;
  });
  if (query.error) return <Failure error={query.error} retry={() => query.refetch()} />;
  if (!query.data) return <p role="status">Загружаем права…</p>;
  return <Form key={etag} {...props} base={query.data} />;
}

const uuid = '[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}';

function Form({ onDirty, id, etag, onSaved, base }: Props & { base: ExplorationGrants }) {
  const [rights, setRights] = useState(base);
  const dirty = JSON.stringify(rights) !== JSON.stringify(base);
  useLayoutEffect(() => {
    onDirty(dirty);
    return () => onDirty(false);
  }, [dirty, onDirty]);
  const save = useMutation({
    mutationFn: async () => {
      const result = await updateExplorationAccess({
        path: { exploration_id: id },
        headers: { 'If-Match': etag },
        body: rights,
      });
      if (!result.data) throw readError(result);
      const next = result.response?.headers.get('ETag');
      if (!next) throw new Error('Не удалось определить ревизию. Откройте исследование заново.');
      return next;
    },
    retry: false,
  });
  return (
    <form
      className={styles.page}
      aria-label="Права на исследование"
      inert={save.isPending}
      onSubmit={(event) => {
        event.preventDefault();
        if (dirty) save.mutate(undefined, { onSuccess: onSaved });
      }}
    >
      <p>Для выполнения нужны собственные права на источники.</p>
      {(['users', 'groups'] as const).map((kind) => {
        const rows = rights[kind];
        return rows.map((row, i) => {
          const target = (kind === 'users' ? 'пользователя ' : 'группы ') + (i + 1);
          const update = (patch: Partial<typeof row>) =>
            setRights({
              ...rights,
              [kind]: rows.map((r) => (r === row ? { ...row, ...patch } : r)),
            });
          return (
            <div key={kind + i} className={styles.filters}>
              <label>
                UUID {target}
                <input
                  required
                  pattern={uuid}
                  value={row.id}
                  onChange={(e) => update({ id: e.target.value })}
                />
              </label>
              <label>
                Права {target}
                <select
                  value={row.level}
                  onChange={(e) => update({ level: e.target.value as ExplorationLevel })}
                >
                  <option value="view">Просмотр</option>
                  <option value="execute">Выполнение</option>
                  <option value="edit">Редактирование</option>
                  <option value="manage">Управление</option>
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
        });
      })}
      <div className={styles.row}>
        {(['users', 'groups'] as const).map((kind) => (
          <button
            key={kind}
            type="button"
            onClick={() =>
              setRights({ ...rights, [kind]: [...rights[kind], { id: '', level: 'view' }] })
            }
          >
            {kind === 'users' ? 'Добавить пользователя' : 'Добавить группу'}
          </button>
        ))}
        {dirty && (
          <>
            <button className={styles.create}>Сохранить права</button>
            <button
              type="button"
              onClick={() => {
                setRights(base);
                save.reset();
              }}
            >
              Отменить изменения
            </button>
          </>
        )}
      </div>
      {save.error && <Failure error={save.error} />}
    </form>
  );
}
