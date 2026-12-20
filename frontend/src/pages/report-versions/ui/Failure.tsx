import { RequestId } from '../../../shared/ui/RequestId';
import type { readError } from '../../../shared/api';
export function Failure({
  error,
  retry,
}: {
  error: Error & Partial<ReturnType<typeof readError>>;
  retry?: () => void;
}) {
  return (
    <div role="alert">
      {error.message}
      {error.fields?.map((field, i) => (
        <p key={i}>
          <code>{field.path ?? field.field}</code> {field.message ?? field.code}
        </p>
      ))}
      {error.requestId && <RequestId requestId={error.requestId} />}
      {retry && <button onClick={retry}>Повторить</button>}
    </div>
  );
}
