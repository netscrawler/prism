import { useMutation } from '@tanstack/react-query';
import { useLayoutEffect, useContext, useState } from 'react';
import { useBeforeSessionCheck } from '../../../entities/session';
import type { LibraryPanelContent } from '../../../shared/api';
import { parseSource } from '../../../entities/report-draft';
import { UnsavedResourceContext } from '../../../shared/routes';
import { Confirm } from '../../../shared/ui/Confirm';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { content, writePanel, type Snapshot } from '../api/library';
import type { Panel } from '../model/grid';
import { graphText, outputs } from '../model/serialize';
import { Graph } from './Graph';
import { StaticSettings } from './StaticSettings';
import { Settings } from './Settings';

export type LibraryInput = {
  name: string;
  panel: LibraryPanelContent;
  graph?: string;
  etag?: string;
};
type Props = {
  restore?: LibraryInput;
  remember: (input: LibraryInput) => void;
  target?: Panel;
  raw: string;
  card?: Snapshot;
  setBusy: (busy: boolean) => void;
  done: (created?: string) => void;
};

export function LibraryEdit({ target, raw, card, setBusy, done, restore, remember }: Props) {
  const initial = card?.panel ?? content(target!);
  const original = card ? card.graph : target?.nodes && graphText(raw, target.id);
  const label = card?.name ?? (target?.title || target?.id || '');
  const input = restore?.etag === card?.etag ? restore : undefined;
  const [name, rename] = useState(input?.name ?? label);
  const [panel, setPanel] = useState(input?.panel ?? initial);
  const [graph, change] = useState(input?.graph ?? original);
  const [confirm, ask] = useState(false);
  const [, setResource] = useContext(UnsavedResourceContext);
  const dirty =
    name !== label || graph !== original || JSON.stringify(panel) !== JSON.stringify(initial);
  useLayoutEffect(() => {
    if (!dirty) return;
    setResource('библиотечной панели');
    return () => setResource('');
  }, [dirty, setResource]);
  const save = useMutation({
    mutationFn: () => writePanel({ name, panel }, graph, card),
    onMutate: () => setBusy(true),
    onSettled: () => setBusy(false),
    onSuccess: done,
    retry: false,
  });
  useBeforeSessionCheck(() => {
    if (!save.isPending) remember({ name, panel, graph, etag: card?.etag });
  });
  const choices = outputs(panel.nodes);
  const current = choices.findIndex(
    (o) => o.node === panel.source?.node && o.table === panel.source.table,
  );
  function edit(text: string) {
    change(text);
    try {
      if (parseSource(text).type === 'array') {
        setPanel({ ...panel, nodes: JSON.parse(text) });
        return;
      }
    } catch {
      // Не заменяем незаконченный JSON последним валидным графом.
    }
    setPanel({ ...panel, nodes: undefined });
  }
  const invalid = graph !== undefined && !panel.nodes;
  return (
    <section inert={save.isPending}>
      <div className={styles.filters}>
        <label>
          Название в библиотеке
          <input required value={name} onChange={(e) => rename(e.target.value)} />
        </label>
        {card && (
          <>
            <label>
              Заголовок в библиотеке
              <input
                value={panel.title ?? ''}
                onChange={(e) => setPanel({ ...panel, title: e.target.value || undefined })}
              />
            </label>
            {!panel.source && !invalid && (
              <StaticSettings
                view={panel.static}
                set={(value) => setPanel({ ...panel, static: value, visualization: undefined })}
              />
            )}
            {!panel.static && (
              <>
                <label>
                  Локальный источник
                  <select
                    aria-label="Локальный источник"
                    value={panel.source ? current : ''}
                    onChange={(e) => {
                      const next = e.target.value && choices[Number(e.target.value)];
                      setPanel({
                        ...panel,
                        source: next ? { ...next, scope: 'local' } : undefined,
                      });
                    }}
                  >
                    <option value="">Общая таблица дашборда</option>
                    {panel.source && current < 0 && (
                      <option value="-1" disabled>
                        Нет выхода · {panel.source.table}
                      </option>
                    )}
                    {choices.map(({ node, table }, i) => (
                      <option key={i} value={i}>
                        {node} / {table}
                      </option>
                    ))}
                  </select>
                </label>
                <Settings
                  panel={panel}
                  set={(visualization) => setPanel({ ...panel, visualization })}
                />
              </>
            )}
          </>
        )}
      </div>
      {card ? (
        !panel.static && <Graph text={graph ?? '[]'} change={edit} />
      ) : (
        <p>
          Панель в макете останется самостоятельной. Для синхронизации добавьте связанный экземпляр
          из библиотеки.
        </p>
      )}
      {invalid && <p role="alert">Укажите массив узлов в формате JSON.</p>}
      {save.error && <Failure error={save.error} />}
      <div className={styles.row}>
        <button
          className={styles.create}
          disabled={
            !name.trim() || invalid || (!!panel.source && current < 0) || (!!card && !dirty)
          }
          onClick={() => (card ? ask(true) : save.mutate())}
        >
          {card ? 'Обновить для всех' : 'Создать в библиотеке'}
        </button>
        {dirty && (
          <button
            onClick={() => {
              rename(label);
              setPanel(initial);
              change(original);
              save.reset();
            }}
          >
            Отменить изменения
          </button>
        )}
      </div>
      {confirm && (
        <Confirm
          title="Обновить связанные панели?"
          action="Обновить панели"
          onCancel={() => ask(false)}
          onConfirm={() => {
            ask(false);
            save.mutate();
          }}
        >
          Оформление и локальные запросы сразу изменятся во всех связанных черновиках и
          опубликованных дашбордах.
        </Confirm>
      )}
    </section>
  );
}
