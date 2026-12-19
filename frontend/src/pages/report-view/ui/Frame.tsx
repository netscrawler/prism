import { useElementSize } from '@mantine/hooks';
import { Maximize, Minimize } from 'lucide-react';
import { useState } from 'react';
import { readReport } from '../../../entities/report';
import { getDashboardVersion, getLiveDashboard, readError } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import styles from './Report.module.css';

export function versionPath(url: string, origin: string, id: string, node: string, runId: string) {
  const path =
    '/api/v1' + linkTo('/reports/:id/dashboards/:node/versions/:runId', { id, node, runId });
  if (url !== origin + path) throw new Error('Недопустимый адрес версии.');
  return path;
}

export function resultPath(
  url: string,
  origin: string,
  id: string,
  node: string,
  pending: boolean,
) {
  const base = '/api/v1' + linkTo('/reports/:id/dashboards/:node', { id, node });
  const src = url.startsWith(origin + '/') ? url.slice(origin.length) : url;
  const [kind, resultId] = src.slice(base.length + 1).split('/');
  if (
    (kind !== 'live' && !(pending && kind === 'versions')) ||
    !resultId ||
    !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(resultId) ||
    src !== base + '/' + kind + '/' + resultId
  )
    throw new Error('Недопустимый адрес результата.');
  return { src, kind, resultId } as const;
}

// У sandbox нет доступа к статусу документа. Подтверждаем доступ после его загрузки.
export async function checkFrame(
  id: string,
  node: string,
  frame: ReturnType<typeof resultPath>,
  full: boolean,
  signal: AbortSignal,
) {
  const { kind, resultId, src } = frame;
  const path = { id, node_id: node };
  const result =
    kind === 'versions'
      ? await getDashboardVersion({
          path: { ...path, run_id: resultId },
          signal,
          parseAs: 'stream',
        })
      : await getLiveDashboard({
          path: { ...path, result_id: resultId },
          signal,
          parseAs: 'stream',
        });
  const { response } = result;
  if (response?.status === 404) {
    await readReport(id, full, signal);
    return false;
  }
  if (!response?.ok) throw readError(result);
  await response.body?.cancel();
  if (
    response.headers.get('Content-Type')?.split(';')[0] !== 'text/html' ||
    (kind === 'versions'
      ? versionPath(response.url, location.origin, id, node, resultId) !== src
      : response.url !== location.origin + src)
  )
    throw new Error('Не удалось открыть HTML отчёта.');
  return true;
}

// Ширина альбомного листа 297 мм при 96 dpi с запасом на полосу прокрутки.
const sheetWidth = 1144;

type Props = { src: string; title: string; visible: boolean; onLoad: () => void };
export function Frame({ src, title, visible, onLoad }: Props) {
  const { ref, width } = useElementSize();
  const [original, setOriginal] = useState(false);
  const narrow = width > 0 && width < sheetWidth;
  const scale = narrow && !original ? width / sheetWidth : 1;
  return (
    <>
      {narrow && visible && (
        <button type="button" onClick={() => setOriginal(!original)}>
          {original ? (
            <>
              <Minimize size={15} aria-hidden />
              По ширине
            </>
          ) : (
            <>
              <Maximize size={15} aria-hidden />
              Исходный размер
            </>
          )}
        </button>
      )}
      <div
        ref={ref}
        className={styles.viewport}
        style={{
          visibility: visible ? 'visible' : 'hidden',
          overflowX: original ? 'auto' : 'hidden',
        }}
      >
        <iframe
          onLoad={onLoad}
          sandbox="allow-scripts"
          title={title}
          src={src}
          style={{
            width: narrow ? sheetWidth : '100%',
            height: 100 / scale + '%',
            transform: 'scale(' + scale + ')',
          }}
        />
      </div>
    </>
  );
}
