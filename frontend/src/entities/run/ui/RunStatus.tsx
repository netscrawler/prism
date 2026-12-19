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
  queued: Clock,
  running: LoaderCircle,
  succeeded: CircleCheck,
  skipped: SkipForward,
  partial: TriangleAlert,
  failed: CircleX,
  interrupted: Unplug,
  cancelled: Ban,
};
export function RunStatus({ state }: { state: string }) {
  if (!Object.hasOwn(icons, state)) return <span>Неизвестно</span>;
  const key = state as keyof typeof icons;
  const Icon = icons[key];
  return (
    <span>
      <Icon size={14} aria-hidden /> {states[key]}
    </span>
  );
}
