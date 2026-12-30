import { Download } from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { can, useSession } from '../../../entities/session';
import { download } from '../../../shared/download';
import { linkTo } from '../../../shared/routes';
import { readFrame } from './Frame';
import styles from './Report.module.css';

type Props = {
  id: string;
  node: string;
  run?: string;
  standalone: boolean;
  history?: { title: string; created: string };
  onUnavailable: (error: Error) => void;
};

export function useVersionFile({ id, node, run, standalone, history, onUnavailable }: Props) {
  const full = can(useSession(), 'edit_reports');
  const active = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useLayoutEffect(() => {
    setError('');
    setBusy(false);
    return () => {
      active.current?.abort();
      active.current = null;
    };
  }, [id, node, run]);

  if (!run) return undefined;

  async function save(run: string) {
    if (active.current) return;
    const controller = new AbortController();
    const { signal } = controller;
    active.current = controller;
    setBusy(true);
    setError('');
    try {
      const src =
        '/api/v1' +
        linkTo('/reports/:id/dashboards/:node/versions/:runId', { id, node, runId: run });
      const response = await readFrame(
        id,
        node,
        { kind: 'versions', resultId: run, src },
        full,
        signal,
      );
      if (signal.aborted) return;
      if (!response) return setError('Версия недоступна.');
      const blob = await response.blob();
      if (signal.aborted) return;
      const name = history
        ? [
            history.title
              .replace(/[^\p{L}\p{N} _-]/gu, '_')
              .trim()
              .slice(0, 40),
            node,
            history.created.replace(/[^0-9TZ.]/g, '-'),
          ].join('-')
        : node + '-' + run;
      download(blob, name + '.html');
    } catch (reason) {
      if (signal.aborted) return;
      if (reason instanceof Error && 'status' in reason) {
        if (reason.status === 403 || reason.status === 404) return onUnavailable(reason);
        if (reason.status === 410) return setError('Срок хранения версии истёк.');
      }
      setError('Не удалось скачать версию. Обновите отчёт.');
    } finally {
      if (!signal.aborted) {
        active.current = null;
        setBusy(false);
      }
    }
  }

  return {
    button: (
      <button
        type="button"
        className={history ? styles.primary : undefined}
        aria-disabled={busy}
        onClick={() => void save(run)}
      >
        <Download size={15} aria-hidden />
        {busy
          ? 'Скачиваем…'
          : history
            ? 'Скачать эту версию'
            : standalone
              ? 'Скачать HTML выбранной версии'
              : 'HTML выбранной версии'}
      </button>
    ),
    error: error && <p role="alert">{error}</p>,
  };
}
