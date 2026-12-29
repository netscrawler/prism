import { useState } from 'react';
import { useIsMutating, useMutation } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { readVersions, rollback } from '../api/history';
import { ResultHistory } from './ResultHistory';
import css from './Datasets.module.css';

type Props = { id: string; canEdit: boolean; etag: string | null; reload: () => void };

export function History({ id, canEdit, etag, reload }: Props) {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/datasets/' + id + '/versions';
  const denied = state.failure?.path === path;
  const versions = useSourceQuery(['dataset-versions', version, id], !denied, (signal) =>
    readVersions(id, signal),
  );
  const [selected, setSelected] = useState<number>();
  const mutationKey = ['dataset-rollback', version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  const write = useMutation({
    mutationKey,
    mutationFn: (target: number) => rollback(id, target, etag!),
    retry: false,
    onSuccess: () => reload(),
  });

  if (denied)
    return <button onClick={() => clearFailure(path)}>Повторить загрузку публикаций</button>;
  if (versions.error) return <Failure error={versions.error} retry={() => versions.refetch()} />;
  if (!versions.data || versions.isFetching) return <p role="status">Загружаем публикации…</p>;
  if (!versions.data.length) return <p role="status">Нет опубликованных версий.</p>;

  return (
    <div className={css.history}>
      <h3>Публикации</h3>
      {pending && <p role="status">Откатываем определение…</p>}
      {write.error && <Failure error={write.error} />}
      {canEdit && !etag && <p role="alert">Не удалось определить ревизию набора.</p>}
      {canEdit && (!etag || write.error) && (
        <button onClick={() => reload()}>Перечитать набор</button>
      )}
      <table className={styles.list} aria-label="Публикации">
        <thead>
          <tr>
            <th>Версия и название</th>
            <th>Дата публикации</th>
            {canEdit && <th>Действие</th>}
          </tr>
        </thead>
        <tbody>
          {versions.data.map((item) => (
            <tr key={item.version}>
              <td>
                {item.version} · {item.name}
              </td>
              <td>
                <time dateTime={item.published_at}>
                  {new Date(item.published_at).toLocaleString('ru-RU', {
                    dateStyle: 'short',
                    timeStyle: 'long',
                  })}
                </time>
              </td>
              {canEdit && (
                <td>
                  <button
                    disabled={pending || !etag}
                    aria-label={'Откатить к версии ' + item.version}
                    onClick={() => setSelected(item.version)}
                  >
                    Откатить
                  </button>
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
      {canEdit && selected && etag && (
        <Confirm
          title={'Откатить к версии ' + selected + '?'}
          action="Откатить"
          onCancel={() => setSelected(undefined)}
          onConfirm={() => {
            setSelected(undefined);
            if (!pending) write.mutate(selected);
          }}
        >
          <p>
            Определение заменит черновик и будет опубликовано как новая версия. Сохранённые данные
            не изменятся.
          </p>
        </Confirm>
      )}
      <ResultHistory id={id} canEdit={canEdit} versions={versions.data} />
    </div>
  );
}
