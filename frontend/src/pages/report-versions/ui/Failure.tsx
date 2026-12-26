import { fieldSummary, type readError } from '../../../shared/api';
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
        <p key={i}>{fieldSummary(field)}</p>
      ))}
      {retry && <button onClick={retry}>Повторить</button>}
    </div>
  );
}
