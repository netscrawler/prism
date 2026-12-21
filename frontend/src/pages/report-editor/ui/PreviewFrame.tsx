import { useEffect, useRef } from 'react';
import shell from './preview.html?url&no-inline';

type Props = { html: string; hashes?: string[]; blockId?: string; height?: number };

export function PreviewFrame({ html, hashes, blockId, height = 300 }: Props) {
  const frame = useRef<HTMLIFrameElement>(null);

  function show() {
    // У оболочки в sandbox непрозрачный origin.
    frame.current?.contentWindow?.postMessage({ html, hashes, blockId }, '*');
  }

  useEffect(show, [html, hashes, blockId]);

  return (
    <iframe
      ref={frame}
      src={shell}
      title={blockId ? 'Блок отчёта ' + blockId : 'HTML предпросмотра'}
      sandbox="allow-scripts"
      onLoad={show}
      width="100%"
      height={height}
      frameBorder="0"
    />
  );
}
