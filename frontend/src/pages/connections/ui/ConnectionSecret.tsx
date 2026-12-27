import { useState } from 'react';
import { SecretField } from '../../../shared/ui/SecretField';

type Props = { path: string; label: string; stored?: boolean; required: boolean };

export function ConnectionSecret({ path, label, stored, required }: Props) {
  const [action, setAction] = useState('keep');
  const title = label + (required ? ' *' : '');
  return (
    <div>
      {stored && (
        <label>
          <span>
            {title} · <span>Задано</span>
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
      {(!stored || action === 'replace') && (
        <SecretField
          path={path}
          label={!stored ? title : 'Новое значение'}
          ariaLabel={!stored ? undefined : 'Новое значение · ' + title}
          required={required || action === 'replace'}
        />
      )}
    </div>
  );
}
