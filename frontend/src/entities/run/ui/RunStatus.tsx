import {
  Clock,
  LoaderCircle,
  CircleCheck,
  SkipForward,
  TriangleAlert,
  CircleX,
  Unplug,
  Ban,
} from 'lucide-react';
import { states } from '../model';

const icons = {
  queued: [Clock, 'var(--second)'],
  running: [LoaderCircle, 'var(--second)'],
  succeeded: [CircleCheck, 'var(--good)'],
  skipped: [SkipForward, 'var(--second)'],
  partial: [TriangleAlert, 'var(--warn)'],
  failed: [CircleX, 'var(--bad)'],
  interrupted: [Unplug, 'var(--bad)'],
  cancelled: [Ban, 'var(--second)'],
} as const;

export function RunStatus({ state }: { state: string }) {
  if (!Object.hasOwn(icons, state)) return <span>Неизвестно</span>;
  const key = state as keyof typeof icons;
  const [Icon, color] = icons[key];
  return (
    <span>
      <Icon size={14} style={{ color }} aria-hidden /> {states[key]}
    </span>
  );
}
