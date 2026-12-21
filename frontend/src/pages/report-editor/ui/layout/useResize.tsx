import { useEffect, useState, type PointerEvent } from 'react';
import { maxHeight, minHeight, type Block } from '../../model/layout/rows';
import styles from './Layout.module.css';

export function blockHeight(block: Block) {
  if (block.height_px !== undefined) return block.height_px;
  if (block.type === 'chart') return block.height === 's' ? 220 : block.height === 'l' ? 420 : 320;
}

export function frameHeight(block: Block) {
  // В preview.html столько же места оставлено заголовку и легенде графика.
  const short = block.type === 'heading' || block.type === 'divider';
  const height = blockHeight(block) ?? (short ? 80 : 300);
  return block.type === 'chart' ? height + 100 : Math.max(short ? 80 : 160, height);
}

type Drag = {
  block: Block;
  pointer: number;
  x: number;
  y: number;
  step: number;
  startHeight: number;
  preview: Block;
};

export function useResize(block: Block | undefined, available: number, sampled: boolean) {
  const [drag, setDrag] = useState<Drag>();
  if (drag && drag.block !== block) setDrag(undefined);
  const resizing = !!drag;
  useEffect(() => {
    if (!resizing) return;
    const cancel = () => setDrag(undefined);
    function escape(event: KeyboardEvent) {
      if (event.key === 'Escape') cancel();
    }
    window.addEventListener('keydown', escape);
    window.addEventListener('blur', cancel);
    return () => {
      window.removeEventListener('keydown', escape);
      window.removeEventListener('blur', cancel);
    };
  }, [resizing]);

  function handles(save: (size: Block) => void) {
    if (!block) return;
    const selected = block;
    function handle(axis: 'side' | 'bottom' | 'corner', title: string) {
      function size(e: PointerEvent) {
        if (!drag || drag.pointer !== e.pointerId) return;
        const dx = axis === 'bottom' ? 0 : Math.round((e.clientX - drag.x) / drag.step);
        const dy = axis === 'side' ? 0 : Math.round(e.clientY - drag.y);
        return {
          ...selected,
          w: Math.max(1, Math.min(available, selected.w + dx)),
          height_px: dy
            ? Math.max(minHeight(selected.type), Math.min(maxHeight, drag.startHeight + dy))
            : selected.height_px,
        };
      }
      return (
        <span
          title={title}
          className={styles[axis]}
          aria-hidden
          onPointerDown={(e) => {
            if (!e.isPrimary || e.button !== 0 || drag) return;
            const cell = e.currentTarget.parentElement!;
            const gap = parseFloat(getComputedStyle(cell.parentElement!).columnGap);
            e.currentTarget.setPointerCapture(e.pointerId);
            setDrag({
              block: selected,
              pointer: e.pointerId,
              x: e.clientX,
              y: e.clientY,
              step: (cell.getBoundingClientRect().width + gap) / selected.w,
              startHeight:
                blockHeight(selected) ?? (sampled ? frameHeight(selected) : cell.offsetHeight),
              preview: selected,
            });
          }}
          onPointerMove={(e) => {
            const preview = size(e);
            if (drag && preview) setDrag({ ...drag, preview });
          }}
          onPointerUp={(e) => {
            const end = size(e);
            if (!end) return;
            setDrag(undefined);
            if (end.w !== selected.w || end.height_px !== selected.height_px) save(end);
          }}
          onLostPointerCapture={() => setDrag(undefined)}
          onPointerCancel={() => setDrag(undefined)}
        />
      );
    }
    return (
      <>
        {handle('side', 'Изменить ширину')}
        {handle('bottom', 'Изменить высоту')}
        {handle('corner', 'Изменить ширину и высоту')}
      </>
    );
  }
  return { preview: drag?.preview, handles };
}
