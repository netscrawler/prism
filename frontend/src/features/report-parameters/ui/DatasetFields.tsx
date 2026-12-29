import type { DatasetSource } from '../../../shared/api';
import { parameterTypes, type FieldValues } from '../model/values';

export function datasetFields(source: DatasetSource) {
  return source.parameters.map((f) => ({
    ...f,
    has_options: false,
    required: f.required && !f.has_default,
  }));
}

export function DatasetFields({
  fields,
  values,
  errors,
  change,
  secret,
}: {
  fields: ReturnType<typeof datasetFields>;
  values: FieldValues;
  errors: Record<string, string>;
  change: (name: string, value: string | undefined) => void;
  secret?: RegExp;
}) {
  return (
    <>
      {fields.map((f) => {
        const error = values[f.name] !== undefined && errors[f.name];
        const input = {
          value: values[f.name] ?? '',
          required: f.required,
          'aria-invalid': Boolean(error),
          onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => {
            change(f.name, event.target.value || undefined);
          },
        };
        return (
          <label key={f.name}>
            {f.name} · {parameterTypes[f.type]}
            {f.required && ' *'}
            {f.has_default && ' (есть умолчание)'}
            {f.type === 'boolean' ? (
              <select {...input}>
                <option value="">{f.has_default ? 'По умолчанию' : 'Не задано'}</option>
                <option value="true">Да</option>
                <option value="false">Нет</option>
              </select>
            ) : (
              <input
                {...input}
                autoComplete={secret?.test(f.name) ? 'new-password' : undefined}
                type={secret?.test(f.name) ? 'password' : f.type === 'date' ? 'date' : 'text'}
                placeholder={f.has_default ? 'По умолчанию' : undefined}
              />
            )}
            {error && <small role="alert">{error}</small>}
          </label>
        );
      })}
    </>
  );
}
