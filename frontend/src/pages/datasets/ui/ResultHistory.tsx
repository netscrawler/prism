import { useState } from 'react';
import { useIsMutating, useMutation } from '@tanstack/react-query';
import { CircleCheck } from 'lucide-react';
import { useSessionState } from '../../../entities/session';
import { useDatasetSource } from '../../../features/dataset-source';
import type { DatasetSource, DatasetVersionMetadata } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { readResults, restoreResult, type SavedResult } from '../api/data';
import { QueryForm } from './Data';

type Props = { id: string; canEdit: boolean; versions: DatasetVersionMetadata[] };

export function ResultHistory({ id, canEdit, versions }: Props) {
  const [version, setVersion] = useState(versions[0]!.version);
  const session = useSessionState();
  const path = '/api/v1/datasets/' + id + '/source';
  const denied = session.state.failure?.path === path;
  const source = useDatasetSource(id, denied ? 0 : version);
  const mutationKey = ['dataset-restore', session.version, id];
  const pending = useIsMutating({ mutationKey }) > 0;
  return (
    <>
      <h3>Сохранённые данные</h3>
      <div className={styles.filters}>
        <label>
          Публикация
          <select
            value={version}
            disabled={pending}
            onChange={(event) => {
              setVersion(Number(event.target.value));
            }}
          >
            {versions.map((item) => (
              <option key={item.version} value={item.version}>
                {item.version} · {item.name}
              </option>
            ))}
          </select>
        </label>
      </div>
      {denied ? (
        <button onClick={() => session.clearFailure(path)}>Повторить загрузку таблиц</button>
      ) : source.error ? (
        <Failure error={source.error} retry={() => source.refetch()} />
      ) : !source.data || source.isFetching ? (
        <p role="status">Загружаем таблицы…</p>
      ) : source.data.version !== version ? (
        <p role="alert">Получена другая версия набора.</p>
      ) : !source.data.tables.length ? (
        <p>Нет опубликованных таблиц.</p>
      ) : (
        <Results
          key={version}
          id={id}
          source={source.data}
          canEdit={canEdit}
          mutationKey={mutationKey}
          pending={pending}
        />
      )}
    </>
  );
}

function Results({
  id,
  source,
  canEdit,
  mutationKey,
  pending,
}: {
  id: string;
  source: DatasetSource;
  canEdit: boolean;
  mutationKey: readonly unknown[];
  pending: boolean;
}) {
  const [selected, setSelected] = useState<SavedResult>();
  const history = useMutation({ mutationFn: readResults, retry: false, gcTime: 0 });
  const restore = useMutation({
    mutationKey,
    mutationFn: restoreResult,
    retry: false,
    gcTime: 0,
  });

  function reset() {
    history.reset();
    restore.reset();
    setSelected(undefined);
  }
  return (
    <>
      <div inert={pending}>
        <QueryForm
          id={id}
          source={source}
          action="Показать версии данных"
          pending={history.isPending || pending}
          reset={reset}
          submit={(selection) => {
            restore.reset();
            history.mutate(selection);
          }}
        />
      </div>
      {pending && <p role="status">Восстанавливаем данные…</p>}
      {restore.error && <Failure error={restore.error} />}
      {restore.isSuccess && <p role="status">Данные восстановлены.</p>}
      {history.isPending && <p role="status">Загружаем версии данных…</p>}
      {history.error && <Failure error={history.error} />}
      {history.data &&
        (history.data.length ? (
          <table className={styles.list} aria-label="Сохранённые данные">
            <thead>
              <tr>
                <th>Версия и время данных</th>
                <th>Состояние</th>
              </tr>
            </thead>
            <tbody>
              {history.data.map((item) => (
                <tr key={item.id}>
                  <td>
                    № {item.id} ·{' '}
                    <time dateTime={item.created_at}>
                      {new Date(item.created_at).toLocaleString('ru-RU', {
                        dateStyle: 'short',
                        timeStyle: 'long',
                      })}
                    </time>
                  </td>
                  <td>
                    {item.current ? (
                      <>
                        <CircleCheck size={15} aria-hidden /> Текущая
                      </>
                    ) : canEdit ? (
                      <button onClick={() => setSelected(item)}>Восстановить</button>
                    ) : (
                      'Предыдущая'
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <p role="status">Нет сохранённых версий данных.</p>
        ))}
      {selected && canEdit && (
        <Confirm
          title={'Восстановить данные версии № ' + selected.id + '?'}
          action="Восстановить"
          onCancel={() => setSelected(undefined)}
          onConfirm={() => {
            const selection = history.variables;
            if (!selection || pending) return;
            restore.mutate(
              { selection, resultId: selected.id },
              { onSuccess: () => history.mutate(selection) },
            );
            history.reset();
            setSelected(undefined);
          }}
        >
          <p>
            Для таблицы «{history.variables?.table}» появится новая текущая версия со строками и
            позицией загрузки от {new Date(selected.created_at).toLocaleString('ru-RU')}.
            Определение не изменится.
          </p>
        </Confirm>
      )}
    </>
  );
}
