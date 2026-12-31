import { useElementSize } from '@mantine/hooks';
import { CircleAlert, Maximize, Minimize } from 'lucide-react';
import { useEffectEvent, useLayoutEffect, useRef, useState } from 'react';
import { readReport } from '../../../entities/report';
import { can, useSession, useSessionState } from '../../../entities/session';
import {
  fieldSummary,
  type ResolveDashboardClickResponse,
  getDashboardVersion,
  getLiveDashboard,
  getOutputView,
  readError,
} from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { clickFields, resolveClick, uuid } from '../model/actions';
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
  mode: 'live' | 'pending' | 'output' | 'click',
) {
  const base = '/api/v1' + linkTo('/reports/:id', { id });
  const src = url.startsWith(origin + '/') ? url.slice(origin.length) : url;
  const resultId = src.split('/').at(-1);
  if (resultId && uuid.test(resultId)) {
    if (mode !== 'live' && src === `${base}/dashboards/${node}/versions/${resultId}`)
      return { src, kind: 'versions', resultId } as const;
    if (mode !== 'output' && src === `${base}/dashboards/${node}/live/${resultId}`)
      return { src, kind: 'live', resultId } as const;
    if (
      (mode === 'output' || mode === 'click') &&
      src === `${base}/outputs/${node}/view/${resultId}`
    )
      return { src, kind: 'view', resultId } as const;
  }
  throw new Error('Недопустимый адрес результата.');
}

export async function readFrame(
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
          cache: 'no-store',
          signal,
          parseAs: 'stream',
        })
      : await (kind === 'view' ? getOutputView : getLiveDashboard)({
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
  if (
    response.headers.get('Content-Type')?.split(';')[0] !== 'text/html' ||
    (kind === 'versions'
      ? versionPath(response.url, location.origin, id, node, resultId) !== src
      : response.url !== location.origin + src)
  )
    throw new Error('Не удалось открыть HTML отчёта.');
  return response;
}

// У sandbox нет доступа к статусу документа. Подтверждаем доступ после его загрузки.
export async function checkFrame(...args: Parameters<typeof readFrame>) {
  const response = await readFrame(...args);
  if (!response) return false;
  await response.body?.cancel();
  return true;
}

// Ширина альбомного листа 297 мм при 96 dpi с запасом на полосу прокрутки.
const sheetWidth = 1144;

type Props = {
  id: string;
  node: string;
  src: string;
  title: string;
  visible: boolean;
  adjustable?: boolean;
  onLoad: () => void;
  onUnavailable: (error: Error) => void;
  onAction?: (
    action: Exclude<ResolveDashboardClickResponse, { action: 'url' }>,
    signal: AbortSignal,
  ) => Promise<void>;
};

type Failure = Error & Partial<ReturnType<typeof readError>>;

export function Frame({
  id,
  node,
  src,
  title,
  visible,
  adjustable = false,
  onLoad,
  onAction,
  onUnavailable,
}: Props) {
  const iframe = useRef<HTMLIFrameElement>(null);
  const { version } = useSessionState();
  const full = can(useSession(), 'edit_reports');
  const [notice, setNotice] = useState<Failure | string>();
  const perform = useEffectEvent(
    async (fields: NonNullable<ReturnType<typeof clickFields>>, signal: AbortSignal) => {
      if (!onAction) return;
      setNotice(undefined);
      try {
        const action = await resolveClick(
          id,
          node,
          resultPath(src, location.origin, id, node, 'click'),
          fields,
          signal,
        );
        if (signal.aborted) return;
        if (action.action !== 'url') return await onAction(action, signal);
        if (!window.open(action.url, '_blank', 'noopener,noreferrer')) setNotice(action.url);
      } catch (reason) {
        if (signal.aborted) return;
        const error: Failure =
          reason instanceof Error ? reason : new Error('Не удалось выполнить действие.');
        if (error.status === 404) {
          try {
            await readReport(id, full, signal);
          } catch (source) {
            if (
              !signal.aborted &&
              source instanceof Error &&
              'status' in source &&
              (source.status === 403 || source.status === 404)
            )
              return onUnavailable(source);
          }
        }
        if (!signal.aborted) setNotice(error);
      }
    },
  );

  useLayoutEffect(() => {
    if (!visible) return;
    let active: AbortController | undefined;
    function receive(event: MessageEvent<unknown>) {
      if (!event.source || event.source !== iframe.current?.contentWindow) return;
      const fields = clickFields(event.data);
      if (!fields) return;
      active?.abort();
      active = new AbortController();
      void perform(fields, active.signal);
    }
    window.addEventListener('message', receive);
    return () => {
      active?.abort();
      window.removeEventListener('message', receive);
    };
  }, [id, node, src, version, visible]);

  const { ref, width } = useElementSize();
  const [original, setOriginal] = useState(false);
  const [fitWindow, setFitWindow] = useState(adjustable);
  const [sheetOpened, setSheetOpened] = useState(!adjustable);
  const narrow = width > 0 && width < sheetWidth;
  const scale = narrow && !original ? width / sheetWidth : 1;
  return (
    <>
      {visible &&
        notice &&
        (typeof notice === 'string' ? (
          <span role="status" style={{ overflowWrap: 'anywhere' }}>
            Если вкладка не открылась,{' '}
            <a className={styles.back} href={notice} target="_blank" rel="noopener noreferrer">
              откройте {new URL(notice).host} в новой вкладке
            </a>
          </span>
        ) : (
          <div role="alert">
            <CircleAlert size={15} aria-hidden /> {notice.message}
            {(notice.status === 400 || notice.status === 422) &&
              notice.fields?.map((field, i) => <div key={i}>{fieldSummary(field)}</div>)}
          </div>
        ))}
      {adjustable && (
        <select
          aria-label="Ширина отчёта"
          aria-disabled={!visible}
          value={fitWindow ? 'window' : 'sheet'}
          onChange={(event) => {
            if (!visible) return;
            const fit = event.target.value === 'window';
            if (!fit) setSheetOpened(true);
            setFitWindow(fit);
          }}
        >
          <option value="window">По ширине окна</option>
          <option value="sheet">По ширине листа</option>
        </select>
      )}
      {!fitWindow && narrow && visible && (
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
        style={{ width: '100%', minWidth: 0, visibility: visible ? 'visible' : 'hidden' }}
      >
        {/* У изолированных документов независимая прокрутка. Загружаем лист только по запросу. */}
        {adjustable && (
          <div className={styles.viewport} hidden={!fitWindow}>
            <iframe
              ref={fitWindow ? iframe : null}
              onLoad={onLoad}
              sandbox="allow-scripts"
              title={title}
              src={src + '#prism-window'}
              style={{ width: '100%', height: '100%' }}
            />
          </div>
        )}
        {sheetOpened && (
          <div
            className={styles.viewport}
            hidden={fitWindow}
            style={{ overflowX: original ? 'auto' : 'hidden' }}
          >
            <iframe
              ref={fitWindow ? null : iframe}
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
        )}
      </div>
    </>
  );
}
