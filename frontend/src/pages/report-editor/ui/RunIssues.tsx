import type { readError } from '../../../shared/api';
import { isInputError, reportIssues } from '../model/reportIssues';

type Props = {
  text: string;
  error: ReturnType<typeof readError>;
  form: { fields: { name: string }[]; presets?: string[] } | undefined;
};

export function RunIssues({ text, error, form }: Props) {
  const unknown = error.fields?.some(
    (field) =>
      isInputError(field) &&
      (field.path === '/period'
        ? !form?.presets
        : !form?.fields.some((f) => field.path === '/params/' + f.name)),
  );
  const fields = error.fields?.filter((field) => !isInputError(field));
  return (
    <>
      {error.message}
      {unknown && ' Проверьте состав параметров и период в свойствах отчёта.'}
      {error.truncated && ' Показаны не все ошибки. Исправьте их и повторите проверку.'}
      {reportIssues(text, fields).map(({ label, message }, i) => (
        <p key={i}>
          {label} · {message}
        </p>
      ))}
    </>
  );
}
