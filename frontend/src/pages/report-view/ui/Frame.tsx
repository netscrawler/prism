import { useElementSize } from '@mantine/hooks';
import { Maximize, Minimize } from 'lucide-react';
import { useState } from 'react';
import { linkTo } from '../../../shared/routes';
import styles from './Report.module.css';

export function versionPath(url: string, origin: string, id: string, node: string, runId: string) {
  const path =
    '/api/v1' + linkTo('/reports/:id/dashboards/:node/versions/:runId', { id, node, runId });
  if (url !== origin + path) throw new Error('Недопустимый адрес версии.');
  return path;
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
