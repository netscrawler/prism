import { useState } from 'react';
import { Upload } from 'lucide-react';
import type { FileRequest } from '../model/session';
import type { Props } from './PrismTable';
import css from './Exploration.module.css';

function fileFormat(file?: File) {
  const name = file?.name.toLowerCase();
  return (['csv', 'xlsx', 'json', 'parquet'] as const).find((value) => name?.endsWith('.' + value));
}

export function FileSource({
  settings,
  change,
  busy,
  submit,
}: Pick<Props, 'settings' | 'change' | 'busy'> & { submit: (request: FileRequest) => void }) {
  const paste = settings.format === 'tsv';
  const [file, setFile] = useState<File>();
  const [text, setText] = useState('');
  const format = fileFormat(file);
  return (
    <form
      className={css.fields}
      onSubmit={(event) => {
        event.preventDefault();
        if (paste && text.trim()) submit({ kind: 'file', format: 'tsv', file: new Blob([text]) });
        else if (file && format) submit({ kind: 'file', format, file });
        event.currentTarget.reset();
        setFile(undefined);
        setText('');
      }}
    >
      <label>
        Способ загрузки
        <select
          disabled={busy}
          value={paste ? 'tsv' : 'file'}
          onChange={(event) => {
            change(event.target.value === 'tsv' ? { format: 'tsv' } : {});
            setText('');
            setFile(undefined);
          }}
        >
          <option value="file">Файл</option>
          <option value="tsv">Вставка из Excel</option>
        </select>
      </label>
      {paste ? (
        <label className={css.run}>
          Вставьте таблицу из Excel
          <textarea
            disabled={busy}
            rows={4}
            value={text}
            placeholder="Первая строка — заголовки столбцов"
            onChange={(event) => {
              change();
              setText(event.target.value);
            }}
          />
        </label>
      ) : (
        <label className={css.run}>
          Выберите файл CSV, XLSX, JSON или Parquet
          <input
            type="file"
            disabled={busy}
            accept=".csv,.xlsx,.json,.parquet"
            onChange={(event) => {
              const next = event.target.files?.[0];
              setFile(next);
              change({ format: fileFormat(next) });
            }}
          />
        </label>
      )}
      <button type="submit" disabled={busy || (paste ? !text.trim() : !format)}>
        <Upload size={14} aria-hidden /> Загрузить
      </button>
      {file && !format && <span role="alert">Выберите файл CSV, XLSX, JSON или Parquet.</span>}
    </form>
  );
}
