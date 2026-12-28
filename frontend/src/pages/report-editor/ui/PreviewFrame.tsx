import { useEffect, useRef, useState } from 'react';
import shell from './preview.html?url&no-inline';

type Props = { html: string; hashes?: string[]; blockId?: string; height?: number };

export function PreviewFrame({ html, hashes, blockId, height = 300 }: Props) {
  const frame = useRef<HTMLIFrameElement>(null);

  const [size, setSize] = useState({ extra: 0, content: 0 });

  useEffect(() => {
    if (!blockId) return;
    function measure(event: MessageEvent) {
      if (event.source !== frame.current?.contentWindow || event.data?.blockId !== blockId) return;
      const { pixels, chart } = event.data;
      if (!Number.isInteger(pixels) || pixels < 0) return;
      setSize(chart ? { extra: pixels, content: 0 } : { extra: 0, content: pixels });
    }
    window.addEventListener('message', measure);
    return () => window.removeEventListener('message', measure);
  }, [blockId]);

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
      height={Math.max(height + size.extra, size.content)}
      frameBorder="0"
    />
  );
}
