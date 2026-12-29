import { useMutation } from '@tanstack/react-query';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import {
  listLibraryPanels,
  listLibraryVersions,
  pages,
  readError,
  saveLibraryAccess,
  type DashboardAccessWrite,
  type LibraryPanelSummary,
  type LibraryVersion,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { UnsavedResourceContext } from '../../../shared/routes';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { readPanel, type Snapshot } from '../api/library';
import type { Panel } from '../model/grid';
import { outputs } from '../model/serialize';
import { Access } from './Access';
import css from './Grid.module.css';
import { staticNames } from './StaticSettings';
import { visualizationNames } from './Settings';
import { LibraryEdit, type LibraryInput } from './LibraryEdit';

export type LibraryState = {
  id: string;
  mode: 'view' | 'edit' | 'history' | 'access';
  input?: LibraryInput;
};
type Props = {
  restore?: LibraryState;
  remember: (state: LibraryState) => void;
  target?: Panel;
  raw: string;
  shared: Panel['nodes'];
  insert?: (panel: Omit<Panel, 'id'>, graph?: string) => void;
  close: () => void;
  reload: () => void;
};

export function Library({ target, raw, shared, insert, close, reload, restore, remember }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const { version } = useSessionState();
  const [id, select] = useState(restore?.id ?? target?.library?.id ?? '');
  const [selected, setMode] = useState<LibraryState['mode']>(
    restore?.mode ?? (target && !target.library ? 'edit' : 'view'),
  );
  const [input, setInput] = useState(restore?.input);
  function show(next: LibraryState['mode']) {
    setInput(undefined);
    setMode(next);
  }
  const [dirty] = useContext(UnsavedResourceContext);
  const [busy, setBusy] = useState(false);
  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    return () => element.close();
  }, []);
  const catalog = useSourceQuery(['library', version], !!insert, (signal) =>
    pages<LibraryPanelSummary>((query) => listLibraryPanels({ query, signal })),
  );
  const current = useSourceQuery(['library-panel', version, id], !!id, (signal) =>
    readPanel(id, signal),
  );
  const card = current.isFetching ? undefined : current.data;
  const blocked = busy || !!dirty;
  const canEdit = card && !['view', 'export'].includes(card.level);
  const allowed =
    selected === 'access' ? card?.level === 'manage' : selected !== 'edit' || !id || canEdit;
  const mode = allowed ? selected : 'view';
  const editing = mode === 'edit';
  useBeforeSessionCheck(() => {
    if (!busy && !editing)
      remember(current.isFetching ? { id, mode: selected, input } : { id, mode });
  });
  return (
    <dialog
      ref={dialog}
      className={css.library}
      aria-labelledby="library-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!blocked) close();
      }}
    >
      <div className={styles.row}>
        <h2 id="library-title">
          {!id && target ? 'Сохранить в библиотеку' : 'Библиотека панелей'}
        </h2>
        <button disabled={blocked} onClick={close}>
          Закрыть
        </button>
      </div>
      {insert &&
        mode === 'view' &&
        (catalog.error ? (
          <Failure error={catalog.error} retry={() => catalog.refetch()} />
        ) : !catalog.data ? (
          <p role="status">Загружаем библиотеку…</p>
        ) : !catalog.data.length ? (
          <p role="status">
            Нет доступных панелей. Выберите панель в макете и сохраните её в библиотеку.
          </p>
        ) : (
          <label className={css.choice}>
            Панель из библиотеки
            <select
              aria-label="Панель из библиотеки"
              value={id}
              onChange={(e) => {
                show('view');
                select(e.target.value);
              }}
            >
              <option value="">Выберите панель</option>
              {catalog.data.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name} · версия {item.version}
                </option>
              ))}
            </select>
          </label>
        ))}
      {id &&
        (current.error ? (
          <Failure error={current.error} retry={() => current.refetch()} />
        ) : !card ? (
          <p role="status">Загружаем панель…</p>
        ) : (
          <>
            <div className={css.pages}>
              <h3>
                {card.name} · версия {card.version}
              </h3>
              <button
                disabled={blocked}
                aria-pressed={mode === 'view'}
                onClick={() => show('view')}
              >
                Панель
              </button>
              {canEdit && (
                <button disabled={blocked} aria-pressed={editing} onClick={() => show('edit')}>
                  Редактировать для всех
                </button>
              )}
              <button
                disabled={blocked}
                aria-pressed={mode === 'history'}
                onClick={() => show('history')}
              >
                История версий
              </button>
              {card.level === 'manage' && (
                <button
                  disabled={blocked}
                  aria-pressed={mode === 'access'}
                  onClick={() => show('access')}
                >
                  Права
                </button>
              )}
            </div>
            {mode === 'view' && <Instance key={id} card={card} shared={shared} insert={insert} />}
            {mode === 'history' && <History id={id} />}
            {mode === 'access' && <Rights card={card} done={close} setBusy={setBusy} />}
          </>
        ))}
      {editing && (!id || card) && (
        <LibraryEdit
          restore={restore?.id === id ? input : undefined}
          remember={(input) => remember({ id, mode, input })}
          target={target}
          raw={raw}
          card={card}
          setBusy={setBusy}
          done={(created) => {
            if (!created) return reload();
            select(created);
            show('view');
          }}
        />
      )}
    </dialog>
  );
}

function Instance({ card, shared, insert }: Pick<Props, 'shared' | 'insert'> & { card: Snapshot }) {
  const { id, version, panel, graph } = card;
  const [index, choose] = useState('');
  const choices = outputs(shared);
  const selected = index && choices[Number(index)];
  const source = panel.source ?? (selected ? { ...selected, scope: 'shared' as const } : undefined);
  const missing = !!panel.visualization && !source;
  return (
    <>
      <p>
        {panel.title || 'Без заголовка'} ·{' '}
        {panel.static
          ? staticNames[panel.static.kind]
          : visualizationNames[panel.visualization?.kind ?? 'table']}{' '}
        · {panel.source ? 'Локальная таблица ' + panel.source.table : 'Без локальной таблицы'}
      </p>
      {insert && (
        <>
          {!panel.source && !panel.static && (
            <label className={css.choice}>
              Общая таблица
              <select
                aria-label="Общая таблица"
                value={index}
                onChange={(e) => choose(e.target.value)}
              >
                <option value="">
                  {panel.visualization ? 'Выберите таблицу' : 'Без источника'}
                </option>
                {choices.map(({ node, table }, i) => (
                  <option key={i} value={i}>
                    {node} / {table}
                  </option>
                ))}
              </select>
            </label>
          )}
          {missing && !choices.length && <p>Добавьте общий источник на вкладке «Данные».</p>}
          <p>
            Связанная панель получает изменения сразу, включая опубликованные дашборды. Копия
            остаётся самостоятельной.
          </p>
          <div className={styles.row}>
            <button
              className={styles.create}
              disabled={missing}
              onClick={() => insert({ ...panel, source, library: { id, version } }, graph)}
            >
              Добавить связанную панель
            </button>
            <button disabled={missing} onClick={() => insert({ ...panel, source }, graph)}>
              Добавить копию
            </button>
          </div>
        </>
      )}
    </>
  );
}

function History({ id }: { id: string }) {
  const { version } = useSessionState();
  const query = useSourceQuery(['library-versions', version, id], true, (signal) =>
    pages<LibraryVersion>((query) => listLibraryVersions({ path: { id }, query, signal })),
  );
  if (query.error) return <Failure error={query.error} retry={() => query.refetch()} />;
  if (!query.data) return <p role="status">Загружаем версии…</p>;
  return (
    <ul>
      {query.data.map((item) => (
        <li key={item.version}>
          № {item.version} · {item.name} ·{' '}
          {new Date(item.created_at).toLocaleString('ru-RU', { timeZoneName: 'shortOffset' })} ·
          Автор — {item.created_by}
        </li>
      ))}
    </ul>
  );
}

function Rights({
  card,
  done,
  setBusy,
}: {
  card: Snapshot;
  done: () => void;
  setBusy: (busy: boolean) => void;
}) {
  const { id, etag } = card;
  const save = useMutation({
    mutationFn: async (body: DashboardAccessWrite) => {
      const result = await saveLibraryAccess({ path: { id }, headers: { 'If-Match': etag }, body });
      if (!result.response?.ok) throw readError(result);
    },
    onMutate: () => setBusy(true),
    onSettled: () => setBusy(false),
    onSuccess: done,
    retry: false,
  });
  return (
    <div inert={save.isPending}>
      {save.error && <Failure error={save.error} />}
      <Access library id={id} etag={etag} reload={done} save={save.mutate} conflict={false} />
    </div>
  );
}
