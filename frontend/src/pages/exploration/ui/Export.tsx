import { Download } from 'lucide-react';
import { useLayoutEffect, useRef, useState, type RefObject } from 'react';
import type { ExecuteExplorationResponse } from '../../../shared/api';
import { download } from '../../../shared/download';
import { exportSuffix } from '../model/completeness';
import { exportTable } from '../model/exportTable';
import { exportChart } from './exportChart';

export type CheckExport = (signal: AbortSignal) => Promise<boolean>;

type Props = {
  data: ExecuteExplorationResponse;
  checkExport: CheckExport;
  chart?: RefObject<HTMLDivElement | null>;
  jsonOnly?: boolean;
};

const tables = ['csv', 'xlsx', 'json', 'parquet'] as const;
const images = ['png', 'pdf'] as const;

export function Export({ data, chart, checkExport, jsonOnly }: Props) {
  const formats = chart ? images : tables;
  const [index, select] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef<AbortController>(null);
  useLayoutEffect(() => {
    setBusy(false);
    setError('');
    return () => pending.current?.abort();
  }, [data]);

  async function save() {
    const request = new AbortController();
    pending.current = request;
    const { signal } = request;
    setBusy(true);
    setError('');
    try {
      const format = jsonOnly ? 'json' : formats[index]!;
      const file =
        format === 'png' || format === 'pdf'
          ? await exportChart(chart!.current!, format)
          : await exportTable(data, format);
      if (signal.aborted) return;
      const allowed = await checkExport(signal);
      if (signal.aborted) return;
      if (allowed) download(file, (chart ? 'chart' : 'result') + exportSuffix(data) + '.' + format);
      else setError('Не удалось подтвердить доступ. Проверьте сессию и права на данные.');
    } catch {
      if (!signal.aborted) setError('Не удалось скачать файл. Повторите попытку.');
    } finally {
      if (!signal.aborted) setBusy(false);
    }
  }

  return (
    <>
      {!chart && <span>Строк в файле · {data.rows.length}</span>}
      {!jsonOnly && (
        <select
          aria-label="Формат файла"
          value={index}
          disabled={busy}
          onChange={(event) => select(event.target.selectedIndex)}
        >
          {formats.map((format, i) => (
            <option key={format} value={i}>
              {format.toUpperCase()}
            </option>
          ))}
        </select>
      )}
      <button disabled={busy} onClick={() => void save()}>
        <Download size={15} aria-hidden />
        {busy ? 'Готовим файл…' : jsonOnly ? 'Скачать JSON' : 'Скачать'}
      </button>
      {error && <span role="alert">{error}</span>}
    </>
  );
}
