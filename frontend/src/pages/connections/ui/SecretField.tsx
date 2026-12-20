import { useState } from 'react';

type Props = { path: string; label: string; stored?: boolean; required: boolean };

export function SecretField({ path, label, stored, required }: Props) {
  const [action, setAction] = useState('keep');
  const title = label + (required ? ' *' : '');
  return (
    <div>
      {stored !== undefined && (
        <label>
          <span>
            {title} · <span>{stored ? 'Задано' : 'Не задано'}</span>
          </span>
          <select
            name={'action.' + path}
            aria-label={title + ' · действие'}
            value={action}
            onChange={(e) => setAction(e.target.value)}
          >
            <option value="keep">Сохранить прежнее</option>
            <option value="replace">Заменить</option>
            {!required && <option value="clear">Очистить</option>}
          </select>
        </label>
      )}
      {(stored === undefined || action === 'replace') && (
        <label>
          {stored === undefined ? title : 'Новое значение'}
          <input
            type="password"
            name={path}
            aria-label={stored === undefined ? title : 'Новое значение · ' + title}
            autoComplete="new-password"
            spellCheck={false}
            required={required || action === 'replace'}
          />
        </label>
      )}
    </div>
  );
}
