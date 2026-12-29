import { useLayoutEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import { readBase, useDraft, type Draft } from '../../../entities/report-draft';
import {
  copyReportDataset,
  extractReportDataset,
  readError,
  type DatasetOutput,
} from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import styles from '../../../shared/ui/ReportReview.module.css';
import { usePublishedDatasets } from '../../../features/dataset-source';
import type { GraphNode } from '../model/graph';
import { DatasetOutputs } from './DatasetOutputs';
import editor from './Editor.module.css';

type Props = {
  draft: Draft;
  nodes: GraphNode[];
  current: string;
  onClose: () => void;
};

export function DatasetSelection({ draft, nodes, current, onClose }: Props) {
  const { saved } = useDraft();
  const dialog = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    return () => element.close();
  }, []);
  const available = nodes.filter((node) => node.kind !== 'sink');
  const [selection, setSelection] = useState([current]);
  const selected = available.filter((node) => selection.includes(node.id));
  const [name, setName] = useState('');
  const [text, setText] = useState('{}');
  const outputs: DatasetOutput[] = JSON.parse(text).outputs ?? [];
  const [extract, setExtract] = useState(false);
  const [target, setTarget] = useState('');
  const catalog = usePublishedDatasets(extract);
  const options = catalog.data?.filter((item) => item.level === 'edit' || item.level === 'manage');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [created, setCreated] = useState('');
  const ready = extract
    ? !catalog.error && options?.some((item) => item.id === target)
    : name.trim() &&
      outputs.length &&
      outputs.every((out) => selected.some((node) => node.id === out.node));
  async function submit() {
    const { id, etag } = draft.base;
    if (!id || !etag || busy || !ready || !selected.length) return;
    const request = { path: { id }, headers: { 'If-Match': etag } };
    const nodes = selected.map((node) => node.id);
    setBusy(true);
    setError('');
    try {
      if (extract) {
        const result = await extractReportDataset({
          ...request,
          body: { nodes, dataset_id: target },
          parseAs: 'stream',
        });
        if (!result.response?.ok) throw readError(result);
        const base = await readBase(result.response, id);
        saved(draft, base);
        onClose();
      } else {
        const result = await copyReportDataset({
          ...request,
          body: { name: name.trim(), nodes, outputs },
        });
        if (!result.data?.id) throw readError(result);
        setCreated(result.data.id);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось обработать выделение.');
    } finally {
      setBusy(false);
    }
  }

  return (
    <dialog
      ref={dialog}
      className={styles.save}
      aria-labelledby="selection-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) onClose();
      }}
    >
      <h3 id="selection-title">Набор данных из узлов отчёта</h3>
      <div className={styles.review}>
        {created ? (
          <p role="status">
            Отчёт не изменён.{' '}
            <Link to={linkTo('/datasets/:id/edit', { id: created })}>Открыть черновик набора</Link>
          </p>
        ) : (
          <div className={editor.form}>
            <fieldset className={editor.settings} disabled={busy}>
              <fieldset name="selection">
                <legend>Выберите узлы вместе со всеми входами</legend>
                {available.map(({ id, component }) => (
                  <label key={id}>
                    <input
                      type="checkbox"
                      checked={selection.includes(id)}
                      onChange={(e) =>
                        setSelection(
                          e.target.checked
                            ? [...selection, id]
                            : selection.filter((item) => item !== id),
                        )
                      }
                    />
                    {id} · {component}
                  </label>
                ))}
              </fieldset>
              <label>
                Действие
                <select
                  value={extract ? 'extract' : 'copy'}
                  onChange={(e) => {
                    setExtract(e.target.value === 'extract');
                    setError('');
                  }}
                >
                  <option value="copy">Скопировать в новый черновик</option>
                  <option value="extract">Вынести в опубликованный набор</option>
                </select>
              </label>
              {extract ? (
                <>
                  {catalog.error ? (
                    <p role="alert">
                      {catalog.error.message}{' '}
                      <button onClick={() => void catalog.refetch()}>Повторить</button>
                    </p>
                  ) : !options ? (
                    <p role="status">Загружаем наборы…</p>
                  ) : !options.length ? (
                    <p role="status">Нет опубликованных наборов с правом редактирования.</p>
                  ) : (
                    <label>
                      Опубликованный набор
                      <select value={target} onChange={(e) => setTarget(e.target.value)}>
                        <option value="">Выберите набор</option>
                        {options.map((item) => (
                          <option key={item.id} value={item.id}>
                            {item.label}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  <p>
                    Последняя публикация должна совпадать с выделением. Узлы заменятся источниками
                    набора в новой версии отчёта.
                  </p>
                </>
              ) : (
                <>
                  <label>
                    Название набора
                    <input value={name} onChange={(e) => setName(e.target.value)} />
                  </label>
                  <DatasetOutputs text={text} nodes={selected} onCommit={setText} />
                </>
              )}
              {error && <p role="alert">{error}</p>}
            </fieldset>
          </div>
        )}
      </div>
      <div className={styles.actions}>
        <button disabled={busy} onClick={onClose}>
          {created ? 'Закрыть' : 'Отмена'}
        </button>
        {!created && (
          <button
            className={styles.primary}
            disabled={busy || !ready || !selected.length}
            onClick={() => void submit()}
          >
            {busy ? 'Сохраняем…' : extract ? 'Вынести и сохранить отчёт' : 'Скопировать'}
          </button>
        )}
      </div>
    </dialog>
  );
}
