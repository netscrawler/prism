import { useEffect, useRef } from 'react';
import shell from './preview.html?url&no-inline';

type Props = { html: string; hashes?: string[] };

export function PreviewFrame({ html, hashes }: Props) {
  const frame = useRef<HTMLIFrameElement>(null);

  function show() {
    // У оболочки в sandbox непрозрачный origin.
    frame.current?.contentWindow?.postMessage({ html, hashes }, '*');
  }

  useEffect(show, [html, hashes]);

  return (
    <iframe
      ref={frame}
      src={shell}
      title="HTML предпросмотра"
      sandbox="allow-scripts"
      onLoad={show}
      width="100%"
      height="300"
      frameBorder="0"
    />
  );
}
