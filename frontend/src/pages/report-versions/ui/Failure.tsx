import { useLayoutEffect } from 'react';
import { fieldSummary, type readError } from '../../../shared/api';
export function Failure({
  error,
  retry,
  onUnavailable,
}: {
  error: Error & Partial<ReturnType<typeof readError>>;
  retry?: () => void;
  onUnavailable?: (error: Error) => void;
}) {
  useLayoutEffect(() => {
    if (error.status === 404 || error.status === 403) onUnavailable?.(error);
  }, [error, onUnavailable]);
  return (
    <div role="alert">
      {error.message}
      {error.fields?.map((field, i) => (
        <p key={i}>{fieldSummary(field)}</p>
      ))}
      {retry && <button onClick={retry}>Повторить</button>}
    </div>
  );
}
